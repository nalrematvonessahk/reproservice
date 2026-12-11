//go:build integration

// FR15: the third demo system under test (ledger), whose services talk gRPC, on its own
// stand, deploy/docker-compose.ledger.yml. transfer calls ledger through the proxy's
// gRPC route. These tests run only when REPRO_LEDGER_CONTROLLER_URL points to that
// stand's controller (default port 7400):
//
//	docker compose -f deploy/docker-compose.ledger.yml up -d --build
//	REPRO_LEDGER_CONTROLLER_URL=http://127.0.0.1:7400 go test -tags=integration -run Ledger ./tests/integration/
package integration

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

const (
	debitPath   = "/demo.ledger.v1.LedgerService/Debit"
	balancePath = "/demo.ledger.v1.LedgerService/GetBalance"
)

func ledgerBase(t *testing.T) string {
	t.Helper()
	u := os.Getenv("REPRO_LEDGER_CONTROLLER_URL")
	if u == "" {
		t.Skip("REPRO_LEDGER_CONTROLLER_URL not set (needs the ledger stand)")
	}
	return strings.TrimRight(u, "/")
}

func ledgerScenario(t *testing.T, base, file string, edit func(map[string]any)) string {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(loadScenario(t, "../../config/ledger/"+file), &doc); err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		edit(doc)
	}
	status, out := bookingCall(t, "POST", base+"/api/scenarios", doc)
	if status != 200 {
		t.Fatalf("POST /api/scenarios %s: %d %v", file, status, out)
	}
	return out["version_id"].(string)
}

// ledgerRun starts a run and waits for its terminal state (bookingRun's loop, for the
// ledger stand).
func ledgerRun(t *testing.T, base, versionID string, active []string) map[string]any {
	t.Helper()
	body := map[string]any{"version_id": versionID, "idempotency_key": fmt.Sprintf("it-ledger-%d", time.Now().UnixNano())}
	if active != nil {
		body["active_intervention_ids"] = active
	}
	status, out := bookingCall(t, "POST", base+"/api/runs", body)
	if status != 202 {
		t.Fatalf("POST /api/runs: %d %v", status, out)
	}
	runID := out["run_id"].(string)
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		_, run := bookingCall(t, "GET", base+"/api/runs/"+runID, nil)
		switch run["state"] {
		case "COMPLETED", "INFRA_ERROR", "CANCELLED":
			return run
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("run %s did not finish", runID)
	return nil
}

type ledgerEvent struct {
	EventID        string `json:"event_id"`
	NormalizedPath string `json:"normalized_path"`
	Method         string `json:"method"`
	Attempt        int    `json:"attempt"`
	ParentEventID  string `json:"parent_event_id"`
	ActionID       string `json:"action_id"`
	Phase          string `json:"phase"`
	Result         string `json:"result"`
	GRPCStatus     *int   `json:"grpc_status"`
}

func ledgerEvents(t *testing.T, base, runID string) []ledgerEvent {
	t.Helper()
	_, out := bookingCall(t, "GET", base+"/api/runs/"+runID+"/events", nil)
	b, _ := json.Marshal(out["events"])
	var evs []ledgerEvent
	if err := json.Unmarshal(b, &evs); err != nil {
		t.Fatal(err)
	}
	return evs
}

func findEvent(evs []ledgerEvent, path string, attempt int, result string) *ledgerEvent {
	for i := range evs {
		if evs[i].NormalizedPath == path && evs[i].Attempt == attempt && evs[i].Result == result {
			return &evs[i]
		}
	}
	return nil
}

func code(e *ledgerEvent) int {
	if e == nil || e.GRPCStatus == nil {
		return -1
	}
	return *e.GRPCStatus
}

// FR15 + FR05: a lost Debit response over gRPC doubles the debit; the journal shows the
// completed call, the reset stream and the retry, all with their gRPC statuses; every
// reducer keeps only the drop.
func TestLedger_DoubleDebitOverGRPCReproducesAndReduces(t *testing.T) {
	base := ledgerBase(t)
	v := ledgerScenario(t, base, "double-debit.json", nil)

	if run := ledgerRun(t, base, v, []string{}); run["outcome"] != "PASS" {
		t.Fatalf("no interventions: outcome %v (%v), want PASS", run["outcome"], run["stop_reason"])
	}
	if run := ledgerRun(t, base, v, []string{"unavailable-balance-decoy"}); run["outcome"] != "PASS" {
		t.Fatalf("decoy only: outcome %v (%v), want PASS", run["outcome"], run["stop_reason"])
	}
	run := ledgerRun(t, base, v, nil)
	if run["state"] != "COMPLETED" || run["outcome"] != "ORIGINAL_FAILURE" {
		t.Fatalf("both interventions: %v %v (%v), want COMPLETED ORIGINAL_FAILURE", run["state"], run["outcome"], run["stop_reason"])
	}
	runID := run["run_id"].(string)

	evs := ledgerEvents(t, base, runID)
	decoy := findEvent(evs, balancePath, 1, "faulted")
	fwd := findEvent(evs, debitPath, 1, "forwarded")
	drop := findEvent(evs, debitPath, 1, "dropped")
	retry := findEvent(evs, debitPath, 2, "forwarded")
	switch {
	case decoy == nil || decoy.ActionID != "unavailable-balance-decoy" || code(decoy) != 14:
		t.Fatalf("GetBalance attempt 1: %+v, want the injected UNAVAILABLE (14)", decoy)
	case fwd == nil || code(fwd) != 0 || fwd.Method != "POST":
		t.Fatalf("Debit attempt 1 upstream call: %+v, want forwarded with grpc_status 0", fwd)
	case drop == nil || drop.ActionID != "drop-debit" || drop.ParentEventID != fwd.EventID:
		t.Fatalf("Debit attempt 1 drop: %+v, want drop-debit with parent %s", drop, fwd.EventID)
	case retry == nil || code(retry) != 0:
		t.Fatalf("Debit attempt 2: %+v, want the retry forwarded with grpc_status 0", retry)
	}

	for _, alg := range []string{"ddmin", "dependency_aware", "sequential"} {
		status, red := bookingCall(t, "POST", base+"/api/runs/"+runID+"/reduce", map[string]string{"algorithm": alg})
		if status != 200 {
			t.Fatalf("%s: POST reduce: %d %v", alg, status, red)
		}
		acc, _ := red["accepted_intervention_ids"].([]any)
		if len(acc) != 1 || acc[0] != "drop-debit" || red["stop_reason"] != "minimal" {
			t.Fatalf("%s: accepted %v, stop_reason %v; want [drop-debit], minimal", alg, acc, red["stop_reason"])
		}
	}
}

// FR15: the same call failing BEFORE it reaches ledger (grpc_error) is retried and
// debits once: the fault model, not the protocol, decides whether the bug shows.
func TestLedger_ErrorBeforeDebitIsNotTheFailure(t *testing.T) {
	base := ledgerBase(t)
	v := ledgerScenario(t, base, "error-before-debit.json", nil)
	run := ledgerRun(t, base, v, nil)
	if run["state"] != "COMPLETED" || run["outcome"] != "PASS" {
		t.Fatalf("grpc_error before Debit: %v %v (%v), want COMPLETED PASS", run["state"], run["outcome"], run["stop_reason"])
	}
	evs := ledgerEvents(t, base, run["run_id"].(string))
	if f := findEvent(evs, debitPath, 1, "faulted"); f == nil || code(f) != 14 || f.Phase != "fault" {
		t.Fatalf("Debit attempt 1: %+v, want the injected UNAVAILABLE", f)
	}
	if r := findEvent(evs, debitPath, 2, "forwarded"); r == nil || code(r) != 0 {
		t.Fatalf("Debit attempt 2: %+v, want forwarded with grpc_status 0", r)
	}
}

// FR15: an HTTP action on a gRPC target is refused by the proxy when the run starts;
// the run is an infrastructure error and nothing reaches the system under test.
func TestLedger_HTTPActionOnGRPCTargetRefused(t *testing.T) {
	base := ledgerBase(t)
	var doc map[string]any
	if err := json.Unmarshal(loadScenario(t, "../../config/ledger/error-before-debit.json"), &doc); err != nil {
		t.Fatal(err)
	}
	doc["id"] = "ledger-http-error-on-grpc"
	doc["interventions"].([]any)[0].(map[string]any)["action"] = map[string]any{"type": "http_error", "status_code": 503}
	// Refused at import: the controller asks the proxy for its routes (DescribeRoutes)
	// and applies the same rule the proxy applies when a run starts. Nothing is stored,
	// so no run can reach the system under test.
	status, out := bookingCall(t, "POST", base+"/api/scenarios", doc)
	if status != 422 || out["code"] != "PROTOCOL_MISMATCH" || out["field"] != "interventions[0].action.type" ||
		!strings.Contains(fmt.Sprint(out["message"]), "http_error cannot apply to gRPC target") {
		t.Fatalf("http_error on ledger: %d %v, want 422 PROTOCOL_MISMATCH on interventions[0].action.type", status, out)
	}

	// A valid gRPC scenario reports that the check ran.
	doc["interventions"].([]any)[0].(map[string]any)["action"] = map[string]any{"type": "grpc_error", "grpc_code": 14}
	status, out = bookingCall(t, "POST", base+"/api/scenarios", doc)
	if status != 200 || out["protocol_check"] != "checked" {
		t.Fatalf("grpc_error on ledger: %d %v, want 200 with protocol_check=checked", status, out)
	}
}

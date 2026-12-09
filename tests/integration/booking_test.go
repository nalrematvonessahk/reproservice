//go:build integration

// DEMO-79: the second demo system under test (booking domain) on its own stand,
// deploy/docker-compose.booking.yml. The core is the same; only the stand profile
// differs. These tests run only when REPRO_BOOKING_CONTROLLER_URL points to that
// stand's controller (default port 7200):
//
//	docker compose -f deploy/docker-compose.booking.yml up -d --build
//	REPRO_BOOKING_CONTROLLER_URL=http://127.0.0.1:7200 go test -tags=integration -run Booking ./tests/integration/
package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func bookingBase(t *testing.T) string {
	t.Helper()
	u := os.Getenv("REPRO_BOOKING_CONTROLLER_URL")
	if u == "" {
		t.Skip("REPRO_BOOKING_CONTROLLER_URL not set (needs the booking stand)")
	}
	return strings.TrimRight(u, "/")
}

func bookingCall(t *testing.T, method, url string, body any) (int, map[string]any) {
	t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, url, rd)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func bookingScenario(t *testing.T, base string) string {
	t.Helper()
	var doc any
	if err := json.Unmarshal(loadScenario(t, "../../config/booking/double-hold.json"), &doc); err != nil {
		t.Fatal(err)
	}
	status, out := bookingCall(t, "POST", base+"/api/scenarios", doc)
	if status != 200 {
		t.Fatalf("POST /api/scenarios: %d %v", status, out)
	}
	return out["version_id"].(string)
}

func bookingRun(t *testing.T, base, versionID string, active []string) map[string]any {
	t.Helper()
	body := map[string]any{"version_id": versionID, "idempotency_key": fmt.Sprintf("it-booking-%d", time.Now().UnixNano())}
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

// The stand describes itself as the booking profile and pins it on import.
func TestBooking_StandProfileIsPinned(t *testing.T) {
	base := bookingBase(t)
	var doc map[string]any
	json.Unmarshal(loadScenario(t, "../../config/booking/double-hold.json"), &doc)
	status, out := bookingCall(t, "POST", base+"/api/scenarios", doc)
	if status != 200 {
		t.Fatalf("POST /api/scenarios: %d %v", status, out)
	}
	env := out["environment"].(map[string]any)
	if env["compose_profile"] != "booking-demo" || env["seed_hash"] == "TO_BE_COMPUTED" || env["seed_hash"] == "" {
		t.Fatalf("pinned environment = %v", env)
	}
	// The first demo's invariant is not registered on this stand.
	doc["invariant_id"] = "payment_exactly_once"
	doc["id"] = "booking-wrong-invariant"
	if status, out := bookingCall(t, "POST", base+"/api/scenarios", doc); status != 422 {
		t.Fatalf("payment_exactly_once on the booking stand: %d %v, want 422", status, out)
	}
}

func TestBooking_OutcomesAndReduction(t *testing.T) {
	base := bookingBase(t)
	v := bookingScenario(t, base)

	if run := bookingRun(t, base, v, []string{}); run["outcome"] != "PASS" {
		t.Fatalf("no interventions: outcome %v (%v), want PASS", run["outcome"], run["outcome_detail"])
	}
	if run := bookingRun(t, base, v, []string{"delay-quote-decoy"}); run["outcome"] != "PASS" {
		t.Fatalf("decoy only: outcome %v (%v), want PASS", run["outcome"], run["outcome_detail"])
	}
	run := bookingRun(t, base, v, nil)
	if run["state"] != "COMPLETED" || run["outcome"] != "ORIGINAL_FAILURE" {
		t.Fatalf("both interventions: %v %v (%v), want COMPLETED ORIGINAL_FAILURE", run["state"], run["outcome"], run["outcome_detail"])
	}

	for _, alg := range []string{"ddmin", "dependency_aware", "sequential"} {
		status, red := bookingCall(t, "POST", base+"/api/runs/"+run["run_id"].(string)+"/reduce", map[string]string{"algorithm": alg})
		if status != 200 {
			t.Fatalf("%s: POST reduce: %d %v", alg, status, red)
		}
		acc, _ := red["accepted_intervention_ids"].([]any)
		if len(acc) != 1 || acc[0] != "drop-hold" || red["stop_reason"] != "minimal" {
			t.Fatalf("%s: accepted %v, stop_reason %v; want [drop-hold], minimal", alg, acc, red["stop_reason"])
		}
	}
}

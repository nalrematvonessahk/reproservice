//go:build integration

// Control-plane tests on the real stand (docs/17-architecture-v2.md, ADR-007): the
// proxy's events reach the controller only through EventIngestService on the internal
// network, and that port is not reachable from the host.
package integration

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// grpcurlImage is pinned so the test does not change under us.
const grpcurlImage = "fullstorydev/grpcurl:v1.9.3"

// standNetwork is the compose project's internal network (deploy/docker-compose.yml).
const standNetwork = "reproservice_repro-net"

// recordEventInStand calls EventIngestService/RecordEvent from a container inside the
// stand network, as the proxy does, and returns grpcurl's combined output and whether
// the call succeeded.
func recordEventInStand(t *testing.T, ev map[string]any) (string, bool) {
	t.Helper()
	protoDir, err := filepath.Abs("../../proto")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"event": ev})
	cmd := exec.Command("docker", "run", "--rm", "--network", standNetwork,
		"-v", protoDir+":/proto:ro", grpcurlImage,
		"-plaintext", "-import-path", "/proto", "-proto", "reproservice/control/v1/events.proto",
		"-format-error", "-d", string(body),
		"controller:7001", "reproservice.control.v1.EventIngestService/RecordEvent")
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

// staleEvent is a well-formed journal event for runID, as the proxy would send it.
func staleEvent(runID, op string) map[string]any {
	return map[string]any{"event_id": fmt.Sprintf("ev-stale-%d", time.Now().UnixNano()), "run_id": runID,
		"logical_operation": op, "source": "orders", "target": "payments", "method": "POST",
		"normalized_path": "/charge", "attempt": 1, "monotonic_offset_ms": 1,
		"phase": "EVENT_PHASE_RESPONSE", "result": "EVENT_RESULT_FORWARDED"}
}

// wantRunFinalized asserts that the controller refused an event of a finished run.
func wantRunFinalized(t *testing.T, out string, ok bool) {
	t.Helper()
	if ok || !grpcCode(out, 9) || !grpcReason(out, "RUN_FINALIZED") {
		t.Fatalf("event for a finished run was not refused with FAILED_PRECONDITION/RUN_FINALIZED:\n%s", out)
	}
}

// NFR01: the controller's event ingestion and the proxy's control API are reachable
// inside the stand only; the host cannot write a run's journal or drive the proxy.
func TestControlPlane_PortsNotReachableFromHost(t *testing.T) {
	needCompose(t)
	for _, addr := range []string{"127.0.0.1:7001", "127.0.0.1:9001"} {
		conn, err := net.DialTimeout("tcp", addr, time.Second)
		if err == nil {
			conn.Close()
			t.Errorf("%s is reachable from the host", addr)
		}
	}
}

// An unknown run's event is refused with NOT_FOUND/RUN_NOT_FOUND, and a malformed
// event with INVALID_ARGUMENT: nothing is stored half-empty.
func TestControlPlane_IngestRejectsUnknownRunAndMalformedEvent(t *testing.T) {
	needCompose(t)
	if out, ok := recordEventInStand(t, staleEvent("run-does-not-exist", "x")); ok ||
		!grpcCode(out, 5) || !grpcReason(out, "RUN_NOT_FOUND") {
		t.Fatalf("event of an unknown run:\n%s", out)
	}
	bad := staleEvent("run-does-not-exist", "x")
	delete(bad, "phase")
	if out, ok := recordEventInStand(t, bad); ok || !grpcCode(out, 3) {
		t.Fatalf("event without a phase:\n%s", out)
	}
}

// hasLogRecord reports whether compose log output contains a structured (slog JSON)
// record with message msg and every attribute in attrs.
func hasLogRecord(logs, msg string, attrs map[string]string) bool {
	for _, line := range strings.Split(logs, "\n") {
		i := strings.Index(line, "{")
		if i < 0 {
			continue
		}
		var rec map[string]any
		if json.Unmarshal([]byte(line[i:]), &rec) != nil || rec["msg"] != msg {
			continue
		}
		match := true
		for k, v := range attrs {
			if fmt.Sprint(rec[k]) != v {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// grpcCode reports whether grpcurl's -format-error JSON carries the numeric gRPC status
// code (3 INVALID_ARGUMENT, 5 NOT_FOUND, 9 FAILED_PRECONDITION).
func grpcCode(out string, code int) bool {
	var st struct {
		Code int `json:"code"`
	}
	if i := strings.Index(out, "{"); i >= 0 && json.Unmarshal([]byte(out[i:]), &st) == nil {
		return st.Code == code
	}
	return false
}

// grpcReason reports whether one of the error details is a google.rpc.ErrorInfo with
// this reason. grpcurl does not know that type and prints it as base64 (@value); the
// serialized message holds the reason as a plain string field.
func grpcReason(out, reason string) bool {
	var st struct {
		Details []struct {
			Type  string `json:"@type"`
			Value string `json:"@value"`
		} `json:"details"`
	}
	i := strings.Index(out, "{")
	if i < 0 || json.Unmarshal([]byte(out[i:]), &st) != nil {
		return false
	}
	for _, d := range st.Details {
		if d.Type != "type.googleapis.com/google.rpc.ErrorInfo" {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(d.Value)
		if err == nil && strings.Contains(string(raw), reason) && strings.Contains(string(raw), "reproservice") {
			return true
		}
	}
	return false
}

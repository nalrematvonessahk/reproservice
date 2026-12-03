//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// TestEnvironment_PinsOnImportAndBlocksMismatch covers FR07 (TC-FR07): a version
// records the environment it was imported for; a scenario recorded for another
// environment is refused until a new version is explicitly created with ?repin=true.
func TestEnvironment_PinsOnImportAndBlocksMismatch(t *testing.T) {
	// Example files carry the "TO_BE_COMPUTED" placeholder: they pin on import, and the
	// response returns the pinned environment so the UI can show and export it.
	status, out := postJSON(t, "/api/scenarios", loadScenario(t, "../../config/scenario.example.json"))
	if status != 200 {
		t.Fatalf("import example: %d %v", status, out)
	}
	env, _ := out["environment"].(map[string]any)
	if env == nil || env["seed_hash"] == "" || env["seed_hash"] == "TO_BE_COMPUTED" || env["checkout_timeout_ms"] != float64(15000) {
		t.Fatalf("expected the pinned environment in the response, got %v", out["environment"])
	}

	var sc map[string]any
	if err := json.Unmarshal(loadScenario(t, "../../config/scenario.example.json"), &sc); err != nil {
		t.Fatal(err)
	}
	sc["environment"].(map[string]any)["seed_hash"] = "deadbeef"
	foreign, _ := json.Marshal(sc)

	status, out = postJSON(t, "/api/scenarios", foreign)
	if status != 409 || out["code"] != "ENVIRONMENT_MISMATCH" {
		t.Fatalf("foreign seed: expected 409 ENVIRONMENT_MISMATCH, got %d %v", status, out)
	}
	ms, _ := out["mismatches"].([]any)
	found := false
	for _, m := range ms {
		mm := m.(map[string]any)
		if mm["field"] == "seed_hash" && mm["pinned"] == "deadbeef" && mm["actual"] != "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a seed_hash mismatch naming both hashes, got %v", ms)
	}

	status, out = postJSON(t, "/api/scenarios?repin=true", foreign)
	if status != 200 {
		t.Fatalf("repin: expected 200, got %d %v", status, out)
	}
	versionID := out["version_id"].(string)

	body, _ := json.Marshal(map[string]string{"version_id": versionID, "idempotency_key": fmt.Sprintf("it-env-%d", time.Now().UnixNano())})
	status, out = postJSON(t, "/api/runs", body)
	if status != 202 {
		t.Fatalf("run on repinned version: expected 202, got %d %v", status, out)
	}
	run := waitCompleted(t, out["run_id"].(string))
	if run["state"] != "COMPLETED" {
		t.Fatalf("expected COMPLETED, got %v", run)
	}
}

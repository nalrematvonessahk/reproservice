//go:build integration

package integration

import (
	"fmt"
	"testing"
	"time"
)

// GET /api/runs lists the runs an engineer started, newest first, pages without gaps,
// and keeps a reduction's candidate runs out of the list (they are listed with
// ?reduction_id=). GET /api/versions/{id} returns the version a run replays.
func TestRunList_PagesNewestFirstAndSeparatesCandidateRuns(t *testing.T) {
	id := fmt.Sprintf("runlist-%d", time.Now().UnixNano())
	versionID := versionOf(t, scenarioJSON(id, drop("drop-1"), slowDecoy("decoy-1", 50)))
	var started []string
	for i := 0; i < 3; i++ {
		run := runAndWait(t, versionID, nil)
		started = append(started, run["run_id"].(string))
	}
	if got := runAndWait(t, versionID, nil); got["outcome"] != "ORIGINAL_FAILURE" {
		t.Fatalf("fourth run outcome = %v, want ORIGINAL_FAILURE to reduce", got["outcome"])
	} else {
		started = append(started, got["run_id"].(string))
	}
	red := reduce(t, started[3], "ddmin")
	reductionID := red["reduction_id"].(string)

	// Page through this scenario's runs two at a time.
	var listed []string
	after := ""
	for page := 0; page < 5; page++ {
		path := "/api/runs?limit=2&scenario_id=" + id
		if after != "" {
			path += "&after=" + after
		}
		status, out := getJSON(t, path)
		if status != 200 {
			t.Fatalf("GET %s: %d %v", path, status, out)
		}
		for _, r := range out["runs"].([]any) {
			run := r.(map[string]any)
			if run["reduction_id"] != nil {
				t.Fatalf("candidate run %v in the engineer's list", run["run_id"])
			}
			listed = append(listed, run["run_id"].(string))
		}
		after, _ = out["next_cursor"].(string)
		if after == "" {
			break
		}
	}
	want := []string{started[3], started[2], started[1], started[0]}
	if fmt.Sprint(listed) != fmt.Sprint(want) {
		t.Fatalf("listed %v, want %v (newest first)", listed, want)
	}

	status, out := getJSON(t, "/api/runs?limit=200&reduction_id="+reductionID)
	if status != 200 {
		t.Fatalf("candidate runs: %d %v", status, out)
	}
	cands := out["runs"].([]any)
	runsUsed := int(red["runs_used"].(float64))
	if len(cands) == 0 || len(cands) > runsUsed {
		t.Fatalf("%d candidate runs listed, reduction used %d runs", len(cands), runsUsed)
	}
	for _, c := range cands {
		if c.(map[string]any)["reduction_id"] != reductionID {
			t.Fatalf("candidate run without its reduction_id: %v", c)
		}
	}

	if status, out := getJSON(t, "/api/runs?after=no-such-run"); status != 400 || out["code"] != "INVALID_CURSOR" {
		t.Fatalf("unknown cursor: %d %v, want 400 INVALID_CURSOR", status, out)
	}
	if status, out := getJSON(t, "/api/runs?limit=0"); status != 400 || out["field"] != "limit" {
		t.Fatalf("limit=0: %d %v, want 400 on field limit", status, out)
	}

	status, v := getJSON(t, "/api/versions/"+versionID)
	if status != 200 || v["scenario_id"] != id {
		t.Fatalf("GET /api/versions: %d %v", status, v)
	}
	sc := v["scenario"].(map[string]any)
	if sc["invariant_id"] != "payment_exactly_once" || len(sc["interventions"].([]any)) != 2 {
		t.Fatalf("stored scenario = %v", sc)
	}
	if env := sc["environment"].(map[string]any); env["seed_hash"] == "TO_BE_COMPUTED" {
		t.Fatalf("version returned without the pinned environment: %v", env)
	}
	if status, out := getJSON(t, "/api/versions/no-such-version"); status != 404 || out["code"] != "VERSION_NOT_FOUND" {
		t.Fatalf("unknown version: %d %v", status, out)
	}
}

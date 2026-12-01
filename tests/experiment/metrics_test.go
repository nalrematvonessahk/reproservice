package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
)

func TestClassifyError(t *testing.T) {
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	bg := context.Background()
	cases := []struct {
		name        string
		ctx         context.Context
		err         error
		status, cat string
	}{
		{"no error", bg, nil, StatusCompleted, ""},
		{"operator interrupt", cancelled, fmt.Errorf("reduce: %w", context.Canceled), StatusInterrupted, ErrCatInterrupted},
		{"reduce timeout", bg, fmt.Errorf("reduce: %w after 15m", errReduceTimeout), StatusInfraError, ErrCatReduceTimeout},
		{"run wait timeout", bg, fmt.Errorf("parent: %w", errRunWaitTimeout), StatusInfraError, ErrCatRunWaitTimeout},
		{"duplicate request", bg, errIdempotentReplay, StatusInfraError, ErrCatDuplicateRequest},
		{"parent infra", bg, fmt.Errorf("%w: reset failed", errParentInfra), StatusInfraError, ErrCatParentInfra},
		{"parent cancelled", bg, errParentCancelled, StatusInfraError, ErrCatParentCancelled},
		{"stand busy", bg, &APIError{Status: 409, Code: "STAND_BUSY"}, StatusInfraError, ErrCatStandBusy},
		{"controller 500", bg, fmt.Errorf("reduce: %w", &APIError{Status: 500}), StatusInfraError, ErrCatController5xx},
		{"controller 422", bg, &APIError{Status: 422, Code: "UNKNOWN_ALGORITHM"}, StatusInfraError, ErrCatControllerReject},
		{"connection refused", bg, &url.Error{Op: "Post", URL: "http://127.0.0.1:1", Err: fmt.Errorf("connection refused")}, StatusInfraError, ErrCatControllerDown},
		{"deadline", bg, context.DeadlineExceeded, StatusInfraError, ErrCatHTTPTimeout},
		{"other", bg, fmt.Errorf("disk full"), StatusInfraError, ErrCatHarness},
	}
	for _, tc := range cases {
		st, cat := classifyError(tc.ctx, tc.err)
		if st != tc.status || cat != tc.cat {
			t.Errorf("%s: got (%s,%s), want (%s,%s)", tc.name, st, cat, tc.status, tc.cat)
		}
	}
}

func TestExtractExecMetrics(t *testing.T) {
	of, pass := "ORIGINAL_FAILURE", "PASS"
	yes := true
	three := 3
	rows := []CandidateRow{
		{State: "COMPLETED", Outcome: &of, WallMs: 100, Accepted: &yes, Confirmations: &three},
		{State: "COMPLETED", Outcome: &of, WallMs: 300},
		{State: "COMPLETED", Outcome: &pass, WallMs: 200},
		{State: "INFRA_ERROR", WallMs: 50},
	}
	m := extractExecMetrics(rows)
	if m.Count != 4 || m.ByOutcome["ORIGINAL_FAILURE"] != 2 || m.ByOutcome["PASS"] != 1 || m.ByOutcome["INFRA_ERROR"] != 1 {
		t.Fatalf("%+v", m)
	}
	if m.AcceptedScreenings != 1 || m.ConfirmationsSum != 3 || m.WallMsTotal != 650 || *m.WallMsMax != 300 || *m.WallMsMedian != 150 {
		t.Fatalf("%+v", m)
	}
}

func TestExtractExecMetrics_NoExecutionsMeansNullStatistics(t *testing.T) {
	m := extractExecMetrics(nil)
	if m.Count != 0 || m.WallMsMedian != nil || m.WallMsMax != nil {
		t.Fatalf("median/max of zero executions must be null, got %+v", m)
	}
}

// Fields the controller did not send stay null; nothing is defaulted to 0.
func TestApplyReduction_MissingFieldsStayNull(t *testing.T) {
	var v ReductionView
	json.Unmarshal([]byte(`{"reduction_id":"red-1","stop_reason":"INFRA_ERROR","accepted_intervention_ids":["a","b"],"confirmed":false}`), &v)
	var rec TrialRecord
	applyReduction(&rec, v)
	if rec.RunsUsed != nil || rec.CacheHits != nil || rec.ReductionDurationMs != nil || rec.OneMinimal != nil {
		t.Fatalf("missing values were filled: %+v", rec)
	}
	if rec.FinalActions != nil {
		t.Fatal("final_actions must be null when not confirmed")
	}
	if rec.BudgetExhausted == nil || *rec.BudgetExhausted {
		t.Fatal("budget_exhausted must be false for an INFRA_ERROR stop")
	}
	json.Unmarshal([]byte(`{"stop_reason":"BUDGET_EXHAUSTED_SECONDS","confirmed":true,"accepted_intervention_ids":["a"],"runs_used":0}`), &v)
	applyReduction(&rec, v)
	if !*rec.BudgetExhausted || *rec.FinalActions != 1 || rec.RunsUsed == nil || *rec.RunsUsed != 0 {
		t.Fatalf("%+v", rec)
	}
}

func TestCandidatesSQL(t *testing.T) {
	q, err := candidatesSQL("run-1-2", "red-3-4")
	if err != nil || !strings.Contains(q, "starts_with(r.run_id, 'run-1-2-red-3-4-c')") {
		t.Fatalf("q=%s err=%v", q, err)
	}
	for _, bad := range []string{"run'; DROP TABLE runs; --", "", "a b"} {
		if _, err := candidatesSQL(bad, "red-1"); err == nil {
			t.Fatalf("unsafe id %q accepted", bad)
		}
	}
}

func TestReplayGroupID_OrderIndependent(t *testing.T) {
	if replayGroupID("s", "ddmin", []string{"b", "a"}) != replayGroupID("s", "ddmin", []string{"a", "b"}) {
		t.Fatal("group id must not depend on set order")
	}
	if replayGroupID("s", "ddmin", []string{"a"}) == replayGroupID("s", "dependency_aware", []string{"a"}) {
		t.Fatal("algorithms must not share replay groups")
	}
}

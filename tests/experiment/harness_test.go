package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCampaign_CompletesAndVerifies(t *testing.T) {
	s := newSetup(t)
	sum, err := s.session(context.Background(), 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Executed != 8 || sum.Completed != 8 {
		t.Fatalf("summary %+v", sum)
	}
	recs := s.records()
	if len(recs) != 8 {
		t.Fatalf("%d records", len(recs))
	}
	for _, r := range recs {
		if r.Status != StatusCompleted || r.Attempt != 1 || r.Replay == nil || r.Replay.Total == nil || *r.Replay.Total != 3 {
			t.Fatalf("record %+v", r)
		}
		if r.ResetMs != nil {
			t.Fatal("reset_ms must stay null (not measured)")
		}
		if r.Executions == nil || r.CandidateRowsMatchBudget == nil || !*r.CandidateRowsMatchBudget {
			t.Fatalf("executions not collected: %+v", r.Executions)
		}
		if r.PersistedMatchesResponse == nil || !*r.PersistedMatchesResponse {
			t.Fatal("persisted reduction was not cross-checked")
		}
		for _, f := range []string{"version.json", "parent_run.json", "parent_export.json", "reduction.json", "reduction_persisted.json", "executions.json", "host.json", "replays/003.json"} {
			if _, err := os.Stat(filepath.Join(attemptDir(s.dir(), r.TrialID, 1), f)); err != nil {
				t.Fatalf("%s: raw file %s missing", r.TrialID, f)
			}
		}
	}
	// scenario dbg-a: the confirmed set is {a-drop}; replays reproduce 3/3 in the fake.
	if recs[0].ScenarioID != "dbg-a" || recs[0].FinalActions == nil || *recs[0].FinalActions != 1 || *recs[0].Replay.OriginalFailure != 3 {
		t.Fatalf("first record %+v / %+v", recs[0], recs[0].Replay)
	}
	if r := s.mustVerify(); r.Completed != 8 || r.NotStarted != 0 {
		t.Fatalf("verify %+v", r)
	}
	if _, n, err := WriteCSV(s.dir()); err != nil || n != 8 {
		t.Fatalf("csv n=%d err=%v", n, err)
	}
}

func TestCampaign_ResumeDoesNotRepeatCompletedTrials(t *testing.T) {
	s := newSetup(t)
	if sum, err := s.session(context.Background(), 3, false); err != nil || sum.Executed != 3 {
		t.Fatalf("first session %+v %v", sum, err)
	}
	sum, err := s.session(context.Background(), 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Skipped != 3 || sum.Executed != 5 {
		t.Fatalf("resume summary %+v", sum)
	}
	if s.fc.reduceCalls != 8 {
		t.Fatalf("expected exactly 8 reductions in total, controller saw %d", s.fc.reduceCalls)
	}
	// A third session has nothing to do.
	if sum, _ := s.session(context.Background(), 0, false); sum.Executed != 0 || sum.Skipped != 8 {
		t.Fatalf("third session %+v", sum)
	}
	s.mustVerify()
}

// A harness killed mid-trial leaves a trial_start without a record. On resume the trial
// runs again as attempt 2; attempt 1 stays in the log.
func TestCampaign_KilledMidTrialIsRerunAsNewAttempt(t *testing.T) {
	s := newSetup(t)
	h := s.harness(0, false)
	if err := h.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := h.plan[0].TrialID
	appendJSONL(filepath.Join(s.dir(), attemptsFile), AttemptEvent{Event: "trial_start", TrialID: first, Attempt: 1, At: time.Now()})
	h.Close() // the "killed" process never wrote a record

	if _, err := s.session(context.Background(), 0, false); err != nil {
		t.Fatal(err)
	}
	var attempts []int
	for _, r := range s.records() {
		if r.TrialID == first {
			attempts = append(attempts, r.Attempt)
		}
	}
	if len(attempts) != 1 || attempts[0] != 2 {
		t.Fatalf("expected one record, attempt 2; got %v", attempts)
	}
	r := s.mustVerify()
	if r.Completed != 8 || r.Attempts != 9 {
		t.Fatalf("verify %+v (the killed attempt must still be counted)", r)
	}
}

// SIGINT/SIGTERM during a synchronous reduction: the attempt is recorded INTERRUPTED,
// the session stops, and the next session re-runs that trial as attempt 2.
func TestCampaign_InterruptDuringReduction(t *testing.T) {
	s := newSetup(t)
	ctx, cancel := context.WithCancel(context.Background())
	s.fc.reduceHook = func(rctx context.Context) {
		cancel()
		<-rctx.Done()
	}
	_, err := s.session(ctx, 0, false)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected the session to stop with context.Canceled, got %v", err)
	}
	recs := s.records()
	if len(recs) != 1 || recs[0].Status != StatusInterrupted || recs[0].ErrorCategory != ErrCatInterrupted {
		t.Fatalf("records %+v", recs)
	}
	s.fc.reduceHook = nil
	if _, err := s.session(context.Background(), 0, false); err != nil {
		t.Fatal(err)
	}
	recs = s.records()
	if len(recs) != 9 || recs[1].TrialID != recs[0].TrialID || recs[1].Attempt != 2 || recs[1].Status != StatusCompleted {
		t.Fatalf("resume did not re-run the interrupted trial as attempt 2: %+v", recs[:2])
	}
	if r := s.mustVerify(); r.Completed != 8 {
		t.Fatalf("verify %+v", r)
	}
}

// An infrastructure failure is a result, not something to quietly redo.
func TestCampaign_InfraErrorKeptUnlessRetryRequested(t *testing.T) {
	s := newSetup(t)
	s.fc.parentInfraNext = 1
	if _, err := s.session(context.Background(), 0, false); err != nil {
		t.Fatal(err)
	}
	recs := s.records()
	if recs[0].Status != StatusInfraError || recs[0].ErrorCategory != ErrCatParentInfra || recs[0].ReductionID != "" {
		t.Fatalf("first record %+v", recs[0])
	}
	if sum, _ := s.session(context.Background(), 0, false); sum.Executed != 0 {
		t.Fatalf("INFRA_ERROR must not be retried without -retry-infra: %+v", sum)
	}
	if r := s.mustVerify(); r.InfraError != 1 || r.Completed != 7 {
		t.Fatalf("verify %+v", r)
	}
	if sum, _ := s.session(context.Background(), 0, true); sum.Executed != 1 || sum.Completed != 1 {
		t.Fatalf("-retry-infra should re-run exactly the failed trial: %+v", sum)
	}
	if len(s.records()) != 9 {
		t.Fatal("the INFRA_ERROR attempt must be kept next to the retry")
	}
	if r := s.mustVerify(); r.Completed != 8 || r.InfraError != 0 {
		t.Fatalf("verify %+v", r)
	}
}

func TestCampaign_AbortsWhenEnvironmentDrifts(t *testing.T) {
	s := newSetup(t)
	if _, err := s.session(context.Background(), 1, false); err != nil {
		t.Fatal(err)
	}
	s.env.images["payments"] = "sha256:rebuilt-image"
	_, err := s.session(context.Background(), 0, false)
	if !errors.Is(err, errPreflight) || !strings.Contains(err.Error(), "image of payments") {
		t.Fatalf("expected preflight failure naming payments, got %v", err)
	}
	if len(s.records()) != 1 {
		t.Fatal("no trial may run against a drifted environment")
	}
}

func TestCampaign_AbortsMidSessionAndLogsIt(t *testing.T) {
	s := newSetup(t)
	h := s.harness(0, false)
	defer h.Close()
	if err := h.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.env.seedLog = strings.Repeat("e", 64) // controller restarted with another seed
	_, err := h.Run(context.Background())
	if !errors.Is(err, errAborted) {
		t.Fatalf("expected an abort, got %v", err)
	}
	b, _ := os.ReadFile(filepath.Join(s.dir(), attemptsFile))
	if !strings.Contains(string(b), `"campaign_abort"`) || strings.Contains(string(b), `"trial_start"`) {
		t.Fatalf("attempts log should show the abort and no started trial:\n%s", b)
	}
}

func TestCampaign_ChangedConfigCannotResumeExistingCampaign(t *testing.T) {
	s := newSetup(t)
	if _, err := s.session(context.Background(), 1, false); err != nil {
		t.Fatal(err)
	}
	s.cfg.Trials = 3
	if _, err := s.session(context.Background(), 0, false); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("expected identity mismatch, got %v", err)
	}
}

func TestCampaign_PilotRefusesDirtyTreeAndDebugScenarios(t *testing.T) {
	s := newSetup(t)
	s.cfg.Mode = ModePilot
	if _, err := s.session(context.Background(), 0, false); err == nil || !strings.Contains(err.Error(), "not allowed in pilot") {
		t.Fatalf("pilot must refuse debug scenarios, got %v", err)
	}
	s.env.dirty = true
	if _, err := s.session(context.Background(), 0, false); !errors.Is(err, errPreflight) {
		t.Fatalf("pilot must refuse a dirty tree, got %v", err)
	}
}

func TestCampaign_RejectsSomethingElseOnThePort(t *testing.T) {
	s := newSetup(t)
	s.fc.healthStatus = 403 // what macOS AirPlay answers on :7000
	if _, err := s.session(context.Background(), 0, false); !errors.Is(err, errPreflight) {
		t.Fatalf("expected a preflight failure, got %v", err)
	}
	if _, err := os.Stat(s.dir()); err == nil {
		t.Fatal("no campaign directory may be created when the controller is not identified")
	}
}

func TestCampaign_UnconfirmedReductionHasNoFinalSizeAndNoReplays(t *testing.T) {
	s := newSetup(t)
	s.fc.unconfirmed = true
	if _, err := s.session(context.Background(), 1, false); err != nil {
		t.Fatal(err)
	}
	r := s.records()[0]
	if r.Status != StatusCompleted || r.StopReason != "ORIGINAL_NOT_REPRODUCED" || r.Confirmed == nil || *r.Confirmed {
		t.Fatalf("record %+v", r)
	}
	if r.FinalActions != nil {
		t.Fatal("final_actions must be null for an unconfirmed reduction, not the input size")
	}
	if r.Replay == nil || r.Replay.SkippedReason == "" || r.Replay.Total != nil || r.Replay.OriginalFailure != nil {
		t.Fatalf("skipped replays must have null counts, got %+v", r.Replay)
	}
	s.mustVerify()
}

func TestCampaign_PerAcceptedSetSharesReplays(t *testing.T) {
	s := newSetup(t)
	s.cfg.Replay = ReplayPolicy{Policy: ReplayPerAcceptedSet, Count: 4}
	if _, err := s.session(context.Background(), 0, false); err != nil {
		t.Fatal(err)
	}
	owners, shared := 0, 0
	for _, r := range s.records() {
		if r.Replay.Shared {
			shared++
		} else {
			owners++
		}
		if *r.Replay.Total != 4 || r.Replay.GroupID == "" {
			t.Fatalf("replay %+v", r.Replay)
		}
	}
	// 2 scenarios x 2 algorithms = 4 cells; each cell's set is replayed once.
	if owners != 4 || shared != 4 {
		t.Fatalf("owners=%d shared=%d", owners, shared)
	}
	if s.fc.runCalls != 8+4*4 { // 8 parent runs + 4 groups x 4 replays
		t.Fatalf("controller saw %d runs", s.fc.runCalls)
	}
	s.mustVerify()
}

// Replays that do not reproduce, or end in INFRA_ERROR/TIMEOUT, are counted separately.
func TestCampaign_ReplayOutcomesKeptSeparately(t *testing.T) {
	s := newSetup(t)
	s.fc.replayOutcomes = []string{"ORIGINAL_FAILURE", "TIMEOUT", "INAPPLICABLE"}
	if _, err := s.session(context.Background(), 1, false); err != nil {
		t.Fatal(err)
	}
	rp := s.records()[0].Replay
	if *rp.Total != 3 || *rp.OriginalFailure != 1 || rp.ByOutcome["TIMEOUT"] != 1 || rp.ByOutcome["INAPPLICABLE"] != 1 {
		t.Fatalf("replay %+v", rp)
	}
}

func TestCampaign_ExecutionCountMismatchIsFlagged(t *testing.T) {
	s := newSetup(t)
	s.env.metaRowsDelta = -1
	if _, err := s.session(context.Background(), 1, false); err != nil {
		t.Fatal(err)
	}
	r := s.records()[0]
	if r.CandidateRowsMatchBudget == nil || *r.CandidateRowsMatchBudget || len(r.Warnings) == 0 {
		t.Fatalf("mismatch not flagged: %+v", r)
	}
	v, _ := Verify(s.dir())
	if len(v.Problems) == 0 {
		t.Fatal("verify must report the execution count mismatch")
	}
}

func TestCampaign_StandBusyRaceAbsorbedAndCounted(t *testing.T) {
	s := newSetup(t)
	s.fc.busyNext = 2
	if _, err := s.session(context.Background(), 1, false); err != nil {
		t.Fatal(err)
	}
	r := s.records()[0]
	if r.Status != StatusCompleted || r.BusyRetries != 2 {
		t.Fatalf("status=%s busy_retries=%d", r.Status, r.BusyRetries)
	}
}

func TestCampaign_PersistentStandBusyIsInfraError(t *testing.T) {
	s := newSetup(t)
	s.fc.busyNext = 1 << 20
	if _, err := s.session(context.Background(), 1, false); err != nil {
		t.Fatal(err)
	}
	if r := s.records()[0]; r.Status != StatusInfraError || r.ErrorCategory != ErrCatStandBusy {
		t.Fatalf("record %+v", r)
	}
}

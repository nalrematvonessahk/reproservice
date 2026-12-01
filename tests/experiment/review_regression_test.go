package main

// Regression tests for the pre-commit cross-review findings (VERIFICATION.md, DEMO-50
// Phase 1). Each test names the finding it pins down.

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// H2: a campaign recreated under the same name (deleted directory, other out_dir) on the
// same stand used to reuse idempotency keys, so every trial failed DUPLICATE_REQUEST.
func TestReview_RecreatedCampaignDoesNotCollideOnIdempotencyKeys(t *testing.T) {
	s := newSetup(t)
	if _, err := s.session(context.Background(), 2, false); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(s.dir()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.session(context.Background(), 2, false); err != nil {
		t.Fatal(err)
	}
	for _, r := range s.records() {
		if r.Status != StatusCompleted {
			t.Fatalf("recreated campaign trial %s: %s %s", r.TrialID, r.Status, r.ErrorCategory)
		}
	}
}

// H3: the lock used to be per campaign directory, so two campaigns could drive one stand
// at the same time.
func TestReview_SecondCampaignOnTheSameStandIsRefused(t *testing.T) {
	s := newSetup(t)
	h1 := s.harness(0, false)
	if err := h1.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer h1.Close()

	other := *s.cfg
	other.Campaign = "other-campaign"
	h2 := &Harness{cfg: &other, env: s.env, client: NewClient(other.BaseURL), out: h1.out, standLockDir: s.lockDir}
	defer h2.Close()
	err := h2.Prepare(context.Background())
	if err == nil || !strings.Contains(err.Error(), "in use by another harness process") {
		t.Fatalf("expected the stand lock to refuse a second campaign, got %v", err)
	}
	h1.Close()
	if err := h2.Prepare(context.Background()); err != nil {
		t.Fatalf("after the first harness exits the stand must be free: %v", err)
	}
}

// H1: the recorded commit was never tied to the running images.
func TestReview_ImageProvenance(t *testing.T) {
	commit := "c0ffee0000000000000000000000000000000000"
	all := func(v string) map[string]string {
		m := map[string]string{}
		for _, s := range builtServices {
			m[s] = v
		}
		return m
	}
	if p := provenanceOf(commit, all(commit)); p != provenanceMatch {
		t.Fatalf("labelled images: %s", p)
	}
	for name, revs := range map[string]map[string]string{
		"unlabelled":        all(""),
		"default unknown":   all("unknown"),
		"dirty build":       all(commit + dirtySuffix),
		"other commit":      all("deadbeef"),
		"one service stale": func() map[string]string { m := all(commit); m["proxy"] = "deadbeef"; return m }(),
	} {
		p := provenanceOf(commit, revs)
		if p == provenanceMatch {
			t.Fatalf("%s: must not count as provenance match", name)
		}
		for _, m := range []string{ModePilot, ModeOfficial} {
			if err := checkModeEnvironment(m, EnvFingerprint{Commit: commit, Provenance: p}); err == nil {
				t.Fatalf("%s: %s must refuse images not built from the commit", name, m)
			}
		}
		if err := checkModeEnvironment(ModeDebug, EnvFingerprint{Commit: commit, Provenance: p}); err != nil {
			t.Fatalf("%s: debug records provenance but runs: %v", name, err)
		}
	}
}

func TestReview_ProvenanceRecordedOnEveryTrial(t *testing.T) {
	s := newSetup(t)
	s.env.revisions["orders"] = "unknown"
	if _, err := s.session(context.Background(), 1, false); err != nil {
		t.Fatal(err)
	}
	r := s.records()[0]
	if !strings.Contains(r.Provenance, "orders: no source revision label") {
		t.Fatalf("trial record must carry the provenance verdict, got %q", r.Provenance)
	}
}

// M7: a recreated container (same image) went unnoticed mid-campaign.
func TestReview_ContainerRecreationAbortsTheCampaign(t *testing.T) {
	s := newSetup(t)
	if _, err := s.session(context.Background(), 1, false); err != nil {
		t.Fatal(err)
	}
	s.env.containerIDs["postgres-testapp"] = "cid-recreated"
	_, err := s.session(context.Background(), 0, false)
	if !errors.Is(err, errPreflight) || !strings.Contains(err.Error(), "container of postgres-testapp was recreated") {
		t.Fatalf("expected recreation drift, got %v", err)
	}
}

// M2: requests other than /reduce had no timeout, so a hung controller hung the harness
// forever without any record.
func TestReview_HungControllerBecomesARecordedTimeout(t *testing.T) {
	s := newSetup(t)
	s.fc.hangScenarios = true
	h := s.harness(1, false)
	h.client.reqTimeout = 300 * time.Millisecond
	defer h.Close()
	if err := h.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { h.Run(context.Background()); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("harness hung on an unresponsive controller")
	}
	r := s.records()[0]
	if r.Status != StatusInfraError || r.ErrorCategory != ErrCatHTTPTimeout {
		t.Fatalf("got %s %s (%s)", r.Status, r.ErrorCategory, r.Error)
	}
}

// M3: a reduction that stopped with INFRA_ERROR or CANCELLED was recorded as a COMPLETED
// trial and could not be retried.
func TestReview_AbortedReductionIsInfraErrorWithDataKept(t *testing.T) {
	for stop, cat := range map[string]string{"INFRA_ERROR": ErrCatReducerInfra, "CANCELLED": ErrCatReductionCancel} {
		t.Run(stop, func(t *testing.T) {
			s := newSetup(t)
			s.fc.reduceStop = stop
			if _, err := s.session(context.Background(), 1, false); err != nil {
				t.Fatal(err)
			}
			r := s.records()[0]
			if r.Status != StatusInfraError || r.ErrorCategory != cat {
				t.Fatalf("got %s %s", r.Status, r.ErrorCategory)
			}
			if r.StopReason != stop || r.RunsUsed == nil || r.ReductionID == "" {
				t.Fatal("the reduction data must be kept on the record")
			}
			if r.Replay == nil || r.Replay.Total != nil || r.Replay.SkippedReason == "" {
				t.Fatalf("no replays for an aborted reduction: %+v", r.Replay)
			}
			s.fc.reduceStop = ""
			if sum, _ := s.session(context.Background(), 1, true); sum.Completed != 1 {
				t.Fatalf("-retry-infra must re-run it: %+v", sum)
			}
			s.mustVerify()
		})
	}
}

// M4: "parent run did not reproduce" was handled by a hidden default; it is now an
// explicit, identity-pinned config choice.
func TestReview_ParentNotReproducedPolicy(t *testing.T) {
	run := func(policy string) (*setup, []TrialRecord) {
		s := newSetup(t)
		s.cfg.ParentNotReproduced = policy
		s.cfg.Trials = 1
		if _, err := s.session(context.Background(), 0, false); err != nil {
			t.Fatal(err)
		}
		s.mustVerify()
		return s, s.records()
	}
	s, recs := run(ParentRecordOnly)
	for _, r := range recs {
		isB := r.ScenarioID == "dbg-b" // no "drop" intervention: the fake parent run PASSes
		if isB != (r.ReductionSkipped != "") {
			t.Fatalf("%s: reduction_skipped=%q", r.TrialID, r.ReductionSkipped)
		}
		if isB && (r.ReductionID != "" || r.RunsUsed != nil || r.Replay.Total != nil || r.Status != StatusCompleted) {
			t.Fatalf("record_only must start no reduction and report no counts: %+v", r)
		}
	}
	if s.fc.reduceCalls != 2 {
		t.Fatalf("record_only: %d reductions, want 2 (only dbg-a)", s.fc.reduceCalls)
	}
	s, _ = run(ParentReduce)
	if s.fc.reduceCalls != 4 {
		t.Fatalf("reduce: %d reductions, want 4", s.fc.reduceCalls)
	}
}

// M9: an interrupted harness left the run it was waiting for executing on the stand.
func TestReview_InterruptCancelsTheRunInFlight(t *testing.T) {
	s := newSetup(t)
	s.fc.runsStayRunning = true
	ctx, cancel := context.WithCancel(context.Background())
	h := s.harness(1, false)
	defer h.Close()
	if err := h.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	go func() { time.Sleep(400 * time.Millisecond); cancel() }()
	h.Run(ctx)
	r := s.records()[0]
	if r.Status != StatusInterrupted || r.ParentRunID == "" {
		t.Fatalf("record %+v", r)
	}
	s.fc.mu.Lock()
	defer s.fc.mu.Unlock()
	if len(s.fc.cancelled) == 0 || s.fc.cancelled[0] != r.ParentRunID {
		t.Fatalf("the parent run %s must be cancelled on interrupt, cancelled=%v", r.ParentRunID, s.fc.cancelled)
	}
}

// L4: interrupted/killed attempts were only counted; verify now lists them.
func TestReview_VerifyListsUnfinishedAttempts(t *testing.T) {
	s := newSetup(t)
	h := s.harness(0, false)
	if err := h.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := h.plan[0].TrialID
	appendJSONL(filepath.Join(s.dir(), attemptsFile), AttemptEvent{Event: "trial_start", TrialID: first, Attempt: 1, At: time.Now()})
	h.Close()
	if _, err := s.session(context.Background(), 0, false); err != nil {
		t.Fatal(err)
	}
	r := s.mustVerify()
	if len(r.Unfinished) != 1 || !strings.Contains(r.Unfinished[0], first+" a1: started, no record") {
		t.Fatalf("unfinished %v", r.Unfinished)
	}
}

// Replay sharing must never mix scenarios, algorithms or sets; verify rejects a record
// pointing at a foreign group.
func TestReview_VerifyRejectsForeignReplayGroup(t *testing.T) {
	s := newSetup(t)
	s.cfg.Replay = ReplayPolicy{Policy: ReplayPerAcceptedSet, Count: 2}
	if _, err := s.session(context.Background(), 0, false); err != nil {
		t.Fatal(err)
	}
	s.mustVerify()
	p := filepath.Join(s.dir(), trialsFile)
	b, _ := os.ReadFile(p)
	recs := s.records()
	var a, other string
	for _, r := range recs {
		if r.ScenarioID == "dbg-a" && r.Algorithm == "ddmin" && a == "" {
			a = r.Replay.GroupID
		}
		if r.ScenarioID == "dbg-a" && r.Algorithm == "dependency_aware" && other == "" {
			other = r.Replay.GroupID
		}
	}
	os.WriteFile(p, []byte(strings.Replace(string(b), `"group_id":"`+a+`"`, `"group_id":"`+other+`"`, 1)), 0o644)
	expectProblem(t, s.dir(), "does not belong to this scenario/algorithm/set")
}

// M6: GitState with the real git binary: repository-root requirement, untracked files,
// output directory excluded, output directory outside the repository allowed.
func TestReview_ShellGitState(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.email=t@example.invalid", "-c", "user.name=t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q")
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("a"), 0o644)
	git("add", ".")
	git("commit", "-q", "-m", "init")
	env := shellEnv{timeout: 10 * time.Second}

	t.Chdir(repo)
	commit, dirty, err := env.GitState("out")
	if err != nil || dirty || len(commit) != 40 {
		t.Fatalf("clean repo: %s %v %v", commit, dirty, err)
	}
	os.MkdirAll(filepath.Join(repo, "out", "debug"), 0o755)
	os.WriteFile(filepath.Join(repo, "out", "debug", "x.json"), []byte("{}"), 0o644)
	if _, dirty, _ := env.GitState("out"); dirty {
		t.Fatal("files in the output directory must not make the tree dirty")
	}
	if _, _, err := env.GitState(t.TempDir()); err != nil {
		t.Fatalf("an output directory outside the repository must be accepted: %v", err)
	}
	os.WriteFile(filepath.Join(repo, "new.txt"), []byte("n"), 0o644)
	if _, dirty, _ := env.GitState("out"); !dirty {
		t.Fatal("an untracked file must make the tree dirty")
	}
	if rev, _ := sourceRevision(env, "out"); rev != commit+dirtySuffix {
		t.Fatalf("revision of a dirty tree: %s", rev)
	}
	os.Mkdir(filepath.Join(repo, "sub"), 0o755)
	t.Chdir(filepath.Join(repo, "sub"))
	if _, _, err := env.GitState("out"); err == nil || !strings.Contains(err.Error(), "repository root") {
		t.Fatalf("running from a subdirectory must be refused, got %v", err)
	}
}

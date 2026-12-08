package main

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// replayOnly turns the default setup into an NFR03 replay-only campaign of one scenario
// with two interventions (a-drop, a-decoy).
func replayOnly(t *testing.T, n int) *setup {
	s := newSetup(t)
	s.cfg.Scenarios = s.cfg.Scenarios[:1]
	s.cfg.Algorithms, s.cfg.Trials, s.cfg.ParentNotReproduced = nil, 0, ""
	s.cfg.Replay = ReplayPolicy{Policy: ReplayOriginalSet, Count: n}
	return s
}

func (s *setup) summary() ReproSummary {
	s.t.Helper()
	sum, err := Summarize(s.dir())
	if err != nil {
		s.t.Fatal(err)
	}
	return sum
}

func TestReplayOnlyConfig(t *testing.T) {
	s := replayOnly(t, 30)
	if err := s.cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(c *Config){
		"algorithms":    func(c *Config) { c.Algorithms = []string{"ddmin"} },
		"trials":        func(c *Config) { c.Trials = 1 },
		"parent policy": func(c *Config) { c.ParentNotReproduced = ParentReduce },
		"two scenarios": func(c *Config) { c.Scenarios = append(c.Scenarios, "other.json") },
		"count":         func(c *Config) { c.Replay.Count = 0 },
	} {
		c := *s.cfg
		mutate(&c)
		if c.Validate() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestReplayOnly_RunsTheFullSetNTimesWithoutReduction(t *testing.T) {
	s := replayOnly(t, 5)
	sum, err := s.session(context.Background(), 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Executed != 5 || sum.Completed != 5 {
		t.Fatalf("summary %+v", sum)
	}
	if s.fc.reduceCalls != 0 || s.fc.runCalls != 5 {
		t.Fatalf("reductions %d runs %d", s.fc.reduceCalls, s.fc.runCalls)
	}
	ids := map[string]bool{}
	for _, r := range s.records() {
		rp := r.Replay
		if rp == nil || len(rp.RunIDs) != 1 || rp.Outcome != "ORIGINAL_FAILURE" || rp.RunWallMs == nil {
			t.Fatalf("record %+v / %+v", r, rp)
		}
		if !sameSet(rp.ReplayedSet, []string{"a-drop", "a-decoy"}) {
			t.Fatalf("replayed %v", rp.ReplayedSet)
		}
		if r.ParentRunID != "" || r.ReductionID != "" || r.Provenance != provenanceMatch {
			t.Fatalf("record %+v", r)
		}
		ids[rp.RunIDs[0]] = true
		for _, f := range []string{"version.json", "run.json", "export.json", "host.json"} {
			if _, err := os.Stat(filepath.Join(attemptDir(s.dir(), r.TrialID, 1), f)); err != nil {
				t.Fatalf("%s: raw file %s missing", r.TrialID, f)
			}
		}
	}
	if len(ids) != 5 {
		t.Fatalf("run ids %v", ids)
	}
	if r := s.mustVerify(); r.Completed != 5 {
		t.Fatalf("verify %+v", r)
	}
	got := s.summary()
	if got.Planned != 5 || got.OriginalFailure != 5 || got.NotStarted != 0 || got.Target != TargetNotApplicable {
		t.Fatalf("summary %+v", got)
	}
}

func TestReplayOnly_CountsEveryOutcomeSeparately(t *testing.T) {
	s := replayOnly(t, 7)
	s.fc.replayOutcomes = []string{"ORIGINAL_FAILURE", "PASS", "OTHER_FAILURE", "TIMEOUT", "INAPPLICABLE", "INFRA_ERROR", "ORIGINAL_FAILURE"}
	sum, err := s.session(context.Background(), 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Executed != 7 || sum.Completed != 6 || sum.InfraError != 1 {
		t.Fatalf("summary %+v", sum)
	}
	got := s.summary()
	want := map[string]int{"ORIGINAL_FAILURE": 2, "PASS": 1, "OTHER_FAILURE": 1, "TIMEOUT": 1, "INAPPLICABLE": 1, "INFRA_ERROR": 1, "CANCELLED": 0, "INTERRUPTED": 0}
	for k, v := range want {
		if got.ByOutcome[k] != v {
			t.Errorf("%s = %d, want %d", k, got.ByOutcome[k], v)
		}
	}
	// the infrastructure failure stays in the denominator
	if got.Rate == nil || math.Abs(*got.Rate-2.0/7) > 1e-9 {
		t.Fatalf("rate %v", got.Rate)
	}
	if len(got.Attempts) != 7 || got.Attempts[5].Outcome != "INFRA_ERROR" || got.Attempts[5].RunID == "" || got.Attempts[5].ErrorCategory != ErrCatReplayInfra {
		t.Fatalf("attempts %+v", got.Attempts)
	}
	s.mustVerify()
}

// No attempt is ever run a second time: not after an infrastructure error, not after an
// interruption, not after a killed process.
func TestReplayOnly_NeverReplacesAnAttempt(t *testing.T) {
	s := replayOnly(t, 4)
	s.fc.replayOutcomes = []string{"INFRA_ERROR", "ORIGINAL_FAILURE"}
	if _, err := s.session(context.Background(), 1, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.session(context.Background(), 0, true); err == nil || !strings.Contains(err.Error(), "retry-infra") {
		t.Fatalf("-retry-infra must be refused, got %v", err)
	}
	// attempt 2 was started by a process that was killed before writing a record
	if err := appendJSONL(filepath.Join(s.dir(), attemptsFile), AttemptEvent{Event: "trial_start", TrialID: "unit.dbg-a.original.t02", Attempt: 1, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	// attempt 3 is interrupted while its run is still executing
	s.fc.runsStayRunning = true
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()
	s.session(ctx, 0, false)
	s.fc.runsStayRunning = false
	sum, err := s.session(context.Background(), 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Skipped != 3 || sum.Executed != 1 {
		t.Fatalf("resume %+v", sum)
	}
	if s.fc.runCalls != 3 { // t01, t03, t04
		t.Fatalf("controller saw %d runs", s.fc.runCalls)
	}
	got := s.summary()
	if got.NotStarted != 0 || got.ByOutcome["INFRA_ERROR"] != 1 || got.ByOutcome["INTERRUPTED"] != 2 || got.ByOutcome["ORIGINAL_FAILURE"] != 1 {
		t.Fatalf("summary %+v", got.ByOutcome)
	}
	s.mustVerify()
}

func TestReplayOnly_IncompleteCampaignHasNoRate(t *testing.T) {
	s := replayOnly(t, 3)
	if _, err := s.session(context.Background(), 2, false); err != nil {
		t.Fatal(err)
	}
	got := s.summary()
	if got.NotStarted != 1 || got.Rate != nil || got.Wilson95 != nil {
		t.Fatalf("summary %+v", got)
	}
}

func TestReplayOnly_EnvironmentDriftAborts(t *testing.T) {
	s := replayOnly(t, 3)
	if _, err := s.session(context.Background(), 1, false); err != nil {
		t.Fatal(err)
	}
	s.env.containerIDs["payments"] = "recreated"
	if _, err := s.session(context.Background(), 0, false); err == nil {
		t.Fatal("drift accepted")
	}
	if s.fc.runCalls != 1 {
		t.Fatalf("%d runs", s.fc.runCalls)
	}
}

func TestReplayOnly_VerifyDetectsASecondAttempt(t *testing.T) {
	s := replayOnly(t, 2)
	if _, err := s.session(context.Background(), 0, false); err != nil {
		t.Fatal(err)
	}
	if err := appendJSONL(filepath.Join(s.dir(), attemptsFile), AttemptEvent{Event: "trial_start", TrialID: "unit.dbg-a.original.t01", Attempt: 2, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	r, err := Verify(s.dir())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Problems) == 0 {
		t.Fatal("second attempt not reported")
	}
}

func TestWilson95(t *testing.T) {
	for _, c := range []struct {
		k, n   int
		lo, hi float64
	}{{27, 30, 0.7438, 0.9654}, {30, 30, 0.8865, 1}, {0, 30, 0, 0.1135}} {
		lo, hi := wilson95(c.k, c.n)
		if math.Abs(lo-c.lo) > 5e-4 || math.Abs(hi-c.hi) > 5e-4 {
			t.Errorf("%d/%d: [%.4f, %.4f]", c.k, c.n, lo, hi)
		}
	}
}

func TestNFR03Target(t *testing.T) {
	for _, c := range []struct {
		mode               string
		planned, of, unrun int
		want               string
	}{
		{ModeOfficial, 30, 27, 0, TargetMet},
		{ModeOfficial, 30, 26, 0, TargetNotMet},
		{ModeOfficial, 30, 29, 1, TargetIncomplete},
		{ModeOfficial, 10, 10, 0, TargetNotApplicable},
		{ModePilot, 30, 30, 0, TargetNotApplicable},
		{ModeDebug, 30, 30, 0, TargetNotApplicable},
	} {
		if got := nfr03Target(c.mode, c.planned, c.of, c.unrun); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
}

// The shipped NFR03 configs must stay loadable; the official one replays 30 times.
func TestShippedNFR03Configs(t *testing.T) {
	for file, want := range map[string]struct {
		mode  string
		count int
	}{"configs/nfr03-smoke.json": {ModeDebug, 3}, "configs/nfr03-s1.json": {ModeOfficial, 30}} {
		c, err := LoadConfig(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Validate(); err != nil {
			t.Fatal(err)
		}
		if c.Mode != want.mode || c.Replay.Count != want.count || c.Replay.Policy != ReplayOriginalSet {
			t.Fatalf("%s: %+v", file, c)
		}
	}
}

// The official S1 file: the debug scenario's drop without its decoy, pinned to the real
// seed, with image digests left for the controller to pin (FR07).
func TestOfficialS1Scenario(t *testing.T) {
	scs, err := loadScenarios([]string{"scenarios/s1-lost-payment-response.json", "scenarios/debug-drop-decoy.json"})
	if err != nil {
		t.Fatal(err)
	}
	s1, debug := scs[0], scs[1]
	seed, err := os.ReadFile("../../deploy/sql/seed.sql")
	if err != nil {
		t.Fatal(err)
	}
	if st, err := checkScenarioAdmission(ModeOfficial, s1, sha256Hex(seed)); err != nil || st != SeedVerified {
		t.Fatalf("admission %s %v", st, err)
	}
	p := s1.Parsed
	if p.InvariantID != "payment_exactly_once" || len(p.Interventions) != 1 || len(p.Environment.ImageDigests) != 0 ||
		p.Environment.CheckoutTimeoutMs != 15000 || p.Environment.ComposeProfile != "orders-demo" {
		t.Fatalf("scenario %+v", p)
	}
	got, from := p.Interventions[0], debug.Parsed.Interventions[0]
	want := from.Selector
	want.LogicalOperation = "checkout-001"
	if got.Selector != want || got.Action != from.Action || got.Action.Type != "drop_response_after_success" || len(got.DependsOn) != 0 {
		t.Fatalf("intervention %+v, debug source %+v", got, from)
	}
}

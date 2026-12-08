package main

// Replay-only campaigns (replay.policy "original_set", DEMO-43 / NFR03): the scenario's
// full intervention set is run replay.count times and nothing is reduced. Every planned
// replay is one trial with its own record, preflight and raw files, and is attempted at
// most once: whatever happens to it, it is never run again.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"
)

// originalLabel stands in the plan and trial IDs where reduction campaigns have an algorithm.
const originalLabel = "original"

const (
	outcomeOriginal    = "ORIGINAL_FAILURE"
	outcomeInfra       = "INFRA_ERROR"
	outcomeCancelled   = "CANCELLED"
	outcomeInterrupted = "INTERRUPTED"
)

// reproOutcomes are the categories of the summary; all are reported, including zeros.
var reproOutcomes = []string{outcomeOriginal, "PASS", "OTHER_FAILURE", "TIMEOUT", "INAPPLICABLE", outcomeInfra, outcomeCancelled, outcomeInterrupted}

const (
	ErrCatReplayInfra     = "REPLAY_RUN_INFRA_ERROR"
	ErrCatReplayCancelled = "REPLAY_RUN_CANCELLED"
)

var (
	errReplayInfra     = errors.New("replay run ended in INFRA_ERROR")
	errReplayCancelled = errors.New("replay run was cancelled")
)

const eventClosingCheckFailed = "closing_check_failed"

var replayOnlyRules = []string{
	"replay-only: each trial is one run of the scenario's full intervention set; no parent run and no reduction",
	"each planned replay is attempted at most once: INFRA_ERROR, INTERRUPTED and killed attempts are never re-run or replaced",
	"every run is reset by the controller; a 409 STAND_BUSY (no run was created) is retried and counted in stand_busy_retries",
	"NFR03 rate = ORIGINAL_FAILURE / planned replays, with every other outcome in the denominator; no rate while a replay is not started",
	"before every replay: controller identity, running services, container IDs, image IDs, seed hashes and Git commit must equal the manifest, else the campaign aborts",
	"pilot/official: clean Git tree and images labelled with the recorded commit (image provenance 'match')",
	"after a session's last replay the same environment checks run again; a failure is recorded and fails verify",
	"pilot/official: the controller's STAND_IMAGE_DIGESTS must name the images every stand service runs (FR07)",
	"one harness process per stand (stand lock) and per campaign (campaign lock)",
}

// replayOnlyTrial performs one replay and fills rec.Replay. The run ID is recorded as
// soon as the run exists, so a failed attempt can still be traced on the controller.
func (h *Harness) replayOnlyTrial(ctx context.Context, rec *TrialRecord, sc Scenario, e PlanEntry, attempt int, save func(string, []byte)) error {
	set := make([]string, 0, len(sc.Parsed.Interventions))
	for _, iv := range sc.Parsed.Interventions {
		set = append(set, iv.ID)
	}
	sum := &ReplaySummary{Policy: ReplayOriginalSet, Count: 1, ReplayedSet: set}
	rec.Replay = sum

	vid, raw, err := h.client.CreateVersion(ctx, sc.Bytes)
	save("version.json", raw)
	if err != nil {
		return fmt.Errorf("create scenario version: %w", err)
	}
	rec.VersionID = vid
	id, err := h.client.CreateRun(ctx, vid, fmt.Sprintf("%s/%s/a%d/original", h.manifest.CampaignUID, e.TrialID, attempt), set)
	if err != nil {
		return fmt.Errorf("start replay run: %w", err)
	}
	sum.RunIDs = []string{id}
	v, raw, err := h.client.WaitRun(ctx, id, time.Duration(h.cfg.RunTimeoutSeconds)*time.Second)
	save("run.json", raw)
	if !v.CreatedAt.IsZero() && terminalState(v.State) {
		ms := v.UpdatedAt.Sub(v.CreatedAt).Milliseconds()
		sum.RunWallMs = &ms
	}
	if err != nil {
		return fmt.Errorf("replay run %s: %w", id, err)
	}
	if exp, err := h.client.Export(ctx, id); err == nil {
		save("export.json", exp)
	} else {
		rec.Warnings = append(rec.Warnings, "export: "+err.Error())
	}
	switch v.State {
	case "INFRA_ERROR":
		return fmt.Errorf("%w: %s", errReplayInfra, v.StopReason)
	case "CANCELLED":
		return errReplayCancelled
	}
	if !sameSet(v.ActiveIDs, set) {
		return fmt.Errorf("run %s executed interventions %v, not the full set %v", id, v.ActiveIDs, set)
	}
	if v.Outcome == "" {
		return fmt.Errorf("run %s completed without an outcome", id)
	}
	total, of := 1, 0
	if v.Outcome == outcomeOriginal {
		of = 1
	}
	sum.Total, sum.OriginalFailure = &total, &of
	sum.Outcome, sum.Detail, sum.ByOutcome = v.Outcome, v.StopReason, map[string]int{v.Outcome: 1}
	return nil
}

// failedOutcome is the summary category of an attempt that produced no verdict.
func failedOutcome(status, category string) string {
	switch {
	case status == StatusInterrupted:
		return outcomeInterrupted
	case category == ErrCatReplayCancelled:
		return outcomeCancelled
	default:
		return outcomeInfra
	}
}

// verifyReplayRecord checks one record of a replay-only campaign.
func verifyReplayRecord(dir string, rec *TrialRecord, bad func(string, ...any)) {
	id, a := rec.TrialID, rec.Attempt
	rp := rec.Replay
	if rec.ParentRunID != "" || rec.ReductionID != "" || rec.RunsUsed != nil {
		bad("%s a%d: a replay-only record must not contain a parent run or reduction", id, a)
	}
	if rp == nil || len(rp.ReplayedSet) != rec.InitialActions {
		bad("%s a%d: the full intervention set is not recorded", id, a)
		return
	}
	if rec.Status != StatusCompleted {
		if rp.Total != nil || rp.OriginalFailure != nil || rp.Outcome != failedOutcome(rec.Status, rec.ErrorCategory) {
			bad("%s a%d: a %s attempt must not carry a verdict", id, a, rec.Status)
		}
		return
	}
	if len(rp.RunIDs) != 1 || rp.Total == nil || *rp.Total != 1 || rp.OriginalFailure == nil ||
		rp.Outcome == "" || (*rp.OriginalFailure == 1) != (rp.Outcome == outcomeOriginal) {
		bad("%s a%d: replay result is incomplete or inconsistent", id, a)
		return
	}
	var v RunView
	b, err := os.ReadFile(filepath.Join(attemptDir(dir, id, a), "run.json"))
	if err != nil || json.Unmarshal(b, &v) != nil {
		bad("%s a%d: COMPLETED without a readable raw run.json", id, a)
		return
	}
	if v.RunID != rp.RunIDs[0] || v.Outcome != rp.Outcome {
		bad("%s a%d: record differs from the raw run.json", id, a)
	}
}

// verifyReplayCampaign checks what only the campaign as a whole shows.
func verifyReplayCampaign(dir string, st *campaignState, bad func(string, ...any)) error {
	owner := map[string]string{}
	for id, t := range st.trials {
		for _, rec := range t.records {
			if rec.Replay == nil {
				continue
			}
			for _, run := range rec.Replay.RunIDs {
				if other, dup := owner[run]; dup && other != id {
					bad("run %s is used by more than one replay (%s, %s)", run, other, id)
				}
				owner[run] = id
			}
		}
	}
	_, err := readJSONL(filepath.Join(dir, attemptsFile), func(b []byte) error {
		var ev AttemptEvent
		if err := json.Unmarshal(b, &ev); err != nil {
			return err
		}
		if ev.Event == eventClosingCheckFailed {
			bad("the environment check after the last replay failed: %s", ev.Reason)
		}
		return nil
	})
	return err
}

// ReproAttempt is one planned replay as it ended.
type ReproAttempt struct {
	Seq           int    `json:"seq"`
	TrialID       string `json:"trial_id"`
	RunID         string `json:"run_id,omitempty"`
	Outcome       string `json:"outcome"`
	ErrorCategory string `json:"error_category,omitempty"`
	Error         string `json:"error,omitempty"`
	RunWallMs     *int64 `json:"run_wall_ms"`
	AttemptWallMs *int64 `json:"attempt_wall_ms"` // null: the process was killed
}

// NFR03 target states.
const (
	TargetMet           = "MET"
	TargetNotMet        = "NOT_MET"
	TargetIncomplete    = "INCOMPLETE"
	TargetNotApplicable = "NOT_APPLICABLE" // not an official 30-replay campaign
	TargetInvalid       = "INVALID"        // verify reports integrity problems
)

const (
	nfr03Replays = 30
	nfr03Minimum = 27
)

func nfr03Target(mode string, planned, originalFailure, notStarted int) string {
	switch {
	case mode != ModeOfficial || planned != nfr03Replays:
		return TargetNotApplicable
	case notStarted > 0:
		return TargetIncomplete
	case originalFailure >= nfr03Minimum:
		return TargetMet
	default:
		return TargetNotMet
	}
}

// wilson95 is the Wilson score interval for k successes in n trials at 95%.
func wilson95(k, n int) (lo, hi float64) {
	const z = 1.959963984540054
	p, nn := float64(k)/float64(n), float64(n)
	den := 1 + z*z/nn
	mid := (p + z*z/(2*nn)) / den
	half := z / den * math.Sqrt(p*(1-p)/nn+z*z/(4*nn*nn))
	return math.Max(0, mid-half), math.Min(1, mid+half)
}

// ReproSummary is the NFR03 view of a replay-only campaign, derived from its records.
type ReproSummary struct {
	Campaign       string `json:"campaign"`
	Mode           string `json:"mode"`
	ScenarioID     string `json:"scenario_id"`
	ScenarioSHA256 string `json:"scenario_sha256"`
	Commit         string `json:"commit"`
	StandDigest    string `json:"stand_digest"`
	SeedSHA256     string `json:"seed_sha256"`
	Provenance     string `json:"image_provenance"`
	// StandImageDigests is the FR07 environment the controller declared.
	StandImageDigests map[string]string `json:"stand_image_digests,omitempty"`
	IntegrityProblems int               `json:"integrity_problems"`
	Planned           int               `json:"planned"`
	NotStarted        int               `json:"not_started"`
	OriginalFailure   int               `json:"original_failure"`
	ByOutcome         map[string]int    `json:"by_outcome"`
	Rate              *float64          `json:"rate"`      // null while incomplete
	Wilson95          *[2]float64       `json:"wilson_95"` // null while incomplete
	Target            string            `json:"nfr03_target"`
	Attempts          []ReproAttempt    `json:"attempts"`
}

// Summarize reads a replay-only campaign directory. It does not touch the stand.
func Summarize(dir string) (ReproSummary, error) {
	var s ReproSummary
	b, err := os.ReadFile(filepath.Join(dir, manifestFile))
	if err != nil {
		return s, fmt.Errorf("read manifest: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return s, fmt.Errorf("parse manifest: %w", err)
	}
	if m.Identity.Replay.Policy != ReplayOriginalSet || len(m.Identity.Scenarios) != 1 {
		return s, fmt.Errorf("%s is not a replay-only (%s) campaign", dir, ReplayOriginalSet)
	}
	st, err := loadState(dir)
	if err != nil {
		return s, err
	}
	sc := m.Identity.Scenarios[0]
	s = ReproSummary{Campaign: m.Identity.Campaign, Mode: m.Identity.Mode, ScenarioID: sc.ID, ScenarioSHA256: sc.SHA256,
		Commit: m.Environment.Commit, StandDigest: m.Environment.StandDigest, SeedSHA256: m.Environment.SeedSHA256,
		Provenance: m.Environment.Provenance, StandImageDigests: m.Environment.StandImageDigests, Planned: len(m.Plan), ByOutcome: map[string]int{}}
	for _, o := range reproOutcomes {
		s.ByOutcome[o] = 0
	}
	for _, e := range m.Plan {
		t := st.trials[e.TrialID]
		if t == nil || t.lastStart == 0 {
			s.NotStarted++
			continue
		}
		// The first attempt is the result; verify reports any later one as a problem.
		a := ReproAttempt{Seq: e.Seq, TrialID: e.TrialID}
		if rec := t.records[1]; rec == nil {
			a.Outcome, a.Error = outcomeInterrupted, "started, no record (process killed)"
		} else {
			wall := rec.TrialWallMs
			a.AttemptWallMs, a.ErrorCategory, a.Error = &wall, rec.ErrorCategory, rec.Error
			if rp := rec.Replay; rp != nil {
				a.Outcome, a.RunWallMs = rp.Outcome, rp.RunWallMs
				if len(rp.RunIDs) > 0 {
					a.RunID = rp.RunIDs[0]
				}
			}
			if a.Outcome == "" {
				a.Outcome = outcomeInfra
			}
		}
		s.ByOutcome[a.Outcome]++
		s.Attempts = append(s.Attempts, a)
	}
	s.OriginalFailure = s.ByOutcome[outcomeOriginal]
	if s.NotStarted == 0 && s.Planned > 0 {
		rate := float64(s.OriginalFailure) / float64(s.Planned)
		lo, hi := wilson95(s.OriginalFailure, s.Planned)
		s.Rate, s.Wilson95 = &rate, &[2]float64{lo, hi}
	}
	s.Target = nfr03Target(s.Mode, s.Planned, s.OriginalFailure, s.NotStarted)
	report, err := Verify(dir)
	if err != nil {
		return s, err
	}
	if s.IntegrityProblems = len(report.Problems); s.IntegrityProblems > 0 {
		s.Target = TargetInvalid
	}
	return s, nil
}

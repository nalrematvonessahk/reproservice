package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
)

// VerifyReport is the result of an integrity check of a campaign directory.
type VerifyReport struct {
	Planned, Completed, InfraError, Interrupted, NotStarted, Attempts int
	Problems                                                          []string
	// Unfinished lists every attempt that produced no COMPLETED record (interrupted,
	// killed, infrastructure error), so they stay visible in the audit, not just counted.
	Unfinished []string
}

// Verify checks a campaign directory without touching the stand: the manifest is
// self-consistent, every record belongs to the plan and to a started attempt, raw files
// exist, nothing is duplicated, and recorded counts agree with each other.
func Verify(dir string) (VerifyReport, error) {
	var r VerifyReport
	bad := func(format string, a ...any) { r.Problems = append(r.Problems, fmt.Sprintf(format, a...)) }

	b, err := os.ReadFile(filepath.Join(dir, manifestFile))
	if err != nil {
		return r, fmt.Errorf("read manifest: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return r, fmt.Errorf("parse manifest: %w", err)
	}
	if m.Identity.Hash() != m.IdentityHash {
		bad("manifest identity hash does not match its identity (edited manifest?)")
	}
	ids := make([]string, len(m.Identity.Scenarios))
	for i, s := range m.Identity.Scenarios {
		ids[i] = s.ID
	}
	plan, err := planFor(m.Identity, ids)
	if err != nil {
		bad("plan: %v", err)
	}
	inPlan := map[string]PlanEntry{}
	for _, e := range plan {
		inPlan[e.TrialID] = e
	}
	if len(plan) != len(m.Plan) {
		bad("manifest plan has %d entries, identity implies %d", len(m.Plan), len(plan))
	}
	for i := range m.Plan {
		if i < len(plan) && (m.Plan[i].TrialID != plan[i].TrialID || m.Plan[i].Seq != plan[i].Seq) {
			bad("manifest plan entry %d (%s) differs from the identity's plan (%s)", i+1, m.Plan[i].TrialID, plan[i].TrialID)
			break
		}
	}
	r.Planned = len(plan)
	scenarioSHA := map[string]string{}
	for _, s := range m.Identity.Scenarios {
		scenarioSHA[s.ID] = s.SHA256
	}

	st, err := loadState(dir)
	if err != nil {
		return r, err
	}
	for f, n := range st.corruptLines {
		if n > 0 {
			bad("%s: %d line(s) are not valid JSON (torn write?)", f, n)
		}
	}
	for _, id := range st.duplicateFinal {
		bad("%s: more than one COMPLETED record", id)
	}

	trialIDs := make([]string, 0, len(st.trials))
	for id := range st.trials {
		trialIDs = append(trialIDs, id)
	}
	sort.Strings(trialIDs)
	for _, id := range trialIDs {
		t := st.trials[id]
		e, ok := inPlan[id]
		if !ok {
			bad("%s: not in the campaign plan", id)
			continue
		}
		if m.Identity.Replay.Policy == ReplayOriginalSet && t.lastStart > 1 {
			bad("%s: %d attempts; a replay-only trial is attempted at most once", id, t.lastStart)
		}
		for a := 1; a <= t.lastStart; a++ {
			if !t.started[a] {
				bad("%s: attempt %d missing (attempts must be numbered 1..n)", id, a)
			}
		}
		attempts := make([]int, 0, len(t.records))
		for a := range t.records {
			attempts = append(attempts, a)
		}
		sort.Ints(attempts)
		for _, a := range attempts {
			rec := t.records[a]
			if !t.started[a] {
				bad("%s a%d: record without a trial_start event", id, a)
			}
			verifyRecord(dir, m, e, scenarioSHA[e.ScenarioID], rec, st, bad)
		}
		for a := 1; a <= t.lastStart; a++ {
			switch rec := t.records[a]; {
			case rec == nil && t.started[a]:
				r.Unfinished = append(r.Unfinished, fmt.Sprintf("%s a%d: started, no record (process killed); raw files: %s", id, a, rawListing(attemptDir(dir, id, a))))
			case rec != nil && rec.Status != StatusCompleted:
				r.Unfinished = append(r.Unfinished, fmt.Sprintf("%s a%d: %s %s (parent run %s, reduction %s)", id, a, rec.Status, rec.ErrorCategory, orDash(rec.ParentRunID), orDash(rec.ReductionID)))
			}
		}
		r.Attempts += len(t.started) // includes attempts killed before writing a record
		if t.lastStart == 0 {
			continue
		}
		switch _, status := t.latest(); {
		case hasCompleted(t):
			r.Completed++
		case status == StatusInfraError:
			r.InfraError++
		default: // explicit INTERRUPTED record, or started without any record
			r.Interrupted++
		}
	}
	r.NotStarted = r.Planned - r.Completed - r.InfraError - r.Interrupted
	if m.Identity.Replay.Policy == ReplayOriginalSet {
		if err := verifyReplayCampaign(dir, st, bad); err != nil {
			return r, err
		}
	}
	return r, nil
}

func rawListing(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) == 0 {
		return "none"
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return fmt.Sprint(names)
}

func hasCompleted(t *trialState) bool {
	for _, rec := range t.records {
		if rec.Status == StatusCompleted {
			return true
		}
	}
	return false
}

func verifyRecord(dir string, m Manifest, e PlanEntry, scenarioSHA string, rec *TrialRecord, st *campaignState, bad func(string, ...any)) {
	id, a := rec.TrialID, rec.Attempt
	switch rec.Status {
	case StatusCompleted, StatusInfraError, StatusInterrupted:
	default:
		bad("%s a%d: unknown status %q", id, a, rec.Status)
	}
	if rec.ScenarioID != e.ScenarioID || rec.Algorithm != e.Algorithm || rec.TrialIndex != e.TrialIndex {
		bad("%s a%d: scenario/algorithm/trial index differ from the plan", id, a)
	}
	if rec.ScenarioSHA256 != scenarioSHA || rec.Commit != m.Environment.Commit ||
		rec.StandDigest != m.Environment.StandDigest || rec.SeedSHA256 != m.Environment.SeedSHA256 {
		bad("%s a%d: scenario hash, commit, stand digest or seed differ from the manifest", id, a)
	}
	if _, err := os.Stat(attemptDir(dir, id, a)); err != nil {
		bad("%s a%d: raw directory missing", id, a)
	}
	if rec.ResetMs != nil {
		bad("%s a%d: reset_ms is set but the platform does not measure it", id, a)
	}
	if m.Identity.Replay.Policy == ReplayOriginalSet {
		verifyReplayRecord(dir, rec, bad)
		return
	}
	if rec.Status != StatusCompleted {
		return
	}
	if rec.ReductionSkipped != "" {
		if m.Identity.Parent != ParentRecordOnly || rec.ParentOutcome == "ORIGINAL_FAILURE" || rec.ReductionID != "" || rec.RunsUsed != nil {
			bad("%s a%d: reduction_skipped is inconsistent with the parent policy or outcome", id, a)
		}
		if rec.Replay == nil || rec.Replay.Total != nil {
			bad("%s a%d: a skipped reduction must not report replays", id, a)
		}
		return
	}
	if _, err := os.Stat(filepath.Join(attemptDir(dir, id, a), "reduction.json")); err != nil {
		bad("%s a%d: COMPLETED without raw reduction.json", id, a)
	}
	if rec.StopReason == "" || rec.RunsUsed == nil || rec.Confirmed == nil {
		bad("%s a%d: COMPLETED without stop_reason/runs_used/confirmed", id, a)
	}
	if reductionAborted(rec.StopReason, "") != nil {
		bad("%s a%d: COMPLETED although the reduction stopped with %s", id, a, rec.StopReason)
	}
	if rec.Confirmed != nil {
		if *rec.Confirmed != (rec.FinalActions != nil) {
			bad("%s a%d: final_actions must be set exactly when the set is confirmed", id, a)
		}
		if rec.FinalActions != nil && *rec.FinalActions != len(rec.AcceptedIDs) {
			bad("%s a%d: final_actions != len(accepted_intervention_ids)", id, a)
		}
	}
	if rec.Executions != nil && rec.RunsUsed != nil && rec.Executions.Count != *rec.RunsUsed {
		bad("%s a%d: %d recorded executions but runs_used=%d", id, a, rec.Executions.Count, *rec.RunsUsed)
	}
	rp := rec.Replay
	if rp == nil {
		bad("%s a%d: COMPLETED without a replay summary", id, a)
		return
	}
	if rp.SkippedReason != "" {
		if rp.Total != nil || rp.OriginalFailure != nil {
			bad("%s a%d: skipped replays must have null counts", id, a)
		}
		if rec.Confirmed != nil && *rec.Confirmed && m.Identity.Replay.Policy != ReplayNone {
			bad("%s a%d: replays skipped although the set is confirmed", id, a)
		}
		return
	}
	if rp.Total == nil || rp.OriginalFailure == nil {
		bad("%s a%d: replay counts missing", id, a)
		return
	}
	if rec.Confirmed == nil || !*rec.Confirmed {
		bad("%s a%d: replays reported for an unconfirmed set", id, a)
	}
	sum := 0
	for _, v := range rp.ByOutcome {
		sum += v
	}
	if sum != *rp.Total || *rp.OriginalFailure != rp.ByOutcome["ORIGINAL_FAILURE"] {
		bad("%s a%d: replay counts are inconsistent", id, a)
	}
	if *rp.Total != m.Identity.Replay.Count {
		bad("%s a%d: replay total %d != policy count %d", id, a, *rp.Total, m.Identity.Replay.Count)
	}
	if !sameSet(rp.ReplayedSet, rec.AcceptedIDs) {
		bad("%s a%d: replayed set %v differs from the accepted set %v", id, a, rp.ReplayedSet, rec.AcceptedIDs)
	}
	if !rp.Shared && len(rp.RunIDs) != *rp.Total {
		bad("%s a%d: %d replay run ids for %d replays", id, a, len(rp.RunIDs), *rp.Total)
	}
	if rp.Policy == ReplayPerAcceptedSet {
		g := st.replayGroups[rp.GroupID]
		switch {
		case rp.GroupID != replayGroupID(rec.ScenarioID, rec.Algorithm, rec.AcceptedIDs):
			bad("%s a%d: replay group %s does not belong to this scenario/algorithm/set", id, a, rp.GroupID)
		case g == nil:
			bad("%s a%d: replay group %s is not recorded", id, a, rp.GroupID)
		case g.ScenarioID != rec.ScenarioID || g.Algorithm != rec.Algorithm || !sameSet(g.Set, rec.AcceptedIDs):
			bad("%s a%d: replay group %s was made for another scenario, algorithm or set", id, a, rp.GroupID)
		case g.Total != *rp.Total || g.ByOutcome["ORIGINAL_FAILURE"] != *rp.OriginalFailure:
			bad("%s a%d: replay counts differ from group %s", id, a, rp.GroupID)
		}
	}
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	x := append([]string{}, a...)
	y := append([]string{}, b...)
	sort.Strings(x)
	sort.Strings(y)
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

// csvColumns is the flat per-attempt view. It is derived from trials.jsonl (the canonical
// record) and is NOT tests/results.csv: how campaign records map onto the protocol's
// results.csv columns is a pending team decision.
var csvColumns = []string{
	"trial_id", "attempt", "status", "error_category", "scenario_id", "algorithm", "trial_index", "seq",
	"position_in_block", "algorithm_order", "commit", "stand_digest", "seed_sha256", "parent_outcome",
	"initial_actions", "final_actions", "confirmed", "one_minimal", "unstable", "stop_reason",
	"runs_used", "confirmation_runs", "cache_hits", "skipped_invalid", "budget_exhausted",
	"reduction_skipped", "reduction_duration_ms", "reduce_http_ms", "trial_wall_ms", "exec_count", "exec_wall_ms_total",
	"reset_ms", "replay_policy", "replay_total", "replay_original_failure", "replay_shared", "replay_skipped_reason",
}

func WriteCSV(dir string) (string, int, error) {
	var recs []TrialRecord
	if _, err := readJSONL(filepath.Join(dir, trialsFile), func(b []byte) error {
		var r TrialRecord
		if err := json.Unmarshal(b, &r); err != nil {
			return err
		}
		recs = append(recs, r)
		return nil
	}); err != nil {
		return "", 0, err
	}
	sort.SliceStable(recs, func(i, j int) bool {
		if recs[i].Seq != recs[j].Seq {
			return recs[i].Seq < recs[j].Seq
		}
		return recs[i].Attempt < recs[j].Attempt
	})
	path := filepath.Join(dir, "trials.csv")
	f, err := os.CreateTemp(dir, ".tmp-csv-*")
	if err != nil {
		return "", 0, err
	}
	defer os.Remove(f.Name())
	w := csv.NewWriter(f)
	w.Write(csvColumns)
	for _, r := range recs {
		var execCount, execWall *int64
		if r.Executions != nil {
			c, wl := int64(r.Executions.Count), r.Executions.WallMsTotal
			execCount, execWall = &c, &wl
		}
		row := []string{
			r.TrialID, strconv.Itoa(r.Attempt), r.Status, r.ErrorCategory, r.ScenarioID, r.Algorithm,
			strconv.Itoa(r.TrialIndex), strconv.Itoa(r.Seq), strconv.Itoa(r.PositionInBlock), strconv.Itoa(r.AlgorithmOrder),
			r.Commit, r.StandDigest, r.SeedSHA256, r.ParentOutcome, strconv.Itoa(r.InitialActions),
			pint(r.FinalActions), pbool(r.Confirmed), pbool(r.OneMinimal), pbool(r.Unstable), r.StopReason,
			pint(r.RunsUsed), pint(r.ConfirmationRuns), pint(r.CacheHits), pint(r.SkippedInvalid), pbool(r.BudgetExhausted),
			r.ReductionSkipped, pint64(r.ReductionDurationMs), pint64(r.ReduceHTTPMs), strconv.FormatInt(r.TrialWallMs, 10),
			pint64(execCount), pint64(execWall), pint64(r.ResetMs),
		}
		if rp := r.Replay; rp != nil {
			row = append(row, rp.Policy, pint(rp.Total), pint(rp.OriginalFailure), strconv.FormatBool(rp.Shared), rp.SkippedReason)
		} else {
			row = append(row, "", "", "", "", "")
		}
		w.Write(row)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		f.Close()
		return "", 0, err
	}
	f.Sync()
	f.Close()
	return path, len(recs), os.Rename(f.Name(), path)
}

// Empty string means "not measured"; it is never written as 0.
func pint(p *int) string {
	if p == nil {
		return ""
	}
	return strconv.Itoa(*p)
}

func pint64(p *int64) string {
	if p == nil {
		return ""
	}
	return strconv.FormatInt(*p, 10)
}

func pbool(p *bool) string {
	if p == nil {
		return ""
	}
	return strconv.FormatBool(*p)
}

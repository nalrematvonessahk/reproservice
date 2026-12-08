package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// Manifest pins what a campaign measures and the environment it is measured in. It is
// written once, when the campaign directory is created, and never rewritten.
type Manifest struct {
	SchemaVersion int              `json:"schema_version"`
	Identity      CampaignIdentity `json:"identity"`
	IdentityHash  string           `json:"identity_hash"`
	// CampaignUID is random per campaign directory. It prefixes every idempotency key, so
	// a campaign recreated under the same name on the same stand never collides with the
	// runs of an earlier one (the controller deduplicates on scenario_id + key).
	CampaignUID        string            `json:"campaign_uid"`
	CreatedAt          time.Time         `json:"created_at"`
	Environment        EnvFingerprint    `json:"environment"`
	Docker             map[string]string `json:"docker"`
	Host               map[string]string `json:"host"`
	HostSnapshot       map[string]string `json:"host_snapshot_at_creation"`
	ScenarioSeedStatus map[string]string `json:"scenario_seed_hash_status"`
	Plan               []PlanEntry       `json:"plan"`
	MetricsUnavailable map[string]string `json:"metrics_unavailable"`
	Rules              []string          `json:"harness_rules"`
}

// metricsUnavailable lists protocol metrics the harness cannot measure with the current
// platform, with the reason. They are recorded as null, never estimated.
var metricsUnavailable = map[string]string{
	"reset_ms": "the controller does not record reset duration: runs keep only created_at/updated_at " +
		"(updated_at is overwritten on every state change); per-execution wall time (reset + checkout + oracle) " +
		"is available as executions.wall_ms_*",
	"background_processes": "captured as a best-effort host snapshot per trial (host.json), not as a controlled measurement",
}

var harnessRules = []string{
	"trial order: block k runs every scenario x algorithm once; scenario order rotated by k-1; algorithm order reversed on even k",
	"each trial: new scenario version, parent run with the full intervention set, one synchronous reduction, then replays per policy",
	"parent run not ORIGINAL_FAILURE: handled as configured by parent_not_reproduced (reduce | record_only)",
	"a parent run ending in INFRA_ERROR/CANCELLED makes the trial INFRA_ERROR; no reduction is started",
	"a reduction whose stop_reason is INFRA_ERROR or CANCELLED makes the trial INFRA_ERROR; its data is kept",
	"replays run only for a confirmed set; otherwise replay.skipped_reason is set and the counts are null",
	"null means not measured; values are never replaced by 0",
	"COMPLETED trials are never repeated; INTERRUPTED attempts are re-run as a new attempt; INFRA_ERROR is final unless -retry-infra",
	"before every trial: controller identity, running services, container IDs, image IDs, seed hashes and Git commit must equal the manifest, else the campaign aborts",
	"pilot/official: clean Git tree and images labelled with the recorded commit (image provenance 'match')",
	"one harness process per stand (stand lock) and per campaign (campaign lock)",
}

type Harness struct {
	cfg          *Config
	env          Env
	client       *Client
	out          io.Writer
	retryInfra   bool
	maxTrials    int    // 0 = no limit for this session
	standLockDir string // where the per-stand lock lives; default os.TempDir()

	scenarios  []Scenario
	seedStatus map[string]string
	plan       []PlanEntry
	dir        string
	manifest   *Manifest
	fp         EnvFingerprint
	state      *campaignState
	releases   []func()
}

var (
	errPreflight = errors.New("preflight failed")
	errAborted   = errors.New("campaign aborted")
)

// inspect validates the config and scenarios and checks the stand. It creates nothing,
// so it also serves -dry-run.
func (h *Harness) inspect(ctx context.Context) error {
	if err := h.cfg.Validate(); err != nil {
		return err
	}
	scs, err := loadScenarios(h.cfg.Scenarios)
	if err != nil {
		return err
	}
	h.scenarios = scs
	if err := h.client.CheckIdentity(ctx); err != nil {
		return fmt.Errorf("%w: %v", errPreflight, err)
	}
	fp, err := Fingerprint(h.env, h.cfg)
	if err != nil {
		return fmt.Errorf("%w: %v", errPreflight, err)
	}
	if err := checkModeEnvironment(h.cfg.Mode, fp); err != nil {
		return fmt.Errorf("%w: %v", errPreflight, err)
	}
	h.fp = fp
	h.seedStatus = map[string]string{}
	ids := make([]string, len(scs))
	for i, sc := range scs {
		st, err := checkScenarioAdmission(h.cfg.Mode, sc, fp.SeedSHA256)
		if err != nil {
			return err
		}
		h.seedStatus[sc.Parsed.ID] = st
		ids[i] = sc.Parsed.ID
	}
	h.plan, err = planFor(identityOf(h.cfg, scs), ids)
	return err
}

// Prepare inspects, then takes the stand and campaign locks and creates or resumes the
// campaign directory. Nothing is executed on the stand.
func (h *Harness) Prepare(ctx context.Context) error {
	if h.retryInfra && h.cfg.replayOnly() {
		return fmt.Errorf("-retry-infra is not allowed with replay policy %s: no replay is ever repeated", ReplayOriginalSet)
	}
	if err := h.inspect(ctx); err != nil {
		return err
	}
	lockDir := h.standLockDir
	if lockDir == "" {
		lockDir = os.TempDir()
	}
	rel, err := acquireLock(filepath.Join(lockDir, "reproservice-harness-stand-"+h.cfg.ComposeProject+".lock"))
	if err != nil {
		return fmt.Errorf("stand %q is in use by another harness process: %w", h.cfg.ComposeProject, err)
	}
	h.releases = append(h.releases, rel)

	h.dir = campaignDir(h.cfg)
	if err := os.MkdirAll(h.dir, 0o755); err != nil {
		return err
	}
	if rel, err = acquireLock(filepath.Join(h.dir, lockFile)); err != nil {
		return fmt.Errorf("campaign %s is in use: %w", h.dir, err)
	}
	h.releases = append(h.releases, rel)

	identity := identityOf(h.cfg, h.scenarios)
	mpath := filepath.Join(h.dir, manifestFile)
	if b, err := os.ReadFile(mpath); err == nil {
		var m Manifest
		if err := json.Unmarshal(b, &m); err != nil {
			return fmt.Errorf("read manifest: %w", err)
		}
		if m.SchemaVersion != recordSchemaVersion || m.CampaignUID == "" {
			return fmt.Errorf("campaign %s was created by an older harness version (schema %d); start a new campaign", h.dir, m.SchemaVersion)
		}
		if m.IdentityHash != identity.Hash() {
			return fmt.Errorf("config does not match the existing campaign %s (scenarios, algorithms, trials, replay, parent policy or seed file changed); use a new campaign name", h.dir)
		}
		if err := compareFingerprint(m.Environment, h.fp); err != nil {
			return fmt.Errorf("%w: %v", errPreflight, err)
		}
		h.manifest = &m
	} else if errors.Is(err, os.ErrNotExist) {
		uid := make([]byte, 8)
		if _, err := rand.Read(uid); err != nil {
			return err
		}
		m := Manifest{
			SchemaVersion: recordSchemaVersion, Identity: identity, IdentityHash: identity.Hash(),
			CampaignUID: hex.EncodeToString(uid), CreatedAt: time.Now().UTC(), Environment: h.fp, Docker: h.env.DockerInfo(),
			Host:         map[string]string{"goos": runtime.GOOS, "goarch": runtime.GOARCH, "num_cpu": fmt.Sprint(runtime.NumCPU()), "go_version": runtime.Version()},
			HostSnapshot: h.env.HostSnapshot(), ScenarioSeedStatus: h.seedStatus, Plan: h.plan,
			MetricsUnavailable: metricsUnavailable, Rules: harnessRules,
		}
		if h.cfg.replayOnly() {
			m.Rules = replayOnlyRules
		}
		if err := writeJSONAtomic(mpath, m); err != nil {
			return err
		}
		h.manifest = &m
	} else {
		return err
	}
	if h.state, err = loadState(h.dir); err != nil {
		return err
	}
	if len(h.state.duplicateFinal) > 0 {
		return fmt.Errorf("integrity: trials with more than one COMPLETED record: %v", h.state.duplicateFinal)
	}
	for f, n := range h.state.corruptLines {
		if n > 0 {
			fmt.Fprintf(h.out, "warning: %s has %d torn/invalid line(s); they are ignored here and reported by verify\n", f, n)
		}
	}
	if h.fp.Provenance != provenanceMatch {
		fmt.Fprintf(h.out, "warning: image provenance not verified (%s); allowed in debug mode only\n", h.fp.Provenance)
	}
	return appendJSONL(filepath.Join(h.dir, attemptsFile), AttemptEvent{Event: "session_start", At: time.Now().UTC(), Session: &Session{
		BaseURL: h.cfg.BaseURL, Commit: h.fp.Commit, Dirty: h.fp.Dirty, StandDigest: h.fp.StandDigest, Provenance: h.fp.Provenance,
		RetryInfra: h.retryInfra, MaxTrials: h.maxTrials, RunTimeoutSeconds: h.cfg.RunTimeoutSeconds, ReduceTimeoutSeconds: h.cfg.ReduceTimeoutSeconds,
	}})
}

func (h *Harness) Close() {
	for i := len(h.releases) - 1; i >= 0; i-- {
		h.releases[i]()
	}
	h.releases = nil
}

// RunSummary counts what this session did.
type RunSummary struct {
	Executed, Skipped, Completed, InfraError, Interrupted int
}

// Run executes the pending trials of the plan, one at a time, in plan order.
func (h *Harness) Run(ctx context.Context) (RunSummary, error) {
	var s RunSummary
	attempts := filepath.Join(h.dir, attemptsFile)
	for _, e := range h.plan {
		ts := h.state.trials[e.TrialID]
		last := 0
		if ts != nil {
			last = ts.lastStart
		}
		// Replay-only: any trace of an earlier attempt, finished or not, is final.
		if ts.done(h.retryInfra) || h.cfg.replayOnly() && nextAttempt(h.dir, e.TrialID, last) > 1 {
			s.Skipped++
			continue
		}
		if h.maxTrials > 0 && s.Executed >= h.maxTrials {
			break
		}
		if ctx.Err() != nil {
			return s, ctx.Err()
		}
		if err := h.preflightTrial(ctx); err != nil {
			appendJSONL(attempts, AttemptEvent{Event: "campaign_abort", TrialID: e.TrialID, Reason: err.Error(), At: time.Now().UTC()})
			return s, fmt.Errorf("%w before %s: %v", errAborted, e.TrialID, err)
		}
		attempt := nextAttempt(h.dir, e.TrialID, last)
		if err := appendJSONL(attempts, AttemptEvent{Event: "trial_start", TrialID: e.TrialID, Attempt: attempt, At: time.Now().UTC()}); err != nil {
			return s, err
		}
		rec := h.runTrial(ctx, e, attempt)
		if err := appendJSONL(filepath.Join(h.dir, trialsFile), rec); err != nil {
			return s, fmt.Errorf("persist trial record %s: %w", e.TrialID, err)
		}
		h.noteRecord(rec)
		s.Executed++
		switch rec.Status {
		case StatusCompleted:
			s.Completed++
		case StatusInfraError:
			s.InfraError++
		case StatusInterrupted:
			s.Interrupted++
		}
		fmt.Fprintf(h.out, "[%d/%d] %s a%d: %s %s stop=%s runs_used=%s final=%s replay=%s (%d ms)\n",
			e.Seq, len(h.plan), e.TrialID, attempt, rec.Status, rec.ErrorCategory, orDash(rec.StopReason),
			intOrNull(rec.RunsUsed), intOrNull(rec.FinalActions), replayShort(rec.Replay), rec.TrialWallMs)
		if rec.Status == StatusInterrupted {
			return s, ctx.Err()
		}
	}
	// A change during the last replay has no following preflight, so check once more.
	if h.cfg.replayOnly() && s.Executed > 0 {
		if err := h.preflightTrial(ctx); err != nil {
			appendJSONL(attempts, AttemptEvent{Event: eventClosingCheckFailed, Reason: err.Error(), At: time.Now().UTC()})
			return s, fmt.Errorf("%w: closing check: %v", errAborted, err)
		}
	}
	return s, nil
}

func (h *Harness) noteRecord(rec TrialRecord) {
	t := h.state.trials[rec.TrialID]
	if t == nil {
		t = &trialState{started: map[int]bool{}, records: map[int]*TrialRecord{}}
		h.state.trials[rec.TrialID] = t
	}
	t.started[rec.Attempt] = true
	t.lastStart = max(t.lastStart, rec.Attempt)
	r := rec
	t.records[rec.Attempt] = &r
}

// preflightTrial re-checks, before every trial, that the stand is still the one the
// campaign was pinned to.
func (h *Harness) preflightTrial(ctx context.Context) error {
	if err := h.client.CheckIdentity(ctx); err != nil {
		return err
	}
	fp, err := Fingerprint(h.env, h.cfg)
	if err != nil {
		return err
	}
	if err := checkModeEnvironment(h.cfg.Mode, fp); err != nil {
		return err
	}
	if err := compareFingerprint(h.manifest.Environment, fp); err != nil {
		return err
	}
	h.fp = fp
	return nil
}

func (h *Harness) runTrial(ctx context.Context, e PlanEntry, attempt int) TrialRecord {
	sc := h.scenarios[e.ScenarioIdx]
	dir := attemptDir(h.dir, e.TrialID, attempt)
	start := time.Now()
	rec := TrialRecord{
		SchemaVersion: recordSchemaVersion, TrialID: e.TrialID, Attempt: attempt,
		Mode: h.cfg.Mode, Campaign: h.cfg.Campaign, Seq: e.Seq, TrialIndex: e.TrialIndex,
		PositionInBlock: e.PositionInBlock, AlgorithmOrder: e.AlgorithmOrder,
		ScenarioID: sc.Parsed.ID, ScenarioFile: sc.Path, ScenarioSHA256: sc.SHA256, InvariantID: sc.Parsed.InvariantID,
		Algorithm: e.Algorithm, Commit: h.manifest.Environment.Commit, Dirty: h.fp.Dirty,
		StandDigest: h.manifest.Environment.StandDigest, SeedSHA256: h.manifest.Environment.SeedSHA256,
		ScenarioSeed: h.seedStatus[sc.Parsed.ID], Provenance: h.fp.Provenance, BaseURL: h.cfg.BaseURL,
		RunTimeout: h.cfg.RunTimeoutSeconds, ReduceTimout: h.cfg.ReduceTimeoutSeconds,
		StartedAt: start.UTC(), InitialActions: len(sc.Parsed.Interventions),
	}
	h.client.BusyRetries = 0
	save := func(name string, data []byte) {
		if len(data) == 0 {
			return
		}
		if err := writeFileAtomic(filepath.Join(dir, name), data); err != nil {
			rec.Warnings = append(rec.Warnings, "save "+name+": "+err.Error())
		}
	}
	if b, err := json.MarshalIndent(h.env.HostSnapshot(), "", "  "); err == nil {
		save("host.json", b)
	}
	var err error
	if h.cfg.replayOnly() {
		err = h.replayOnlyTrial(ctx, &rec, sc, e, attempt, save)
	} else {
		err = h.trialSteps(ctx, &rec, sc, e, attempt, save)
	}
	rec.Status, rec.ErrorCategory = classifyError(ctx, err)
	if h.cfg.replayOnly() && err != nil {
		rec.Replay.Outcome = failedOutcome(rec.Status, rec.ErrorCategory)
	}
	if err != nil {
		rec.Error = err.Error()
	}
	rec.BusyRetries = h.client.BusyRetries
	rec.FinishedAt = time.Now().UTC()
	rec.TrialWallMs = time.Since(start).Milliseconds()
	return rec
}

func (h *Harness) trialSteps(ctx context.Context, rec *TrialRecord, sc Scenario, e PlanEntry, attempt int, save func(string, []byte)) error {
	key := func(s string) string {
		return fmt.Sprintf("%s/%s/a%d/%s", h.manifest.CampaignUID, e.TrialID, attempt, s)
	}
	runTimeout := time.Duration(h.cfg.RunTimeoutSeconds) * time.Second

	vid, raw, err := h.client.CreateVersion(ctx, sc.Bytes)
	save("version.json", raw)
	if err != nil {
		return fmt.Errorf("create scenario version: %w", err)
	}
	rec.VersionID = vid

	parentID, err := h.client.CreateRun(ctx, vid, key("parent"), nil)
	if err != nil {
		return fmt.Errorf("start parent run: %w", err)
	}
	rec.ParentRunID = parentID
	pv, raw, err := h.client.WaitRun(ctx, parentID, runTimeout)
	save("parent_run.json", raw)
	rec.ParentState, rec.ParentOutcome, rec.ParentDetail = pv.State, pv.Outcome, pv.StopReason
	if err != nil {
		return fmt.Errorf("parent run %s: %w", parentID, err)
	}
	if !pv.CreatedAt.IsZero() && !pv.UpdatedAt.IsZero() {
		w := pv.UpdatedAt.Sub(pv.CreatedAt).Milliseconds()
		rec.ParentWallMs = &w
	}
	if exp, err := h.client.Export(ctx, parentID); err == nil {
		save("parent_export.json", exp)
	} else {
		rec.Warnings = append(rec.Warnings, "parent export: "+err.Error())
	}
	switch pv.State {
	case "INFRA_ERROR":
		return fmt.Errorf("%w: %s", errParentInfra, pv.StopReason)
	case "CANCELLED":
		return errParentCancelled
	}
	if pv.Outcome != "ORIGINAL_FAILURE" && h.cfg.ParentNotReproduced == ParentRecordOnly {
		rec.ReductionSkipped = fmt.Sprintf("parent run outcome %s (parent_not_reproduced=record_only)", pv.Outcome)
		rec.Replay = &ReplaySummary{Policy: h.cfg.Replay.Policy, Count: h.cfg.Replay.Count, SkippedReason: "no reduction was started"}
		return nil
	}

	t0 := time.Now()
	rv, raw, err := h.client.Reduce(ctx, parentID, e.Algorithm, time.Duration(h.cfg.ReduceTimeoutSeconds)*time.Second)
	ms := time.Since(t0).Milliseconds()
	rec.ReduceHTTPMs = &ms
	save("reduction.json", raw)
	if err != nil {
		return fmt.Errorf("reduce: %w", err)
	}
	applyReduction(rec, rv)

	if pr, raw, err := h.client.GetReduction(ctx, rv.ReductionID); err == nil {
		save("reduction_persisted.json", raw)
		same := sameReduction(rv, pr)
		rec.PersistedMatchesResponse = &same
		if !same {
			rec.Warnings = append(rec.Warnings, "persisted reduction differs from the /reduce response")
		}
	} else {
		rec.Warnings = append(rec.Warnings, "read persisted reduction: "+err.Error())
	}

	if q, err := candidatesSQL(parentID, rv.ReductionID); err != nil {
		rec.Warnings = append(rec.Warnings, "executions: "+err.Error())
	} else if out, err := h.env.MetaQueryJSON(h.manifest.Environment.Containers["postgres-meta"], q); err != nil {
		rec.Warnings = append(rec.Warnings, "executions query: "+err.Error())
	} else {
		save("executions.json", out)
		var rows []CandidateRow
		if err := json.Unmarshal(out, &rows); err != nil {
			rec.Warnings = append(rec.Warnings, "executions decode: "+err.Error())
		} else {
			rec.Executions = extractExecMetrics(rows)
			if rv.RunsUsed != nil {
				ok := len(rows) == *rv.RunsUsed
				rec.CandidateRowsMatchBudget = &ok
				if !ok {
					rec.Warnings = append(rec.Warnings, fmt.Sprintf("executions in metadata DB (%d) != runs_used (%d)", len(rows), *rv.RunsUsed))
				}
			}
		}
	}

	// A reduction that did not reach an algorithmic end is not a completed trial.
	if err := reductionAborted(rv.StopReason, rv.Error); err != nil {
		rec.Replay = &ReplaySummary{Policy: h.cfg.Replay.Policy, Count: h.cfg.Replay.Count, SkippedReason: "the reduction was aborted (" + rv.StopReason + ")"}
		return err
	}

	sum, err := h.replay(ctx, rec, e, attempt, vid, key, save)
	rec.Replay = sum
	return err
}

// replay re-runs the confirmed set according to the replay policy and counts outcomes.
// Every replay is counted; INFRA_ERROR, TIMEOUT, INAPPLICABLE etc. are kept separately.
func (h *Harness) replay(ctx context.Context, rec *TrialRecord, e PlanEntry, attempt int, vid string, key func(string) string, save func(string, []byte)) (*ReplaySummary, error) {
	pol := h.cfg.Replay
	sum := &ReplaySummary{Policy: pol.Policy, Count: pol.Count}
	if pol.Policy == ReplayNone {
		sum.SkippedReason = "replay policy is none"
		return sum, nil
	}
	if rec.Confirmed == nil || !*rec.Confirmed {
		sum.SkippedReason = "the reduction produced no confirmed set"
		return sum, nil
	}
	set := append([]string{}, rec.AcceptedIDs...)
	sum.ReplayedSet = set
	var gid string
	if pol.Policy == ReplayPerAcceptedSet {
		gid = replayGroupID(e.ScenarioID, e.Algorithm, set)
		sum.GroupID = gid
		if g, ok := h.state.replayGroups[gid]; ok {
			total, of := g.Total, g.ByOutcome["ORIGINAL_FAILURE"]
			sum.Shared, sum.Total, sum.OriginalFailure, sum.ByOutcome = true, &total, &of, map[string]int{}
			for k, v := range g.ByOutcome {
				sum.ByOutcome[k] = v
			}
			return sum, nil
		}
	}
	total, of := 0, 0
	sum.Total, sum.OriginalFailure, sum.ByOutcome = &total, &of, map[string]int{}
	runTimeout := time.Duration(h.cfg.RunTimeoutSeconds) * time.Second
	for i := 1; i <= pol.Count; i++ {
		id, err := h.client.CreateRun(ctx, vid, key(fmt.Sprintf("replay-%03d", i)), set)
		if err != nil {
			return sum, fmt.Errorf("replay %d: %w", i, err)
		}
		v, raw, err := h.client.WaitRun(ctx, id, runTimeout)
		save(fmt.Sprintf("replays/%03d.json", i), raw)
		outcome := v.State
		if v.State == "COMPLETED" {
			outcome = v.Outcome
		}
		switch {
		case errors.Is(err, errRunWaitTimeout):
			outcome = ErrCatRunWaitTimeout // the replay did not finish; counted, not dropped
		case err != nil:
			return sum, fmt.Errorf("replay %d (%s): %w", i, id, err)
		}
		sum.RunIDs = append(sum.RunIDs, id)
		total++
		sum.ByOutcome[outcome]++
		if outcome == "ORIGINAL_FAILURE" {
			of++
		}
	}
	if pol.Policy == ReplayPerAcceptedSet {
		g := ReplayGroup{GroupID: gid, ScenarioID: e.ScenarioID, Algorithm: e.Algorithm, Set: set,
			OwnerTrialID: e.TrialID, OwnerAttempt: attempt, Total: total, ByOutcome: sum.ByOutcome,
			RunIDs: sum.RunIDs, CompletedAt: time.Now().UTC()}
		if err := appendJSONL(filepath.Join(h.dir, replaysFile), g); err != nil {
			return sum, fmt.Errorf("persist replay group: %w", err)
		}
		h.state.replayGroups[gid] = &g
	}
	return sum, nil
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func intOrNull(p *int) string {
	if p == nil {
		return "null"
	}
	return fmt.Sprint(*p)
}

func replayShort(r *ReplaySummary) string {
	switch {
	case r == nil:
		return "null"
	case r.SkippedReason != "" || r.Total == nil:
		return "skipped"
	case r.Shared:
		return fmt.Sprintf("%d/%d(shared)", *r.OriginalFailure, *r.Total)
	default:
		return fmt.Sprintf("%d/%d", *r.OriginalFailure, *r.Total)
	}
}

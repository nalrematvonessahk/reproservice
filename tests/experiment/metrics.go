package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strings"
	"time"
)

const recordSchemaVersion = 2

// TrialRecord is the terminal record of one trial attempt (a line of trials.jsonl).
// Pointer fields are null when the value was not measured; they are never filled with 0.
type TrialRecord struct {
	SchemaVersion int      `json:"schema_version"`
	TrialID       string   `json:"trial_id"`
	Attempt       int      `json:"attempt"`
	Status        string   `json:"status"`
	ErrorCategory string   `json:"error_category,omitempty"`
	Error         string   `json:"error,omitempty"`
	Warnings      []string `json:"warnings,omitempty"`

	Mode            string `json:"mode"`
	Campaign        string `json:"campaign"`
	Seq             int    `json:"seq"`
	TrialIndex      int    `json:"trial_index"`
	PositionInBlock int    `json:"position_in_block"`
	AlgorithmOrder  int    `json:"algorithm_order"`
	ScenarioID      string `json:"scenario_id"`
	ScenarioFile    string `json:"scenario_file"`
	ScenarioSHA256  string `json:"scenario_sha256"`
	InvariantID     string `json:"invariant_id"`
	Algorithm       string `json:"algorithm"`

	Commit       string    `json:"commit"`
	Dirty        bool      `json:"dirty"`
	StandDigest  string    `json:"stand_digest"`
	SeedSHA256   string    `json:"seed_sha256"`
	ScenarioSeed string    `json:"scenario_seed_hash_status"` // verified | placeholder
	Provenance   string    `json:"image_provenance"`          // "match" or why the images are not provably from Commit
	BaseURL      string    `json:"base_url"`
	RunTimeout   int       `json:"run_timeout_seconds"`
	ReduceTimout int       `json:"reduce_timeout_seconds"`
	BusyRetries  int       `json:"stand_busy_retries"`
	StartedAt    time.Time `json:"started_at"`
	FinishedAt   time.Time `json:"finished_at"`
	TrialWallMs  int64     `json:"trial_wall_ms"`

	VersionID     string `json:"version_id,omitempty"`
	ParentRunID   string `json:"parent_run_id,omitempty"`
	ParentState   string `json:"parent_state,omitempty"`
	ParentOutcome string `json:"parent_outcome,omitempty"`
	ParentDetail  string `json:"parent_detail,omitempty"`
	ParentWallMs  *int64 `json:"parent_wall_ms"`

	InitialActions int `json:"initial_actions"`

	// ReductionSkipped is set when no reduction was started on purpose
	// (parent_not_reproduced = record_only and the parent run did not reproduce).
	ReductionSkipped string `json:"reduction_skipped,omitempty"`

	ReductionID         string   `json:"reduction_id,omitempty"`
	ReduceHTTPMs        *int64   `json:"reduce_http_ms"`
	ReductionDurationMs *int64   `json:"reduction_duration_ms"`
	StopReason          string   `json:"stop_reason,omitempty"`
	ReductionError      string   `json:"reduction_error,omitempty"`
	Confirmed           *bool    `json:"confirmed"`
	OneMinimal          *bool    `json:"one_minimal"`
	Unstable            *bool    `json:"unstable"`
	AcceptedIDs         []string `json:"accepted_intervention_ids"`
	FinalActions        *int     `json:"final_actions"` // only when the accepted set is confirmed
	RunsUsed            *int     `json:"runs_used"`
	ConfirmationRuns    *int     `json:"confirmation_runs"`
	CacheHits           *int     `json:"cache_hits"`
	SkippedInvalid      *int     `json:"skipped_invalid"`
	MaxRuns             *int     `json:"max_runs"`
	MaxSeconds          *int     `json:"max_seconds"`
	BudgetExhausted     *bool    `json:"budget_exhausted"`

	Executions               *ExecMetrics `json:"executions"`
	CandidateRowsMatchBudget *bool        `json:"candidate_rows_match_runs_used"`
	PersistedMatchesResponse *bool        `json:"persisted_reduction_matches_response"`

	// ResetMs is not measured: the controller does not record reset duration (runs keep
	// only created_at/updated_at). Always null; see manifest.metrics_unavailable.
	ResetMs *int64 `json:"reset_ms"`

	Replay *ReplaySummary `json:"replay"`
}

// ExecMetrics summarises every execution the reduction charged to its budget, read from
// the metadata DB (runs + candidates rows of this reduction).
type ExecMetrics struct {
	Count              int            `json:"count"`
	ByOutcome          map[string]int `json:"by_outcome"` // outcome for COMPLETED, otherwise the state (INFRA_ERROR, CANCELLED, ...)
	AcceptedScreenings int            `json:"accepted_screenings"`
	ConfirmationsSum   int            `json:"confirmations_sum"`
	WallMsTotal        int64          `json:"wall_ms_total"`  // sum over executions of runs.updated_at - created_at (reset + checkout + oracle)
	WallMsMedian       *float64       `json:"wall_ms_median"` // null when there are no executions
	WallMsMax          *int64         `json:"wall_ms_max"`    // null when there are no executions
}

// CandidateRow is one execution row from the metadata DB.
type CandidateRow struct {
	RunID         string   `json:"run_id"`
	State         string   `json:"state"`
	Outcome       *string  `json:"outcome"`
	StopReason    *string  `json:"stop_reason"`
	ActiveIDs     []string `json:"active_intervention_ids"`
	WallMs        int64    `json:"wall_ms"`
	Accepted      *bool    `json:"accepted"`
	Confirmations *int     `json:"confirmations"`
	CreatedAt     string   `json:"created_at"`
}

func extractExecMetrics(rows []CandidateRow) *ExecMetrics {
	m := &ExecMetrics{Count: len(rows), ByOutcome: map[string]int{}}
	walls := make([]int64, 0, len(rows))
	for _, r := range rows {
		key := r.State
		if r.State == "COMPLETED" && r.Outcome != nil {
			key = *r.Outcome
		}
		m.ByOutcome[key]++
		if r.Accepted != nil && *r.Accepted {
			m.AcceptedScreenings++
		}
		if r.Confirmations != nil {
			m.ConfirmationsSum += *r.Confirmations
		}
		m.WallMsTotal += r.WallMs
		walls = append(walls, r.WallMs)
	}
	if len(walls) > 0 {
		med, mx := median(walls), walls[0]
		for _, w := range walls {
			mx = max(mx, w)
		}
		m.WallMsMedian, m.WallMsMax = &med, &mx
	}
	return m
}

func median(v []int64) float64 {
	s := append([]int64{}, v...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	n := len(s)
	if n%2 == 1 {
		return float64(s[n/2])
	}
	return float64(s[n/2-1]+s[n/2]) / 2
}

// candidatesSQL lists every execution of one reduction. Candidate run IDs are
// "<parent run>-<reduction>-c<N>" (internal/controller/orchestrator.go candidateExecutor);
// both IDs are validated with safeIDRe before being embedded.
func candidatesSQL(parentRunID, reductionID string) (string, error) {
	if !safeIDRe.MatchString(parentRunID) || !safeIDRe.MatchString(reductionID) {
		return "", fmt.Errorf("refusing to query with unexpected ids %q / %q", parentRunID, reductionID)
	}
	prefix := parentRunID + "-" + reductionID + "-c"
	return fmt.Sprintf(`SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY t.created_at, t.run_id), '[]'::jsonb)::text FROM (
  SELECT r.run_id, r.state, r.outcome, r.stop_reason, r.active_intervention_ids,
         (extract(epoch FROM (r.updated_at - r.created_at)) * 1000)::bigint AS wall_ms,
         c.accepted, c.confirmations, r.created_at
  FROM runs r LEFT JOIN candidates c ON c.candidate_id = r.run_id
  WHERE starts_with(r.run_id, '%s')) t`, prefix), nil
}

// applyReduction copies the controller's reduction result into the record.
func applyReduction(rec *TrialRecord, v ReductionView) {
	rec.ReductionID = v.ReductionID
	rec.StopReason = v.StopReason
	rec.ReductionError = v.Error
	rec.Confirmed, rec.OneMinimal, rec.Unstable = v.Confirmed, v.OneMinimal, v.Unstable
	rec.RunsUsed, rec.ConfirmationRuns, rec.CacheHits, rec.SkippedInvalid = v.RunsUsed, v.ConfirmationRuns, v.CacheHits, v.SkippedInvalid
	rec.MaxRuns, rec.MaxSeconds = v.MaxRuns, v.MaxSeconds
	rec.ReductionDurationMs = v.DurationMs
	rec.AcceptedIDs = append([]string{}, v.Accepted...)
	if v.StopReason != "" {
		b := v.StopReason == "BUDGET_EXHAUSTED_RUNS" || v.StopReason == "BUDGET_EXHAUSTED_SECONDS"
		rec.BudgetExhausted = &b
	}
	// The final size is reported only for a confirmed set; for an unconfirmed reduction
	// the "accepted" list is just the input and is not a reduction result.
	if v.Confirmed != nil && *v.Confirmed {
		n := len(v.Accepted)
		rec.FinalActions = &n
	}
}

// sameReduction compares the fields of the /reduce response with the persisted record.
func sameReduction(a, b ReductionView) bool {
	ea, _ := json.Marshal(a)
	eb, _ := json.Marshal(b)
	return string(ea) == string(eb)
}

// ReplaySummary describes the reproduction check of a trial's confirmed set. When no
// replay was performed, SkippedReason says why and the counts are null (not 0 of 0).
type ReplaySummary struct {
	Policy          string         `json:"policy"`
	Count           int            `json:"count"`
	GroupID         string         `json:"group_id,omitempty"`
	Shared          bool           `json:"shared"` // true: this trial reuses a group run by an earlier trial
	ReplayedSet     []string       `json:"replayed_set"`
	Total           *int           `json:"total"`
	OriginalFailure *int           `json:"original_failure"`
	ByOutcome       map[string]int `json:"by_outcome,omitempty"`
	RunIDs          []string       `json:"run_ids,omitempty"`
	SkippedReason   string         `json:"skipped_reason,omitempty"`
	// Set only by replay-only campaigns, where a record is exactly one replay.
	Outcome   string `json:"outcome,omitempty"`
	Detail    string `json:"detail,omitempty"`
	RunWallMs *int64 `json:"run_wall_ms,omitempty"` // controller runs.updated_at - created_at
}

// ReplayGroup is a completed set of replays shared by trials (policy per_accepted_set).
type ReplayGroup struct {
	GroupID      string         `json:"group_id"`
	ScenarioID   string         `json:"scenario_id"`
	Algorithm    string         `json:"algorithm"`
	Set          []string       `json:"set"`
	OwnerTrialID string         `json:"owner_trial_id"`
	OwnerAttempt int            `json:"owner_attempt"`
	Total        int            `json:"total"`
	ByOutcome    map[string]int `json:"by_outcome"`
	RunIDs       []string       `json:"run_ids"`
	CompletedAt  time.Time      `json:"completed_at"`
}

func replayGroupID(scenarioID, algorithm string, set []string) string {
	s := append([]string{}, set...)
	sort.Strings(s)
	return fmt.Sprintf("%s.%s.%s", scenarioID, algorithm, sha256Hex([]byte(strings.Join(s, "\x00")))[:12])
}

// Error categories of harness-level failures (the trial could not be carried out; this
// is never a verdict about the system under test).
const (
	ErrCatInterrupted      = "INTERRUPTED"
	ErrCatStandBusy        = "STAND_BUSY"
	ErrCatControllerDown   = "CONTROLLER_UNREACHABLE"
	ErrCatHTTPTimeout      = "HTTP_TIMEOUT"
	ErrCatReduceTimeout    = "REDUCE_TIMEOUT"
	ErrCatRunWaitTimeout   = "RUN_WAIT_TIMEOUT"
	ErrCatController5xx    = "CONTROLLER_5XX"
	ErrCatControllerReject = "CONTROLLER_REJECTED"
	ErrCatDuplicateRequest = "DUPLICATE_REQUEST"
	ErrCatParentInfra      = "PARENT_RUN_INFRA_ERROR"
	ErrCatParentCancelled  = "PARENT_RUN_CANCELLED"
	ErrCatHarness          = "HARNESS_ERROR"
	ErrCatReducerInfra     = "REDUCER_INFRA_ERROR" // the reduction ran but stopped on an infrastructure error
	ErrCatReductionCancel  = "REDUCTION_CANCELLED" // the reduction ran but was cancelled (e.g. from the UI)
)

// classifyError maps an error to (trial status, category). Operator cancellation is
// INTERRUPTED (re-run on resume); everything else is INFRA_ERROR.
func classifyError(ctx context.Context, err error) (string, string) {
	if err == nil {
		return StatusCompleted, ""
	}
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		return StatusInterrupted, ErrCatInterrupted
	}
	var ae *APIError
	var ue *url.Error
	var ne net.Error
	switch {
	case errors.Is(err, errReduceTimeout):
		return StatusInfraError, ErrCatReduceTimeout
	case errors.Is(err, errRunWaitTimeout):
		return StatusInfraError, ErrCatRunWaitTimeout
	case errors.Is(err, errIdempotentReplay):
		return StatusInfraError, ErrCatDuplicateRequest
	case errors.Is(err, errParentInfra):
		return StatusInfraError, ErrCatParentInfra
	case errors.Is(err, errParentCancelled):
		return StatusInfraError, ErrCatParentCancelled
	case errors.Is(err, errReplayInfra):
		return StatusInfraError, ErrCatReplayInfra
	case errors.Is(err, errReplayCancelled):
		return StatusInfraError, ErrCatReplayCancelled
	case errors.Is(err, errReducerInfra):
		return StatusInfraError, ErrCatReducerInfra
	case errors.Is(err, errReductionCancelled):
		return StatusInfraError, ErrCatReductionCancel
	case errors.As(err, &ae):
		switch {
		case ae.Status == 409 && ae.Code == "STAND_BUSY":
			return StatusInfraError, ErrCatStandBusy
		case ae.Status >= 500:
			return StatusInfraError, ErrCatController5xx
		default:
			return StatusInfraError, ErrCatControllerReject
		}
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return StatusInfraError, ErrCatHTTPTimeout
	case errors.As(err, &ue):
		return StatusInfraError, ErrCatControllerDown
	default:
		return StatusInfraError, ErrCatHarness
	}
}

var (
	errParentInfra        = errors.New("parent run ended in INFRA_ERROR")
	errParentCancelled    = errors.New("parent run was cancelled")
	errReducerInfra       = errors.New("reduction stopped on an infrastructure error")
	errReductionCancelled = errors.New("reduction was cancelled")
)

// reductionAborted maps the reducer stop reasons that mean "the reduction did not run to
// an algorithmic end" to an error, so such trials are INFRA_ERROR (and retryable with
// -retry-infra) instead of looking like completed trials. Their data is kept either way.
func reductionAborted(stopReason, detail string) error {
	switch stopReason {
	case "INFRA_ERROR":
		return fmt.Errorf("%w: %s", errReducerInfra, detail)
	case "CANCELLED":
		return fmt.Errorf("%w: %s", errReductionCancelled, detail)
	}
	return nil
}

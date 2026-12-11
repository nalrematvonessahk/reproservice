// Package store is the Postgres-backed metadata store described in
// docs/07-architecture.md: scenario/version/run/event/candidate/assertion, with
// append-only events. It is deliberately separate from the test-app database that
// internal/runner and internal/oracle talk to (ADR-004).
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"reproservice/internal/schema"
)

var ErrNotFound = errors.New("store: not found")

// ErrRunFinalized: the run already reached a terminal state; its journal is closed.
var ErrRunFinalized = errors.New("store: run already finalized")

type Store struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

func (s *Store) CreateScenarioVersion(ctx context.Context, versionID string, sc *schema.Scenario) error {
	body, err := json.Marshal(sc)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx,
		`INSERT INTO scenario_versions (version_id, scenario_id, body) VALUES ($1,$2,$3)`,
		versionID, sc.ID, body)
	return err
}

func (s *Store) GetScenarioVersion(ctx context.Context, versionID string) (*schema.Scenario, error) {
	var body []byte
	err := s.pool.QueryRow(ctx, `SELECT body FROM scenario_versions WHERE version_id=$1`, versionID).Scan(&body)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var sc schema.Scenario
	if err := json.Unmarshal(body, &sc); err != nil {
		return nil, err
	}
	return &sc, nil
}

// CreateRun inserts a new run, or returns the existing one if (scenario_id,
// idempotency_key) was already used -- "a repeated POST does not create a second run"
// (docs/07-architecture.md "REST API").
func (s *Store) CreateRun(ctx context.Context, run *schema.Run) (existed bool, err error) {
	activeIDs, _ := json.Marshal(run.ActiveIDs)
	_, err = s.pool.Exec(ctx,
		`INSERT INTO runs (run_id, scenario_id, version_id, idempotency_key, state, active_intervention_ids, reduction_id)
		 VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''))`,
		run.RunID, run.ScenarioID, run.VersionID, run.IdempotencyKey, run.State, activeIDs, run.ReductionID)
	if err == nil {
		return false, nil
	}
	existing, getErr := s.GetRunByIdempotencyKey(ctx, run.ScenarioID, run.IdempotencyKey)
	if getErr != nil {
		return false, fmt.Errorf("store: create run: %w", err)
	}
	*run = *existing
	return true, nil
}

func (s *Store) GetRunByIdempotencyKey(ctx context.Context, scenarioID, key string) (*schema.Run, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT `+runColumns+`
		 FROM runs WHERE scenario_id=$1 AND idempotency_key=$2`, scenarioID, key)
	return scanRun(row)
}

func (s *Store) GetRun(ctx context.Context, runID string) (*schema.Run, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT `+runColumns+`
		 FROM runs WHERE run_id=$1`, runID)
	return scanRun(row)
}

// runColumns is the column list scanRun expects, in its order.
const runColumns = `run_id, scenario_id, version_id, idempotency_key, state, coalesce(outcome,''), coalesce(stop_reason,''), active_intervention_ids, created_at, updated_at, coalesce(reduction_id,'')`

// runsReductionDDL marks the runs a reduction made for its candidates, so the run list
// can tell them from the runs an engineer started. Tables created before the column
// existed are backfilled from candidates (candidate_id is the candidate run's ID).
// metadata_schema.sql has the column and the index for fresh volumes.
const runsReductionDDL = `
ALTER TABLE runs ADD COLUMN IF NOT EXISTS reduction_id TEXT;
UPDATE runs r SET reduction_id = c.reduction_id
  FROM candidates c
 WHERE c.candidate_id = r.run_id AND r.reduction_id IS NULL;
CREATE INDEX IF NOT EXISTS idx_runs_listing ON runs (created_at DESC, run_id DESC)`

// MaxListRuns caps one page of ListRuns.
const MaxListRuns = 200

// RunFilter selects a page of runs, newest first.
type RunFilter struct {
	// ReductionID lists that reduction's candidate runs; empty lists the runs an
	// engineer started (reduction_id IS NULL).
	ReductionID string
	// ScenarioID, if set, keeps only runs of that scenario.
	ScenarioID string
	// After is the run_id of the last run of the previous page; empty starts at the
	// newest. A run_id that does not exist gives ErrNotFound.
	After string
	// Limit is 1..MaxListRuns.
	Limit int
}

// ListRuns returns one page of runs ordered by (created_at, run_id) descending. The
// order is total, so paging with After neither skips nor repeats a run when several
// runs share a timestamp.
func (s *Store) ListRuns(ctx context.Context, f RunFilter) ([]schema.Run, error) {
	if f.Limit < 1 || f.Limit > MaxListRuns {
		return nil, fmt.Errorf("store: list runs: limit %d outside 1..%d", f.Limit, MaxListRuns)
	}
	var afterAt time.Time
	if f.After != "" {
		err := s.pool.QueryRow(ctx, `SELECT created_at FROM runs WHERE run_id=$1`, f.After).Scan(&afterAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
	}
	rows, err := s.pool.Query(ctx, `SELECT `+runColumns+`
		 FROM runs
		 WHERE (($1 = '' AND reduction_id IS NULL) OR reduction_id = $1)
		   AND ($2 = '' OR scenario_id = $2)
		   AND ($3 = '' OR (created_at, run_id) < ($4::timestamptz, $3::text))
		 ORDER BY created_at DESC, run_id DESC
		 LIMIT $5`, f.ReductionID, f.ScenarioID, f.After, afterAt, f.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []schema.Run{}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func scanRun(row pgx.Row) (*schema.Run, error) {
	var r schema.Run
	var activeIDs []byte
	err := row.Scan(&r.RunID, &r.ScenarioID, &r.VersionID, &r.IdempotencyKey, &r.State, &r.Outcome, &r.StopReason, &activeIDs, &r.CreatedAt, &r.UpdatedAt, &r.ReductionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	json.Unmarshal(activeIDs, &r.ActiveIDs)
	return &r, nil
}

// UpdateState enforces the legal-transition check at the store boundary too, so a
// race between two callers cannot silently corrupt the state machine.
func (s *Store) UpdateState(ctx context.Context, runID string, to schema.RunState) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var from schema.RunState
	if err := tx.QueryRow(ctx, `SELECT state FROM runs WHERE run_id=$1 FOR UPDATE`, runID).Scan(&from); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if !schema.CanTransition(from, to) {
		return fmt.Errorf("store: illegal transition %s -> %s for run %s", from, to, runID)
	}
	if _, err := tx.Exec(ctx, `UPDATE runs SET state=$2, updated_at=now() WHERE run_id=$1`, runID, to); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) SetOutcome(ctx context.Context, runID string, outcome schema.Outcome, stopReason string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE runs SET outcome=$2, stop_reason=$3, state=$4, updated_at=now() WHERE run_id=$1`,
		runID, outcome, stopReason, schema.StateCompleted)
	return err
}

func (s *Store) SetInfraError(ctx context.Context, runID, reason string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE runs SET state=$2, stop_reason=$3, updated_at=now() WHERE run_id=$1`,
		runID, schema.StateInfraError, reason)
	return err
}

// InsertEvent appends a proxy event to the journal of a run that is still in
// progress. An event for a run in a terminal state is refused (ErrRunFinalized): a
// stale request must not change what a finished run's journal says. The run row is
// locked FOR SHARE, so the check and the insert cannot interleave with the transition
// to the terminal state. A replayed event id is accepted without a second row.
func (s *Store) InsertEvent(ctx context.Context, ev schema.Event) error {
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO events (event_id, run_id, logical_operation, source, target, method, normalized_path,
			attempt, parent_event_id, monotonic_offset_ms, action_id, phase, result, status_code, grpc_status)
		SELECT $1,$2,$3,$4,$5,$6,$7,$8,nullif($9,''),$10,nullif($11,''),$12,$13,nullif($14,0),$18
		WHERE EXISTS (SELECT 1 FROM runs WHERE run_id = $2 AND state NOT IN ($15,$16,$17) FOR SHARE)
		ON CONFLICT (event_id) DO NOTHING`,
		ev.EventID, ev.RunID, ev.LogicalOperation, ev.Source, ev.Target, ev.Method, ev.NormalizedPath,
		ev.Attempt, ev.ParentEventID, ev.MonotonicOffsetMs, ev.ActionID, ev.Phase, ev.Result, ev.StatusCode,
		schema.StateCompleted, schema.StateCancelled, schema.StateInfraError, ev.GRPCStatus)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 1 {
		return nil
	}
	var state string
	var dup bool
	err = s.pool.QueryRow(ctx, `SELECT r.state, EXISTS (SELECT 1 FROM events WHERE event_id = $2)
		FROM runs r WHERE r.run_id = $1`, ev.RunID, ev.EventID).Scan(&state, &dup)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrNotFound
	case err != nil:
		return err
	case dup:
		return nil
	default:
		return fmt.Errorf("%w: run %s is %s", ErrRunFinalized, ev.RunID, state)
	}
}

// MarkInterrupted closes what a previous controller process left unfinished: runs in
// a working state become INFRA_ERROR with reason, reductions still RUNNING become
// INTERRUPTED (stop_reason INFRA_ERROR). Nothing is deleted. Called once at start,
// before the API accepts requests.
func (s *Store) MarkInterrupted(ctx context.Context, reason string) (runs, reductions int64, err error) {
	tag, err := s.pool.Exec(ctx, `UPDATE runs SET state=$1, stop_reason=$2, updated_at=now()
		WHERE state NOT IN ($3,$4,$5)`,
		schema.StateInfraError, reason, schema.StateCompleted, schema.StateCancelled, schema.StateInfraError)
	if err != nil {
		return 0, 0, err
	}
	runs = tag.RowsAffected()
	tag, err = s.pool.Exec(ctx, `UPDATE reductions SET state='INTERRUPTED', stop_reason='INFRA_ERROR', updated_at=now(),
		body = body || jsonb_build_object('state','INTERRUPTED','stop_reason','INFRA_ERROR','error',$1::text)
		WHERE state = 'RUNNING'`, reason)
	if err != nil {
		return runs, 0, err
	}
	return runs, tag.RowsAffected(), nil
}

func (s *Store) ListEvents(ctx context.Context, runID string, after time.Time, limit int) ([]schema.Event, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT event_id, run_id, logical_operation, source, target, method, normalized_path, attempt,
			coalesce(parent_event_id,''), monotonic_offset_ms, coalesce(action_id,''), phase, result,
			coalesce(status_code,0), grpc_status, created_at
		FROM events WHERE run_id=$1 AND created_at > $2 ORDER BY created_at ASC LIMIT $3`, runID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []schema.Event
	for rows.Next() {
		var e schema.Event
		if err := rows.Scan(&e.EventID, &e.RunID, &e.LogicalOperation, &e.Source, &e.Target, &e.Method, &e.NormalizedPath,
			&e.Attempt, &e.ParentEventID, &e.MonotonicOffsetMs, &e.ActionID, &e.Phase, &e.Result, &e.StatusCode, &e.GRPCStatus, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) InsertAssertion(ctx context.Context, runID string, a schema.Assertion) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO assertions (run_id, invariant_id, expected, actual, violated, infra_error)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (run_id) DO UPDATE SET invariant_id=$2, expected=$3, actual=$4, violated=$5, infra_error=$6`,
		runID, a.InvariantID, a.Expected, a.Actual, a.Violated, a.InfraError)
	return err
}

func (s *Store) InsertCandidate(ctx context.Context, candidateID, reductionID, runID string, interventionIDs []string, outcome schema.Outcome, accepted bool, confirmations int) error {
	ids, _ := json.Marshal(interventionIDs)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO candidates (candidate_id, reduction_id, run_id, intervention_ids, outcome, accepted, confirmations)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		candidateID, reductionID, runID, ids, outcome, accepted, confirmations)
	return err
}

// reductionsDDL is also present in deploy/sql/metadata_schema.sql (fresh volumes);
// EnsureSchema applies it at controller start so an existing metadata volume, whose
// init script never re-runs, gets the table too. Keep the two in sync.
const reductionsDDL = `
CREATE TABLE IF NOT EXISTS reductions (
    reduction_id TEXT PRIMARY KEY,
    run_id       TEXT NOT NULL REFERENCES runs(run_id),
    state        TEXT NOT NULL,
    stop_reason  TEXT,
    body         JSONB NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
)`

// eventsGRPCStatusDDL adds the FR15 column to an events table created before it
// existed; metadata_schema.sql has it for fresh volumes.
const eventsGRPCStatusDDL = `ALTER TABLE events ADD COLUMN IF NOT EXISTS grpc_status INTEGER`

func (s *Store) EnsureSchema(ctx context.Context) error {
	for _, ddl := range []string{reductionsDDL, eventsGRPCStatusDDL, runsReductionDDL} {
		if _, err := s.pool.Exec(ctx, ddl); err != nil {
			return err
		}
	}
	return nil
}

// SaveReduction upserts the reduction record (RUNNING at start, COMPLETED at the end).
func (s *Store) SaveReduction(ctx context.Context, r schema.Reduction) error {
	body, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO reductions (reduction_id, run_id, state, stop_reason, body)
		VALUES ($1,$2,$3,nullif($4,''),$5)
		ON CONFLICT (reduction_id) DO UPDATE SET state=$3, stop_reason=nullif($4,''), body=$5, updated_at=now()`,
		r.ReductionID, r.RunID, r.State, r.StopReason, body)
	return err
}

func (s *Store) GetReduction(ctx context.Context, reductionID string) (*schema.Reduction, error) {
	var body []byte
	err := s.pool.QueryRow(ctx, `SELECT body FROM reductions WHERE reduction_id=$1`, reductionID).Scan(&body)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var r schema.Reduction
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// SetCandidateDecision records the reducer's verdict on the SCREENING row of a
// candidate set: accepted = confirmed 3/3, confirmations = confirmation reruns that
// reproduced the failure. The screening row is the first row of that exact set (same
// order) in the reduction; later rows of the same set are its confirmation executions
// and keep the defaults (false / 0). A set is screened at most once per reduction
// (result cache), so this addresses exactly one row.
func (s *Store) SetCandidateDecision(ctx context.Context, reductionID string, interventionIDs []string, accepted bool, confirmations int) error {
	if interventionIDs == nil {
		interventionIDs = []string{}
	}
	ids, _ := json.Marshal(interventionIDs)
	_, err := s.pool.Exec(ctx, `
		UPDATE candidates SET accepted=$3, confirmations=$4
		WHERE candidate_id = (
			SELECT candidate_id FROM candidates
			WHERE reduction_id=$1 AND intervention_ids=$2::jsonb
			ORDER BY created_at, length(candidate_id), candidate_id LIMIT 1)`,
		reductionID, ids, accepted, confirmations)
	return err
}

// StateCount is how many rows share a state (and, for runs, an outcome).
type StateCount struct {
	State   string
	Outcome string
	N       int64
}

// CountRuns counts the runs an engineer started (not a reduction's candidate runs) by
// state and outcome, for the metrics endpoint.
func (s *Store) CountRuns(ctx context.Context) ([]StateCount, error) {
	return s.countBy(ctx, `SELECT state, coalesce(outcome,''), count(*) FROM runs WHERE reduction_id IS NULL GROUP BY 1, 2`)
}

// CountReductions counts reductions by state, for the metrics endpoint.
func (s *Store) CountReductions(ctx context.Context) ([]StateCount, error) {
	return s.countBy(ctx, `SELECT state, '', count(*) FROM reductions GROUP BY 1`)
}

func (s *Store) countBy(ctx context.Context, q string) ([]StateCount, error) {
	rows, err := s.pool.Query(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StateCount
	for rows.Next() {
		var c StateCount
		if err := rows.Scan(&c.State, &c.Outcome, &c.N); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Ping checks that the metadata database answers (readiness).
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

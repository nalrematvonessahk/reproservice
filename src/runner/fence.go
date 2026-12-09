package runner

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Run fence (DEMO-74, FR02/FR09). The test-app database admits writes for at most one
// execution at a time, and only while that execution is open:
//
//   - repro_fence is a single row: the admitted run_id, a generation counter and a
//     state ('open' | 'sealed'; 'resetting' exists only inside the reset transaction,
//     which sets it back to 'open' before it commits).
//   - A BEFORE INSERT/UPDATE/DELETE row trigger on every owned table (the reset
//     profile's tables, see profile.go) locks that row FOR SHARE and rejects the write
//     unless the fence is open and the row belongs to the admitted run (the table's
//     run column = run_id; the controller uses the run id as the correlation key, so
//     a row's run column IS the execution that wrote it). The reset transaction's
//     own seed rows are admitted while the fence is 'resetting' and owned by that
//     transaction's xid.
//   - Reset (TRUNCATE + seed + admission of the next run) is one transaction, so a
//     stale write either commits before the truncation (and is removed by it) or is
//     checked against the new fence and rejected. Seal flips the fence to 'sealed';
//     its row lock waits for every in-flight write of the run (they hold FOR SHARE
//     until they commit), so once Seal returns no write of that run can ever commit.
//
// Lock order: a writer's statement holds its table's ROW EXCLUSIVE lock when its
// trigger locks the fence row; Reset takes the tables' ACCESS EXCLUSIVE locks
// (TRUNCATE) before it updates the fence; Seal and SealAll touch only the fence. So a
// fence/Reset cycle is impossible: Reset reaches the fence only after it holds every
// table, which means no writer holds a table or the fence any more. The demo services
// write with single-statement autocommit transactions. A multi-statement writer (fence
// FOR SHARE from its first statement, then another table) could meet TRUNCATE in a
// table-to-table lock cycle; PostgreSQL's deadlock detector aborts one side, and Reset
// is additionally bounded by lock_timeout. Every controller-side fence statement runs
// under lock_timeout, so a stuck writer becomes a bounded error (INFRA_ERROR), never an
// unbounded wait.
//
// A rejection raises SQLSTATE RF001, so the writing service gets an error, never a
// silent success. Rejections are also counted in the sequence repro_fence_rejections:
// nextval() is not transactional, so the count survives the rollback of the rejected
// write (a rejection log written by the rejected transaction itself would vanish with it).
//
// Scope and limits: the fence identifies an execution by its rows' order_id. A seed
// with rows that runs are expected to modify (e.g. shared stock) would need a
// different binding; the shipped seed is empty. All services connect with the same
// database role as the controller, which may disable triggers, so the fence stops
// stale writes of the platform's own services, not a deliberately hostile client.

// FenceSQLState is the SQLSTATE the fence trigger raises when it rejects a write.
const FenceSQLState = "RF001"

// fenceLockTimeout bounds every controller-side wait on a table or fence lock. It is
// longer than any single statement of the demo services (one-row INSERT/UPDATE) by
// orders of magnitude, and short enough that a stuck transaction surfaces as an
// INFRA_ERROR well inside the 15 s checkout window of the next run.
const fenceLockTimeout = "5s"

// fenceDDL is the part of the fence that does not depend on the profile. It is
// idempotent: it is applied at every controller start, so an existing test-app volume
// (whose init scripts never re-run) gets the fence without losing data.
//
// The trigger function is generic: the column that holds a row's execution id is its
// trigger argument (profile Table.RunColumn), read through to_jsonb so one function
// serves tables of any shape.
var fenceDDL = []string{
	// Serialise concurrent migrations (CREATE OR REPLACE FUNCTION is not concurrency-safe).
	`SELECT pg_advisory_xact_lock(7401740174)`,
	`CREATE TABLE IF NOT EXISTS repro_fence (
		id          SMALLINT PRIMARY KEY CHECK (id = 1),
		generation  BIGINT NOT NULL DEFAULT 0,
		run_id      TEXT,
		state       TEXT NOT NULL CHECK (state IN ('open','sealed','resetting')),
		reset_xid   XID8,
		updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
	)`,
	// A fresh fence admits nothing until the first reset opens it for a run.
	`INSERT INTO repro_fence (id, generation, run_id, state) VALUES (1, 0, NULL, 'sealed')
		ON CONFLICT (id) DO NOTHING`,
	`CREATE SEQUENCE IF NOT EXISTS repro_fence_rejections`,
	`CREATE OR REPLACE FUNCTION repro_fence_check() RETURNS trigger
	LANGUAGE plpgsql AS $fn$
	DECLARE
		f repro_fence%ROWTYPE;
		row_order TEXT;
		old_order TEXT;
	BEGIN
		IF TG_OP = 'DELETE' THEN
			row_order := to_jsonb(OLD) ->> TG_ARGV[0];
		ELSE
			row_order := to_jsonb(NEW) ->> TG_ARGV[0];
		END IF;
		IF TG_OP = 'UPDATE' THEN
			old_order := to_jsonb(OLD) ->> TG_ARGV[0];
		END IF;

		SELECT * INTO f FROM repro_fence WHERE id = 1 FOR SHARE;
		IF FOUND THEN
			-- Seed restore inside the reset transaction itself.
			IF f.state = 'resetting' AND f.reset_xid = pg_current_xact_id() THEN
				IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
				RETURN NEW;
			END IF;
			IF f.state = 'open' AND row_order = f.run_id THEN
				-- An UPDATE must not move a row out of (or into) the admitted run either.
				IF TG_OP = 'UPDATE' AND old_order IS DISTINCT FROM f.run_id THEN
					NULL; -- fall through to the rejection below
				ELSIF TG_OP = 'DELETE' THEN
					RETURN OLD;
				ELSE
					RETURN NEW;
				END IF;
			END IF;
		END IF;

		PERFORM nextval('repro_fence_rejections');
		RAISE EXCEPTION USING
			ERRCODE = 'RF001',
			MESSAGE = format('run fence: %s on %s for run key %s rejected (fence state %s, admitted run %s, generation %s)',
				TG_OP, TG_TABLE_NAME, coalesce(row_order, '<null>'),
				coalesce(f.state, '<missing>'), coalesce(f.run_id, '<none>'), coalesce(f.generation::text, '-'));
	END
	$fn$`,
	// The fence triggers are generated from the profile, so drop every one the platform
	// installed earlier (including the per-table names used before profiles existed and
	// those of tables that left the profile); the profile's are recreated right after,
	// in the same transaction.
	`DO $do$
	DECLARE t record;
	BEGIN
		FOR t IN
			SELECT g.tgname, n.nspname, c.relname
			FROM pg_trigger g
			JOIN pg_class c ON c.oid = g.tgrelid
			JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE g.tgfoid = 'repro_fence_check'::regproc AND NOT g.tgisinternal
		LOOP
			EXECUTE format('DROP TRIGGER %I ON %I.%I', t.tgname, t.nspname, t.relname);
		END LOOP;
	END
	$do$`,
}

// fenceTriggerSQL is the trigger that puts one owned table under the fence. Names are
// validated identifiers (Profile); the run column is a literal argument.
func fenceTriggerSQL(t Table) string {
	return `CREATE TRIGGER repro_fence BEFORE INSERT OR UPDATE OR DELETE ON ` + t.quoted() +
		` FOR EACH ROW EXECUTE FUNCTION repro_fence_check('` + t.RunColumn + `')`
}

// fenceExecer is the subset of pgxpool.Pool the fence needs; tests substitute a pool
// connected to a scratch database.
type fenceExecer interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// EnsureFence installs (or refreshes) the fence on the test-app database for the profile's tables. Safe to run
// on every start and on volumes created before DEMO-74: it creates what is missing,
// replaces the trigger function and triggers, and never touches table data.
func EnsureFence(ctx context.Context, db fenceExecer, p Profile) error {
	tx, err := db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("runner: begin fence migration: %w", err)
	}
	defer tx.Rollback(ctx)
	// Bounded: an idle transaction holding a table lock makes the migration fail (and
	// the controller retry) instead of hanging the controller's start.
	if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '`+fenceLockTimeout+`'`); err != nil {
		return fmt.Errorf("runner: fence migration: %w", err)
	}
	stmts := append([]string(nil), fenceDDL...)
	for _, t := range p.Tables {
		stmts = append(stmts, fenceTriggerSQL(t))
	}
	for _, stmt := range stmts {
		if _, err := tx.Exec(ctx, stmt); err != nil {
			return fmt.Errorf("runner: fence migration: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("runner: commit fence migration: %w", err)
	}
	return nil
}

// sealFence closes the fence. With runID != "" it seals only if that run is the one
// admitted and reports an error otherwise; with runID == "" it seals whatever is open
// (recovery). It returns once every in-flight write of the sealed run has finished.
func sealFence(ctx context.Context, db fenceExecer, runID string) error {
	tx, err := db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("runner: begin seal: %w", err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '`+fenceLockTimeout+`'`); err != nil {
		return fmt.Errorf("runner: seal: %w", err)
	}
	var state, admitted string
	err = tx.QueryRow(ctx, `SELECT state, coalesce(run_id,'') FROM repro_fence WHERE id = 1 FOR UPDATE`).Scan(&state, &admitted)
	if err != nil {
		return fmt.Errorf("runner: seal: lock fence: %w", err)
	}
	if runID != "" && admitted != runID {
		return fmt.Errorf("runner: seal: run %s is not the admitted run (fence: %s, run %q)", runID, state, admitted)
	}
	if _, err := tx.Exec(ctx, `UPDATE repro_fence SET state = 'sealed', reset_xid = NULL, updated_at = now() WHERE id = 1`); err != nil {
		return fmt.Errorf("runner: seal: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		// The outcome of a failed COMMIT is unknown; the caller treats the stand as
		// unsafe until a later seal or reset succeeds.
		return fmt.Errorf("runner: seal: commit: %w", err)
	}
	return nil
}

// IsFenceRejection reports whether err is the fence trigger rejecting a write.
func IsFenceRejection(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == FenceSQLState
}

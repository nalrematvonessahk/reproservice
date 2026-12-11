// Package runner implements the "Runner/reset" component from docs/07-architecture.md:
// restoring the test-app database to its seed state and verifying health before each
// candidate run. It intentionally does not accept arbitrary SQL or shell commands from
// callers (ADR-004) -- the only inputs are a fixed seed file shipped in this repo and a
// fixed list of service health URLs.
package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Runner struct {
	pool       *pgxpool.Pool
	seedPath   string
	seedSQL    string
	seedHash   string
	healthURLs []string
	httpClient *http.Client
	profile    Profile
}

// Option customises a Runner.
type Option func(*Runner)

// WithProfile sets the tables the runner owns; the default is DefaultProfile().
func WithProfile(p Profile) Option { return func(r *Runner) { r.profile = p } }

func New(pool *pgxpool.Pool, seedSQLPath string, healthURLs []string, opts ...Option) (*Runner, error) {
	b, err := os.ReadFile(seedSQLPath)
	if err != nil {
		return nil, fmt.Errorf("runner: read seed file: %w", err)
	}
	sum := sha256.Sum256(b)
	r := &Runner{
		pool:       pool,
		seedPath:   seedSQLPath,
		seedSQL:    string(b),
		seedHash:   hex.EncodeToString(sum[:]),
		healthURLs: healthURLs,
		httpClient: &http.Client{Timeout: 3 * time.Second},
		profile:    DefaultProfile(),
	}
	for _, o := range opts {
		o(r)
	}
	return r, nil
}

// SeedHash is compared against the scenario's recorded Environment.SeedHash per
// ADR-002: a replay against a mismatched seed must block, not silently proceed.
func (r *Runner) SeedHash() string { return r.seedHash }

// Reset restores the test-app tables to the seed state and admits runID as the only
// execution allowed to write to them (the run fence, see fence.go). Only the tables
// the profile lists are touched -- no other containers or volumes. Truncation, seed
// and admission are one transaction: a write of an earlier execution either committed
// before the truncation (and is removed by it) or meets a fence that no longer admits
// its run and is rejected. Any error (changed seed file, SQL failure, lock timeout,
// post-reset mismatch, failed health check) is returned so the caller does not start
// the run (FR02) and reports an infrastructure error, never an application failure.
func (r *Runner) Reset(ctx context.Context, runID string) error {
	// ADR-002 / docs/07-architecture.md: the seed hash is re-verified before every
	// reset, so an edited seed file blocks the run instead of silently changing the
	// starting state.
	cur, err := os.ReadFile(r.seedPath)
	if err != nil {
		return fmt.Errorf("runner: re-read seed file: %w", err)
	}
	if sum := sha256.Sum256(cur); hex.EncodeToString(sum[:]) != r.seedHash {
		return fmt.Errorf("runner: seed file changed since startup (hash mismatch); refusing to run")
	}
	if runID == "" {
		return fmt.Errorf("runner: reset needs the run id to admit")
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("runner: begin reset tx: %w", err)
	}
	defer tx.Rollback(ctx)

	// Bounded: a transaction that never finishes (e.g. a stuck write of an earlier run)
	// makes this reset fail as an infrastructure error instead of hanging.
	if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '`+fenceLockTimeout+`'`); err != nil {
		return fmt.Errorf("runner: reset: %w", err)
	}
	// Lock order (fence.go): the tables first -- TRUNCATE waits for every in-flight
	// write, each of which holds its table's lock until it ends -- then the fence row.
	if _, err := tx.Exec(ctx, r.profile.truncateSQL()); err != nil {
		return fmt.Errorf("runner: truncate: %w", err)
	}
	tag, err := tx.Exec(ctx, `UPDATE repro_fence SET state = 'resetting', run_id = NULL,
		reset_xid = pg_current_xact_id(), updated_at = now() WHERE id = 1`)
	if err != nil {
		return fmt.Errorf("runner: reset: lock fence: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("runner: reset: run fence is not installed (repro_fence has no row)")
	}
	if r.seedSQL != "" {
		if _, err := tx.Exec(ctx, r.seedSQL); err != nil {
			return fmt.Errorf("runner: apply seed: %w", err)
		}
	}
	want, err := countTables(ctx, tx, r.profile)
	if err != nil {
		return fmt.Errorf("runner: count seeded rows: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE repro_fence SET state = 'open', run_id = $1, reset_xid = NULL,
		generation = generation + 1, updated_at = now() WHERE id = 1`, runID); err != nil {
		return fmt.Errorf("runner: reset: admit run: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("runner: commit reset tx: %w", err)
	}

	// Post-commit verification: the committed state must still be exactly the seeded
	// state. With the fence only runID may write now, and it has not started yet.
	got, err := countTables(ctx, r.pool, r.profile)
	if err != nil {
		return fmt.Errorf("runner: verify reset: %w", err)
	}
	for _, t := range r.profile.Tables {
		if got[t.Name] != want[t.Name] {
			return fmt.Errorf("runner: reset verification failed: table %s has %d rows, seed state has %d", t.Name, got[t.Name], want[t.Name])
		}
	}
	return r.verifyHealth(ctx)
}

// Seal closes the fence for runID: once it returns, no write of runID can commit, and
// every write of runID that was in flight has finished. It fails (and seals nothing)
// if runID is not the admitted run.
func (r *Runner) Seal(ctx context.Context, runID string) error {
	if runID == "" {
		return fmt.Errorf("runner: seal needs a run id")
	}
	return sealFence(ctx, r.pool, runID)
}

// SealAll closes the fence for whichever run it admits (recovery after a controller
// restart or an interrupted cleanup).
func (r *Runner) SealAll(ctx context.Context) error { return sealFence(ctx, r.pool, "") }

// EnsureFence installs the run fence on the runner's database (see fence.go).
func (r *Runner) EnsureFence(ctx context.Context) error { return EnsureFence(ctx, r.pool, r.profile) }

type queryer interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func countTables(ctx context.Context, q queryer, p Profile) (map[string]int, error) {
	out := make(map[string]int, len(p.Tables))
	for _, t := range p.Tables {
		var n int
		if err := q.QueryRow(ctx, "SELECT count(*) FROM "+t.quoted()).Scan(&n); err != nil { // t is a validated identifier
			return nil, err
		}
		out[t.Name] = n
	}
	return out, nil
}

// verifyHealth is the post-reset check required before a run may leave RESETTING for
// READY (docs/07-architecture.md: after reset the seed hash and the health checks are compared).
func (r *Runner) verifyHealth(ctx context.Context) error {
	for _, url := range r.healthURLs {
		req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
		if err != nil {
			return fmt.Errorf("runner: build health request for %s: %w", url, err)
		}
		resp, err := r.httpClient.Do(req)
		if err != nil {
			return fmt.Errorf("runner: health check failed for %s: %w", url, err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			return fmt.Errorf("runner: health check for %s returned %d", url, resp.StatusCode)
		}
	}
	return nil
}

package runner

// PostgreSQL tests for the run fence (DEMO-74). They need a scratch server, never the
// stand's databases: set REPRO_TEST_PG_DSN to a superuser DSN of a disposable
// PostgreSQL 16, e.g.
//
//	docker run --rm -d --name repro-fence-pg -p 127.0.0.1:55432:5432 \
//	  -e POSTGRES_USER=t -e POSTGRES_PASSWORD=t -e POSTGRES_DB=t postgres:16-alpine
//	REPRO_TEST_PG_DSN=postgres://t:t@127.0.0.1:55432/t?sslmode=disable go test ./internal/runner/
//
// Each test creates and drops its own database. Without the variable they are skipped.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var fenceDBSeq atomic.Int64

// fenceDB creates a fresh database with the shipped test-app schema (as an existing,
// pre-DEMO-74 volume has it) and returns a pool on it. withFence also installs the fence.
func fenceDB(t *testing.T, withFence bool) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("REPRO_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("REPRO_TEST_PG_DSN not set (needs a disposable PostgreSQL)")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("fence_%d_%d", time.Now().UnixNano(), fenceDBSeq.Add(1))
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = name
	cfg.MaxConns = 16
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		admin.Close()
	})
	schemaSQL, err := os.ReadFile(filepath.Join("..", "..", "deploy", "sql", "testapp_schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(schemaSQL)); err != nil {
		t.Fatalf("apply testapp schema: %v", err)
	}
	if withFence {
		if err := EnsureFence(ctx, pool, DefaultProfile()); err != nil {
			t.Fatalf("EnsureFence: %v", err)
		}
	}
	return pool
}

func fenceRunner(t *testing.T, pool *pgxpool.Pool, seed string) *Runner {
	t.Helper()
	r, err := New(pool, writeSeed(t, []byte(seed)), nil)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func insertOrder(ctx context.Context, q interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, orderID string) error {
	_, err := q.Exec(ctx, `INSERT INTO orders (order_id, status) VALUES ($1, 'pending')`, orderID)
	return err
}

func insertReservation(ctx context.Context, pool *pgxpool.Pool, id, orderID string) error {
	_, err := pool.Exec(ctx, `INSERT INTO inventory_reservations (reservation_id, order_id, sku, status) VALUES ($1,$2,'sku','reserved')`, id, orderID)
	return err
}

func scalar(t *testing.T, pool *pgxpool.Pool, q string, args ...any) string {
	t.Helper()
	var s string
	if err := pool.QueryRow(context.Background(), q, args...).Scan(&s); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return s
}

func rejections(t *testing.T, pool *pgxpool.Pool) int64 {
	t.Helper()
	var v int64
	var called bool
	if err := pool.QueryRow(context.Background(), `SELECT last_value, is_called FROM repro_fence_rejections`).Scan(&v, &called); err != nil {
		t.Fatal(err)
	}
	if !called {
		return 0
	}
	return v
}

func mustReject(t *testing.T, err error, what string) {
	t.Helper()
	if !IsFenceRejection(err) {
		t.Fatalf("%s: want fence rejection (SQLSTATE %s), got %v", what, FenceSQLState, err)
	}
}

// waitForLockWait blocks until some backend (other than those already counted) is
// waiting on a lock, so a test can order concurrent steps without sleeps.
func waitForLockWaiters(t *testing.T, pool *pgxpool.Pool, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var got int
		pool.QueryRow(context.Background(),
			`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&got)
		if got >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("expected %d backends waiting on a lock", n)
}

func TestFenceDB_ExistingVolumeMigrationKeepsDataAndIsIdempotent(t *testing.T) {
	pool := fenceDB(t, false)
	ctx := context.Background()
	// Rows written before the fence existed (an existing volume).
	if err := insertOrder(ctx, pool, "legacy-1"); err != nil {
		t.Fatal(err)
	}
	if err := insertReservation(ctx, pool, "legacy-res", "legacy-1"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := EnsureFence(ctx, pool, DefaultProfile()); err != nil {
			t.Fatalf("EnsureFence #%d: %v", i+1, err)
		}
	}
	if got := scalar(t, pool, `SELECT (SELECT count(*) FROM orders)||','||(SELECT count(*) FROM inventory_reservations)`); got != "1,1" {
		t.Fatalf("migration changed existing data: %s", got)
	}
	if got := scalar(t, pool, `SELECT count(*)::text FROM pg_trigger WHERE tgfoid = 'repro_fence_check'::regproc AND NOT tgisinternal`); got != "3" {
		t.Fatalf("fence triggers = %s, want 3 (orders, payments, inventory_reservations)", got)
	}
	if got := scalar(t, pool, `SELECT state||','||generation||','||coalesce(run_id,'-') FROM repro_fence`); got != "sealed,0,-" {
		t.Fatalf("fresh fence = %s, want sealed,0,-", got)
	}
	// A sealed fence admits nothing, including rewrites of pre-existing rows.
	mustReject(t, insertOrder(ctx, pool, "anything"), "insert on a sealed fence")
	_, err := pool.Exec(ctx, `UPDATE orders SET status='x' WHERE order_id='legacy-1'`)
	mustReject(t, err, "update on a sealed fence")
	_, err = pool.Exec(ctx, `DELETE FROM orders WHERE order_id='legacy-1'`)
	mustReject(t, err, "delete on a sealed fence")
}

func TestFenceDB_AdmittedRunWritesStaleRunRejected(t *testing.T) {
	pool := fenceDB(t, true)
	ctx := context.Background()
	r := fenceRunner(t, pool, "")
	if err := r.Reset(ctx, "run-A"); err != nil {
		t.Fatal(err)
	}
	if err := insertOrder(ctx, pool, "run-A"); err != nil {
		t.Fatalf("admitted run's write rejected: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO payments (payment_id, order_id, status, amount_cents) VALUES ('p1','run-A','succeeded',1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE orders SET status='completed' WHERE order_id='run-A'`); err != nil {
		t.Fatal(err)
	}
	before := rejections(t, pool)
	mustReject(t, insertReservation(ctx, pool, "r-x", "run-other"), "write of a run that is not admitted")
	// Moving a row out of the admitted run is a write for another run.
	_, err := pool.Exec(ctx, `UPDATE orders SET order_id='run-other' WHERE order_id='run-A'`)
	mustReject(t, err, "update moving a row to another run")
	if got := rejections(t, pool); got != before+2 {
		t.Fatalf("rejection counter %d -> %d, want +2", before, got)
	}

	// The next reset removes run-A's rows and admits run-B only.
	if err := r.Reset(ctx, "run-B"); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, pool, `SELECT (SELECT count(*) FROM orders)+(SELECT count(*) FROM payments)||''`); got != "0" {
		t.Fatalf("reset left %s rows", got)
	}
	mustReject(t, insertReservation(ctx, pool, "late", "run-A"), "stale write after the next reset")
	if err := insertOrder(ctx, pool, "run-B"); err != nil {
		t.Fatalf("new run's write rejected: %v", err)
	}
	if got := scalar(t, pool, `SELECT state||','||generation||','||run_id FROM repro_fence`); got != "open,2,run-B" {
		t.Fatalf("fence = %s, want open,2,run-B", got)
	}
}

func TestFenceDB_SealStopsTheRunAndChecksOwnership(t *testing.T) {
	pool := fenceDB(t, true)
	ctx := context.Background()
	r := fenceRunner(t, pool, "")
	if err := r.Reset(ctx, "run-A"); err != nil {
		t.Fatal(err)
	}
	if err := r.Seal(ctx, "run-B"); err == nil {
		t.Fatal("sealing a run that is not admitted must fail")
	}
	if err := insertOrder(ctx, pool, "run-A"); err != nil {
		t.Fatalf("a failed foreign seal must not close the fence: %v", err)
	}
	if err := r.Seal(ctx, "run-A"); err != nil {
		t.Fatal(err)
	}
	mustReject(t, insertOrder(ctx, pool, "run-A-2"), "write after seal")
	_, err := pool.Exec(ctx, `UPDATE orders SET status='late' WHERE order_id='run-A'`)
	mustReject(t, err, "update after seal")
	if got := scalar(t, pool, `SELECT status FROM orders WHERE order_id='run-A'`); got != "pending" {
		t.Fatalf("sealed row changed: %s", got)
	}
	if err := r.SealAll(ctx); err != nil {
		t.Fatalf("SealAll on a sealed fence: %v", err)
	}
}

// A write that is in flight when the reset starts finishes first (TRUNCATE waits for
// it) and is then removed; it can never land after the new run was admitted.
func TestFenceDB_ConcurrentWriteVersusReset(t *testing.T) {
	pool := fenceDB(t, true)
	ctx := context.Background()
	r := fenceRunner(t, pool, "")
	if err := r.Reset(ctx, "run-A"); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if err := insertOrder(ctx, tx, "run-A"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- r.Reset(ctx, "run-B") }()
	waitForLockWaiters(t, pool, 1) // the reset waits for the open write
	select {
	case err := <-done:
		t.Fatalf("reset finished while a write of the previous run was open: %v", err)
	default:
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("reset: %v", err)
	}
	if got := scalar(t, pool, `SELECT count(*)::text FROM orders`); got != "0" {
		t.Fatalf("write committed before the truncation survived the reset: %s rows", got)
	}
	mustReject(t, insertOrder(ctx, pool, "run-A"), "previous run after reset")
}

// A write that never finishes makes the reset fail within the lock timeout, and the
// failed reset changes nothing: no truncation, the fence still admits the old run.
func TestFenceDB_ResetBoundedByLockTimeoutAndAtomic(t *testing.T) {
	pool := fenceDB(t, true)
	ctx := context.Background()
	r := fenceRunner(t, pool, "")
	if err := r.Reset(ctx, "run-A"); err != nil {
		t.Fatal(err)
	}
	if err := insertOrder(ctx, pool, "run-A"); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO payments (payment_id, order_id, status, amount_cents) VALUES ('p','run-A','succeeded',1)`); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	err = r.Reset(ctx, "run-B")
	if err == nil || !strings.Contains(err.Error(), "lock timeout") {
		t.Fatalf("reset with a stuck writer: want lock timeout error, got %v", err)
	}
	if d := time.Since(start); d > 8*time.Second {
		t.Fatalf("reset took %v; must be bounded by the lock timeout", d)
	}
	if got := scalar(t, pool, `SELECT state||','||run_id||','||generation FROM repro_fence`); got != "open,run-A,1" {
		t.Fatalf("failed reset changed the fence: %s", got)
	}
	if got := scalar(t, pool, `SELECT count(*)::text FROM orders`); got != "1" {
		t.Fatalf("failed reset truncated: %s rows", got)
	}
}

// Seal is linearised at its commit: it waits for every write of the run that holds
// the fence (FOR SHARE) -- including one that started while the seal was already
// waiting (PostgreSQL lets a share locker pass a queued exclusive one, and such a write
// still sees the fence open) -- and once it returns no write of the run can commit.
func TestFenceDB_ConcurrentWriteVersusSeal(t *testing.T) {
	pool := fenceDB(t, true)
	ctx := context.Background()
	r := fenceRunner(t, pool, "")
	if err := r.Reset(ctx, "run-A"); err != nil {
		t.Fatal(err)
	}
	tx1, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx1.Rollback(ctx)
	if err := insertOrder(ctx, tx1, "run-A"); err != nil {
		t.Fatal(err)
	}
	sealed := make(chan error, 1)
	go func() { sealed <- r.Seal(ctx, "run-A") }()
	waitForLockWaiters(t, pool, 1)

	tx2, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx2.Rollback(ctx)
	if _, err := tx2.Exec(ctx, `INSERT INTO payments (payment_id, order_id, status, amount_cents) VALUES ('p2','run-A','succeeded',1)`); err != nil {
		t.Fatalf("write started while the seal waits: %v", err)
	}
	if err := tx1.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	waitForLockWaiters(t, pool, 1) // still waiting: tx2 holds the fence
	select {
	case err := <-sealed:
		t.Fatalf("seal returned while a write of the run was still open: %v", err)
	default:
	}
	if err := tx2.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-sealed; err != nil {
		t.Fatalf("seal: %v", err)
	}
	mustReject(t, insertReservation(ctx, pool, "after", "run-A"), "write after the seal returned")
	if got := scalar(t, pool, `SELECT (SELECT count(*) FROM orders)||','||(SELECT count(*) FROM payments)||','||(SELECT count(*) FROM inventory_reservations)`); got != "1,1,0" {
		t.Fatalf("after seal (orders,payments,reservations) = %s, want 1,1,0", got)
	}
}

// A rolled-back write leaves nothing behind, and a rejected write is still counted
// although its own transaction rolls back.
func TestFenceDB_RollbackAndRejectionCountSurvivesRollback(t *testing.T) {
	pool := fenceDB(t, true)
	ctx := context.Background()
	r := fenceRunner(t, pool, "")
	if err := r.Reset(ctx, "run-A"); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := insertOrder(ctx, tx, "run-A"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	before := rejections(t, pool)
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	mustReject(t, insertOrder(ctx, tx, "stale"), "stale write in a transaction")
	tx.Rollback(ctx)
	if got := scalar(t, pool, `SELECT count(*)::text FROM orders`); got != "0" {
		t.Fatalf("rolled-back writes left %s rows", got)
	}
	if got := rejections(t, pool); got != before+1 {
		t.Fatalf("rejection counter %d -> %d; the count must survive the rollback", before, got)
	}
}

// Ambiguous client-side outcomes: a statement cancelled by its context and a session
// killed before COMMIT leave no row, and a seal behind a writer that never ends fails
// within the lock timeout instead of hanging (the controller then treats the stand as
// unsafe; the next reset still cannot complete until that writer is gone).
func TestFenceDB_InterruptedWritesAndBoundedSeal(t *testing.T) {
	pool := fenceDB(t, true)
	ctx := context.Background()
	r := fenceRunner(t, pool, "")
	if err := r.Reset(ctx, "run-A"); err != nil {
		t.Fatal(err)
	}

	cctx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	_, err := pool.Exec(cctx, `INSERT INTO orders (order_id, status) SELECT 'run-A', 'pending' FROM pg_sleep(3)`)
	cancel()
	if err == nil {
		t.Fatal("cancelled statement reported success")
	}

	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if conn != nil {
			conn.Conn().Close(context.Background())
			conn.Release()
		}
	}()
	var pid int
	conn.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid)
	if _, err := conn.Exec(ctx, `BEGIN`); err != nil {
		t.Fatal(err)
	}
	if err := insertOrder(ctx, conn, "run-A"); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := r.Seal(ctx, "run-A"); err == nil || !strings.Contains(err.Error(), "lock timeout") {
		t.Fatalf("seal behind an open writer: want lock timeout, got %v", err)
	}
	if d := time.Since(start); d > 8*time.Second {
		t.Fatalf("seal took %v; must be bounded", d)
	}
	if _, err := pool.Exec(ctx, `SELECT pg_terminate_backend($1)`, pid); err != nil {
		t.Fatal(err)
	}
	conn.Conn().Close(ctx)
	conn.Release()
	conn = nil
	if err := r.Seal(ctx, "run-A"); err != nil {
		t.Fatalf("seal after the writer died: %v", err)
	}
	if got := scalar(t, pool, `SELECT count(*)::text FROM orders`); got != "0" {
		t.Fatalf("interrupted writes left %s rows", got)
	}
}

// Seed rows are written by the reset transaction itself and admitted; nobody else can
// write while the fence is resetting (that state is never committed).
func TestFenceDB_SeedRowsAdmittedOnlyInsideReset(t *testing.T) {
	pool := fenceDB(t, true)
	ctx := context.Background()
	r := fenceRunner(t, pool, "INSERT INTO orders (order_id, status) VALUES ('seed-order', 'seeded');\n")
	if err := r.Reset(ctx, "run-A"); err != nil {
		t.Fatalf("reset with a non-empty seed: %v", err)
	}
	if got := scalar(t, pool, `SELECT status FROM orders WHERE order_id='seed-order'`); got != "seeded" {
		t.Fatalf("seed row = %q", got)
	}
	// Documented limit: the admitted run may not rewrite seed rows (other order_id).
	_, err := pool.Exec(ctx, `UPDATE orders SET status='x' WHERE order_id='seed-order'`)
	mustReject(t, err, "run rewriting a seed row")
	// Nor take a foreign row over by moving it INTO the admitted run (NEW.order_id is
	// the admitted run; OLD.order_id is not).
	_, err = pool.Exec(ctx, `UPDATE orders SET order_id='run-A' WHERE order_id='seed-order'`)
	mustReject(t, err, "update moving a foreign row into the admitted run")
	if got := scalar(t, pool, `SELECT count(*)::text FROM repro_fence WHERE state='resetting'`); got != "0" {
		t.Fatal("a 'resetting' fence was committed")
	}
}

func TestIsFenceRejection(t *testing.T) {
	if !IsFenceRejection(fmt.Errorf("wrapped: %w", &pgconn.PgError{Code: FenceSQLState})) {
		t.Fatal("wrapped RF001 not recognised")
	}
	if IsFenceRejection(&pgconn.PgError{Code: "23505"}) || IsFenceRejection(errors.New("RF001")) {
		t.Fatal("false positive")
	}
}

// The fence migration at controller start is bounded: behind a transaction that holds
// a table lock it fails (and the controller retries) instead of hanging.
func TestFenceDB_MigrationBoundedByLockTimeout(t *testing.T) {
	pool := fenceDB(t, true)
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `LOCK TABLE payments IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := EnsureFence(ctx, pool, DefaultProfile()); err == nil || !strings.Contains(err.Error(), "lock timeout") {
		t.Fatalf("migration behind a held lock: %v, want lock timeout", err)
	}
	if d := time.Since(start); d > 8*time.Second {
		t.Fatalf("migration took %v", d)
	}
	tx.Rollback(ctx)
	if err := EnsureFence(ctx, pool, DefaultProfile()); err != nil {
		t.Fatalf("migration after the lock was released: %v", err)
	}
}

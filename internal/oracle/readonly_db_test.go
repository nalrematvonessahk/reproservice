package oracle

// PostgreSQL test for the read-only guarantee of catalog checks. It needs a scratch
// server, never the stand's databases: set REPRO_TEST_PG_DSN to a superuser DSN of a
// disposable PostgreSQL 16 (see internal/runner/fence_db_test.go). Without it, it is skipped.

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func scratchDB(t *testing.T) *pgxpool.Pool {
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
	name := fmt.Sprintf("oracle_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		admin.Close()
	})
	return pool
}

func TestCheck_CatalogQueryCannotWrite(t *testing.T) {
	pool := scratchDB(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `CREATE TABLE items (k text, n int); INSERT INTO items VALUES ('a', 1)`); err != nil {
		t.Fatal(err)
	}
	// A data-modifying CTE that still returns one count: only READ ONLY stops it.
	c, err := ParseCatalog([]byte(`{"invariants":[
	  {"id":"reads","query":"SELECT count(*) FROM items WHERE k = $1","expected":1,"original_failure":"above"},
	  {"id":"writes","query":"WITH d AS (DELETE FROM items WHERE k = $1 RETURNING 1) SELECT count(*) FROM d","expected":1,"original_failure":"above"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	o := New(pool, c)

	a, err := o.Check(ctx, "reads", "a")
	if err != nil || a.Violated || a.Actual != "1" {
		t.Fatalf("read check = %+v, %v", a, err)
	}
	a, err = o.Check(ctx, "writes", "a")
	if err == nil || !a.InfraError || a.Violated {
		t.Fatalf("writing check = %+v, %v; want an infra error", a, err)
	}
	if !strings.Contains(err.Error(), "read-only") {
		t.Errorf("error %q does not come from the read-only transaction", err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM items`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("rows after the writing check = %d, %v; the row must survive", n, err)
	}
}

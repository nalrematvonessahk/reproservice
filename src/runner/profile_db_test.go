package runner

import (
	"context"
	"strings"
	"testing"
)

// A second stand profile (DEMO-76): a ticketing system with its own tables and run
// column names. Needs the scratch PostgreSQL described in fence_db_test.go.

const ticketsSchema = `
CREATE TABLE tickets  (ticket_id TEXT PRIMARY KEY, run_ref TEXT NOT NULL, title TEXT NOT NULL);
CREATE TABLE comments (comment_id SERIAL PRIMARY KEY, run_ref TEXT NOT NULL, ticket_id TEXT NOT NULL, body TEXT NOT NULL);
CREATE TABLE audit    (id SERIAL PRIMARY KEY, note TEXT);`

var ticketsProfile = Profile{Tables: []Table{
	{Name: "tickets", RunColumn: "run_ref"},
	{Name: "comments", RunColumn: "run_ref"},
}}

func ticketsDB(t *testing.T) (*Runner, context.Context) {
	t.Helper()
	pool := fenceDB(t, false)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, ticketsSchema); err != nil {
		t.Fatal(err)
	}
	if err := EnsureFence(ctx, pool, ticketsProfile); err != nil {
		t.Fatalf("EnsureFence: %v", err)
	}
	seed := `INSERT INTO tickets (ticket_id, run_ref, title) VALUES ('T-1','seed','baseline');`
	r, err := New(pool, writeSeed(t, []byte(seed)), nil, WithProfile(ticketsProfile))
	if err != nil {
		t.Fatal(err)
	}
	return r, ctx
}

func TestProfileDB_SecondProfileResetFenceAndSeal(t *testing.T) {
	r, ctx := ticketsDB(t)
	pool := r.pool

	// Data of an earlier execution, then a reset for run-1: it truncates the profile's
	// tables, restores the seed, admits run-1.
	if err := r.Reset(ctx, "run-1"); err != nil {
		t.Fatalf("Reset: %v", err)
	}
	if got := scalar(t, pool, `SELECT count(*)::text FROM tickets`); got != "1" {
		t.Fatalf("seed row missing after reset: tickets has %s rows", got)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO comments (run_ref, ticket_id, body) VALUES ('run-1','T-1','ok')`); err != nil {
		t.Fatalf("admitted run must write: %v", err)
	}
	_, err := pool.Exec(ctx, `INSERT INTO comments (run_ref, ticket_id, body) VALUES ('run-0','T-1','stale')`)
	if !IsFenceRejection(err) {
		t.Fatalf("stale run write: err = %v, want a fence rejection", err)
	}
	if err != nil && !strings.Contains(err.Error(), "comments") {
		t.Fatalf("rejection should name the table: %v", err)
	}

	// A table outside the profile is not the platform's: untouched by reset, not fenced.
	if _, err := pool.Exec(ctx, `INSERT INTO audit (note) VALUES ('keep me')`); err != nil {
		t.Fatalf("table outside the profile must not be fenced: %v", err)
	}
	if err := r.Seal(ctx, "run-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO comments (run_ref, ticket_id, body) VALUES ('run-1','T-1','late')`); !IsFenceRejection(err) {
		t.Fatalf("write after seal: err = %v, want a fence rejection", err)
	}
	if err := r.Reset(ctx, "run-2"); err != nil {
		t.Fatalf("second Reset: %v", err)
	}
	if got := scalar(t, pool, `SELECT count(*)::text FROM comments`); got != "0" {
		t.Fatalf("reset left %s comments", got)
	}
	if got := scalar(t, pool, `SELECT count(*)::text FROM audit`); got != "1" {
		t.Fatalf("reset touched a table outside the profile: audit has %s rows", got)
	}
}

func TestProfileDB_ProfileChangeReplacesTriggers(t *testing.T) {
	// A volume fenced under the demo profile (with the pre-profile per-table trigger
	// names) is migrated to another profile: no stale trigger is left behind.
	pool := fenceDB(t, false)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, ticketsSchema); err != nil {
		t.Fatal(err)
	}
	if err := EnsureFence(ctx, pool, DefaultProfile()); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `ALTER TRIGGER repro_fence ON orders RENAME TO repro_fence_orders`); err != nil {
		t.Fatal(err)
	}
	if err := EnsureFence(ctx, pool, ticketsProfile); err != nil {
		t.Fatal(err)
	}
	got := scalar(t, pool, `SELECT string_agg(c.relname, ',' ORDER BY c.relname) FROM pg_trigger g JOIN pg_class c ON c.oid = g.tgrelid
		WHERE g.tgfoid = 'repro_fence_check'::regproc AND NOT g.tgisinternal`)
	if got != "comments,tickets" {
		t.Fatalf("fenced tables after migration = %s, want comments,tickets", got)
	}
	// The old tables accept any write again.
	if err := insertOrder(ctx, pool, "anything"); err != nil {
		t.Fatalf("a table that left the profile must be unfenced: %v", err)
	}
}

func TestProfileDB_MissingTableFailsMigration(t *testing.T) {
	pool := fenceDB(t, false)
	err := EnsureFence(context.Background(), pool, Profile{Tables: []Table{{Name: "no_such_table", RunColumn: "k"}}})
	if err == nil || !strings.Contains(err.Error(), "no_such_table") {
		t.Fatalf("err = %v, want the missing table named", err)
	}
}

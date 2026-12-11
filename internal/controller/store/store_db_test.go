package store

// PostgreSQL tests for the DEMO-74 journal/recovery rules. Like internal/runner's fence
// tests they need a disposable PostgreSQL 16, never the stand's metadata database:
// set REPRO_TEST_PG_DSN (superuser DSN); each test creates and drops its own database.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"reproservice/internal/schema"
)

func metaDB(t *testing.T) *Store {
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
	name := fmt.Sprintf("meta_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	cfg, _ := pgxpool.ParseConfig(dsn)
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
	ddl, err := os.ReadFile(filepath.Join("..", "..", "..", "deploy", "sql", "metadata_schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(ddl)); err != nil {
		t.Fatal(err)
	}
	st := New(pool)
	if _, err := pool.Exec(ctx, `INSERT INTO scenario_versions (version_id, scenario_id, body) VALUES ('v1','sc1','{}')`); err != nil {
		t.Fatal(err)
	}
	return st
}

func addRun(t *testing.T, st *Store, id string, state schema.RunState) {
	t.Helper()
	if _, err := st.CreateRun(context.Background(), &schema.Run{RunID: id, ScenarioID: "sc1", VersionID: "v1",
		IdempotencyKey: id, State: state}); err != nil {
		t.Fatal(err)
	}
}

func ev(runID, id string) schema.Event {
	return schema.Event{EventID: id, RunID: runID, LogicalOperation: "op", Source: "orders", Target: "payments",
		Method: "POST", NormalizedPath: "/charge", Attempt: 1, Phase: schema.PhaseResponse, Result: schema.ResultForwarded}
}

func TestStoreDB_InsertEventOnlyWhileRunInProgress(t *testing.T) {
	st := metaDB(t)
	ctx := context.Background()
	addRun(t, st, "r-running", schema.StateRunning)
	if err := st.InsertEvent(ctx, ev("r-running", "e1")); err != nil {
		t.Fatalf("event of a running run: %v", err)
	}
	if err := st.InsertEvent(ctx, ev("r-running", "e1")); err != nil {
		t.Fatalf("replayed event id must be accepted without a second row: %v", err)
	}
	for _, term := range []schema.RunState{schema.StateCompleted, schema.StateCancelled, schema.StateInfraError} {
		id := "r-" + string(term)
		addRun(t, st, id, term)
		if err := st.InsertEvent(ctx, ev(id, "e-"+id)); !errors.Is(err, ErrRunFinalized) {
			t.Fatalf("event of a %s run: %v, want ErrRunFinalized", term, err)
		}
	}
	if err := st.InsertEvent(ctx, ev("no-such-run", "e-x")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("event of an unknown run: %v, want ErrNotFound", err)
	}
	evs, err := st.ListEvents(ctx, "r-running", time.Time{}, 10)
	if err != nil || len(evs) != 1 {
		t.Fatalf("journal of the running run: %d events, %v", len(evs), err)
	}
	var n int
	st.pool.QueryRow(ctx, `SELECT count(*) FROM events`).Scan(&n)
	if n != 1 {
		t.Fatalf("%d events stored, want 1", n)
	}
}

func TestStoreDB_MarkInterruptedClosesOnlyUnfinishedWork(t *testing.T) {
	st := metaDB(t)
	ctx := context.Background()
	for _, s := range []schema.RunState{schema.StateValidating, schema.StateResetting, schema.StateRunning, schema.StateAsserting,
		schema.StateCompleted, schema.StateCancelled, schema.StateInfraError} {
		addRun(t, st, "r-"+string(s), s)
	}
	if err := st.SetOutcome(ctx, "r-COMPLETED", schema.OutcomePass, ""); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveReduction(ctx, schema.Reduction{ReductionID: "red-run", RunID: "r-COMPLETED", State: "RUNNING"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveReduction(ctx, schema.Reduction{ReductionID: "red-done", RunID: "r-COMPLETED", State: "COMPLETED", StopReason: "minimal"}); err != nil {
		t.Fatal(err)
	}
	runs, reds, err := st.MarkInterrupted(ctx, "controller restarted")
	if err != nil || runs != 4 || reds != 1 {
		t.Fatalf("MarkInterrupted = %d runs, %d reductions, %v; want 4, 1", runs, reds, err)
	}
	for _, s := range []string{"VALIDATING", "RESETTING", "RUNNING", "ASSERTING"} {
		r, _ := st.GetRun(ctx, "r-"+s)
		if r.State != schema.StateInfraError || r.StopReason != "controller restarted" {
			t.Fatalf("run in %s after restart: %s %q", s, r.State, r.StopReason)
		}
	}
	if r, _ := st.GetRun(ctx, "r-COMPLETED"); r.State != schema.StateCompleted || r.Outcome != schema.OutcomePass {
		t.Fatalf("a finished run was rewritten: %+v", r)
	}
	if r, _ := st.GetReduction(ctx, "red-run"); r.State != "INTERRUPTED" || r.StopReason != "INFRA_ERROR" || r.Error != "controller restarted" {
		t.Fatalf("interrupted reduction: %+v", r)
	}
	if r, _ := st.GetReduction(ctx, "red-done"); r.State != "COMPLETED" || r.StopReason != "minimal" {
		t.Fatalf("a finished reduction was rewritten: %+v", r)
	}
	if runs, reds, _ := st.MarkInterrupted(ctx, "again"); runs != 0 || reds != 0 {
		t.Fatalf("second MarkInterrupted changed %d runs, %d reductions", runs, reds)
	}
}

// FR15: the gRPC status of an event survives storage; OK (0) stays distinct from an
// HTTP event's missing status.
func TestStoreDB_EventGRPCStatus(t *testing.T) {
	st := metaDB(t)
	ctx := context.Background()
	addRun(t, st, "r", schema.StateRunning)
	ok, unavailable := 0, 14
	in := map[string]*int{"e-http": nil, "e-ok": &ok, "e-unavailable": &unavailable}
	for id, code := range in {
		e := ev("r", id)
		e.GRPCStatus = code
		if err := st.InsertEvent(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	evs, err := st.ListEvents(ctx, "r", time.Time{}, 10)
	if err != nil || len(evs) != 3 {
		t.Fatalf("ListEvents: %d events, %v", len(evs), err)
	}
	for _, e := range evs {
		want, got := in[e.EventID], e.GRPCStatus
		if (want == nil) != (got == nil) || (want != nil && *want != *got) {
			t.Fatalf("%s: grpc_status %v, want %v", e.EventID, got, want)
		}
	}
}

// A metadata volume created before FR15 has no grpc_status column; EnsureSchema adds it.
func TestStoreDB_EnsureSchemaAddsGRPCStatusColumn(t *testing.T) {
	st := metaDB(t)
	ctx := context.Background()
	if _, err := st.pool.Exec(ctx, `ALTER TABLE events DROP COLUMN grpc_status`); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureSchema(ctx); err != nil {
		t.Fatalf("EnsureSchema: %v", err)
	}
	if err := st.EnsureSchema(ctx); err != nil {
		t.Fatalf("EnsureSchema is not idempotent: %v", err)
	}
	addRun(t, st, "r", schema.StateRunning)
	code := 14
	e := ev("r", "e1")
	e.GRPCStatus = &code
	if err := st.InsertEvent(ctx, e); err != nil {
		t.Fatalf("insert after migration: %v", err)
	}
}

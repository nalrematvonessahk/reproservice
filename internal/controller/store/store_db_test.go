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

// listRun creates a run with the given creation time, scenario and reduction.
func listRun(t *testing.T, st *Store, id, scenario, reduction string, at time.Time) {
	t.Helper()
	ctx := context.Background()
	if scenario != "sc1" {
		if _, err := st.pool.Exec(ctx, `INSERT INTO scenario_versions (version_id, scenario_id, body) VALUES ($1,$2,'{}') ON CONFLICT DO NOTHING`, "v-"+scenario, scenario); err != nil {
			t.Fatal(err)
		}
	}
	version := "v1"
	if scenario != "sc1" {
		version = "v-" + scenario
	}
	if _, err := st.CreateRun(ctx, &schema.Run{RunID: id, ScenarioID: scenario, VersionID: version,
		IdempotencyKey: id, State: schema.StateValidating, ReductionID: reduction}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.pool.Exec(ctx, `UPDATE runs SET created_at=$2 WHERE run_id=$1`, id, at); err != nil {
		t.Fatal(err)
	}
}

func runIDs(runs []schema.Run) []string {
	out := []string{}
	for _, r := range runs {
		out = append(out, r.RunID)
	}
	return out
}

func TestStoreDB_ListRunsPagesWithoutGapsOrRepeats(t *testing.T) {
	st := metaDB(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	// r2, r3 and r4 share a timestamp: paging must still be total.
	listRun(t, st, "r1", "sc1", "", t0)
	listRun(t, st, "r2", "sc1", "", t0.Add(time.Second))
	listRun(t, st, "r3", "sc1", "", t0.Add(time.Second))
	listRun(t, st, "r4", "sc2", "", t0.Add(time.Second))
	listRun(t, st, "r5", "sc1", "", t0.Add(2*time.Second))
	listRun(t, st, "r1-red-c1", "sc1", "red", t0.Add(3*time.Second))
	listRun(t, st, "r1-red-c2", "sc1", "red", t0.Add(4*time.Second))

	var all []string
	after := ""
	for page := 0; page < 10; page++ {
		runs, err := st.ListRuns(ctx, RunFilter{After: after, Limit: 2})
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, runIDs(runs)...)
		if len(runs) < 2 {
			break
		}
		after = runs[len(runs)-1].RunID
	}
	if want := []string{"r5", "r4", "r3", "r2", "r1"}; fmt.Sprint(all) != fmt.Sprint(want) {
		t.Fatalf("pages = %v, want %v (newest first, no candidate runs)", all, want)
	}

	cands, err := st.ListRuns(ctx, RunFilter{ReductionID: "red", Limit: 10})
	if err != nil || fmt.Sprint(runIDs(cands)) != "[r1-red-c2 r1-red-c1]" {
		t.Fatalf("candidate runs = %v, %v", runIDs(cands), err)
	}
	if cands[0].ReductionID != "red" {
		t.Fatalf("reduction_id not returned: %+v", cands[0])
	}
	sc2, err := st.ListRuns(ctx, RunFilter{ScenarioID: "sc2", Limit: 10})
	if err != nil || fmt.Sprint(runIDs(sc2)) != "[r4]" {
		t.Fatalf("scenario filter = %v, %v", runIDs(sc2), err)
	}
	if _, err := st.ListRuns(ctx, RunFilter{After: "nope", Limit: 10}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown cursor: %v, want ErrNotFound", err)
	}
	for _, bad := range []int{0, MaxListRuns + 1} {
		if _, err := st.ListRuns(ctx, RunFilter{Limit: bad}); err == nil {
			t.Fatalf("limit %d accepted", bad)
		}
	}
}

// A metadata volume from before the run list has candidate runs without reduction_id;
// EnsureSchema adds the column and fills it from candidates, so they leave the list.
func TestStoreDB_EnsureSchemaBackfillsCandidateRuns(t *testing.T) {
	st := metaDB(t)
	ctx := context.Background()
	if _, err := st.pool.Exec(ctx, `DROP INDEX idx_runs_listing; ALTER TABLE runs DROP COLUMN reduction_id`); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"parent", "parent-red-c1"} {
		if _, err := st.pool.Exec(ctx, `INSERT INTO runs (run_id, scenario_id, version_id, idempotency_key, state) VALUES ($1,'sc1','v1',$1,'COMPLETED')`, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.pool.Exec(ctx, `INSERT INTO candidates (candidate_id, reduction_id, run_id, intervention_ids, outcome) VALUES ('parent-red-c1','red','parent','[]','PASS')`); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureSchema(ctx); err != nil {
		t.Fatalf("EnsureSchema: %v", err)
	}
	if err := st.EnsureSchema(ctx); err != nil {
		t.Fatalf("EnsureSchema is not idempotent: %v", err)
	}
	runs, err := st.ListRuns(ctx, RunFilter{Limit: 10})
	if err != nil || fmt.Sprint(runIDs(runs)) != "[parent]" {
		t.Fatalf("engineer's runs = %v, %v", runIDs(runs), err)
	}
	c, err := st.GetRun(ctx, "parent-red-c1")
	if err != nil || c.ReductionID != "red" {
		t.Fatalf("backfilled candidate run = %+v, %v", c, err)
	}
}

func TestStoreDB_CountRunsExcludesCandidateRuns(t *testing.T) {
	st := metaDB(t)
	ctx := context.Background()
	t0 := time.Now()
	listRun(t, st, "a", "sc1", "", t0)
	listRun(t, st, "b", "sc1", "", t0)
	listRun(t, st, "a-red-c1", "sc1", "red", t0)
	if err := st.SetOutcome(ctx, "b", schema.OutcomePass, ""); err != nil {
		t.Fatal(err)
	}
	got, err := st.CountRuns(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var total int64
	for _, c := range got {
		total += c.N
	}
	if total != 2 {
		t.Fatalf("counts = %+v, want 2 runs (the candidate run excluded)", got)
	}
	if err := st.SaveReduction(ctx, schema.Reduction{ReductionID: "red", RunID: "a", State: "RUNNING"}); err != nil {
		t.Fatal(err)
	}
	reds, err := st.CountReductions(ctx)
	if err != nil || len(reds) != 1 || reds[0].State != "RUNNING" || reds[0].N != 1 {
		t.Fatalf("reductions = %+v, %v", reds, err)
	}
	if err := st.Ping(ctx); err != nil {
		t.Fatal(err)
	}
}

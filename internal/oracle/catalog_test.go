package oracle

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reproservice/internal/schema"
)

func TestParseCatalog_RejectsInvalidEntries(t *testing.T) {
	entry := func(fields string) string {
		return `{"invariants":[{` + fields + `}]}`
	}
	const ok = `"id":"stock_not_negative","query":"SELECT count(*) FROM stock WHERE sku = $1 AND qty < 0","expected":0,"original_failure":"above"`
	tests := []struct {
		name string
		doc  string
		want string
	}{
		{"not json", `{`, "parse"},
		{"unknown field", `{"invariants":[{` + ok + `,"sql":"x"}]}`, "unknown field"},
		{"empty catalog", `{"invariants":[]}`, "no invariants"},
		{"bad id", entry(strings.Replace(ok, "stock_not_negative", "Stock-Not-Negative", 1)), "must match"},
		{"empty query", entry(`"id":"a","query":"  ","expected":0,"original_failure":"above"`), "query is empty"},
		{"no correlation key", entry(`"id":"a","query":"SELECT count(*) FROM stock","expected":0,"original_failure":"above"`), "$1"},
		{"second parameter", entry(`"id":"a","query":"SELECT count(*) FROM s WHERE a = $1 AND b = $2","expected":0,"original_failure":"above"`), "only $1"},
		{"two statements", entry(`"id":"a","query":"SELECT count(*) FROM s WHERE a = $1; DELETE FROM s","expected":0,"original_failure":"above"`), "single statement"},
		{"missing direction", entry(`"id":"a","query":"SELECT count(*) FROM s WHERE a = $1","expected":0`), "original_failure"},
		{"bad direction", entry(`"id":"a","query":"SELECT count(*) FROM s WHERE a = $1","expected":0,"original_failure":"up"`), "original_failure"},
		{"negative timeout", entry(ok + `,"timeout_ms":-1`), "timeout_ms"},
		{"timeout over a minute", entry(ok + `,"timeout_ms":60001`), "timeout_ms"},
		{"duplicate id", `{"invariants":[{` + ok + `},{` + ok + `}]}`, "duplicate id"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseCatalog([]byte(tc.doc))
			if err == nil {
				t.Fatal("invalid catalog accepted")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}
		})
	}
}

func TestParseCatalog_AcceptsTrailingSemicolonAndRepeatedKey(t *testing.T) {
	c, err := ParseCatalog([]byte(`{"invariants":[{"id":"a","query":"SELECT count(*) FROM s WHERE a = $1 OR b = $1;","expected":2,"original_failure":"any","timeout_ms":60000}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if !c.Known("a") || c.Known("b") {
		t.Fatalf("Known: a=%v b=%v", c.Known("a"), c.Known("b"))
	}
}

func TestDefaultCatalog_HasExactlyTheDemoInvariants(t *testing.T) {
	c := DefaultCatalog()
	want := []string{"order_effects_exactly_once", "paid_order_is_reserved", "payment_exactly_once", "reservation_exactly_once"}
	if len(c.byID) != len(want) {
		t.Fatalf("default catalog = %v, want %v", c.byID, want)
	}
	for _, id := range want {
		if !c.Known(id) {
			t.Errorf("default catalog lacks %s", id)
		}
	}
}

func TestLoadCatalog_EmptyPathIsDefaultAndFileIsRead(t *testing.T) {
	c, err := LoadCatalog("")
	if err != nil || !c.Known("payment_exactly_once") {
		t.Fatalf("LoadCatalog(\"\") = %v, %v", c, err)
	}
	path := filepath.Join(t.TempDir(), "catalog.json")
	doc := `{"invariants":[{"id":"booking_once","query":"SELECT count(*) FROM bookings WHERE request_id = $1","expected":1,"original_failure":"above"}]}`
	if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err = LoadCatalog(path)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Known("booking_once") || c.Known("payment_exactly_once") {
		t.Fatal("an operator catalog replaces the default one, it does not merge with it")
	}
	if _, err := LoadCatalog(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Fatal("a missing catalog file must be an error, not a silent fallback to the demo")
	}
}

func TestEvaluate_DirectionDecidesOriginalVersusOtherFailure(t *testing.T) {
	inv := func(d Direction) Invariant {
		return Invariant{ID: "x", Expected: 1, OriginalFailure: d}
	}
	tests := []struct {
		dir    Direction
		actual int
		kind   schema.ViolationKind
	}{
		{Above, 1, ""},
		{Above, 2, schema.ViolationOriginal},
		{Above, 0, schema.ViolationOther},
		{Below, 0, schema.ViolationOriginal},
		{Below, 3, schema.ViolationOther},
		{Any, 0, schema.ViolationOriginal},
		{Any, 2, schema.ViolationOriginal},
		{Any, 1, ""},
	}
	for _, tc := range tests {
		a := Evaluate(inv(tc.dir), tc.actual)
		if a.Violated != (tc.actual != 1) || a.Kind != tc.kind {
			t.Errorf("%s actual=%d: violated=%v kind=%q, want kind %q", tc.dir, tc.actual, a.Violated, a.Kind, tc.kind)
		}
		if a.InfraError {
			t.Errorf("%s actual=%d: a verdict is never an infra error", tc.dir, tc.actual)
		}
	}
}

func TestCheck_OperatorCatalogQueryRunsWithKeyAsBindParameter(t *testing.T) {
	c, err := ParseCatalog([]byte(`{"invariants":[{"id":"stock_not_negative","query":"SELECT count(*) FROM stock WHERE sku = $1 AND qty < 0","expected":0,"original_failure":"above"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	q := &fakeQuerier{row: fakeRow{count: 1}}
	a, err := (&Oracle{db: q, catalog: c}).Check(context.Background(), "stock_not_negative", "sku'1")
	if err != nil {
		t.Fatal(err)
	}
	if q.sql != "SELECT count(*) FROM stock WHERE sku = $1 AND qty < 0" || len(q.args) != 1 || q.args[0] != "sku'1" {
		t.Fatalf("query %q args %#v", q.sql, q.args)
	}
	if _, ok := q.ctx.Deadline(); !ok {
		t.Fatal("the check must run under a timeout")
	}
	want := schema.Assertion{InvariantID: "stock_not_negative", Expected: "0", Actual: "1", Violated: true, Kind: schema.ViolationOriginal}
	if a != want {
		t.Fatalf("assertion = %+v, want %+v", a, want)
	}
	// The default invariant is not available once an operator catalog is loaded.
	if _, err := (&Oracle{db: q, catalog: c}).Check(context.Background(), "payment_exactly_once", "o"); err == nil {
		t.Fatal("invariant outside the loaded catalog was checked")
	}
}

// The shipped example must stay a valid catalog and keep the demo invariant identical
// to the default one, so switching to it changes nothing for the demo scenarios.
func TestExampleCatalogFile_ParsesAndMatchesDefaultDemoInvariant(t *testing.T) {
	c, err := LoadCatalog(filepath.Join("..", "..", "config", "oracle-catalog.example.json"))
	if err != nil {
		t.Fatal(err)
	}
	got, ok := c.Lookup("payment_exactly_once")
	want, _ := DefaultCatalog().Lookup("payment_exactly_once")
	if !ok || got.Query != want.Query || got.Expected != want.Expected || got.OriginalFailure != want.OriginalFailure {
		t.Fatalf("example payment_exactly_once = %+v, default %+v", got, want)
	}
}

package runner

import (
	"strings"
	"testing"
)

func TestDefaultProfile_IsTheDemoStand(t *testing.T) {
	p := DefaultProfile()
	var names []string
	for _, tb := range p.Tables {
		if tb.RunColumn != "order_id" {
			t.Errorf("%s: run column %q, want order_id", tb.Name, tb.RunColumn)
		}
		names = append(names, tb.Name)
	}
	if got := strings.Join(names, ","); got != "orders,payments,inventory_reservations" {
		t.Fatalf("default tables = %s", got)
	}
	if got, want := p.truncateSQL(), `TRUNCATE "orders", "payments", "inventory_reservations"`; got != want {
		t.Fatalf("truncateSQL = %s, want %s", got, want)
	}
}

func TestParseProfile_RejectsBadInput(t *testing.T) {
	cases := []struct{ name, doc, want string }{
		{"not json", `{`, "parse"},
		{"unknown field", `{"tables":[{"name":"a","run_column":"b","sql":"x"}]}`, "unknown field"},
		{"empty", `{"tables":[]}`, "no tables"},
		{"injection in name", `{"tables":[{"name":"a; DROP TABLE b","run_column":"k"}]}`, "name"},
		{"uppercase name", `{"tables":[{"name":"Orders","run_column":"k"}]}`, "name"},
		{"qualified name", `{"tables":[{"name":"public.orders","run_column":"k"}]}`, "name"},
		{"missing run column", `{"tables":[{"name":"a"}]}`, "run_column"},
		{"quote in run column", `{"tables":[{"name":"a","run_column":"k')--"}]}`, "run_column"},
		{"duplicate", `{"tables":[{"name":"a","run_column":"k"},{"name":"a","run_column":"k"}]}`, "duplicate"},
		{"platform table", `{"tables":[{"name":"repro_fence","run_column":"k"}]}`, "reserved"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ParseProfile([]byte(c.doc))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want it to mention %q", err, c.want)
			}
		})
	}
}

func TestLoadProfile_EmptyPathIsDefault_MissingFileFails(t *testing.T) {
	p, err := LoadProfile("")
	if err != nil || len(p.Tables) != 3 {
		t.Fatalf("LoadProfile(\"\") = %v, %v", p, err)
	}
	if _, err := LoadProfile(t.TempDir() + "/missing.json"); err == nil {
		t.Fatal("a missing profile file must stop the controller, not fall back to the demo tables")
	}
}

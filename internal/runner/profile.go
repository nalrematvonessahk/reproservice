package runner

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
)

// A reset profile says which tables of the system under test the platform owns: Reset
// truncates and re-seeds exactly these, the post-reset check counts them, and the run
// fence gets a trigger on each. It is read once, at controller start, from a file the
// stand operator owns (RESET_PROFILE); unset means the demo profile. Like the oracle
// catalog, it names only identifiers: no SQL arrives through a profile, the API or a
// scenario (ADR-004). The seed itself stays a separate file whose hash is pinned (FR07).

//go:embed profile.default.json
var defaultProfileJSON []byte

// Table is one table the platform owns.
type Table struct {
	// Name is an unqualified table name in the test-app database's search path.
	Name string `json:"name"`
	// RunColumn is the column that holds the execution id of the row. The fence admits a
	// write only when this column equals the admitted run id. The workload must therefore
	// write the run id (the correlation key the controller hands out) into it.
	RunColumn string `json:"run_column"`
}

// Profile is the validated, immutable set of owned tables, in the order given.
type Profile struct {
	Tables []Table `json:"tables"`
}

var identPattern = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

// DefaultProfile is the profile shipped for the orders/payments/inventory demo stand.
func DefaultProfile() Profile {
	p, err := ParseProfile(defaultProfileJSON)
	if err != nil {
		panic("runner: embedded default profile is invalid: " + err.Error()) // build-time data, not input
	}
	return p
}

// LoadProfile reads the operator's profile file, or returns the demo profile when path
// is empty.
func LoadProfile(path string) (Profile, error) {
	if path == "" {
		return DefaultProfile(), nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return Profile{}, fmt.Errorf("runner: read reset profile: %w", err)
	}
	p, err := ParseProfile(b)
	if err != nil {
		return Profile{}, fmt.Errorf("runner: reset profile %s: %w", path, err)
	}
	return p, nil
}

// ParseProfile validates a profile document. Every problem is rejected with a precise
// message; nothing is guessed or silently dropped.
func ParseProfile(b []byte) (Profile, error) {
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	var p Profile
	if err := dec.Decode(&p); err != nil {
		return Profile{}, fmt.Errorf("parse: %w", err)
	}
	if len(p.Tables) == 0 {
		return Profile{}, fmt.Errorf("no tables defined")
	}
	seen := make(map[string]bool, len(p.Tables))
	for i, t := range p.Tables {
		if !identPattern.MatchString(t.Name) {
			return Profile{}, fmt.Errorf("tables[%d]: name %q must match %s", i, t.Name, identPattern)
		}
		if !identPattern.MatchString(t.RunColumn) {
			return Profile{}, fmt.Errorf("tables[%d] (%s): run_column %q must match %s", i, t.Name, t.RunColumn, identPattern)
		}
		if strings.HasPrefix(t.Name, "repro_") {
			return Profile{}, fmt.Errorf("tables[%d]: %q is reserved for the platform", i, t.Name)
		}
		if seen[t.Name] {
			return Profile{}, fmt.Errorf("tables[%d]: duplicate table %q", i, t.Name)
		}
		seen[t.Name] = true
	}
	return p, nil
}

// quoted returns the table's name as a quoted SQL identifier. Names are validated
// against identPattern; quoting is a second guard, not the protection.
func (t Table) quoted() string { return pgx.Identifier{t.Name}.Sanitize() }

// truncateSQL empties every owned table in one statement (one lock acquisition).
func (p Profile) truncateSQL() string {
	names := make([]string, len(p.Tables))
	for i, t := range p.Tables {
		names[i] = t.quoted()
	}
	return "TRUNCATE " + strings.Join(names, ", ")
}

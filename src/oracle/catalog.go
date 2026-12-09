package oracle

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

// The catalog is how a stand operator registers the invariants of their own system
// without changing this package. It is read once, at controller start, from a file
// the operator owns (ORACLE_CATALOG). Scenarios and the API still only name an
// invariant ID: no SQL ever arrives through the UI or the API (ADR-004).

//go:embed catalog.default.json
var defaultCatalogJSON []byte

// Direction says which way a violation must go to count as the original failure the
// scenario reproduces. A violation the other way is a different failure (FR06), for
// example "no payment at all" when the bug is "two payments".
type Direction string

const (
	Above Direction = "above" // actual > expected is the original failure
	Below Direction = "below" // actual < expected is the original failure
	Any   Direction = "any"   // any actual != expected is the original failure
)

const (
	defaultQueryTimeout = 5 * time.Second
	maxQueryTimeout     = 60 * time.Second
)

// Invariant is one registered check: a read-only SQL query that returns a single
// count for the run's correlation key ($1), compared against Expected.
type Invariant struct {
	ID              string    `json:"id"`
	Description     string    `json:"description,omitempty"`
	Query           string    `json:"query"`
	Expected        int       `json:"expected"`
	OriginalFailure Direction `json:"original_failure"`
	TimeoutMS       int       `json:"timeout_ms,omitempty"`
}

func (inv Invariant) timeout() time.Duration {
	if inv.TimeoutMS == 0 {
		return defaultQueryTimeout
	}
	return time.Duration(inv.TimeoutMS) * time.Millisecond
}

// Catalog is the validated, immutable set of invariants a controller can check.
type Catalog struct {
	byID map[string]Invariant
}

type catalogFile struct {
	Invariants []Invariant `json:"invariants"`
}

var (
	invariantIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	placeholderPattern = regexp.MustCompile(`\$[0-9]+`)
)

// DefaultCatalog is the catalog shipped for the demo stand (payment_exactly_once).
func DefaultCatalog() *Catalog {
	c, err := ParseCatalog(defaultCatalogJSON)
	if err != nil {
		panic("oracle: embedded default catalog is invalid: " + err.Error()) // build-time data, not input
	}
	return c
}

// LoadCatalog reads the operator's catalog file, or returns the default catalog when
// path is empty.
func LoadCatalog(path string) (*Catalog, error) {
	if path == "" {
		return DefaultCatalog(), nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("oracle: read catalog: %w", err)
	}
	c, err := ParseCatalog(b)
	if err != nil {
		return nil, fmt.Errorf("oracle: catalog %s: %w", path, err)
	}
	return c, nil
}

// ParseCatalog validates a catalog document. Every problem is rejected with a precise
// message; nothing is guessed or silently dropped.
func ParseCatalog(b []byte) (*Catalog, error) {
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	var f catalogFile
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}
	if len(f.Invariants) == 0 {
		return nil, fmt.Errorf("no invariants defined")
	}
	c := &Catalog{byID: make(map[string]Invariant, len(f.Invariants))}
	for i, inv := range f.Invariants {
		if err := validateInvariant(inv); err != nil {
			return nil, fmt.Errorf("invariants[%d]: %w", i, err)
		}
		if _, dup := c.byID[inv.ID]; dup {
			return nil, fmt.Errorf("invariants[%d]: duplicate id %q", i, inv.ID)
		}
		c.byID[inv.ID] = inv
	}
	return c, nil
}

func validateInvariant(inv Invariant) error {
	if !invariantIDPattern.MatchString(inv.ID) {
		return fmt.Errorf("id %q must match %s", inv.ID, invariantIDPattern)
	}
	q := strings.TrimSpace(inv.Query)
	if q == "" {
		return fmt.Errorf("%s: query is empty", inv.ID)
	}
	// One statement only. The query also runs in a READ ONLY transaction, so this is
	// a clear early error, not the protection itself.
	if strings.Contains(strings.TrimSuffix(q, ";"), ";") {
		return fmt.Errorf("%s: query must be a single statement", inv.ID)
	}
	// The run's correlation key is the only value a query receives, always as a bind
	// parameter, never spliced into the text.
	ph := placeholderPattern.FindAllString(q, -1)
	if len(ph) == 0 {
		return fmt.Errorf("%s: query must filter by the run's correlation key $1", inv.ID)
	}
	for _, p := range ph {
		if p != "$1" {
			return fmt.Errorf("%s: query may use only $1, found %s", inv.ID, p)
		}
	}
	switch inv.OriginalFailure {
	case Above, Below, Any:
	default:
		return fmt.Errorf("%s: original_failure must be above, below or any, got %q", inv.ID, inv.OriginalFailure)
	}
	if inv.TimeoutMS < 0 || time.Duration(inv.TimeoutMS)*time.Millisecond > maxQueryTimeout {
		return fmt.Errorf("%s: timeout_ms must be between 0 and %d", inv.ID, maxQueryTimeout.Milliseconds())
	}
	return nil
}

// Lookup returns the invariant registered under id.
func (c *Catalog) Lookup(id string) (Invariant, bool) {
	inv, ok := c.byID[id]
	return inv, ok
}

// Known reports whether id is registered; scenario import uses it to reject a scenario
// whose invariant this stand cannot check before anything runs.
func (c *Catalog) Known(id string) bool {
	_, ok := c.byID[id]
	return ok
}

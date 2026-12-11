// Package oracle implements the "Oracle" component from docs/07-architecture.md:
// registered SQL invariant checks that return a specific invariant ID plus
// expected/actual values (FR06).
//
// Invariants come from a catalog the stand operator owns (catalog.go), loaded at
// controller start; the demo's payment_exactly_once ships as the default catalog.
// Scenarios and the API only name an invariant ID -- there is no way to pass SQL in
// from a scenario file or a request (ADR-004). Every check runs in a READ ONLY
// transaction with a timeout, so a check can never change the system under test.
package oracle

import (
	"context"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"reproservice/internal/schema"
)

// rowQuerier is the only database capability the oracle needs. Production uses
// readOnlyQuerier over a pool; unit tests substitute an in-memory fake so the real
// query path runs without PostgreSQL.
type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type Oracle struct {
	db      rowQuerier
	catalog *Catalog
}

// New returns an oracle over the test-app database. A nil catalog means the default
// (demo) catalog.
func New(pool *pgxpool.Pool, c *Catalog) *Oracle {
	return &Oracle{db: readOnlyQuerier{pool: pool}, catalog: c}
}

func (o *Oracle) cat() *Catalog {
	if o.catalog == nil {
		return DefaultCatalog()
	}
	return o.catalog
}

// Known reports whether this oracle can check invariantID.
func (o *Oracle) Known(invariantID string) bool { return o.cat().Known(invariantID) }

// Check evaluates invariantID for the run identified by key (the correlation key the
// workload used, e.g. the order ID). It returns an infra-error assertion (never a
// false violation) if the check itself cannot run -- FR06 requires infra failures to
// never be reported as a violation of the invariant under test.
func (o *Oracle) Check(ctx context.Context, invariantID, key string) (schema.Assertion, error) {
	inv, ok := o.cat().Lookup(invariantID)
	if !ok {
		return schema.Assertion{InvariantID: invariantID, InfraError: true},
			fmt.Errorf("oracle: unknown invariant_id %q", invariantID)
	}
	qctx, cancel := context.WithTimeout(ctx, inv.timeout())
	defer cancel()
	var count int
	if err := o.db.QueryRow(qctx, inv.Query, key).Scan(&count); err != nil {
		return schema.Assertion{InvariantID: inv.ID, InfraError: true}, fmt.Errorf("oracle: query %s: %w", inv.ID, err)
	}
	return Evaluate(inv, count), nil
}

// Evaluate is the pure verdict for one invariant given the counted value. Any
// actual != expected is a violation; only a violation in the invariant's
// original_failure direction is the failure the scenario reproduces (ViolationOriginal).
// The other direction is ViolationOther: callers must not mistake it for the bug.
func Evaluate(inv Invariant, actual int) schema.Assertion {
	a := schema.Assertion{
		InvariantID: inv.ID,
		Expected:    strconv.Itoa(inv.Expected),
		Actual:      strconv.Itoa(actual),
		Violated:    actual != inv.Expected,
	}
	if !a.Violated {
		return a
	}
	switch {
	case inv.OriginalFailure == Any,
		inv.OriginalFailure == Above && actual > inv.Expected,
		inv.OriginalFailure == Below && actual < inv.Expected:
		a.Kind = schema.ViolationOriginal
	default:
		a.Kind = schema.ViolationOther
	}
	return a
}

// EvaluatePaymentExactlyOnce is Evaluate for the demo's payment_exactly_once: two or
// more succeeded payments is the double charge (original), zero is a different failure.
func EvaluatePaymentExactlyOnce(count int) schema.Assertion {
	inv, _ := DefaultCatalog().Lookup("payment_exactly_once")
	return Evaluate(inv, count)
}

// readOnlyQuerier runs each query in its own READ ONLY transaction, so a catalog
// query that tries to write fails instead of changing the test-app data.
type readOnlyQuerier struct{ pool *pgxpool.Pool }

func (q readOnlyQuerier) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return readOnlyRow{pool: q.pool, ctx: ctx, sql: sql, args: args}
}

type readOnlyRow struct {
	pool *pgxpool.Pool
	ctx  context.Context
	sql  string
	args []any
}

func (r readOnlyRow) Scan(dest ...any) error {
	tx, err := r.pool.BeginTx(r.ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return fmt.Errorf("begin read-only transaction: %w", err)
	}
	// Rollback even when ctx has expired, so the connection goes back clean.
	defer tx.Rollback(context.WithoutCancel(r.ctx))
	return tx.QueryRow(r.ctx, r.sql, r.args...).Scan(dest...)
}

package oracle

// DEMO-55: isolated tests for the database-query path of payment_exactly_once. They
// drive the production code through Check -> paymentExactlyOnce -> QueryRow/Scan with
// an in-memory rowQuerier, so no PostgreSQL or Docker is needed. The pure verdict
// itself is covered by TestEvaluatePaymentExactlyOnce in oracle_test.go.

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"reproservice/internal/schema"
)

// fakeRow mimics pgx.Row: like pgx, a query error surfaces only from Scan.
type fakeRow struct {
	count int
	err   error
	// writeBeforeErr makes Scan store count into the target and still fail, so the
	// tests prove an error wins over whatever value reached the target.
	writeBeforeErr bool
}

func (r fakeRow) Scan(dest ...any) error {
	if len(dest) != 1 {
		return fmt.Errorf("fakeRow: want 1 scan target, got %d", len(dest))
	}
	p, ok := dest[0].(*int)
	if !ok {
		return fmt.Errorf("fakeRow: scan target is %T, want *int", dest[0])
	}
	if r.err != nil {
		if r.writeBeforeErr {
			*p = r.count
		}
		return r.err
	}
	*p = r.count
	return nil
}

// fakeQuerier records every QueryRow call and answers with a fixed row.
type fakeQuerier struct {
	row   fakeRow
	calls int
	ctx   context.Context
	sql   string
	args  []any
}

func (q *fakeQuerier) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	q.calls++
	q.ctx, q.sql, q.args = ctx, sql, args
	return q.row
}

func TestCheck_PaymentExactlyOnce_VerdictFromQueriedCount(t *testing.T) {
	tests := []struct {
		name     string
		count    int
		violated bool
		kind     schema.ViolationKind
		actual   string
	}{
		{"count 0 is a missing payment", 0, true, schema.ViolationOther, "0"},
		{"count 1 passes", 1, false, "", "1"},
		{"count 2 is a duplicate payment", 2, true, schema.ViolationOriginal, "2"},
		{"count 5 is a duplicate payment", 5, true, schema.ViolationOriginal, "5"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			q := &fakeQuerier{row: fakeRow{count: tc.count}}
			a, err := (&Oracle{db: q}).Check(context.Background(), "payment_exactly_once", "order-1")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if q.calls != 1 {
				t.Fatalf("QueryRow called %d times, want 1", q.calls)
			}
			want := schema.Assertion{
				InvariantID: "payment_exactly_once",
				Expected:    "1",
				Actual:      tc.actual,
				Violated:    tc.violated,
				Kind:        tc.kind,
			}
			if a != want {
				t.Fatalf("assertion = %+v, want %+v", a, want)
			}
		})
	}
}

type ctxKey struct{}

func TestCheck_PaymentExactlyOnce_QueriesSucceededPaymentsOfThatOrder(t *testing.T) {
	// The second ID contains SQL metacharacters: it must reach the database only as
	// a bind parameter, never as part of the statement text (ADR-004).
	for _, orderID := range []string{"run-7f3a", "o'1; DROP TABLE payments; --"} {
		t.Run(orderID, func(t *testing.T) {
			q := &fakeQuerier{row: fakeRow{count: 1}}
			ctx := context.WithValue(context.Background(), ctxKey{}, "caller")
			if _, err := (&Oracle{db: q}).Check(ctx, "payment_exactly_once", orderID); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if q.ctx == nil || q.ctx.Value(ctxKey{}) != "caller" {
				t.Fatal("QueryRow did not receive the caller's context")
			}
			if len(q.args) != 1 || q.args[0] != orderID {
				t.Fatalf("args = %#v, want exactly [%q]", q.args, orderID)
			}

			if !succeededPaymentsQuery.MatchString(q.sql) {
				t.Errorf("query %q is not a count of succeeded payments filtered by order_id = $1", q.sql)
			}
			if n := strings.Count(q.sql, "$"); n != 1 {
				t.Errorf("query %q has %d placeholders, want 1", q.sql, n)
			}
			if strings.Contains(q.sql, orderID) {
				t.Errorf("order_id was interpolated into the query text: %q", q.sql)
			}
		})
	}
}

// succeededPaymentsQuery accepts the oracle's query under any whitespace layout,
// keyword case and predicate order, but only if it still counts rows of payments
// restricted by BOTH order_id = $1 AND status = 'succeeded' and nothing else. The
// string literal stays case-sensitive because PostgreSQL compares it that way.
var succeededPaymentsQuery = func() *regexp.Regexp {
	const (
		order  = `(?i:order_id)\s*=\s*\$1`
		status = `(?i:status)\s*=\s*'succeeded'`
		and    = `\s+(?i:and)\s+`
	)
	return regexp.MustCompile(`^\s*(?i:select)\s+(?i:count)\s*\(\s*\*\s*\)\s+(?i:from)\s+(?i:payments)\s+(?i:where)\s+` +
		`(?:` + order + and + status + `|` + status + and + order + `)` + `\s*;?\s*$`)
}()

// The matcher is the test oracle for the SQL filter, so pin what it accepts and rejects.
func TestSucceededPaymentsQueryMatcher(t *testing.T) {
	for _, sql := range []string{
		`SELECT count(*) FROM payments WHERE order_id = $1 AND status = 'succeeded'`,
		"SELECT count(*)\n\tFROM payments\n\tWHERE order_id = $1\n\t  AND status = 'succeeded'\n",
		`select count( * ) from payments where order_id=$1 and status='succeeded';`,
		`SELECT count(*) FROM payments WHERE status = 'succeeded' AND order_id = $1`,
	} {
		if !succeededPaymentsQuery.MatchString(sql) {
			t.Errorf("harmless reformatting rejected: %q", sql)
		}
	}
	for _, sql := range []string{
		`SELECT count(*) FROM payments WHERE order_id = $1`,                                  // status filter dropped
		`SELECT count(*) FROM payments WHERE status = 'succeeded'`,                           // order filter dropped
		`SELECT count(*) FROM payments WHERE order_id = $1 OR status = 'succeeded'`,          // OR widens the set
		`SELECT count(*) FROM payments WHERE order_id = $1 AND status != 'succeeded'`,        // negated
		`SELECT count(*) FROM payments WHERE order_id = $1 AND status = 'SUCCEEDED'`,         // different literal
		`SELECT count(*) FROM payments WHERE order_id = $1 AND status = 'succeeded_partial'`, // different literal
		`SELECT count(*) FROM payments WHERE order_id = $10 AND status = 'succeeded'`,        // wrong parameter
		`SELECT count(*) FROM payments WHERE order_id = $2 AND status = 'succeeded'`,         // wrong parameter
		`SELECT count(*) FROM refunds WHERE order_id = $1 AND status = 'succeeded'`,          // wrong table
		`SELECT count(*) FROM payments_archive WHERE order_id = $1 AND status = 'succeeded'`, // wrong table
		`SELECT count(DISTINCT order_id) FROM payments WHERE order_id = $1 AND status = 'succeeded'`,
		`SELECT count(*) FROM payments WHERE order_id = $1 AND status = 'succeeded' OR true`,
	} {
		if succeededPaymentsQuery.MatchString(sql) {
			t.Errorf("semantic change accepted: %q", sql)
		}
	}
}

// FR06: a check that cannot run is an infra error, never a violation -- otherwise a
// database outage could be classified as ORIGINAL_FAILURE or OTHER_FAILURE.
func TestCheck_PaymentExactlyOnce_DatabaseErrorIsInfraErrorNotViolation(t *testing.T) {
	tests := []struct {
		name string
		row  fakeRow
	}{
		{"query fails", fakeRow{err: errors.New("dial tcp 127.0.0.1:5432: connect: connection refused")}},
		{"scan fails", fakeRow{err: errors.New("can't scan into dest[0]: cannot scan text into *int")}},
		{"no rows", fakeRow{err: pgx.ErrNoRows}},
		{"context cancelled", fakeRow{err: context.Canceled}},
		{"deadline exceeded", fakeRow{err: context.DeadlineExceeded}},
		// A duplicate count that reached the target before the error must not leak
		// into the verdict as a double payment.
		{"error after a duplicate count was written", fakeRow{count: 2, err: errors.New("conn closed"), writeBeforeErr: true}},
		{"error after a zero count was written", fakeRow{count: 0, err: errors.New("conn closed"), writeBeforeErr: true}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			q := &fakeQuerier{row: tc.row}
			a, err := (&Oracle{db: q}).Check(context.Background(), "payment_exactly_once", "order-1")
			if err == nil {
				t.Fatal("expected a non-nil error when the query cannot run")
			}
			if !errors.Is(err, tc.row.err) {
				t.Errorf("error %v does not wrap the database error %v", err, tc.row.err)
			}
			if !strings.HasPrefix(err.Error(), "oracle: query payment_exactly_once: ") {
				t.Errorf("error %q lacks the oracle context prefix", err)
			}
			want := schema.Assertion{InvariantID: "payment_exactly_once", InfraError: true}
			if a != want {
				t.Fatalf("assertion = %+v, want %+v (infra error, no verdict, no expected/actual)", a, want)
			}
		})
	}
}

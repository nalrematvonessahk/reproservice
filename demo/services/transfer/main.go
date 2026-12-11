// transfer is the entry point of the third demo system under test (FR15, gRPC). POST
// /transfer records a transfer, reads the account balance from ledger, then debits it.
// Both calls are unary gRPC calls to ledger through the ReproService proxy, with the
// selector carried as gRPC metadata (x-logical-operation, x-source, x-run-id,
// x-attempt). Like orders and booking, transfer retries a call once, without jitter,
// when it fails with a transport or server error. ledger does not deduplicate debits,
// so a lost Debit response doubles the debit: the double charge again, now over gRPC.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	ledgerv1 "reproservice/internal/gen/demo/ledger/v1"
	"reproservice/internal/httpx"
)

type transferRequest struct {
	TransferID       string `json:"transfer_id"`
	LogicalOperation string `json:"logical_operation"`
	RunID            string `json:"run_id"`
	Account          string `json:"account"`
	AmountCents      int64  `json:"amount_cents"`
}

const (
	maxAttempts    = 2
	attemptTimeout = 3 * time.Second
)

func main() {
	dsn := os.Getenv("TESTAPP_DATABASE_URL")
	if dsn == "" {
		log.Fatal("TESTAPP_DATABASE_URL is required")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		log.Fatalf("transfer: connect db: %v", err)
	}
	defer pool.Close()

	// The ledger address is the proxy's gRPC route for ledger, not ledger itself.
	ledgerAddr := envDefault("LEDGER_GRPC_ADDR", "localhost:9100")
	conn, err := grpc.NewClient(ledgerAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatalf("transfer: ledger client: %v", err)
	}
	defer conn.Close()
	ledger := ledgerv1.NewLedgerServiceClient(conn)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := pool.Ping(r.Context()); err != nil {
			httpx.WriteError(w, 503, "DB_UNAVAILABLE", err.Error(), "")
			return
		}
		httpx.WriteJSON(w, 200, map[string]string{"status": "ok"})
	})

	mux.HandleFunc("POST /transfer", func(w http.ResponseWriter, r *http.Request) {
		var req transferRequest
		if err := httpx.DecodeJSON(r, &req); err != nil || req.TransferID == "" || req.LogicalOperation == "" ||
			req.RunID == "" || req.Account == "" || req.AmountCents <= 0 {
			httpx.WriteError(w, 400, "INVALID_BODY", "transfer_id, logical_operation, run_id, account and a positive amount_cents are required", "")
			return
		}
		ctx := r.Context()
		if _, err := pool.Exec(ctx, `INSERT INTO transfers (transfer_id, account, amount_cents, status) VALUES ($1,$2,$3,'pending')
			ON CONFLICT (transfer_id) DO NOTHING`, req.TransferID, req.Account, req.AmountCents); err != nil {
			httpx.WriteError(w, 500, "DB_ERROR", err.Error(), "")
			return
		}

		var balance *ledgerv1.GetBalanceResponse
		err := callWithRetry(ctx, req, func(ctx context.Context) (err error) {
			balance, err = ledger.GetBalance(ctx, &ledgerv1.GetBalanceRequest{Account: req.Account})
			return err
		})
		if err != nil {
			pool.Exec(ctx, `UPDATE transfers SET status='balance_failed' WHERE transfer_id=$1`, req.TransferID)
			httpx.WriteError(w, 502, "LEDGER_BALANCE_FAILED", err.Error(), "")
			return
		}
		if balance.GetBalanceCents() < req.AmountCents {
			pool.Exec(ctx, `UPDATE transfers SET status='insufficient_funds' WHERE transfer_id=$1`, req.TransferID)
			httpx.WriteError(w, 409, "INSUFFICIENT_FUNDS", "balance below the transfer amount", "")
			return
		}

		var debit *ledgerv1.DebitResponse
		err = callWithRetry(ctx, req, func(ctx context.Context) (err error) {
			debit, err = ledger.Debit(ctx, &ledgerv1.DebitRequest{TransferId: req.TransferID, Account: req.Account, AmountCents: req.AmountCents})
			return err
		})
		if err != nil {
			pool.Exec(ctx, `UPDATE transfers SET status='debit_failed' WHERE transfer_id=$1`, req.TransferID)
			httpx.WriteError(w, 502, "LEDGER_DEBIT_FAILED", err.Error(), "")
			return
		}
		pool.Exec(ctx, `UPDATE transfers SET status='completed' WHERE transfer_id=$1`, req.TransferID)
		httpx.WriteJSON(w, 200, map[string]any{"transfer_id": req.TransferID, "status": "completed", "debit_id": debit.GetDebitId()})
	})

	addr := envDefault("LISTEN_ADDR", ":8094")
	log.Printf("transfer listening on %s (ledger via %s)", addr, ledgerAddr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

// callWithRetry runs call with the deterministic retry policy described in the package
// comment. Each attempt carries the selector metadata and its own timeout.
func callWithRetry(ctx context.Context, req transferRequest, call func(context.Context) error) error {
	var err error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		actx, cancel := context.WithTimeout(ctx, attemptTimeout)
		actx = metadata.AppendToOutgoingContext(actx,
			"x-logical-operation", req.LogicalOperation,
			"x-source", "transfer",
			"x-run-id", req.RunID,
			"x-attempt", strconv.Itoa(attempt))
		err = call(actx)
		cancel()
		if err == nil {
			return nil
		}
		if ctx.Err() != nil || !retryable(status.Code(err)) {
			return err // the caller gave up, or the request itself was wrong
		}
	}
	return err
}

// retryable: transport failures (a reset stream surfaces as UNAVAILABLE or INTERNAL),
// server errors and a timed-out attempt are retried; request errors are not.
func retryable(c codes.Code) bool {
	switch c {
	case codes.Unavailable, codes.Internal, codes.Unknown, codes.DeadlineExceeded:
		return true
	}
	return false
}

func envDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

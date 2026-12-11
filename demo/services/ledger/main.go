// ledger is a service of the third demo system under test (FR15, gRPC). It serves
// demo.ledger.v1.LedgerService over gRPC and GET /healthz over HTTP for the stand's
// health checks. Like payments and hotel it does NOT deduplicate: every Debit inserts a
// new row, so a debit whose response is lost and retried by transfer is recorded twice.
// The oracle's debit_exactly_once check (deploy/ledger/oracle-catalog.json) catches it.
package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	ledgerv1 "reproservice/internal/gen/demo/ledger/v1"
	"reproservice/internal/httpx"
)

type ledger struct {
	ledgerv1.UnimplementedLedgerServiceServer
	pool *pgxpool.Pool
}

// GetBalance is read-only: the opening balance minus the debits recorded so far.
func (l *ledger) GetBalance(ctx context.Context, req *ledgerv1.GetBalanceRequest) (*ledgerv1.GetBalanceResponse, error) {
	if req.GetAccount() == "" {
		return nil, status.Error(codes.InvalidArgument, "account is required")
	}
	var balance int64
	err := l.pool.QueryRow(ctx, `
		SELECT a.opening_cents - coalesce((SELECT sum(amount_cents) FROM debits d WHERE d.account = a.account), 0)
		FROM accounts a WHERE a.account = $1`, req.GetAccount()).Scan(&balance)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, status.Error(codes.NotFound, "no such account")
	}
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &ledgerv1.GetBalanceResponse{Account: req.GetAccount(), BalanceCents: balance}, nil
}

// Debit is not idempotent on purpose: see the package comment.
func (l *ledger) Debit(ctx context.Context, req *ledgerv1.DebitRequest) (*ledgerv1.DebitResponse, error) {
	if req.GetTransferId() == "" || req.GetAccount() == "" || req.GetAmountCents() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "transfer_id, account and a positive amount_cents are required")
	}
	debitID := req.GetTransferId() + "-debit-" + time.Now().UTC().Format("150405.000000000")
	if _, err := l.pool.Exec(ctx,
		`INSERT INTO debits (debit_id, transfer_id, account, amount_cents) VALUES ($1,$2,$3,$4)`,
		debitID, req.GetTransferId(), req.GetAccount(), req.GetAmountCents()); err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &ledgerv1.DebitResponse{DebitId: debitID}, nil
}

func main() {
	dsn := os.Getenv("TESTAPP_DATABASE_URL")
	if dsn == "" {
		log.Fatal("TESTAPP_DATABASE_URL is required")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		log.Fatalf("ledger: connect db: %v", err)
	}
	defer pool.Close()

	grpcAddr := envDefault("GRPC_ADDR", ":9200")
	lis, err := net.Listen("tcp", grpcAddr)
	if err != nil {
		log.Fatalf("ledger: listen %s: %v", grpcAddr, err)
	}
	gs := grpc.NewServer()
	ledgerv1.RegisterLedgerServiceServer(gs, &ledger{pool: pool})
	go func() {
		log.Printf("ledger gRPC listening on %s", grpcAddr)
		log.Fatal(gs.Serve(lis))
	}()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := pool.Ping(r.Context()); err != nil {
			httpx.WriteError(w, 503, "DB_UNAVAILABLE", err.Error(), "")
			return
		}
		httpx.WriteJSON(w, 200, map[string]string{"status": "ok"})
	})
	addr := envDefault("LISTEN_ADDR", ":8093")
	log.Printf("ledger health listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

func envDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

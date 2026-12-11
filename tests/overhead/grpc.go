package main

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	ledgerv1 "reproservice/internal/gen/demo/ledger/v1"
)

// grpcProbe measures a unary gRPC call (FR15): LedgerService/GetBalance, which only
// reads, so the probe changes nothing on the stand. The direct and the proxied path
// each have their own connection (HTTP/2, multiplexed), like the HTTP probe's pool.
type grpcProbe struct {
	direct, proxied *grpc.ClientConn
	account, runID  string
}

func newGRPCProbe(direct, proxied, account, runID string) (*grpcProbe, error) {
	d, err := grpc.NewClient(direct, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", direct, err)
	}
	p, err := grpc.NewClient(proxied, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		d.Close()
		return nil, fmt.Errorf("dial %s: %w", proxied, err)
	}
	return &grpcProbe{direct: d, proxied: p, account: account, runID: runID}, nil
}

func (g *grpcProbe) call(proxiedPath bool) sample {
	conn := g.direct
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if proxiedPath {
		conn = g.proxied
		// The same selector metadata a demo client sends; no run is active, so no fault
		// applies, but the proxy still emits its event (see README).
		ctx = metadata.AppendToOutgoingContext(ctx,
			"x-run-id", g.runID, "x-logical-operation", "overhead-probe", "x-source", "overhead", "x-attempt", "1")
	}
	start := time.Now()
	_, err := ledgerv1.NewLedgerServiceClient(conn).GetBalance(ctx, &ledgerv1.GetBalanceRequest{Account: g.account})
	if err != nil {
		return sample{err: true}
	}
	return sample{d: time.Since(start)}
}

func (g *grpcProbe) close() {
	g.direct.Close()
	g.proxied.Close()
}

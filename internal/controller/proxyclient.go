package controller

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/protobuf/types/known/durationpb"

	"reproservice/internal/control"
	controlv1 "reproservice/internal/gen/reproservice/control/v1"
	"reproservice/internal/schema"
)

// ProxyClient drives the proxy's ProxyControlService: it scopes fault injection to the
// one active run (docs/07-architecture.md) and ends that scope safely (DEMO-74: settle,
// finish/abort, recovery).
type ProxyClient struct {
	rpc controlv1.ProxyControlServiceClient
}

// proxyCallMargin is added to the wait a call asks the proxy for, to cover the round
// trip; a proxy that does not answer within wait + margin is treated as unavailable.
const proxyCallMargin = 3 * time.Second

// proxyFinishWait is how long the proxy may wait for an ended run's handlers to return
// (see proxy activeRun.terminate).
const proxyFinishWait = 5 * time.Second

func NewProxyClient(rpc controlv1.ProxyControlServiceClient) *ProxyClient {
	return &ProxyClient{rpc: rpc}
}

// ProxySettle is the proxy's answer to settle: whether no request of the run is in
// flight any more, how many still are, how many arrived after admission closed, and
// how many upstream calls ended without a known outcome.
type ProxySettle struct {
	Settled      bool
	Pending      int
	LateRejected int
	Ambiguous    int
}

// ProxyFinish is the proxy's report when a run's scope ends: how many times each
// activated intervention's selector matched and how many matches were released without
// the fault because a predecessor had not executed (FR03, FR13), plus what happened to
// the run's requests -- still in flight after the bounded wait (Pending), rejected
// because they arrived after admission closed (LateRejected), ended by the run's end
// before being sent upstream (Aborted), or cut off by the upstream timeout with an
// unknown outcome (Ambiguous).
type ProxyFinish struct {
	Fired        map[string]int
	Blocked      map[string]int
	Pending      int
	LateRejected int
	Aborted      int
	Ambiguous    int
}

func (p *ProxyClient) Activate(ctx context.Context, runID string, interventions []schema.Intervention) error {
	ivs, err := control.InterventionsToPB(interventions)
	if err != nil {
		return fmt.Errorf("proxyclient: activate: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, proxyCallMargin)
	defer cancel()
	if _, err := p.rpc.Activate(ctx, &controlv1.ActivateRequest{RunId: runID, Interventions: ivs}); err != nil {
		if control.Reason(err) == control.ReasonStandBusy {
			return fmt.Errorf("proxyclient: stand busy with another run: %w", err)
		}
		return fmt.Errorf("proxyclient: activate: %w", err)
	}
	return nil
}

// Settle closes admission for runID and waits up to timeout until none of its requests
// is in flight. Cancelling ctx abandons the wait (the caller then ends the run).
func (p *ProxyClient) Settle(ctx context.Context, runID string, timeout time.Duration) (ProxySettle, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout+proxyCallMargin)
	defer cancel()
	resp, err := p.rpc.Settle(ctx, &controlv1.SettleRequest{RunId: runID, Timeout: durationpb.New(timeout)})
	if err != nil {
		return ProxySettle{}, fmt.Errorf("proxyclient: settle: %w", err)
	}
	r := resp.GetReport()
	if r == nil {
		return ProxySettle{}, fmt.Errorf("proxyclient: settle response has no report")
	}
	return ProxySettle{Settled: r.GetSettled(), Pending: int(r.GetPending()),
		LateRejected: int(r.GetLateRejected()), Ambiguous: int(r.GetAmbiguous())}, nil
}

// Finish ends the run's fault scope: the proxy stops everything of the run still in
// flight and reports the match counts. Callers treat fired != 1 or blocked > 0 as
// INAPPLICABLE (FR03, FR13).
func (p *ProxyClient) Finish(ctx context.Context, runID string) (ProxyFinish, error) {
	ctx, cancel := context.WithTimeout(ctx, proxyFinishWait+proxyCallMargin)
	defer cancel()
	resp, err := p.rpc.Finish(ctx, &controlv1.FinishRequest{RunId: runID, Wait: durationpb.New(proxyFinishWait)})
	if err != nil {
		return ProxyFinish{}, fmt.Errorf("proxyclient: finish: %w", err)
	}
	r := resp.GetReport()
	if r == nil {
		// Without an in-flight count the controller cannot know whether the run's
		// requests have stopped, so isolation cannot be established.
		return ProxyFinish{}, fmt.Errorf("proxyclient: finish response has no lifecycle report")
	}
	return ProxyFinish{Fired: control.CountsFromPB(resp.GetFired()), Blocked: control.CountsFromPB(resp.GetBlocked()),
		Pending: int(r.GetPending()), LateRejected: int(r.GetLateRejected()),
		Aborted: int(r.GetAborted()), Ambiguous: int(r.GetAmbiguous())}, nil
}

// AbortActive ends whatever run the proxy has active and waits until no run request
// is in flight; it returns the ended run ("" if none) and how many requests were still
// in flight when the proxy stopped waiting.
func (p *ProxyClient) AbortActive(ctx context.Context) (string, int, error) {
	ctx, cancel := context.WithTimeout(ctx, proxyFinishWait+proxyCallMargin)
	defer cancel()
	resp, err := p.rpc.AbortActive(ctx, &controlv1.AbortActiveRequest{Wait: durationpb.New(proxyFinishWait)})
	if err != nil {
		return "", 0, fmt.Errorf("proxyclient: abort active run: %w", err)
	}
	return resp.GetAbortedRunId(), int(resp.GetPending()), nil
}

// DescribeRoutes asks the proxy which targets it carries and over which protocol.
func (p *ProxyClient) DescribeRoutes(ctx context.Context) (map[string]schema.Protocol, error) {
	resp, err := p.rpc.DescribeRoutes(ctx, &controlv1.DescribeRoutesRequest{})
	if err != nil {
		return nil, fmt.Errorf("proxyclient: describe routes: %w", err)
	}
	return control.RoutesFromPB(resp.GetRoutes())
}

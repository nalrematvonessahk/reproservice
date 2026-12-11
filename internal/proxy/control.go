package proxy

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/types/known/durationpb"

	"reproservice/internal/control"
	controlv1 "reproservice/internal/gen/reproservice/control/v1"
	"reproservice/internal/schema"
)

// maxControlWait caps the waits a caller may request through the control API.
const maxControlWait = 60 * time.Second

// controlServer implements ProxyControlService on top of the run scope (scope.go).
type controlServer struct {
	controlv1.UnimplementedProxyControlServiceServer
	run *activeRun
	// httpTargets are the HTTP routes; DescribeRoutes reports them.
	httpTargets map[string]*url.URL
	// grpcTargets are the gRPC routes (FR15); interventions are checked against them.
	grpcTargets map[string]*url.URL
}

// waitArg converts a requested wait, applying def when it is absent and refusing
// negative or over-long waits.
func waitArg(d *durationpb.Duration, def time.Duration) (time.Duration, error) {
	if d == nil {
		return def, nil
	}
	if err := d.CheckValid(); err != nil {
		return 0, control.Error(codes.InvalidArgument, "INVALID_WAIT", err.Error())
	}
	w := d.AsDuration()
	if w < 0 || w > maxControlWait {
		return 0, control.Error(codes.InvalidArgument, "INVALID_WAIT",
			fmt.Sprintf("wait must be within [0, %s], got %s", maxControlWait, w))
	}
	return w, nil
}

func requireRunID(id string) error {
	if id == "" {
		return control.Error(codes.InvalidArgument, "INVALID_RUN_ID", "run_id is required")
	}
	return nil
}

func reportToPB(r lifecycleReport) *controlv1.LifecycleReport {
	return &controlv1.LifecycleReport{Settled: r.Settled, Pending: int32(r.Pending),
		LateRejected: int32(r.LateRejected), Aborted: int32(r.Aborted), Ambiguous: int32(r.Ambiguous)}
}

func (c *controlServer) Activate(_ context.Context, req *controlv1.ActivateRequest) (*controlv1.ActivateResponse, error) {
	if err := requireRunID(req.GetRunId()); err != nil {
		return nil, err
	}
	ivs, err := control.InterventionsFromPB(req.GetInterventions())
	if err != nil {
		return nil, control.Error(codes.InvalidArgument, "INVALID_INTERVENTION", err.Error())
	}
	if err := checkProtocols(ivs, c.grpcTargets); err != nil {
		return nil, control.Error(codes.InvalidArgument, "INVALID_INTERVENTION", err.Error())
	}
	switch err := c.run.activate(req.GetRunId(), ivs); {
	case err == nil:
		return &controlv1.ActivateResponse{}, nil
	case errors.Is(err, errRunEnded):
		return nil, control.Error(codes.FailedPrecondition, control.ReasonRunEnded, err.Error())
	default:
		return nil, control.Error(codes.FailedPrecondition, control.ReasonStandBusy, err.Error())
	}
}

func (c *controlServer) Settle(ctx context.Context, req *controlv1.SettleRequest) (*controlv1.SettleResponse, error) {
	if err := requireRunID(req.GetRunId()); err != nil {
		return nil, err
	}
	timeout, err := waitArg(req.GetTimeout(), 0)
	if err != nil {
		return nil, err
	}
	rep, err := c.run.settleCtx(ctx, req.GetRunId(), timeout)
	if err != nil {
		return nil, control.Error(codes.FailedPrecondition, control.ReasonNotActiveRun, err.Error())
	}
	return &controlv1.SettleResponse{Report: reportToPB(rep)}, nil
}

func (c *controlServer) Finish(_ context.Context, req *controlv1.FinishRequest) (*controlv1.FinishResponse, error) {
	if err := requireRunID(req.GetRunId()); err != nil {
		return nil, err
	}
	wait, err := waitArg(req.GetWait(), defaultFinishWait)
	if err != nil {
		return nil, err
	}
	fired, blocked, rep, err := c.run.terminate(req.GetRunId(), wait)
	if err != nil {
		return nil, control.Error(codes.FailedPrecondition, control.ReasonNotActiveRun, err.Error())
	}
	return &controlv1.FinishResponse{Fired: control.CountsToPB(fired), Blocked: control.CountsToPB(blocked),
		Report: reportToPB(rep)}, nil
}

func (c *controlServer) AbortActive(_ context.Context, req *controlv1.AbortActiveRequest) (*controlv1.AbortActiveResponse, error) {
	wait, err := waitArg(req.GetWait(), defaultFinishWait)
	if err != nil {
		return nil, err
	}
	ended, pending := c.run.abortActive(wait)
	return &controlv1.AbortActiveResponse{AbortedRunId: ended, Pending: int32(pending)}, nil
}

// DescribeRoutes lists every target this proxy carries and its protocol.
func (s *controlServer) DescribeRoutes(context.Context, *controlv1.DescribeRoutesRequest) (*controlv1.DescribeRoutesResponse, error) {
	routes := make(map[string]schema.Protocol, len(s.httpTargets)+len(s.grpcTargets))
	for n := range s.httpTargets {
		routes[n] = schema.ProtocolHTTP
	}
	for n := range s.grpcTargets {
		routes[n] = schema.ProtocolGRPC
	}
	pb, err := control.RoutesToPB(routes)
	if err != nil {
		return nil, err
	}
	return &controlv1.DescribeRoutesResponse{Routes: pb}, nil
}

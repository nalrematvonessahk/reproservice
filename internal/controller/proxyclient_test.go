package controller

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"

	"reproservice/internal/control"
	controlv1 "reproservice/internal/gen/reproservice/control/v1"
	"reproservice/internal/platform/grpcx/grpctest"
	"reproservice/internal/schema"
)

// fakeProxy is the proxy side of ProxyControlService for client tests.
type fakeProxy struct {
	controlv1.UnimplementedProxyControlServiceServer
	finish   *controlv1.FinishResponse
	activate error
	got      *controlv1.ActivateRequest
}

func (f *fakeProxy) Activate(_ context.Context, req *controlv1.ActivateRequest) (*controlv1.ActivateResponse, error) {
	f.got = req
	if f.activate != nil {
		return nil, f.activate
	}
	return &controlv1.ActivateResponse{}, nil
}

func (f *fakeProxy) Finish(context.Context, *controlv1.FinishRequest) (*controlv1.FinishResponse, error) {
	return f.finish, nil
}

func proxyClientFor(t *testing.T, f *fakeProxy) *ProxyClient {
	conn := grpctest.Dial(t, func(gs *grpc.Server) { controlv1.RegisterProxyControlServiceServer(gs, f) })
	return NewProxyClient(controlv1.NewProxyControlServiceClient(conn))
}

func TestProxyClient_FinishDecodesCountsAndReport(t *testing.T) {
	f := &fakeProxy{finish: &controlv1.FinishResponse{
		Fired: map[string]int32{"a": 1, "b": 0}, Blocked: map[string]int32{"b": 1},
		Report: &controlv1.LifecycleReport{Pending: 2, Aborted: 1, Ambiguous: 3, LateRejected: 4}}}
	fin, err := proxyClientFor(t, f).Finish(context.Background(), "r1")
	if err != nil || fin.Fired["a"] != 1 || fin.Fired["b"] != 0 || fin.Blocked["b"] != 1 {
		t.Fatalf("counts %+v %v", fin, err)
	}
	if fin.Pending != 2 || fin.Aborted != 1 || fin.Ambiguous != 3 || fin.LateRejected != 4 {
		t.Fatalf("lifecycle counts not decoded: %+v", fin)
	}
}

// DEMO-74: without an in-flight count the controller cannot know whether the run's
// requests have stopped, so a finish without a report is an infrastructure error,
// never a verdict.
func TestProxyClient_FinishWithoutReportIsError(t *testing.T) {
	f := &fakeProxy{finish: &controlv1.FinishResponse{Fired: map[string]int32{"a": 1}}}
	if _, err := proxyClientFor(t, f).Finish(context.Background(), "r1"); err == nil {
		t.Fatal("a finish without a lifecycle report was accepted")
	}
}

func TestProxyClient_ActivateSendsInterventionsAndReportsBusy(t *testing.T) {
	f := &fakeProxy{}
	c := proxyClientFor(t, f)
	iv := schema.Intervention{ID: "drop", Selector: schema.Selector{LogicalOperation: "checkout", Source: "orders",
		Target: "payments", Method: "POST", NormalizedPath: "/charge", Attempt: 1},
		Action: schema.Action{Type: schema.ActionDropResponseAfterSuccess}}
	if err := c.Activate(context.Background(), "r1", []schema.Intervention{iv}); err != nil {
		t.Fatal(err)
	}
	if f.got.GetRunId() != "r1" || len(f.got.GetInterventions()) != 1 ||
		f.got.GetInterventions()[0].GetAction().GetType() != controlv1.ActionType_ACTION_TYPE_DROP_RESPONSE_AFTER_SUCCESS {
		t.Fatalf("proxy received %v", f.got)
	}
	f.activate = control.Error(codes.FailedPrecondition, control.ReasonStandBusy, "run r0 is active")
	if err := c.Activate(context.Background(), "r1", nil); err == nil || !strings.Contains(err.Error(), "stand busy") {
		t.Fatalf("busy proxy: %v", err)
	}
}

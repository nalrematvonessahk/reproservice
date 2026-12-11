package proxy

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"

	"reproservice/internal/control"
	controlv1 "reproservice/internal/gen/reproservice/control/v1"
	"reproservice/internal/platform/grpcx/grpctest"
	"reproservice/internal/schema"
)

// controlClient serves h's run scope through the real ProxyControlService over an
// in-memory connection.
func controlClient(t *testing.T, h *harness) controlv1.ProxyControlServiceClient {
	t.Helper()
	conn := grpctest.Dial(t, func(gs *grpc.Server) {
		controlv1.RegisterProxyControlServiceServer(gs, &controlServer{run: h.s.run, httpTargets: h.s.routes, grpcTargets: h.s.grpcRoutes})
	})
	return controlv1.NewProxyControlServiceClient(conn)
}

func activateRPC(t *testing.T, c controlv1.ProxyControlServiceClient, runID string, ivs ...schema.Intervention) error {
	t.Helper()
	pb, err := control.InterventionsToPB(ivs)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Activate(context.Background(), &controlv1.ActivateRequest{RunId: runID, Interventions: pb})
	return err
}

func wantReason(t *testing.T, err error, code codes.Code, reason string) {
	t.Helper()
	if status.Code(err) != code || control.Reason(err) != reason {
		t.Fatalf("got %v (code %v, reason %q), want %v %s", err, status.Code(err), control.Reason(err), code, reason)
	}
}

// The full controller-facing cycle over gRPC: activate, a faulted request, settle,
// finish with match counts, then recovery with AbortActive.
func TestControl_RunCycleOverGRPC(t *testing.T) {
	up := &runUpstream{}
	h := newHarness(t, up)
	c := controlClient(t, h)
	ctx := context.Background()

	if err := activateRPC(t, c, h.runID, delayIV(5)); err != nil {
		t.Fatal(err)
	}
	if code := <-asyncDo(t, h, "/payments/charge"); code != 200 {
		t.Fatalf("faulted request status %d", code)
	}
	st, err := c.Settle(ctx, &controlv1.SettleRequest{RunId: h.runID, Timeout: durationpb.New(time.Second)})
	if err != nil || !st.GetReport().GetSettled() || st.GetReport().GetPending() != 0 {
		t.Fatalf("settle %v %v", st, err)
	}
	fin, err := c.Finish(ctx, &controlv1.FinishRequest{RunId: h.runID, Wait: durationpb.New(time.Second)})
	if err != nil || !fin.GetReport().GetSettled() || fin.GetFired()[delayIV(5).ID] != 1 {
		t.Fatalf("finish %v %v", fin, err)
	}
	if err := activateRPC(t, c, "run-2"); err != nil {
		t.Fatal(err)
	}
	ab, err := c.AbortActive(ctx, &controlv1.AbortActiveRequest{Wait: durationpb.New(100 * time.Millisecond)})
	if err != nil || ab.GetAbortedRunId() != "run-2" || ab.GetPending() != 0 {
		t.Fatalf("abort %v %v", ab, err)
	}
	ab, err = c.AbortActive(ctx, &controlv1.AbortActiveRequest{})
	if err != nil || ab.GetAbortedRunId() != "" {
		t.Fatalf("abort with nothing active: %v %v", ab, err)
	}
}

// Every refusal carries a stable reason the controller can act on (ADR-007).
func TestControl_ErrorReasons(t *testing.T) {
	h := newHarness(t, &runUpstream{})
	c := controlClient(t, h)
	ctx := context.Background()

	if err := activateRPC(t, c, "run-1"); err != nil {
		t.Fatal(err)
	}
	wantReason(t, activateRPC(t, c, "run-2"), codes.FailedPrecondition, control.ReasonStandBusy)

	_, err := c.Settle(ctx, &controlv1.SettleRequest{RunId: "run-2"})
	wantReason(t, err, codes.FailedPrecondition, control.ReasonNotActiveRun)

	_, err = c.Settle(ctx, &controlv1.SettleRequest{RunId: "run-1", Timeout: durationpb.New(2 * maxControlWait)})
	wantReason(t, err, codes.InvalidArgument, "INVALID_WAIT")
	_, err = c.Finish(ctx, &controlv1.FinishRequest{RunId: "run-1", Wait: durationpb.New(-time.Second)})
	wantReason(t, err, codes.InvalidArgument, "INVALID_WAIT")

	if _, err := c.Finish(ctx, &controlv1.FinishRequest{RunId: "run-1"}); err != nil {
		t.Fatal(err)
	}
	wantReason(t, activateRPC(t, c, "run-1"), codes.FailedPrecondition, control.ReasonRunEnded)
	_, err = c.Finish(ctx, &controlv1.FinishRequest{RunId: "run-1"})
	wantReason(t, err, codes.FailedPrecondition, control.ReasonNotActiveRun)

	_, err = c.Activate(ctx, &controlv1.ActivateRequest{})
	wantReason(t, err, codes.InvalidArgument, "INVALID_RUN_ID")
	_, err = c.Activate(ctx, &controlv1.ActivateRequest{RunId: "run-3",
		Interventions: []*controlv1.Intervention{{Id: "x", Action: &controlv1.Action{}}}})
	wantReason(t, err, codes.InvalidArgument, "INVALID_INTERVENTION")
}

// The settle wait ends when the controller's call is cancelled.
func TestControl_SettleStopsWhenCallerCancels(t *testing.T) {
	h := newHarness(t, &runUpstream{})
	c := controlClient(t, h)
	if err := activateRPC(t, c, h.runID, delayIV(3000)); err != nil {
		t.Fatal(err)
	}
	res := asyncDo(t, h, "/payments/charge")
	waitInflight(t, h.s.run, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := c.Settle(ctx, &controlv1.SettleRequest{RunId: h.runID, Timeout: durationpb.New(10 * time.Second)})
	if status.Code(err) != codes.DeadlineExceeded || time.Since(start) > 2*time.Second {
		t.Fatalf("settle returned %v after %v", err, time.Since(start))
	}
	h.s.run.terminate(h.runID, time.Second)
	<-res
}

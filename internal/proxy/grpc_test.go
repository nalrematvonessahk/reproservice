package proxy

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"reproservice/internal/control"
	controlv1 "reproservice/internal/gen/reproservice/control/v1"
	"reproservice/internal/platform/metrics"
	"reproservice/internal/schema"
)

// countingHealth is a gRPC upstream: it counts the calls that reached it and answers
// with err when set.
type countingHealth struct {
	healthpb.UnimplementedHealthServer
	calls atomic.Int32
	err   error
}

func (c *countingHealth) Check(context.Context, *healthpb.HealthCheckRequest) (*healthpb.HealthCheckResponse, error) {
	c.calls.Add(1)
	if c.err != nil {
		return nil, c.err
	}
	return &healthpb.HealthCheckResponse{Status: healthpb.HealthCheckResponse_SERVING}, nil
}

const checkPath = "/grpc.health.v1.Health/Check"

// grpcHarness adds a gRPC route "ledger" to the HTTP harness: a real gRPC server as
// upstream, the proxy's h2c listener for the route, and a grpc-go client dialing it.
type grpcHarness struct {
	*harness
	up     *countingHealth
	client healthpb.HealthClient
	addr   string
}

func newGRPCHarness(t *testing.T) *grpcHarness {
	t.Helper()
	h := newHarness(t, http.NotFoundHandler())
	up := &countingHealth{}

	upLis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gs := grpc.NewServer()
	healthpb.RegisterHealthServer(gs, up)
	go gs.Serve(upLis)
	t.Cleanup(gs.Stop)

	h.s.grpcRoutes = map[string]*url.URL{"ledger": {Scheme: "http", Host: upLis.Addr().String()}}
	pLis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ps := h.s.grpcServer("ledger", h.s.log)
	go ps.Serve(pLis)
	t.Cleanup(func() { ps.Close() })

	conn, err := grpc.NewClient(pLis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return &grpcHarness{harness: h, up: up, client: healthpb.NewHealthClient(conn), addr: pLis.Addr().String()}
}

// check calls Health/Check through the proxy as service "transfer" in logical operation
// "transfer-001", attempt 1.
func (g *grpcHarness) check(t *testing.T) (*healthpb.HealthCheckResponse, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ctx = metadata.AppendToOutgoingContext(ctx, "x-run-id", g.runID, "x-logical-operation", "transfer-001",
		"x-source", "transfer", "x-attempt", "1")
	return g.client.Check(ctx, &healthpb.HealthCheckRequest{})
}

func ledgerSelector() schema.Selector {
	return schema.Selector{LogicalOperation: "transfer-001", Source: "transfer", Target: "ledger",
		Method: "POST", NormalizedPath: checkPath, Attempt: 1}
}

func grpcCode(ev schema.Event) int {
	if ev.GRPCStatus == nil {
		return -1
	}
	return *ev.GRPCStatus
}

// FR15: a call that matches no intervention is forwarded unchanged, and the journal
// records it under the gRPC selector with the upstream's status.
func TestGRPC_UnmatchedCallForwardedAndJournaled(t *testing.T) {
	g := newGRPCHarness(t)
	other := ledgerSelector()
	other.Attempt = 2
	g.activate(t, schema.Intervention{ID: "f", Selector: other, Action: schema.Action{Type: schema.ActionGRPCError, GRPCCode: 14}})

	resp, err := g.check(t)
	if err != nil || resp.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		t.Fatalf("Check through the proxy = %v, %v; want SERVING", resp, err)
	}
	if n := g.up.calls.Load(); n != 1 {
		t.Fatalf("upstream calls = %d, want 1", n)
	}
	evs := g.waitEvents(t, 1)
	if len(evs) != 1 {
		t.Fatalf("events = %+v, want 1", evs)
	}
	ev := evs[0]
	if ev.Selector() != ledgerSelector() || ev.Result != schema.ResultForwarded || grpcCode(ev) != 0 || ev.StatusCode != 200 {
		t.Fatalf("event = %+v (grpc_status %d), want forwarded %v with grpc_status 0", ev, grpcCode(ev), ledgerSelector())
	}
}

// FR15: grpc_error answers with the configured code and never reaches upstream.
func TestGRPC_ErrorInjectedBeforeUpstream(t *testing.T) {
	g := newGRPCHarness(t)
	g.activate(t, schema.Intervention{ID: "f", Selector: ledgerSelector(), Action: schema.Action{Type: schema.ActionGRPCError, GRPCCode: 14}})

	_, err := g.check(t)
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("Check error = %v, want UNAVAILABLE", err)
	}
	if n := g.up.calls.Load(); n != 0 {
		t.Fatalf("upstream calls = %d, want 0: the error must be synthesized", n)
	}
	evs := g.waitEvents(t, 1)
	if len(evs) != 1 || evs[0].ActionID != "f" || evs[0].Phase != schema.PhaseFault ||
		evs[0].Result != schema.ResultFaulted || grpcCode(evs[0]) != 14 {
		t.Fatalf("events = %+v, want one fault/faulted event of f with grpc_status 14", evs)
	}
}

// FR05 + FR15: the upstream call completes, then the caller's stream is reset; the
// journal has the successful call and the drop, linked by parent_event_id.
func TestGRPC_DropResponseAfterSuccess(t *testing.T) {
	g := newGRPCHarness(t)
	g.activate(t, schema.Intervention{ID: "drop", Selector: ledgerSelector(), Action: schema.Action{Type: schema.ActionDropResponseAfterSuccess}})

	resp, err := g.check(t)
	if err == nil {
		t.Fatalf("Check succeeded with %v; the response should have been dropped", resp)
	}
	if c := status.Code(err); c == codes.OK || c == codes.DeadlineExceeded {
		t.Fatalf("Check error = %v, want a transport error from the reset stream", err)
	}
	if n := g.up.calls.Load(); n != 1 {
		t.Fatalf("upstream calls = %d, want 1: the work must have been done", n)
	}
	evs := g.waitEvents(t, 2)
	if len(evs) != 2 {
		t.Fatalf("events = %+v, want 2", evs)
	}
	fwd, drop := evs[0], evs[1]
	if fwd.Result != schema.ResultForwarded || grpcCode(fwd) != 0 || fwd.ActionID != "" {
		t.Fatalf("first event = %+v, want the forwarded upstream call with grpc_status 0", fwd)
	}
	if drop.Result != schema.ResultDropped || drop.ActionID != "drop" || drop.ParentEventID != fwd.EventID || grpcCode(drop) != 0 {
		t.Fatalf("second event = %+v, want the drop of %s", drop, fwd.EventID)
	}
}

// FR05: the drop fires only after success. An upstream error goes to the caller as is.
func TestGRPC_DropDoesNotFireOnUpstreamError(t *testing.T) {
	g := newGRPCHarness(t)
	g.up.err = status.Error(codes.NotFound, "no such account")
	g.activate(t, schema.Intervention{ID: "drop", Selector: ledgerSelector(), Action: schema.Action{Type: schema.ActionDropResponseAfterSuccess}})

	_, err := g.check(t)
	if status.Code(err) != codes.NotFound || !strings.Contains(err.Error(), "no such account") {
		t.Fatalf("Check error = %v, want the upstream NOT_FOUND relayed", err)
	}
	evs := g.waitEvents(t, 1)
	time.Sleep(50 * time.Millisecond)
	if evs = g.events(); len(evs) != 1 || evs[0].Result != schema.ResultForwarded || grpcCode(evs[0]) != 5 {
		t.Fatalf("events = %+v, want one forwarded event with grpc_status 5", evs)
	}
}

// FR04 + FR15: a delayed call is forwarded after the delay and journaled as faulted.
func TestGRPC_DelayThenForward(t *testing.T) {
	g := newGRPCHarness(t)
	g.activate(t, schema.Intervention{ID: "slow", Selector: ledgerSelector(), Action: schema.Action{Type: schema.ActionDelay, DelayMs: 150}})

	start := time.Now()
	if _, err := g.check(t); err != nil {
		t.Fatalf("Check: %v", err)
	}
	if d := time.Since(start); d < 150*time.Millisecond {
		t.Fatalf("call took %s, want at least the 150 ms delay", d)
	}
	evs := g.waitEvents(t, 1)
	if len(evs) != 1 || evs[0].ActionID != "slow" || evs[0].Result != schema.ResultFaulted || grpcCode(evs[0]) != 0 {
		t.Fatalf("events = %+v, want one faulted event of slow with grpc_status 0", evs)
	}
}

// A run that is not admitting answers a gRPC caller with a gRPC status, not JSON.
func TestGRPC_RejectedCallGetsGRPCStatus(t *testing.T) {
	g := newGRPCHarness(t)
	g.activate(t, schema.Intervention{ID: "f", Selector: ledgerSelector(), Action: schema.Action{Type: schema.ActionDelay, DelayMs: 1}})
	if err := g.s.run.deactivate(g.runID); err != nil {
		t.Fatal(err)
	}
	_, err := g.check(t)
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("Check error = %v, want UNAVAILABLE from the proxy", err)
	}
	if n := g.up.calls.Load(); n != 0 {
		t.Fatalf("upstream calls = %d, want 0", n)
	}
}

// The gRPC listener refuses plain HTTP/1 requests instead of forwarding them.
func TestGRPC_ListenerRefusesHTTP1(t *testing.T) {
	g := newGRPCHarness(t)
	resp, err := http.Post("http://"+g.addr+checkPath, "application/json", strings.NewReader("{}"))
	if err == nil {
		resp.Body.Close()
		if resp.StatusCode < 400 {
			t.Fatalf("HTTP/1 request answered %d", resp.StatusCode)
		}
	}
	if n := g.up.calls.Load(); n != 0 {
		t.Fatalf("upstream calls = %d, want 0", n)
	}
}

func TestCheckProtocols(t *testing.T) {
	grpcTargets := map[string]*url.URL{"ledger": {Scheme: "http", Host: "ledger:9200"}}
	sel := func(target string) schema.Selector {
		s := ledgerSelector()
		s.Target = target
		return s
	}
	cases := []struct {
		name    string
		target  string
		action  schema.Action
		wantErr bool
	}{
		{"grpc_error on a gRPC target", "ledger", schema.Action{Type: schema.ActionGRPCError, GRPCCode: 14}, false},
		{"grpc_error on an HTTP target", "payments", schema.Action{Type: schema.ActionGRPCError, GRPCCode: 14}, true},
		{"http_error on a gRPC target", "ledger", schema.Action{Type: schema.ActionHTTPError, StatusCode: 503}, true},
		{"http_error on an HTTP target", "payments", schema.Action{Type: schema.ActionHTTPError, StatusCode: 503}, false},
		{"delay on a gRPC target", "ledger", schema.Action{Type: schema.ActionDelay, DelayMs: 5}, false},
		{"drop on a gRPC target", "ledger", schema.Action{Type: schema.ActionDropResponseAfterSuccess}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := checkProtocols([]schema.Intervention{{ID: "i", Selector: sel(tc.target), Action: tc.action}}, grpcTargets)
			if (err != nil) != tc.wantErr {
				t.Fatalf("checkProtocols error = %v, want error %v", err, tc.wantErr)
			}
		})
	}
}

func TestParseGRPCRoutes(t *testing.T) {
	httpRoutes := map[string]*url.URL{"payments": {Scheme: "http", Host: "payments:8082"}}
	cases := []struct {
		name    string
		spec    string
		want    int
		wantErr bool
	}{
		{"empty", "", 0, false},
		{"one route", "ledger@:9100=ledger:9200", 1, false},
		{"two routes", "ledger@:9100=ledger:9200, audit@:9101=audit:9300", 2, false},
		{"missing listen", "ledger=ledger:9200", 0, true},
		{"missing upstream port", "ledger@:9100=ledger", 0, true},
		{"bad listen", "ledger@9100=ledger:9200", 0, true},
		{"duplicate target", "ledger@:9100=a:1,ledger@:9101=b:1", 0, true},
		{"duplicate listen", "a@:9100=a:1,b@:9100=b:1", 0, true},
		{"clashes with an HTTP route", "payments@:9100=payments:9200", 0, true},
		{"reserved target", "healthz@:9100=x:1", 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseGRPCRoutes(tc.spec, httpRoutes)
			if (err != nil) != tc.wantErr || len(got) != tc.want {
				t.Fatalf("parseGRPCRoutes(%q) = %d routes, error %v; want %d routes, error %v", tc.spec, len(got), err, tc.want, tc.wantErr)
			}
		})
	}
}

// A stand may have only gRPC routes; the listen addresses must not clash with the
// proxy's own.
func TestLoadConfig_GRPCOnlyStand(t *testing.T) {
	cfg, err := LoadConfig(env(map[string]string{"GRPC_ROUTES": "ledger@:9100=ledger:9200"}))
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if len(cfg.Routes) != 0 || len(cfg.GRPCRoutes) != 1 || cfg.GRPCRoutes[0].Upstream.Host != "ledger:9200" {
		t.Fatalf("config = %+v", cfg)
	}
	if _, err := LoadConfig(env(map[string]string{"GRPC_ROUTES": "ledger@:9001=ledger:9200"})); err == nil {
		t.Fatal("a gRPC route on the control port was accepted")
	}
	if _, err := LoadConfig(env(nil)); err == nil {
		t.Fatal("a proxy with no routes at all was accepted")
	}
}

// FR15: Activate refuses an action that does not exist in its target's protocol, so
// the run never starts with a fault the proxy would have to guess about.
func TestControl_ActivateRejectsProtocolMismatch(t *testing.T) {
	g := newGRPCHarness(t)
	c := controlClient(t, g.harness)
	httpSel := chargeSelector()

	err := activateRPC(t, c, g.runID, schema.Intervention{ID: "f", Selector: httpSel,
		Action: schema.Action{Type: schema.ActionGRPCError, GRPCCode: 14}})
	wantReason(t, err, codes.InvalidArgument, "INVALID_INTERVENTION")

	err = activateRPC(t, c, g.runID, schema.Intervention{ID: "f", Selector: ledgerSelector(),
		Action: schema.Action{Type: schema.ActionHTTPError, StatusCode: 503}})
	wantReason(t, err, codes.InvalidArgument, "INVALID_INTERVENTION")

	if err := activateRPC(t, c, g.runID, schema.Intervention{ID: "f", Selector: ledgerSelector(),
		Action: schema.Action{Type: schema.ActionGRPCError, GRPCCode: 14}}); err != nil {
		t.Fatalf("grpc_error on the gRPC target was refused: %v", err)
	}
}

// DescribeRoutes reports every HTTP and gRPC target with its protocol, so the
// controller can apply the same rule as Activate when a scenario is imported.
func TestControl_DescribeRoutesListsBothProtocols(t *testing.T) {
	g := newGRPCHarness(t)
	c := controlClient(t, g.harness)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp, err := c.DescribeRoutes(ctx, &controlv1.DescribeRoutesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := control.RoutesFromPB(resp.GetRoutes())
	if err != nil {
		t.Fatal(err)
	}
	if got["ledger"] != schema.ProtocolGRPC {
		t.Fatalf("ledger = %q, want grpc (routes %v)", got["ledger"], got)
	}
	if len(g.s.routes) == 0 {
		t.Fatal("harness has no HTTP routes; the test would not cover them")
	}
	for name := range g.s.routes {
		if got[name] != schema.ProtocolHTTP {
			t.Fatalf("%s = %q, want http (routes %v)", name, got[name], got)
		}
	}
	if len(got) != len(g.s.routes)+len(g.s.grpcRoutes) {
		t.Fatalf("routes = %v, want exactly the HTTP and gRPC targets", got)
	}
}

// The proxy's metrics follow the journal: an injected gRPC error is a fault/faulted
// event for its target, a refused request is counted by its reason, and every request
// gets one duration observation labelled with its protocol.
func TestMetrics_FollowEventsAndRefusals(t *testing.T) {
	g := newGRPCHarness(t)
	reg := metrics.NewRegistry()
	g.s.metrics = newProxyMetrics(reg)
	g.activate(t, schema.Intervention{ID: "f", Selector: ledgerSelector(), Action: schema.Action{Type: schema.ActionGRPCError, GRPCCode: 14}})
	if _, err := g.check(t); status.Code(err) != codes.Unavailable {
		t.Fatalf("Check error = %v, want UNAVAILABLE", err)
	}
	g.waitEvents(t, 1)
	if v := g.s.metrics.events.Value("ledger", "fault", "faulted"); v != 1 {
		t.Fatalf("fault/faulted events for ledger = %v, want 1", v)
	}

	if err := g.s.run.deactivate(g.runID); err != nil {
		t.Fatal(err)
	}
	if _, err := g.check(t); status.Code(err) != codes.Unavailable {
		t.Fatalf("Check after the run ended = %v, want UNAVAILABLE", err)
	}
	if v := g.s.metrics.refused.Value("RUN_NOT_ADMITTING"); v != 1 {
		t.Fatalf("refused RUN_NOT_ADMITTING = %v, want 1", v)
	}
	if n := g.s.metrics.seconds.Count("ledger", "grpc"); n != 2 {
		t.Fatalf("duration observations = %d, want 2", n)
	}
	var b strings.Builder
	if err := reg.Write(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), `reproservice_proxy_events_total{target="ledger",phase="fault",result="faulted"} 1`) {
		t.Fatalf("exposition:\n%s", b.String())
	}
}

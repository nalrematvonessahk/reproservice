package control

import (
	"reflect"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlv1 "reproservice/internal/gen/reproservice/control/v1"
	"reproservice/internal/schema"
)

func TestInterventions_RoundTripEveryActionType(t *testing.T) {
	in := []schema.Intervention{
		{ID: "d", Selector: sel(1), Action: schema.Action{Type: schema.ActionDelay, DelayMs: 20}},
		{ID: "e", Selector: sel(2), Action: schema.Action{Type: schema.ActionHTTPError, StatusCode: 503}, DependsOn: []string{"d"}},
		{ID: "x", Selector: sel(3), Action: schema.Action{Type: schema.ActionDropResponseAfterSuccess}},
		{ID: "g", Selector: sel(4), Action: schema.Action{Type: schema.ActionGRPCError, GRPCCode: 14}},
	}
	pb, err := InterventionsToPB(in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := InterventionsFromPB(pb)
	if err != nil {
		t.Fatal(err)
	}
	for i := range in {
		if in[i].DependsOn == nil {
			in[i].DependsOn = []string{}
		}
		if out[i].DependsOn == nil {
			out[i].DependsOn = []string{}
		}
	}
	if !reflect.DeepEqual(in, out) {
		t.Fatalf("round trip changed interventions:\n in %+v\nout %+v", in, out)
	}
}

func TestInterventions_UnknownActionRejectedBothWays(t *testing.T) {
	if _, err := InterventionsToPB([]schema.Intervention{{ID: "a", Selector: sel(1), Action: schema.Action{Type: "shell"}}}); err == nil {
		t.Fatal("an action outside the closed list was sent (ADR-004)")
	}
	pb := []*controlv1.Intervention{{Id: "a", Selector: schema2pb(sel(1)), Action: &controlv1.Action{}}}
	if _, err := InterventionsFromPB(pb); err == nil {
		t.Fatal("ACTION_TYPE_UNSPECIFIED was accepted")
	}
}

func TestInterventions_FromPBValidates(t *testing.T) {
	pb := []*controlv1.Intervention{{Id: "a", Selector: &controlv1.Selector{Target: "payments"},
		Action: &controlv1.Action{Type: controlv1.ActionType_ACTION_TYPE_DELAY, DelayMs: 5}}}
	if _, err := InterventionsFromPB(pb); err == nil {
		t.Fatal("an incomplete selector was accepted")
	}
}

func TestEvent_RoundTrip(t *testing.T) {
	ev := schema.Event{EventID: "ev-1", RunID: "run-1", LogicalOperation: "checkout", Source: "orders",
		Target: "payments", Method: "POST", NormalizedPath: "/charge", Attempt: 2, ParentEventID: "ev-0",
		MonotonicOffsetMs: 42, ActionID: "drop", Phase: schema.PhaseFault, Result: schema.ResultDropped,
		StatusCode: 200, CreatedAt: time.UnixMilli(1_700_000_000_123).UTC()}
	got, err := EventFromPB(EventToPB(ev))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ev, got) {
		t.Fatalf("round trip changed the event:\n in %+v\nout %+v", ev, got)
	}
}

func TestEvent_FromPBRejectsIncomplete(t *testing.T) {
	ok := EventToPB(schema.Event{EventID: "e", RunID: "r", Phase: schema.PhaseResponse, Result: schema.ResultForwarded})
	cases := map[string]func(*controlv1.Event){
		"no run":    func(p *controlv1.Event) { p.RunId = "" },
		"no id":     func(p *controlv1.Event) { p.EventId = "" },
		"no phase":  func(p *controlv1.Event) { p.Phase = 0 },
		"no result": func(p *controlv1.Event) { p.Result = 0 },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			p := EventToPB(schema.Event{EventID: ok.EventId, RunID: ok.RunId, Phase: schema.PhaseResponse, Result: schema.ResultForwarded})
			mutate(p)
			if _, err := EventFromPB(p); err == nil {
				t.Fatal("accepted")
			}
		})
	}
	if _, err := EventFromPB(nil); err == nil {
		t.Fatal("nil event accepted")
	}
}

func TestError_ReasonSurvivesStatusRoundTrip(t *testing.T) {
	err := Error(codes.FailedPrecondition, ReasonStandBusy, "busy")
	// What a client sees: the status re-built from its wire proto.
	wire := status.FromProto(status.Convert(err).Proto()).Err()
	if status.Code(wire) != codes.FailedPrecondition || Reason(wire) != ReasonStandBusy {
		t.Fatalf("code %v reason %q", status.Code(wire), Reason(wire))
	}
	if Reason(status.Error(codes.Internal, "x")) != "" || Reason(nil) != "" {
		t.Fatal("reason invented for an error without ErrorInfo")
	}
}

func sel(attempt int) schema.Selector {
	return schema.Selector{LogicalOperation: "checkout", Source: "orders", Target: "payments",
		Method: "POST", NormalizedPath: "/charge", Attempt: attempt}
}

func schema2pb(s schema.Selector) *controlv1.Selector { return SelectorToPB(s) }

// FR15: a gRPC status survives the wire, and OK (0) stays distinct from "not gRPC".
func TestEvent_GRPCStatusRoundTrip(t *testing.T) {
	for _, code := range []*int{nil, intPtr(0), intPtr(14)} {
		ev := schema.Event{EventID: "e", RunID: "r", Phase: schema.PhaseResponse,
			Result: schema.ResultForwarded, GRPCStatus: code, CreatedAt: time.UnixMilli(1).UTC()}
		got, err := EventFromPB(EventToPB(ev))
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(ev, got) {
			t.Fatalf("grpc_status %v changed on the wire: got %v", fmtPtr(code), fmtPtr(got.GRPCStatus))
		}
	}
}

func intPtr(n int) *int { return &n }

func fmtPtr(p *int) any {
	if p == nil {
		return "nil"
	}
	return *p
}

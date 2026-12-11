// Package control holds what both ends of the internal control plane share
// (docs/17-architecture-v2.md, ADR-007): conversion between the domain types in
// internal/schema and the generated protobuf messages, and the error reasons carried
// in google.rpc.ErrorInfo. The proxy (server of ProxyControlService, client of
// EventIngestService) and the controller (the opposite roles) both use it, so a field
// or a reason cannot be mapped differently on the two sides.
package control

import (
	"fmt"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	controlv1 "reproservice/internal/gen/reproservice/control/v1"
	"reproservice/internal/schema"
)

var actionToPB = map[schema.ActionType]controlv1.ActionType{
	schema.ActionDelay:                    controlv1.ActionType_ACTION_TYPE_DELAY,
	schema.ActionHTTPError:                controlv1.ActionType_ACTION_TYPE_HTTP_ERROR,
	schema.ActionDropResponseAfterSuccess: controlv1.ActionType_ACTION_TYPE_DROP_RESPONSE_AFTER_SUCCESS,
	schema.ActionGRPCError:                controlv1.ActionType_ACTION_TYPE_GRPC_ERROR,
}

var phaseToPB = map[schema.EventPhase]controlv1.EventPhase{
	schema.PhaseRequest:  controlv1.EventPhase_EVENT_PHASE_REQUEST,
	schema.PhaseResponse: controlv1.EventPhase_EVENT_PHASE_RESPONSE,
	schema.PhaseFault:    controlv1.EventPhase_EVENT_PHASE_FAULT,
}

var resultToPB = map[schema.EventResult]controlv1.EventResult{
	schema.ResultForwarded: controlv1.EventResult_EVENT_RESULT_FORWARDED,
	schema.ResultFaulted:   controlv1.EventResult_EVENT_RESULT_FAULTED,
	schema.ResultDropped:   controlv1.EventResult_EVENT_RESULT_DROPPED,
	schema.ResultHeld:      controlv1.EventResult_EVENT_RESULT_HELD,
}

func invert[K comparable, V comparable](m map[K]V) map[V]K {
	out := make(map[V]K, len(m))
	for k, v := range m {
		out[v] = k
	}
	return out
}

var (
	actionFromPB = invert(actionToPB)
	phaseFromPB  = invert(phaseToPB)
	resultFromPB = invert(resultToPB)
)

// SelectorToPB converts a selector for the wire.
func SelectorToPB(s schema.Selector) *controlv1.Selector {
	return &controlv1.Selector{
		LogicalOperation: s.LogicalOperation, Source: s.Source, Target: s.Target,
		Method: s.Method, NormalizedPath: s.NormalizedPath, Attempt: int32(s.Attempt),
	}
}

// SelectorFromPB converts a selector from the wire; a nil selector is the zero value.
func SelectorFromPB(s *controlv1.Selector) schema.Selector {
	return schema.Selector{
		LogicalOperation: s.GetLogicalOperation(), Source: s.GetSource(), Target: s.GetTarget(),
		Method: s.GetMethod(), NormalizedPath: s.GetNormalizedPath(), Attempt: int(s.GetAttempt()),
	}
}

// InterventionsToPB converts interventions for the wire. An action type outside the
// closed list (ADR-004) is an error: it must never reach the proxy as "unspecified".
func InterventionsToPB(ivs []schema.Intervention) ([]*controlv1.Intervention, error) {
	out := make([]*controlv1.Intervention, 0, len(ivs))
	for _, iv := range ivs {
		at, ok := actionToPB[iv.Action.Type]
		if !ok {
			return nil, fmt.Errorf("intervention %s: unknown action type %q", iv.ID, iv.Action.Type)
		}
		out = append(out, &controlv1.Intervention{
			Id:        iv.ID,
			Selector:  SelectorToPB(iv.Selector),
			Action: &controlv1.Action{Type: at, DelayMs: int32(iv.Action.DelayMs), StatusCode: int32(iv.Action.StatusCode),
				GrpcCode: int32(iv.Action.GRPCCode)},
			DependsOn: append([]string(nil), iv.DependsOn...),
		})
	}
	return out, nil
}

// InterventionsFromPB converts and validates interventions received from the wire, so
// the proxy applies exactly what the scenario validation accepted.
func InterventionsFromPB(ivs []*controlv1.Intervention) ([]schema.Intervention, error) {
	out := make([]schema.Intervention, 0, len(ivs))
	for _, p := range ivs {
		at, ok := actionFromPB[p.GetAction().GetType()]
		if !ok {
			return nil, fmt.Errorf("intervention %s: unknown action type %s", p.GetId(), p.GetAction().GetType())
		}
		iv := schema.Intervention{
			ID:       p.GetId(),
			Selector: SelectorFromPB(p.GetSelector()),
			Action: schema.Action{Type: at, DelayMs: int(p.GetAction().GetDelayMs()),
				StatusCode: int(p.GetAction().GetStatusCode()), GRPCCode: int(p.GetAction().GetGrpcCode())},
			DependsOn: append([]string(nil), p.GetDependsOn()...),
		}
		if err := iv.Validate(); err != nil {
			return nil, err
		}
		out = append(out, iv)
	}
	return out, nil
}

// EventToPB converts a journal event for the wire.
func EventToPB(ev schema.Event) *controlv1.Event {
	p := &controlv1.Event{
		EventId: ev.EventID, RunId: ev.RunID, LogicalOperation: ev.LogicalOperation,
		Source: ev.Source, Target: ev.Target, Method: ev.Method, NormalizedPath: ev.NormalizedPath,
		Attempt: int32(ev.Attempt), ParentEventId: ev.ParentEventID,
		MonotonicOffsetMs: ev.MonotonicOffsetMs, ActionId: ev.ActionID,
		Phase: phaseToPB[ev.Phase], Result: resultToPB[ev.Result], StatusCode: int32(ev.StatusCode),
	}
	if ev.GRPCStatus != nil {
		code := int32(*ev.GRPCStatus)
		p.GrpcStatus = &code
	}
	if !ev.CreatedAt.IsZero() {
		p.CreatedAt = timestamppb.New(ev.CreatedAt)
	}
	return p
}

// EventFromPB converts and checks an event received from the wire. An event without a
// run, an id, or a known phase and result is rejected rather than stored half-empty.
func EventFromPB(p *controlv1.Event) (schema.Event, error) {
	if p == nil {
		return schema.Event{}, fmt.Errorf("event is required")
	}
	phase, okPhase := phaseFromPB[p.GetPhase()]
	result, okResult := resultFromPB[p.GetResult()]
	switch {
	case p.GetRunId() == "":
		return schema.Event{}, fmt.Errorf("event run_id is required")
	case p.GetEventId() == "":
		return schema.Event{}, fmt.Errorf("event event_id is required")
	case !okPhase:
		return schema.Event{}, fmt.Errorf("event phase %s is not supported", p.GetPhase())
	case !okResult:
		return schema.Event{}, fmt.Errorf("event result %s is not supported", p.GetResult())
	}
	ev := schema.Event{
		EventID: p.GetEventId(), RunID: p.GetRunId(), LogicalOperation: p.GetLogicalOperation(),
		Source: p.GetSource(), Target: p.GetTarget(), Method: p.GetMethod(),
		NormalizedPath: p.GetNormalizedPath(), Attempt: int(p.GetAttempt()),
		ParentEventID: p.GetParentEventId(), MonotonicOffsetMs: p.GetMonotonicOffsetMs(),
		ActionID: p.GetActionId(), Phase: phase, Result: result, StatusCode: int(p.GetStatusCode()),
	}
	if p.GrpcStatus != nil {
		code := int(p.GetGrpcStatus())
		ev.GRPCStatus = &code
	}
	if p.GetCreatedAt() != nil {
		ev.CreatedAt = p.GetCreatedAt().AsTime()
	} else {
		ev.CreatedAt = time.Now()
	}
	return ev, nil
}

// CountsFromPB converts a per-intervention count map from the wire.
func CountsFromPB(m map[string]int32) map[string]int {
	out := make(map[string]int, len(m))
	for k, v := range m {
		out[k] = int(v)
	}
	return out
}

// CountsToPB converts a per-intervention count map for the wire.
func CountsToPB(m map[string]int) map[string]int32 {
	out := make(map[string]int32, len(m))
	for k, v := range m {
		out[k] = int32(v)
	}
	return out
}

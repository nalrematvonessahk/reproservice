package controller

import (
	"context"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"reproservice/internal/control"
	"reproservice/internal/controller/store"
	controlv1 "reproservice/internal/gen/reproservice/control/v1"
	"reproservice/internal/platform/grpcx/grpctest"
	"reproservice/internal/schema"
)

type fakeEventStore struct {
	err error
	got []schema.Event
}

func (f *fakeEventStore) InsertEvent(_ context.Context, ev schema.Event) error {
	if f.err != nil {
		return f.err
	}
	f.got = append(f.got, ev)
	return nil
}

func ingestClient(t *testing.T, st eventStore) controlv1.EventIngestServiceClient {
	conn := grpctest.Dial(t, func(gs *grpc.Server) { controlv1.RegisterEventIngestServiceServer(gs, NewIngestServer(st)) })
	return controlv1.NewEventIngestServiceClient(conn)
}

func event() *controlv1.Event {
	return control.EventToPB(schema.Event{EventID: "ev-1", RunID: "run-1", Phase: schema.PhaseResponse, Result: schema.ResultForwarded})
}

func TestIngest_StoresEvent(t *testing.T) {
	st := &fakeEventStore{}
	if _, err := ingestClient(t, st).RecordEvent(context.Background(), &controlv1.RecordEventRequest{Event: event()}); err != nil {
		t.Fatal(err)
	}
	if len(st.got) != 1 || st.got[0].EventID != "ev-1" || st.got[0].CreatedAt.IsZero() {
		t.Fatalf("stored %+v", st.got)
	}
}

// Store outcomes map to stable reasons (ADR-007); RUN_FINALIZED is DEMO-74's refusal
// of a stale request's event.
func TestIngest_ErrorReasons(t *testing.T) {
	for _, tc := range []struct {
		err    error
		code   codes.Code
		reason string
	}{
		{store.ErrRunFinalized, codes.FailedPrecondition, control.ReasonRunFinalized},
		{store.ErrNotFound, codes.NotFound, control.ReasonRunNotFound},
	} {
		_, err := ingestClient(t, &fakeEventStore{err: tc.err}).RecordEvent(context.Background(), &controlv1.RecordEventRequest{Event: event()})
		if status.Code(err) != tc.code || control.Reason(err) != tc.reason {
			t.Errorf("%v: got %v (%q)", tc.err, err, control.Reason(err))
		}
	}
	_, err := ingestClient(t, &fakeEventStore{}).RecordEvent(context.Background(), &controlv1.RecordEventRequest{})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("empty request: %v", err)
	}
}

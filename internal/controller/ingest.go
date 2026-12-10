package controller

import (
	"context"
	"errors"

	"google.golang.org/grpc/codes"

	"reproservice/internal/control"
	"reproservice/internal/controller/store"
	controlv1 "reproservice/internal/gen/reproservice/control/v1"
	"reproservice/internal/schema"
)

// eventStore is what event ingestion needs from the metadata store.
type eventStore interface {
	InsertEvent(ctx context.Context, ev schema.Event) error
}

// IngestServer implements EventIngestService: the proxy's journal events enter the
// metadata store here. It is served on the controller's internal gRPC port, which is
// not published to the host (NFR01), so only the stand can write to a run's journal.
type IngestServer struct {
	controlv1.UnimplementedEventIngestServiceServer
	store eventStore
}

func NewIngestServer(st eventStore) *IngestServer { return &IngestServer{store: st} }

func (s *IngestServer) RecordEvent(ctx context.Context, req *controlv1.RecordEventRequest) (*controlv1.RecordEventResponse, error) {
	ev, err := control.EventFromPB(req.GetEvent())
	if err != nil {
		return nil, control.Error(codes.InvalidArgument, "INVALID_EVENT", err.Error())
	}
	switch err := s.store.InsertEvent(ctx, ev); {
	case errors.Is(err, store.ErrRunFinalized):
		// DEMO-74: a stale request's event cannot change a finished run's journal.
		return nil, control.Error(codes.FailedPrecondition, control.ReasonRunFinalized, err.Error())
	case errors.Is(err, store.ErrNotFound):
		return nil, control.Error(codes.NotFound, control.ReasonRunNotFound, "no run "+ev.RunID)
	case err != nil:
		return nil, control.Error(codes.Internal, "DB_ERROR", err.Error())
	}
	return &controlv1.RecordEventResponse{}, nil
}

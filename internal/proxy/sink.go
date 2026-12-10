package proxy

import (
	"context"
	"log/slog"
	"time"

	"google.golang.org/grpc/status"

	"reproservice/internal/control"
	controlv1 "reproservice/internal/gen/reproservice/control/v1"
	"reproservice/internal/schema"
)

// EventSink receives the proxy's journal events. Emit is synchronous: a run request is
// released (and settle can complete) only after its events were handed over, so the
// journal is complete before the oracle reads the run.
type EventSink interface {
	Emit(ctx context.Context, ev schema.Event)
}

// emitTimeout bounds one event delivery; finish waits for handlers, so a hung controller
// must not hold a run request forever.
const emitTimeout = 2 * time.Second

// grpcSink delivers events to the controller's EventIngestService. A failed delivery is
// logged, not retried: the run's verdict is decided from the journal and the database,
// and the controller already refuses events of a finished run (RUN_FINALIZED).
type grpcSink struct {
	client controlv1.EventIngestServiceClient
	log    *slog.Logger
}

func (s *grpcSink) Emit(ctx context.Context, ev schema.Event) {
	ctx, cancel := context.WithTimeout(ctx, emitTimeout)
	defer cancel()
	_, err := s.client.RecordEvent(ctx, &controlv1.RecordEventRequest{Event: control.EventToPB(ev)})
	if err != nil {
		s.log.Warn("event not recorded", "event_id", ev.EventID, "run_id", ev.RunID,
			"code", status.Code(err).String(), "reason", control.Reason(err), "err", err)
	}
}

// discardSink is used when no controller is configured (the overhead measurement runs
// the proxy alone).
type discardSink struct{}

func (discardSink) Emit(context.Context, schema.Event) {}

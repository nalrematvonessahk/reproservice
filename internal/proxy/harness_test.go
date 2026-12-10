package proxy

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"

	"reproservice/internal/control"
	controlv1 "reproservice/internal/gen/reproservice/control/v1"
	"reproservice/internal/platform/grpcx/grpctest"
	"reproservice/internal/schema"
)

// harness runs the real proxy handler between a test client, a fake upstream
// ("payments") and a fake controller. Events travel the real path: the proxy's gRPC
// sink calls the fake controller's EventIngestService over an in-memory connection.
type harness struct {
	s     *server
	srv   *httptest.Server
	logs  *syncBuffer
	mu    sync.Mutex
	evs   []schema.Event
	runID string
}

// syncBuffer is a bytes.Buffer safe for the concurrent writes of request handlers.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// fakeIngest is the controller side of EventIngestService in proxy tests.
type fakeIngest struct {
	controlv1.UnimplementedEventIngestServiceServer
	h *harness
}

func (f *fakeIngest) RecordEvent(_ context.Context, req *controlv1.RecordEventRequest) (*controlv1.RecordEventResponse, error) {
	ev, err := control.EventFromPB(req.GetEvent())
	if err != nil {
		return nil, err
	}
	f.h.mu.Lock()
	f.h.evs = append(f.h.evs, ev)
	f.h.mu.Unlock()
	return &controlv1.RecordEventResponse{}, nil
}

func newHarness(t *testing.T, upstream http.Handler) *harness {
	t.Helper()
	h := &harness{logs: &syncBuffer{}, runID: "run-test"}

	up := httptest.NewServer(upstream)
	t.Cleanup(up.Close)
	conn := grpctest.Dial(t, func(gs *grpc.Server) { controlv1.RegisterEventIngestServiceServer(gs, &fakeIngest{h: h}) })
	logger := slog.New(slog.NewTextHandler(io.MultiWriter(h.logs, os.Stderr), nil))

	upURL, _ := url.Parse(up.URL)
	h.s = &server{
		routes:    map[string]*url.URL{"payments": upURL},
		run:       &activeRun{},
		sink:      &grpcSink{client: controlv1.NewEventIngestServiceClient(conn), log: logger},
		log:       logger,
		startedAt: time.Now(),
	}
	h.srv = httptest.NewServer(http.HandlerFunc(h.s.handleProxy))
	t.Cleanup(h.srv.Close)
	return h
}

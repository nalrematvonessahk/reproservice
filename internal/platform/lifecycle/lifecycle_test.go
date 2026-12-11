package lifecycle

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"
)

func discard() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func listen(t *testing.T) net.Listener {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return lis
}

// A request in progress when the stop is requested still gets its response.
func TestRun_GracefulStopFinishesInFlightRequest(t *testing.T) {
	started := make(chan struct{})
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		time.Sleep(200 * time.Millisecond)
		w.Write([]byte("done"))
	})}
	lis := listen(t)
	ctx, cancel := context.WithCancel(context.Background())
	runErr := make(chan error, 1)
	go func() { runErr <- Run(ctx, discard(), HTTP("api", srv, lis)) }()

	body := make(chan string, 1)
	go func() {
		resp, err := http.Get("http://" + lis.Addr().String())
		if err != nil {
			body <- "error: " + err.Error()
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		body <- string(b)
	}()
	<-started
	cancel()
	if got := <-body; got != "done" {
		t.Fatalf("in-flight request got %q", got)
	}
	if err := <-runErr; err != nil {
		t.Fatalf("Run returned %v after a requested stop", err)
	}
}

func TestRun_ServeFailureStopsTheOthers(t *testing.T) {
	stopped := make(chan struct{})
	failing := Server{Name: "bad", Serve: func() error { return errors.New("boom") },
		Stop: func(context.Context) error { return nil }}
	block := make(chan struct{})
	other := Server{Name: "good", Serve: func() error { <-block; return nil },
		Stop: func(context.Context) error { close(stopped); close(block); return nil }}
	err := Run(context.Background(), discard(), failing, other)
	if err == nil || err.Error() != "bad: boom" {
		t.Fatalf("err %v", err)
	}
	select {
	case <-stopped:
	default:
		t.Fatal("the healthy server was not stopped")
	}
}

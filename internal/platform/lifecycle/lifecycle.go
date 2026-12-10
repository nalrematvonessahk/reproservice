// Package lifecycle runs a binary's servers together and stops them gracefully: when
// the context ends (SIGINT/SIGTERM in the mains) or any server fails, every server is
// asked to stop and given ShutdownTimeout to finish the requests it is serving.
package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"google.golang.org/grpc"
)

// ShutdownTimeout bounds a graceful stop. A delay fault legitimately holds a proxy
// response for its delay; anything still running after this is cut off.
const ShutdownTimeout = 10 * time.Second

// Server is one listener of a binary.
type Server struct {
	Name string
	// Serve blocks until the server stops; returning nil means a requested stop.
	Serve func() error
	// Stop stops the server gracefully, giving up when ctx ends.
	Stop func(ctx context.Context) error
}

// HTTP adapts an http.Server whose listener is already open.
func HTTP(name string, srv *http.Server, lis net.Listener) Server {
	return Server{
		Name: name,
		Serve: func() error {
			if err := srv.Serve(lis); !errors.Is(err, http.ErrServerClosed) {
				return err
			}
			return nil
		},
		Stop: srv.Shutdown,
	}
}

// GRPC adapts a grpc.Server whose listener is already open. A graceful stop that does
// not finish in time becomes a hard stop.
func GRPC(name string, srv *grpc.Server, lis net.Listener) Server {
	return Server{
		Name:  name,
		Serve: func() error { return srv.Serve(lis) },
		Stop: func(ctx context.Context) error {
			done := make(chan struct{})
			go func() { srv.GracefulStop(); close(done) }()
			select {
			case <-done:
				return nil
			case <-ctx.Done():
				srv.Stop()
				return ctx.Err()
			}
		},
	}
}

// Run serves every server until ctx ends or one of them fails, then stops them all.
// It returns the first serve error (nil after a requested stop).
func Run(ctx context.Context, log *slog.Logger, servers ...Server) error {
	errc := make(chan error, len(servers))
	for _, s := range servers {
		go func() {
			log.Info("serving", "server", s.Name)
			if err := s.Serve(); err != nil {
				errc <- fmt.Errorf("%s: %w", s.Name, err)
				return
			}
			errc <- nil
		}()
	}

	var first error
	select {
	case <-ctx.Done():
		log.Info("shutting down", "cause", context.Cause(ctx))
	case first = <-errc:
		log.Error("server stopped unexpectedly, shutting down", "err", first)
	}

	sctx, cancel := context.WithTimeout(context.Background(), ShutdownTimeout)
	defer cancel()
	var wg sync.WaitGroup
	for _, s := range servers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.Stop(sctx); err != nil {
				log.Warn("graceful stop incomplete", "server", s.Name, "err", err)
			}
		}()
	}
	wg.Wait()
	return first
}

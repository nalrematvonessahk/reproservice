// Package grpcx builds the platform's gRPC servers and client connections with the same
// conventions everywhere: panic recovery, one log record per call, and plaintext
// transport, which is acceptable only because the control plane runs inside the stand's
// internal network and its ports are never published (NFR01, ADR-007).
package grpcx

import (
	"context"
	"log/slog"
	"runtime/debug"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

// NewServer returns a gRPC server with recovery and logging interceptors.
func NewServer(log *slog.Logger) *grpc.Server {
	return grpc.NewServer(grpc.ChainUnaryInterceptor(Logging(log), Recovery(log)))
}

// Recovery turns a handler panic into codes.Internal instead of killing the process.
func Recovery(log *slog.Logger) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
		defer func() {
			if r := recover(); r != nil {
				log.Error("grpc handler panic", "method", info.FullMethod, "panic", r, "stack", string(debug.Stack()))
				err = status.Error(codes.Internal, "internal error")
			}
		}()
		return handler(ctx, req)
	}
}

// Logging records method, status code and duration of every call (debug for OK,
// warn otherwise). Messages are not logged.
func Logging(log *slog.Logger) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		start := time.Now()
		resp, err := handler(ctx, req)
		code := status.Code(err)
		level := slog.LevelDebug
		if code != codes.OK {
			level = slog.LevelWarn
		}
		log.Log(ctx, level, "grpc call", "method", info.FullMethod, "code", code.String(),
			"duration_ms", time.Since(start).Milliseconds(), "err", err)
		return resp, err
	}
}

// Dial opens a client connection to addr inside the stand network. The connection is
// lazy: it does not fail if the peer is not up yet; each call carries its own deadline.
func Dial(addr string) (*grpc.ClientConn, error) {
	return grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
}

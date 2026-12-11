package main

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// The demo's retry policy is part of the bug it reproduces: a lost Debit response
// (a transport error) is retried once with attempt 2; a request error is not.
func TestCallWithRetry(t *testing.T) {
	req := transferRequest{LogicalOperation: "transfer-001", RunID: "run-1"}
	cases := []struct {
		name      string
		first     error
		wantCalls int
		wantOK    bool
	}{
		{"success", nil, 1, true},
		{"reset stream is retried", status.Error(codes.Unavailable, "stream reset"), 2, true},
		{"internal is retried", status.Error(codes.Internal, "RST_STREAM"), 2, true},
		{"not found is not retried", status.Error(codes.NotFound, "no such account"), 1, false},
		{"invalid argument is not retried", status.Error(codes.InvalidArgument, "bad"), 1, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var attempts []string
			err := callWithRetry(context.Background(), req, func(ctx context.Context) error {
				md, _ := metadata.FromOutgoingContext(ctx)
				attempts = append(attempts, md.Get("x-attempt")[0])
				if len(attempts) == 1 {
					return tc.first
				}
				return nil
			})
			if len(attempts) != tc.wantCalls || (err == nil) != tc.wantOK {
				t.Fatalf("attempts %v, err %v; want %d calls, ok %v", attempts, err, tc.wantCalls, tc.wantOK)
			}
			for i, a := range attempts {
				if want := string(rune('1' + i)); a != want {
					t.Fatalf("attempt %d sent x-attempt %q", i+1, a)
				}
			}
		})
	}
}

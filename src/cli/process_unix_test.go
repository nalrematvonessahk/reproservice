//go:build unix

package main

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"testing"
	"time"
)

// startPollingBinary starts reprocli against a run stuck in RUNNING and returns once
// the CLI is polling, i.e. after its signal handler is installed.
func startPollingBinary(t *testing.T, fc *fakeController) (*procHandle, error) {
	t.Helper()
	polling := make(chan struct{})
	var once sync.Once
	fc.on("get", func(w http.ResponseWriter, r *http.Request, n int) bool {
		if n >= 2 {
			once.Do(func() { close(polling) })
		}
		return false
	})
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	cmd := processCommand(ctx, reprocliBinary(t), args(t, fc.URL(), "-timeout", "1m")...)
	h := &procHandle{cmd: cmd}
	cmd.Stdout, cmd.Stderr = &h.stdout, &h.stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	select {
	case <-polling:
	case <-time.After(20 * time.Second):
		cmd.Process.Kill()
		t.Fatalf("CLI never started polling; stderr:\n%s", h.stderr.String())
	}
	return h, nil
}

type procHandle struct {
	cmd            *exec.Cmd
	stdout, stderr bytes.Buffer
}

func TestProcess_SignalCancelsRunAndExits130(t *testing.T) {
	for _, sig := range []os.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			fc := newFake(t, stuckRunning)
			h, err := startPollingBinary(t, fc)
			if err != nil {
				t.Fatal(err)
			}
			if err := h.cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			code := exitCode(t, h.cmd.Wait())
			out := decodeSingleJSON(t, h.stdout.String())
			checkResultConsistency(t, code, out, h.stderr.String())
			if code != exitInterrupted || out.Result != ResultInterrupted || out.DeadlineExceeded {
				t.Fatalf("exit %d %+v\nstderr:\n%s", code, out, h.stderr.String())
			}
			if out.Cancel == nil || out.Cancel.Reason != "interrupt" || out.Cancel.Status != "cancel_requested" ||
				!out.Cancel.TerminalStateObserved || out.State != "CANCELLED" {
				t.Fatalf("cancellation not reported: %+v %+v", out, out.Cancel)
			}
			if fc.count("cancel") != 1 {
				t.Fatalf("cancel called %d times", fc.count("cancel"))
			}
		})
	}
}

func TestProcess_SecondSignalExitsImmediately(t *testing.T) {
	release := make(chan struct{})
	cancelling := make(chan struct{})
	var once sync.Once
	fc := newFake(t, stuckRunning)
	t.Cleanup(func() { close(release) })
	fc.on("cancel", func(w http.ResponseWriter, r *http.Request, n int) bool {
		once.Do(func() { close(cancelling) })
		blockUntilDone(r, release) // cleanup is stuck for up to the 5 s cancel bound
		return true
	})
	h, err := startPollingBinary(t, fc)
	if err != nil {
		t.Fatal(err)
	}
	h.cmd.Process.Signal(syscall.SIGINT)
	select {
	case <-cancelling:
	case <-time.After(20 * time.Second):
		t.Fatal("CLI never requested cancellation")
	}
	second := time.Now()
	h.cmd.Process.Signal(syscall.SIGINT)
	code := exitCode(t, h.cmd.Wait())
	if code != exitInterrupted {
		t.Fatalf("exit %d, want %d", code, exitInterrupted)
	}
	if d := time.Since(second); d > 3*time.Second {
		t.Fatalf("second signal did not exit immediately (%s)", d)
	}
	if h.stdout.Len() != 0 {
		t.Fatalf("a forced exit writes no result JSON, got %q", h.stdout.String())
	}
}

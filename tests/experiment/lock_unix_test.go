//go:build unix

package main

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestAcquireLock_ExclusiveUntilReleased(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.lock")
	release, err := acquireLock(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := acquireLock(p); err == nil || !strings.Contains(err.Error(), "held by another harness process") {
		t.Fatalf("second lock must fail while held, got %v", err)
	}
	release()
	r2, err := acquireLock(p)
	if err != nil {
		t.Fatalf("lock must be free after release: %v", err)
	}
	r2()
}

// A lock file left on disk by an earlier process is not a lock: only a live holder blocks.
func TestAcquireLock_LeftoverFileDoesNotBlock(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.lock")
	os.WriteFile(p, []byte("pid=99999 started=2026-01-01T00:00:00Z\n"), 0o644)
	release, err := acquireLock(p)
	if err != nil {
		t.Fatalf("a leftover lock file must not block: %v", err)
	}
	release()
}

// The regression for the stale-lock finding: a holder killed with SIGKILL releases the
// lock without any manual cleanup.
func TestAcquireLock_ReleasedWhenHolderIsKilled(t *testing.T) {
	if os.Getenv("HARNESS_LOCK_HELPER") != "" {
		if _, err := acquireLock(os.Getenv("HARNESS_LOCK_HELPER")); err != nil {
			os.Exit(3)
		}
		os.Stdout.WriteString("locked\n")
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	p := filepath.Join(t.TempDir(), "x.lock")
	cmd := exec.Command(os.Args[0], "-test.run=^TestAcquireLock_ReleasedWhenHolderIsKilled$")
	cmd.Env = append(os.Environ(), "HARNESS_LOCK_HELPER="+p)
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if line, _ := bufio.NewReader(out).ReadString('\n'); strings.TrimSpace(line) != "locked" {
		t.Fatalf("helper did not take the lock: %q", line)
	}
	if _, err := acquireLock(p); err == nil {
		t.Fatal("lock must be held by the helper process")
	}
	cmd.Process.Signal(syscall.SIGKILL)
	cmd.Wait()
	release, err := acquireLock(p)
	if err != nil {
		t.Fatalf("lock must be released by the kernel when its holder is killed: %v", err)
	}
	release()
}

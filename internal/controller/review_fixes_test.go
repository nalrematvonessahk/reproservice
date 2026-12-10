package controller

import (
	"context"
	"testing"
	"time"

	"reproservice/internal/schema"
)

// FR09: a cancel that arrives immediately after StartRun (i.e. right after the 202)
// must find the run's cancel function -- registration is synchronous, not racing the
// goroutine start.
func TestStartRun_CancelImmediatelyIsNotLost(t *testing.T) {
	w := newWorld()
	w.checkout = func(ctx context.Context, _ string, _ []string) error {
		<-ctx.Done()
		return ctx.Err()
	}
	run := w.addRun("r-early", schema.StateValidating, []string{"f1"})
	o := w.orch()
	if !o.TryAcquire() {
		t.Fatal("stand should be free")
	}
	o.StartRun(run, scenario(10, 60, iv("f1")))
	if !o.Cancel("r-early") { // no sleep: must be registered before StartRun returned
		t.Fatal("Cancel right after StartRun reported not_running; the cancel was lost")
	}
	deadline := time.Now().Add(5 * time.Second)
	for !o.TryAcquire() {
		if time.Now().After(deadline) {
			t.Fatal("stand was never released after cancel")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st := w.state("r-early"); st != schema.StateCancelled {
		t.Fatalf("state=%s, want CANCELLED", st)
	}
}

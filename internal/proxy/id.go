package proxy

import (
	"fmt"
	"sync"
	"time"
)

var idCounter struct {
	sync.Mutex
	n int64
}

// newID produces a locally-unique, time-ordered event id. It is intentionally not a
// random trace id -- ADR-002 requires the replay key to be the Selector, not an id.
func newID() string {
	idCounter.Lock()
	idCounter.n++
	n := idCounter.n
	idCounter.Unlock()
	return fmt.Sprintf("ev-%d-%d", time.Now().UnixNano(), n)
}

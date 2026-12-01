//go:build !unix

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"time"
)

// acquireLock (non-Unix fallback): an exclusively created file. Unlike flock it survives a
// killed process; remove it by hand once no harness process is running.
func acquireLock(path string) (release func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			b, _ := os.ReadFile(path)
			return nil, fmt.Errorf("%s exists (%s); if no harness process is running, remove it", path, bytes.TrimSpace(b))
		}
		return nil, err
	}
	fmt.Fprintf(f, "pid=%d started=%s\n", os.Getpid(), time.Now().UTC().Format(time.RFC3339))
	f.Sync()
	f.Close()
	return func() { os.Remove(path) }, nil
}

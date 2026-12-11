// Package logging configures structured logging (log/slog) the same way for every
// ReproService binary: JSON records on stderr, a level from LOG_LEVEL, and a
// "component" attribute on every record. Request headers and bodies are never passed
// to a logger anywhere in the platform (NFR02); this package does not filter them.
package logging

import (
	"fmt"
	"io"
	"log/slog"
	"strings"
)

// ParseLevel accepts debug, info, warn or error (case-insensitive); "" means info.
func ParseLevel(s string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	}
	return 0, fmt.Errorf("LOG_LEVEL must be debug, info, warn or error, not %q", s)
}

// New returns a JSON logger for component writing to w, and installs it as the
// process default so that the standard library's log package (used by net/http for
// its own errors) goes through it too.
func New(w io.Writer, component string, level slog.Level) *slog.Logger {
	l := slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level})).With("component", component)
	slog.SetDefault(l)
	return l
}

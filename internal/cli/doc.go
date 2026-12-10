// Package cli implements reprocli (FR14): it imports a scenario, starts a run through
// the controller's REST API, waits for the verdict and maps it to a process exit code.
// The binary is a thin wrapper in cmd/reprocli; the exit-code contract is in README.md.
package cli

// Command reprocli runs one ReproService scenario through the controller API and exits
// with a code that distinguishes PASS, invariant violation and infrastructure errors
// (FR14, docs/06-requirements.md). See internal/cli/README.md for the full contract.
//
//	go build -o reprocli ./cmd/reprocli
//	./reprocli run -scenario config/scenario.example.json -base-url http://127.0.0.1:7000
//
// Exit codes are only preserved by the compiled binary: `go run` reports every
// non-zero exit status as 1.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"reproservice/internal/cli"
)

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	sigs := make(chan os.Signal, 2)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	go func() {
		s := <-sigs
		fmt.Fprintf(os.Stderr, "reprocli: received %s: cancelling the run (send again to exit immediately)\n", s)
		cancel()
		s = <-sigs
		fmt.Fprintf(os.Stderr, "reprocli: received %s again: exiting without waiting for cleanup\n", s)
		os.Exit(cli.ExitInterrupted)
	}()
	os.Exit(cli.Run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

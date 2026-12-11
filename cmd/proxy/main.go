// Command proxy runs the ReproService fault-injection proxy (internal/proxy): the HTTP
// data plane between the services under test and the gRPC control plane the controller
// drives. Configuration comes from the environment; see internal/proxy.Config.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"reproservice/internal/platform/logging"
	"reproservice/internal/proxy"
)

func main() {
	level, err := logging.ParseLevel(os.Getenv("LOG_LEVEL"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "proxy:", err)
		os.Exit(1)
	}
	log := logging.New(os.Stderr, "proxy", level)
	cfg, err := proxy.LoadConfig(os.Getenv)
	if err != nil {
		log.Error("invalid configuration", "err", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := proxy.Run(ctx, cfg, log); err != nil {
		log.Error("proxy stopped", "err", err)
		os.Exit(1)
	}
}

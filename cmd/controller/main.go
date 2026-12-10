// Command controller runs the ReproService controller (internal/controller): the REST
// API for the UI and reprocli, the run lifecycle, and the internal event ingestion.
// Configuration comes from the environment; see internal/controller.Config.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"reproservice/internal/controller"
	"reproservice/internal/platform/logging"
)

func main() {
	level, err := logging.ParseLevel(os.Getenv("LOG_LEVEL"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "controller:", err)
		os.Exit(1)
	}
	log := logging.New(os.Stderr, "controller", level)
	cfg, err := controller.LoadConfig(os.Getenv)
	if err != nil {
		log.Error("invalid configuration", "err", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := controller.Run(ctx, cfg, log); err != nil {
		log.Error("controller stopped", "err", err)
		os.Exit(1)
	}
}

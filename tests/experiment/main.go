// Command experiment is the DEMO-50 experiment harness: it runs reduction trials against
// the live Docker Compose stand through the controller's public API and records every
// attempt append-only. See tests/experiment/README.md.
//
//	go run ./tests/experiment run    -config tests/experiment/configs/debug-smoke.json
//	go run ./tests/experiment verify -dir tests/experiment/out/debug/debug-smoke
//	go run ./tests/experiment summary -dir <replay-only campaign directory>
//	go run ./tests/experiment csv    -dir tests/experiment/out/debug/debug-smoke
//	go run ./tests/experiment revision   # value for SOURCE_REVISION when building the stand
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// Exit codes.
const (
	exitOK        = 0
	exitUsage     = 1 // bad arguments or config
	exitPreflight = 2 // stand/environment not acceptable before anything ran
	exitAborted   = 3 // environment changed mid-campaign, or interrupted
	exitIntegrity = 4 // verify found problems
)

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: experiment run|verify|summary|csv|revision [flags]")
		return exitUsage
	}
	switch args[0] {
	case "run":
		return cmdRun(args[1:])
	case "verify":
		return cmdVerify(args[1:])
	case "csv":
		return cmdCSV(args[1:])
	case "summary":
		return cmdSummary(args[1:])
	case "revision":
		return cmdRevision(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q (run, verify, summary, csv, revision)\n", args[0])
		return exitUsage
	}
}

func cmdRun(args []string) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	cfgPath := fs.String("config", "", "campaign config JSON (required)")
	baseURL := fs.String("base-url", "", "override the controller base URL from the config (e.g. http://127.0.0.1:7100)")
	retryInfra := fs.Bool("retry-infra", false, "re-run trials whose latest attempt ended in INFRA_ERROR (old attempts are kept)")
	maxTrials := fs.Int("max-trials", 0, "stop after this many trial attempts in this session (0 = all pending)")
	dryRun := fs.Bool("dry-run", false, "validate config, scenarios and stand, print the plan; create nothing and run nothing")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if *cfgPath == "" {
		fmt.Fprintln(os.Stderr, "run: -config is required")
		return exitUsage
	}
	cfg, err := LoadConfig(*cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return exitUsage
	}
	if *baseURL != "" {
		cfg.BaseURL = *baseURL
	}
	if *maxTrials < 0 {
		fmt.Fprintln(os.Stderr, "run: -max-trials must be >= 0")
		return exitUsage
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		stop() // the first signal stops gracefully; a second one terminates immediately
	}()

	h := &Harness{cfg: cfg, env: shellEnv{timeout: 60 * time.Second}, client: NewClient(cfg.BaseURL),
		out: os.Stdout, retryInfra: *retryInfra, maxTrials: *maxTrials}
	if *dryRun {
		return dryRunReport(ctx, h)
	}
	defer h.Close()
	if err := h.Prepare(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "prepare:", err)
		if errors.Is(err, errPreflight) {
			return exitPreflight
		}
		return exitUsage
	}
	fmt.Printf("campaign %s (%s): %d planned trials, commit %s, stand %s, seed %s\n",
		cfg.Campaign, h.dir, len(h.plan), short(h.fp.Commit), short(h.fp.StandDigest), short(h.fp.SeedSHA256))
	s, err := h.Run(ctx)
	fmt.Printf("session: executed %d (completed %d, infra_error %d, interrupted %d), skipped %d already done\n",
		s.Executed, s.Completed, s.InfraError, s.Interrupted, s.Skipped)
	if err != nil {
		fmt.Fprintln(os.Stderr, "run:", err)
		return exitAborted
	}
	return exitOK
}

func dryRunReport(ctx context.Context, h *Harness) int {
	if err := h.inspect(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if errors.Is(err, errPreflight) {
			return exitPreflight
		}
		return exitUsage
	}
	for _, sc := range h.scenarios {
		fmt.Printf("scenario %s (%s): %d interventions, seed hash %s\n", sc.Parsed.ID, sc.Path, len(sc.Parsed.Interventions), h.seedStatus[sc.Parsed.ID])
	}
	fp := h.fp
	fmt.Printf("stand OK: commit %s dirty=%v stand %s seed %s\nimage provenance: %s\n", short(fp.Commit), fp.Dirty, short(fp.StandDigest), short(fp.SeedSHA256), fp.Provenance)
	for _, e := range h.plan {
		fmt.Printf("  %3d %s\n", e.Seq, e.TrialID)
	}
	fmt.Println("dry run: nothing was created or executed")
	return exitOK
}

func cmdVerify(args []string) int {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	dir := fs.String("dir", "", "campaign directory (required)")
	if err := fs.Parse(args); err != nil || *dir == "" {
		fmt.Fprintln(os.Stderr, "verify: -dir is required")
		return exitUsage
	}
	r, err := Verify(*dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "verify:", err)
		return exitIntegrity
	}
	fmt.Printf("planned %d: completed %d, infra_error %d, interrupted %d, not started %d; attempts %d\n",
		r.Planned, r.Completed, r.InfraError, r.Interrupted, r.NotStarted, r.Attempts)
	for _, u := range r.Unfinished {
		fmt.Println("unfinished:", u)
	}
	for _, p := range r.Problems {
		fmt.Println("PROBLEM:", p)
	}
	if len(r.Problems) > 0 {
		return exitIntegrity
	}
	fmt.Println("integrity OK")
	return exitOK
}

// cmdSummary prints the NFR03 result of a replay-only campaign as JSON.
func cmdSummary(args []string) int {
	fs := flag.NewFlagSet("summary", flag.ContinueOnError)
	dir := fs.String("dir", "", "campaign directory (required)")
	if err := fs.Parse(args); err != nil || *dir == "" {
		fmt.Fprintln(os.Stderr, "summary: -dir is required")
		return exitUsage
	}
	s, err := Summarize(*dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "summary:", err)
		return exitUsage
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(s); err != nil {
		fmt.Fprintln(os.Stderr, "summary:", err)
		return exitUsage
	}
	return exitOK
}

func cmdCSV(args []string) int {
	fs := flag.NewFlagSet("csv", flag.ContinueOnError)
	dir := fs.String("dir", "", "campaign directory (required)")
	if err := fs.Parse(args); err != nil || *dir == "" {
		fmt.Fprintln(os.Stderr, "csv: -dir is required")
		return exitUsage
	}
	path, n, err := WriteCSV(*dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "csv:", err)
		return exitUsage
	}
	fmt.Printf("wrote %d rows to %s\n", n, path)
	return exitOK
}

// cmdRevision prints the source revision to build the stand with:
//
//	SOURCE_REVISION=$(go run ./tests/experiment revision) docker compose ... up -d --build
//
// It is the HEAD commit, with "-dirty" appended when the tree has changes, so images built
// from uncommitted code can never pass as built from the commit.
func cmdRevision(args []string) int {
	fs := flag.NewFlagSet("revision", flag.ContinueOnError)
	outDir := fs.String("out-dir", defaultOutDir, "harness output directory (ignored by the dirty check)")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	rev, err := sourceRevision(shellEnv{timeout: 30 * time.Second}, *outDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "revision:", err)
		return exitUsage
	}
	fmt.Println(rev)
	return exitOK
}

func short(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

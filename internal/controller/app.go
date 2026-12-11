package controller

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"reproservice/internal/controller/store"
	controlv1 "reproservice/internal/gen/reproservice/control/v1"
	"reproservice/internal/oracle"
	"reproservice/internal/platform/grpcx"
	"reproservice/internal/platform/lifecycle"
	"reproservice/internal/platform/metrics"
	"reproservice/internal/runner"
)

// Run wires the controller from cfg, recovers what a previous process left behind,
// and serves the REST API and the event ingestion until ctx ends.
func Run(ctx context.Context, cfg Config, log *slog.Logger) error {
	metaPool, err := pgxpool.New(ctx, cfg.MetadataDSN)
	if err != nil {
		return fmt.Errorf("connect metadata db: %w", err)
	}
	defer metaPool.Close()
	testAppPool, err := pgxpool.New(ctx, cfg.TestAppDSN)
	if err != nil {
		return fmt.Errorf("connect testapp db: %w", err)
	}
	defer testAppPool.Close()

	// The tables the platform owns (RESET_PROFILE); unset means the demo profile.
	profile, err := runner.LoadProfile(cfg.ResetProfile)
	if err != nil {
		return err
	}
	rn, err := runner.New(testAppPool, cfg.SeedPath, cfg.HealthURLs, runner.WithProfile(profile))
	if err != nil {
		return fmt.Errorf("init runner: %w", err)
	}
	// The operator's invariant catalog; checks it cannot trust are worse than none.
	catalog, err := oracle.LoadCatalog(cfg.OracleCatalog)
	if err != nil {
		return err
	}
	or := oracle.New(testAppPool, catalog)
	st := store.New(metaPool)
	if err := retry(ctx, log, "metadata schema", func() error { return st.EnsureSchema(ctx) }); err != nil {
		return fmt.Errorf("ensure metadata schema: %w", err)
	}
	// DEMO-74: install/refresh the run fence on the test-app database (idempotent) and
	// close it: whatever run a previous controller left admitted can no longer write.
	if err := retry(ctx, log, "test-app run fence", func() error {
		actx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		if err := rn.EnsureFence(actx); err != nil {
			return err
		}
		return rn.SealAll(actx)
	}); err != nil {
		return fmt.Errorf("install run fence: %w", err)
	}
	// Runs and reductions a previous controller left unfinished have no reliable
	// outcome; say so instead of leaving them RUNNING forever.
	nRuns, nReds, err := st.MarkInterrupted(ctx, "controller restarted while the run was in progress; its outcome is unknown")
	if err != nil {
		return fmt.Errorf("mark interrupted runs: %w", err)
	}
	if nRuns+nReds > 0 {
		log.Warn("marked unfinished work after restart", "runs_infra_error", nRuns, "reductions_interrupted", nReds)
	}

	proxyConn, err := grpcx.Dial(cfg.ProxyControlAddr)
	if err != nil {
		return fmt.Errorf("proxy control client: %w", err)
	}
	defer proxyConn.Close()
	px := NewProxyClient(controlv1.NewProxyControlServiceClient(proxyConn))

	workload, err := LoadWorkload(cfg.WorkloadProfile, DefaultWorkload(cfg.OrdersURL))
	if err != nil {
		return err
	}
	orch := NewOrchestrator(st, rn, or, px, NewWorkloadClient(workload))
	orch.log = log
	stand, err := standFromEnv(rn.SeedHash(), os.Getenv)
	if err != nil {
		return err
	}
	if len(stand.ImageDigests) == 0 {
		log.Warn("image digests unknown: started without STAND_IMAGE_DIGESTS; FR07 digest check disabled")
	}
	api := NewAPI(st, orch, stand, catalog, px)
	reg := metrics.NewRegistry()
	api.metrics = newAPIMetrics(reg)
	registerStoreGauges(reg, st)

	mux := http.NewServeMux()
	mux.Handle("/", api.Routes())
	// Operations (ops.go): liveness, readiness and metrics, outside the versioned API.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	mux.Handle("GET /readyz", readiness(map[string]func(context.Context) error{
		"metadata_db": st.Ping,
		"testapp_db":  testAppPool.Ping,
		"proxy": func(ctx context.Context) error {
			_, err := px.DescribeRoutes(ctx)
			return err
		},
	}))
	mux.Handle("GET /metrics", reg.Handler())
	rest := &http.Server{
		Handler:           withLocalCORS(mux),
		ReadHeaderTimeout: 10 * time.Second,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	gs := grpcx.NewServer(log)
	controlv1.RegisterEventIngestServiceServer(gs, NewIngestServer(st))

	restLis, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("listen REST API: %w", err)
	}
	evLis, err := net.Listen("tcp", cfg.EventsAddr)
	if err != nil {
		restLis.Close()
		return fmt.Errorf("listen event ingestion: %w", err)
	}
	log.Info("controller starting", "rest_addr", cfg.ListenAddr, "events_addr", cfg.EventsAddr,
		"proxy_control_addr", cfg.ProxyControlAddr, "seed_hash", rn.SeedHash())
	return lifecycle.Run(ctx, log,
		lifecycle.HTTP("rest", rest, restLis),
		lifecycle.GRPC("events", gs, evLis))
}

// withLocalCORS allows the web UI's dev server (a different localhost port) to call
// this API from the browser. It only ever reflects localhost/127.0.0.1 origins --
// NFR01 restricts this API to the engineer's own machine, not the public internet.
func withLocalCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if strings.HasPrefix(origin, "http://localhost:") || strings.HasPrefix(origin, "http://127.0.0.1:") {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Methods", "GET,POST,DELETE,OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(204)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// retry runs fn until it succeeds, up to 30 times a second apart (a database that is
// still starting up; the compose healthcheck can pass on the Unix socket before TCP
// accepts connections).
func retry(ctx context.Context, log *slog.Logger, what string, fn func() error) error {
	var err error
	for attempt := 1; attempt <= 30; attempt++ {
		if err = fn(); err == nil {
			return nil
		}
		log.Warn("dependency not ready", "what", what, "attempt", attempt, "max_attempts", 30, "err", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return err
}

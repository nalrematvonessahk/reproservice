package proxy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	controlv1 "reproservice/internal/gen/reproservice/control/v1"
	"reproservice/internal/httpx"
	"reproservice/internal/platform/grpcx"
	"reproservice/internal/platform/metrics"
	"reproservice/internal/platform/lifecycle"
)

// Config is the proxy's configuration, read from the environment by LoadConfig.
type Config struct {
	ListenAddr  string // LISTEN_ADDR, data plane (HTTP); default ":9000"
	ControlAddr string // CONTROL_ADDR, ProxyControlService (gRPC); default ":9001"
	// EventsAddr is the controller's EventIngestService (CONTROLLER_EVENTS_ADDR, e.g.
	// "controller:7001"). Empty means events are discarded (proxy used alone).
	EventsAddr      string
	Routes          map[string]*url.URL // ROUTES_FILE or ROUTES, see routes.go
	GRPCRoutes      []grpcRoute         // GRPC_ROUTES, see grpc.go (FR15)
	DependencyHold  time.Duration       // DEPENDENCY_HOLD_MS; default 2000 ms (FR13)
	UpstreamTimeout time.Duration       // UPSTREAM_TIMEOUT_MS; default 10000 ms
}

// LoadConfig reads and validates the configuration; any invalid value is an error
// that names the variable.
func LoadConfig(getenv func(string) string) (Config, error) {
	routes, err := loadRoutes(getenv)
	grpcSpec := strings.TrimSpace(getenv("GRPC_ROUTES"))
	if errors.Is(err, errNoRoutes) && grpcSpec != "" {
		routes, err = map[string]*url.URL{}, nil // a gRPC-only stand
	}
	if err != nil {
		return Config{}, err
	}
	grpcRoutes, err := parseGRPCRoutes(grpcSpec, routes)
	if err != nil {
		return Config{}, err
	}
	hold, err := millis(getenv, "DEPENDENCY_HOLD_MS", 2000, true)
	if err != nil {
		return Config{}, err
	}
	upstream, err := millis(getenv, "UPSTREAM_TIMEOUT_MS", int(defaultUpstreamTimeout.Milliseconds()), false)
	if err != nil {
		return Config{}, err
	}
	cfg := Config{
		ListenAddr:      orDefault(getenv("LISTEN_ADDR"), ":9000"),
		ControlAddr:     orDefault(getenv("CONTROL_ADDR"), ":9001"),
		EventsAddr:      getenv("CONTROLLER_EVENTS_ADDR"),
		Routes:          routes,
		GRPCRoutes:      grpcRoutes,
		DependencyHold:  hold,
		UpstreamTimeout: upstream,
	}
	for _, g := range cfg.GRPCRoutes {
		if g.Listen == cfg.ListenAddr || g.Listen == cfg.ControlAddr {
			return Config{}, fmt.Errorf("GRPC_ROUTES: %s listens on %s, which LISTEN_ADDR or CONTROL_ADDR already uses", g.Target, g.Listen)
		}
	}
	return cfg, nil
}

func millis(getenv func(string) string, key string, def int, zeroOK bool) (time.Duration, error) {
	raw := getenv(key)
	if raw == "" {
		return time.Duration(def) * time.Millisecond, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 || (n == 0 && !zeroOK) {
		kind := "a positive integer"
		if zeroOK {
			kind = "a non-negative integer"
		}
		return 0, fmt.Errorf("%s must be %s (milliseconds), got %q", key, kind, raw)
	}
	return time.Duration(n) * time.Millisecond, nil
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// Run serves the data plane and the control plane until ctx ends, then stops both
// gracefully (internal/platform/lifecycle).
func Run(ctx context.Context, cfg Config, log *slog.Logger) error {
	var sink EventSink = discardSink{}
	if cfg.EventsAddr != "" {
		conn, err := grpcx.Dial(cfg.EventsAddr)
		if err != nil {
			return fmt.Errorf("controller events client: %w", err)
		}
		defer conn.Close()
		sink = &grpcSink{client: controlv1.NewEventIngestServiceClient(conn), log: log}
	} else {
		log.Warn("CONTROLLER_EVENTS_ADDR not set: journal events are discarded")
	}

	run := &activeRun{}
	grpcRoutes := make(map[string]*url.URL, len(cfg.GRPCRoutes))
	for _, g := range cfg.GRPCRoutes {
		grpcRoutes[g.Target] = g.Upstream
	}
	s := &server{
		routes:          cfg.Routes,
		grpcRoutes:      grpcRoutes,
		run:             run,
		sink:            sink,
		log:             log,
		startedAt:       time.Now(),
		holdTimeout:     cfg.DependencyHold,
		upstreamTimeout: cfg.UpstreamTimeout,
	}
	reg := metrics.NewRegistry()
	s.metrics = newProxyMetrics(reg)
	mux := http.NewServeMux()
	// Inside the stand network only, like the data plane itself.
	mux.Handle("GET /metrics", reg.Handler())
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, 200, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/", s.handleProxy)
	data := &http.Server{
		Handler: mux,
		// Bound how long a caller can hold a request slot while sending it: a run
		// request counts as in flight from admission, and a client that never finishes
		// its body would otherwise keep recovery waiting forever. No write timeout: a
		// legitimate delay fault holds the response for delay_ms.
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	gs := grpcx.NewServer(log)
	controlv1.RegisterProxyControlServiceServer(gs, &controlServer{run: run, httpTargets: cfg.Routes, grpcTargets: grpcRoutes})

	dataLis, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("listen data plane: %w", err)
	}
	ctlLis, err := net.Listen("tcp", cfg.ControlAddr)
	if err != nil {
		dataLis.Close()
		return fmt.Errorf("listen control plane: %w", err)
	}
	servers := []lifecycle.Server{lifecycle.HTTP("data", data, dataLis), lifecycle.GRPC("control", gs, ctlLis)}
	grpcNames := make([]string, 0, len(cfg.GRPCRoutes))
	for _, g := range cfg.GRPCRoutes {
		lis, err := net.Listen("tcp", g.Listen)
		if err != nil {
			dataLis.Close()
			ctlLis.Close()
			return fmt.Errorf("listen gRPC route %s: %w", g.Target, err)
		}
		servers = append(servers, lifecycle.HTTP("grpc-"+g.Target, s.grpcServer(g.Target, log), lis))
		grpcNames = append(grpcNames, g.Target+"@"+g.Listen)
	}
	log.Info("proxy starting", "data_addr", cfg.ListenAddr, "control_addr", cfg.ControlAddr,
		"routes", routesKeys(cfg.Routes), "grpc_routes", grpcNames, "events_addr", cfg.EventsAddr)
	return lifecycle.Run(ctx, log, servers...)
}

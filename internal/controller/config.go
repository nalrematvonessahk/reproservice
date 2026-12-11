package controller

import (
	"fmt"
	"strings"
)

// Config is the controller's configuration, read from the environment by LoadConfig.
// Profiles and catalogs named here are files; they are loaded and validated in Run,
// and an invalid one stops the controller.
type Config struct {
	MetadataDSN string // METADATA_DATABASE_URL (required)
	TestAppDSN  string // TESTAPP_DATABASE_URL (required)
	// ListenAddr is the public REST API (LISTEN_ADDR, default ":7000"). NFR01 is
	// enforced by the compose port publish on 127.0.0.1, see doc.go.
	ListenAddr string
	// EventsAddr is the internal EventIngestService (EVENTS_ADDR, default ":7001"),
	// never published to the host.
	EventsAddr       string
	ProxyControlAddr string   // PROXY_CONTROL_ADDR, the proxy's ProxyControlService (default "localhost:9001")
	HealthURLs       []string // HEALTH_URLS, comma-separated
	SeedPath         string   // SEED_SQL_PATH (default "deploy/sql/seed.sql")
	ResetProfile     string   // RESET_PROFILE file; empty = demo profile
	OracleCatalog    string   // ORACLE_CATALOG file; empty = demo catalog
	WorkloadProfile  string   // WORKLOAD_PROFILE file; empty = demo checkout on OrdersURL
	OrdersURL        string   // ORDERS_URL (default "http://localhost:8081")
}

// LoadConfig reads and validates the configuration.
func LoadConfig(getenv func(string) string) (Config, error) {
	cfg := Config{
		MetadataDSN:      getenv("METADATA_DATABASE_URL"),
		TestAppDSN:       getenv("TESTAPP_DATABASE_URL"),
		ListenAddr:       orDefault(getenv("LISTEN_ADDR"), ":7000"),
		EventsAddr:       orDefault(getenv("EVENTS_ADDR"), ":7001"),
		ProxyControlAddr: orDefault(getenv("PROXY_CONTROL_ADDR"), "localhost:9001"),
		HealthURLs: splitNonEmpty(orDefault(getenv("HEALTH_URLS"),
			"http://localhost:8081/healthz,http://localhost:8082/healthz,http://localhost:8083/healthz,http://localhost:9000/healthz")),
		SeedPath:        orDefault(getenv("SEED_SQL_PATH"), "deploy/sql/seed.sql"),
		ResetProfile:    getenv("RESET_PROFILE"),
		OracleCatalog:   getenv("ORACLE_CATALOG"),
		WorkloadProfile: getenv("WORKLOAD_PROFILE"),
		OrdersURL:       orDefault(getenv("ORDERS_URL"), "http://localhost:8081"),
	}
	var missing []string
	if cfg.MetadataDSN == "" {
		missing = append(missing, "METADATA_DATABASE_URL")
	}
	if cfg.TestAppDSN == "" {
		missing = append(missing, "TESTAPP_DATABASE_URL")
	}
	if len(missing) > 0 {
		return Config{}, fmt.Errorf("required environment variables not set: %s", strings.Join(missing, ", "))
	}
	if cfg.ListenAddr == cfg.EventsAddr {
		return Config{}, fmt.Errorf("LISTEN_ADDR and EVENTS_ADDR must differ: the event port must stay unpublished (NFR01)")
	}
	return cfg, nil
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func splitNonEmpty(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

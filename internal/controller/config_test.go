package controller

import (
	"reflect"
	"strings"
	"testing"
)

func envOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoadConfig_DefaultsAndRequired(t *testing.T) {
	cfg, err := LoadConfig(envOf(map[string]string{"METADATA_DATABASE_URL": "m", "TESTAPP_DATABASE_URL": "t"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenAddr != ":7000" || cfg.EventsAddr != ":7001" || cfg.ProxyControlAddr != "localhost:9001" || len(cfg.HealthURLs) != 4 {
		t.Fatalf("defaults %+v", cfg)
	}
	_, err = LoadConfig(envOf(nil))
	if err == nil || !strings.Contains(err.Error(), "METADATA_DATABASE_URL") || !strings.Contains(err.Error(), "TESTAPP_DATABASE_URL") {
		t.Fatalf("missing DSNs: %v", err)
	}
}

// NFR01: the event ingestion must never share the published REST port.
func TestLoadConfig_EventPortMustDifferFromREST(t *testing.T) {
	_, err := LoadConfig(envOf(map[string]string{"METADATA_DATABASE_URL": "m", "TESTAPP_DATABASE_URL": "t",
		"LISTEN_ADDR": ":7000", "EVENTS_ADDR": ":7000"}))
	if err == nil {
		t.Fatal("event ingestion on the REST port was accepted")
	}
}

func TestSplitNonEmpty(t *testing.T) {
	if got := splitNonEmpty(" a, ,b,"); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("got %v", got)
	}
}

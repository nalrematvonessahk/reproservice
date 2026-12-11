//go:build integration

package integration

import (
	"encoding/json"
	"os/exec"
	"testing"
)

// composeNetworkName resolves a compose network's real docker name (project prefix
// included) from `docker compose config`.
func composeNetworkName(t *testing.T, key string) string {
	t.Helper()
	out, err := exec.Command("docker", "compose", "-f", "../../deploy/docker-compose.yml", "config", "--format", "json").Output()
	if err != nil {
		t.Skipf("docker compose config not available: %v", err)
	}
	var cfg struct {
		Networks map[string]struct {
			Name string `json:"name"`
		} `json:"networks"`
	}
	if err := json.Unmarshal(out, &cfg); err != nil {
		t.Fatalf("parse compose config: %v", err)
	}
	n, ok := cfg.Networks[key]
	if !ok || n.Name == "" {
		t.Fatalf("compose network %q not found in config", key)
	}
	return n.Name
}

func canReachInternet(network string) bool {
	err := exec.Command("docker", "run", "--rm", "--network", network, "busybox:1.36",
		"wget", "-q", "-T", "3", "-O", "/dev/null", "http://1.1.1.1").Run()
	return err == nil
}

// TestIsolation_TestNetworkHasNoExternalRoute covers NFR01 ("the test network is separated"):
// a container on the stand's network cannot reach the outside world.
func TestIsolation_TestNetworkHasNoExternalRoute(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker CLI not available")
	}
	// Control: the host itself has internet, otherwise the check below proves nothing.
	if !canReachInternet("bridge") {
		t.Skip("host has no internet access; isolation cannot be told apart from being offline")
	}
	net := composeNetworkName(t, "repro-net")
	if canReachInternet(net) {
		t.Fatalf("a container on %s reached http://1.1.1.1; the test network must be internal (NFR01)", net)
	}
}

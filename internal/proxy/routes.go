package proxy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
)

// Routes map a target -- the first path segment of a request to the proxy, and the
// selector's target -- to the upstream base URL the request is forwarded to. They
// describe the system under test, so they come from the stand's configuration only:
//
//   - ROUTES_FILE: a JSON route profile, {"routes":[{"target":"payments",
//     "upstream":"http://payments:8082"}, ...]};
//   - ROUTES: the same as a compact list, "payments=http://payments:8082,...".
//
// Exactly one of them must be set. There is no built-in default: a proxy that is
// not told which services it stands in front of refuses to start instead of
// guessing the demo services.

type routeEntry struct {
	Target   string `json:"target"`
	Upstream string `json:"upstream"`
}

type routeFile struct {
	Routes []routeEntry `json:"routes"`
}

// errNoRoutes: neither ROUTES_FILE nor ROUTES is set. A stand with only gRPC routes
// (GRPC_ROUTES, FR15) needs no HTTP routes; see LoadConfig.
var errNoRoutes = errors.New("no routes configured: set ROUTES_FILE (JSON route profile) or ROUTES (target=url,...)")

var (
	targetPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)
	reservedTarget = map[string]bool{"admin": true, "healthz": true, "metrics": true}
)

// loadRoutes reads the routes from the environment (see above).
func loadRoutes(getenv func(string) string) (map[string]*url.URL, error) {
	file, list := strings.TrimSpace(getenv("ROUTES_FILE")), strings.TrimSpace(getenv("ROUTES"))
	switch {
	case file != "" && list != "":
		return nil, fmt.Errorf("both ROUTES_FILE and ROUTES are set; configure the routes in one place")
	case file != "":
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("read route profile: %w", err)
		}
		routes, err := parseRouteFile(b)
		if err != nil {
			return nil, fmt.Errorf("route profile %s: %w", file, err)
		}
		return routes, nil
	case list != "":
		return parseRoutes(list)
	default:
		return nil, errNoRoutes
	}
}

// parseRouteFile validates a JSON route profile.
func parseRouteFile(b []byte) (map[string]*url.URL, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var f routeFile
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}
	return buildRoutes(f.Routes)
}

// parseRoutes validates the compact form "target=url,target=url".
func parseRoutes(spec string) (map[string]*url.URL, error) {
	var entries []routeEntry
	for _, pair := range strings.Split(spec, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		kv := strings.SplitN(pair, "=", 2)
		if len(kv) != 2 {
			return nil, fmt.Errorf("invalid route entry %q: want target=url", pair)
		}
		entries = append(entries, routeEntry{Target: strings.TrimSpace(kv[0]), Upstream: strings.TrimSpace(kv[1])})
	}
	return buildRoutes(entries)
}

func buildRoutes(entries []routeEntry) (map[string]*url.URL, error) {
	if len(entries) == 0 {
		return nil, fmt.Errorf("no routes defined")
	}
	out := make(map[string]*url.URL, len(entries))
	for i, e := range entries {
		if !targetPattern.MatchString(e.Target) {
			return nil, fmt.Errorf("routes[%d]: target %q must match %s", i, e.Target, targetPattern)
		}
		if reservedTarget[e.Target] {
			return nil, fmt.Errorf("routes[%d]: target %q is reserved for the proxy's own endpoints", i, e.Target)
		}
		if _, dup := out[e.Target]; dup {
			return nil, fmt.Errorf("routes[%d]: duplicate target %q", i, e.Target)
		}
		u, err := url.Parse(e.Upstream)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("routes[%d] (%s): upstream %q must be an absolute http(s) URL", i, e.Target, e.Upstream)
		}
		if u.RawQuery != "" || u.Fragment != "" || u.User != nil {
			return nil, fmt.Errorf("routes[%d] (%s): upstream %q must not carry a query, fragment or credentials", i, e.Target, e.Upstream)
		}
		// A base path is allowed ("http://svc:8080/api"); a trailing slash would
		// double the slash in front of the forwarded path.
		u.Path = strings.TrimRight(u.Path, "/")
		u.RawPath = ""
		out[e.Target] = u
	}
	return out, nil
}

func routesKeys(m map[string]*url.URL) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

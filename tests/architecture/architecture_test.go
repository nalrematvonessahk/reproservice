// Package architecture checks the package dependency rules of the module
// (docs/17-architecture-v2.md, ADR-006/007; docs/18-grpc-fault-injection.md). The rules
// are otherwise kept only by discipline; here a change that breaks one fails `go test`.
//
// Only production imports are checked (not _test.go files): tests may reach across
// boundaries to build fakes.
package architecture

import (
	"errors"
	"fmt"
	"go/build"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const module = "reproservice"

// graph maps a module package to its direct imports (module and external).
type graph map[string][]string

// loadGraph reads the imports of every Go package of the module from source.
func loadGraph(t *testing.T, root string) graph {
	t.Helper()
	g := graph{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		switch d.Name() {
		case ".git", "node_modules", "web", "testdata", "vendor", "evidence", "out", "docs", "diagrams":
			return filepath.SkipDir
		}
		pkg, err := build.Default.ImportDir(path, 0)
		var noGo *build.NoGoError
		if errors.As(err, &noGo) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		rel, _ := filepath.Rel(root, path)
		name := module
		if rel != "." {
			name = module + "/" + filepath.ToSlash(rel)
		}
		g[name] = pkg.Imports
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(g) < 10 {
		t.Fatalf("found only %d packages under %s; is the module root right?", len(g), root)
	}
	return g
}

// rule is one dependency rule: packages matching from must not import (directly, or
// transitively when transitive is set) anything that forbidden reports.
type rule struct {
	name       string
	why        string
	from       func(pkg string) bool
	forbidden  func(imp string) bool
	transitive bool
}

func under(prefixes ...string) func(string) bool {
	return func(p string) bool {
		for _, pre := range prefixes {
			pre = module + "/" + pre
			if p == pre || strings.HasPrefix(p, pre+"/") {
				return true
			}
		}
		return false
	}
}

func not(f func(string) bool) func(string) bool { return func(p string) bool { return !f(p) } }

func and(fs ...func(string) bool) func(string) bool {
	return func(p string) bool {
		for _, f := range fs {
			if !f(p) {
				return false
			}
		}
		return true
	}
}

func isModule(p string) bool { return p == module || strings.HasPrefix(p, module+"/") }

func isIO(p string) bool {
	for _, pre := range []string{"net", "os/exec", "database/sql", "github.com/jackc/pgx", "google.golang.org/grpc"} {
		if p == pre || strings.HasPrefix(p, pre+"/") {
			return true
		}
	}
	return false
}

var rules = []rule{
	{
		name: "proxy and controller talk only through the control-plane contract",
		why:  "ADR-007: they are separate processes; sharing code would hide a protocol change",
		from: under("internal/proxy", "cmd/proxy"), forbidden: under("internal/controller", "cmd/controller"), transitive: true,
	},
	{
		name: "controller does not depend on the proxy",
		why:  "ADR-007, the other direction",
		from: under("internal/controller", "cmd/controller"), forbidden: under("internal/proxy", "cmd/proxy"), transitive: true,
	},
	{
		name: "the reducer is dependency-free",
		why:  "it reaches the world only through its Executor interface (internal/reducer doc)",
		from: under("internal/reducer"), forbidden: func(p string) bool { return isModule(p) || isIO(p) },
	},
	{
		name: "schema is the leaf domain package",
		why:  "every component imports it; it must not import any of them",
		from: under("internal/schema"), forbidden: isModule,
	},
	{
		name: "platform code knows nothing about the domain",
		why:  "internal/platform holds logging, lifecycle and gRPC conventions for any component",
		from: under("internal/platform"),
		forbidden: under("internal/schema", "internal/control", "internal/controller", "internal/proxy",
			"internal/runner", "internal/oracle", "internal/reducer", "internal/cli", "internal/gen", "demo"),
	},
	{
		name: "the systems under test do not use platform internals",
		why:  "demo/ stands for someone else's system: it may share only the HTTP helpers and its own generated API",
		from: under("demo"), forbidden: and(isModule, not(under("internal/httpx", "internal/gen/demo"))),
	},
	{
		name: "the platform never imports a system under test",
		why:  "nothing in the product (internal/, cmd/) may be specific to a demo (DEMO-79, FR15); harnesses under tests/ drive the demos on purpose",
		from: and(under("internal", "cmd"), not(under("internal/gen/demo"))), forbidden: under("demo", "internal/gen/demo"),
	},
	{
		name:      "only the control-plane ends use the generated control API",
		why:       "ADR-007: internal/control converts between proto and domain for both ends",
		from:      and(isModule, not(under("internal/control", "internal/proxy", "internal/controller", "internal/gen/reproservice"))),
		forbidden: under("internal/gen/reproservice"),
	},
	{
		name: "the CLI is a REST client only",
		why:  "FR14: reprocli drives the public API, like any CI system would",
		from: under("internal/cli", "cmd/reprocli"), forbidden: and(isModule, not(under("internal/schema", "internal/cli"))),
	},
	{
		name:      "mains are thin",
		why:       "cmd/* parse configuration and call one component (docs/17, layout)",
		from:      under("cmd"),
		forbidden: and(isModule, not(under("internal/controller", "internal/proxy", "internal/cli", "internal/platform"))),
	},
}

// violations returns, for every rule, the imports that break it, as "pkg -> import".
func violations(g graph, rs []rule) map[string][]string {
	out := map[string][]string{}
	for _, r := range rs {
		for pkg := range g {
			if !r.from(pkg) {
				continue
			}
			deps := g[pkg]
			if r.transitive {
				deps = closure(g, pkg)
			}
			for _, imp := range deps {
				if r.forbidden(imp) {
					out[r.name] = append(out[r.name], pkg+" -> "+imp)
				}
			}
		}
		sort.Strings(out[r.name])
	}
	return out
}

// closure is every package pkg depends on, directly or through module packages.
func closure(g graph, pkg string) []string {
	seen := map[string]bool{}
	var walk func(string)
	walk = func(p string) {
		for _, imp := range g[p] {
			if seen[imp] {
				continue
			}
			seen[imp] = true
			if isModule(imp) {
				walk(imp)
			}
		}
	}
	walk(pkg)
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	return out
}

// forbiddenExists reports whether the rule's forbidden set matches any package of the
// module or any package the module imports.
func forbiddenExists(g graph, r rule) bool {
	for pkg, imps := range g {
		if r.forbidden(pkg) {
			return true
		}
		for _, imp := range imps {
			if r.forbidden(imp) {
				return true
			}
		}
	}
	return false
}

func TestArchitecture_DependencyRules(t *testing.T) {
	g := loadGraph(t, filepath.Join("..", ".."))
	v := violations(g, rules)
	for _, r := range rules {
		matched := 0
		for pkg := range g {
			if r.from(pkg) {
				matched++
			}
		}
		if matched == 0 {
			t.Errorf("rule %q applies to no package: the layout changed, update the rule", r.name)
		}
		// A forbidden set that names no existing package (a typo, a moved directory)
		// would make the rule pass forever.
		if !forbiddenExists(g, r) {
			t.Errorf("rule %q forbids no package that exists: the layout changed, update the rule", r.name)
		}
		if len(v[r.name]) > 0 {
			t.Errorf("rule %q is broken (%s):\n  %s", r.name, r.why, strings.Join(v[r.name], "\n  "))
		}
	}
}

// The checker itself must catch a violation; otherwise a passing run proves nothing.
func TestArchitecture_CheckerCatchesViolations(t *testing.T) {
	g := graph{
		module + "/internal/proxy":            {module + "/internal/httpx"},
		module + "/internal/httpx":            {module + "/internal/controller/store"}, // indirect proxy -> controller
		module + "/internal/controller/store": {"github.com/jackc/pgx/v5"},
		module + "/internal/reducer":          {"net/http"},
		module + "/internal/schema":           {module + "/internal/control"},
		module + "/demo/services/x":           {module + "/internal/runner"},
		module + "/internal/runner":           {module + "/internal/gen/demo/ledger/v1"},
		module + "/internal/cli":              {module + "/internal/controller"},
		module + "/cmd/proxy":                 {module + "/internal/schema"},
		module + "/internal/oracle":           {module + "/internal/gen/reproservice/control/v1"},
		module + "/internal/platform/logging": {module + "/internal/schema"},
	}
	v := violations(g, rules)
	for _, r := range rules {
		if r.name == "controller does not depend on the proxy" {
			continue // nothing in this graph breaks it
		}
		if len(v[r.name]) == 0 {
			t.Errorf("rule %q did not catch its violation in the synthetic graph", r.name)
		}
	}
	if got := v["proxy and controller talk only through the control-plane contract"]; len(got) == 0 ||
		!strings.Contains(strings.Join(got, " "), "internal/controller/store") {
		t.Errorf("the transitive proxy -> controller dependency was missed: %v", got)
	}
}

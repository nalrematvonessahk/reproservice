package controller

import (
	"bufio"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// specPath is the public REST contract (ADR-007).
const specPath = "../../api/openapi/controller.v1.yaml"

var (
	specPathLine   = regexp.MustCompile(`^  (/[^:]*):\s*$`)
	specMethodLine = regexp.MustCompile(`^    (get|post|put|patch|delete):\s*$`)
)

// specOperations lists "METHOD /path" for every operation in the OpenAPI file. The
// file keeps the standard two-space indentation, which this scan relies on.
func specOperations(t *testing.T) []string {
	t.Helper()
	f, err := os.Open(specPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var ops []string
	inPaths, cur := false, ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		switch {
		case line == "paths:":
			inPaths = true
		case inPaths && line != "" && !strings.HasPrefix(line, " "):
			inPaths = false
		case inPaths && specPathLine.MatchString(line):
			cur = specPathLine.FindStringSubmatch(line)[1]
		case inPaths && cur != "" && specMethodLine.MatchString(line):
			ops = append(ops, strings.ToUpper(specMethodLine.FindStringSubmatch(line)[1])+" "+cur)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	sort.Strings(ops)
	return ops
}

// The controller serves exactly the operations its OpenAPI contract documents: an
// undocumented endpoint or a documented one that does not exist fails the build.
func TestOpenAPI_MatchesRouteTable(t *testing.T) {
	var routes []string
	for _, r := range apiRoutes {
		routes = append(routes, r.Pattern)
	}
	sort.Strings(routes)
	spec := specOperations(t)
	if len(spec) == 0 {
		t.Fatal("no operations found in the OpenAPI file")
	}
	if !reflect.DeepEqual(spec, routes) {
		t.Fatalf("OpenAPI operations and route table differ\nspec:   %v\nroutes: %v", spec, routes)
	}
}

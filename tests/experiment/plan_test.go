package main

import (
	"reflect"
	"testing"
)

func TestBuildPlan_UniqueDeterministicIDs(t *testing.T) {
	scs := []string{"s1", "s2", "s3"}
	algos := []string{"ddmin", "dependency_aware"}
	p1, err := BuildPlan("camp", scs, algos, 10)
	if err != nil {
		t.Fatal(err)
	}
	p2, _ := BuildPlan("camp", scs, algos, 10)
	if !reflect.DeepEqual(p1, p2) {
		t.Fatal("plan must be deterministic")
	}
	if len(p1) != 3*2*10 {
		t.Fatalf("len=%d", len(p1))
	}
	seen := map[string]bool{}
	cells := map[string]int{}
	for i, e := range p1 {
		if e.Seq != i+1 {
			t.Fatalf("seq %d at %d", e.Seq, i)
		}
		if seen[e.TrialID] {
			t.Fatalf("duplicate %s", e.TrialID)
		}
		seen[e.TrialID] = true
		cells[e.ScenarioID+"/"+e.Algorithm]++
	}
	for k, n := range cells {
		if n != 10 {
			t.Fatalf("cell %s has %d trials", k, n)
		}
	}
	if p1[0].TrialID != "camp.s1.ddmin.t01" {
		t.Fatalf("first id %s", p1[0].TrialID)
	}
}

// tests/EVALUATION.md: alternate baseline/variant order; scenarios rotate between blocks.
func TestBuildPlan_AlternatesAlgorithmsAndRotatesScenarios(t *testing.T) {
	p, _ := BuildPlan("c", []string{"s1", "s2"}, []string{"ddmin", "dependency_aware"}, 3)
	order := func(block int) []string {
		var out []string
		for _, e := range p {
			if e.Block == block {
				out = append(out, e.ScenarioID+":"+e.Algorithm)
			}
		}
		return out
	}
	want := map[int][]string{
		1: {"s1:ddmin", "s1:dependency_aware", "s2:ddmin", "s2:dependency_aware"},
		2: {"s2:dependency_aware", "s2:ddmin", "s1:dependency_aware", "s1:ddmin"},
		3: {"s1:ddmin", "s1:dependency_aware", "s2:ddmin", "s2:dependency_aware"},
	}
	for b, w := range want {
		if got := order(b); !reflect.DeepEqual(got, w) {
			t.Fatalf("block %d: %v, want %v", b, got, w)
		}
	}
	firsts := map[string]int{}
	for _, e := range p {
		if e.AlgorithmOrder == 1 {
			firsts[e.Algorithm]++
		}
	}
	if firsts["ddmin"] == 0 || firsts["dependency_aware"] == 0 {
		t.Fatalf("each algorithm must sometimes go first: %v", firsts)
	}
}

func TestBuildPlan_DuplicateScenarioRejected(t *testing.T) {
	if _, err := BuildPlan("c", []string{"s1", "s1"}, []string{"ddmin"}, 1); err == nil {
		t.Fatal("duplicate scenario ids must produce a duplicate-trial error")
	}
}

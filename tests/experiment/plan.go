package main

import "fmt"

// PlanEntry is one (scenario, algorithm, trial index) cell of the campaign. Its TrialID
// is deterministic, so a resumed session recognises trials that already finished.
type PlanEntry struct {
	Seq             int    `json:"seq"`               // 1-based global execution order
	TrialID         string `json:"trial_id"`          //
	ScenarioID      string `json:"scenario_id"`       //
	ScenarioIdx     int    `json:"-"`                 // index into the loaded scenarios
	Algorithm       string `json:"algorithm"`         //
	TrialIndex      int    `json:"trial_index"`       // 1..Trials
	Block           int    `json:"block"`             // == TrialIndex: one block = every scenario x algorithm once
	PositionInBlock int    `json:"position_in_block"` // 1-based position inside the block
	AlgorithmOrder  int    `json:"algorithm_order"`   // 1-based position of this algorithm within its scenario pair
}

func trialID(campaign, scenarioID, algorithm string, index int) string {
	return fmt.Sprintf("%s.%s.%s.t%02d", campaign, scenarioID, algorithm, index)
}

// planFor is the plan a campaign identity implies. A replay-only campaign has one trial
// per replay.
func planFor(id CampaignIdentity, scenarioIDs []string) ([]PlanEntry, error) {
	if id.Replay.Policy == ReplayOriginalSet {
		return BuildPlan(id.Campaign, scenarioIDs, []string{originalLabel}, id.Replay.Count)
	}
	return BuildPlan(id.Campaign, scenarioIDs, id.Algorithms, id.Trials)
}

// BuildPlan lays trials out as blocks: block k runs every scenario once with every
// algorithm. Within block k the scenario order is rotated by k-1 and the algorithm order
// alternates (as configured on odd k, reversed on even k), as tests/EVALUATION.md asks
// ("alternate the baseline/variant order"), so slow drift of the machine is spread over
// all cells instead of hitting one algorithm or scenario.
func BuildPlan(campaign string, scenarioIDs, algorithms []string, trials int) ([]PlanEntry, error) {
	var plan []PlanEntry
	seen := map[string]bool{}
	seq := 0
	n := len(scenarioIDs)
	for k := 1; k <= trials; k++ {
		algos := append([]string{}, algorithms...)
		if k%2 == 0 {
			for i, j := 0, len(algos)-1; i < j; i, j = i+1, j-1 {
				algos[i], algos[j] = algos[j], algos[i]
			}
		}
		pos := 0
		for r := 0; r < n; r++ {
			si := (r + k - 1) % n
			for ai, algo := range algos {
				seq++
				pos++
				id := trialID(campaign, scenarioIDs[si], algo, k)
				if seen[id] {
					return nil, fmt.Errorf("duplicate trial id %s", id)
				}
				seen[id] = true
				plan = append(plan, PlanEntry{
					Seq: seq, TrialID: id, ScenarioID: scenarioIDs[si], ScenarioIdx: si, Algorithm: algo,
					TrialIndex: k, Block: k, PositionInBlock: pos, AlgorithmOrder: ai + 1,
				})
			}
		}
	}
	return plan, nil
}

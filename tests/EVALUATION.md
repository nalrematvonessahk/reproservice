# Evaluation and experiment plan

Status: the protocol was written before the implementation. The first campaign `compare-s1-s6` (180 trials, ddmin / dependency_aware / sequential) was run on 9 December 2026; `results.csv` is a projection of its evidence (`tests/experiment/evidence/compare-s1-s6/`). The results and the protocol choices were reviewed and accepted by the team on 11 December 2026. H1: no advantage is observed; the mechanism based on observed links (ADR-005) is not implemented and was not evaluated. H2: the observed reproduction rate of 180/180 for all algorithms agrees with the hypothesis; there is no formal statistical confirmation. The hypotheses and the protocol below were not rewritten (for the wording of H1 see docs/15-reducer-decision.md). The mockup uses only synthetic data.

## Research question

Does choosing the order of candidates by observed links reduce the cost of reduction while keeping the same violation, compared with ordinary ddmin?

H1: the variant with prioritisation by links reduces the number of runs actually executed before a confirmed result. H2: the final reproduction rate is not lower than the baseline by more than 10 percentage points. These are testable hypotheses, not claimed advantages.

## Scenario set

Six scenarios described in advance: a response lost after payment; a repeated reservation after a timeout; an inventory error after a successful payment; a request delay longer than the retry timeout; two independent failures; a dependent chain of three interventions. For each, prepare a buggy and a fixed version, an invariant ID and a fixed seed. Do not include only the scenarios that favour the new algorithm. A scenario that did not find a failure is published as a negative result.

## Comparison conditions

The same image digests, seed, CPU/RAM limits, workload, oracle, full candidate, order of operations and budget of 100 runs / 10 minutes. A reset before every candidate. The three confirmations of an accepted candidate are part of the budget. Count both wall time and the number of runs. Alternate the baseline/variant order; separately run 10 independent reduction trials of each scenario with each algorithm. Record background processes, the OS and the versions. The scenario is the unit of analysis; do not treat hundreds of nested runs as independent observations.

## Metrics

- Reproduction: ORIGINAL_FAILURE / 30 replays of the best scenario, Wilson 95% CI. Show INFRA_ERROR and TIMEOUT separately, do not exclude them silently.
- Size: the number of interventions before/after, the share removed; do not call it a global minimum.
- Cost: all runs, confirmations, skipped invalid candidates, the reset time and the total time.
- Budget: the share of reductions that ended at the limit; do not substitute zero for unfinished ones.
- Proxy performance: a direct request against the proxy without a fault, the same 100 req/s and 60 s after a warm-up; p50/p95/p99 and errors.

For each scenario show the median and the range over 10 trials; paired differences and bootstrap CIs if there are enough scenarios. With six scenarios the conclusions are preliminary and generalisation is limited. The report must include the cases where the baseline is better.

## Functional check

TC-FR01–15 and TC-NFR01–06 correspond to the criteria of docs/06-requirements.md. Negative checks: an ambiguous selector; a dependency cycle; a failed reset; another invariant; a missing container; a cancel; an exhausted budget; an edited seed; a secret in the headers. Check that none of these cases is wrongly counted as a successful reproduction.

## Threats to validity

One small stand, known injected defects, an unstable machine, a subjective choice of dependencies, oracle errors. Measures: fix the set in advance, version the protocol, keep the raw logs, have the oracle reviewed independently and run at least one external pilot. Do not mix the results of other publications with our own measurements.

## Refinement after studying the sources

The shared scenario validation and the cache are the same for ddmin, the experimental variant and sequential removal. The third baseline and the rules for handling links are defined by ADR-005. With the third algorithm added, the plan of 10 trials per scenario applies to it too. A separate PRE/POST experiment is described in POST_COMMIT_EXPERIMENT.md.

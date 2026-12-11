# Comparison of existing systems

Documentation snapshot: 14 October 2026. All five systems are compared on the same ten criteria. **N/A** means that the capability is not confirmed by the materials studied; it is not a claim that it is absent. The analogues were not actually deployed. Our column describes the target MVP, not finished capabilities. Sources: S01/S02/S08 and D01–D05.

| Criterion | Reynard | Filibuster | Antithesis | Chaos Mesh | Keploy | Our MVP |
|---|---|---|---|---|---|---|
| 1 Main task | Search for combinations of partial failures | Fault variants of functional tests | Exploring the behaviour of the whole system | Chaos experiments | API record and replay | Replay and reduction of a specific failure |
| 2 Level of control | Network proxies | Service/client calls | Deterministic hypervisor | Infrastructure/network | Traffic and dependencies | Selected HTTP events |
| 3 Deployment | Local/test stand | Development environment and CI | Antithesis environment; on-prem terms N/A | Kubernetes | Local/CI | Docker Compose |
| 4 Integration | Proxy, trace context, JUnit | Instrumentation and tests | Handing over the environment and properties | Installation into a cluster | CLI and traffic capture | Proxy, identifiers, data seed |
| 5 Fault injection | Before sending upstream in the model of §3.1 of S01 | Errors of remote calls | Fault injection | Network and infrastructure faults | Not the main scenario of the review | Before the call and a lost response after a successful upstream call |
| 6 Full determinism | No general guarantee | N/A | Claimed by the vendor | N/A | N/A | Not claimed |
| 7 Scenario replay | Repeatable tests | Replay of a found counterexample, §3.1.4 of S02 | Deterministic replay | Repeating a configuration | API record/replay | Replay of interventions and of the initial state |
| 8 Reduction of a found failure | Separate reducer N/A | Reducing the search space; reducer N/A | Cause analysis; a reducer in our format N/A | Automatic reducer N/A | Automatic reducer N/A | Budgeted reduction of interventions |
| 9 Correctness check | Test assertions | Test assertions | Invariants/properties | Experiment checks | Response comparison, checks | API/SQL invariants |
| 10 Presentation of the result | Tests and traces, optionally Jaeger | Test results, IDE visualisation | Traces and cause analysis | Dashboard | Test reports | Timeline, scenario, comparison of versions |

## Conclusion for the project

The closest analogues are Reynard and Filibuster. A local run, a proxy, Docker and tests are not advantages by themselves. Antithesis gives much deeper control of execution. This table does not allow us to claim that no product has a reducer: an N/A mark needs further checking.

The testable hypothesis of the product's usefulness is one local process for saving, reducing and checking one business failure. The measurable algorithmic comparison is made against ordinary ddmin on the same stand; against Reynard only on matching supported scenarios. Before a pilot it is not allowed to claim that the solution is faster, cheaper or more accurate than all analogues.

A specific target difference relative to the model of §3.1 of S01 is an intervention after the upstream call has completed successfully. It is checked by a separate PRE/POST experiment; the current implementation of the analogue has hardly been checked in practice.

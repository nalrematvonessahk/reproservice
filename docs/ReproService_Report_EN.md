# Abstract

ReproService is a local platform for reproducing microservice failures, reducing fault interventions and checking fixes. It injects HTTP and unary gRPC faults between services, replays a failure on a reset stand, reduces the set of faults to a smaller one that still violates the same business invariant, and exports the evidence. This report defines the problem and MVP scope, reviews 23 sources, compares five systems, specifies requirements and architecture, describes the implementation and reports the first measurements.

As of 29 December 2026, the platform is implemented (Go backend, CLI for CI, React web UI, three demo systems under test) and FR01–FR15 and NFR01–NFR06 are recorded with evidence in VERIFICATION.md. The comparison campaign of three reduction algorithms on six scenarios completed 180 of 180 trials; ordinary ddmin and the dependency-aware variant gave identical results, and the observed-link ordering that the main hypothesis is about (ADR-005) is not implemented yet. Replaying scenario S1 reproduced the original violation in 30 of 30 runs. The team reviewed the work on 11 December 2026; A usability pilot with five participants met the NFR05 target: 4 of 5 finished without hints. Four interview records have been received. The supervisor's review is still pending.

The first version of this report (14 October 2026, first pre-defense) is kept under the git tag pre-defense-1.

# 1 Project proposal

Official title: Development of a Reproducible Testing Platform for Microservices with Interaction Management and Failure Scenario Reduction.

The working product name is ReproService. It does not imply that the name is a unique trademark.

## Team and supervision

The team belongs to group SE-2416, Software Engineering, Astana IT University. Tamerlan Khassenov is responsible for the proxy and event scheduling; Aldiyar Gaisa for environment reset, assertions and scenario reduction; Askhat Rakhmetollayev for the interface and visualization. The supervisor is Arailym Orazova, Senior-Lecturer, School of Software Engineering.

## Problem and intended users

A service may complete an operation but lose its response. Retrying the request can charge a customer or reserve inventory twice. Changes in message ordering mean that rerunning an ordinary test may not reproduce the failure. Studies S01, S02 and S05 support the relevance of controlled failure testing. Demand for this particular product is only partly validated: four interview records (Section 2) describe interservice failures, and two of them (INT-01, INT-02) are close to the fault types of the product.

Intended users are backend developers, test automation engineers and platform engineers. The prospective business stakeholder is the development lead of a team using HTTP or gRPC microservices. Kazakhstan is the intended location for an initial pilot; the absence of local alternatives has not been established.

## Aim and objectives

The aim is to develop and experimentally evaluate a local platform that records and replays supported interservice failure scenarios, reduces the number of fault interventions and helps verify fixes.

1. Derive requirements from literature, existing systems and 3–5 interviews.
2. Define the models of events, interventions, the original violation and testbed state.
3. Implement an HTTP proxy, orchestration and scenario replay.
4. Add API/SQL assertions and scenario reduction.
5. Implement an event timeline and version comparison interface.
6. Measure reproducibility, scenario size and reduction cost against baseline algorithms.

Status on 11 December 2026: objectives 2–5 are implemented and verified (Section 6). Objective 6 has a first campaign (Section 9). On 28 December 2026 four interview records have been received (INT-02 is partial), which reaches the minimum for objective 1. The requirements were compared with the records on 29 December; none was changed, and the open points await a team decision.

## MVP scope

Included: one local Docker Compose testbed with orders, payments and inventory services; HTTP/JSON; a test PostgreSQL database; request delays, response loss after successful execution and prescribed HTTP errors; sequential experiments; JSON scenarios; event logs; predefined assertions; and a basic reducer.

Excluded: production deployment, Kubernetes, Kafka/RabbitMQ, TLS interception, complete control of threads, clocks or randomness, universal root cause analysis, and support for arbitrary applications without adaptation.

Added after the first pre-defense: explicit request ordering (FR13), a CLI for CI (FR14), fault injection into unary gRPC calls (FR15), two more demo systems under test (a booking system over HTTP and a transfer–ledger system over gRPC), and a template for connecting another Docker Compose system. Each was added as a separate, verified change (VERIFICATION.md).

## Research question

Does prioritizing reduction candidates using observed event relationships reduce the number of trial executions while preserving the original violation, compared with ordinary ddmin under the same budget?

The main hypothesis is a lower execution cost without materially degrading reproducibility. The null hypothesis is that no consistent improvement is observed. A negative result is acceptable and must be reported.

## Expected outcome and current status

The intended final deliverables are a working platform, reproducible testbeds, known faulty and fixed versions, measurement logs, documentation and comparative evaluation.

As of 11 December 2026:

- The platform works end to end on the local stand: scenario import, reset, fault injection, oracle, three reduction algorithms, export, web UI and CLI.
- The first comparison campaign and the NFR03 replay series are recorded (Section 9).
- The observed-link ordering of ADR-005 is not implemented, so the research question has not been tested yet. Fixed versions of the evaluation scenarios S2–S6 do not exist yet.
- External evidence is incomplete: four interviews do not establish market demand, and there is no supervisor feedback.

## Practical value

The expected benefit is less effort in preparing repeatable experiments and checking fixes. Business value must be established through interviews and a pilot. Public container images (release v0.1.0) and a quickstart guide exist, but no person outside the team has followed the guide yet. Pricing and willingness to pay have not been established.

An additional experiment compares a failure before an operation with response loss after successful execution. Its protocol is specified in Section 9 and tests/POST_COMMIT_EXPERIMENT.md; it has not been run.

# 2 User needs validation

Literature establishes the existence of the problem class, but does not demonstrate demand for ReproService. The plan is 3–5 discussions with backend, QA or platform engineers from different teams. At least two participants should have personally investigated interservice failures.

Status on 28 December 2026: four records have been received (INT-01 to INT-04); INT-02 is partial and INT-05 is not filled. The minimum of three discussions has been reached, and at least two participants have personally investigated interservice failures.

## Invitation and consent

Suggested invitation: “We are AITU students researching how HTTP microservice failures are reproduced. Could we discuss your experience for 20 minutes? We do not need source code, customer personal data or trade secrets. With your permission, we would retain anonymized notes for our diploma project. Recording the conversation requires separate consent.”

## Interview questions

1. Describe the most recent interservice failure you investigated. What happened and how was it detected?
2. How did you try to reproduce it? Which approaches did not work?
3. How long did the investigation take? Please indicate whether this is an estimate.
4. Which tools did you use, and what specific capability was missing?
5. What prevents you from reproducing the issue on a local testbed?
6. Which assertions distinguish the original defect from an unrelated failure?
7. How do you verify that a fix works?
8. What restrictions apply to proxies, Docker or data transfer in your environment?
9. Who decides whether to adopt such a tool, and what would a pilot require?
10. After discussing the problem, examine the mockup. Which steps are unclear? Which outputs would be useful or unnecessary?

Asking whether someone likes the idea is not evidence of demand. Separate accounts of actual incidents, feature requests and the team's interpretations.

## Evidence record

Each record should contain an INT-ID, date, role and experience, system type, consent, anonymized quotation, incident description, existing tool, constraint, related FR/NFR requirement, and a distinction between fact and interpretation. Contact details are kept privately and are not in Git.

## Record INT-02

A full-stack developer with two years of commercial experience gave written answers to questions 1–10 and confirmed them on 9 December 2026. This is not a verbatim transcript; the date of the live conversation was not stated, and consent to a follow-up was not stated. The mockup was not shown.

| Group | Reported by the participant |
|---|---|
| Reproduction | An external API sometimes did not answer in time, so the user saw an error although the operation might have completed. Repeating requests in Postman and running locally did not reproduce it reliably. |
| Investigation cost | About 2–3 hours (a rough estimate of one case); a way to reproduce the network conditions automatically was missing. |
| Adoption constraints | Tools near production need approval; tokens and user data must not go to third-party services; Docker locally is acceptable; a pilot needs documentation, a simple start and a small test project. |
| Original failure and fix | Status, response body, logs and data state are checked; the fix is checked by repeating the actions, and by a regression test where possible. |

The team's interpretation, not the participant's: the case is close to the lost-successful-response class (FR05) and to delays (FR04), and the checks agree with invariants over API/SQL (FR06). One participant does not establish demand.

## Records INT-01, INT-03 and INT-04

Three records are dated 28 December 2026: a middle backend developer with three years of experience (INT-01; online orders, 8 REST services), a platform engineer with one year of experience (INT-03; 10+ services in Kubernetes) and a QA automation engineer with two years of experience (INT-04; customer account area, 5 services). All three agreed to anonymized notes and saw a demonstration; this was not a usability test. The records are translated team notes, not verbatim transcripts. The full answers are in docs/02-user-research.md.

| Group | Reported by the participants |
|---|---|
| Reproduction | A delay longer than the client timeout (INT-01), a load test with a slowed dependency (INT-03) or a replaced response (INT-04) was needed; database state, test data, versions, scale and network settings get in the way. |
| Investigation cost | About 10 hours of work over two days (INT-01); 6 hours to the cause and one more day to reproduce (INT-03); 3 hours (INT-04). |
| Adoption constraints | A proxy only on a test stand (INT-01) or after a security review (INT-03); data must stay inside; software is installed on request (INT-04). |
| Preliminary feedback | Scenario fields are hard to understand (INT-01, INT-04); it is unclear how a fixed version is checked (INT-03); 14 steps and the ddmin explanations are excessive (INT-01, INT-04). |

The team's interpretation: the duplicate payment of INT-01 matches the lost-response and delay classes (FR05, FR04). The connection pool failure of INT-03 and the null field of INT-04 are outside these fault types.

## Decision rule

Group observations by reproducibility, investigation effort and adoption constraints. Link each scope change to an INT-ID. If only one team confirms the need, describe it as a pilot case. Lack of demand is also a valid finding.

# 3 Literature review

Search date: 14 October 2026. Search terms combined microservices, fault injection, reproducibility, delta debugging and failure minimization. Inclusion criteria were direct relevance to failure discovery, replay or reduction, an author or publisher source, and a verifiable bibliographic record. Marketing roundups, duplicates and unrelated physical attack papers were excluded. This is a targeted critical review, not an exhaustive systematic review.

The scientific core contains nine publications, S01–S09. Eight are dated 2021–2026. S09, published in 2016, is retained as foundational work. S03 uses its 2022 journal issue year, while its DOI reflects early publication in 2019. S08 was verified as an ICSE Companion 2024 paper; the link points to an author version. D01–D05 are product sources and do not count as scientific publications. T01–T09 support technical and organizational decisions. There are 23 sources in total.

## Analytical comparison

| Source | Approach and finding | Limitation for this project | Application |
|---|---|---|---|
| S01 · 2026 | Network fault injection and a dynamic behavior model reduce the combinations explored. | Searching combinations does not establish the effectiveness of a reducer for an already discovered scenario. Request identification assumptions matter for replay. | Closest technical reference; compare within a shared HTTP scope and define event identity. |
| S02 · 2021 | Filibuster generates partial failure variants of functional tests and reduces the search space. | Search space reduction and minimization of a particular counterexample are different tasks. Fault injection itself is established. | Reuse correctness assertions and distinguish failure discovery from subsequent reduction. |
| S03 · 2022 | Delta debugging reduces changes to the microservice environment; infrastructure automates deployment and parallel testing. | Its unit of reduction differs from an HTTP intervention. Parallel execution requires isolation. | Define the reduction unit explicitly and run candidates sequentially in the MVP. |
| S04 · 2024 | FaultFuzz uses coverage and I/O feedback to prioritize fault combinations. | System coverage requires instrumentation; results do not transfer directly to an HTTP proxy. | Start with a limited budget and simple baselines; consider coverage later. |
| S05 · 2024 | Anduril combines static causal analysis and feedback to reproduce a particular failure. | Reproducing a known failure differs from discovering a new one. Static analysis is outside the MVP. | Preserve the original invariant ID; an unrelated failure is not successful replay. |
| S06 · 2024 | Legolas chooses fault injection points using abstract states inferred from code. | Internal state control requires instrumentation. HTTP observations provide less visibility. | Limit claims to observed interservice events. |
| S07 · 2025 | CAFault considers failure-related configurations when reducing the testing space. | One configuration does not represent all operating modes. Exhaustive configuration search is outside scope. | Record timeouts, retries, image versions and seed checksums. |
| S08 · 2024 | Filibuster extensions inject SQL/NoSQL client faults and visualize results for developers. | Visualization and database support are not inherently novel. | Distinguish database fault injection from database queries used as business oracles. |
| S09 · 2016 | DEMi minimizes faulty distributed executions. | The older paper is retained because distributed execution minimization is established prior work. | Evaluate size and execution cost without claiming a global minimum. |
| D01 | Reynard documents proxies, tracing, JUnit 5 and HTTP/gRPC integration. | Documentation does not replace practical verification of the current implementation. | Inform event contracts and system comparison. |
| D02 | Filibuster generates failure variants from functional tests. | Search space reduction is not necessarily counterexample minimization. | Compare testing and replay workflows. |
| D03 | Antithesis describes a deterministic hypervisor, fault injection and causal analysis. | No product deployment was tested; on-premises terms are not confirmed by the reviewed page. | Distinguish full determinism from HTTP replay. |
| D04 | Chaos Mesh supports Kubernetes failure experiments. | Repeating experiment configuration does not guarantee the same event order. | Compare orchestration and deployment requirements. |
| D05 | Keploy records and replays API traffic and dependencies locally. | Record/replay does not imply control of all process execution. | Compare replay and fix verification workflows. |

## Synthesis and research direction

The literature addresses three related tasks: discovering failure combinations, reproducing a known violation, and reducing a faulty execution. Reducing a search space must not be treated as equivalent to minimizing a specific failure scenario.

The platform combines HTTP event control, state restoration and scenario reduction. Each component has precedents. The research focus is whether candidate ordering based on observed relationships changes reduction cost while preserving reproducibility. Neither superiority over competitors nor uniqueness of the combination has been established.

Ordinary ddmin and a relationship-prioritized variant use identical intervention sets and the same scenario validation. Observed relationships may guide candidate order, but do not prove that a candidate is impossible. Iterative single-intervention deletion provides an additional baseline. Section 7 specifies the dependency rules.

## Review limitations

Source access depth is recorded in the bibliography and references.json. Some papers were reviewed only through abstracts and bibliographic records; their detailed algorithms and numerical findings must not be presented as verified. S03 is still assessed only at abstract and metadata level. The official Reynard example has not been reproduced, so no practical comparison with it exists. Results from other studies are not measurements of ReproService.

## Findings from full-text checks

The following checks concern selected sections of S01, S02 and S09. They do not certify that individual team members have personally completed the reading.

S01, Sections 3.1–3.5, 4 and 5.4: in the described model, a proxy synthesizes an error without forwarding the original request upstream. Request identity includes destination, interface, payload, predecessors and a counter, and relies on service behavior assumptions. Dependency handling and pruning impossible combinations already exist. Retry reduction has soundness limitations and is disabled by default. The project therefore distinguishes pre-execution errors from losing a response after successful execution. This is a distinction from the model in Section 3.1, not proof that every version of Reynard lacks the feature.

S02, Sections 3.1.2–3.1.4 and 4, Algorithm 1: replaying an individual discovered counterexample is explicitly described. Dynamic reduction concerns the space of tests, rather than necessarily minimizing interventions in one counterexample. Assumptions include deterministic responses and restrictions on dependencies on previous errors. Replay is therefore not claimed as a unique capability. Business invariants, rather than endpoint availability alone, determine correctness.

S09, Sections 2.3, 3.2.1 and 4.1–4.2: DEMi combines reduction of external events with exploration of internal event schedules. Message matching accommodates changing fields, and execution control requires instrumentation. The paper distinguishes 1-minimality from a global minimum and explicitly limits applicability. Causal information and event ordering are not new ideas. A single observed order does not establish a mandatory dependency.

The defensible engineering contribution is a local tool for a specified class of HTTP and unary gRPC failures and a reproducible evaluation protocol. The research contribution remains a hypothesis: the reduction comparison has not yet tested observed-link ordering, and the pre-operation versus post-operation experiment has not been run.

# 4 Comparison of existing systems

Documentation snapshot: 14 October 2026. The five systems are assessed against the same ten criteria. NC means not confirmed by the reviewed materials; it does not mean absent. No practical deployment of these products has been completed. The ReproService column was written as the intended MVP; the last row notes what was implemented by 11 December 2026. Sources: S01, S02, S08 and D01–D05.

| Criterion | Reynard | Filibuster | Antithesis | Chaos Mesh | Keploy | ReproService MVP |
|---|---|---|---|---|---|---|
| 1 Main purpose | Discover partial failure combinations | Failure variants of functional tests | Explore whole-system behavior | Chaos experiments | Record and replay APIs | Replay and reduce one failure |
| 2 Control level | Network proxies | Service and client calls | Deterministic hypervisor | Infrastructure and network | Traffic and dependencies | Selected HTTP events |
| 3 Deployment | Local or test environment | Development and CI | Antithesis environment; on-premises terms NC | Kubernetes | Local and CI | Docker Compose |
| 4 Integration | Proxies, trace context, JUnit | Instrumentation and tests | Environment and properties | Cluster installation | CLI and traffic capture | Proxy, identifiers and seed data |
| 5 Fault injection | Before forwarding upstream in S01 Section 3.1 | Remote call errors | Fault injection | Network and infrastructure faults | Not the main workflow reviewed | Before calls and response loss after upstream success |
| 6 Full determinism | No general guarantee | NC | Claimed by the vendor | NC | NC | Not claimed |
| 7 Replay | Repeatable tests | Counterexample replay in S02 Section 3.1.4 | Deterministic replay | Repeat configuration | API record/replay | Repeat interventions and initial state |
| 8 Failure reduction | Separate reducer NC | Search space reduction; reducer NC | Causal analysis; comparable reducer format NC | Automatic reducer NC | Automatic reducer NC | Budgeted intervention reduction |
| 9 Correctness check | Test assertions | Test assertions | Invariants and properties | Experiment checks | Response comparison and assertions | API/SQL invariants |
| 10 Output | Tests and traces; optional Jaeger | Test results and IDE visualization | Traces and causal analysis | Dashboard | Test reports | Timeline, scenario and version comparison |

The ReproService column was implemented as written, with two extensions: unary gRPC calls are also controlled (FR15), and the correctness check is a SQL invariant from an operator-owned catalog; HTTP API checks are not supported yet.

## Implications

Reynard and Filibuster are the closest references. Local deployment, proxies, Docker and tests are not advantages by themselves. Antithesis provides substantially deeper control over execution. The NC entries cannot support a claim that no competitor has a reducer.

The product hypothesis is that a unified local workflow for retaining, reducing and rechecking one business failure is useful. Algorithmic evaluation compares methods on the same testbed. Any practical Reynard comparison must use an overlapping supported scenario class. Claims that the platform is faster, cheaper or more accurate require empirical evidence.

The specific distinction from the model in S01 Section 3.1 is intervention after successful upstream execution. It is implemented (FR05, and FR15 for gRPC); the PRE/POST experiment that would test its value has not been run, and the current implementation of the competitor has not been practically verified.

# 5 Technology selection

The four decisions of October 2026 were provisional. They were implemented as decided; the comparison stays qualitative, and the only performance measurement is the proxy overhead (NFR04, Section 9). Sources T01–T08 and D04 support the selection.

| Decision | Alternative 1 | Alternative 2 | Selection and rationale | Reconsider when |
|---|---|---|---|---|
| Proxy and controller | Go: HTTP library and concurrency; pilot needed | Python asyncio: rapid prototyping and a familiar stack; different concurrency model | Go for the target MVP, combining HTTP interception and scheduling in one process; no speed advantage is asserted | The pilot cannot provide the necessary response control |
| Metadata | PostgreSQL: server, transactions, multiple clients | SQLite: embedded storage and simple local setup | PostgreSQL metadata, separated from the SUT test database | Setup cost prevents a pilot; consider SQLite for metadata |
| Environment | Docker Compose: a local multi-container environment | Kubernetes: cluster orchestration and more setup | Docker Compose fits one local testbed; Kubernetes is outside scope | Replay works and users demonstrate a need for cluster support |
| Interface | React and TypeScript: components and static typing | Vue and TypeScript: an alternative component model; Tamerlan has Vue experience | React and TypeScript, selected and used for the web UI | The team can maintain Vue more effectively |

Implemented stack (11 December 2026): Go 1.25 for the controller, proxy, CLI and demo services; PostgreSQL 16 for metadata and the test database; Docker Compose stands; React 18, TypeScript and Vite for the web UI.

## ADR 001 HTTP-level control

The proxy must represent response loss after successful execution while retaining observability. It completes the upstream request, records the event and then applies the fault action downstream. This tests application-level HTTP failures; OS threads and internal timers are not controlled.

## ADR 002 Scenario identity

A scenario stores its schema version, container digests, seed data, timeout and retry settings, selectors, invariant and budget. Event identity uses the logical operation, service, method, path and attempt number. A random trace ID links a trace but is not a stable replay key. An unmatched selector produces INAPPLICABLE.

## ADR 003 Reduction

The removable unit is an intervention, not an arbitrary request. Candidates preserve the workload of the main business operation. Data is reset before every execution. The original violation, another failure, timeout and infrastructure error remain distinct. Ordinary ddmin and iterative deletion are baselines; prioritization using observed relationships is experimental. Mandatory validation is identical for all methods.

## ADR 004 Storage and access

The management API listens on 127.0.0.1. The proxy and SUT services use an isolated Compose network. Authorization and cookie headers are not written to the event journal. The interface cannot attach arbitrary Docker sockets or launch arbitrary environments; only predefined fixtures are allowed. Scenarios name invariants by ID only; the SQL of an invariant comes from a catalog file owned by the stand operator. The MVP assumes trusted local users and does not implement multi-user access.

## Later decisions

ADR-005 (dependency rules) is described in Section 7. Three decisions were added in December 2026 and reviewed by the team on 11 December 2026:

- ADR-006 (docs/17-architecture-v2.md): a component is a separate process only if it must run elsewhere, fail independently or scale independently. The proxy is a separate process; the runner, oracle, reducer and metadata store are in-process packages of the controller behind Go interfaces.
- ADR-007 (docs/17-architecture-v2.md): one protocol per boundary. The browser, CLI and CI use REST/JSON on 127.0.0.1:7000, described in OpenAPI. The controller and the proxy talk over gRPC with Protocol Buffers contracts; the control ports are not published to the host.
- ADR-008 (docs/18-grpc-fault-injection.md): the proxy opens one listener per gRPC target, because a gRPC request path always has the form /package.Service/Method and cannot carry the target.

# 6 Requirements and acceptance criteria

Must denotes mandatory MVP scope, Should denotes the next priority, and Could denotes an extension. Numerical thresholds are targets. TC-<ID> uses the corresponding acceptance criterion and records conditions and evidence. FR15 was added on 11 December 2026.

| ID | Priority | Requirement | Acceptance criterion | Owner |
|---|---|---|---|---|
| FR01 | Must | Import scenario | Accept valid JSON; reject unknown actions and missing selectors before execution. | Tamerlan |
| FR02 | Must | Reset testbed | Restore seed and isolated database before each candidate; do not start if reset fails. | Aldiyar |
| FR03 | Must | Match HTTP event | operation/service/method/path/attempt identifies exactly one event; zero or multiple matches yield INAPPLICABLE. | Tamerlan |
| FR04 | Must | Inject delay and HTTP error | Apply the configured delay/status; synthesize an error before forwarding upstream and log the action. | Tamerlan |
| FR05 | Must | Lose successful response | Complete the upstream operation, then close downstream without sending the response; log both events. | Tamerlan |
| FR06 | Must | Check invariant | Return the invariant ID and expected/actual values from an API/SQL assertion; an infrastructure error is not a violation. | Aldiyar |
| FR07 | Must | Replay scenario | Store digest, seed, timeouts and selector; block environment mismatches until a new version is explicitly created. | Tamerlan |
| FR08 | Must | Reduce interventions | ddmin, iterative deletion and prioritization use the same scenario, validation and budget; preserve the original invariant ID. | Aldiyar |
| FR09 | Must | Cancel execution | Stop scheduling candidates, release resources and record CANCELLED rather than PASS. | Aldiyar |
| FR10 | Must | Show history and timeline | Filter by service and event type; show the selected event's selector and intervention outcome. | Askhat |
| FR11 | Must | Compare versions | Display both digests, the same seed/scenario and separate outcomes; do not declare a fix verified without repetitions. | Askhat |
| FR12 | Must | Export results | JSON includes schema_version, configuration, outcome and event references; secret headers are absent. | Askhat |
| FR13 | Should | Control request ordering | Dependencies form a DAG; reject cycles; release an event only after its predecessor. | Tamerlan |
| FR14 | Could | Run from CI | CLI returns distinct exit codes for PASS, invariant violation and infrastructure error. | Aldiyar |
| FR15 | Should | Inject faults into unary gRPC calls | The same selector matches a unary gRPC call; delay, a non-OK gRPC status before upstream, and a stream reset after an OK call are applied and logged. | Tamerlan |
| NFR01 | Must | Isolation | Bind API to localhost; isolate the test network; do not execute arbitrary Compose or SQL input. | Tamerlan |
| NFR02 | Must | Confidentiality | Mask Authorization, Cookie and Set-Cookie; a seeded secret does not appear in JSON or logs. | Tamerlan |
| NFR03 | Must | Reproducibility | Target: at least 27 of 30 replays reproduce the original invariant ID; report the rate and confidence interval. | Aldiyar |
| NFR04 | Should | Proxy overhead | Target: added p95 latency without faults is at most 20 ms at 100 requests/s on the specified testbed; record hardware. | Tamerlan |
| NFR05 | Must | Usability | Target: 4 of 5 representative users open a scenario, identify the violation and export results within 5 minutes without hints. | Askhat |
| NFR06 | Must | Resource budget | Stop at 100 executions, including confirmations, or 10 minutes, whichever occurs first; record BUDGET_EXHAUSTED. | Aldiyar |

## Implementation status

Status on 11 December 2026. Every row points to an entry in VERIFICATION.md, where the commands, the environment and the limitations are recorded. "Verified" means the acceptance criterion was checked on the live stand or by tests as described there, not that the requirement holds in every environment.

| ID | Status | Evidence and main limitation |
|---|---|---|
| FR01 | Verified | Invalid scenarios are rejected with 422 before the stand is touched (14 Nov). |
| FR02 | Verified | Reset truncates the application tables and runs the seed in one transaction; a run fence in the test database rejects late writes of a previous run (DEMO-64, DEMO-74, DEMO-76). The reset profile is stand configuration. |
| FR03 | Verified | Selector matching on the live stand; the workload and proxy routes are stand configuration (DEMO-77, DEMO-78). |
| FR04, FR05 | Verified | Delay, HTTP error and response loss after upstream success are logged with the action ID (3 Dec, DEMO-78). |
| FR06 | Verified | The oracle reads invariants from an operator catalog in a read-only transaction; TIMEOUT was obtained live (DEMO-55, DEMO-63, 9 Dec). Only SQL count checks are supported. |
| FR07 | Verified | Seed hash, Compose profile, image IDs and checkout timeout are pinned at import; a mismatch is refused with 409 until a new version is created (3 Dec). Image IDs are compared only when the stand is started with scripts/stand-up.sh. |
| FR08 | Verified | ddmin, sequential and dependency_aware share the runner, oracle, validation and budget (DEMO-52). dependency_aware orders candidates only by explicit depends_on (Section 7). |
| FR09 | Verified | Cancel ends a run as CANCELLED; requests of a finished run get 503 and never reach a service (DEMO-52, DEMO-74). |
| FR10–FR12 | Verified | Accepted in the web UI review (docs/reviews/DEMO-53). |
| FR13 | Verified | The proxy holds a request until its predecessors have run; cycles are rejected at import (DEMO-39). |
| FR14 | Verified | reprocli with exit codes 0 PASS, 10 ORIGINAL_FAILURE, 11 OTHER_FAILURE, 12 TIMEOUT, 13 INAPPLICABLE, 14 CANCELLED, 20 INFRA_ERROR (DEMO-40). |
| FR15 | Verified | Unary gRPC faults on the transfer–ledger stand; a protocol mismatch is refused at import (11 Dec). Unary calls only, no TLS. |
| NFR01 | Verified | The controller API listens on 127.0.0.1; the service network is internal; the gRPC control ports are not reachable from the host (3 and 10 Dec). |
| NFR02 | Verified | Events have no header fields, so secrets cannot reach the journal or the export (3 Dec). |
| NFR03 | Met on S1 | 30 of 30 replays reproduced the original invariant (Section 9). |
| NFR04 | Met on one machine | Added p95 of 5.9 ms (3 Dec, HTTP), 4.3 ms (11 Dec, HTTP) and 4.3 ms (11 Dec, unary gRPC) against the 20 ms target (Section 9). |
| NFR05 | Met | Pilot with five users (sessions dated 7–12 December 2026): 4 of 5 finished without hints, all 5 exported the result within 5 minutes. The 390 px window, keyboard and contrast were not checked. |
| NFR06 | Verified | The budget counts confirmation runs and ends a reduction with BUDGET_EXHAUSTED (DEMO-52). |

# 7 Architecture and contracts

This section describes the implemented architecture as of 11 December 2026. The behavioral contracts (lifecycle, selector, reset, reduction) are those designed for the first pre-defense; the process layout and the internal protocols were revised in architecture v2 (docs/17-architecture-v2.md). Editable diagram sources are in diagrams/en.

## System boundary and components

An engineer uses a browser or the CLI to control the platform. The controller launches only an allowlisted Docker Compose testbed. A proxy sits between the services of the system under test. Platform metadata is separate from the SUT PostgreSQL database. Faults are not directed at production systems.

- Web UI: scenario configuration, run list, execution status, timeline, reduction, comparison and export.
- Controller: REST API on 127.0.0.1:7000, validation, serialized runs, lifecycle and cancellation; it contains the runner, oracle, reducer and metadata store as in-process packages (ADR-006).
- Proxy: event matching, fault interventions for HTTP and unary gRPC, request ordering and the event journal; controlled by the controller over gRPC (ADR-007).
- Runner and reset: seed restoration, the run fence, health checks, workload execution and cleanup.
- Oracle: SQL invariants from the operator's catalog, each returning a specific invariant ID.
- Reducer: ordinary ddmin, iterative deletion and the dependency-aware variant, all using the same executor.
- Metadata store: scenario, version, run, event, candidate and assertion records, with append-only events and final status.
- reprocli: a command-line client for CI with a fixed exit-code contract.

Three demo systems under test run on the same core with different stand profiles: orders–payments–inventory (the evaluation stand), booking–hotel over HTTP, and transfer–ledger over unary gRPC.

## Execution lifecycle

VALIDATING → RESETTING → READY → RUNNING → ASSERTING → COMPLETED. Active states may transition to CANCELLED or INFRA_ERROR. A completed run separately records PASS, ORIGINAL_FAILURE, OTHER_FAILURE, TIMEOUT or INAPPLICABLE. TIMEOUT is not the original failure unless it matches a predefined timing invariant with the same ID.

Reset restores the test database to its seed state: one transaction truncates the application tables named in the stand's reset profile and runs the fixed seed file. No Docker volume is recreated; the test-database schema, the metadata database and the containers are outside the reset. The shipped seed defines an empty, deterministic baseline. The seed hash (a hash of the seed file's bytes, not of the database state) is checked before the reset; row counts and health checks are verified after it, before execution. Users select predefined fixture and assertion IDs rather than arbitrary shell commands or SQL.

A run ends in a fixed order: settle (wait for the run's requests to finish), deactivate the interventions, seal the run fence, then evaluate the oracle. Requests that do not finish within the settle window give INFRA_ERROR rather than a verdict, so a late side effect cannot change the result of the next run.

## Event model and stable matching

Event fields: event_id, run_id, logical_operation, source, target, method, normalized_path, attempt, parent_event_id, monotonic_offset_ms, action_id, phase and result; gRPC events also carry grpc_status. traceparent and tracestate [T06] link events, but random trace IDs are not replay matching keys.

The selector combines logical_operation, source, target, method, normalized_path and attempt. For a gRPC call the method is POST and the path is /package.Service/Method. The test driver assigns deterministic attempt numbers. Ambiguous concurrent matches are unsupported. If no event matches within the time window, the result is INAPPLICABLE. Sensitive headers are not recorded; request bodies are not retained.

## Reduction procedure

1. Confirm the original violation on the full intervention set.
2. Partition interventions and test removals using ordinary ddmin.
3. Apply explicit scenario preconditions equally to every algorithm. In the experimental variant, relationships guide candidate order, not unconditional pruning.
4. Reset the testbed, execute the candidate and evaluate the oracle. Accept only ORIGINAL_FAILURE with the same invariant ID, confirmed in three executions out of three.
5. Stop when no further deletion is accepted, the budget is exhausted or cancellation is requested. Store the best confirmed candidate and the stopping reason.

Confirmation runs consume the shared budget. An unstable candidate is rejected and labeled unstable. The full initial scenario is checked under the same rules for every algorithm. Interventions are removed, not business requests. A global minimum is not claimed. A 1-minimal result may be claimed only after every single deletion has been checked and fails under the stated conditions.

## API

The REST API is described in api/openapi/controller.v1.yaml, and a test checks the description against the controller's route table. POST /api/scenarios validates a scenario and returns a version ID. POST /api/runs returns 202 and a run ID; GET /api/runs lists runs newest first with keyset paging. GET /api/runs/{id} returns status; GET /api/runs/{id}/events retrieves events. POST /api/runs/{id}/cancel cancels execution. POST /api/runs/{id}/reduce starts reduction and GET /api/reductions/{id} returns its state. GET /api/versions/{id} returns a scenario version. GET /api/runs/{id}/export exports a result.

Run creation uses an idempotency key: repeating a POST does not create a second run. A busy testbed returns 409 for another run. JSON uses schema_version=1. Errors include code, message, field and correlation_id.

The controller also exposes /healthz, /readyz (which checks both databases and the proxy) and /metrics in the Prometheus text format. The controller–proxy control plane (activate, settle, finish, abort, describe routes and event ingestion) uses gRPC contracts in proto/, checked in CI with buf lint and buf breaking.

## Dependency rules under ADR 005

Status: proposed after the literature review (14 October 2026) and reviewed by the team on 11 December 2026; the supervisor has not reviewed it. Implementation status: the shared validation by explicit preconditions and the sequential baseline are implemented; ordering by observed relationships is not.

The initial use of “dependency” was too broad. Observing B after A does not prove that B is impossible without A. Removing an intervention can expose a different execution path. Pruning a candidate on that basis may hide a smaller reproducible failure.

Explicit preconditions are part of the scenario contract (depends_on): B is permitted only after A. The validator checks them identically for all algorithms. Observed relationships come from a particular trace and may prioritize candidates, but do not establish impossibility.

The experimental variant changes the order in which blocks are tested for removal while retaining the same validation as ddmin. Ties use stable ID order. A proposed heuristic first tests blocks weakly connected to events associated with the business invariant. Graph proximity is not proof of causality. The scoring formula must be fixed before the main experiment; tuning scenarios must not be included in the evaluation set. The implemented dependency_aware algorithm does not yet use observed relationships: it orders candidates by the explicit depends_on graph only.

Iterative deletion removes one intervention at a time and restarts the pass after an accepted removal. This baseline establishes whether added complexity is justified. All algorithms share the runner, oracle, cache and confirmation budget.

Correctness checks cover B occurring after A but also being possible without A; an explicit B-requires-A contract; a candidate causing a different invariant; equal graph scores; and a budget exhausted during confirmation. In the last case the candidate is not confirmed. The research concerns ordering cost, not an unfair comparison against a baseline lacking required validation. A null or negative effect remains valid.

The platform provides no full determinism of OS execution, threads or clocks. Results on the demonstration testbed do not establish applicability to arbitrary distributed systems.

Figures 1 and 2 were drawn for the first pre-defense (14 October 2026) and are labeled as the proposed architecture. The system boundary and the use cases they show have not changed; they do not show the gRPC traffic added by FR15 or the CLI. Figure 3 was redrawn for architecture v2 on 11 December 2026.

## System context

![Figure 1 — System context](../diagrams/en/01-context.png)

## Use cases

![Figure 2 — Use cases](../diagrams/en/02-use-cases.png)

## Platform components

![Figure 3 — Platform components](../diagrams/en/03-components.png)

# 8 User interface and usage scenarios

The first UX mockup (prototype/index.html, October 2026) uses synthetic data and is not connected to a backend. The implemented web UI (web/, React 18 and TypeScript) talks to the controller and replaced the mockup for all real work. Its visual design is described in web/DESIGN.md.

| Step | Engineer action | Displayed result |
|---|---|---|
| 1 | Load a scenario and start a run | Run status and the HTTP or gRPC events |
| 2 | Open an event on the timeline | Selector, intervention, parent event and invariant ID |
| 3 | Start reduction | Original and reduced intervention sets, runs used and stop reason |
| 4 | Compare with a fixed version | Separate outcomes for both versions; no "fixed" conclusion before 3 runs |
| 5 | Export | JSON with the scenario configuration, outcome and event references |

The UI covers the states of the product: an empty list, validation errors, execution, cancellation, the original violation, another failure, infrastructure error, an inapplicable scenario and an exhausted budget. FR10–FR12 were accepted in a review on the live stand (docs/reviews/DEMO-53); the 390 px and 1024 px layouts were checked.

For usability validation (NFR05), a participant investigates duplicate charging, reduces the scenario and exports a result without explanation of the controls. Completion time, mistakes, unclear wording and requests for help are recorded. Five participants took part in sessions dated 7–12 December 2026. Four finished without hints and one needed a hint, which meets the NFR05 target. The median time from the start to the export was 235 s. One participant did not understand at first where to look for the cause of the violation. Five sessions check the target but do not give a statistical usability estimate, and the 390 px window, keyboard and contrast were not checked.

# 9 Experimental evaluation

The protocol in this section was written before the implementation (14 October 2026) and has not been rewritten. The results are added in separate subsections. Synthetic UX values are not used as experimental results.

## Research question and hypotheses

Does ordering candidates using observed relationships reduce failure scenario reduction cost while preserving the same violation, compared with ordinary ddmin?

H1: relationship-based prioritization reduces the number of executions needed to obtain a confirmed result. H2: the final reproduction rate is no more than 10 percentage points below the baseline. These are hypotheses, not established advantages.

## Scenario set

Six scenarios are planned: response loss after payment; repeated inventory reservation after timeout; inventory failure after successful payment; delay exceeding retry timeout; two independent failures; and a dependent chain of three interventions. Each requires faulty and fixed versions, an invariant ID and a fixed seed. Include scenarios that are not designed to favor the proposed method. A scenario that does not expose a failure is reported as a negative result.

## Comparison conditions

All algorithms use the same image digests, seed, CPU/RAM limits, workload, oracle, full initial candidate, operation ordering and budget of 100 executions or 10 minutes. Reset precedes each candidate. Three confirmation executions count toward the budget. Record both execution count and elapsed time.

Alternate baseline and variant order. Perform 10 independent reduction trials per scenario for each of ordinary ddmin, iterative deletion and the proposed variant. Record OS, software versions and background processes. The scenario is the unit of analysis; nested executions are not independent observations.

## Metrics

- Reproducibility: ORIGINAL_FAILURE occurrences out of 30 replays of the best scenario, with a 95% Wilson confidence interval. Report INFRA_ERROR and TIMEOUT separately rather than silently excluding them.
- Size: interventions before and after reduction, and fraction removed. Do not label the result a global minimum.
- Cost: all executions, confirmations, rejected invalid candidates, reset time and total elapsed time.
- Budget: frequency of budget exhaustion. Do not replace incomplete outcomes with zero.
- Proxy performance: direct requests versus a proxy without injected faults, using the same 100 requests/s workload for 60 seconds after warm-up; record p50, p95, p99 and errors.

For each scenario, present the median and range over 10 trials. Report paired differences and bootstrap confidence intervals where the number of scenarios supports them. With only six scenarios, conclusions are preliminary and generalization is limited. Include cases where baselines perform better.

## Functional tests and threats to validity

TC-FR01–15 and TC-NFR01–06 follow the requirements in Section 6. Negative cases include ambiguous selectors, dependency cycles, failed reset, a different invariant, a missing container, cancellation, exhausted budgets, modified seed data and secret headers. None should be incorrectly counted as successful replay.

Threats include a small testbed, deliberately introduced defects, machine variability, subjective dependency selection and oracle errors. Mitigations are a predefined scenario set, versioned protocols, raw logs, independent oracle review and at least one external pilot. Results from other publications must remain separate from our measurements. Scenario validation and cache rules are identical across all reduction methods.

## Results: reproducibility of S1 (NFR03)

The campaign nfr03-s1 replayed scenario S1 (response loss after payment) 30 times without reduction on 9 December 2026 (local time). Evidence: tests/experiment/evidence/nfr03-s1/; source commit 1ba464b11ed000364fba89b58d47906aa29d9da9, clean tree, every image built from that revision.

| Planned | Completed | ORIGINAL_FAILURE | Other outcomes | Rate | Wilson 95% CI |
|---|---|---|---|---|---|
| 30 | 30 | 30 | 0 (PASS, OTHER_FAILURE, TIMEOUT, INAPPLICABLE, INFRA_ERROR, CANCELLED all 0) | 100% | 0.886–1.000 |

The NFR03 threshold of at least 27 of 30 is met. Every run reported "payment_exactly_once violated: expected 1, actual 2". The threshold concerns the observed count; it does not prove that the probability of reproduction is at least 90% with 95% confidence, since the lower Wilson bound is 0.886. The replays are consecutive runs of one scenario on one machine, so the interval says nothing about other machines, load or scenarios.

## Results: comparison campaign S1–S6

The campaign compare-s1-s6 ran six scenarios × three algorithms (ddmin, dependency_aware, sequential) × 10 trials = 180 reduction trials on 9 December 2026. Every accepted set was then replayed 10 times. Evidence: tests/experiment/evidence/compare-s1-s6/; tests/results.csv is its projection. Source commit 1284efd174ebfb495ec492d9f5ad8c363da76105, clean tree, image provenance matching.

All 180 trials completed with no infrastructure error, interruption or timeout. Every trial ended with stop reason minimal and a confirmed result; no budget was exhausted. Every accepted set reproduced ORIGINAL_FAILURE in all 10 replays.

| Scenario | Interventions before → after | Runs: ddmin | Runs: dependency_aware | Runs: sequential |
|---|---|---|---|---|
| S1 lost payment response | 1 → 1 | 5 | 5 | 5 |
| S2 repeated reservation after timeout | 3 → 1 | 13 | 13 | 14 |
| S3 inventory error after payment | 3 → 2 | 10 | 10 | 12 |
| S4 delay longer than retry timeout | 3 → 1 | 13 | 13 | 14 |
| S5 two independent failures | 4 → 1 | 13 | 13 | 19 |
| S6 dependent chain of three | 3 → 3 | 6 | 6 | 5 |

Runs are all executions of a reduction, including confirmations, as counted against the 100-run budget. Within each cell all 10 trials gave the same number of runs and the same final set, so the median equals the range.

Observations:

1. The stand and the demo SUT are deterministic, so the 10 trials per cell show no run-to-run variability. The scenario (6), not the trial, is the unit of analysis.
2. ddmin and dependency_aware gave identical results in all six scenarios, including S6, where explicit depends_on exists. In this setting candidate ordering did not change the cost.
3. sequential cost more runs than ddmin on S2–S5, the same on S1, and fewer on S6 (5 against 6). The baseline is better on S6.
4. The minimum is not unique: on S5, ddmin and dependency_aware kept the payment-response fault, sequential the reservation-response fault. Both results are 1-minimal; neither is claimed to be a global minimum.
5. On S6 all three interventions remain, because the explicit preconditions make a candidate without the first one invalid.
6. Wall time is dominated by the injected delays: about 43 seconds per reduction on S2 and S4, 0.4–1.3 seconds on the others. These times are not a performance benchmark.

Interpretation for the hypotheses. H1: no advantage of dependency_aware over ddmin was observed; however, the mechanism H1 is about (ordering by observed relationships, ADR-005) is not implemented, so H1 has not been tested. H2: the observed reproduction rate of 180 of 180 for all algorithms is consistent with the hypothesis; no formal statistical test was done.

Campaign choices, reviewed and accepted by the team on 11 December 2026: three algorithms; replay policy per accepted set with 10 replays; a parent that does not reproduce is recorded only (this never happened); the results.csv column mapping; and the S2–S6 definitions in tests/experiment/scenarios/.

Limitations. One host (Windows 11, Docker Desktop), one stand and one campaign; the harness did not record a host process snapshot on Windows. Six scenarios with at most four interventions each. No fixed version of each scenario exists yet, so the FR11-style comparison of a faulty and a fixed version is not part of this campaign. The session stopped once after trial 19 because an unrelated untracked file appeared in the repository; the same configuration was resumed and no trial was repeated or replaced.

## Results: proxy overhead (NFR04)

The tool in tests/overhead sends 100 requests/s for 60 seconds after a 5-second warm-up, directly and through the proxy, on the same open-loop schedule.

| Date and path | Direct p95 | Through the proxy p95 | Added p95 | Errors |
|---|---|---|---|---|
| 3 Dec 2026, HTTP | 1.570 ms | 7.472 ms | 5.9 ms | 0 of 6000 + 6000 |
| 11 Dec 2026, HTTP | 2.046 ms | 6.312 ms | 4.266 ms | 0 of 6000 + 6000 |
| 11 Dec 2026, unary gRPC | 2.570 ms | 6.858 ms | 4.288 ms | 0 of 6000 + 6000 |

All three runs meet the 20 ms target. Limitations: one machine and one 60-second window per run; the HTTP path uses a health endpoint rather than a business endpoint; the Docker Desktop network layer is part of both paths; the difference of percentiles is reported, not a percentile of paired differences; streaming gRPC is not measured.

## Experiment on post-operation response loss

The experiment is designed but not yet executed. It tests which duplicate-side-effect defects are exposed by losing a response after upstream completion compared with injecting an error before the call. The comparison is grounded in the model described in S01 Section 3.1, not a claim about all chaos tools.

The orders service calls payments POST /charge and retries once after a network error. BUG does not enforce idempotency. FIX retains and reuses an idempotency key, and payments guarantees one charge per key. Reset restores an empty payment ledger. Inventory remains available throughout this experiment.

| Mode | Intervention timing | Expected check rather than measured result |
|---|---|---|
| CONTROL | No fault | One successful charge |
| PRE | Error before the first request is forwarded to payments | First attempt does not change the ledger; check the effect of retry |
| POST | payments completes its write, then the first response is lost | Check whether retry creates a second charge |

Use the same checkout, amount, retry policy, reset and oracle in every mode. Compare BUG and FIX in all three modes, with 30 runs per cell. Do not transfer mockup numbers into results.

The oracle checks confirmed charges per checkout_id, operation-key uniqueness and the final outcome. ORIGINAL_FAILURE means more than one charge for the original invariant. Zero charges after a failed checkout is a different outcome. For FIX, HTTP 200 alone is insufficient; the ledger must also pass validation.

Record upstream commit → proxy drop → retry ordering. Without evidence of commit, classify a POST run as invalid. A simple HTTP 503 before upstream execution does not model POST.

If POST exposes BUG while PRE does not, the result supports the advantage of that fault model for that scenario class. It does not establish superiority of the entire platform over Reynard or other products. If both models detect the defect, report the absence of the hypothesized distinction.

# 10 Team plan and risks

Ownership of modules follows the roles in Section 1. Each owner must personally review and be able to explain the materials of their module.

| Period | Milestone | State on 11 December 2026 |
|---|---|---|
| October 2026 | Proposal, literature, requirements, architecture, mockup; first pre-defense package (tag pre-defense-1) | Done |
| November 2026 | Backend and Docker stand, web UI, runner/oracle/reducer fixes after cross-review | Done |
| Early December 2026 | Proxy and environment pinning, isolation between runs, CLI, live TIMEOUT, overhead measurement | Done |
| 9 December 2026 | NFR03 series and the comparison campaign S1–S6 | Done |
| 10–11 December 2026 | Architecture v2, gRPC fault injection, CI for unit, contract and integration tests; team review | Done |
| Next | ADR-005 observed-link ordering, fixed scenario versions, supervisor review, PRE/POST experiment | Open |

## Ownership and peer review

Tamerlan owns architecture, proxy, scheduling and integration; Aldiyar reviews this work. Aldiyar owns reset, assertions, reducers and evaluation; Tamerlan reviews it. Askhat owns the interface, timeline, accessibility and presentation; Tamerlan reviews it, with Aldiyar joining UX review. Changes go through pull requests to main; CI runs the Go unit tests, the contract checks, the web tests and the integration suite on every pull request. On 11 December 2026, Aldiyar Gaisa and Askhat Rakhmetollayev reviewed the code on main, the experiment evidence and the campaign decisions and raised no objections (VERIFICATION.md).

| Risk | Likelihood and impact | Early indicator | Mitigation and owner | State on 11 December 2026 |
|---|---|---|---|---|
| Unstable replay | High / high | Fewer than 27 successful replays out of 30 | Reduce concurrency and fix the seed; Tamerlan | Not observed on S1 (30/30) |
| Incorrect oracle | Medium / high | OTHER_FAILURE accepted as original | Independent assertion review; Aldiyar | Covered by oracle tests and the team review |
| Existing tool covers the contribution | High / medium | Matching method in S01, S03 or S09 | Refine the experimental contribution; whole team | Open; H1 not yet tested |
| Interviews delayed | Medium / high | Fewer than three interviews | Contact more engineers and report the evidence gap; Askhat | Happened on 11 December (1 of 3–5); 4 records by 28 December |
| Excessive scope | High / high | Must requirements remain incomplete | Drop FR13/FR14 and retain sequential HTTP testing; Tamerlan | Must requirements done |
| Reset or containers hang | Medium / medium | Time limits exceeded | Timeout and run-owned cleanup; Aldiyar | Settle window and run fence implemented |
| Sensitive logs exposed | Low / high | Body or token appears in export | Field allowlist and masking tests; Tamerlan | Events carry no headers or bodies |

# 11 Supervisor review

Arailym Orazova, Senior-Lecturer, School of Software Engineering, Astana IT University. Contact: arailym.orazova@astanait.edu.kz.

Feedback and approval have not yet been received. This report is not an approval statement by the supervisor.

## Proposed meeting agenda

1. Review the exact title in three languages and the MVP scope, including the additions after the first pre-defense (FR13–FR15).
2. Discuss the contribution relative to Reynard, Filibuster and DEMi.
3. Review the first campaign, the null result of dependency_aware against ddmin, and whether to implement the observed-link ordering (ADR-005) or to reformulate H1.
4. Agree on individual contributions, deadlines and acceptance conditions.
5. Record comments and the next checkpoint.

| Date | Supervisor comment | Team response | Owner | Change reference | Confirmed |
|---|---|---|---|---|---|
| Pending | Awaiting the actual discussion | Pending | Pending | Pending | No |

After the meeting, the team will attach a record of comments approved for disclosure. No signature, date or consent is fabricated.

# 12 Readiness and team actions

| Requirement | Prepared material | Remaining work |
|---|---|---|
| Project proposal | Proposal and scope; reviewed by the team | Supervisor's approval |
| Practical relevance | Interview guide; records INT-01 to INT-04 | Decide on the open points raised by the interviews; complete INT-02 |
| At least 12 sources and 8 scientific papers | 23 entries, including 9 scientific papers | Full text of S03 |
| 3–5 alternatives and 6–10 criteria | Five systems and ten criteria | Practically investigate disputed NC entries |
| At least three technology decisions | Four decisions with two alternatives each; ADR-005 to ADR-008 | Supervisor's approval |
| Requirements | FR01–15 and NFR01–06; status in Section 6 | — |
| Context, use case and component diagrams | Editable diagrams and exports; the component diagram matches architecture v2 | — |
| User interface | Implemented web UI; first mockup | Check the 390 px window, keyboard and contrast |
| Evaluation | Protocol; NFR03, comparison campaign and overhead results | ADR-005 ordering, fixed scenario versions, PRE/POST experiment |
| Git and YouTrack | GitHub repository and YouTrack project in use | — |
| Team review | Recorded on 11 December 2026 | — |
| Supervisor feedback | Agenda and comment register | Receive feedback and address it |
| Presentation | presentation/Predefense_1.pptx (first pre-defense) and talk notes | Deck for the next defense and a rehearsal |

## Repository and task tracker

Repository: https://github.com/nalrematvonessahk/reproservice. Tracker: YouTrack project DEMO; task IDs in commits and in VERIFICATION.md use the form DEMO-<n>. The PLAN-xx identifiers in planning/backlog.json are the local plan for the first pre-defense, not tracker issue IDs.

Each member commits under their own identity. Work happens on branches and is merged through pull requests to main; CI must pass. Milestones are marked with annotated tags; the first pre-defense package is the tag pre-defense-1. Submitted tags are not moved; corrections go into a new commit and a new agreed tag. Tokens and secrets are not stored in Git.

## Check against the assigned topic list

The supplied Titles of Diploma Projects 2026-27 (for Students)(1).xlsx was checked on 14 October 2026. Fifty sheets and 291 numbered topic records were examined using normalized title comparison and Russian/English keyword searches. No exact match was found. This concerns the supplied version only and is neither official university approval nor proof of worldwide uniqueness.

| Lecturer sheet and row | Nearby topic in English | Difference |
|---|---|---|
| Қожахмет Жақсылық Ерданұлы / 7 | Distributed messaging and low-latency voice platform using event-driven microservices | Microservices are the architecture of a communication product; our product tests interservice failures. |
| Оспанов Алмас Даулетыярович / 7 | Automatic test-case generation from requirements using a local language model | It generates tests from documents; our work controls HTTP interventions and reduces a failure scenario. |
| Өмірзақ Ислам Аманжолұлы / 6 | Automated API contract testing with boundary payload generation from OpenAPI/Swagger | It checks contracts and generates inputs; our focus is retries, fault timing and business invariants. |
| Шутеева Гулнур Сериковна / 3 | Dashboard for automated testing results | It displays results; our main contribution concerns execution control and reduction. |

Lecturer names retain the spelling used in the source workbook. The school and supervisor decide whether the topic is acceptable and sufficiently distinct. Repeat the check if the list changes.

## Evidence still needed

| Action | What to provide |
|---|---|
| Complete record INT-02 | Date of the live conversation and consent to a follow-up |
| Obtain supervisor feedback | Comments on title, scope, experiment and roles, plus the team's response to each |
| Implement and evaluate the ADR-005 ordering, or reformulate H1 with the supervisor | A new campaign under the same protocol |
| Add fixed versions of S2–S6 and run the PRE/POST experiment | Recorded campaigns in tests/experiment/evidence/ |

# 13 References

S identifies scientific publications, D product sources and T technical documentation. Electronic sources were accessed on 14 October 2026. The review depth is stated to distinguish full-text checks from abstract-level review. For continuously updated documentation, 2026 refers to the consultation year.

[S01] D. Flipse, H. Simsek, J. Decouchant, B. Kulahcioglu Ozkan. Automated Network-Level Fault Injection Testing of Microservice Architectures. ICSE 2026, pp. 3886–3897. 2026. https://research.tudelft.nl/en/publications/automated-network-level-fault-injection-testing-of-microservice-a/ Reviewed: full-text Sections 3.1–3.5, 4 and 5.4; README.

[S02] C. S. Meiklejohn, A. Estrada, Y. Song, H. Miller, R. Padhye. Service-Level Fault Injection Testing. ACM Symposium on Cloud Computing. 2021. https://christophermeiklejohn.com/publications/filibuster-socc-2021.pdf Reviewed: full-text Sections 3.1.2–3.1.4 and 4, Algorithm 1.

[S03] X. Zhou, X. Peng, T. Xie, J. Sun, C. Ji, W. Li, D. Ding. Delta debugging microservice systems with parallel optimization. IEEE Transactions on Services Computing 15(1), pp. 16–29. 2022. https://ink.library.smu.edu.sg/sis_research/4844/ Reviewed: abstract and university bibliographic record.

[S04] W. Feng, Q. Pei, Y. Gao, D. Wang, W. Dou, J. Wei, Z. Liang, Z. Long. FaultFuzz: A Coverage Guided Fault Injection Tool for Distributed Systems. ICSE Companion 2024. 2024. https://wsdou.github.io/papers/2024-icse-faultfuzz.pdf Reviewed: open full text.

[S05] J. Pan, H. Wu, T. Leesatapornwongsa, S. Nath, P. Huang. Efficient Reproduction of Fault-Induced Failures in Distributed Systems with Feedback-Driven Fault Injection. ACM SOSP 2024. 2024. https://www.microsoft.com/en-us/research/publication/feedback-driven-fault-injection-efficiently-reproducing-fault-induced-failures/ Reviewed: author abstract and bibliographic record.

[S06] H. Wu, J. Pan, P. Huang. Efficient Exposure of Partial Failure Bugs in Distributed Systems with Inferred Abstract States. USENIX NSDI 2024. 2024. https://www.usenix.org/conference/nsdi24/presentation/wu-haoze Reviewed: conference abstract.

[S07] Y. Chen, F. Ma, Y. Zhou, Z. Yan, Y. Jiang. CAFault: Enhance Fault Injection Technique in Practical Distributed Systems via Abundant Fault-Dependent Configurations. USENIX ATC 2025. 2025. https://www.usenix.org/conference/atc25/presentation/chen-yuanliang Reviewed: conference abstract.

[S08] M. Assad, C. S. Meiklejohn, H. Miller, S. Krusche. Can My Microservice Tolerate an Unreliable Database? Resilience Testing with Fault Injection and Visualization. ICSE Companion 2024, pp. 54–58. 2024. https://arxiv.org/abs/2404.01886 Reviewed: author abstract; publication verified through TUM.

[S09] C. Scott, A. Panda, V. Brajkovic, G. Necula, A. Krishnamurthy, S. Shenker. Minimizing Faulty Executions of Distributed Systems. USENIX NSDI 2016, pp. 291–309. 2016. https://www.usenix.org/conference/nsdi16/technical-sessions/presentation/scott Reviewed: full-text Sections 2.3, 3.2.1 and 4.1–4.2.

[D01] Reynard contributors. Reynard README. Official repository. 2026. https://github.com/reynard-testing/reynard Reviewed: README.

[D02] Filibuster. Filibuster. Official website. 2026. https://www.filibuster.cloud/ Reviewed: official website.

[D03] Antithesis. Antithesis platform. Official website. 2026. https://antithesis.com/product/ Reviewed: platform description.

[D04] Chaos Mesh. Chaos Mesh Overview. Official documentation. 2026. https://chaos-mesh.org/docs/ Reviewed: overview.

[D05] Keploy. Keploy documentation. Official documentation. 2026. https://keploy.io/docs/ Reviewed: overview.

[T01] Docker. Docker Compose. Official documentation. 2026. https://docs.docker.com/compose/ Reviewed: overview.

[T02] The Go Authors. Go documentation. Official documentation. 2026. https://go.dev/doc/ Reviewed: overview.

[T03] Python Software Foundation. asyncio. Official documentation. 2026. https://docs.python.org/3/library/asyncio.html Reviewed: overview.

[T04] PostgreSQL Global Development Group. What is PostgreSQL. Official documentation. 2026. https://www.postgresql.org/docs/current/intro-whatis.html Reviewed: overview.

[T05] SQLite. SQLite Is Serverless. Official documentation. 2026. https://www.sqlite.org/serverless.html Reviewed: overview.

[T06] W3C. Trace Context. W3C Recommendation. 2021. https://www.w3.org/TR/trace-context/ Reviewed: specification.

[T07] React. Quick Start. Official documentation. 2026. https://react.dev/learn Reviewed: overview.

[T08] Vue.js. Introduction. Official documentation. 2026. https://vuejs.org/guide/introduction.html Reviewed: overview.

[T09] JetBrains. Create an Issue. YouTrack Developer Portal. 2026. https://www.jetbrains.com/help/youtrack/devportal/api-howto-create-issue.html Reviewed: REST API guide.

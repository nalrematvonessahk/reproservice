# Requirements and acceptance

Version 0.1, design requirements, written before the interviews and the supervisor's check. Must — mandatory MVP; Should — after Must; Could — extension. Numeric thresholds are targets, not results. For each row the test TC-<ID> is defined by its criterion; the protocol keeps the conditions and the evidence.

On 29 December 2026 the requirements were compared with the interview records INT-01 to INT-04 (02-user-research.md). No requirement was changed. Open points for a team decision: the scenario fields `invariant_id` and the selectors are hard to understand and the walkthrough is long (INT-01, INT-04); the check of a fixed version is unclear (INT-03); the connection pool failure (INT-03) and the `null` response field (INT-04) are outside the fault types of FR04 and FR05.

| ID | Priority | Requirement | Acceptance criterion | Owner |
|---|---|---|---|---|
| FR01 | Must | Import a scenario | Valid JSON is accepted; an unknown action and a missing selector are rejected before the run. | Tamerlan |
| FR02 | Must | Reset the stand | Before every candidate the seed and the isolated DB are restored; if the reset fails, the run does not start. | Aldiyar |
| FR03 | Must | Match an HTTP event | operation/service/method/path/attempt give one match; zero or several → INAPPLICABLE. | Tamerlan |
| FR04 | Must | Inject a delay and an HTTP error | The delay and the code match the scenario; the error is synthesised before the request is sent upstream; the action is recorded in the journal. | Tamerlan |
| FR05 | Must | Lose a successful response | Upstream completes the operation, then the downstream connection is closed without passing the response; the journal keeps both events. | Tamerlan |
| FR06 | Must | Check an invariant | The API/SQL check returns the violation ID, the expected and the actual value; an infrastructure failure does not count as a violation. | Aldiyar |
| FR07 | Must | Replay a saved scenario | Digest, seed, timeouts and selector are saved; an environment mismatch blocks the run until a new version is created explicitly. | Tamerlan |
| FR08 | Must | Reduce the interventions | ddmin, sequential removal and the prioritised variant get the same scenario, validation and budget; the result keeps the original invariant ID. | Aldiyar |
| FR09 | Must | Stop a run | Cancel stops new candidates, releases the resources and records CANCELLED, not PASS. | Aldiyar |
| FR10 | Must | Show the history and the timeline | Filters by service and event type; the selected event reveals the selector and the intervention result. | Askhat |
| FR11 | Must | Compare versions | For the original and the fixed version the digest, the same seed/scenario and separate results are shown; no "fixed" conclusion without replays. | Askhat |
| FR12 | Must | Export the result | The JSON contains schema_version, the configuration, outcome and links to the events; secret headers are absent. | Askhat |
| FR13 | Should | Control the order of requests | Dependencies form a DAG; a cycle is rejected; release is allowed only after the predecessor has executed. | Tamerlan |
| FR14 | Could | Run from CI | The CLI returns different exit codes for PASS, a violation and an infrastructure error. | Aldiyar |
| FR15 | Should | Inject faults into unary gRPC calls | A unary gRPC call between services is matched by the same selector (method `POST`, path `/package.Service/Method`); delay, `grpc_error` (a non-OK gRPC code, synthesized before upstream) and `drop_response_after_success` (the stream is reset after a call that returned OK) are applied and journaled with the gRPC status; an HTTP-only action on a gRPC target, or the reverse, is refused before the run reaches the system. Added 11 Dec 2026; reviewed by the team on 11 Dec 2026, not yet by the supervisor. | Tamerlan |
| NFR01 | Must | Isolation | The API listens on localhost; the test network is separated; arbitrary compose/SQL from the UI is not executed. | Tamerlan |
| NFR02 | Must | Confidentiality | Authorization/Cookie/Set-Cookie are masked; a control secret is absent from the JSON and the logs. | Tamerlan |
| NFR03 | Must | Reproducibility | Target: ≥27 of 30 replays of a supported scenario give the original invariant ID; the rate and the confidence interval are published. | Aldiyar |
| NFR04 | Should | Overhead | Target: p95 of the proxy's added latency without a fault ≤20 ms at 100 req/s on the described stand; the report keeps the machine specification. | Tamerlan |
| NFR05 | Must | Usability | Target: 4 of 5 representative users open a scenario, find the violation and export the result within 5 minutes without hints. | Askhat |
| NFR06 | Must | Resource limits | A budget of 100 runs, including confirmations, or 10 minutes per reduction; the first limit reached ends it with an explicit BUDGET_EXHAUSTED. | Aldiyar |

# Talk preparation

Plan: 8–10 minutes, then questions. The detailed notes and links are in the speaker notes of the PPTX. The slide plan below is the one of the first pre-defense deck (`Predefense_1.pptx`); the answers are updated to the state of 11 December 2026. Before the defense, update the statuses after the real interviews and the meeting with the supervisor.

| Slides | Speaker | Point | Time |
|---|---|---|---|
| 1–4 | Tamerlan | Problem, users, process, analogues | 2 minutes |
| 5 | Aldiyar | Research question and baseline | 1 minute |
| 6–7 | Tamerlan | Scope and architecture | 1.5 minutes |
| 8 | Aldiyar | Oracle and outcome classification | 1 minute |
| 9 | Askhat | UI demonstration | 1.5 minutes |
| 10 | Aldiyar | Experiment and metrics | 1 minute |
| 11–12 | Everyone | Responsibilities, status, next steps | 1 minute |

## Committee questions and substantive answers

**What is new?** Fault injection and reduction by themselves are not new. We test a specific variant of reducing interventions with candidates prioritised by observed links under a bounded budget. On our six scenarios no advantage over ddmin was observed, and the observed-link ordering (ADR-005) is not implemented, so H1 remains untested for that mechanism; we report this as it is. Scientific novelty would need a check of the full body of work.

**Why not just Reynard?** It is close and has to be studied in practice. Our scope is centred on saving one business failure, reducing it and checking the fix. If the required functionality already exists, we refine the contribution or use the existing tool as a base; we do not hide the overlap.

**Why not Antithesis?** It gives much deeper control of execution. We study a bounded local HTTP stand. We do not claim equal determinism or a price advantage without an actual comparison.

**What does reproducibility mean?** A replay gives the same invariant ID with a pinned initial state and versions. Full OS-level determinism is not promised. We measure the share of successful replays and show it together with the errors: NFR03 on S1 gave 30/30, Wilson 95% 0.886–1.000.

**Why is a failing test not enough?** A new candidate can fail for another reason. The oracle distinguishes the original violation, another error and an infrastructure problem. Only the first outcome allows a reduction to be accepted.

**What is reduced?** The set of interventions: delays, errors and lost responses. Business requests and the initial state are not removed arbitrarily.

**Is a minimal scenario guaranteed?** A global minimum is not guaranteed. At the limit the best confirmed scenario is returned. The term 1-minimal is used only after all single removals have been checked under the defined conditions.

**Where is the evidence of demand?** The literature and four interview records (INT-01 to INT-04; INT-02 is partial). They show that the problem occurs in the participants' work; four people do not establish market demand. Only part of the described failures matches our fault types.

**What already works?** The platform: the proxy (HTTP and unary gRPC), the controller, reset, the oracle, three reduction algorithms, the CLI for CI and the web UI, on three demo systems. The DEMO-50 campaign (180/180 trials) and the NFR03 series are recorded in `tests/experiment/evidence/`. The usability pilot (NFR05) with five participants met the target: 4 of 5 finished without hints. The 390 px window, keyboard and contrast were not checked.

**How was the work divided?** Tamerlan — proxy/controller; Aldiyar — reset/oracle/reducers; Askhat — UI/timeline. The actual work is confirmed by personal tasks, PRs and reviews, not only by a slide.

**Why lose the response after the payment when you could return 503?** In the first case the operation may already have changed the ledger; in the second it has not run yet. These situations give different conditions for the retry. We prepared a separate PRE/POST protocol; its result cannot be announced before real runs.

**Is this topic already on the supervisors' list?** In the provided version of the table: 50 sheets and 291 records, no exact match. Four close areas are compared in docs/16-topic-check.md. This does not replace the school's decision and does not prove scientific uniqueness.

# Need validation: interviews and evidence register

Status on 28 December 2026: four records have been received (INT-01 to INT-04); INT-02 is still partial and INT-05 is not filled. The minimum of three discussions has been reached. INT-01, INT-02 and INT-03 personally investigate inter-service failures, INT-04 does the initial triage, so the condition of at least two such interviewees is met. The records show that the problem occurs in the participants' work; four people do not establish market demand. Target: 3–5 discussions with backend/QA/platform engineers from different teams; at least two interviewees must personally investigate inter-service failures.

## Invitation and consent

"We are AITU students researching how to reproduce failures in HTTP microservices. Could we discuss your experience for 20 minutes? We do not need code, customers' personal data or trade secrets. With your consent we will keep anonymised notes for the thesis. Recording the conversation only with separate consent."

## Non-leading questions

1. Recall the last inter-service failure: what happened and how was it found?
2. How did you reproduce it? Which actions did not work?
3. How long did the investigation take? Say how approximate the estimate is.
4. Which tools did you use, and what exactly was missing?
5. What prevents repeating the problem on a local stand?
6. Which checks distinguish the original failure from any other crash?
7. How do you confirm that a fix really works?
8. What restrictions are there on installing a proxy, Docker and on data transfer?
9. Who decides whether such a tool is needed, and what would a pilot require?
10. After discussing the problem, show the mockup: which steps are unclear? Which result is useful and which is superfluous?

Do not ask "did you like our idea?" as evidence of demand. Keep apart the account of a real case, a wish and the team's interpretation.

## Filling in one record

ID INT-01; date; role and experience; system type; consent; contact method (kept private); anonymised quote; the case described; tool used; limitation; FR/NFR requirement; confirmed fact/interpretation; consent to a follow-up. Do not publish contacts or recordings in Git.

## Decision rule

Group the facts by reproduction, investigation cost and adoption constraints. Reference an INT-ID for every scope change. If the need is confirmed by only one team, call it a pilot case. If nobody is ready to install a proxy, reconsider the integration approach before implementing. An absence of demand is also a result.

| Record | Interviewee | Date | Evidence | Status |
|---|---|---|---|---|
| INT-01 | Middle backend developer, 3 years (anonymised) | 2026-12-28 | Answers to questions 1–10 (see the record below) | Received |
| INT-02 | Full-Stack Developer, 2 years of commercial experience (anonymised) | 2026-12-09 (written confirmation; the date of the live interview is not stated) | Written answers prepared in advance and confirmed by the participant; not a verbatim transcript (see the record below) | Received, partial: the date of the live interview and the follow-up consent are not stated |
| INT-03 | Platform engineer, 1 year (anonymised) | 2026-12-28 | Answers to questions 1–10 (see the record below) | Received |
| INT-04 | QA automation engineer, 2 years (anonymised) | 2026-12-28 | Answers to questions 1–10 (see the record below) | Received |
| INT-05 | Not identified | — | — | Optional |

## Records INT-01, INT-03 and INT-04

### Metadata

| Field | INT-01 | INT-03 | INT-04 |
|---|---|---|---|
| Date | 2026-12-28 | 2026-12-28 | 2026-12-28 |
| Role and experience | Middle backend developer, 3 years | Platform engineer, 1 year | QA automation engineer, 2 years |
| System type | Online orders, REST, 8 services | 10+ services in Kubernetes | Customer account area, 5 services |
| Consent to anonymised documentation | Given | Given | Given |
| Consent to a follow-up | Given | Given | Not given |
| Personally investigates failures | Yes | Yes | Partly (initial triage) |

The answers below are a translation of the team's notes, not a verbatim transcript.

### INT-01

1. **Failure.** Two payments were sometimes created for one order. Support noticed it; the team found it in the logs by order ID.
2. **Reproduction.** A delay longer than the client timeout in a payment stub reproduced it. Load alone did not.
3. **Duration.** About two days, about 10 hours of actual work; estimated from memory.
4. **Tools.** Kibana, Postman, WireMock. A single trace ID that shows repeated requests was missing.
5. **Local stand.** The required database state and the real message order are absent.
6. **Original failure.** Two payment records with one order ID and a repeated call after the timeout. A plain HTTP 500 does not count.
7. **Fix check.** An idempotency key was added and the same scenario was run 50 times with no duplicates. Before the fix the runs were not counted; the failure occurred "almost always".
8. **Constraints.** Docker locally is allowed, a proxy only on a test stand, real logs must not leave the company.
9. **Pilot decision.** The team lead. It needs one past incident and a start that takes no more than half an hour.
10. **After the demonstration.** `invariant_id` and selectors were unclear: how to describe one's own rule and fault. The chain from the lost response to the second charge and the database check were useful. The explanations of ddmin and "1-minimal" were superfluous.

### INT-03

1. **Failure.** A burst of 502 responses after a release. A Grafana alert, then traces, led to an exhausted connection pool.
2. **Reproduction.** A load test with a slowed dependency. On a stand with one replica the problem did not appear.
3. **Duration.** 6 hours to the cause according to the incident timeline, then one more day to reproduce.
4. **Tools.** Grafana, Jaeger, k6. The configuration that was active at the time of the failure was missing.
5. **Local stand.** Scale, resource limits, network settings.
6. **Original failure.** Growing wait time for a pool connection together with 502. A response code alone proves nothing.
7. **Fix check.** The same load before and after, then a canary release.
8. **Constraints.** A third-party proxy enters the cluster only after a security review; data does not leave the perimeter.
9. **Pilot decision.** The platform lead and information security. A self-hosted installation and a list of collected data are needed.
10. **After the demonstration.** It was unclear how to check a fixed version of a service, since a run without a fault does not prove the fix. Data reset and the search for a minimal set of faults were useful. The second delay looked artificial, and their failure cannot be repeated here without Kubernetes.

### INT-04

1. **Failure.** The profile page returned 500 because a neighbouring service started to return `null` in a field. Found during regression testing.
2. **Reproduction.** The response was replaced in a mock. The first attempts failed because the test user had the field filled.
3. **Duration.** 3 hours according to ticket comments; fairly accurate.
4. **Tools.** Postman, Allure, logs. A comparison of the response before and after the release was missing.
5. **Local stand.** Test data and differing service versions.
6. **Original failure.** The same `null` field, the same endpoint and the same exception in the stack trace.
7. **Fix check.** The test fails on the old version and passes on the new one, plus a smoke test.
8. **Constraints.** Software is installed on request; personal data is forbidden in tests.
9. **Pilot decision.** The QA lead and the team lead. Instructions and CI support are needed.
10. **After the demonstration.** It was unclear whether the JSON scenario has to be written by hand and where the values come from. The comparison with and without faults and the export for a bug report were useful. 14 steps are too long: the run, the violated rule, the cause and the export would be enough.

### Summary of INT-01, INT-03 and INT-04

| Group | Reported by the participants |
|---|---|
| Reproduction | A delay or a replaced response was needed (INT-01, INT-03, INT-04); load alone did not help (INT-01); database state, test data, versions, scale and network settings get in the way (all three) |
| Investigation cost | About 10 hours of work over two days (INT-01); 6 hours to the cause plus a day to reproduce (INT-03); 3 hours (INT-04) |
| Adoption constraints | A proxy only on a test stand (INT-01) or after a security review (INT-03); data stays inside (INT-01, INT-03); installation on request, no personal data (INT-04) |
| Preliminary feedback | Scenario fields are hard to understand (INT-01, INT-04); the fix check is unclear (INT-03); explanations and the step count are excessive (INT-01, INT-04) |

The team's interpretation: the duplicate payment of INT-01 matches the lost-response and delay classes (FR05, FR04). The failures of INT-03 (connection pool under load) and INT-04 (`null` in a response field) are outside the fault types of FR04 and FR05.

### Mapping to requirements

"Link" means a topical match, not a confirmation of the requirement.

| Observation | Requirement | Link |
|---|---|---|
| Delay above the client timeout produces a duplicate payment (INT-01) | FR04, FR05 | Same failure class |
| Database state and test data (INT-01, INT-04) | FR02 | A source of instability |
| A specific violation, not a status code (all three) | FR06 | The approach agrees |
| Checking the fixed version (INT-03, INT-04) | FR11 | Before/after comparison |
| Export for a bug report (INT-04) | FR12 | Preliminary feedback |
| CI support (INT-04) | FR14 | A pilot condition |
| Unclear scenario fields and long walkthrough (INT-01, INT-04) | FR01, NFR05 | Usability remarks |
| Proxy and data restrictions (INT-01, INT-03) | NFR01, NFR02 | Adoption constraint |

## Record INT-02

### Metadata

| Field | Value |
|---|---|
| ID | INT-02 |
| Date the participant confirmed the written answers | 2026-12-09 |
| Date of the live interview | **Not stated.** The date was not reconstructed or invented; 2026-12-09 is not the date of the live conversation |
| Role and experience | Full-Stack Developer; 2 years of commercial experience |
| System type | Backend integrated with an external API; no further details |
| Consent to anonymised documentation | Given |
| Consent to a follow-up | **Not stated** |
| Contact method | Kept privately, not published in Git. The participant's name is not published |
| Recording of the conversation | Not mentioned; not stored in Git |

### Method

The answers to questions 1–10 were prepared in advance in writing; the participant reviewed and confirmed them on 2026-12-09. This is not a verbatim transcript of a live interview: the wording was edited during preparation and is given below without quotes. Showing the mockup or a demonstration of ReproService, and a usability test, **were not done** (not confirmed). Answer 10 is a preliminary reaction to a description of the idea, not the result of working with the prototype.

### The participant's answers (confirmed by the participant)

1. **Last inter-service failure.** While integrating a backend with an external API there was a problem with request handling. The external service sometimes did not return a response in time, so the user got an error although the operation might have been completed successfully. The problem was found by analysing the backend logs and checking the data in the database.
2. **Reproducing the failure.** They tried repeating the requests in Postman and running the application locally. The failure did not occur on every request, so simply repeating the requests did not give a stable result.
3. **Duration of the investigation.** About 2–3 hours, including log analysis, checking the API and attempts to reproduce. The participant said this is a rough estimate.
4. **Tools used.** Postman, Docker, server logs and Chrome DevTools. What was missing was a way to reproduce automatically the specific network conditions under which the failure occurred.
5. **Limits of local reproduction.** Differences between the local and the production environment, the database state, the service configuration, the availability of external APIs and the request processing time.
6. **Identifying the original failure.** They check not only the HTTP status but also the response body, the logs and the state of the data after the operation. It matters to make sure that the cause of the failure and its consequences match the original problem.
7. **Confirming a fix.** They repeat the actions that used to cause the failure and check the result through the API and the application UI. Where possible they add an automated regression test.
8. **Adoption constraints.** Docker is convenient for local development and testing. Connecting additional tools to production requires approval. Confidential data, authorisation tokens and user data must not be passed to third-party services.
9. **Decision and pilot.** The decision is discussed with the development team and the technical lead. A pilot needs clear documentation, a simple start and a way to try the tool on a small test project without changing the main architecture.
10. **Preliminary feedback on ReproService.** Saving a failure scenario and running it again after a fix looks useful; so does seeing the sequence of requests and the results of the checks. Setting up a scenario should be simple enough and should not require studying the tool's internal architecture in depth. Detailed technical data is better shown separately so as not to overload the main interface.

### Summary by the groups of the decision rule

Every item below is **reported by the participant** unless marked otherwise.

| Group | Reported by the participant |
|---|---|
| Reproduction | The failure was intermittent (not on every request); repeating in Postman and a local run did not give a stable result; differences of environments, DB state, configuration, availability of external APIs and timings get in the way (answers 1, 2, 5) |
| Investigation cost | About 2–3 hours (a rough estimate of one case); automatic reproduction of network conditions was missing (answers 3, 4) |
| Adoption constraints | Connecting tools to production requires approval; confidential data, tokens and user data must not be passed to third-party services; Docker locally is acceptable; the decision is made by the team and the technical lead; a pilot needs documentation, a simple start, a small test project without changing the architecture (answers 8, 9) |
| Checking the original failure and the fix | Status, response body, logs, data state; repeating the actions, checking through the API and UI, a regression test where possible (answers 6, 7) |
| Preliminary feedback | Saving and re-running a scenario, the request sequence and the check results are useful; simple setup; details separate from the main interface (answer 10) |

### The team's interpretations (not facts reported by the participant)

- The case described (the response did not come in time, but the operation may have completed) is close to the "lost successful response" failure class (FR05) and to delays (FR04). The participant did not name this class and did not say it recurs regularly.
- The check "status + body + logs + data" agrees with the idea of an invariant over API/SQL (FR06). This is agreement of approach, not confirmation that the participant would use it.
- The requirement not to pass tokens and user data to third-party services agrees with secret masking (NFR02) and local isolation (NFR01). The participant did not discuss a specific implementation.
- Answer 10 is a reaction to a description of the idea; the mockup was not shown, so it does not replace the NFR05 check.

### Mapping to requirements

The identifiers were checked against `docs/06-requirements.md`. "Link" means a topical match, not a confirmation of the requirement.

| Observation (answer) | Requirement | Link |
|---|---|---|
| Failure caused by an external API timeout (1, 2, 4) | FR04 "Inject a delay and an HTTP error" | Reproducing network conditions |
| The user sees an error, the operation may have completed (1) | FR05 "Lose a successful response" | Team interpretation |
| Checking the status, response, logs and data (6) | FR06 "Check an invariant" | The approach agrees |
| Intermittency, repeating after a fix (2, 7) | FR07 "Replay a saved scenario"; NFR03 "Reproducibility" | A repeatable run is needed |
| DB and environment state (5) | FR02 "Reset the stand" | A source of instability |
| Repeating after a fix (7, 10) | FR11 "Compare versions" | Before/after comparison |
| Regression test (7) | FR14 "Run from CI" (Could) | Optional link |
| Request sequence and check results (10) | FR10 "Show the history and the timeline" | Preliminary feedback |
| Simple scenario setup (9, 10) | FR01 "Import a scenario"; NFR05 "Usability" | Not checked with a user |
| Details separate from the main interface (10) | FR10 | A wish about presentation |
| Docker locally, approval for production, no data transfer (8) | NFR01 "Isolation"; NFR02 "Confidentiality" | Adoption constraint |

### Limitations and gaps of INT-02

- One participant, one team: this is a pilot case, not confirmed market demand. It does not confirm readiness to install a proxy (question 8 was about Docker and data transfer; no answer about the proxy was recorded) and does not change the scope without additional INT-IDs.
- The date of the live interview is not stated; only the date of the written confirmation of the answers is known (2026-12-09).
- Consent to a follow-up is not stated.
- The system type and stack are not specified; the 2–3 hour estimate is approximate and refers to one case.
- No live demonstration or usability test was done.
- The answers were prepared in advance and confirmed by the participant; this is not a transcript.

## Limitations and gaps of INT-01, INT-03 and INT-04

- Whether the participants belong to different teams is not recorded.
- The form of each conversation and the consent to recording are not recorded; no recordings are stored in Git.
- The demonstration was not a usability test and gives no NFR05 measurement.
- Durations are the participants' estimates for one case each.

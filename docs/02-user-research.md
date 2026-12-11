# Need validation: interviews and evidence register

Status: one written, confirmed discussion has been received (INT-02); INT-01 and INT-03 are pending, INT-04 and INT-05 are optional. The minimum of three discussions has not been reached; the condition "at least two interviewees personally investigate inter-service failures" is confirmed by one participant. The literature confirms that the class of problems exists, but not the demand for our product. Target: 3–5 discussions with backend/QA/platform engineers from different teams; at least two interviewees must personally investigate inter-service failures.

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
| INT-01 | Not identified | — | — | Pending |
| INT-02 | Full-Stack Developer, 2 years of commercial experience (anonymised) | 2026-12-09 (written confirmation; the date of the live interview is not stated) | Written answers prepared in advance and confirmed by the participant; not a verbatim transcript (see the record below) | Received, partial: the date of the live interview and the follow-up consent are not stated |
| INT-03 | Not identified | — | — | Pending |
| INT-04 | Not identified | — | — | Optional |
| INT-05 | Not identified | — | — | Optional |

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

### Limitations and gaps

- One participant, one team: this is a pilot case, not confirmed market demand. It does not confirm readiness to install a proxy (question 8 was about Docker and data transfer; no answer about the proxy was recorded) and does not change the scope without additional INT-IDs.
- The date of the live interview is not stated; only the date of the written confirmation of the answers is known (2026-12-09).
- Consent to a follow-up is not stated.
- The system type and stack are not specified; the 2–3 hour estimate is approximate and refers to one case.
- No live demonstration or usability test was done.
- The answers were prepared in advance and confirmed by the participant; this is not a transcript.

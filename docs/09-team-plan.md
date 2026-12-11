# Team plan until 24 October 2026

This is an agreed plan, not a report of the work done. Every owner must check and defend the materials of their area personally.

| Period | Result | Owner | Dependency |
|---|---|---|---|
| 14–15 October | Checked scope, topic, roles, repository and tracker | Tamerlan | Team access |
| 15–18 October | 3–5 interviews, reading the papers and refining the requirements | Whole team | Interviewees' consent |
| 18–20 October | Architecture, oracle, experiment protocol, UX review | Aldiyar / Askhat / Tamerlan | Requirements |
| 21 October | Discussion with the supervisor | Whole team | A real meeting |
| 22 October | Fixes after the feedback, cross-review | Everyone, not the author of their own PR | Remarks |
| 23 October | Rehearsal and check of links/exports | Askhat | Frozen documents |
| 24 October | Agreed package and the tag pre-defense-1 | Tamerlan | Review and team approval |

After the first pre-defense: 2 weeks — stand/proxy; 2 weeks — oracle/replay; 2 weeks — reducer/UI; 2 weeks — experiments and report. This is an effort estimate; the dates of the later defenses must be checked against the university calendar.

## Personal responsibility and mutual review

Tamerlan: architecture, proxy, scheduling, integration. Reviewer — Aldiyar.
Aldiyar: reset, assertions, reducers, experiment. Reviewer — Tamerlan.
Askhat: interface, timeline, accessibility, presentation. Reviewer — Tamerlan; UX check together with Aldiyar.
Everyone takes part in the interviews and in reading the sources. Drafts must not be presented as personally implemented work.

## Risks

| Risk | Probability / impact | Early sign | Action and owner |
|---|---|---|---|
| Unstable replay | High / high | <27/30 replays | Narrow concurrency and pin the seed; Tamerlan |
| Unreliable oracle | Medium / high | OTHER_FAILURE passes as the original | Independent review of the check; Aldiyar |
| An analogue already solves the chosen task | High / medium | A matching method in S01/S03/S09 | Refine the experimental contribution, do not promise uniqueness; everyone |
| No interviews by 18 October | Medium / high | Fewer than 3 consents by 16 October | Widen the pool of engineers, state the gap honestly; Askhat |
| Scope too large | High / high | Must items not finished | Drop FR13/FR14, keep HTTP and a sequential stand; Tamerlan |
| Reset/containers hang | Medium / medium | Limits exceeded | Timeout, cleanup by run ID; Aldiyar |
| Leak of sensitive logs | Low / high | A body/token in the export | An allowlist of fields and a masking test; Tamerlan |

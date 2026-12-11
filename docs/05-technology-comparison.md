# Technology comparison and decisions

The decisions were preliminary, to be confirmed by the supervisor and a short technical pilot. The assessment is qualitative: performance was not measured. Sources T01–T08 and D04; the choice reflects the project's requirements.

| Decision | Alternative 1 | Alternative 2 | Choice and reason | Condition for revisiting |
|---|---|---|---|---|
| Proxy and controller | Go: HTTP library and concurrent operations; the team needs a pilot | Python asyncio: fast prototyping, a familiar stack; a different approach to concurrency | Go for the target MVP. In one process it is convenient to combine HTTP interception and the scheduler; this is an engineering decision, not proof of higher speed | If the technical pilot does not give the required control of responses, revisit before integration |
| Metadata | PostgreSQL: a server, transactions, several clients | SQLite: an embedded DB, a simple local installation | PostgreSQL for the metadata; a separate test DB for the SUT. The experiment data must be isolated from the application state | If the installation overhead gets in the way of the interview pilot, consider SQLite for the metadata |
| Environment | Docker Compose: one local multi-container stand | Kubernetes: cluster orchestration, more setup | Docker Compose fits FR-01 and a single stand. Kubernetes is outside the MVP | Only after a working replay and a real need from users |
| Interface | React + TypeScript: components and static typing | Vue + TypeScript: an alternative component model, Tamerlan's experience with Vue | React + TypeScript tentatively chosen to divide the work; to be confirmed with Askhat/Aldiyar | If the team maintains Vue faster, switching before the UI work does not change the research task |

## ADR 001 Control at the HTTP level

Context: we need to show a response lost after a successful operation while keeping observability. Decision: the proxy completes the request to upstream, records the event, then applies the fault action downstream. Consequence: application-level HTTP faults are tested; OS threads and internal timers are not controlled.

## ADR 002 Scenario identity

A scenario stores the format version, the container digests, the data seed, the timeout/retry parameters, the event selectors, the invariant and the budget. The event key is built from the logical operation, the service, the method, the path and the attempt number. A random trace ID helps to link a trace but is not a stable replay key. If a selector is not matched, the result is INAPPLICABLE.

## ADR 003 Reduction

The unit of removal is an intervention, not an arbitrary network request. Candidates do not change the payload of the main user action. The data is restored before every check. The absence of the original violation, another error, a timeout and a stand error are distinguished. Ordinary ddmin and sequential removal are the baselines; prioritising candidates by observed links is the experimental variant. The mandatory validation is the same. Refinement: ADR-005.

## ADR 004 Storage and access

The control API listens on 127.0.0.1. The proxy and the test services are in an isolated Compose network. Authorisation headers and cookies are excluded from the logs. Connecting an arbitrary Docker socket from the web interface is forbidden; only predefined stands are allowed. The first version is for trusted local users; multi-user access is not implemented.

# Thesis project proposal

**EN:** Development of a Reproducible Testing Platform for Microservices with Interaction Management and Failure Scenario Reduction.

**KZ:** Өзара әрекеттесуді басқару және ақау сценарийлерін қысқарту арқылы микросервистерді қайталанатын тестілеу платформасын әзірлеу.

The working name of the software product is ReproService. It is not a claim that the trademark is unique.

## Team and supervision

SE-2416, Software Engineering, Astana IT University. Tamerlan Khassenov — proxy and event scheduling; Aldiyar Gaisa — environment, checks and scenario reduction; Askhat Rakhmetollayev — interface and visualisation. Arailym Orazova, Senior-Lecturer, School of Software Engineering — supervisor.

## Problem and intended users

After an operation has been executed, a service can lose its response. A retry of the request can charge money again or reserve goods again. The order of messages changes, so an ordinary re-run of a test may not reproduce the failure. The need for controlled testing is supported by studies S01, S02 and S05. Whether particular teams are ready to use our tool is being checked through interviews: four records had been received by 28 December 2026 (INT-02 is partial), which does not establish demand.

Users: a backend developer, a test automation engineer and a platform engineer. The intended customer is the head of development of a team that uses HTTP microservices. The geography of the first pilot is Kazakhstan; the absence of local analogues has not been established.

## Goal and objectives

The goal is to develop and experimentally evaluate a local platform that saves and replays supported scenarios of inter-service failures, reduces the number of interventions and helps to check fixes.

1. Describe the requirements based on the literature, analogues and 3–5 interviews.
2. Define the model of events, interventions, the original violation and the stand state.
3. Implement the HTTP proxy, the orchestration and the replay of a scenario.
4. Add API/SQL checks and scenario reduction.
5. Implement the interface for the event history and the comparison of versions.
6. Measure reproducibility, scenario length and reduction cost against the baseline algorithm.

## MVP scope

In scope: one local Docker Compose stand with orders, payments, inventory; HTTP/JSON; a test PostgreSQL; a request delay, a response lost after the operation was executed, a given HTTP status; sequential experiments; JSON scenarios; an event journal; fixed checks; a simple reducer.

Out of scope: production use, Kubernetes, Kafka/RabbitMQ queues, TLS interception, full control of threads/clocks/randomness, general root-cause search, support for any application without adaptation. A resolution queue for independent HTTP events is an extension after the basic replay.

## Research question

Does reducing the set of HTTP interventions with candidates prioritised by observed links reduce the number of trial runs while keeping the original violation, compared with ordinary ddmin under the same budget?

Main hypothesis: the number of runs decreases without lowering the share of confirmed replays. Null hypothesis: no stable improvement is observed. A negative result is acceptable and must be reflected in the conclusions.

## Expected result and status

The outcome of the thesis: a working platform, reproducible stands, a set of known failures and fixes, a measurement log, documentation and a comparative analysis. As of 14 October, the design materials and a standalone interactive UX mockup were prepared; the proxy, the Docker orchestration and real measurements were not yet implemented, and the mockup used synthetic data.

Status on 11 December 2026: the platform, the stands and the measurements are implemented (README.md, VERIFICATION.md). The ordering by observed links (ADR-005) is not implemented, so the research question is answered only for ddmin, sequential removal and the dependency-aware variant that uses explicit `depends_on`; on the six scenarios ddmin and the dependency-aware variant give the same results.

## Practical value

A shorter time to prepare a repeatable experiment and to check a fix is expected. The business value is checked through interviews and a pilot, not by the existence of a UI or the origin of the product. The commercial model after demand is checked: support and deployment for teams; price and paying demand have not been established yet.

An additional experiment: compare a failure before the operation is executed with a response lost after its successful execution; protocol in tests/POST_COMMIT_EXPERIMENT.md. The exact title of the topic does not change.

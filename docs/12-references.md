# References

Web sources accessed on 14 October 2026. The year 2026 for living documentation means the year of access, not the date of the original release.

## S01

D. Flipse, H. Simsek, J. Decouchant, B. Kulahcioglu Ozkan. **Automated Network-Level Fault Injection Testing of Microservice Architectures**. ICSE 2026, pp. 3886–3897, 2026. DOI: 10.1145/3744916.3773193. 

https://research.tudelft.nl/en/publications/automated-network-level-fault-injection-testing-of-microservice-a/

Use: The main technical analogue; compare on the shared HTTP area and pin the rules for identifying events. Verification level: Publisher's abstract, bibliography and the implementation's README

## S02

C. S. Meiklejohn, A. Estrada, Y. Song, H. Miller, R. Padhye. **Service-Level Fault Injection Testing**. ACM Symposium on Cloud Computing, 2021. 

https://christophermeiklejohn.com/publications/filibuster-socc-2021.pdf

Use: Reuse correctness checks; separate finding a failure from reducing it afterwards. Verification level: Open text of the paper

## S03

X. Zhou, X. Peng, T. Xie, J. Sun, C. Ji, W. Li, D. Ding. **Delta debugging microservice systems with parallel optimization**. IEEE Transactions on Services Computing 15(1), pp. 16–29, 2022. DOI: 10.1109/TSC.2019.2919823. 

https://ink.library.smu.edu.sg/sis_research/4844/

Use: Define the unit of reduction explicitly; run candidates sequentially in the first version. Verification level: Abstract and the university's bibliographic record

## S04

W. Feng, Q. Pei, Y. Gao, D. Wang, W. Dou, J. Wei, Z. Liang, Z. Long. **FaultFuzz: A Coverage Guided Fault Injection Tool for Distributed Systems**. ICSE Companion 2024, 2024. DOI: 10.1145/3639478.3640036. 

https://wsdou.github.io/papers/2024-icse-faultfuzz.pdf

Use: Start with a bounded budget and simple baseline algorithms; leave coverage as an extension. Verification level: Open text of the paper

## S05

J. Pan, H. Wu, T. Leesatapornwongsa, S. Nath, P. Huang. **Efficient Reproduction of Fault-Induced Failures in Distributed Systems with Feedback-Driven Fault Injection**. ACM SOSP 2024, 2024. DOI: 10.1145/3694715.3695979. 

https://www.microsoft.com/en-us/research/publication/feedback-driven-fault-injection-efficiently-reproducing-fault-induced-failures/

Use: Keep the identifier of the original violation; do not count another error as a successful replay. Verification level: Authors' abstract and bibliography

## S06

H. Wu, J. Pan, P. Huang. **Efficient Exposure of Partial Failure Bugs in Distributed Systems with Inferred Abstract States**. USENIX NSDI 2024, 2024. 

https://www.usenix.org/conference/nsdi24/presentation/wu-haoze

Use: Limit the promises to the control of observable inter-service events. Verification level: Conference abstract

## S07

Y. Chen, F. Ma, Y. Zhou, Z. Yan, Y. Jiang. **CAFault: Enhance Fault Injection Technique in Practical Distributed Systems via Abundant Fault-Dependent Configurations**. USENIX ATC 2025, 2025. 

https://www.usenix.org/conference/atc25/presentation/chen-yuanliang

Use: Pin the timeouts, the number of retries, the versions and the checksum of the initial data. Verification level: Conference abstract

## S08

M. Assad, C. S. Meiklejohn, H. Miller, S. Krusche. **Can My Microservice Tolerate an Unreliable Database? Resilience Testing with Fault Injection and Visualization**. ICSE Companion 2024, pp. 54–58, 2024. DOI: 10.1145/3639478.3640021. 

https://arxiv.org/abs/2404.01886

Use: Distinguish injecting DB faults from reading the DB to check a business invariant. Verification level: Authors' abstract; publication confirmed by TUM

## S09

C. Scott, A. Panda, V. Brajkovic, G. Necula, A. Krishnamurthy, S. Shenker. **Minimizing Faulty Executions of Distributed Systems**. USENIX NSDI 2016, pp. 291–309, 2016. 

https://www.usenix.org/conference/nsdi16/technical-sessions/presentation/scott

Use: Do not claim a global minimum; evaluate the quality of the reduction and the budget of re-runs. Verification level: Conference abstract

## D01

Reynard contributors. **Reynard README**. Official repository, 2026. 

https://github.com/reynard-testing/reynard

Use: Comparison criteria and the event contract. Verification level: README.

## D02

Filibuster. **Filibuster**. Official website, 2026. 

https://www.filibuster.cloud/

Use: Comparison of analogues. Verification level: Official website

## D03

Antithesis. **Antithesis platform**. Official website, 2026. 

https://antithesis.com/product/

Use: The boundary between full determinism and HTTP replay. Verification level: Platform description

## D04

Chaos Mesh. **Chaos Mesh Overview**. Official documentation, 2026. 

https://chaos-mesh.org/docs/

Use: Comparison of deployment and orchestration. Verification level: Overview

## D05

Keploy. **Keploy documentation**. Official documentation, 2026. 

https://keploy.io/docs/

Use: Comparison of replay and of scenarios for checking fixes. Verification level: Overview

## T01

Docker. **Docker Compose**. Official documentation, 2026. 

https://docs.docker.com/compose/

Use: Choice of the stand. Verification level: Overview

## T02

The Go Authors. **Go documentation**. Official documentation, 2026. 

https://go.dev/doc/

Use: Choice of the proxy. Verification level: Overview

## T03

Python Software Foundation. **asyncio**. Official documentation, 2026. 

https://docs.python.org/3/library/asyncio.html

Use: Alternative to Go. Verification level: Overview

## T04

PostgreSQL Global Development Group. **What is PostgreSQL**. Official documentation, 2026. 

https://www.postgresql.org/docs/current/intro-whatis.html

Use: Choice of storage. Verification level: Overview

## T05

SQLite. **SQLite Is Serverless**. Official documentation, 2026. 

https://www.sqlite.org/serverless.html

Use: Alternative to PostgreSQL. Verification level: Overview

## T06

W3C. **Trace Context**. W3C Recommendation, 2021. 

https://www.w3.org/TR/trace-context/

Use: Identification and links of events. Verification level: Specification

## T07

React. **Quick Start**. Official documentation, 2026. 

https://react.dev/learn

Use: Choice of the frontend. Verification level: Overview

## T08

Vue.js. **Introduction**. Official documentation, 2026. 

https://vuejs.org/guide/introduction.html

Use: Comparison of frontends. Verification level: Overview

## T09

JetBrains. **Create an Issue**. YouTrack Developer Portal, 2026. 

https://www.jetbrains.com/help/youtrack/devportal/api-howto-create-issue.html

Use: Preparing the transfer of tasks. Verification level: REST API guide.

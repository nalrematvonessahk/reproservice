# Refinements after checking the primary scientific sources

Checked on 14 October 2026. Below are additional conclusions from sections of the full texts. These notes do not show which team member read each source personally.

## S01 — Reynard, ICSE 2026

[Authors' PDF](https://burcuku.github.io/home/assets/pdf/icse26.pdf), §3.1–3.5, §4, §5.4. In the described model the proxy replaces the response with an error and does not send the original request to the target service. The identifier uses the destination, the interface, the payload, the predecessors and a counter; it relies on assumptions about the service's behaviour. Discarding impossible combinations and handling dependencies are already present. Retry reduction has a correctness limitation and is disabled by default.

**Consequence for the project:** distinguish an error before the operation is executed from a response lost after its successful execution. The second case can leave a side effect and cause a retry. This is a specific difference of the planned model from the model of §3.1, but not a proof that such a function is absent from all versions of the tool. A practical check of the current implementation is still needed.

## S02 — Filibuster, SoCC 2021

[Full PDF](https://christophermeiklejohn.com/publications/filibuster-socc-2021.pdf), §3.1.2–3.1.4, §4, Algorithm 1. Replaying a single found counterexample is described directly in the paper. Dynamic reduction reduces the test space, not necessarily the number of interventions in a specific counterexample. The preconditions include deterministic responses and the absence of certain dependencies on previous errors.

**Consequence:** remove failure replay from the list of unique capabilities. Check not only the availability of an endpoint but also that a business invariant holds. Do not carry over reduction guarantees without their preconditions.

## S09 — DEMi, NSDI 2016

[Full PDF](https://www.usenix.org/system/files/conference/nsdi16/nsdi16-paper-scott.pdf), §2.3, §3.2.1, §4.1–4.2. The method links the reduction of external events with a search over schedules of internal events. Message matching takes changing fields into account, and controlling the execution requires instrumentation. The paper distinguishes 1-minimal from a global minimum and explicitly limits its applicability.

**Consequence:** event order and causal information are not a new idea. A mandatory dependency cannot be inferred from one observed order. With insufficient control of the execution, publish the reproduction rate and the causes of unsuccessful replays.

## Adjusting the research contribution

The engineering result to defend: a local tool for a given class of HTTP failures and a reproducible protocol for evaluating it. The research part: a comparison of reduction methods and a separate experiment with an error before the operation against a response lost after the operation. Until implementation and measurement, the advantages remain hypotheses. The claim "nothing like this exists anywhere" is not supported.

S03 remains at the level of the available abstract and bibliographic record; do not treat the details of its algorithm as fully checked. The access depth for the other sources is recorded in references.json.

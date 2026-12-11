# ADR-005: which dependencies may be used during reduction

Status: proposed after the literature check (14 October 2026). Implementation status on 11 December 2026: the shared validation by explicit prerequisites (`depends_on`) and the sequential baseline are implemented for all algorithms; the ordering by observed links is **not** implemented — `dependency_aware` orders candidates only by the explicit `depends_on` graph (`LeafFirstOrder`). Reviewed by the team on 11 December 2026; the supervisor has not reviewed it yet.

## The problem found

In the original plan the word "dependency" was too broad. If in the original run event B happened after A, this does not prove that B is impossible without A. Removing an intervention can open another execution path. Discarding such a candidate unconditionally can hide a shorter reproducible failure.

## Decision

Separate two kinds of links:

1. **An explicit scenario prerequisite:** action B is defined as allowed only after action A has executed. It is set by the scenario contract, checked by the validator and applied the same way in all compared algorithms.
2. **An observed link:** obtained from the original trace. It is used to prioritise candidates but is not a sufficient reason to treat them as impossible.

The baseline is ddmin with a shared check of scenario correctness. The experimental variant is the same check plus choosing the order in which blocks are removed based on observed links. With equal scores, use a stable order of IDs. This design does not create an artificial advantage by leaving the baseline without the mandatory validation.

Draft heuristic: first try to remove the blocks that are weakly linked to the events of the checked business invariant; the link is given by a transparent function over the trace. Do not call closeness in the graph proven causality. Fix the score formula before the main experiment; do not include the results of tuning it on debug scenarios in the final evaluation.

## An additional baseline

Simple sequential removal of one intervention at a time with a repeated pass after an accepted removal. It shows whether a more complex algorithm justifies its cost relative to an understandable engineering solution. All methods use one runner, oracle, cache and the same confirmation budget.

## Correctness checks

- B occurs after A but exists without A: the candidate is not discarded on the basis of one trace.
- B requires A by an explicit contract: the candidate is rejected the same way by all algorithms.
- A candidate causes another invariant ID: not accepted.
- All graph scores are equal: the resulting order is stable.
- The budget ran out during the confirmations: the candidate is not counted as confirmed.

## Consequences

The wording of H1 must be updated: the effect of the candidate order on the cost of reduction, not "skipping what is known to be impossible without a shared validation". A zero or negative effect is possible. This is an acceptable research result.

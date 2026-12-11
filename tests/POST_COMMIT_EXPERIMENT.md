# Experiment: an error before the operation versus a response lost after the operation

Status: designed, not run. No results are filled in in advance.

## Goal

Show which errors of repeated side effects the model of a response lost after the upstream call has completed detects, compared with an error injected before the upstream call. The basis of the comparison is the model described in §3.1 of S01, not a claim about the limits of all chaos tools.

## Stand and variants

orders calls payments POST /charge; on a network error it makes one retry. The BUG variant does not ensure idempotency. The FIX variant saves and reuses an idempotency key, and payments guarantees one charge per key. Before a run the seed restores an empty payment ledger. For this test inventory is always available.

| Mode | Moment of the intervention | Expected check, not a measured result |
|---|---|---|
| CONTROL | No fault | One successful charge |
| PRE | An error before the first request is passed to payments | The first attempt does not change the ledger; check the effect of the retry |
| POST | payments completes the write, then the response of the first attempt is lost | Check whether the retry creates a second charge |

The same checkout, amount, retry policy, reset and oracle in all modes. Compare BUG and FIX in all three modes, 30 runs per cell. Do not carry any numbers from the UX mockup into the results.

Oracle: the number of confirmed charges per checkout_id, the uniqueness of the operation key and the outcome of the operation. ORIGINAL_FAILURE — a number of charges >1 for the original invariant. Zero charges with a failed checkout is a separate outcome, not a "double payment". For FIX one HTTP 200 is not enough: the ledger must pass the check too.

Keep the order upstream commit → proxy drop → retry; without a confirmed commit mark the run as invalid for POST. Do not model POST as a simple HTTP 503 before upstream — that is a different experiment.

## Conclusions allowed after the measurements

If POST detects the BUG defect that PRE does not detect, an advantage of this fault model on this class of scenarios can be claimed. No conclusion about the superiority of the whole platform over Reynard or analogues worldwide can be drawn. If both models find the defect, report that the expected difference is absent.

# Evidence: DEMO-43 / NFR03, official campaign `nfr03-s1`

30 planned replays of S1 (`replay.policy: original_set`, no reduction), run once on
2026-12-08 20:28 UTC (9 December local time). Campaign UID `c2e4f1849723628c`.

## Result

| Planned | Completed | ORIGINAL_FAILURE | PASS | OTHER_FAILURE | TIMEOUT | INAPPLICABLE | INFRA_ERROR | CANCELLED | INTERRUPTED |
|---|---|---|---|---|---|---|---|---|---|
| 30 | 30 | 30 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |

- Rate 30/30 = 100%; Wilson 95% CI **0.886 – 1.000**. NFR03 target (≥27/30): **MET**.
- Every run: `payment_exactly_once violated: expected 1, actual 2`.
- Run duration (controller `updated_at − created_at`): median 17 ms, range 15–41 ms.
  Attempt duration (harness, per replay): median 218.5 ms, range 210–279 ms.
- First replay start to last replay end: 13.3 s. This excludes the stand build and the closing check.
- Stand-busy retries: 0. Record warnings: none.

**What this does not show.** The acceptance threshold is about the observed count: at least
27 of the 30 planned replays. It is not a proof that the probability of reproduction is at
least 90% with 95% confidence: even at 30/30 the lower Wilson bound is 0.886. The replays
are also consecutive runs of one scenario on one machine, so the interval says nothing about
other machines, load or scenarios.

## Provenance

- Source commit `1ba464b11ed000364fba89b58d47906aa29d9da9`, clean tree; every built image
  carries that revision (`provenance: match`).
- Seed SHA-256 `9298b7a32810489c93eacc86a2d57edfd7893d529cd6b115f579e0df88756ac9`
  (repository file, controller container file and controller startup log).
- Scenario SHA-256 `7557b469e2b4f59bf6f14db55deb0cec79992f26726e85c0f40db24c1b381470`.
- Stand digest `2f8446c0a9904f0b859f15d9dc55f49136521293dd349f23d456015b4a8ee65b`; image IDs
  and the matching `STAND_IMAGE_DIGESTS` are in `manifest.json`.
- The commit is local at the time of writing. Keep it (no squash or rebase), or this
  provenance can no longer be traced to a commit in the repository.

## Files

| File | Content |
|---|---|
| `config.json`, `scenario.json` | copies of the campaign config and scenario |
| `manifest.json` | identity, plan, pinned environment, Docker and host. **Edited copy:** the host process snapshot is redacted |
| `attempts.jsonl`, `trials.jsonl` | session start, 30 attempt starts, 30 attempt records |
| `raw/<trial>/a1/run.json`, `export.json` | controller run and event journal of each replay |
| `summary.json`, `verify.txt` | output of `summary` and `verify` |
| `console.txt` | harness output of the campaign |
| `metadb-check.txt` | read-only count of the 30 run IDs in the metadata database |

Each journal has the same four events: payments attempt 1 forwarded (200), its response
dropped by `s1-drop-payment-response`, payments attempt 2 forwarded (200), inventory
forwarded (200).

Not copied: `host.json` and `version.json` of each attempt. The full campaign directory is
`tests/experiment/out/official/nfr03-s1` on the machine that ran it.

Re-check from the repository root:

```
go run ./tests/experiment verify  -dir tests/experiment/evidence/nfr03-s1
go run ./tests/experiment summary -dir tests/experiment/evidence/nfr03-s1
```

These data are not part of `tests/results.csv` or of the DEMO-50 comparison.

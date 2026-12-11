# Report refresh checklist

Status of the report artifacts on 9 December 2026 (DEMO-67). Nothing here regenerates a binary report.

## Which document describes what

| Artifact | Reflects | Notes |
|---|---|---|
| `docs/ReproService_Report_EN.docx` / `.pdf`, `docs/ReproService_Report_EN.md` | **Historical snapshot, 14 Oct 2026** (first pre-defense, control date 24 Oct) | Protocol and plan stage. Section 9 says "This protocol precedes implementation. The results.csv file contains no measurements" and the post-commit experiment is "designed but not yet executed". No mention of NFR03, the `compare-s1-s6` campaign, DEMO-74 or DEMO-76. DOCX created/modified 2026-10-14 in metadata; the PDFs (18 Nov) are older than the DOCX files (8 Dec) and were not checked for being in sync. On 11 December 2026 the Russian report was removed from the working tree (it stays under the tag `pre-defense-1`), and the EN PDF was re-exported from the DOCX. |
| `docs/01`–`docs/13`, `docs/16` | Same snapshot, partly updated | Planning documents; `docs/15-reducer-decision.md` is "proposed, awaiting review". |
| `START_HERE.html`, `README.md`, `VERIFICATION.md`, `tests/EVALUATION.md` (status line), `tests/experiment/evidence/*/README.md` | **Current** (9 Dec 2026) | Source of truth for implementation and experiment status. |
| `tests/experiment/evidence/nfr03-s1/`, `.../compare-s1-s6/`, `tests/results.csv` | Recorded experiments | Original evidence; do not edit. `results.csv` is a projection (`scripts/results_from_campaign.py`). |

`START_HERE.html` embeds copies of `docs/01`–`docs/13` as of 14 Oct; those sections are the same snapshot.

## Link inspection (local tools only)

- DOCX (RU, EN): no hyperlink relationships and no internal anchors. 23 URLs appear as plain text in each (the source list); all were also checked in the tracked docs (24 of 26 distinct external URLs returned 200; tudelft.nl and microsoft.com returned 403 to a script, not verified as broken).
- PDF (RU, EN): no `/URI` link annotations found by byte search. No PDF tool (pdftotext, pypdf, mutool) is installed, so text and any compressed annotations were not inspected.
- No generator for the DOCX/PDF files is in the repository (no `docx`, `pandoc` or build script). Find out how they were produced before regenerating.

## Before the next report version

- [ ] Decide which report is submitted (14 Oct snapshot, or a new version) and name it in `START_HERE.html`.
- [ ] Locate or agree on the generation workflow (source of the DOCX, how the PDF was exported); keep figures, tables and structure.
- [ ] Section 9 (EN) / the matching Russian section: replace "protocol precedes implementation, results.csv contains no measurements" with the recorded campaign, or keep it explicitly dated.
- [ ] Add NFR03: S1, 30/30 ORIGINAL_FAILURE, 100%, Wilson 95% 0.886–1.000, threshold 27/30 met, 0 infrastructure errors, commit `1ba464b11ed000364fba89b58d47906aa29d9da9`, `tests/experiment/evidence/nfr03-s1/`. State that it covers S1 and the tested stand only.
- [ ] Add the `compare-s1-s6` campaign: 180/180 completed, three algorithms, six scenarios, 10 trials, 10 replays per accepted set. ddmin = dependency_aware in all six scenarios; sequential costs more on S2–S5; H1 no observed advantage, ADR-005 mechanism not implemented or evaluated; H2 consistent with observation, no formal statistical confirmation. Do not rewrite the original hypotheses or protocol retrospectively.
- [ ] State campaign limits: one host (Windows 11), one stand, deterministic SUT (10 trials per cell are identical), no fixed version per scenario; the protocol choices were reviewed and accepted by the team on 11 December 2026.
- [ ] Refresh the implementation description: Go backend, CLI, web UI, FR02 (empty seed baseline, run fence, DEMO-74), FR06 (live TIMEOUT), FR07 (environment pinning), FR09, FR14 exit codes; the post-commit experiment status (`tests/POST_COMMIT_EXPERIMENT.md`).
- [ ] Interviews, supervisor feedback and the Git/YouTrack URLs are still marked pending in the snapshot: update only with real facts.
- [ ] Update document properties (`modified`, revision) and page counts quoted in `START_HERE.html` (34 RU / 26 EN pages).
- [ ] Keep the RU and EN versions consistent; there is no Russian Markdown source.
- [ ] Re-run `python3 scripts/validate_package.py` and the link check after the update.

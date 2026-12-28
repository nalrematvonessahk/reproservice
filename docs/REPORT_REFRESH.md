# Report refresh

The report `docs/ReproService_Report_EN.*` was brought up to date on 11 December 2026. The first version (14 October 2026, first pre-defense) and the Russian report are kept under the git tag `pre-defense-1`.

## How the report is built

- Source: `docs/ReproService_Report_EN.md`. Edit only this file.
- `python scripts/build_report.py --date "<status date>"` (needs `python-docx`) builds `docs/ReproService_Report_EN.docx`. It uses the existing DOCX as the style template (styles, page setup, footer), writes the title page and a contents field, and renders the Markdown: headings, paragraphs, lists, tables and figures from `diagrams/en/*.png`.
- `scripts/export_report.ps1` (Windows, Microsoft Word) updates the contents field, exports `docs/ReproService_Report_EN.pdf` and saves the DOCX. Run it from a PowerShell window. Close the report in Word first: if Word left a lock file (`docs/~$proService_Report_EN.docx`), the script stops and says so, because Word would otherwise wait on a hidden dialog.

## What changed on 11 December 2026

- [x] Which report is submitted: this version, status as of 11 December 2026; named in `START_HERE.html` and `README.md`.
- [x] Generation workflow: the two scripts above; figures, tables and the 13-section structure are kept.
- [x] Section 9: the protocol stays as written in October; results are added in separate subsections.
- [x] NFR03: S1, 30/30 ORIGINAL_FAILURE, Wilson 95% 0.886–1.000, threshold 27/30 met, commit `1ba464b`, limited to S1 and the tested stand.
- [x] Campaign `compare-s1-s6`: 180/180, results per scenario, ddmin = dependency_aware, sequential worse on S2–S5 and better on S6; H1 not tested because ADR-005 ordering is not implemented; H2 consistent, no formal test. The original hypotheses and protocol were not rewritten.
- [x] Campaign limits: one Windows host, one stand, deterministic SUT, no fixed versions, the interruption after trial 19; protocol choices accepted by the team on 11 December 2026.
- [x] NFR04: HTTP (3 and 11 December) and unary gRPC (11 December) results.
- [x] Implementation: Section 6 has a status table for FR01–FR15 and NFR01–NFR06 with references to VERIFICATION.md; Section 7 describes the implemented architecture (v2, gRPC control plane, API, run fence); Section 5 adds ADR-006 to ADR-008; Section 8 describes the implemented web UI; the PRE/POST experiment is marked as not run.
- [x] Interviews (INT-02 added), supervisor feedback (still pending), Git and YouTrack (real URLs): only real facts.
- [x] Document properties (title, author, modified, revision) are set by the build script; `START_HERE.html` no longer quotes page counts. The report has 34 pages.
- [x] There is no Russian version to keep in sync any more.
- [x] `python scripts/validate_package.py` passes. Reference URLs checked on 11 December 2026: 22 of 24 answered 200; research.tudelft.nl and microsoft.com answered 403 to a script, as on 9 December, and were not verified as broken.

## What changed on 24 and 28–29 December 2026

- [x] 24 December: NFR05 UX pilot results.
- [x] 28–29 December: interview records INT-01, INT-03 and INT-04; DOCX rebuilt.
- [x] PDF exported on 29 December with Apache OpenOffice 4, because Microsoft Word was not available: headings and numbered lists were adjusted in a temporary copy of the DOCX. Re-export with `scripts/export_report.ps1` on a machine with Word before submission.

## Not covered by the report yet

- Figures 1 and 2 are the October diagrams; the report says so. Figure 3 matches architecture v2.
- No new references were added. gRPC, Protocol Buffers and OpenAPI are named without a citation.
- The supervisor has not read the report.

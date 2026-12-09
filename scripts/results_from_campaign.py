"""Project an official campaign's trials.csv onto tests/results.csv (never edit results.csv by hand).

    python scripts/results_from_campaign.py            # rewrite tests/results.csv
    python scripts/results_from_campaign.py --check    # exit 1 if results.csv differs

The column mapping is the choice recorded in tests/experiment/evidence/compare-s1-s6/README.md.
Only rows of trials with status COMPLETED are written; nothing is computed or filled in.
"""
import argparse
import csv
import pathlib
import sys

ROOT = pathlib.Path(__file__).resolve().parents[1]
EVIDENCE = ROOT / "tests/experiment/evidence/compare-s1-s6/trials.csv"
TARGET = ROOT / "tests/results.csv"
HEADER = ["scenario", "algorithm", "trial", "commit", "digest", "seed_hash", "initial_actions", "final_actions",
          "executed_runs", "invalid_candidates", "elapsed_ms", "outcome", "replay_successes", "replay_total",
          "stop_reason"]
# results.csv column <- trials.csv column
SOURCE = {"scenario": "scenario_id", "algorithm": "algorithm", "trial": "trial_index", "commit": "commit",
          "digest": "stand_digest", "seed_hash": "seed_sha256", "initial_actions": "initial_actions",
          "final_actions": "final_actions", "executed_runs": "runs_used", "invalid_candidates": "skipped_invalid",
          "elapsed_ms": "reduction_duration_ms", "outcome": "parent_outcome",
          "replay_successes": "replay_original_failure", "replay_total": "replay_total",
          "stop_reason": "stop_reason"}


def render(evidence=EVIDENCE):
    lines = [",".join(HEADER)]
    with pathlib.Path(evidence).open(encoding="utf-8", newline="") as f:
        for row in csv.DictReader(f):
            if row["status"] != "COMPLETED":
                continue
            lines.append(",".join(row[SOURCE[c]] for c in HEADER))
    return "\n".join(lines) + "\n"


def is_projection(root=ROOT):
    """True if <root>/tests/results.csv equals the projection of the campaign evidence under <root>."""
    root = pathlib.Path(root)
    want = render(root / EVIDENCE.relative_to(ROOT))
    have = (root / TARGET.relative_to(ROOT)).read_text(encoding="utf-8").replace("\r\n", "\n")
    return have == want


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--check", action="store_true")
    args = ap.parse_args()
    want = render()
    if args.check:
        if not is_projection():
            sys.exit("tests/results.csv is not the projection of the campaign evidence")
        return
    TARGET.write_text(want, encoding="utf-8", newline="\n")
    print(f"wrote {want.count(chr(10)) - 1} rows to {TARGET.relative_to(ROOT)}")


if __name__ == "__main__":
    main()

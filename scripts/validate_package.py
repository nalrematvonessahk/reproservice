"""Validate the submission package files; this is not a microservice integration test.

    python3 scripts/validate_package.py

Checks the required files, the project's own JSON/YAML/CSV files, the evidence directories of the
recorded experiments and the consistency of tests/results.csv with the comparison campaign evidence.
It does not re-run the harness integrity check: use
`go run ./tests/experiment verify -dir <evidence dir>` for that.
YAML is parsed with PyYAML when it is installed; otherwise only a tab-indentation lint is applied
and the result says so (the check is never silently skipped).
"""
import csv
import importlib.util
import json
import sys
import xml.etree.ElementTree as ET
import zipfile
from pathlib import Path

REQUIRED = ['README.md', 'START_HERE.html', 'prototype/index.html', 'presentation/Predefense_1.pptx',
            'docs/01-proposal.md', 'docs/02-user-research.md', 'docs/03-literature-review.md',
            'docs/04-system-comparison.md', 'docs/05-technology-comparison.md', 'docs/06-requirements.md',
            'docs/07-architecture.md', 'docs/08-ux.md', 'docs/09-team-plan.md', 'docs/10-supervisor-review.md',
            'docs/11-readiness.md', 'docs/12-references.md', 'docs/13-git-youtrack.md', 'tests/EVALUATION.md',
            'tests/results.csv', 'planning/backlog.json']

# Third-party and generated directories: never validated (third-party packages ship tsconfig.json files with
# comments; the experiment harness writes debug output under tests/experiment/out).
SKIP_DIRS = {'node_modules', '.git', '__pycache__', '.venv', 'runs', 'private'}
SKIP_PREFIXES = [('tests', 'experiment', 'out')]

# Evidence directories every submission must contain, and the files each of them must hold.
EVIDENCE_ROOT = 'tests/experiment/evidence'
EVIDENCE_COMMON = ['README.md', 'manifest.json', 'config.json', 'trials.jsonl', 'attempts.jsonl', 'verify.txt']
EVIDENCE_REQUIRED = {'nfr03-s1': EVIDENCE_COMMON + ['summary.json'],
                     'compare-s1-s6': EVIDENCE_COMMON + ['trials.csv', 'replays.jsonl']}

RESULTS_HEADER = ['scenario', 'algorithm', 'trial', 'commit', 'digest', 'seed_hash', 'initial_actions',
                  'final_actions', 'executed_runs', 'invalid_candidates', 'elapsed_ms', 'outcome',
                  'replay_successes', 'replay_total', 'stop_reason']


def project_files(root, pattern):
    """Files matching pattern under root, without third-party or generated directories."""
    for p in sorted(root.rglob(pattern)):
        rel = p.relative_to(root).parts
        if not SKIP_DIRS.isdisjoint(rel):
            continue
        if any(rel[:len(pre)] == pre for pre in SKIP_PREFIXES):
            continue
        yield p


def _rel(root, p):
    return p.relative_to(root).as_posix()


def check_required(root):
    return [f'Missing {f}' for f in REQUIRED if not (root / f).is_file()]


def check_json(root):
    errs = []
    for p in project_files(root, '*.json'):
        try:
            json.loads(p.read_text(encoding='utf-8'))
        except ValueError as e:
            errs.append(f'Invalid JSON {_rel(root, p)}: {e}')
    return errs


def check_jsonl(path, root):
    errs = []
    lines = [x for x in path.read_text(encoding='utf-8').splitlines() if x.strip()]
    if not lines:
        errs.append(f'{_rel(root, path)} is empty')
    for i, line in enumerate(lines, 1):
        try:
            json.loads(line)
        except ValueError as e:
            errs.append(f'Invalid JSONL {_rel(root, path)} line {i}: {e}')
            break
    return errs


def check_csv(path, root, header=None, required_columns=()):
    """Syntax, header and row consistency. Row count is not constrained."""
    errs, name = [], _rel(root, path)
    try:
        rows = list(csv.reader(path.read_text(encoding='utf-8').splitlines(), strict=True))
    except csv.Error as e:
        return [f'Invalid CSV {name}: {e}']
    if not rows:
        return [f'{name} is empty (header required)']
    head = rows[0]
    if len(set(head)) != len(head):
        errs.append(f'{name}: duplicate column names in header')
    if header is not None and head != header:
        errs.append(f'{name}: header differs from the required one')
    missing = [c for c in required_columns if c not in head]
    if missing:
        errs.append(f'{name}: missing columns {missing}')
    for i, row in enumerate(rows[1:], 2):
        if len(row) != len(head):
            errs.append(f'{name} line {i}: {len(row)} fields, header has {len(head)}')
            break
    return errs


def _compose_loader(yaml):
    """A safe loader that also accepts the Docker Compose merge tags !override and !reset."""
    class ComposeLoader(yaml.SafeLoader):
        pass

    def construct(loader, node):
        if isinstance(node, yaml.MappingNode):
            return loader.construct_mapping(node)
        if isinstance(node, yaml.SequenceNode):
            return loader.construct_sequence(node)
        return loader.construct_scalar(node)

    for tag in ('!override', '!reset'):
        ComposeLoader.add_constructor(tag, construct)
    return ComposeLoader


def check_yaml(root):
    errs = []
    try:
        import yaml
    except ImportError:
        yaml = None
    loader = _compose_loader(yaml) if yaml is not None else None
    for pattern in ('*.yml', '*.yaml'):
        for p in project_files(root, pattern):
            text = p.read_text(encoding='utf-8')
            if yaml is not None:
                try:
                    list(yaml.load_all(text, Loader=loader))
                except yaml.YAMLError as e:
                    errs.append(f'Invalid YAML {_rel(root, p)}: {str(e).splitlines()[0]}')
            else:
                for n, line in enumerate(text.splitlines(), 1):
                    if line.startswith('\t') or line.lstrip(' ').startswith('\t'):
                        errs.append(f'Invalid YAML {_rel(root, p)} line {n}: tab indentation')
                        break
    return errs, yaml is not None


def _results_checker(root):
    spec = importlib.util.spec_from_file_location('results_from_campaign',
                                                  Path(__file__).resolve().parent / 'results_from_campaign.py')
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


def check_evidence(root):
    errs = []
    base = root / EVIDENCE_ROOT
    for camp, files in EVIDENCE_REQUIRED.items():
        d = base / camp
        if not d.is_dir():
            errs.append(f'Missing evidence directory {EVIDENCE_ROOT}/{camp}')
            continue
        for f in files:
            p = d / f
            if not p.is_file():
                errs.append(f'Missing evidence file {_rel(root, p)}')
            elif p.stat().st_size == 0:
                errs.append(f'Empty evidence file {_rel(root, p)}')
            elif f.endswith('.jsonl'):
                errs += check_jsonl(p, root)
            elif f == 'verify.txt' and 'integrity OK' not in p.read_text(encoding='utf-8'):
                errs.append(f'{_rel(root, p)} does not record "integrity OK"')
        if not (d / 'raw').is_dir():
            errs.append(f'Missing evidence directory {EVIDENCE_ROOT}/{camp}/raw')
    return errs


def check_results(root):
    """results.csv: valid CSV with the fixed header, and the projection of the campaign evidence."""
    errs = []
    res = root / 'tests/results.csv'
    if not res.is_file():
        return errs  # reported by check_required
    errs += check_csv(res, root, header=RESULTS_HEADER)
    trials = root / EVIDENCE_ROOT / 'compare-s1-s6/trials.csv'
    rows = len(res.read_text(encoding='utf-8').splitlines()) - 1
    if trials.is_file():
        try:
            from_cols = list(_results_checker(root).SOURCE.values()) + ['status']
            errs += check_csv(trials, root, required_columns=from_cols)
            if not errs and not _results_checker(root).is_projection(root):
                errs.append('Do not fabricate results: tests/results.csv is not the projection of the campaign evidence')
        except (OSError, KeyError, csv.Error) as e:
            errs.append(f'Cannot compare tests/results.csv with the campaign evidence: {e}')
    elif rows > 0:
        errs.append('Do not fabricate results: results.csv has rows but there is no campaign evidence')
    return errs


def check_content(root):
    errs = []
    try:
        refs = json.loads((root / 'docs/references.json').read_text(encoding='utf-8'))
        if len(refs) < 12:
            errs.append('docs/references.json: fewer than 12 sources')
        if sum(r['type'] == 'scientific' for r in refs) < 8:
            errs.append('docs/references.json: fewer than 8 scientific sources')
    except (OSError, ValueError, KeyError) as e:
        errs.append(f'docs/references.json: {e}')
        refs = []
    for name in ['01-context', '02-use-cases', '03-components']:
        for ext in ['svg', 'drawio']:
            try:
                ET.parse(root / f'diagrams/{name}.{ext}')
            except (OSError, ET.ParseError) as e:
                errs.append(f'diagrams/{name}.{ext}: {e}')
    ntasks = 0
    try:
        tasks = json.loads((root / 'planning/backlog.json').read_text(encoding='utf-8'))
        ntasks = len(tasks)
        ids = {x['local_id'] for x in tasks}
        if len(ids) != len(tasks):
            errs.append('planning/backlog.json: duplicate local_id')
        for t in tasks:
            if t['owner'] not in ['Tamerlan', 'Aldiyar', 'Askhat']:
                errs.append(f"backlog {t['local_id']}: unknown owner {t['owner']}")
            if not all(d in ids for d in t['depends_on']):
                errs.append(f"backlog {t['local_id']}: depends_on names an unknown task")
            if not t['acceptance']:
                errs.append(f"backlog {t['local_id']}: empty acceptance")
    except (OSError, ValueError, KeyError) as e:
        errs.append(f'planning/backlog.json: {e}')
    try:
        with zipfile.ZipFile(root / 'presentation/Predefense_1.pptx') as z:
            if z.testzip() is not None:
                errs.append('presentation/Predefense_1.pptx: corrupt member')
    except (OSError, zipfile.BadZipFile) as e:
        errs.append(f'presentation/Predefense_1.pptx: {e}')
    return errs, len(refs), ntasks


def validate(root):
    """Return (errors, summary line) for the package at root."""
    root = Path(root)
    errs = check_required(root) + check_json(root)
    yerrs, parsed = check_yaml(root)
    errs += yerrs + check_evidence(root) + check_results(root)
    cerrs, nrefs, ntasks = check_content(root)
    errs += cerrs
    note = 'YAML parsed' if parsed else 'YAML: PyYAML not installed, only tab-indentation lint applied'
    return errs, (f'OK: required files, {nrefs} sources, {ntasks} tasks, 3 diagram pairs, PPTX container, '
                  f'evidence directories {", ".join(EVIDENCE_REQUIRED)}, results.csv consistent; {note}. '
                  'This script checks package files only, not backend/Docker status or harness integrity -- '
                  'see VERIFICATION.md and `go run ./tests/experiment verify`.')


def main():
    errs, summary = validate(Path(__file__).resolve().parents[1])
    if errs:
        print('\n'.join(f'FAIL: {e}' for e in errs), file=sys.stderr)
        sys.exit(1)
    print(summary)


if __name__ == '__main__':
    main()

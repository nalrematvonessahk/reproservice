"""Regression tests for scripts/validate_package.py. Run: python3 -m unittest scripts.test_validate_package
(or `python3 scripts/test_validate_package.py`). Packages are built in a temporary directory; the repository is not touched."""
import csv
import shutil
import sys
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
REPO = HERE.parent
sys.path.insert(0, str(HERE))
import validate_package as vp  # noqa: E402
import results_from_campaign as rfc  # noqa: E402

TRIAL_COLS = list(rfc.SOURCE.values()) + ['status']


def write(root, rel, text):
    p = root / rel
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(text, encoding='utf-8', newline='\n')


def make_package(root):
    """A small valid package: real static files, synthetic evidence (one trial, so no fixed row count is assumed)."""
    for rel in vp.REQUIRED + ['docs/references.json'] + [f'diagrams/{n}.{e}' for n in ('01-context', '02-use-cases', '03-components') for e in ('svg', 'drawio')]:
        dst = root / rel
        dst.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy(REPO / rel, dst)
    for camp, files in vp.EVIDENCE_REQUIRED.items():
        for f in files:
            body = '{"k": 1}\n' if f.endswith(('.json', '.jsonl')) else 'integrity OK\n' if f == 'verify.txt' else 'x\n'
            write(root, f'{vp.EVIDENCE_ROOT}/{camp}/{f}', body)
        (root / vp.EVIDENCE_ROOT / camp / 'raw').mkdir()
    trial = {c: '1' for c in TRIAL_COLS}
    trial['status'] = 'COMPLETED'
    write(root, f'{vp.EVIDENCE_ROOT}/compare-s1-s6/trials.csv',
          ','.join(TRIAL_COLS) + '\n' + ','.join(trial[c] for c in TRIAL_COLS) + '\n')
    write(root, 'tests/results.csv', rfc.render(root / vp.EVIDENCE_ROOT / 'compare-s1-s6/trials.csv'))


class ValidatorTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.root = Path(self.tmp.name)
        make_package(self.root)

    def tearDown(self):
        self.tmp.cleanup()

    def errors(self):
        return vp.validate(self.root)[0]

    def test_valid_package_passes(self):
        self.assertEqual(self.errors(), [])

    def test_real_repository_passes(self):
        self.assertEqual(vp.validate(REPO)[0], [])

    def test_missing_required_file(self):
        (self.root / 'README.md').unlink()
        self.assertIn('Missing README.md', self.errors())

    def test_missing_evidence_directory(self):
        shutil.rmtree(self.root / vp.EVIDENCE_ROOT / 'nfr03-s1')
        self.assertTrue(any('nfr03-s1' in e for e in self.errors()))

    def test_missing_evidence_file(self):
        (self.root / vp.EVIDENCE_ROOT / 'nfr03-s1/summary.json').unlink()
        self.assertTrue(any('summary.json' in e for e in self.errors()))

    def test_evidence_without_integrity_ok(self):
        write(self.root, f'{vp.EVIDENCE_ROOT}/nfr03-s1/verify.txt', 'integrity FAILED\n')
        self.assertTrue(any('integrity OK' in e for e in self.errors()))

    def test_malformed_jsonl(self):
        write(self.root, f'{vp.EVIDENCE_ROOT}/nfr03-s1/trials.jsonl', '{"a": 1}\n{broken\n')
        self.assertTrue(any('trials.jsonl line 2' in e for e in self.errors()))

    def test_malformed_json_outside_excluded_dirs(self):
        write(self.root, 'config/bad.json', '{')
        self.assertTrue(any('config/bad.json' in e for e in self.errors()))

    def test_excluded_directories_are_not_validated(self):
        write(self.root, 'web/node_modules/pkg/tsconfig.json', '{ // comment\n}')
        write(self.root, 'tests/experiment/out/debug/x.json', '{')
        write(self.root, 'web/node_modules/pkg/bad.yml', 'a: [\n')
        self.assertEqual(self.errors(), [])

    def test_results_header_must_match(self):
        text = (self.root / 'tests/results.csv').read_text()
        write(self.root, 'tests/results.csv', text.replace('scenario,', 'scen,', 1))
        self.assertTrue(any('header differs' in e for e in self.errors()))

    def test_results_row_with_wrong_field_count(self):
        with (self.root / 'tests/results.csv').open('a', encoding='utf-8') as f:
            f.write('only,two\n')
        self.assertTrue(any('fields' in e for e in self.errors()))

    def test_results_not_projection_of_evidence(self):
        text = (self.root / 'tests/results.csv').read_text().splitlines()
        write(self.root, 'tests/results.csv', '\n'.join(text + [text[1]]) + '\n')
        self.assertTrue(any('not the projection' in e for e in self.errors()))

    def test_results_rows_without_campaign_evidence(self):
        (self.root / vp.EVIDENCE_ROOT / 'compare-s1-s6/trials.csv').unlink()
        self.assertTrue(any('fabricate' in e for e in self.errors()))

    def test_malformed_trials_csv(self):
        write(self.root, f'{vp.EVIDENCE_ROOT}/compare-s1-s6/trials.csv', 'scenario_id,algorithm\nx,y\n')
        self.assertTrue(any('missing columns' in e for e in self.errors()))

    def test_malformed_csv_quote(self):
        p = self.root / 'bad.csv'
        p.write_text('a,b\n"unterminated,1\n', encoding='utf-8')
        self.assertTrue(any('Invalid CSV' in e for e in vp.check_csv(p, self.root)))

    def test_empty_csv(self):
        p = self.root / 'empty.csv'
        p.write_text('', encoding='utf-8')
        self.assertTrue(vp.check_csv(p, self.root))

    def test_malformed_yaml(self):
        write(self.root, 'deploy/x.yml', 'a:\n\t- b\n')  # tab indentation is invalid with or without PyYAML
        self.assertTrue(any('deploy/x.yml' in e for e in self.errors()))

    def test_valid_yaml(self):
        write(self.root, 'deploy/x.yml', 'a:\n  - b\n')
        self.assertEqual(self.errors(), [])

    def test_compose_merge_tags_are_valid_yaml(self):
        write(self.root, 'deploy/x.yml', 'services:\n  c:\n    ports: !override ["127.0.0.1:7100:7000"]\n    environment: !reset {}\n')
        self.assertEqual(self.errors(), [])

    def test_empty_results_with_campaign_evidence_is_rejected(self):
        write(self.root, 'tests/results.csv', ','.join(vp.RESULTS_HEADER) + '\n')
        self.assertTrue(any('not the projection' in e for e in self.errors()))


if __name__ == '__main__':
    unittest.main()

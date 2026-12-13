import importlib.util
import json
import os
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from uirobot import cases, summary


@unittest.skipUnless(importlib.util.find_spec('robot'), 'Robot Framework needed for real result fixtures')
class CaseContractTests(unittest.TestCase):
    def run_suite(self, source):
        from robot import run
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        file = os.path.join(folder.name, 'nested.robot')
        with open(file, 'w', encoding='utf-8') as stream:
            stream.write(source)
        output = os.path.join(folder.name, 'evidence')
        with patch.dict(os.environ, {'ROBO_CASES_DIR': output, 'ROBO_CASES_CONFIG': json.dumps(['nested.robot'])}):
            rc = run(file, outputdir=output, listener=[cases.Cases()], console='none', log='NONE', report='NONE')
            result = summary.from_output(output, rc, 1.2)
        with open(os.path.join(output, 'casos.json'), encoding='utf-8') as stream:
            report = json.load(stream)
        return report, result, output

    def test_real_robot_pass_fail_skip(self):
        report, result, _ = self.run_suite('*** Test Cases ***\nPasses\n    No Operation\nFails\n    Should Be Equal As Integers    12    13\nSkips\n    Skip    conditional\n')
        self.assertTrue(report['complete'], report)
        self.assertEqual(report['expected'], 3)
        self.assertEqual([c['status'] for c in report['cases']], ['passed', 'failed', 'not_run'])
        self.assertIn('12 != 13', report['cases'][1]['attempts'][0]['message'])
        self.assertEqual(report['cases'][2]['reason'], 'skipped')
        self.assertEqual(result['situacao'], 'reprovado')
        self.assertEqual(len(report['cases'][0]['source_digest']), 64)

    def test_suite_setup_failure_never_fails_all_cases(self):
        report, _, _ = self.run_suite('*** Settings ***\nSuite Setup    Fail    unavailable fixture\n*** Test Cases ***\nFirst\n    No Operation\nSecond\n    No Operation\n')
        self.assertFalse(report['complete'])
        self.assertTrue(all(c['status'] == 'not_run' and c['reason'] == 'setup_failed' for c in report['cases']))

    def test_invalid_xml_is_an_incomplete_observation(self):
        report, _, folder = self.run_suite('*** Test Cases ***\nPasses\n    No Operation\n')
        with open(os.path.join(folder, 'output.xml'), 'w', encoding='utf-8') as stream:
            stream.write('<robot><suite>')
        result = summary.from_output(folder, 0, 1)
        with open(os.path.join(folder, 'casos.json'), encoding='utf-8') as stream:
            partial = json.load(stream)
        self.assertFalse(partial['complete'])
        self.assertEqual(result['situacao'], 'erro')
        self.assertEqual(len(partial['cases']), 1)


if __name__ == '__main__':
    unittest.main()

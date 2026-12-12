# -*- coding: utf-8 -*-
"""Cases a human waived in the demand (decision 41, phase 0): the controller passes them to the
gate, one per line, in PRAXIS_WAIVED_CASES or in the file PRAXIS_WAIVED_CASES_FILE names (a cmd
variable cannot hold a line break). `robo executar` leaves them out of the run with this pre-run
modifier, so a waived case neither fails again nor spends the time of the gate.

A name is the case ("Salva cliente") or the suite and the case as the summary shows them
("Cadastro > Salva cliente"); it matches a whole name, without case or extra spaces.
"""
import os
import re

try:
    from robot.api import SuiteVisitor
except ImportError:  # the names alone (tests) need no Robot Framework
    SuiteVisitor = object


def _norm(text):
    return re.sub(r'\s+', ' ', str(text)).strip().casefold()


def names(env=None):
    """The waived cases of this gate, from the variable or from the file it names."""
    env = os.environ if env is None else env
    text = env.get('PRAXIS_WAIVED_CASES', '')
    if not text and env.get('PRAXIS_WAIVED_CASES_FILE'):
        try:
            with open(env['PRAXIS_WAIVED_CASES_FILE'], encoding='utf-8-sig') as f:
                text = f.read()
        except OSError:
            text = ''
    return [line.strip() for line in text.splitlines() if line.strip()]


def waived(suite_name, case_name, waived_names):
    """Whether a case of a suite is one of the waived names."""
    case = _norm(case_name)
    full = _norm(f'{suite_name} > {case_name}')
    for n in waived_names:
        n = _norm(re.sub(r'\s*>\s*', ' > ', n))
        if n in (case, full):
            return True
    return False


class Waived(SuiteVisitor):
    """Removes the waived cases (names()) before the run; suites left empty go too."""

    def __init__(self):
        self.names = names()
        self.removed = []

    def start_suite(self, suite):
        if not self.names:
            return
        kept = []
        for t in suite.tests:
            if waived(suite.name, t.name, self.names):
                self.removed.append(f'{suite.name} > {t.name}')
            else:
                kept.append(t)
        suite.tests = kept

    def end_suite(self, suite):
        suite.suites = [s for s in suite.suites if s.test_count > 0]

    def visit_test(self, test):
        pass

    def end_test(self, test):
        pass

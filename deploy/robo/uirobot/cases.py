# -*- coding: utf-8 -*-
"""Versioned observations from Robot, not case identity or waiver authority.

The listener writes after every test so a terminated process keeps a partial
inventory. The controller validates files and computes IDs and masked signatures.
"""
import hashlib
import json
import os

VERSION = 'praxis-cases-v1'


def identity(test):
    suites = []
    parent = test.parent
    source = getattr(test, 'source', None)
    while parent:
        suites.insert(0, parent.name)
        source = source or getattr(parent, 'source', None)
        parent = parent.parent
    source = str(source or '')
    try:
        with open(source, 'rb') as stream:
            digest = hashlib.sha256(stream.read()).hexdigest()
    except OSError:
        digest = ''
    return {'file': os.path.relpath(source).replace('\\', '/') if source else '', 'suite': suites,
            'project': '', 'variant': '', 'name': test.name, 'source_digest': digest,
            'status': 'not_run', 'reason': 'pending', 'expected_failure': False, 'attempts': [], 'evidence': []}


def observation(result):
    from .progress import seconds
    status = {'PASS': 'passed', 'FAIL': 'failed', 'SKIP': 'not_run', 'NOT RUN': 'not_run'}.get(result.status, 'not_run')
    reason = 'skipped' if result.status == 'SKIP' else 'not_executed' if status == 'not_run' else ''
    ancestor = result
    while ancestor:
        setup = getattr(ancestor, 'setup', None)
        if setup is not None and getattr(setup, 'name', '') and getattr(setup, 'status', '') == 'FAIL':
            status, reason = 'not_run', 'setup_failed'
            break
        ancestor = getattr(ancestor, 'parent', None)
    return {'status': status, 'reason': reason, 'failure_type': 'test_error' if status == 'failed' else '',
            'message': (result.message or 'Robot: FAIL') if status == 'failed' else '',
            'duration_ms': max(0, round(seconds(result) * 1000)), 'duration_complete': status != 'not_run' or reason == 'skipped',
            'evidence': []}


def write(folder, report):
    os.makedirs(folder, exist_ok=True)
    file = os.path.join(folder, 'casos.json')
    with open(file + '.tmp', 'w', encoding='utf-8') as stream:
        json.dump(report, stream, ensure_ascii=False)
    os.replace(file + '.tmp', file)


def report(cases, configuration, complete, reason=''):
    try:
        from robot.version import get_version
        version = get_version()
    except ImportError:
        version = ''
    return {'version': VERSION, 'adapter': 'robot', 'tool_version': version,
            'configuration': configuration, 'selection': [], 'complete': complete, 'reason': reason,
            'expected': len(cases), 'cases': cases}


class Cases:
    ROBOT_LISTENER_API_VERSION = 3

    def __init__(self):
        self.folder = os.environ.get('ROBO_CASES_DIR', '')
        self.depth = 0
        self.rows = {}
        self.current = None
        self.invalid = False

    def start_suite(self, data, result):
        if not self.folder:
            return
        if self.depth == 0:
            # Robot identifiers distinguish nodes inside this invocation only;
            # they never become the persisted CaseIDs.
            self.rows = {t.id: identity(t) for t in data.all_tests}
            self.current = report(list(self.rows.values()), os.environ.get('ROBO_CASES_CONFIG', '[]'), False, 'execução em andamento')
            write(self.folder, self.current)
        self.depth += 1

    def end_test(self, data, result):
        if not self.current:
            return
        case = self.rows.get(data.id)
        if case is None:
            self.invalid = True
            self.current.update(complete=False, reason='caso fora do inventário inicial')
            write(self.folder, self.current)
            return
        attempt = observation(result)
        case['attempts'].append(attempt)
        case['status'], case['reason'] = attempt['status'], attempt['reason']
        write(self.folder, self.current)

    def end_suite(self, data, result):
        if not self.current:
            return
        self.depth -= 1
        if self.depth == 0:
            self.current['complete'] = not self.invalid and all(c['reason'] not in ('pending', 'not_executed', 'setup_failed') for c in self.current['cases'])
            self.current['reason'] = '' if self.current['complete'] else 'casos não concluídos'
            write(self.folder, self.current)

    def message(self, message):
        if getattr(message, 'level', '') == 'ERROR':
            self.invalid = True


def from_output(folder, result, rc):
    """Real ExecutionResult fixture/parser fallback, including invalid/incomplete XML."""
    rows = []
    if result is not None:
        for test in result.suite.all_tests:
            row = identity(test)
            attempt = observation(test)
            row.update(status=attempt['status'], reason=attempt['reason'], attempts=[attempt], evidence=['output.xml'])
            rows.append(row)
    global_errors = result is not None and any(getattr(m, 'level', '') == 'ERROR' for m in result.errors.messages)
    complete = result is not None and rc < 250 and not global_errors and all(c['reason'] not in ('pending', 'not_executed', 'setup_failed') for c in rows)
    out = report(rows, os.environ.get('ROBO_CASES_CONFIG', '[]'), complete, '' if complete else 'resultado Robot ausente, interrompido ou inválido')
    write(folder, out)
    return out

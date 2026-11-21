# -*- coding: utf-8 -*-
"""Robot Framework listener that prints the progress, step by step, in readable lines.

robo executar uses it in place of the Robot console: the lines reach the live panel of the
orchestrator while the suite runs. Inspired by junsoft/painel_listener.py of the QA team's
RobotJunsoft, which sent the same events to their test panel.
"""
import re
import sys

SECRET = re.compile(r'\$\{[^}]*(senha|password|passwd|secret|segredo|token|chave)[^}]*\}', re.I)
IMG = re.compile(r'<img src="([^"]+)"')


def seconds(result):
    t = getattr(result, 'elapsed_time', None)
    if t is not None:
        return t.total_seconds()
    return (getattr(result, 'elapsedtime', 0) or 0) / 1000


def fmt(s):
    return f'{s:.1f} s'.replace('.', ',')


class Progress:
    ROBOT_LISTENER_API_VERSION = 3

    def __init__(self):
        self.depth = 0
        self.in_test = False
        self.pending = []

    @staticmethod
    def out(line):
        stream = sys.__stdout__ or sys.stdout
        stream.write('[robo] ' + line + '\n')
        stream.flush()

    @staticmethod
    def _arg(raw):
        """The argument with variables replaced, except the ones that look like secrets."""
        raw = str(raw)
        if SECRET.search(raw):
            return raw
        try:
            from robot.libraries.BuiltIn import BuiltIn
            return str(BuiltIn().replace_variables(raw))[:120]
        except Exception:
            return raw[:120]

    def start_suite(self, data, result):
        n = data.test_count
        if data.tests:
            self.out(f'Suíte {result.name}: {n} caso(s)')

    def start_test(self, data, result):
        self.in_test, self.depth = True, 0
        self.out(f'-> Caso: {result.name}')

    def end_test(self, data, result):
        self.in_test = False
        verdict = {'PASS': 'APROVADO', 'FAIL': 'REPROVADO', 'SKIP': 'IGNORADO'}.get(result.status, result.status)
        tail = f': {result.message}' if result.message and result.status != 'PASS' else ''
        self.out(f'<- {verdict}: {result.name} ({fmt(seconds(result))}){tail}')

    def start_keyword(self, data, result):
        self.depth += 1

    def end_keyword(self, data, result):
        self.depth -= 1
        if self.depth != 0 or result.status == 'NOT RUN':
            return
        kind = getattr(result, 'type', '')
        where = {'SETUP': 'preparação: ', 'TEARDOWN': 'encerramento: '}.get(kind, '')
        if not self.in_test and where:
            where = where.replace(': ', ' da suíte: ')
        args = '    '.join(self._arg(a) for a in (getattr(data, 'args', ()) or ()))
        name = getattr(data, 'name', '') or result.name
        mark = {'PASS': 'ok    ', 'FAIL': 'FALHOU', 'SKIP': 'pulado'}.get(result.status, result.status)
        tail = f': {result.message}' if result.status == 'FAIL' and getattr(result, 'message', '') else ''
        self.out(f'   {mark} {where}{name}{"    " + args if args else ""} ({fmt(seconds(result))}){tail}')
        for line in self.pending:
            self.out(line)
        self.pending = []

    def log_message(self, message):
        """Screenshots taken during a step are listed right after the step's line."""
        if getattr(message, 'html', False) and '<img' in (message.message or ''):
            m = IMG.search(message.message)
            if m:
                line = f'          print: {m.group(1)}'
                if self.depth > 0:
                    self.pending.append(line)
                else:
                    self.out(line)

    def message(self, message):
        """Messages of Robot itself (syntax error in a suite, library that did not import)."""
        if getattr(message, 'level', '') in ('WARN', 'ERROR'):
            self.out(f'{message.level}: {message.message}')

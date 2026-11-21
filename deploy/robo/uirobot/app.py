# -*- coding: utf-8 -*-
"""The program under test as a Windows process: start, find its windows, close.

Nothing here depends on the user interface technology. Derived from the process handling of
junsoft/junsoft.py (QA team's RobotJunsoft), without anything specific to their ERP.
"""
import os
import subprocess
import time

from . import win32 as w
from .errors import RobotError, wait_until

# Exit codes of Windows when an executable cannot even start.
EXIT_REASONS = {
    0xC0000135: 'Falta uma DLL/BPL ao lado do executável ou no PATH.',
    0xC0000139: 'Uma DLL/BPL não corresponde ao executável (falta uma função): são de builds diferentes.',
    0xC000007B: 'Mistura de DLL/BPL de 32 e de 64 bits.',
}


def parse_env(env):
    """Environment variables as a dict or as 'A=1;B=2'."""
    if not env:
        return {}
    if isinstance(env, dict):
        return {str(k): str(v) for k, v in env.items()}
    out = {}
    for part in str(env).split(';'):
        if '=' in part:
            k, v = part.split('=', 1)
            out[k.strip()] = v
    return out


class App:
    def __init__(self, pid, exe='', process=None):
        self.pid, self.exe, self.process = pid, exe, process
        self.actions = []   # what close() did, for the log

    @classmethod
    def start(cls, exe, args=(), cwd=None, env=None, timeout=30):
        """Starts the executable and waits for its first visible window."""
        path = os.path.abspath(str(exe))
        if os.path.isdir(path) or not os.path.isfile(path):
            raise RobotError(f'Executável não encontrado: {path}')
        environment = None
        extra = parse_env(env)
        if extra:
            environment = {**os.environ, **extra}
        p = subprocess.Popen([path, *[str(a) for a in args]], cwd=cwd or os.path.dirname(path), env=environment,
                             close_fds=True, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                             creationflags=subprocess.DETACHED_PROCESS | subprocess.CREATE_NEW_PROCESS_GROUP)
        app = cls(p.pid, path, p)

        def shown():
            if app.windows():
                return True
            code = p.poll()
            if code is not None:   # died without a window: tell why instead of waiting
                code &= 0xFFFFFFFF
                raise RobotError(f'O programa fechou ao iniciar (código {code:#x}). {EXIT_REASONS.get(code, "")}'.strip())
        wait_until(shown, timeout, 0.3, f'a primeira janela de {os.path.basename(path)}')
        return app

    @property
    def name(self):
        return os.path.splitext(os.path.basename(self.exe or w.process_exe(self.pid)))[0]

    def alive(self):
        return bool(self.pid) and w.process_alive(self.pid)

    def windows(self, only_visible=True):
        """Top-level windows of the process, front first, without helper windows."""
        return [h for h in w.process_windows(self.pid, only_visible=only_visible)
                if not only_visible or real_window(h)]

    def close(self, timeout=10):
        """Asks the windows to close; kills the process if it does not end in time. Never
        answers a question the program asks on closing: what was open is logged."""
        self.actions = []
        if not self.pid:
            return
        if self.alive():
            for h in self.windows():
                w.post(h, w.C.WM_CLOSE)
            self.actions.append(f'pedi para fechar as janelas ({time.strftime("%H:%M:%S")})')
            try:
                wait_until(lambda: not self.alive(), timeout, 0.5, 'o programa fechar')
                self.actions.append('o programa fechou')
            except RobotError:
                left = [f'{w.class_name(h)} "{w.text(h)}"' for h in self.windows()]
                subprocess.run(['taskkill', '/PID', str(self.pid), '/F', '/T'], capture_output=True,
                               creationflags=subprocess.CREATE_NO_WINDOW)
                self.actions.append(f'o programa não fechou em {timeout} s; encerrei o processo. Janelas abertas: ' + (', '.join(left) or 'nenhuma'))
        self.pid = None


HELPER_CLASSES = {'TApplication', 'IME', 'MSCTFIME UI', 'tooltips_class32', 'TPUtilWindow'}


def real_window(h):
    """A window a person sees: not a hidden helper of the runtime and not of zero size."""
    if w.class_name(h) in HELPER_CLASSES:
        return False
    r = w.rect(h)
    return r.right - r.left > 0 and r.bottom - r.top > 0


def pids_by_name(name):
    """Processes with visible windows whose executable is name (with or without .exe)."""
    target = str(name).lower()
    target = target if target.endswith('.exe') else target + '.exe'
    found = []
    for h in w.process_windows(0):
        pid = w.pid_of(h)
        if pid not in found and os.path.basename(w.process_exe(pid)).lower() == target:
            found.append(pid)
    return found

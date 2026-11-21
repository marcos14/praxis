# -*- coding: utf-8 -*-
"""What the robot sees on the open windows (reads only; never clicks or types).

Derived from ferramentas/inspecionar.py of the QA team's RobotJunsoft. For each window: every
control with its NAME (use it in the test), path, label, data field, enabled/visible and text;
tabs, list rows, toolbar buttons, components that are not windows and, for dialogs, the
message. This is what lets someone write a test for a screen they have never seen.
"""
import os
import re

from . import win32 as w
from .app import App, real_window
from .dfm import walk
from .paths import match_text

STRUCTURE = {'TPanel', 'TToolBar', 'TStatusBar', 'MDIClient', 'TScrollBox', 'TFlowPanel', 'TGridPanel'}
NOT_UNDER_TEST = {'python.exe', 'pythonw.exe', 'cmd.exe', 'conhost.exe', 'powershell.exe', 'pwsh.exe', 'node.exe',
                  'windowsterminal.exe', 'openconsole.exe', 'explorer.exe', 'claude.exe', 'codex.exe'}


def col(s, n):
    return str(s)[:n].ljust(n)


def user_windows():
    """Visible top-level windows of programs that are not part of Windows or of the robot."""
    windir = os.environ.get('WINDIR', r'C:\Windows').lower()
    found = []
    for h in w.process_windows(0):
        if not real_window(h):
            continue
        exe = w.process_exe(w.pid_of(h))
        if not exe or exe.lower().startswith(windir) or os.path.basename(exe).lower() in NOT_UNDER_TEST:
            continue
        found.append(h)
    return found


def describe_window(driver, h, everything=False):
    pid = w.pid_of(h)
    lines = [f'JANELA {w.class_name(h)} "{w.text(h)}" ({os.path.basename(w.process_exe(pid))}, PID {pid})']
    if driver.is_dialog(h):
        d = driver.dialog(h)
        lines += [f'  MENSAGEM: {d.text}', f'  BOTÕES: {", ".join(d.buttons) or "(nenhum visível ao robô)"}', '']
        return lines
    path = driver.index.path_of(w.class_name(h)) if hasattr(driver, 'index') else ''
    lines.append(f'  .dfm: {path}' if path else f'  sem .dfm em {getattr(getattr(driver, "index", None), "sources", "")}: '
                 'os controles aparecem sem nome e são achados pelo texto')
    lines.append(f'  {col("CLASSE", 22)} {col("NOME (use no teste)", 26)} {col("RÓTULO", 22)} {col("CAMPO", 16)} '
                 f'{col("HAB", 3)} {col("VIS", 3)} TEXTO   [CAMINHO]')
    controls = driver.controls(h, True)
    tabs, lists = [], []
    for c in controls:
        text = c.text()
        if re.search(r'PageControl|TabControl', c.cls):
            tabs.append(c)
        if re.search(r'ListView|ListBox|Grid', c.cls):
            lists.append(c)
        if not everything and (c.cls in STRUCTURE or (not c.name and not text and not c.label)):
            continue
        shown_path = c.path if c.path and c.path != c.name else ''
        lines.append(f'  {col(c.cls, 22)} {col(c.name or "-", 26)} {col(c.label, 22)} {col(c.data_field, 16)} '
                     f'{col("sim" if c.enabled() else "NÃO", 3)} {col("sim" if c.visible() else "não", 3)} {text[:40]!r}'
                     + (f'   [{shown_path}]' if shown_path else ''))
    for c in tabs:
        try:
            captions = driver.wrap(c.handle, c.name or c.cls).tabs()
            lines.append(f'  ABAS de {c.name or c.cls}: {" | ".join(x.replace("&", "") for x in captions)}')
        except Exception as e:
            lines.append(f'  ABAS de {c.name or c.cls}: não li ({e})')
    for c in lists:
        try:
            rows = driver.wrap(c.handle, c.name or c.cls).rows()
            lines.append(f'  LISTA {c.name or c.cls} ({c.cls}): {len(rows)} linha(s)')
            lines += [f'    {" | ".join(r)}' for r in rows[:10]]
        except Exception as e:
            lines.append(f'  LISTA {c.name or c.cls} ({c.cls}): {e}')
    buttons = driver.toolbar_buttons(h)
    if buttons:
        lines.append('  BARRA DE FERRAMENTAS (use com: Clicar Na Barra    nome)')
        lines += [f'    {col(b.name, 24)} {col("habilitado" if b.enabled() else "DESABILITADO", 13)} {b.hint}' for b in buttons]
    dfm = driver.dfm_of(h) if hasattr(driver, 'dfm_of') else None
    if dfm:
        graphic = [o for o in walk(dfm[0]) if o.cls in ('TSpeedButton', 'TToolButton', 'TImage') and o.name]
        if graphic:
            lines.append('  COMPONENTES SEM JANELA (do .dfm; o clique vai pela posição)')
            lines += [f'    {col(o.cls, 22)} {col(o.name, 26)} {o.caption or o.hint}   [{o.path()}]' for o in graphic]
    lines.append('')
    return lines


def inspect(driver, windows, folder=None, everything=False, out=print):
    if not windows:
        out('Nenhuma janela encontrada. Abra o programa (ou use --abrir) e rode de novo.')
        return 1
    for h in windows:
        lines = describe_window(driver, h, everything)
        text = '\n'.join(lines)
        out(text)
        if folder:
            os.makedirs(folder, exist_ok=True)
            base = os.path.join(folder, 'inspecao_' + re.sub(r'[^\w-]+', '_', w.class_name(h)))
            with open(base + '.txt', 'w', encoding='utf-8') as f:
                f.write(text + '\n')
            try:
                w.bring_to_front(h, attempts=2)
                w.screenshot(base + '.png', ret=w.rect(h))
                out(f'(gravado em {base}.txt e .png)\n')
            except Exception as e:
                out(f'(gravado em {base}.txt; print falhou: {e})\n')
    return 0


def run(driver, opened=None, pid=None, process=None, title=None, wait=2.0, folder=None, everything=False, args=(), out=print):
    """Entry point of 'robo inspecionar'."""
    import time
    app = None
    try:
        if opened:
            app = App.start(opened, args, timeout=30)
            time.sleep(wait)
            windows = app.windows()
        elif pid:
            windows = [h for h in w.process_windows(int(pid)) if real_window(h)]
        elif process:
            from .app import pids_by_name
            windows = [h for p in pids_by_name(process) for h in w.process_windows(p) if real_window(h)]
        else:
            windows = user_windows()
        if title:
            windows = [h for h in windows if match_text(title, w.text(h)) or match_text(title, w.class_name(h))]
        return inspect(driver, windows, folder, everything, out)
    finally:
        if app:
            app.close()

# -*- coding: utf-8 -*-
"""The textual syntax that names a control, shared by every driver.

    EditNome                               a name, label, data field or caption
    PageControl1/TabCadastro/EditNome      path from the screen ('.' also separates names)
    Window(TButton, &Sim, 1)               child window by class, text and index (wildcards * ?)
    Processo(App)/Window(#32770, Aviso)    from the top-level windows of a process
"""
import re

FUNC = re.compile(r'^(Window|Processo|Process)\((.*)\)$', re.I | re.S)


def match_text(pattern, value):
    """Compares texts with the wildcards * and ?, ignoring case."""
    if pattern is None or pattern == '*':
        return True
    rx = '^' + re.escape(str(pattern)).replace(r'\*', '.*').replace(r'\?', '.') + '$'
    return re.match(rx, value or '', re.I | re.S) is not None


def _split(key, sep):
    parts, current, depth = [], '', 0
    for ch in str(key).strip():
        if ch == '(':
            depth += 1
        elif ch == ')':
            depth = max(0, depth - 1)
        if ch == sep and depth == 0:
            if current.strip():
                parts.append(current.strip())
            current = ''
            continue
        current += ch
    if current.strip():
        parts.append(current.strip())
    return parts


def split_path(key):
    """'a/b/Window(X, y, 1)' -> ['a', 'b', 'Window(X, y, 1)']. '/' always separates outside
    parentheses; '.' only when every part is a component name ('Frame.Button', but not 'Versão 1.0')."""
    parts = []
    for p in _split(key, '/'):
        dotted = _split(p, '.') if '.' in p and not FUNC.match(p) else [p]
        if len(dotted) > 1 and all(re.fullmatch(r'\w+', d) or FUNC.match(d) for d in dotted):
            parts += dotted
        else:
            parts.append(p)
    return parts


def is_path(key):
    return len(split_path(key)) > 1 or bool(FUNC.match(str(key).strip()))


def func_args(txt):
    """'TButton, "&Sim", 2' -> ['TButton', '&Sim', '2']"""
    out, current, quote, quoted = [], '', None, False
    for ch in str(txt):
        if quote:
            if ch == quote:
                quote = None
            else:
                current += ch
        elif ch in '"\'':
            quote, quoted = ch, True
            current = current.strip()
        elif ch == ',':
            out.append(current if quoted else current.strip())
            current, quoted = '', False
        else:
            current += ch
    out.append(current if quoted else current.strip())
    return out

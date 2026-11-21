# -*- coding: utf-8 -*-
"""Reading of Delphi .dfm files (text format).

Derived from junsoft/dfm.py of the QA team's RobotJunsoft. Windows does not expose the NAME
of a Delphi component (EditNome, ButtonSalvar...), only its class and position. The .dfm
has both: the name and the position (Left/Top) of each component inside its parent.
Matching the .dfm position with the real position of the control on screen gives every
field its name, including fields without text.

The sources are the product's own files: by default the workspace of the demand (the
snapshot of the code), or another folder given to the library or the command.
"""
import os
import re

RE_OBJECT = re.compile(r'^\s*(object|inherited|inline)\s+(?:(\w+)\s*:\s*)?(\w+)\s*(?:\[\d+\])?\s*$')   # unnamed objects also nest
RE_INT = re.compile(r'^\s*(Left|Top|Width|Height|TabOrder)\s*=\s*(-?\d+)\s*$')
RE_TEXT = re.compile(r'^\s*(Caption|DataField|Hint|FocusControl|Enabled|Visible|ReadOnly|TabVisible)\s*=\s*(.+?)\s*$')
RE_PIXELS = re.compile(r'^\s*PixelsPerInch\s*=\s*(\d+)')
RE_FIRST = re.compile(r'^\s*(?:object|inherited|inline)\s+\w+\s*:\s*(\w+)', re.I)
BOM = ('\xef\xbb\xbf', '﻿')
SKIP_DIRS = {'.git', '__history', '__recovery', 'node_modules', 'win32', 'win64', '.orquestrador-evidencias'}


class DfmObject:
    def __init__(self, name, cls, parent=None):
        self.name, self.cls, self.parent = name, cls, parent
        self.left = self.top = self.width = self.height = None
        self.caption = self.data_field = self.focus_control = self.hint = ''
        self.flags = {}   # Enabled, Visible, ReadOnly, TabVisible as written
        self.children = []

    def path(self):
        """Names from the form down to this object, separated by '/' (the root is left out)."""
        parts, o = [], self
        while o and o.parent:
            parts.append(o.name)
            o = o.parent
        return '/'.join(reversed(parts))

    def __repr__(self):
        return f'<{self.cls} {self.name}>'


def decode_string(value):
    """Converts 'Usu'#225'rio' into 'Usuário'."""
    out, i = [], 0
    while i < len(value):
        c = value[i]
        if c == "'":
            j = i + 1
            while j < len(value):
                if value[j] == "'" and j + 1 < len(value) and value[j + 1] == "'":
                    out.append("'")
                    j += 2
                    continue
                if value[j] == "'":
                    break
                out.append(value[j])
                j += 1
            i = j + 1
        elif c == '#':
            m = re.match(r'#(\d+)', value[i:])
            if not m:
                break
            out.append(chr(int(m.group(1))))
            i += len(m.group(0))
        else:
            i += 1
    return ''.join(out)


def _without_bom(txt):
    for b in BOM:
        if txt.startswith(b):
            return txt[len(b):]
    return txt


def read_text(path):
    """Text of a .dfm. Text .dfm files are ASCII with #nnn escapes; UTF-8 (with BOM) also appears."""
    with open(path, 'rb') as f:
        raw = f.read()
    if raw.startswith(b'\xef\xbb\xbf'):
        return raw[3:].decode('utf-8', 'replace')
    return _without_bom(raw.decode('latin-1'))


def parse(text, source='.dfm'):
    """Parses the text of a .dfm. Returns (root, pixels_per_inch)."""
    root, pixels, item_depth, stack = None, 96, 0, []
    for line in text.splitlines():
        s = line.strip()
        if s.endswith('<'):          # collection (columns, panels...): skipped
            item_depth += 1
            continue
        if item_depth:
            if s.endswith('>'):
                item_depth -= 1
            continue
        m = RE_OBJECT.match(line)
        if m:
            obj = DfmObject(m.group(2) or '', m.group(3), stack[-1] if stack else None)
            if stack:
                stack[-1].children.append(obj)
            else:
                root = obj
            stack.append(obj)
            continue
        if s == 'end':
            if stack:
                stack.pop()
            continue
        if not stack:
            continue
        current = stack[-1]
        m = RE_INT.match(line)
        if m:
            if m.group(1) != 'TabOrder':
                setattr(current, m.group(1).lower(), int(m.group(2)))
            continue
        m = RE_TEXT.match(line)
        if m:
            key, value = m.group(1), m.group(2)
            if key == 'FocusControl':
                current.focus_control = value
            elif key in ('Enabled', 'Visible', 'ReadOnly', 'TabVisible'):
                current.flags[key] = value
            else:
                setattr(current, {'Caption': 'caption', 'DataField': 'data_field', 'Hint': 'hint'}[key], decode_string(value))
            continue
        m = RE_PIXELS.match(line)
        if m and current is root:
            pixels = int(m.group(1))
    if root is None:
        raise ValueError(f'Não foi possível ler o .dfm {source} (formato binário ou vazio)')
    return root, pixels


def read(path):
    return parse(read_text(path), path)


def walk(obj):
    yield obj
    for c in obj.children:
        yield from walk(c)


def first_class(path):
    """Class declared on the first line of a .dfm ('' when unreadable or binary)."""
    try:
        with open(path, 'rb') as f:
            head = f.read(400)
    except OSError:
        return ''
    if head.startswith(b'\xef\xbb\xbf'):
        head = head[3:]
    lines = head.decode('latin-1').splitlines()
    m = RE_FIRST.match(lines[0]) if lines else None
    return m.group(1) if m else ''


class DfmIndex:
    """Finds the .dfm of a form or frame class among the sources. Built once per folder,
    by the first line of every .dfm (the class it declares)."""

    def __init__(self, sources):
        self.sources = os.path.abspath(sources) if sources else ''
        self._paths = None
        self._parsed = {}

    def paths(self):
        if self._paths is None:
            found = {}
            if self.sources and os.path.isdir(self.sources):
                for folder, dirs, files in os.walk(self.sources):
                    dirs[:] = sorted(d for d in dirs if d.lower() not in SKIP_DIRS)
                    for name in sorted(files):
                        if name.lower().endswith('.dfm'):
                            p = os.path.join(folder, name)
                            cls = first_class(p).lower()
                            if cls and cls not in found:
                                found[cls] = p
            self._paths = found
        return self._paths

    def path_of(self, cls):
        return self.paths().get(str(cls).lower(), '')

    def for_class(self, cls):
        """(root, pixels) of the class, or None when it has no readable .dfm."""
        key = str(cls).lower()
        if key not in self._parsed:
            p = self.path_of(key)
            try:
                self._parsed[key] = read(p) if p else None
            except (OSError, ValueError):
                self._parsed[key] = None
        return self._parsed[key]


def clean_caption(txt):
    """'&Salvar <F6>' -> 'Salvar'; 'Título *:' -> 'Título'."""
    t = re.sub(r'\s*<[^>]+>\s*$', '', str(txt).replace('&', ''))
    return t.strip(' \t\r\n:*')


LABELS = ('TLabel', 'TStaticText', 'TJvLabel')


def label_for(obj):
    """Caption of the TLabel that names a component: its FocusControl; otherwise the label to
    the left on the same line; otherwise the label just above."""
    if not obj.parent:
        return ''
    labels = [i for i in obj.parent.children if i.cls in LABELS and i.caption]
    for lb in labels:
        if lb.focus_control and lb.focus_control.lower() == obj.name.lower():
            return clean_caption(lb.caption)
    if obj.left is None or obj.top is None:
        return ''
    best, best_dist = '', 1e9
    for lb in labels:
        if lb.left is None or lb.top is None:
            continue
        right, dy = lb.left + (lb.width or 0), obj.top - lb.top
        if abs(dy) <= 8 and right <= obj.left + 4:
            dist = obj.left - right                                       # left, same line
        elif 0 < dy <= 30 and lb.left - 10 <= obj.left <= lb.left + max(lb.width or 0, 40):
            dist = 1000 + dy                                              # above
        else:
            continue
        if dist < best_dist:
            best, best_dist = lb.caption, dist
    return clean_caption(best)

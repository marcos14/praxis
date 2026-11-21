# -*- coding: utf-8 -*-
"""Message boxes and dialogs.

Windows message boxes (#32770) expose the text in Static children and the buttons as Button
windows. Dialogs that draw their text (Delphi's message form, task dialogs) are read through
Ctrl+C, which copies the whole dialog as text in every one of them.
"""
import re
import unicodedata

from . import win32 as w
from .errors import RobotError

# Buttons may come in the language of Windows or of the program: Sim = Yes, and so on.
SYNONYMS = [{'sim', 'yes'}, {'não', 'nao', 'no'}, {'ok'}, {'cancelar', 'cancel'}, {'abortar', 'abort'},
            {'repetir', 'tentar novamente', 'retry'}, {'ignorar', 'ignore'}, {'fechar', 'close'},
            {'ajuda', 'help'}, {'todos', 'all', 'sim para todos', 'yes to all'}, {'não para todos', 'no to all'}]


def fold(txt):
    """Lowercase without accents, accelerator (&) or trailing colon."""
    t = unicodedata.normalize('NFKD', str(txt).replace('&', '')).encode('ascii', 'ignore').decode()
    return re.sub(r'\s+', ' ', t).strip(' :').lower()


def same_button(asked, caption):
    a, c = fold(asked), fold(caption)
    if a == c:
        return True
    return any(a in {fold(x) for x in group} and c in {fold(x) for x in group} for group in SYNONYMS)


def parse_copied(txt):
    """Message of a dialog copied with Ctrl+C.

    Message boxes and Delphi message forms: sections between lines of dashes (title, message,
    buttons). Task dialogs: [Window Title], [Main Instruction], [Content] blocks, buttons last."""
    lines = str(txt or '').replace('\r\n', '\n').replace('\r', '\n').split('\n')
    if any(re.fullmatch(r'-{10,}', ln.strip()) for ln in lines):
        sections, current = [], []
        for ln in lines:
            if re.fullmatch(r'-{10,}', ln.strip()):
                if current:
                    sections.append('\n'.join(current).strip())
                current = []
            else:
                current.append(ln)
        if current and '\n'.join(current).strip():
            sections.append('\n'.join(current).strip())
        return sections[1] if len(sections) >= 2 else (sections[0] if sections else '')
    blocks = [b.strip() for b in '\n'.join(lines).split('\n\n') if b.strip()]
    out = []
    for b in blocks:
        first, _, rest = b.partition('\n')
        if first.strip() == '[Window Title]':
            continue
        if re.fullmatch(r'(\[[^\]]+\]\s*)+', b.replace('\n', ' ')):
            continue   # the button row
        out.append(rest.strip() if re.fullmatch(r'\[[^\]]+\]', first.strip()) else b)
    return '\n'.join(x for x in out if x).strip()


class Dialog:
    """A message box or dialog of the program under test."""

    def __init__(self, h, button_classes=('Button',)):
        self.h = h
        self.button_classes = button_classes
        self._text = None

    @property
    def title(self):
        return w.text(self.h)

    @property
    def text(self):
        if self._text is None:
            statics = [w.text(c) for c in w.children(self.h) if w.class_name(c) == 'Static']
            self._text = '\n'.join(t for t in statics if t).strip() or parse_copied(w.copy_window_text(self.h))
        return self._text

    def _button_windows(self):
        return [c for c in w.descendants(self.h) if w.class_name(c) in self.button_classes and w.visible(c)]

    @property
    def buttons(self):
        return [w.text(c).replace('&', '') for c in self._button_windows()]

    def open(self):
        return w.exists(self.h) and w.visible(self.h)

    def respond(self, label='OK'):
        """Clicks the button by its caption (Sim, Não, OK, Cancelar or their English names)."""
        target = next((c for c in self._button_windows() if same_button(label, w.text(c))), None)
        if not target:
            shown = ', '.join(self.buttons) or 'nenhum botão visível ao robô (diálogo desenhado; use Pressionar Tecla {ENTER} ou {ESC})'
            raise RobotError(f'O botão "{label}" não existe na mensagem "{self.title}". Botões: {shown}')
        w.post(target, w.C.BM_CLICK)
        # A dialog that opened right after another window closed may not be in front yet and
        # lose the click: confirm it closed; otherwise bring it forward and click again.
        for _ in range(4):
            w.sleep_ms(400)
            if not self.open():
                return
            w.bring_to_front(self.h, attempts=2)
            if w.exists(target):
                w.post(target, w.C.BM_CLICK)
        if self.open():
            raise RobotError(f'Cliquei em "{label}", mas a mensagem "{self.title}" continua aberta.')

    def __repr__(self):
        return f'<Dialog {self.title!r}>'

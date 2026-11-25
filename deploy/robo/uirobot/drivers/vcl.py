# -*- coding: utf-8 -*-
"""Driver for Delphi/VCL programs: real windows plus the .dfm files of the sources.

Derived from the screen map, the locator and the library of the QA team's
automation. Each control on screen gets the NAME, LABEL and DATA FIELD of its component by
matching class and position with the .dfm of its form or frame. A component is found by:

    EditNome                                   component name (from the .dfm)
    Nome / NOME_CLIENTE / Salvar               label, data field or caption (first visible)
    PageControl1/TabCadastro/EditNome          path of names from the screen ('.' also works)
    FrameCadastro/ButtonInserir                inside frames and toolbars
    Window(TButton, &Sim, 1)                   child window by class/text/index (wildcards * ?)
    Processo(App)/Window(#32770, Aviso)        from the windows of a process (absolute)

Components that are not windows (TToolButton, TSpeedButton, TLabel) are placed by the .dfm.
"""
import re
import time
import unicodedata

from .. import win32 as _win32
from ..dfm import DfmIndex, clean_caption, label_for, walk
from ..dialogs import Dialog
from ..errors import RobotError
from ..paths import FUNC, func_args, is_path, match_text, split_path
from . import Driver, Element

# Controls with their own caption (button, tab, group) do not take a TLabel as label.
NO_LABEL = {'TBitBtn', 'TButton', 'TSpeedButton', 'TCheckBox', 'TDBCheckBox', 'TRadioButton',
            'TGroupBox', 'TRadioGroup', 'TDBRadioGroup', 'TTabSheet', 'TPageControl', 'TPanel',
            'TToolBar', 'TStatusBar', 'TDBGrid', 'TStringGrid'}
# Windows that Delphi creates inside other components; they are not in the .dfm.
INTERNAL = {'TBtnWinControl', 'TInplaceEdit', 'TDBGridInplaceEdit', 'TwwInplaceEdit'}
DIALOG_CLASSES = {'#32770', 'TMessageForm'}
BUTTON_CLASSES = ('Button', 'TButton', 'TBitBtn')
EDIT_CLASSES = re.compile(r'edit|memo|mask', re.I)
PLAIN_EDIT = re.compile(r'^(T(DB)?Edit|TMemo|TDBMemo|TLabeledEdit|TButtonedEdit|Edit)$')
TYPED_CLASSES = re.compile(r'edit|combo|memo|lookup|date|mask', re.I)
NAME_HINTS = [(r'^(grid|grd|dbg)', r'grid'), (r'^(btn|button|bt)', r'button|btn'), (r'^(edt|edit|txt)', r'edit'),
              (r'^(cmb|cbo|combo)', r'combo'), (r'^(chk|check)', r'check')]


def fold(txt):
    """Lowercase without accents."""
    return unicodedata.normalize('NFKD', str(txt)).encode('ascii', 'ignore').decode().lower()


def norm(txt):
    return re.sub(r'[^a-z0-9]', '', fold(txt))


def choose(w, windows, cls, txt='*', index=1):
    """Window(class, text, index). The index counts among windows of the class; when there is
    no n-th window with the text, the first with the text wins (e.g. "&Não" with index 2)."""
    n = (int(index or 1) if str(index or '').strip().isdigit() else 1) - 1
    txt = '*' if txt in ('', None) else txt
    of_class = [d for d in windows if match_text(cls, w.class_name(d))]
    with_text = [d for d in of_class if match_text(txt, w.text(d))]
    if n < len(with_text):
        return with_text[n]
    if txt != '*' and with_text:
        return with_text[0]
    return of_class[n] if txt == '*' and n < len(of_class) else None


class Control:
    """A control on screen with the name of its component, when it was found in the .dfm."""

    def __init__(self, w, handle, name, cls, label, data_field, path, obj=None):
        self.w, self.handle, self.name, self.cls, self.label = w, handle, name, cls, label
        self.data_field, self.path, self.obj = data_field, path, obj

    def text(self):
        return self.w.text(self.handle)

    def enabled(self):
        return self.w.enabled(self.handle)

    def visible(self):
        return self.w.visible(self.handle)

    def __repr__(self):
        return f'<{self.cls} {self.name or "?"} label={self.label!r}>'


def map_controls(w, form, root, pixels=96):
    """Walks the window tree and the .dfm tree together, matching class and position."""
    scale = w.dpi(form) / (pixels or 96)
    tolerance = max(4, int(4 * scale))
    result = []
    by_parent = {}
    for h in w.descendants(form):
        by_parent.setdefault(w.parent(h), []).append(h)

    def position(h):
        r = w.rect(h)
        return w.to_client(w.parent(h), r.left, r.top)

    def visit(h_parent, o_parent):
        handles = by_parent.get(h_parent, [])
        classes = [w.class_name(h) for h in handles]
        found = []
        for h, cls in zip(handles, classes):
            if cls in INTERNAL:
                continue
            match = None
            if o_parent is not None:
                same = [o for o in o_parent.children if o.cls == cls]
                if len(same) == 1 and (same[0].left is None or cls == 'TTabSheet' or classes.count(cls) == 1):
                    match = same[0]   # the only one of its class on both sides
                elif same:
                    x, y = position(h)
                    best = None
                    for o in same:
                        if o.left is None or o.top is None:
                            continue
                        d = abs(o.left * scale - x) + abs(o.top * scale - y)
                        if best is None or d < best[0]:
                            best = (d, o)
                    if best and best[0] <= tolerance * 2:
                        match = best[1]
                    elif cls == 'TTabSheet':   # hidden tabs sit out of place: match by caption
                        caption = w.text(h).replace('&', '')
                        match = next((o for o in same if o.caption.replace('&', '') == caption), None)
            found.append([h, cls, match])
        # An aligned control (alRight, alBottom) leaves its design position when the form does
        # not fit the screen and shrinks. When one window and one component of a class are left
        # without a pair under the same parent, they are each other's.
        if o_parent is not None:
            used = {id(m) for _, _, m in found if m is not None}
            for cls in {c for _, c, m in found if m is None}:
                windows = [f for f in found if f[1] == cls and f[2] is None]
                free = [o for o in o_parent.children if o.cls == cls and id(o) not in used]
                if len(windows) == 1 and len(free) == 1:
                    windows[0][2] = free[0]
        for h, cls, match in found:
            result.append(Control(w, h, match.name if match else '', cls,
                                  label_for(match) if match and cls not in NO_LABEL else '',
                                  match.data_field if match else '', match.path() if match else '', match))
            visit(h, match)
    visit(form, root)
    return result


class Virtual:
    """A component that is not a window: toolbar button (TToolButton) or graphic control."""

    def __init__(self, kind, name, caption='', bar=0, index=-1, parent=0, x=0, y=0, w_=20, h_=20, cls=''):
        self.kind, self.name, self.caption, self.cls = kind, name, caption, cls
        self.bar, self.index, self.parent = bar, index, parent
        self.x, self.y, self.w, self.h = x, y, w_, h_

    @property
    def window(self):
        return self.bar if self.kind == 'bar' else self.parent


class VclElement(Element):
    def __init__(self, driver, target, name):
        self.d, self.w, self.target, self.name = driver, driver.w, target, name

    @property
    def virtual(self):
        return isinstance(self.target, Virtual)

    def window(self):
        return 0 if self.virtual else self.target

    def _hwnd(self):
        return self.target.window if self.virtual else self.target

    def exists(self):
        return self.w.exists(self._hwnd())

    def visible(self):
        return self.w.visible(self._hwnd())

    def enabled(self):
        t = self.target
        if self.virtual:
            return self.w.toolbar_enabled(t.bar, t.index) if t.kind == 'bar' else self.w.enabled(t.parent)
        return self.w.enabled(t)

    def text(self):
        return str(self.target.caption or '') if self.virtual else self.w.text(self.target)

    def kind(self):
        return (self.target.cls or 'componente gráfico') if self.virtual else self.w.class_name(self.target)

    def click(self, double=False):
        t, w = self.target, self.w
        if not self.virtual:
            w.activate(t)
            w.click(t, double=double, what=self.name)
        elif t.kind == 'bar':
            r = w.toolbar_rect(t.bar, t.index)
            if not r:
                raise RobotError(f'Não achei a posição do botão {t.name} na barra de ferramentas.')
            w.activate(t.bar)
            w.click(t.bar, (r.left + r.right) // 2, (r.top + r.bottom) // 2, double, self.name)
        else:
            w.activate(t.parent)
            w.click(t.parent, t.x + t.w // 2, t.y + t.h // 2, double, self.name)
        self.d.forget()

    def press(self):
        if self.virtual:
            return self.click()
        self.w.bring_to_front(self.target, attempts=2)   # BM_CLICK may be lost by an inactive window
        self.w.post(self.target, self.w.C.BM_CLICK)
        self.d.forget()

    def _focus(self):
        """Puts the keyboard focus in the control; refuses to type elsewhere."""
        h, w = self._hwnd(), self.w
        w.activate(h)
        try:
            w.focus_keyboard(h)
        except Exception:
            pass   # the click below gives the focus
        w.sleep_ms(80)
        if not w.focus_inside(h):
            if TYPED_CLASSES.search(w.class_name(h)):
                w.click(h, what=self.name)
                w.sleep_ms(150)
            if not w.focus_inside(h):
                raise RobotError(f'Não digitei em {self.name}: o foco do teclado não foi para ele '
                                 f'(está em {w.describe(w.focused(h))})')
        return h

    def type_keys(self, keys):
        h = self._focus()
        self.w.type_keys(keys, 25)
        self.w.sleep_ms(250)
        return h

    def fill(self, value, leave=True):
        """Selects the content, types the value as a person would and leaves with TAB (which
        runs the validations of the screen). Returns the text right after typing."""
        w, value = self.w, str(value)
        if self.virtual:
            raise RobotError(f'{self.name} não é um campo de digitação.')
        if not w.enabled(self.target):
            raise RobotError(f'O campo "{self.name}" está DESABILITADO.')
        h = self._focus()
        cls = w.class_name(h)
        if re.search(r'ComboBox$', cls) and self._choose_in_combo(h, value):
            typed = w.text(h)
        else:
            if EDIT_CLASSES.search(cls):
                w.send(h, w.C.EM_SETSEL, 0, -1)
            else:
                w.type_keys('^a', 20)
            w.type_keys('{BACKSPACE}', 20)
            w.type_keys(w.escape(value), 20)
            w.sleep_ms(100)
            typed = w.text(h)
            if value and not typed and PLAIN_EDIT.match(cls):
                raise RobotError(f'Digitei "{value}" em {self.name}, mas o campo continuou vazio.')
        if leave:
            w.type_keys('{TAB}')
        w.sleep_ms(400)
        self.d.forget()
        return typed

    def _choose_in_combo(self, h, value):
        """List combo: typing may not change the item, so walk with the arrows until the
        caption shows up. False when the caption is not in the list (then it types)."""
        w, target = self.w, clean_caption(value).lower()
        if not target:
            return False
        for arrow in ('{UP}', '{DOWN}'):
            previous = None
            for _ in range(60):
                current = clean_caption(w.text(h)).lower()
                if current == target:
                    return True
                if current == previous:   # end of the list
                    break
                previous = current
                w.type_keys(arrow, 20)
                w.sleep_ms(100)
        return False

    def close(self):
        if not self.virtual:
            self.w.activate(self.target)
            self.w.post(self.target, self.w.C.WM_CLOSE)
        self.w.sleep_ms(800)
        self.d.forget()

    def _tab_control(self):
        if self.virtual or not re.search(r'PageControl|TabControl|SysTabControl32', self.w.class_name(self.target)):
            raise RobotError(f'{self.name} não é um controle de abas.')
        return self.target

    def tabs(self):
        h = self._tab_control()
        return [self.w.tab_text(h, i) for i in range(self.w.tab_count(h))]

    def select_tab(self, caption):
        h = self._tab_control()
        target = clean_caption(caption).lower()
        captions = self.tabs()
        for i, c in enumerate(captions):
            if clean_caption(c).lower() == target or fold(clean_caption(c)) == fold(target):
                self.w.activate(h)
                self.w.tab_select(h, i)
                self.w.sleep_ms(500)
                self.d.forget()
                return
        raise RobotError(f'A aba "{caption}" não existe em {self.name}. Abas: {", ".join(captions)}')

    def _list_kind(self):
        cls = '' if self.virtual else self.w.class_name(self.target)
        if re.search(r'ListView|SysListView32', cls):
            return 'listview'
        if re.search(r'ListBox', cls):
            return 'listbox'
        if re.search(r'ComboBox', cls):
            return 'combo'
        if re.search(r'Grid', cls):
            raise RobotError(f'{self.name} ({cls}) é uma grade desenhada pelo próprio programa: o conteúdo não é '
                             'exposto ao Windows. Confira pelo efeito (outra tela, mensagem, arquivo) ou pelo print.')
        raise RobotError(f'{self.name} ({cls or self.kind()}) não é uma lista que o robô saiba ler.')

    def rows(self):
        kind = self._list_kind()
        if kind == 'listview':
            return self.w.listview_rows(self.target)
        if kind == 'listbox':
            return self.w.listbox_rows(self.target)
        return [[x] for x in self.w.combo_items(self.target)]

    def select_row(self, index):
        kind, w, h = self._list_kind(), self.w, self.target
        if kind == 'listview':
            r = w.listview_item_rect(h, index)
            if not r:
                raise RobotError(f'Não achei a posição da linha {index + 1} de {self.name}.')
            x, y = r.left + min(20, max(1, (r.right - r.left) // 2)), (r.top + r.bottom) // 2
        elif kind == 'listbox':
            x, y = w.listbox_item_point(h, index)
        else:
            raise RobotError(f'Escolha o item de {self.name} com Preencher Campo.')
        w.activate(h)
        w.click(h, x, y, what=f'{self.name} (linha {index + 1})')
        w.sleep_ms(300)
        self.d.forget()


class ToolButton:
    def __init__(self, driver, bar, index, name, hint):
        self.d, self.bar, self.index, self.name, self.hint = driver, bar, index, name, hint

    def enabled(self):
        return self.d.w.toolbar_enabled(self.bar, self.index)

    def click(self):
        VclElement(self.d, Virtual('bar', self.name, self.hint, bar=self.bar, index=self.index, cls='TToolButton'), self.name).click()


class VclDriver(Driver):
    name = 'vcl'
    CACHE_SECONDS = 1.5

    def __init__(self, sources, win=None):
        self.w = win or _win32
        self.index = DfmIndex(sources)
        self._maps = {}   # hwnd -> (time, controls)

    def forget(self):
        self._maps.clear()

    def wrap(self, window, name):
        return VclElement(self, window, name)

    def dfm_of(self, h):
        return self.index.for_class(self.w.class_name(h))

    def controls_of(self, h, dfm, refresh=False):
        cached = self._maps.get(h)
        if cached and not refresh and time.time() - cached[0] < self.CACHE_SECONDS:
            return cached[1]
        controls = map_controls(self.w, h, dfm[0], dfm[1])
        self._maps[h] = (time.time(), controls)
        return controls

    def controls(self, screen, refresh=False):
        dfm = self.dfm_of(screen)
        if dfm:
            return self.controls_of(screen, dfm, refresh)
        return map_controls(self.w, screen, None)   # no sources: found by caption only

    def owner_with_dfm(self, h):
        """The window that owns the .dfm of h: itself or the nearest ancestor whose class has a .dfm."""
        x = h
        while x:
            d = self.dfm_of(x)
            if d:
                return x, d
            x = self.w.parent(x)
        return None

    # ------------------------------------------------------------ finding

    def find(self, screen, key, process=None):
        key = str(key).strip()
        if not key:
            return None
        if is_path(key):
            target = self.resolve(screen, split_path(key), process)
        else:
            target = self._by_key(screen, key) or self.find_child(screen, key)
        return VclElement(self, target, key) if target else None

    def _by_key(self, screen, key):
        """Component name, data field, label, caption or start of the caption; then the same
        ignoring accents. When it repeats, the first visible wins."""
        k, f = key.lower(), fold(key)
        rules = [lambda c, t: c.name.lower() == k, lambda c, t: c.data_field.lower() == k, lambda c, t: c.label.lower() == k,
                 lambda c, t: t.lower() == k, lambda c, t: fold(c.label) == f, lambda c, t: fold(t) == f,
                 lambda c, t: bool(f) and fold(t).startswith(f)]
        for refresh in (False, True):
            entries = [(c, clean_caption(c.text())) for c in self.controls(screen, refresh)]
            for rule in rules:
                found = [c for c, t in entries if rule(c, t)]
                if found:
                    return next((c for c in found if c.visible()), found[0]).handle
        return None

    def resolve(self, screen, parts, process=None):
        """hwnd | Virtual | None for a path."""
        w = self.w
        parts = list(parts)
        m = FUNC.match(parts[0])
        if m and m.group(1).lower() in ('processo', 'process'):
            pid = process(func_args(m.group(2))[0]) if process else 0
            if not pid or len(parts) < 2:
                return None
            head = parts[1]
            parts = parts[2:]
            windows = w.process_windows(pid, only_visible=False)
            shown = [x for x in windows if w.visible(x)]
            m2 = FUNC.match(head)
            if m2 and m2.group(1).lower() == 'window':
                a = func_args(m2.group(2)) + ['*', '1']
                current = choose(w, shown, a[0], a[1], a[2])
            else:
                current = next((x for x in shown + windows if self.screen_matches(x, head)), None)
        else:
            current = screen
        for part in parts:
            if not current or isinstance(current, Virtual):
                return None
            m = FUNC.match(part)
            if m and m.group(1).lower() == 'window':
                a = func_args(m.group(2)) + ['*', '1']
                current = choose(w, w.children(current), a[0], a[1], a[2])
            else:
                current = self.find_child(current, part)
        return current

    def screen_matches(self, window, key):
        w, k = self.w, str(key).strip()
        cls = w.class_name(window)
        if cls.lower() in (k.lower(), 't' + k.lower()):
            return True
        d = self.dfm_of(window)
        if d and d[0].name.lower() == k.lower():
            return True
        return ('*' in k or '?' in k) and match_text(k, w.text(window))

    def find_child(self, parent_h, name):
        """Component `name` inside the window parent_h: hwnd, Virtual or None."""
        w = self.w
        low = name.lower()
        # 0) child form by class (e.g. an MDI child), at once
        child = next((d for d in w.children(parent_h) if w.class_name(d).lower() in (low, 't' + low)), None)
        if child:
            return child
        # 1) in the .dfm of the form/frame that contains the parent (the common case)
        owner = self.owner_with_dfm(parent_h)
        for refresh in (False, True):
            if owner:
                c = next((x for x in self.controls_of(owner[0], owner[1], refresh)
                          if x.name.lower() == low and w.is_descendant(parent_h, x.handle)), None)
                if c:
                    return c.handle
            # 2) frames and child forms that have their own .dfm
            for d in w.descendants(parent_h):
                if owner and d == owner[0]:
                    continue
                dd = self.dfm_of(d)
                if not dd:
                    continue
                if dd[0].name.lower() == low:
                    return d
                c = next((x for x in self.controls_of(d, dd, refresh) if x.name.lower() == low), None)
                if c:
                    return c.handle
                v = self._virtual(d, dd, d, name)
                if v:
                    return v
        # 3) components that are not windows (TToolButton, TSpeedButton, TLabel): placed by the .dfm
        if owner:
            v = self._virtual(owner[0], owner[1], parent_h, name)
            if v:
                return v
        # 4) window without .dfm here: by the type the name suggests
        return self._by_type(parent_h, name)

    def _virtual(self, owner_h, dfm, parent_h, name):
        root, pixels = dfm
        node = next((o for o in walk(root) if o.name.lower() == name.lower()), None)
        if not node or not node.parent:
            return None
        controls = self.controls_of(owner_h, dfm)
        node_parent = next((c.handle for c in controls if c.obj is node.parent), None) or (owner_h if node.parent is root else None)
        if not node_parent:
            return None
        if node.cls == 'TToolButton':
            siblings = sorted((o for o in node.parent.children if o.cls == 'TToolButton'), key=lambda o: (o.top or 0, o.left or 0))
            return Virtual('bar', node.name, node.caption or node.hint, bar=node_parent, index=siblings.index(node), cls=node.cls)
        if node.left is None or node.top is None:
            return None
        scale = self.w.dpi(owner_h) / (pixels or 96)
        return Virtual('graphic', node.name, node.caption, parent=node_parent, x=round(node.left * scale), y=round(node.top * scale),
                       w_=round((node.width or 20) * scale), h_=round((node.height or 20) * scale), cls=node.cls)

    def _by_type(self, parent_h, name):
        w = self.w
        hint = next(((a, b) for a, b in NAME_HINTS if re.match(a, name, re.I)), None)
        if not hint:
            return None
        # the small button inside a combo/date/spin is never the button the test wants
        candidates = [d for d in w.descendants(parent_h) if re.search(hint[1], w.class_name(d), re.I)
                      and not ('button' in hint[1] and re.search(r'combo|drop|spin|date', w.class_name(d), re.I)) and w.visible(d)]
        if len(candidates) == 1:
            return candidates[0]
        # several of the type: only the one whose caption is in the name (btnConfirmar ->
        # "Confirmar"); never guess the first, or the robot would click the wrong control
        target = norm(re.sub(hint[0], '', name, flags=re.I))
        by_text = [d for d in candidates if (lambda t: t and (t == target or target in t))(norm(w.text(d)))] if target else []
        return by_text[0] if len(by_text) == 1 else None

    # ------------------------------------------------------------ screens

    def toolbar_buttons(self, screen):
        items = []
        for c in self.controls(screen):
            if c.cls != 'TToolBar' or not c.obj:
                continue
            buttons = sorted((o for o in c.obj.children if o.cls == 'TToolButton'), key=lambda o: (o.top or 0, o.left or 0))
            for i in range(min(self.w.toolbar_count(c.handle), len(buttons))):
                if not re.match(r'^(separador|separator)', buttons[i].name, re.I):
                    items.append(ToolButton(self, c.handle, i, buttons[i].name, buttons[i].hint or buttons[i].caption))
        return items

    def is_dialog(self, window):
        return self.w.class_name(window) in DIALOG_CLASSES

    def dialog(self, window):
        return Dialog(window, BUTTON_CLASSES)

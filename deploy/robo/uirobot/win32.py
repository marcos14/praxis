# -*- coding: utf-8 -*-
"""Windows access (user32/kernel32/gdi32) through ctypes.

Derived from the Windows access module of the QA team's automation. Windows are numbers (HWND).
VCL controls (TEdit, TButton, TPageControl, TToolBar...) are real windows, so their text,
state and position can be read, and real mouse and keyboard input reaches them (SendInput).
Common controls that keep data in structures (toolbar, tabs, list view) are read by writing
and reading memory of the target process (VirtualAllocEx/ReadProcessMemory).

Every synchronous call into the target process is bounded: a handler that opens a modal
window would otherwise keep the robot waiting until someone closes it.
"""
import ctypes
import os
import re
import struct
import sys
import threading
import time

WINDOWS = sys.platform == 'win32'

HWND = ctypes.c_ssize_t   # handles as integers
LPARAM = ctypes.c_ssize_t
WPARAM = ctypes.c_size_t
BOOL = ctypes.c_int
UINT = ctypes.c_uint32


class RECT(ctypes.Structure):
    _fields_ = [('left', ctypes.c_int32), ('top', ctypes.c_int32), ('right', ctypes.c_int32), ('bottom', ctypes.c_int32)]


class POINT(ctypes.Structure):
    _fields_ = [('x', ctypes.c_int32), ('y', ctypes.c_int32)]


class KEYBDINPUT(ctypes.Structure):
    _fields_ = [('wVk', ctypes.c_uint16), ('wScan', ctypes.c_uint16), ('dwFlags', ctypes.c_uint32),
                ('time', ctypes.c_uint32), ('dwExtraInfo', ctypes.c_size_t)]


class MOUSEINPUT(ctypes.Structure):
    _fields_ = [('dx', ctypes.c_int32), ('dy', ctypes.c_int32), ('mouseData', ctypes.c_uint32),
                ('dwFlags', ctypes.c_uint32), ('time', ctypes.c_uint32), ('dwExtraInfo', ctypes.c_size_t)]


class _INPUT_U(ctypes.Union):
    _fields_ = [('mi', MOUSEINPUT), ('ki', KEYBDINPUT)]


class INPUT(ctypes.Structure):
    _fields_ = [('type', ctypes.c_uint32), ('u', _INPUT_U)]


EnumProc = getattr(ctypes, 'WINFUNCTYPE', ctypes.CFUNCTYPE)(BOOL, HWND, LPARAM)


class _Api:
    """Bound Windows functions. Outside Windows (unit tests of pure logic) it stays empty."""


api = _Api()
kernel32 = None

if WINDOWS:
    user32 = ctypes.WinDLL('user32', use_last_error=True)
    kernel32 = ctypes.WinDLL('kernel32', use_last_error=True)
    gdi32 = ctypes.WinDLL('gdi32', use_last_error=True)

    def _f(lib, name, res, *args):
        fn = getattr(lib, name)
        fn.restype, fn.argtypes = res, list(args)
        return fn

    api.EnumWindows = _f(user32, 'EnumWindows', BOOL, EnumProc, LPARAM)
    api.EnumChildWindows = _f(user32, 'EnumChildWindows', BOOL, HWND, EnumProc, LPARAM)
    api.GetClassNameW = _f(user32, 'GetClassNameW', ctypes.c_int, HWND, ctypes.c_wchar_p, ctypes.c_int)
    api.IsWindow = _f(user32, 'IsWindow', BOOL, HWND)
    api.IsWindowVisible = _f(user32, 'IsWindowVisible', BOOL, HWND)
    api.IsWindowEnabled = _f(user32, 'IsWindowEnabled', BOOL, HWND)
    api.IsIconic = _f(user32, 'IsIconic', BOOL, HWND)
    api.IsChild = _f(user32, 'IsChild', BOOL, HWND, HWND)
    api.GetParent = _f(user32, 'GetParent', HWND, HWND)
    api.GetAncestor = _f(user32, 'GetAncestor', HWND, HWND, UINT)
    api.WindowFromPoint = _f(user32, 'WindowFromPoint', HWND, POINT)
    api.GetWindowRect = _f(user32, 'GetWindowRect', BOOL, HWND, ctypes.POINTER(RECT))
    api.GetClientRect = _f(user32, 'GetClientRect', BOOL, HWND, ctypes.POINTER(RECT))
    api.ClientToScreen = _f(user32, 'ClientToScreen', BOOL, HWND, ctypes.POINTER(POINT))
    api.ScreenToClient = _f(user32, 'ScreenToClient', BOOL, HWND, ctypes.POINTER(POINT))
    api.GetWindowThreadProcessId = _f(user32, 'GetWindowThreadProcessId', UINT, HWND, ctypes.POINTER(UINT))
    api.SetForegroundWindow = _f(user32, 'SetForegroundWindow', BOOL, HWND)
    api.BringWindowToTop = _f(user32, 'BringWindowToTop', BOOL, HWND)
    api.GetForegroundWindow = _f(user32, 'GetForegroundWindow', HWND)
    api.ShowWindow = _f(user32, 'ShowWindow', BOOL, HWND, ctypes.c_int)
    api.SetWindowPos = _f(user32, 'SetWindowPos', BOOL, HWND, HWND, ctypes.c_int, ctypes.c_int, ctypes.c_int, ctypes.c_int, UINT)
    api.AttachThreadInput = _f(user32, 'AttachThreadInput', BOOL, UINT, UINT, BOOL)
    api.GetFocus = _f(user32, 'GetFocus', HWND)
    api.SetFocus = _f(user32, 'SetFocus', HWND, HWND)
    api.SendMessageTimeoutW = _f(user32, 'SendMessageTimeoutW', LPARAM, HWND, UINT, WPARAM, LPARAM, UINT, UINT, ctypes.POINTER(ctypes.c_size_t))
    api.PostMessageW = _f(user32, 'PostMessageW', BOOL, HWND, UINT, WPARAM, LPARAM)
    api.SendInput = _f(user32, 'SendInput', UINT, UINT, ctypes.POINTER(INPUT), ctypes.c_int)
    api.VkKeyScanW = _f(user32, 'VkKeyScanW', ctypes.c_int16, ctypes.c_wchar)
    api.MapVirtualKeyW = _f(user32, 'MapVirtualKeyW', UINT, UINT, UINT)
    api.SetCursorPos = _f(user32, 'SetCursorPos', BOOL, ctypes.c_int, ctypes.c_int)
    api.GetSystemMetrics = _f(user32, 'GetSystemMetrics', ctypes.c_int, ctypes.c_int)
    api.GetDC = _f(user32, 'GetDC', HWND, HWND)
    api.ReleaseDC = _f(user32, 'ReleaseDC', ctypes.c_int, HWND, HWND)
    api.OpenClipboard = _f(user32, 'OpenClipboard', BOOL, HWND)
    api.CloseClipboard = _f(user32, 'CloseClipboard', BOOL)
    api.EmptyClipboard = _f(user32, 'EmptyClipboard', BOOL)
    api.GetClipboardData = _f(user32, 'GetClipboardData', HWND, UINT)
    api.GlobalLock = _f(kernel32, 'GlobalLock', ctypes.c_void_p, HWND)
    api.GlobalUnlock = _f(kernel32, 'GlobalUnlock', BOOL, HWND)
    api.GetCurrentThreadId = _f(kernel32, 'GetCurrentThreadId', UINT)
    api.OpenProcess = _f(kernel32, 'OpenProcess', HWND, UINT, BOOL, UINT)
    api.CloseHandle = _f(kernel32, 'CloseHandle', BOOL, HWND)
    api.WaitForSingleObject = _f(kernel32, 'WaitForSingleObject', UINT, HWND, UINT)
    api.QueryFullProcessImageNameW = _f(kernel32, 'QueryFullProcessImageNameW', BOOL, HWND, UINT, ctypes.c_wchar_p, ctypes.POINTER(UINT))
    api.IsWow64Process = _f(kernel32, 'IsWow64Process', BOOL, HWND, ctypes.POINTER(ctypes.c_int32))
    api.VirtualAllocEx = _f(kernel32, 'VirtualAllocEx', ctypes.c_size_t, HWND, ctypes.c_size_t, ctypes.c_size_t, UINT, UINT)
    api.VirtualFreeEx = _f(kernel32, 'VirtualFreeEx', BOOL, HWND, ctypes.c_size_t, ctypes.c_size_t, UINT)
    api.ReadProcessMemory = _f(kernel32, 'ReadProcessMemory', BOOL, HWND, ctypes.c_size_t, ctypes.c_void_p, ctypes.c_size_t, ctypes.POINTER(ctypes.c_size_t))
    api.WriteProcessMemory = _f(kernel32, 'WriteProcessMemory', BOOL, HWND, ctypes.c_size_t, ctypes.c_void_p, ctypes.c_size_t, ctypes.POINTER(ctypes.c_size_t))
    api.CreateCompatibleDC = _f(gdi32, 'CreateCompatibleDC', HWND, HWND)
    api.CreateCompatibleBitmap = _f(gdi32, 'CreateCompatibleBitmap', HWND, HWND, ctypes.c_int, ctypes.c_int)
    api.SelectObject = _f(gdi32, 'SelectObject', HWND, HWND, HWND)
    api.BitBlt = _f(gdi32, 'BitBlt', BOOL, HWND, ctypes.c_int, ctypes.c_int, ctypes.c_int, ctypes.c_int, HWND, ctypes.c_int, ctypes.c_int, UINT)
    api.GetDIBits = _f(gdi32, 'GetDIBits', ctypes.c_int, HWND, HWND, UINT, UINT, ctypes.c_void_p, ctypes.c_void_p, UINT)
    api.DeleteObject = _f(gdi32, 'DeleteObject', BOOL, HWND)
    api.DeleteDC = _f(gdi32, 'DeleteDC', BOOL, HWND)
    try:
        api.GetDpiForWindow = _f(user32, 'GetDpiForWindow', UINT, HWND)
    except AttributeError:   # old Windows
        api.GetDpiForWindow = None
    # Real pixels: without it, at 125% zoom the clicks land in the wrong place.
    try:
        if not _f(user32, 'SetProcessDpiAwarenessContext', BOOL, HWND)(-4):
            user32.SetProcessDPIAware()
    except Exception:
        try:
            user32.SetProcessDPIAware()
        except Exception:
            pass


class C:
    WM_GETTEXT, WM_GETTEXTLENGTH, WM_SETTEXT, WM_CLOSE = 0x000D, 0x000E, 0x000C, 0x0010
    WM_KEYDOWN, WM_KEYUP, WM_MDIACTIVATE, BM_CLICK = 0x0100, 0x0101, 0x0222, 0x00F5
    EM_SETSEL = 0x00B1
    TB_GETBUTTON, TB_BUTTONCOUNT, TB_GETITEMRECT, TBSTATE_ENABLED = 0x0417, 0x0418, 0x041D, 0x04
    TCM_GETITEMCOUNT, TCM_GETITEMW, TCM_SETCURFOCUS, TCIF_TEXT = 0x1304, 0x133C, 0x1330, 0x0001
    LVM_GETITEMCOUNT, LVM_GETITEMRECT, LVM_ENSUREVISIBLE, LVM_GETITEMTEXTW = 0x1004, 0x100E, 0x1013, 0x1073
    LVM_GETHEADER, LVM_GETCOLUMNW, HDM_GETITEMCOUNT, LVCF_TEXT = 0x101F, 0x105F, 0x1200, 0x0004
    LB_GETTEXT, LB_GETTEXTLEN, LB_GETCOUNT, LB_GETTOPINDEX, LB_SETTOPINDEX, LB_GETITEMHEIGHT = 0x0189, 0x018A, 0x018B, 0x018E, 0x0197, 0x01A1
    CB_GETCOUNT, CB_GETLBTEXT, CB_GETLBTEXTLEN = 0x0146, 0x0148, 0x0149
    GA_ROOT, SW_RESTORE, SMTO_ABORTIFHUNG = 2, 9, 0x0002
    VK_MENU, VK_SHIFT, VK_CONTROL, VK_RETURN, VK_TAB, VK_ESCAPE = 0x12, 0x10, 0x11, 0x0D, 0x09, 0x1B
    VK_BACK, VK_NEXT, VK_PRIOR, VK_END, VK_HOME, VK_LEFT, VK_UP = 0x08, 0x22, 0x21, 0x23, 0x24, 0x25, 0x26
    VK_RIGHT, VK_DOWN, VK_INSERT, VK_DELETE, VK_SPACE, VK_F1 = 0x27, 0x28, 0x2D, 0x2E, 0x20, 0x70


SEND_TIMEOUT_MS = 2000


def sleep_ms(ms):
    time.sleep(ms / 1000)


# ------------------------------------------------------------------ windows

def class_name(h):
    buf = ctypes.create_unicode_buffer(256)
    n = api.GetClassNameW(h, buf, 256)
    return buf.value if n > 0 else ''


def send(h, msg, wparam=0, lparam=0, timeout_ms=SEND_TIMEOUT_MS):
    """SendMessage bounded by a timeout: returns the result, or None when the target did not answer."""
    res = ctypes.c_size_t(0)
    if not api.SendMessageTimeoutW(h, msg, wparam, lparam, C.SMTO_ABORTIFHUNG, timeout_ms, ctypes.byref(res)):
        return None
    return res.value


def text(h):
    """Text of a window (WM_GETTEXT works across processes)."""
    n = send(h, C.WM_GETTEXTLENGTH)
    if not n:
        return ''
    buf = ctypes.create_unicode_buffer(n + 1)
    got = send(h, C.WM_GETTEXT, n + 1, ctypes.addressof(buf))
    return buf.value[:got] if got else ''


def set_text(h, value):
    buf = ctypes.create_unicode_buffer(str(value))
    send(h, C.WM_SETTEXT, 0, ctypes.addressof(buf))


def _enumerate(parent=0):
    found = []

    @EnumProc
    def callback(hh, _l):
        found.append(hh)
        return True
    if parent:
        api.EnumChildWindows(parent, callback, 0)
    else:
        api.EnumWindows(callback, 0)
    return found


def top_windows():
    return _enumerate(0)


def descendants(h):
    return _enumerate(h)


def children(h):
    return [x for x in descendants(h) if api.GetParent(x) == h]


def pid_of(h):
    p = UINT(0)
    api.GetWindowThreadProcessId(h, ctypes.byref(p))
    return p.value


def thread_of(h):
    return api.GetWindowThreadProcessId(h, None)


def process_windows(pid, cls=None, only_visible=True):
    """Top-level windows of a process (all processes when pid is 0)."""
    return [h for h in top_windows()
            if (not pid or pid_of(h) == pid) and (not only_visible or api.IsWindowVisible(h)) and (not cls or class_name(h) == cls)]


def process_exe(pid):
    """Path of the executable of a process ('' when it cannot be read)."""
    p = api.OpenProcess(0x1000, False, pid)   # PROCESS_QUERY_LIMITED_INFORMATION
    if not p:
        return ''
    try:
        buf = ctypes.create_unicode_buffer(1024)
        size = UINT(1024)
        return buf.value[:size.value] if api.QueryFullProcessImageNameW(p, 0, buf, ctypes.byref(size)) else ''
    finally:
        api.CloseHandle(p)


def process_alive(pid):
    if not pid:
        return False
    h = api.OpenProcess(0x1000 | 0x00100000, False, pid)   # QUERY_LIMITED_INFORMATION | SYNCHRONIZE
    if not h:
        return False
    try:
        return api.WaitForSingleObject(h, 0) == 0x102   # WAIT_TIMEOUT: still running
    finally:
        api.CloseHandle(h)


class Rect:
    __slots__ = ('left', 'top', 'right', 'bottom')

    def __init__(self, left=0, top=0, right=0, bottom=0):
        self.left, self.top, self.right, self.bottom = left, top, right, bottom

    def __repr__(self):
        return f'Rect({self.left}, {self.top}, {self.right}, {self.bottom})'


def rect(h):
    r = RECT()
    api.GetWindowRect(h, ctypes.byref(r))
    return Rect(r.left, r.top, r.right, r.bottom)


def client_rect(h):
    r = RECT()
    api.GetClientRect(h, ctypes.byref(r))
    return Rect(r.left, r.top, r.right, r.bottom)


def to_screen(h, x, y):
    p = POINT(int(x), int(y))
    api.ClientToScreen(h, ctypes.byref(p))
    return p.x, p.y


def to_client(h, x, y):
    p = POINT(int(x), int(y))
    api.ScreenToClient(h, ctypes.byref(p))
    return p.x, p.y


def dpi(h):
    try:
        return (api.GetDpiForWindow(h) if api.GetDpiForWindow else 0) or 96
    except Exception:
        return 96


def visible(h):
    return bool(api.IsWindowVisible(h))


def enabled(h):
    return bool(api.IsWindowEnabled(h))


def exists(h):
    return bool(h) and bool(api.IsWindow(h))


def parent(h):
    return api.GetParent(h)


def is_descendant(ancestor, h):
    return bool(h) and (ancestor == h or bool(api.IsChild(ancestor, h)))


def post(h, msg, wparam=0, lparam=0):
    return api.PostMessageW(h, msg, wparam, lparam)


def root_of(h):
    return api.GetAncestor(h, C.GA_ROOT) or h


# ------------------------------------------------------------------ focus

def _bounded(fn, timeout):
    """Runs fn in a helper thread and waits at most timeout seconds. A focus change can run
    an OnExit handler that opens a modal window: the call then only returns when the window
    closes, and the robot must keep going to answer it."""
    done = threading.Event()
    box = {}

    def run():
        try:
            box['value'] = fn()
        except Exception as e:   # reported to the caller
            box['error'] = e
        finally:
            done.set()
    threading.Thread(target=run, daemon=True).start()
    if not done.wait(timeout):
        return None
    if 'error' in box:
        raise box['error']
    return box.get('value')


def focused(h):
    """Control with keyboard focus in the thread of window h (0 when none)."""
    def get():
        tid, me = thread_of(h), api.GetCurrentThreadId()
        api.AttachThreadInput(me, tid, True)
        try:
            return api.GetFocus() or 0
        finally:
            api.AttachThreadInput(me, tid, False)
    return _bounded(get, 3) or 0


def focus_inside(h):
    return is_descendant(h, focused(h))


def focus_keyboard(h, timeout=3):
    """Gives the keyboard focus to a control of another process."""
    def set_focus():
        tid, me = thread_of(h), api.GetCurrentThreadId()
        api.AttachThreadInput(me, tid, True)
        try:
            api.SetFocus(h)
        finally:
            api.AttachThreadInput(me, tid, False)
        return True
    return bool(_bounded(set_focus, timeout))


def bring_to_front(h, pid=None, attempts=5):
    """Brings the window (or its root) to the front. Windows blocks SetForegroundWindow while
    another program is in use; pressing and releasing ALT first allows the switch."""
    root = root_of(h)
    target = pid or pid_of(root)
    for i in range(attempts):
        try:
            if api.IsIconic(root):
                api.ShowWindow(root, C.SW_RESTORE)
            # Already in front: no ALT, which would activate the menu bar and turn the next
            # keys into menu shortcuts.
            front = api.GetForegroundWindow()
            if front and pid_of(front) == target:
                return True
            key_vk(C.VK_MENU, True)
            key_vk(C.VK_MENU, False)
            api.SetForegroundWindow(root)
            if i > 0 and pid_of(api.GetForegroundWindow()) != target:
                # Link the input queue of the front window with the target's and raise the
                # target with "always on top" and back.
                front = api.GetForegroundWindow()
                tf = thread_of(front) if front else 0
                tj, me = thread_of(root), api.GetCurrentThreadId()
                if tf:
                    api.AttachThreadInput(me, tf, True)
                    api.AttachThreadInput(tj, tf, True)
                try:
                    api.BringWindowToTop(root)
                    api.SetWindowPos(root, -1, 0, 0, 0, 0, 0x0003 | 0x0040)   # HWND_TOPMOST
                    api.SetWindowPos(root, -2, 0, 0, 0, 0, 0x0003 | 0x0040)   # HWND_NOTOPMOST
                    api.SetForegroundWindow(root)
                finally:
                    if tf:
                        api.AttachThreadInput(me, tf, False)
                        api.AttachThreadInput(tj, tf, False)
        except Exception:
            pass   # try again
        sleep_ms(200)
        front = api.GetForegroundWindow()
        if front and pid_of(front) == target:
            return True
    return False


def activate(h):
    """Brings the program to the front and, for an MDI child, activates the child that owns h."""
    bring_to_front(h)
    x = h
    while x:
        p = api.GetParent(x)
        if p and class_name(p) == 'MDIClient':
            send(p, C.WM_MDIACTIVATE, x, 0)
            break
        x = p
    sleep_ms(150)


# ------------------------------------------------------------------ mouse and keyboard

KEYEVENTF_EXTENDEDKEY, KEYEVENTF_KEYUP, KEYEVENTF_UNICODE = 0x1, 0x2, 0x4
EXTENDED = {C.VK_NEXT, C.VK_PRIOR, C.VK_END, C.VK_HOME, C.VK_LEFT, C.VK_UP, C.VK_RIGHT, C.VK_DOWN, C.VK_INSERT, C.VK_DELETE}


def _send_input(events):
    if events:
        arr = (INPUT * len(events))(*events)
        api.SendInput(len(events), arr, ctypes.sizeof(INPUT))


def _key_event(vk, up):
    i = INPUT(type=1)
    i.u.ki = KEYBDINPUT(vk, api.MapVirtualKeyW(vk, 0) & 0xFFFF,
                        (KEYEVENTF_KEYUP if up else 0) | (KEYEVENTF_EXTENDEDKEY if vk in EXTENDED else 0), 0, 0)
    return i


def _unicode_event(ch, up):
    i = INPUT(type=1)
    i.u.ki = KEYBDINPUT(0, ord(ch), KEYEVENTF_UNICODE | (KEYEVENTF_KEYUP if up else 0), 0, 0)
    return i


def _mouse_event(flags):
    i = INPUT(type=0)
    i.u.mi = MOUSEINPUT(0, 0, 0, flags, 0, 0)
    return i


def key_vk(vk, down):
    _send_input([_key_event(vk, not down)])


def click_at(x, y, double=False):
    api.SetCursorPos(round(x), round(y))
    sleep_ms(30)
    if double:
        _send_input([_mouse_event(0x0002), _mouse_event(0x0004), _mouse_event(0x0002), _mouse_event(0x0004)])
        sleep_ms(80)
        return
    _send_input([_mouse_event(0x0002)])   # LEFTDOWN
    sleep_ms(30)
    _send_input([_mouse_event(0x0004)])   # LEFTUP
    sleep_ms(50)


def window_at(x, y):
    """The topmost window at the screen point (x, y)."""
    return api.WindowFromPoint(POINT(round(x), round(y)))


def point_on(h, x, y):
    """Does the screen point (x, y) fall on h (or a child of h), with nothing covering it?"""
    return is_descendant(h, window_at(x, y))


def describe(h):
    if not h:
        return 'nada'
    t = text(h)
    return class_name(h) + (' "' + t[:40] + '"' if t else '')


class ClickError(Exception):
    pass


# How long a click waits for a notification of Windows over the control to disappear.
SHELL_OVERLAY_WAIT_MS = 15000


def shell_overlay(top, h):
    """Is top a window of the Windows shell (toast, flyout) and not of the program of h?"""
    return bool(top) and pid_of(top) != pid_of(h) and class_name(top) == 'Windows.UI.Core.CoreWindow'


def check_point(h, x, y, what=''):
    """Before clicking, the point must be on the control. With another window in front, the
    control is brought forward; if it is still covered, the click is refused (never click on
    something that is not the control)."""
    if point_on(h, x, y):
        return
    activate(h)
    if point_on(h, x, y):
        return
    r = rect(h)
    if x < r.left or x >= r.right or y < r.top or y >= r.bottom:
        raise ClickError(f'O ponto do clique ({round(x)}, {round(y)}) está fora do controle {what or describe(h)}')
    # A notification of Windows (toast) covers a corner of the screen for a few seconds and
    # goes away by itself: it is not part of the product, so the click waits for it.
    for _ in range(SHELL_OVERLAY_WAIT_MS // 250):
        if not shell_overlay(window_at(x, y), h):
            break
        sleep_ms(250)
    if point_on(h, x, y):
        return
    front = api.GetForegroundWindow()
    if front and pid_of(front) == pid_of(h) and root_of(h) != front:
        raise ClickError(f'Não cliquei em {what or describe(h)}: a janela {describe(front)} '
                         'está aberta na frente e bloqueia a tela')
    raise ClickError(f'Não cliquei em {what or describe(h)}: há outra janela por cima ({describe(window_at(x, y))})')


def click(h, x=None, y=None, double=False, what=''):
    """Real mouse click in the middle of the control (or at x, y of its client area)."""
    rc = client_rect(h)
    px, py = to_screen(h, (rc.right - rc.left) // 2 if x is None else x, (rc.bottom - rc.top) // 2 if y is None else y)
    check_point(h, px, py, what)
    click_at(px, py, double)


def escape(value):
    """Escapes the special characters of type_keys (+ ^ % ~ ( ) { } [ ])."""
    return re.sub(r'([+^%~(){}\[\]])', r'{\1}', str(value))


_TC_NAMES = {'ENTER': 'ENTER', 'RETURN': 'ENTER', 'TAB': 'TAB', 'ESC': 'ESC', 'ESCAPE': 'ESC', 'BS': 'BACKSPACE',
             'BKSP': 'BACKSPACE', 'BACKSPACE': 'BACKSPACE', 'DEL': 'DEL', 'DELETE': 'DEL', 'INS': 'INS', 'INSERT': 'INS',
             'HOME': 'HOME', 'END': 'END', 'PAGEUP': 'PGUP', 'PGUP': 'PGUP', 'PAGEDOWN': 'PGDN', 'PGDN': 'PGDN',
             'UP': 'UP', 'DOWN': 'DOWN', 'LEFT': 'LEFT', 'RIGHT': 'RIGHT', 'SPACE': 'SPACE'}


def tc_keys(seq):
    """Converts keys in the TestComplete format ("123[Enter]", "^a", "~f", "![Tab]") to the
    type_keys format. [Enter] [Tab] [Esc] [BS] [Del] [Ins] [Home] [End] [PageUp] [PageDown]
    [Up] [Down] [Left] [Right] [F1]..[F12]; ^ = Ctrl, ~ = Alt, ! = Shift; ^^ ~~ !! [[ = the character."""
    s, out, i = str(seq), '', 0
    while i < len(s):
        c = s[i]
        if c in '^~![' and i + 1 < len(s) and s[i + 1] == c:
            out += escape(c)
            i += 2
            continue
        if c in '^~!':
            out += {'^': '^', '~': '%', '!': '+'}[c]
            i += 1
            continue
        if c == '[':
            end = s.find(']', i)
            name = re.sub(r'\s+', '', s[i + 1:end]).upper() if end > i else ''
            i = end + 1 if end > i else i + 1
            if re.fullmatch(r'F([1-9]|1[0-2])', name):
                out += '{' + name + '}'
            elif name in _TC_NAMES:
                out += '{' + _TC_NAMES[name] + '}'
            continue   # [Caps], [Win]... have no effect
        out += escape(c)
        i += 1
    return out


KEYS = {'ENTER': C.VK_RETURN, 'TAB': C.VK_TAB, 'ESC': C.VK_ESCAPE, 'BACKSPACE': C.VK_BACK, 'BS': C.VK_BACK,
        'BKSP': C.VK_BACK, 'DEL': C.VK_DELETE, 'DELETE': C.VK_DELETE, 'INS': C.VK_INSERT, 'INSERT': C.VK_INSERT,
        'HOME': C.VK_HOME, 'END': C.VK_END, 'PGDN': C.VK_NEXT, 'PGUP': C.VK_PRIOR, 'UP': C.VK_UP, 'DOWN': C.VK_DOWN,
        'LEFT': C.VK_LEFT, 'RIGHT': C.VK_RIGHT, 'SPACE': C.VK_SPACE}
for _n in range(1, 13):
    KEYS[f'F{_n}'] = C.VK_F1 + _n - 1


def vk_of(name):
    return KEYS.get(str(name).upper())


def _character(ch):
    r = api.VkKeyScanW(ch)
    if r != -1 and (r & 0xff) != 0xff and not (r & 0x0600):   # a key of the layout, without Ctrl/Alt (AltGr)
        vk, shift = r & 0xff, (r >> 8) & 1
        events = [_key_event(C.VK_SHIFT, False)] if shift else []
        events += [_key_event(vk, False), _key_event(vk, True)]
        if shift:
            events.append(_key_event(C.VK_SHIFT, True))
        _send_input(events)
    else:
        _send_input([_unicode_event(ch, False), _unicode_event(ch, True)])   # accents and symbols


def type_keys(seq, pause=20):
    """Types like pywinauto's send_keys: {F5} {ENTER} {TAB 3}, ^ Ctrl, + Shift, % Alt,
    (abc) groups, ~ = ENTER, {+} {^} {%} {{} {}} for the literal characters."""
    mods = []

    def with_mods(action):
        used = mods[:]
        mods.clear()
        _send_input([_key_event(vk, False) for vk in used])
        action()
        _send_input([_key_event(vk, True) for vk in reversed(used)])

    def enter():
        _send_input([_key_event(C.VK_RETURN, False), _key_event(C.VK_RETURN, True)])
    i = 0
    while i < len(seq):
        c = seq[i]
        if c in '^+%':
            mods.append({'^': C.VK_CONTROL, '+': C.VK_SHIFT, '%': C.VK_MENU}[c])
            i += 1
            continue
        if c == '(':
            end = seq.find(')', i)
            group = seq[i + 1:len(seq) if end < 0 else end]
            i = len(seq) if end < 0 else end + 1
            with_mods(lambda: type_keys(group, pause))
            continue
        if c == '{':
            end = seq.find('}', i + 2)
            if i + 1 < len(seq) and seq[i + 1] == '}':   # {}}
                end = i + 2
            if end < 0:
                end = len(seq)
            inside = seq[i + 1:end]
            i = end + 1
            m = re.fullmatch(r'(.+?)(?:\s+(\d+))?', inside)
            name, times = (m.group(1), int(m.group(2)) if m.group(2) else 1) if m else (inside, 1)
            vk = vk_of(name)
            for _ in range(times):
                if vk:
                    with_mods(lambda: _send_input([_key_event(vk, False), _key_event(vk, True)]))
                else:
                    with_mods(lambda: [_character(ch) for ch in name])
                sleep_ms(pause)
            continue
        if c in '~\n':
            with_mods(enter)
            i += 1
            sleep_ms(pause)
            continue
        with_mods(lambda: _character(c))
        i += 1
        sleep_ms(pause)


# ------------------------------------------------------------------ memory of another process

PROCESS_VM = 0x0008 | 0x0010 | 0x0020 | 0x0400   # VM_OPERATION | VM_READ | VM_WRITE | QUERY_INFORMATION


class RemoteMemory:
    """A buffer inside the target process, for common-control messages that take pointers."""

    def __init__(self, h, size=4096):
        self.proc = api.OpenProcess(PROCESS_VM, False, pid_of(h))
        if not self.proc:
            raise RuntimeError('Sem acesso ao processo da aplicação (o robô precisa rodar com o mesmo usuário do Windows)')
        wow = ctypes.c_int32(0)
        self.x86 = bool(api.IsWow64Process(self.proc, ctypes.byref(wow))) and bool(wow.value)   # 32-bit program on 64-bit Windows
        self.ptr = 4 if self.x86 else 8
        self.addr = api.VirtualAllocEx(self.proc, 0, size, 0x3000, 0x04)   # MEM_COMMIT|RESERVE, READWRITE
        if not self.addr:
            api.CloseHandle(self.proc)
            raise RuntimeError('VirtualAllocEx falhou')

    def write(self, data, offset=0):
        buf = ctypes.create_string_buffer(bytes(data), len(data))
        api.WriteProcessMemory(self.proc, self.addr + offset, buf, len(data), ctypes.byref(ctypes.c_size_t(0)))

    def read(self, size, offset=0):
        buf = ctypes.create_string_buffer(size)
        api.ReadProcessMemory(self.proc, self.addr + offset, buf, size, ctypes.byref(ctypes.c_size_t(0)))
        return buf.raw

    def pack_ptr(self, item, offset, value):
        struct.pack_into('<I' if self.x86 else '<Q', item, offset, value)

    def free(self):
        api.VirtualFreeEx(self.proc, self.addr, 0, 0x8000)
        api.CloseHandle(self.proc)

    def __enter__(self):
        return self

    def __exit__(self, *_):
        self.free()


def _utf16(raw):
    return raw.decode('utf-16-le', 'replace').split('\0', 1)[0]


# TToolBar: buttons by index
def toolbar_count(h):
    return int(send(h, C.TB_BUTTONCOUNT) or 0)


def toolbar_enabled(h, i):
    with RemoteMemory(h) as m:
        if not send(h, C.TB_GETBUTTON, i, m.addr):
            return False
        return bool(m.read(32)[8] & C.TBSTATE_ENABLED)   # fsState is byte 8 (32 and 64 bits)


def toolbar_rect(h, i):
    with RemoteMemory(h) as m:
        if not send(h, C.TB_GETITEMRECT, i, m.addr):
            return None
        return Rect(*struct.unpack('<4i', m.read(16)))


# TPageControl: tab captions and selection
def tab_count(h):
    return int(send(h, C.TCM_GETITEMCOUNT) or 0)


def tab_text(h, i):
    with RemoteMemory(h) as m:
        text_at = 256   # TCITEMW at the start; text after it
        item = bytearray(28 if m.x86 else 40)
        struct.pack_into('<I', item, 0, C.TCIF_TEXT)
        off = 12 if m.x86 else 16
        m.pack_ptr(item, off, m.addr + text_at)
        struct.pack_into('<i', item, off + m.ptr, 255)
        m.write(item)
        if not send(h, C.TCM_GETITEMW, i, m.addr):
            return ''
        return _utf16(m.read(512, text_at))


def tab_select(h, i):
    send(h, C.TCM_SETCURFOCUS, i, 0)


# List view (TListView, SysListView32): rows and columns
def listview_count(h):
    return int(send(h, C.LVM_GETITEMCOUNT) or 0)


def listview_columns(h):
    header = send(h, C.LVM_GETHEADER) or 0
    n = int(send(header, C.HDM_GETITEMCOUNT) or 0) if header else 0
    names = []
    with RemoteMemory(h) as m:
        text_at = 512
        for i in range(n):
            item = bytearray(64)   # LVCOLUMNW: mask, fmt, cx, pszText, cchTextMax...
            struct.pack_into('<I', item, 0, C.LVCF_TEXT)
            off = 12 if m.x86 else 16
            m.pack_ptr(item, off, m.addr + text_at)
            struct.pack_into('<i', item, off + m.ptr, 255)
            m.write(item)
            m.write(b'\0\0', text_at)   # cleared text
            names.append(_utf16(m.read(512, text_at)) if send(h, C.LVM_GETCOLUMNW, i, m.addr) else '')
    return names


def listview_rows(h, limit=500):
    """Text of each row, one entry per column."""
    count = min(listview_count(h), limit)
    columns = max(1, len(listview_columns(h)))
    rows = []
    with RemoteMemory(h, 8192) as m:
        text_at = 1024
        for i in range(count):
            row = []
            for sub in range(columns):
                item = bytearray(96)   # LVITEMW: mask, iItem, iSubItem, state, stateMask, pszText, cchTextMax
                struct.pack_into('<iii', item, 4, i, sub, 0)
                off = 20 if m.x86 else 24
                m.pack_ptr(item, off, m.addr + text_at)
                struct.pack_into('<i', item, off + m.ptr, 1023)
                m.write(item)
                n = send(h, C.LVM_GETITEMTEXTW, i, m.addr) or 0
                row.append(_utf16(m.read(2048, text_at))[:n] if n else '')
            rows.append(row)
    return rows


def listview_item_rect(h, i):
    send(h, C.LVM_ENSUREVISIBLE, i, 0)
    with RemoteMemory(h) as m:
        m.write(struct.pack('<4i', 2, 0, 0, 0))   # LVIR_LABEL
        if not send(h, C.LVM_GETITEMRECT, i, m.addr):
            return None
        return Rect(*struct.unpack('<4i', m.read(16)))


# List box and combo box: the system copies the text across processes
def listbox_rows(h, limit=500):
    rows = []
    for i in range(min(int(send(h, C.LB_GETCOUNT) or 0), limit)):
        n = send(h, C.LB_GETTEXTLEN, i) or 0
        buf = ctypes.create_unicode_buffer(n + 2)
        send(h, C.LB_GETTEXT, i, ctypes.addressof(buf))
        rows.append([buf.value])
    return rows


def listbox_item_point(h, i):
    """Client point in the middle of row i, scrolling it into view."""
    top = send(h, C.LB_GETTOPINDEX) or 0
    height = send(h, C.LB_GETITEMHEIGHT, 0) or 16
    rc = client_rect(h)
    if i < top or (i - top + 1) * height > rc.bottom:
        send(h, C.LB_SETTOPINDEX, i)
        sleep_ms(100)
        top = send(h, C.LB_GETTOPINDEX) or 0
    return (rc.right - rc.left) // 2, (i - top) * height + height // 2


def combo_items(h, limit=500):
    items = []
    for i in range(min(int(send(h, C.CB_GETCOUNT) or 0), limit)):
        n = send(h, C.CB_GETLBTEXTLEN, i) or 0
        buf = ctypes.create_unicode_buffer(n + 2)
        send(h, C.CB_GETLBTEXT, i, ctypes.addressof(buf))
        items.append(buf.value)
    return items


# ------------------------------------------------------------------ clipboard

def clipboard_text():
    for _ in range(10):
        if api.OpenClipboard(0):
            break
        sleep_ms(50)
    else:
        return ''
    try:
        h = api.GetClipboardData(13)   # CF_UNICODETEXT
        if not h:
            return ''
        p = api.GlobalLock(h)
        if not p:
            return ''
        try:
            return ctypes.wstring_at(p)
        finally:
            api.GlobalUnlock(h)
    finally:
        api.CloseClipboard()


def clear_clipboard():
    if api.OpenClipboard(0):
        try:
            api.EmptyClipboard()
        finally:
            api.CloseClipboard()


def copy_window_text(h):
    """Ctrl+C on a dialog: message boxes, task dialogs and Delphi message forms copy their
    whole text, which their windows do not expose otherwise. '' when nothing was copied."""
    if not bring_to_front(h, attempts=3):
        return ''
    clear_clipboard()
    _send_input([_key_event(C.VK_CONTROL, False), _key_event(0x43, False), _key_event(0x43, True), _key_event(C.VK_CONTROL, True)])
    for _ in range(10):
        sleep_ms(100)
        t = clipboard_text()
        if t:
            return t
    return ''


# ------------------------------------------------------------------ screenshot

def _mark(img, ret, point, ox, oy):
    px = img.load()
    w, hh = img.size

    def paint(x, y):
        x, y = x - ox, y - oy
        if 0 <= x < w and 0 <= y < hh:
            px[x, y] = (255, 0, 0)
    if ret:
        for e in range(3):
            for x in range(ret.left - e, ret.right + e + 1):
                paint(x, ret.top - e)
                paint(x, ret.bottom + e)
            for y in range(ret.top - e, ret.bottom + e + 1):
                paint(ret.left - e, y)
                paint(ret.right + e, y)
    if point:
        cx, cy = round(point[0]), round(point[1])
        for d in range(-14, 15):
            for e in (-1, 0, 1):
                paint(cx + d, cy + e)
                paint(cx + e, cy + d)


def screenshot(path, ret=None, point=None):
    """Screenshot of all monitors, saved as PNG. ret/point in screen coordinates (red outline and mark)."""
    from PIL import Image
    x, y = api.GetSystemMetrics(76), api.GetSystemMetrics(77)
    w, h = api.GetSystemMetrics(78), api.GetSystemMetrics(79)
    screen_dc = api.GetDC(0)
    dc = api.CreateCompatibleDC(screen_dc)
    bmp = api.CreateCompatibleBitmap(screen_dc, w, h)
    old = api.SelectObject(dc, bmp)
    try:
        api.BitBlt(dc, 0, 0, w, h, screen_dc, x, y, 0x00CC0020 | 0x40000000)   # SRCCOPY | CAPTUREBLT
        info = ctypes.create_string_buffer(44)
        struct.pack_into('<IiiHH', info, 0, 40, w, -h, 1, 32)   # top-down
        bits = ctypes.create_string_buffer(w * h * 4)
        api.GetDIBits(dc, bmp, 0, h, bits, info, 0)
        img = Image.frombuffer('RGBX', (w, h), bits.raw, 'raw', 'BGRX', 0, 1).convert('RGB')
        if ret or point:
            _mark(img, ret, point, x, y)
        os.makedirs(os.path.dirname(os.path.abspath(path)), exist_ok=True)
        img.save(path, 'PNG')
    finally:
        api.SelectObject(dc, old)
        api.DeleteObject(bmp)
        api.DeleteDC(dc)
        api.ReleaseDC(0, screen_dc)
    return path

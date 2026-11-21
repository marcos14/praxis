# -*- coding: utf-8 -*-
"""The seam between the keywords and one user interface technology.

The keywords (library.py) never talk to Windows controls directly: they ask a driver for an
Element and call its methods. Today there is one driver, "vcl" (Delphi/VCL: real windows plus
the .dfm files of the sources). A driver for UI Automation (C#/WinForms/WPF) would implement
the same two classes below and be added to DRIVERS; the keywords would not change.

What stays outside the drivers because it does not depend on the technology: starting and
closing the process (app.py), the mouse and keyboard input, screenshots and the clipboard
(win32.py).
"""


class Element:
    """A control found on the screen. Methods raise uirobot.errors.RobotError (or its
    subclasses) with a message for the person reading the test result."""

    name = ''          # how the test referred to it, for messages

    def exists(self): raise NotImplementedError
    def visible(self): raise NotImplementedError
    def enabled(self): raise NotImplementedError
    def text(self): raise NotImplementedError
    def kind(self): raise NotImplementedError                 # class or control type, for messages
    def window(self): raise NotImplementedError               # native window handle, 0 if none
    def click(self, double=False): raise NotImplementedError  # real mouse click
    def press(self): raise NotImplementedError                # click without the mouse, not waiting for the program
    def type_keys(self, keys): raise NotImplementedError      # keys in the type_keys format, with the focus in it
    def fill(self, value): raise NotImplementedError          # replace the content as a person would
    def close(self): raise NotImplementedError
    def tabs(self): raise NotImplementedError                 # captions, when it is a tab control
    def select_tab(self, caption): raise NotImplementedError
    def rows(self): raise NotImplementedError                 # list of rows (list of cells), when it is a list
    def select_row(self, index): raise NotImplementedError


class Driver:
    """Finds elements and describes screens of one technology."""

    name = ''

    def find(self, screen, key, process=None):
        """Element for key inside the screen (top-level window), or None. key is a component
        name, a data field, a label, a caption or a path (a/b/c, Window(class, text, index),
        Processo(name)/...). process(name) returns the pid of a process for absolute paths."""
        raise NotImplementedError

    def wrap(self, window, name):
        """Element for a native window already known (a control listed by controls())."""
        raise NotImplementedError

    def screen_matches(self, window, key):
        """Does the top-level window answer to key (class, component name or title)?"""
        raise NotImplementedError

    def controls(self, screen, refresh=False):
        """Every control of the screen, for inspection and bulk checks: objects with handle,
        name, cls, label, data_field, path, text(), enabled(), visible()."""
        raise NotImplementedError

    def toolbar_buttons(self, screen):
        """Toolbar buttons of the screen: objects with name, hint, enabled(), click()."""
        raise NotImplementedError

    def is_dialog(self, window):
        """Is the top-level window a message box or dialog?"""
        raise NotImplementedError

    def dialog(self, window):
        """Dialog object (title, text, buttons, respond(label)) for the window."""
        raise NotImplementedError

    def forget(self):
        """Drops cached mappings (the screen changed)."""


def get_driver(name, sources):
    from .vcl import VclDriver
    drivers = {'vcl': VclDriver}
    key = str(name or 'vcl').strip().lower()
    if key not in drivers:
        raise ValueError(f'Driver de interface desconhecido: {name}. Disponíveis: {", ".join(sorted(drivers))}')
    return drivers[key](sources)

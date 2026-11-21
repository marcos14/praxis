# -*- coding: utf-8 -*-


class RobotError(Exception):
    """A failure the person reading the result can act on (control not found, disabled,
    covered, timeout). The keywords report it as a test failure, without a traceback."""


def wait_until(condition, timeout, interval=0.3, what=''):
    """Repeats condition() until it returns something true or the time runs out (seconds).
    A RobotError raised by the condition ends the wait at once, with its own message."""
    import time
    end = time.time() + float(timeout)
    last = None
    while True:
        try:
            value = condition()
            if value:
                return value
        except RobotError:
            raise
        except Exception as e:   # transient: the window may be changing
            last = e
        if time.time() >= end:
            raise RobotError(f'Tempo esgotado ({float(timeout):g} s) esperando: {what}' + (f' (último erro: {last})' if last else ''))
        time.sleep(interval)

# -*- coding: utf-8 -*-
"""uirobot: generic core for testing Windows desktop programs through their screens.

Derived from RobotJunsoft, the Robot Framework automation of the QA team, without anything
specific to their ERP. The Robot library is ``uirobot.UIRobot``; the command is ``robo``.
"""


def __getattr__(name):
    # Library uirobot.UIRobot imports Robot Framework only when a suite uses it.
    if name == 'UIRobot':
        from .library import UIRobot
        return UIRobot
    raise AttributeError(name)

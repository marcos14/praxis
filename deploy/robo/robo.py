# -*- coding: utf-8 -*-
"""Entry point of the robo command (robo.cmd calls it with the Python of the image)."""
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
for stream in (sys.stdout, sys.stderr):
    try:
        stream.reconfigure(encoding='utf-8', errors='replace')
    except Exception:
        pass

from uirobot.cli import main  # noqa: E402

if __name__ == '__main__':
    sys.exit(main())

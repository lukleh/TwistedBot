"""The physics of the bot and what it knows about blocks. Both are asked from the program in the folder replay."""

import json
import subprocess
from pathlib import Path
from types import SimpleNamespace

from arena import commands, read_answers

ROOT = Path(__file__).resolve().parents[2]


def program(*args, text=""):
    done = subprocess.run(["go", "run", "./tools/physics_reference/replay", *args], cwd=ROOT, input=text, text=True,
                          stdout=subprocess.PIPE)
    if done.returncode:
        raise SystemExit("the program with the physics of the bot has failed")
    return done.stdout


_known = json.loads(program("states"))
VERSION = _known["version"]
STATES = [SimpleNamespace(**state) for state in _known["states"]]  # by their number


def replay(arenas, changes):
    """For each arena position, velocity and on_ground after each tick. The changes are those of the answers."""
    lines = (f"{line}\n" for pair in zip(arenas, changes, strict=True) for line in commands(*pair))
    return [answer.ticks for answer in read_answers(program(text="".join(lines)).splitlines())]

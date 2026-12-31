"""An arena: a few blocks, a player and keys for each tick, and its replay by twistedbot/physics.py."""

import functools
import itertools
import math
import string
from dataclasses import dataclass, field

from twistedbot import blocks, gamedata, utils
from twistedbot.chunk import Chunk, Section
from twistedbot.grid import Grid
from twistedbot.physics import BotObject, Physics

SECTIONS = 8  # of 16 blocks from y 0, below there is only air


@dataclass
class Arena:
    kind: str
    blocks: dict  # (x, y, z) -> state id
    start: tuple
    keys: list  # for each tick: direction x and z, jump, sneak, sprint
    seed: int = 0
    attributes: dict = field(default_factory=dict)
    velocities: dict = field(default_factory=dict)  # tick -> velocity that the server gives, as after a hit


@dataclass
class Answer:
    """What the official code did: (x, y, z), velocity and on_ground after each tick, and blocks that changed."""

    ticks: list
    changes: dict = field(default_factory=dict)  # tick, or -1 for the start -> [(x, y, z, state id), ...]


def commands(arena):
    """The input of Referee.java."""
    yield f"A {arena.seed}"
    for (x, y, z), state in arena.blocks.items():
        yield f"B {x} {y} {z} {state}"
    for name, value in arena.attributes.items():
        yield f"P {name} {value!r}"
    yield "S {!r} {!r} {!r}".format(*arena.start)
    for i, (x, z, jump, sneak, sprint) in enumerate(arena.keys):
        if i in arena.velocities:
            yield "V {!r} {!r} {!r}".format(*arena.velocities[i])
        yield f"K {x!r} {z!r} {jump:d} {sneak:d} {sprint:d}"


def read_answers(lines):
    """The output of Referee.java."""
    answers = []
    for line in lines:
        kind, *values = line.split()
        if kind == "A":
            answers.append(Answer([]))
        elif kind == "T":
            *numbers, on_ground = values
            numbers = [float(n) for n in numbers]
            answers[-1].ticks.append((tuple(numbers[:3]), tuple(numbers[3:]), on_ground == "1"))
        else:
            ticks = answers[-1].ticks
            answers[-1].changes.setdefault(len(ticks) - 1, []).append(tuple(int(v) for v in values))
    return answers


def make_grid(arena):
    grid = Grid()
    center_x, center_z = math.floor(arena.start[0]) >> 4, math.floor(arena.start[2]) >> 4
    for x in range(center_x - 2, center_x + 3):
        for z in range(center_z - 2, center_z + 3):
            grid.load_chunk(Chunk(x, z, 0, [Section.air() for _ in range(SECTIONS)]))
    for (x, y, z), state in arena.blocks.items():
        grid.change_block(x, y, z, state)
    return grid


def replay(arena, changes=None):
    """Position, velocity and on_ground after each tick, by our physics."""
    grid = make_grid(arena)

    def change(tick):
        for *place, state in (changes or {}).get(tick, ()):
            grid.change_block(*place, state)
    change(-1)
    physics = Physics(grid)
    b = BotObject()
    b.set_xyz(*arena.start)
    for name, value in arena.attributes.items():
        b.set_attribute(name, value)
    for i, (x, z, jump, sneak, sprint) in enumerate(arena.keys):
        if i in arena.velocities:
            b.velocities = utils.Vector(*arena.velocities[i])
        b.direction = utils.Vector2D(x, z)
        b.is_jumping, b.is_sneaking, b.is_sprinting = bool(jump), bool(sneak), bool(sprint)
        physics.tick(b)
        yield b.position.tuple, b.velocities.tuple, b.on_ground
        change(i)


def first_difference(arena, answer, tolerance):
    """(tick, how far apart, ours, theirs) of the first tick that is not the same, None when all are."""
    for i, (ours, theirs) in enumerate(zip(replay(arena, answer.changes), answer.ticks, strict=True)):
        distance = max(abs(a - b) for a, b in zip(ours[0] + ours[1], theirs[0] + theirs[1], strict=True))
        if not distance <= tolerance or ours[2] != theirs[2]:
            return i, distance, ours, theirs
    return None


# ---- the file with saved cases. Blocks have names there, because their numbers change with every version.

@functools.cache
def _states():
    return {repr(blocks.state(i)): i for i in range(gamedata.STATE_COUNT)}


LETTERS = string.ascii_letters + string.digits


def _to_layers(cells):
    """(lowest corner, a picture of each layer, with a row for each x). Dots are air."""
    corner = [min(place[i] for place in cells) for i in range(3)]
    ends = [max(place[i] for place in cells) + 1 for i in range(3)]
    xs, ys, zs = (range(a, b) for a, b in zip(corner, ends, strict=True))
    return corner, ["/".join("".join(LETTERS[cells[x, y, z]] if (x, y, z) in cells else "." for z in zs) for x in xs)
                    for y in ys]


def _from_layers(corner, layers):
    return {(corner[0] + i, corner[1] + j, corner[2] + k): LETTERS.index(letter)
            for j, layer in enumerate(layers) for i, row in enumerate(layer.split("/"))
            for k, letter in enumerate(row) if letter != "."}


def to_json(arena, answer, digits):
    """As short as it can be. The path has only the positions, rounded, each as the difference from the one before."""
    names = sorted({repr(blocks.state(s)) for s in arena.blocks.values()}
                   | {repr(blocks.state(c[3])) for change in answer.changes.values() for c in change})
    index = {_states()[name]: i for i, name in enumerate(names)}
    keys = []
    for key in arena.keys:
        if keys and keys[-1][0] == list(key):
            keys[-1][1] += 1
        else:
            keys.append([list(key), 1])
    path = [[round(p * 10 ** digits) for p in column]
            for column in zip(arena.start, *(position for position, *_ in answer.ticks), strict=True)]
    return {
        "kind": arena.kind, "names": names, "start": arena.start, "keys": keys, "attributes": arena.attributes,
        "blocks": _to_layers({place: index[s] for place, s in arena.blocks.items()}),
        "velocities": list(arena.velocities.items()),
        "changes": [[i, [[*c[:3], index[c[3]]] for c in change]] for i, change in answer.changes.items()],
        "path": [[b - a for a, b in itertools.pairwise(column)] for column in path],
        "on_ground": [int(on_ground) for *_, on_ground in answer.ticks],
    }


def from_json(data, digits):
    """The arena, the blocks that change and the path: (position, on_ground) after each tick."""
    states = [_states()[name] for name in data["names"]]
    arena = Arena(
        data["kind"], {place: states[i] for place, i in _from_layers(*data["blocks"]).items()}, tuple(data["start"]),
        [tuple(key) for key, count in data["keys"] for _ in range(count)],
        attributes=data["attributes"], velocities={i: tuple(v) for i, v in data["velocities"]})
    changes = {i: [(*place, states[s]) for *place, s in change] for i, change in data["changes"]}
    columns = [[p / 10 ** digits for p in itertools.accumulate(column, initial=round(start * 10 ** digits))][1:]
               for start, column in zip(arena.start, data["path"], strict=True)]
    positions = zip(*columns, strict=True)
    return arena, changes, list(zip(positions, map(bool, data["on_ground"]), strict=True))

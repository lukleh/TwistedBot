"""An arena: a few blocks, a player and keys for each tick. How it is written for the programs and into a file."""

import itertools
import string
from dataclasses import dataclass, field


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


def commands(arena, changes=None):
    """The input of Referee.java, and with the blocks that change that of the program in the folder replay."""
    def change(tick):
        return (f"W {x} {y} {z} {state}" for x, y, z, state in (changes or {}).get(tick, ()))
    yield f"A {arena.seed}"
    for (x, y, z), state in arena.blocks.items():
        yield f"B {x} {y} {z} {state}"
    for name, value in arena.attributes.items():
        yield f"P {name} {value!r}"
    yield "S {!r} {!r} {!r}".format(*arena.start)
    yield from change(-1)
    for i, (x, z, jump, sneak, sprint) in enumerate(arena.keys):
        if i in arena.velocities:
            yield "V {!r} {!r} {!r}".format(*arena.velocities[i])
        yield f"K {x!r} {z!r} {jump:d} {sneak:d} {sprint:d}"
        yield from change(i)


def read_answers(lines):
    """The output of both programs."""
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


def first_difference(ticks, answer, tolerance):
    """(tick, how far apart, ours, theirs) of the first tick that is not the same, None when all are."""
    for i, (ours, theirs) in enumerate(zip(ticks, answer.ticks, strict=True)):
        distance = max(abs(a - b) for a, b in zip(ours[0] + ours[1], theirs[0] + theirs[1], strict=True))
        if not distance <= tolerance or ours[2] != theirs[2]:
            return i, distance, ours, theirs
    return None


# ---- the file with saved cases, which internal/physics/recorded_test.go reads. Blocks have names there, because their
# numbers change with every version.

LETTERS = string.ascii_letters + string.digits


def _to_layers(cells):
    """(lowest corner, a picture of each layer, with a row for each x). Dots are air."""
    corner = [min(place[i] for place in cells) for i in range(3)]
    ends = [max(place[i] for place in cells) + 1 for i in range(3)]
    xs, ys, zs = (range(a, b) for a, b in zip(corner, ends, strict=True))
    return corner, ["/".join("".join(LETTERS[cells[x, y, z]] if (x, y, z) in cells else "." for z in zs) for x in xs)
                    for y in ys]


def to_json(arena, answer, digits, names_of):
    """As short as it can be. The path has only the positions, rounded, each as the difference from the one before."""
    states = {*arena.blocks.values(), *(c[3] for change in answer.changes.values() for c in change)}
    index = {state: i for i, state in enumerate(sorted(states, key=names_of))}
    keys = []
    for key in arena.keys:
        if keys and keys[-1][0] == list(key):
            keys[-1][1] += 1
        else:
            keys.append([list(key), 1])
    path = [[round(p * 10 ** digits) for p in column]
            for column in zip(arena.start, *(position for position, *_ in answer.ticks), strict=True)]
    return {
        "kind": arena.kind, "names": [names_of(state) for state in index], "start": arena.start, "keys": keys,
        "attributes": arena.attributes,
        "blocks": _to_layers({place: index[s] for place, s in arena.blocks.items()}),
        "velocities": list(arena.velocities.items()),
        "changes": [[i, [[*c[:3], index[c[3]]] for c in change]] for i, change in answer.changes.items()],
        "path": [[b - a for a, b in itertools.pairwise(column)] for column in path],
        "on_ground": [int(on_ground) for *_, on_ground in answer.ticks],
    }

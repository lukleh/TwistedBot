"""Random ground of all kinds of blocks and what the bot in Python says about the steps on it, for steps_test.go.

    uv run python internal/path/testdata/make_steps.py 25 internal/path/testdata/steps.json.gz

It goes away together with twistedbot/gridspace.py. The file with the answers stays.
"""

import gzip
import json
import random
import sys
from pathlib import Path

sys.path[:0] = [str(Path(__file__).resolve().parents[3])]
from twistedbot import blocks, gamedata  # noqa: E402
from twistedbot.chunk import Chunk, Section  # noqa: E402
from twistedbot.grid import Grid  # noqa: E402
from twistedbot.gridspace import GridSpace  # noqa: E402
from twistedbot.utils import Vector  # noqa: E402

FLOORS = ("stone", "farmland", "dirt_path", "soul_sand", "honey_block", "water", "ice", "oak_slab", "magma_block",
          "lava", "mud", "oak_fence", "sand")
COMMON = ("stone", "stone", "stone", "water", "ladder", "vine", "oak_slab", "oak_stairs", "snow", "oak_fence",
          "oak_door", "scaffolding", "lantern", "lightning_rod", "red_carpet", "cactus", "lava", "oak_trapdoor", "air",
          "farmland")
REACH = 5


def landscape(rng):
    names = {block["name"]: block for block in gamedata.BLOCKS}

    def state(name):
        """A random one."""
        first = names[name]["first_state"]
        count = 1
        for _, values in names[name]["properties"]:
            count *= len(values)
        return first + rng.randrange(count)
    changes, floor = {}, rng.choice(FLOORS)
    for x in range(-REACH, REACH + 1):
        for z in range(-REACH, REACH + 1):
            changes[x, 0, z] = state(floor if rng.random() < 0.7 else rng.choice(FLOORS))
            height = rng.choice([0, 0, 0, 0, 1, 1, 2, 3])
            for y in range(1, height + 1):
                changes[x, y, z] = state("stone")
            for y in range(height + 1, 6):
                if rng.random() < 0.15:
                    changes[x, y, z] = state(rng.choice(COMMON if rng.random() < 0.6 else list(names)))
    return changes


def answers(changes, start):
    grid = Grid()
    for x in (-1, 0):
        for z in (-1, 0):
            grid.load_chunk(Chunk(x, z, -16, [Section.air() for _ in range(4)]))
    for cell, state in changes.items():
        grid.change_block(*cell, state)
    space, out = GridSpace(grid, start=Vector(*start)), []
    for x in range(-REACH, REACH + 1):
        for z in range(-REACH, REACH + 1):
            for y in range(-3, 9):
                place = space.get_state(x, y, z)
                if not place.is_reachable and (x, y, z) != start:
                    continue
                following = [[*to.coords.tuple, int(space.is_danger_behind(place, to))
                              + 2 * int(space.spoils_farmland(place, to))]
                             for to in space.neighbours_of(place.coords)]
                before = [list(other.coords.tuple) for other in space.leading_to(place)] if place.is_reachable else []
                out.append([[x, y, z], place.platform_y, place.can_be + 2 * place.can_stand + 4 * place.can_hold
                            + 8 * place.is_slippery, following, before])
    return out


def main():
    rng, out = random.Random(1), []
    for _ in range(int(sys.argv[1])):
        changes = landscape(rng)
        start = rng.randint(-REACH, REACH), rng.randint(1, 5), rng.randint(-REACH, REACH)
        out.append({"blocks": [[*cell, state] for cell, state in changes.items() if state], "start": start,
                    "places": answers(changes, start)})
    kinds = {blocks.state(b[3]).name for world in out for b in world["blocks"]}
    print(len(kinds), "kinds of blocks,", sum(len(p[3]) for world in out for p in world["places"]), "steps")
    Path(sys.argv[2]).write_bytes(gzip.compress(json.dumps(out, separators=(",", ":")).encode(), mtime=0))


if __name__ == "__main__":
    main()

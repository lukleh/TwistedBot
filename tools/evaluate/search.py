"""Measure how well the bot finds its way, on the ground of a saved world and without a server.

    uv run tools/evaluate/search.py --world /path/to/save --save now.json
    uv run tools/evaluate/search.py --world /path/to/save --compare before.json
    uv run tools/evaluate/search.py --world /path/to/save --source /path/to/another/checkout --save before.json

At each place of tools/scenarios the same ways are searched each time, of these kinds:

    near    to somewhere that it can get to, up to 24 blocks away
    far     to somewhere that it can get to, farther than 40 blocks away, over at most 200
    closed  to somewhere that it cannot get to, such as a cave without an entrance
    ore     to one of the places from which it could dig the nearest coal, whether it can get there or not

What is right does not come from the search. This walks through all cells that the bot can get to, as far as the ground
is loaded, and takes the best way there. The table says for each kind:

    right     how many of the answers are right: a way where there is one, and none where there is none
    longer    how much longer than the best way those are that it has found, on average, in percent
    median    seconds of computing for a way; 95% and most are for the slow ones
    again     the slowest one when it searches the same way once more
    stands    how long the bot would stand for the slowest one, as it computes only in a part of each tick

With --source it measures another checkout, for example the one before a change, by the same rules.
"""

import argparse
import asyncio
import heapq
import itertools
import json
import math
import random
import statistics
import struct
import sys
import time
import zlib
from concurrent.futures import ProcessPoolExecutor
from pathlib import Path
from types import SimpleNamespace

ROOT = Path(__file__).resolve().parents[2]
PLACES = {"forest": (0, 0), "village": (336, 1456), "dark_forest": (-192, 192), "swamp": (-448, -96),
          "hills": (-416, -416), "snow_slope": (640, -704)}  # as in tools/scenarios
KINDS = ["near", "far", "closed", "ore"]
RADIUS = 3  # chunks to each side
STARTS, WAYS = 3, 4  # places from where it searches, and ways of each kind from there
SEED = 1
TICK = 0.05
USUAL = "false", "y", "north", "lower", "bottom"  # what the properties of a block are when it is not saved
FAR = 200  # as long as the way there may be, with what water costs
REACH = 4  # blocks from the feet to an ore
SCORES = ["right", "longer", "median", "95%", "most", "again", "stands"]


# ---- the ground

def read_chunk(region, x, z):
    """The saved chunk as a dictionary, or None. A file has 32 x 32 of them, with a table at the beginning."""
    from twistedbot import wire
    place = 4 * ((x & 31) + (z & 31) * 32)
    offset = int.from_bytes(region[place:place + 3], "big") * 4096
    if not offset:
        return None
    size, kind = struct.unpack(">IB", region[offset:offset + 5])
    if kind != 2:
        raise SystemExit(f"a chunk is packed in the unknown way {kind}")
    data = zlib.decompress(region[offset + 5:offset + 4 + size])
    name = struct.unpack(">H", data[1:3])[0]  # over the network the outermost tag has none
    return wire.Reader(data[:1] + data[3 + name:]).nbt()


def make_grid(world, place):
    from twistedbot.chunk import Chunk, Section
    from twistedbot.grid import Grid
    grid, regions = Grid(), {}
    folder = next(p for p in (world / "dimensions/minecraft/overworld/region", world / "region") if p.exists())
    middle = place[0] >> 4, place[1] >> 4
    for x in range(middle[0] - RADIUS, middle[0] + RADIUS + 1):
        for z in range(middle[1] - RADIUS, middle[1] + RADIUS + 1):
            key = x >> 5, z >> 5
            if key not in regions:
                path = folder / f"r.{key[0]}.{key[1]}.mca"
                regions[key] = path.read_bytes() if path.exists() else bytes(8192)
            saved = read_chunk(regions[key], x, z)
            if saved is None or saved["status"] != "minecraft:full":
                continue  # the bot does not see it either
            sections = {part["Y"]: part["block_states"] for part in saved["sections"] if "block_states" in part}
            low, high = saved["yPos"], max(sections)
            grid.load_chunk(Chunk(x, z, low * 16, [
                section_of(sections[y]) if y in sections else Section.air() for y in range(low, high + 1)]))
    return grid


def section_of(saved):
    import array

    from twistedbot.chunk import Section
    palette = [state_id(*name_and_properties(entry)) for entry in saved["palette"]]
    if "data" not in saved:
        return Section(0, palette[:1], None)
    longs = array.array("Q", [long & 0xFFFFFFFFFFFFFFFF for long in saved["data"]])
    return Section(max(4, (len(palette) - 1).bit_length()), palette, longs)


def name_and_properties(entry):
    """Only the name when it is the usual state of the block. In a list with others that is packed once more."""
    if isinstance(entry, dict) and "id" in entry:
        return entry["id"], entry["properties"]
    return (entry[""] if isinstance(entry, dict) else entry), None


def state_id(name, properties, known={}):  # noqa: B006, it should stay
    from twistedbot import blocks, gamedata
    if not known:
        known |= {block["name"]: block["first_state"] for block in gamedata.BLOCKS}
    key = name, tuple(sorted((properties or {}).items()))
    if key not in known:
        first = known[name.removeprefix("minecraft:")]
        if properties is None:
            block = next(block for block in gamedata.BLOCKS if block["first_state"] == first)
            properties = {name: next((value for value in USUAL if value in values), values[0])
                          for name, values in block["properties"]}
        while blocks.state(first).properties != properties:
            first += 1
        known[key] = first
    return known[key]


# ---- what is right

class Truth:
    """All cells where the bot can be, and the steps between them."""

    def __init__(self, grid):
        from twistedbot.gridspace import GridSpace
        from twistedbot.pathfinding import edge_cost
        self.space, self.steps, self.edge_cost = GridSpace(grid), {}, edge_cost
        for chunk in grid.chunks.values():
            for number, section in enumerate(chunk.sections):
                below = chunk.sections[number - 1] if number else None
                self.look_into(chunk, chunk.min_y + 16 * number, section, below)

    def look_into(self, chunk, low, section, below):
        """Leaves out what is full, and air above air."""
        from twistedbot import blocks
        from twistedbot.utils import Vector
        states = [section.get(i) for i in range(4096)]
        under = [below.get(i) for i in range(3840, 4096)] if below else [0] * 256
        full = {number for number in set(states) if blocks.state(number).is_full}
        if len(set(states)) == 1 and (states[0] in full or not states[0] and not any(under)):
            return
        for i, (state, floor) in enumerate(zip(states, under + states, strict=False)):
            if state not in full and (state or floor):
                cell = Vector(chunk.x * 16 + (i & 15), low + (i >> 8), chunk.z * 16 + (i >> 4 & 15))
                if self.space.get_state_coords(cell).is_reachable:
                    self.steps[cell] = [to.coords for to in self.space.neighbours_of(cell)]

    def costs_from(self, start):
        """Of the best way to each cell that the bot can get to, with its dislike of water, as the search has it."""
        from twistedbot import config
        costs, heap, order = {start: 0}, [(0, 0, start)], itertools.count(1)
        done = set()
        while heap:
            cost, _, cell = heapq.heappop(heap)
            if cell in done:
                continue
            done.add(cell)
            for to in self.steps.get(cell, ()):
                total = cost + self.edge_cost(cell, to) + self.dislike(cell, to, config)
                if total < costs.get(to, math.inf):
                    costs[to] = total
                    heapq.heappush(heap, (total, next(order), to))
        return costs

    def dislike(self, cell, to, config):
        here, there = self.space.get_state_coords(cell), self.space.get_state_coords(to)
        return (config.COST_WATER * there.block.is_water
                + config.COST_FARMLAND * self.space.spoils_farmland(here, there))

    def cost_of(self, path):
        from twistedbot import config
        return sum(self.edge_cost(a, b) + self.dislike(a, b, config) for a, b in itertools.pairwise(path))


# ---- the ways

def tasks_of(grid, truth, place, rng):
    """(kind, start, goals, cost of the best way or None). The starts are on the ground, where nothing is above."""
    cells = sorted(truth.steps, key=lambda cell: cell.tuple)
    tops = {}
    for cell in cells:
        if not grid.get_state(*cell.tuple).is_water:
            tops[cell.x, cell.z] = max(cell, tops.get((cell.x, cell.z), cell), key=lambda c: c.y)
    near_middle = [cell for cell in tops.values() if math.hypot(cell.x - place[0], cell.z - place[1]) < 32]
    coal = {number for name in ("coal_ore", "deepslate_coal_ore") for number in states_of(name)}
    ores = [coords for chunk in grid.chunks.values() for coords in chunk.find(coal)]
    tried = 0
    for _ in range(STARTS):
        costs = {}
        while len(costs) < 500 and tried < 200:  # not from the top of a tree
            tried += 1
            start = rng.choice(near_middle)
            costs = truth.costs_from(start)
        choices = {"near": [c for c in costs if 4 < c.distance(start) <= 24],
                   "far": [c for c in costs if c.distance(start) > 40 and costs[c] < FAR],
                   "closed": [c for c in cells if c not in costs and c.distance(start) < 64]}
        for kind, found in choices.items():
            found.sort(key=lambda cell: cell.tuple)
            for cell in rng.sample(found, min(WAYS, len(found))):
                yield kind, start, [cell], costs.get(cell)
        ores.sort(key=lambda coords: (coords.distance(start), coords.tuple))
        for number in range(WAYS):
            goals = {cell for ore in ores[4 * number:4 * number + 4] for cell in around(ore) if cell in truth.steps}
            if goals:
                best = min((costs[cell] for cell in goals if cell in costs), default=None)
                yield "ore", start, sorted(goals, key=lambda cell: cell.tuple), best


def states_of(name):
    from twistedbot import blocks, gamedata
    block = next(block for block in gamedata.BLOCKS if block["name"] == name)
    number = block["first_state"]
    while number < gamedata.STATE_COUNT and blocks.state(number).name == name:
        yield number
        number += 1


def around(coords):
    reach = range(-REACH, REACH + 1)
    return [coords.offset(*d) for d in itertools.product(reach, repeat=3) if math.hypot(*d) <= REACH]


def measure(world, name, source):
    """The results of all ways at one place."""
    sys.path.insert(0, str(source))
    from twistedbot import jobs, moving
    place = PLACES[name]
    grid = make_grid(world, place)
    truth = Truth(grid)

    async def pause():
        pass
    job = SimpleNamespace(world=SimpleNamespace(grid=grid), pause=pause)
    results = []
    for kind, start, goals, best in tasks_of(grid, truth, place, random.Random(f"{SEED} {name}")):
        area = moving.Area() if kind == "ore" else None  # as those who dig ask
        begin = time.process_time()
        path = asyncio.run(moving.find_path(job, start, goals, area=area))
        seconds = time.process_time() - begin
        begin = time.process_time()
        asyncio.run(moving.find_path(job, start, goals, area=area and moving.Area()))
        again = time.process_time() - begin
        results.append({"place": name, "kind": kind, "start": start.tuple, "goal": goals[0].tuple, "goals": len(goals),
                        "seconds": round(seconds, 4), "best": best, "cost": path and truth.cost_of(path),
                        "again": round(again, 4), "stands": round(seconds / jobs.SEARCH_TIME * TICK, 2)})
    return results, len(truth.steps)


# ---- the table

def scores_of(results):
    seconds = sorted(result["seconds"] for result in results)
    longer = [result["cost"] / result["best"] - 1 for result in results if result["cost"] and result["best"]]
    right = sum((result["cost"] is None) == (result["best"] is None) for result in results)
    return {"right": f"{right}/{len(results)}", "longer": f"{100 * statistics.mean(longer):.1f}%" if longer else "-",
            "median": f"{statistics.median(seconds):.3f}", "95%": f"{seconds[int(0.95 * len(seconds))]:.2f}",
            "most": f"{seconds[-1]:.2f}",
            "again": f"{max(result.get('again', 0) for result in results):.2f}",
            "stands": f"{max(result['stands'] for result in results):.1f}"}


def table(results, before):
    rows = [["way", *SCORES]]
    for kind in [*KINDS, "all"]:
        now, old = (scores_of(chosen) if (chosen := [r for r in some if kind in (r["kind"], "all")]) else None
                    for some in (results, before))
        if now:
            rows.append([kind, *(now[score] if not old or old[score] == now[score] else f"{old[score]} > {now[score]}"
                                 for score in SCORES)])
    widths = [max(map(len, column)) for column in zip(*rows, strict=True)]
    return "\n".join("  ".join(cell.ljust(width) for cell, width in zip(row, widths, strict=True)).rstrip()
                     for row in rows)


def main():
    parser = argparse.ArgumentParser(description=__doc__.partition("\n")[0])
    parser.add_argument("--world", type=Path, required=True, help="the save that tools/scenarios/run.py has made")
    parser.add_argument("--source", type=Path, default=ROOT, help="the checkout with the bot to measure")
    parser.add_argument("--only", help="names of places with commas between them")
    parser.add_argument("--processes", type=int, default=3)
    parser.add_argument("--save", type=Path)
    parser.add_argument("--compare", type=Path, help="what an earlier run has saved")
    parser.add_argument("--wrong", action="store_true", help="list the wrong answers and the slowest ways")
    args = parser.parse_args()
    names = args.only.split(",") if args.only else list(PLACES)
    results = []
    with ProcessPoolExecutor(args.processes) as pool:
        for name, (found, cells) in zip(names, pool.map(
                measure, itertools.repeat(args.world), names, itertools.repeat(args.source.resolve())), strict=True):
            print(f"{name}: {len(found)} ways among {cells} cells", flush=True)
            results += found
    if args.save:
        args.save.write_text(json.dumps(results, indent=1) + "\n")
    before = json.loads(args.compare.read_text()) if args.compare else []
    print("\n" + table(results, before))
    if args.wrong:
        wrong = [r for r in results if (r["cost"] is None) != (r["best"] is None)]
        print("\nwrong:", *wrong, "\nslowest:", *sorted(results, key=lambda r: -r["seconds"])[:5], sep="\n")


if __name__ == "__main__":
    main()

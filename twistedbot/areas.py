"""A graph over the cells, for ways that are too long for a search from cell to cell.

Each section of 16 x 16 x 16 blocks is divided into areas. Between two cells of an area the bot can go in both
directions without leaving the section, so a cave and the ground above it are two areas. An area has links to others,
in the same section and in those on all six sides. A drop is a link in one direction only.

A section is divided when a search first comes to it, and again after something has changed there.
"""

import heapq
import itertools
import math
from dataclasses import dataclass, field

from . import blocks, config
from .gridspace import GridSpace, top_of
from .utils import Vector

SIZE = 16
CELLS_PER_ITERATION = 8  # how much is done before others get a chance to run
SIDEWAYS, UP_OR_DOWN = 1, 5  # so far from a block are the steps that it can change
A_FEW = 5000  # cells to divide before a search from cell to cell goes on
MAX_NEW = 20000  # cells in the sections that one search divides, about two seconds; the next one goes on from there
WET = 0.5  # share of the cells in water, from which it counts as water


@dataclass(eq=False)
class Area:
    section: tuple
    cells: set = field(default_factory=set)
    links: dict = field(default_factory=dict)  # cells outside of it to which it leads: whether also back
    is_wet: bool = False
    middle: Vector = None


class Divided:
    """A section with its areas."""

    def __init__(self, areas, size=0):
        self.areas, self.size = areas, size  # the size is how much there was to look at
        self.area_at = {cell: area for area in areas for cell in area.cells}


class Areas:
    def __init__(self, grid):
        self.grid = grid
        self.sections = {}
        self.in_work = set()

    # ---- what changes

    def on_change(self, x, y, z):
        for key in itertools.product(*(range((c - d) >> 4, ((c + d) >> 4) + 1) for c, d in (
                (x, SIDEWAYS), (y, UP_OR_DOWN), (z, SIDEWAYS)))):
            self.forget(key)

    def on_chunk(self, x, z):
        """It has come or gone, so the steps into it are others too."""
        for key in self.sections.keys() | self.in_work:
            if abs(key[0] - x) <= 1 and abs(key[2] - z) <= 1:
                self.forget(key)

    def forget(self, key):
        self.sections.pop(key, None)
        self.in_work.discard(key)

    # ---- dividing

    def divide(self, key):
        """A generator that returns the section. Others can run between its steps."""
        if (divided := self.sections.get(key)) is not None:
            return divided
        self.in_work.add(key)
        space, steps, wet = GridSpace(self.grid), {}, set()
        number = 0
        for number, cell in enumerate(places_to_be(self.grid, key), 1):
            state = space.get_state_coords(cell)
            if state.is_reachable:
                steps[cell] = {to.coords: None for to in space.neighbours_of(cell)}
                if state.block.is_water:
                    wet.add(cell)
            if number % CELLS_PER_ITERATION == 0:
                yield
        for number, (cell, following) in enumerate(steps.items(), 1):
            state = space.get_state_coords(cell)
            for to in following:  # and whether the bot can come back; inside of the section that is known by now
                following[to] = cell in steps[to] if to in steps else space.can_go(space.get_state_coords(to), state)
            if number % CELLS_PER_ITERATION == 0:
                yield
        divided = Divided(list(self.areas_of(key, steps, wet)), number)
        if key in self.in_work:  # nothing has changed in the meantime
            self.in_work.discard(key)
            self.sections[key] = divided
        return divided

    def areas_of(self, key, steps, wet):
        left = set(steps)
        while left:
            area, following = Area(key), [left.pop()]
            while following:
                cell = following.pop()
                area.cells.add(cell)
                for to, is_both_ways in steps[cell].items():
                    if is_both_ways and to in left:
                        left.discard(to)
                        following.append(to)
            for cell in area.cells:
                area.links.update((to, is_both_ways) for to, is_both_ways in steps[cell].items()
                                  if to not in area.cells and not area.links.get(to))
            area.is_wet = len(area.cells & wet) > WET * len(area.cells)
            count = len(area.cells)
            area.middle = Vector(*(sum(axis) / count for axis in zip(*(c.tuple for c in area.cells), strict=True)))
            yield area


def section_of(cell):
    return cell.x >> 4, cell.y >> 4, cell.z >> 4


KINDS = {}  # by the number of a state: whether the bot can stand on it, whether something with its feet in it can be


def kind_of(state_id):
    if state_id not in KINDS:
        state = blocks.state(state_id)
        top = top_of(state)
        can_hold = state.is_water or state.is_climbable
        KINDS[state_id] = (top is not None and 1 <= top < math.inf, top is None or top < 1 or can_hold,
                           top is not None and top < 1 or can_hold)
    return KINDS[state_id]


def places_to_be(grid, key):
    """Cells where the bot could stand, swim or climb, by the blocks in them and below them only."""
    x0, y0, z0 = (c * SIZE for c in key)
    chunk = grid.chunks.get((key[0], key[2]))
    if chunk is None:
        return
    for x in range(x0, x0 + SIZE):
        for z in range(z0, z0 + SIZE):
            holds_up = kind_of(chunk.get(x, y0 - 1, z))[0]
            for y in range(y0, y0 + SIZE):
                is_floor, has_room, is_its_own_floor = kind_of(chunk.get(x, y, z))
                if has_room and (holds_up or is_its_own_floor):
                    yield Vector(x, y, z)
                holds_up = is_floor


class Route:
    """A search over the areas. Iterate over it, others can run between the steps. After that `cells` are those of all
    areas on the way, or None. When it `is_done`, there is no way where something is loaded; `closed` are the areas that
    the bot can get to."""

    def __init__(self, areas, start, goals, both_ways=False, max_new=None):
        self.areas, self.start, self.goals, self.both_ways = areas, start, goals, both_ways
        self.max_new = MAX_NEW if max_new is None else max_new  # cells
        self.cells, self.closed, self.is_done = None, set(), False

    def size(self):
        return sum(len(area.cells) for area in self.closed)

    def __iter__(self):
        first = (yield from self.areas.divide(section_of(self.start))).area_at.get(self.start)
        if first is None:  # it stands on something on which no way leads
            return
        ends = set()
        for goal in self.goals:
            area = (yield from self.areas.divide(section_of(goal))).area_at.get(goal)
            if area is not None:
                ends.add(area)
        if not ends:
            self.is_done = True
            return
        order, before, costs, new = itertools.count(), {first: None}, {first: 0}, 0
        heap = [(0, next(order), first)]
        while heap:
            _, _, area = heapq.heappop(heap)
            if area in self.closed:
                continue
            if area in ends:
                self.cells = {self.start}
                while area is not None:
                    self.cells |= area.cells
                    area = before[area]
                return
            self.closed.add(area)
            seen = set()
            for cell, is_both_ways in area.links.items():
                if cell in seen or self.both_ways and not is_both_ways:
                    continue
                key = section_of(cell)
                is_new = key not in self.areas.sections
                if is_new and new >= self.max_new:
                    return
                divided = yield from self.areas.divide(key)
                new += divided.size * is_new
                to = divided.area_at.get(cell)
                if to is None or to in self.closed:
                    continue
                seen |= to.cells
                cost = costs[area] + area.middle.distance(to.middle) * (config.COST_WATER if to.is_wet else 1)
                if cost < costs.get(to, math.inf):
                    costs[to], before[to] = cost, area
                    left = min(to.middle.distance(end.middle) for end in ends)
                    heapq.heappush(heap, (cost + left, next(order), to))
        self.is_done = True

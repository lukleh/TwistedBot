"""A* search over the cells of the grid."""

import heapq
import itertools
import math
import time

from . import config, logbot
from .gridspace import GridSpace

log = logbot.getlogger("ASTAR")

NODES_PER_ITERATION = 50  # how much is done before others get a chance to run


def heuristics(a, b):
    adx = abs(a.x - b.x)
    adz = abs(a.z - b.z)
    return config.COST_DIAGONAL * min(adx, adz) + config.COST_DIRECT * abs(adx - adz)


def edge_cost(a, b):
    """Never less than the heuristics, otherwise the path found would not be the shortest one."""
    cost = config.COST_DIRECT * math.hypot(a.x - b.x, a.z - b.z)
    if a.y < b.y:
        cost += config.COST_CLIMB
    elif a.y > b.y:
        cost += config.COST_FALL
    return cost


class AStar:
    """Iterate over it to search, others can run between the steps.

    After that `path` holds the coordinates from start to goal, or None. `closed` are the cells it has gone through;
    when there is no path these are all that the bot can get to, unless the search `was_cut_off` by a limit.
    """

    def __init__(self, grid, start, goals, avoid=()):
        """The path leads to the goal that is the easiest to get to. Avoid has pairs of neighbouring cells between which
        the bot is not to go."""
        self.graph = GridSpace(grid, start=start)
        self.start = start
        self.goals = frozenset(goals)
        self.avoid = avoid
        self.max_length = max(config.PATHFIND_MIN_LIMIT, min(
            max((start - goal).manhatan_size for goal in goals) * 2, config.PATHFIND_LIMIT))
        self.path = None
        self.closed = set()
        self.was_cut_off = False
        self.has_detours = False  # whether any step of the search costs more than its length

    def _estimate(self, coords):
        return min(heuristics(coords, goal) for goal in self.goals)

    def __iter__(self):
        t_start = time.monotonic()
        for costs in (config.COST_FARMLAND, config.COST_WATER), (config.COST_FARMLAND, 0), (0, 0):
            self.closed, self.was_cut_off, self.has_detours = set(), False, False
            yield from self._search(*costs)
            if self.path is not None or not self.was_cut_off or not self.has_detours:
                break  # otherwise the ways around lakes, and then those around fields, are too long
        result = "no path" if self.path is None else f"path {len(self.path)} steps long"
        log.msg(f"{result} from {self.start} to {self._goals_text()}, "
                f"{time.monotonic() - t_start:.2f} sec, {len(self.closed)} nodes")

    def _search(self, cost_of_farmland, cost_of_water):
        order = itertools.count()  # breaks ties, coordinates cannot be compared
        came_from = {self.start: None}
        costs = {self.start: 0}
        lengths = {self.start: 0}  # the same without what the fields and the water cost
        closed = self.closed
        heap = [(self._estimate(self.start), next(order), self.start)]
        while heap:
            _, _, current = heapq.heappop(heap)
            if current in closed:
                continue
            if current in self.goals:
                self.path = self._reconstruct(came_from, current)
                break
            closed.add(current)
            if len(closed) >= config.PATHFIND_MAX_NODES:
                self.was_cut_off = True
                break
            for state in self.graph.neighbours_of(current):
                coords = state.coords
                step = edge_cost(current, coords)
                length, cost = lengths[current] + step, costs[current] + step
                if self.graph.spoils_farmland(self.graph.get_state_coords(current), state):
                    cost += cost_of_farmland
                    self.has_detours = True
                if state.block.is_water:
                    cost += cost_of_water
                    self.has_detours = True
                if length > self.max_length:
                    self.was_cut_off = True
                    continue
                if cost >= costs.get(coords, math.inf) or (current, coords) in self.avoid:
                    continue
                costs[coords] = cost
                lengths[coords] = length
                came_from[coords] = current
                heapq.heappush(heap, (cost + self._estimate(coords), next(order), coords))
            if len(closed) % NODES_PER_ITERATION == 0:
                yield

    def _goals_text(self):
        return next(iter(self.goals)) if len(self.goals) == 1 else f"one of {len(self.goals)} cells"

    @staticmethod
    def _reconstruct(came_from, current):
        path = []
        while current is not None:
            path.append(current)
            current = came_from[current]
        return path[::-1]

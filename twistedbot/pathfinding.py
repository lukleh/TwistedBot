"""A* search over the cells of the grid."""

import heapq
import itertools
import math
import time

from . import config, logbot
from .gridspace import GridSpace

log = logbot.getlogger("ASTAR")

NODES_PER_ITERATION = 50  # how much is done before others get a chance to run
LOOKS_FROM_GOAL = 300  # cells, after which it checks whether the goal can be got to at all
MAX_ENCLOSED = 1000  # cells; when so many lead to the goal it is not cut off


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
    when there is no path these are all that the bot can get to, unless the search `was_cut_off` by a limit, or ended
    because only a few cells lead to the goal, such as on a branch, and the start is not among them.
    """

    def __init__(self, grid, start, goals, avoid=(), both_ways=False, among=None, cost_of_water=config.COST_WATER,
                 needs_all=False):
        """The path leads to the goal that is the easiest to get to. Avoid has pairs of neighbouring cells between which
        the bot is not to go. Both_ways means only steps that the bot can also go back, not down where it cannot jump
        up again. For the way of a mob, water costs nothing. Needs_all is for who wants to know all cells that the bot
        can get to when there is no path."""
        self.graph = GridSpace(grid, start=start)
        self.start = start
        self.goals = frozenset(goals)
        self.avoid = avoid
        self.both_ways = both_ways
        self.among = among  # the only cells to use, None for all
        self.max_length = max(config.PATHFIND_MIN_LIMIT, min(
            max((start - goal).manhatan_size for goal in goals) * 2, config.PATHFIND_LIMIT))
        if among is not None:  # they are few, and the way can be long
            self.max_length = math.inf
        self.needs_all = needs_all
        self.path = None
        self.closed = set()
        self.was_cut_off = self.is_enclosed = False
        self.cost_of_farmland, self.cost_of_water = config.COST_FARMLAND, cost_of_water
        self.has_spoiled = self.has_swum = False  # whether any step of the search costs more than its length for that

    def _estimate(self, coords):
        return min(heuristics(coords, goal) for goal in self.goals)

    def __iter__(self):
        t_start = time.monotonic()
        yield from self._search()
        while (self.was_cut_off and not self.is_enclosed and self.path is None
               and (self.has_swum or self.has_spoiled)):
            if self.has_swum:  # the ways around lakes are too long
                self.cost_of_water = 0
            else:  # and those around fields
                self.cost_of_farmland = 0
            self.closed, self.was_cut_off, self.has_spoiled, self.has_swum = set(), False, False, False
            yield from self._search()
        result = "no path" if self.path is None else f"path {len(self.path)} steps long"
        log.msg(f"{result} from {self.start} to {self._goals_text()}, "
                f"{time.monotonic() - t_start:.2f} sec, {len(self.closed)} nodes")

    def _search(self):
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
            here = self.graph.get_state_coords(current)
            for state in self.graph.neighbours_of(current):
                if self.both_ways and not self.graph.can_go(state, here):
                    continue
                coords = state.coords
                if self.among is not None and coords not in self.among:
                    continue
                step = edge_cost(current, coords)
                length, cost = lengths[current] + step, costs[current] + step
                if self.cost_of_farmland and self.graph.spoils_farmland(here, state):
                    cost += self.cost_of_farmland
                    self.has_spoiled = True
                if self.cost_of_water and state.block.is_water:
                    cost += self.cost_of_water
                    self.has_swum = True
                if length > self.max_length:
                    self.was_cut_off = True
                    continue
                if cost >= costs.get(coords, math.inf) or (current, coords) in self.avoid:
                    continue
                costs[coords] = cost
                lengths[coords] = length
                came_from[coords] = current
                heapq.heappush(heap, (cost + self._estimate(coords), next(order), coords))
            if len(closed) == LOOKS_FROM_GOAL and not self.needs_all:
                yield from self._look_from_goal()
                if self.is_enclosed:
                    self.was_cut_off = True
                    break
            if len(closed) % NODES_PER_ITERATION == 0:
                yield

    def _look_from_goal(self):
        """Goes against the way of the bot. The search itself goes through all that is around the start before it ends
        without a path, and that can take minutes."""
        found, following = set(self.goals), list(self.goals)
        while following:
            if self.start in found or len(found) > MAX_ENCLOSED:
                return
            here = self.graph.get_state_coords(following.pop())
            for state in self.graph.leading_to(here):
                if state.coords not in found and (not self.both_ways or self.graph.can_go(here, state)):
                    found.add(state.coords)
                    following.append(state.coords)
            if len(found) % NODES_PER_ITERATION == 0:
                yield
        self.is_enclosed = self.start not in found

    def _goals_text(self):
        return next(iter(self.goals)) if len(self.goals) == 1 else f"one of {len(self.goals)} cells"

    @staticmethod
    def _reconstruct(came_from, current):
        path = []
        while current is not None:
            path.append(current)
            current = came_from[current]
        return path[::-1]

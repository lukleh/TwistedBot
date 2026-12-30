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

    After that `path` holds the coordinates from start to goal, or None.
    """

    def __init__(self, grid, start, goal, avoid=()):
        """Avoid has pairs of neighbouring cells between which the bot is not to go."""
        self.graph = GridSpace(grid, start=start)
        self.start = start
        self.goal = goal
        self.avoid = avoid
        self.max_cost = max(config.PATHFIND_MIN_LIMIT, min((start - goal).manhatan_size * 2, config.PATHFIND_LIMIT))
        self.path = None

    def __iter__(self):
        t_start = time.monotonic()
        order = itertools.count()  # breaks ties, coordinates cannot be compared
        came_from = {self.start: None}
        costs = {self.start: 0}
        closed = set()
        heap = [(heuristics(self.start, self.goal), next(order), self.start)]
        while heap:
            _, _, current = heapq.heappop(heap)
            if current in closed:
                continue
            if current == self.goal:
                self.path = self._reconstruct(came_from, current)
                break
            closed.add(current)
            if len(closed) >= config.PATHFIND_MAX_NODES:
                break
            for state in self.graph.neighbours_of(current):
                coords = state.coords
                cost = costs[current] + edge_cost(current, coords)
                if cost > self.max_cost or cost >= costs.get(coords, math.inf) or (current, coords) in self.avoid:
                    continue
                costs[coords] = cost
                came_from[coords] = current
                heapq.heappush(heap, (cost + heuristics(coords, self.goal), next(order), coords))
            if len(closed) % NODES_PER_ITERATION == 0:
                yield
        result = "no path" if self.path is None else f"path {len(self.path)} steps long"
        log.msg(f"{result} from {self.start} to {self.goal}, "
                f"{time.monotonic() - t_start:.2f} sec, {len(closed)} nodes")

    @staticmethod
    def _reconstruct(came_from, current):
        path = []
        while current is not None:
            path.append(current)
            current = came_from[current]
        return path[::-1]

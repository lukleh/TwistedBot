"""Going where the bot has not been, to see what is there."""

import heapq
import itertools
import math

from . import config, logbot
from .gridspace import GridSpace
from .jobs import Failed, Reason, is_alone, skill
from .moving import MAX_POCKET, get_free, walk
from .pathfinding import edge_cost
from .utils import grid_shift

log = logbot.getlogger("EXPLORING")

MAX_CELLS = 5000  # that it looks at: about 35 blocks to each side
MIN_GAIN = 8  # blocks from all places where it has been
MAX_LANDING_TICKS = 100
SEEN_EVERY = 8  # blocks of the way
MAX_ATTEMPTS = 5  # when a danger moves the bot or the place is flooded
SIDES = (1, 0), (-1, 0), (0, 1), (0, -1)
CELLS_AT_ONCE = 20  # before others get a chance to run


@skill("explore", title=lambda world: "explore")
async def explore(job):
    """One leg, to where the bot sees the most that it has not seen yet, and there to the place that is the farthest
    from all where it has been. From there the bot can come back, unless
    it has been everywhere else: then it also jumps down from a ledge or a treetop. When there is only water left, it
    swims, one leg after another until it comes to land."""
    await job.look_after_itself()
    grid = job.world.grid
    places = job.bot.explored.setdefault(job.world.dimension.name, [])
    has_got_out = False
    for _ in range(MAX_ATTEMPTS):
        await lands(job)
        await get_free(job)
        start = await lands(job)
        path = await way_to_new_place(job, start, places, View(job), is_alone(job.world) and not has_got_out)
        if start != grid.standing_on(job.body.aabb):
            log.msg("moved during the search")
            continue
        if path is None:
            if not has_got_out and job.bot.no_way_from == start:
                has_got_out = True
                await job.look_after_itself()  # it can cut a way out
                continue
            raise Failed(Reason.NO_PATH, "there is nowhere to go from here")
        log.msg(f"explore from {path[0]} to {path[-1]}")
        interruptions = job.interruptions
        try:
            await walk(job, path, set())
        except Failed:
            if job.interruptions == interruptions:
                raise
            log.msg("a danger came")
        else:
            if is_land(GridSpace(grid).get_state_coords(path[-1])):
                return
            log.msg("on from here, I am in the water")
        finally:  # also when it did not get there, so that it goes to another side next time
            places += [*path[::SEEN_EVERY], path[-1]]
    raise Failed(Reason.STUCK, "too much has changed on the way")


def is_land(state):
    return state.can_stand and not state.block.is_water


async def lands(job):
    """The cell where the bot stands then."""
    return await job.until(lambda: job.world.grid.standing_on(job.body.aabb), MAX_LANDING_TICKS, Reason.MOVED,
                           "in the air")


class View:
    """What the bot has seen of the world, and what it would see from somewhere else. It looks for trees and animals in
    all that the server shows it, which is a lot more than one leg. So places where it has not been can still be old to
    it: in a desert it had walked for four minutes in a circle."""

    def __init__(self, job):
        loaded, body = set(job.world.grid.chunks), job.body
        self.seen = job.bot.seen.setdefault(job.world.dimension.name, set())
        self.seen |= loaded
        self.x, self.z = body.x, body.z
        self.here = grid_shift(body.x) >> 4, grid_shift(body.z) >> 4
        self.loaded = loaded
        self.edge = {(x + dx, z + dz) for x, z in self.seen for dx, dz in SIDES} - self.seen
        self.news = {}

    def forget(self):
        self.seen.clear()
        self.seen |= self.loaded
        self.news.clear()

    def new_from(self, cell):
        """How many chunks it would see there for the first time, and how near it comes to others. Between two places
        that are a chunk apart it takes a part of both, so a step over the border of a chunk is not worth more than
        others."""
        x, z = (cell.x + 0.5 - self.x) / 16, (cell.z + 0.5 - self.z) / 16
        low_x, low_z = math.floor(x), math.floor(z)
        new = nearness = 0
        for to_x, to_z in itertools.product((low_x, low_x + 1), (low_z, low_z + 1)):
            part = (1 - abs(x - to_x)) * (1 - abs(z - to_z))
            count, near = self.new_after(to_x, to_z)
            new, nearness = new + part * count, nearness + part * near
        return round(new, 1), round(nearness, 1)

    def new_after(self, dx, dz):
        """When it goes so many chunks from here."""
        if (dx, dz) not in self.news:
            new = sum((x + dx, z + dz) not in self.seen for x, z in self.loaded)
            x, z = self.here[0] + dx, self.here[1] + dz
            self.news[dx, dz] = new, -min((math.hypot(x - to_x, z - to_z) for to_x, to_z in self.edge), default=0)
        return self.news[dx, dz]


async def way_to_new_place(job, start, places, view, gets_out=False):
    """When it has been everywhere, it goes where it was the longest ago. In a closed tunnel that is only to and fro, so
    first it gets out when it can."""
    for known in (places, []):
        for comes_back, swims in (True, False), (False, False), (True, True):
            if path := await way_to_farthest(job, start, known, view, comes_back, swims):
                return path
        if gets_out and job.bot.no_way_from == start:
            return None
        places.clear()
        view.forget()
    return None


def is_deep(space, state):
    """With more water above it."""
    return state.block.is_water and space.get_state(state.x, state.y + 1, state.z).block.is_water


async def way_to_farthest(job, start, places, view, comes_back=True, swims=False):
    """The path to the cell on land, or None. When it swims, the cell can also be on the water. To come back it has
    only steps that the bot can take back, so it does not get into a pit."""
    space, order = GridSpace(job.world.grid, start), itertools.count()
    costs, came_from, heap, closed = {start: 0}, {start: None}, [(0, next(order), start)], set()
    best, most, known = None, (False, 0, -math.inf, 0), [start, *places]
    middle_x, middle_z = (sum(axis) / len(known) for axis in zip(*((p.x, p.z) for p in known), strict=True))
    while heap and len(closed) < MAX_CELLS:
        cost, _, current = heapq.heappop(heap)
        if current in closed:
            continue
        closed.add(current)
        here = space.get_state_coords(current)
        gain = min(math.hypot(current.x - place.x, current.z - place.z) for place in known)
        # On open ground many places are equally far. It goes on outwards then: it sees farther than one leg, so in a
        # circle it would see the same again.
        on_land = is_land(here)
        worth = on_land, *view.new_from(current), gain + math.hypot(current.x - middle_x, current.z - middle_z)
        if (on_land or swims and here.block.is_water) and gain >= MIN_GAIN and worth > most:
            best, most = current, worth
        is_under_water = is_deep(space, here)
        for state in space.neighbours_of(current):
            if not is_under_water and is_deep(space, state):
                continue  # there is nothing to see, and the sea has thousands of cells
            total = cost + edge_cost(current, state.coords) + config.COST_WATER * state.block.is_water
            if total < costs.get(state.coords, math.inf) and (not comes_back or space.can_go(state, here)):
                costs[state.coords], came_from[state.coords] = total, current
                heapq.heappush(heap, (total, next(order), state.coords))
        if len(closed) % CELLS_AT_ONCE == 0:
            await job.pause()
    if best is None:
        log.msg(f"nothing among {len(closed)} cells from {start}"
                f", the bot is at {job.body.position}, {space.get_state_coords(start)}")
        if not comes_back and len(closed) < MAX_POCKET:
            job.bot.no_way_from = start
        return None
    path = [best]
    while came_from[path[-1]] is not None:
        path.append(came_from[path[-1]])
    return path[::-1]

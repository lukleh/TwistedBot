"""Going where the bot has not been, to see what is there."""

import heapq
import itertools
import math

from . import config, logbot
from .gridspace import GridSpace
from .jobs import Failed, Reason, skill
from .moving import MAX_POCKET, get_free, walk
from .pathfinding import edge_cost

log = logbot.getlogger("EXPLORING")

MAX_CELLS = 5000  # that it looks at: about 35 blocks to each side
MIN_GAIN = 8  # blocks from all places where it has been
MAX_LANDING_TICKS = 100
SEEN_EVERY = 8  # blocks of the way
MAX_INTERRUPTIONS = 5  # by dangers
CELLS_AT_ONCE = 20  # before others get a chance to run


@skill("explore", title=lambda world: "explore")
async def explore(job):
    """One leg, to the place that is the farthest from all where it has been. From there the bot can come back, unless
    it has been everywhere else: then it also jumps down from a ledge or a treetop."""
    await job.look_after_itself()
    places = job.bot.explored.setdefault(job.world.dimension.name, [])
    has_got_out = False
    for _ in range(MAX_INTERRUPTIONS):
        try:
            path = await way_to_new_place(job, places)
        except Failed as e:
            start = job.world.grid.standing_on(job.body.aabb)
            if e.reason is not Reason.NO_PATH or has_got_out or start is None or job.bot.no_way_from != start:
                raise
            has_got_out = True
            await job.look_after_itself()  # it can cut a way out
            if job.world.grid.standing_on(job.body.aabb) == start:
                raise
            continue
        log.msg(f"explore from {path[0]} to {path[-1]}")
        interruptions = job.interruptions
        try:
            await walk(job, path, set())
        except Failed:
            if job.interruptions == interruptions:
                raise
            log.msg("a danger came")
            await job.until(lambda: job.world.grid.standing_on(job.body.aabb), MAX_LANDING_TICKS, Reason.MOVED,
                            "in the air")
        else:
            return
        finally:  # also when it did not get there, so that it goes to another side next time
            places += [*path[::SEEN_EVERY], path[-1]]
    raise Failed(Reason.STUCK, "there are too many dangers on the way")


async def way_to_new_place(job, places):
    await get_free(job)
    start = job.world.grid.standing_on(job.body.aabb)
    if start is None:
        raise Failed(Reason.MOVED, "in the air")
    for known in (places, []):  # when it has been everywhere, it goes where it was the longest ago
        for comes_back in (True, False):
            if path := await way_to_farthest(job, start, known, comes_back):
                return path
        places.clear()
    raise Failed(Reason.NO_PATH, "there is nowhere to go from here")


async def way_to_farthest(job, start, places, comes_back=True):
    """The path to the cell on land, or None. To come back it has only steps that the bot can take back, so it does not
    get into a pit."""
    space, order = GridSpace(job.world.grid, start), itertools.count()
    costs, came_from, heap, closed = {start: 0}, {start: None}, [(0, next(order), start)], set()
    best, most = None, 0
    while heap and len(closed) < MAX_CELLS:
        cost, _, current = heapq.heappop(heap)
        if current in closed:
            continue
        closed.add(current)
        here = space.get_state_coords(current)
        gain = min(math.hypot(current.x - place.x, current.z - place.z) for place in [start, *places])
        if here.can_stand and not here.block.is_water and gain >= MIN_GAIN and gain > most:
            best, most = current, gain
        for state in space.neighbours_of(current):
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

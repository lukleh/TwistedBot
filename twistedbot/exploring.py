"""Going where the bot has not been, to see what is there."""

import heapq
import itertools
import math

from . import logbot
from .gridspace import GridSpace
from .jobs import Failed, Reason, skill
from .moving import travel
from .pathfinding import edge_cost

log = logbot.getlogger("EXPLORING")

MAX_CELLS = 5000  # that it looks at: about 35 blocks to each side
MIN_GAIN = 8  # blocks from all places where it has been
WATER = 4  # what a step in water costs more; the bot swims slowly and does not see the ground
CELLS_AT_ONCE = 20  # before others get a chance to run


@skill("explore", title=lambda world: "explore")
async def explore(job):
    """One leg, to the place that is the farthest from all where it has been. From there the bot can come back."""
    start = job.world.grid.standing_on(job.body.aabb)
    if start is None:
        raise Failed(Reason.MOVED, "in the air")
    places = job.bot.explored.setdefault(job.world.dimension.name, [])
    places.append(start)
    goal = await farthest(job, start, places)
    if goal is None:
        raise Failed(Reason.NO_PATH, "I have been everywhere I can get to from here")
    log.msg(f"explore from {start} to {goal}")
    try:
        await travel(job, goal)
    except Failed:
        places.append(goal)  # next time to another side
        raise


async def farthest(job, start, places):
    """The cell with the best gain for the way to it, or None. It takes only steps that it can take back, so it does not
    get into a pit."""
    space, order = GridSpace(job.world.grid, start), itertools.count()
    costs, heap, closed = {start: 0}, [(0, next(order), start)], set()
    best, most = None, 0
    while heap and len(closed) < MAX_CELLS:
        cost, _, current = heapq.heappop(heap)
        if current in closed:
            continue
        closed.add(current)
        here = space.get_state_coords(current)
        gain = min(math.hypot(current.x - place.x, current.z - place.z) for place in places)
        if here.can_stand and gain >= MIN_GAIN and gain - cost / 100 > most:
            best, most = current, gain - cost / 100
        for state in space.neighbours_of(current):
            total = cost + edge_cost(current, state.coords) + WATER * state.block.is_water
            if total < costs.get(state.coords, math.inf) and space.can_go(state, here):
                costs[state.coords] = total
                heapq.heappush(heap, (total, next(order), state.coords))
        if len(closed) % CELLS_AT_ONCE == 0:
            await job.pause()
    return best

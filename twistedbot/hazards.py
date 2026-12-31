"""Getting out of fire and lava, putting out the flames and coming up for air.

Recorded on the official server: lava takes 4 of 20 health every 10 ticks, fire 1. After that the bot burns on, 1 every
20 ticks, for 15 seconds after lava and 8 after fire, or until it gets into water. It holds its breath for 300 ticks,
then drowning takes 2 every 20 ticks.
"""

import copy
import itertools
import math
from collections import deque

from . import logbot
from .blocks import CAMPFIRES, FIRE
from .digging import aim_at, dig
from .jobs import Failed, Reason, alarm, skill
from .moving import find_path, walk
from .physics import Physics
from .utils import Vector, Vector2D, grid_shift

log = logbot.getlogger("HAZARDS")

BURNS = FIRE | CAMPFIRES
HURTS = BURNS | {"cactus", "sweet_berry_bush", "wither_rose"}  # those who touch it
ON_FIRE = 1  # bit of the flags
HEAT = 9  # urgency of the alarms, mobs have 0
WAYS = [Vector2D(math.cos(a * math.pi / 4), math.sin(a * math.pi / 4)) for a in range(8)]
FORESEEN_TICKS = 60  # lava kills in 50
SAFE_TICKS = 3  # out of it, on the ground
MAX_FALL = 3  # blocks
MAX_FALL_TICKS = 40
KEPT_TICKS = 5  # then it looks again
MAX_TICKS = 600
WATER_NEAR = 8  # blocks
MAX_WAY_TO_WATER = 20  # steps
PATIENCE = 100  # ticks before it looks for water again
SHORT_OF_AIR = 200  # ticks
MAX_CELLS_OF_WATER = 3000


class Hazards:
    """What the bot remembers of them."""

    def __init__(self):
        self.beside = None  # the cell of the bot and the lava beside it, in the last tick
        self.no_water_until = 0
        self.no_air_until = 0


def is_hot(status):
    """Whether fire and lava hurt it."""
    return "fire_resistance" not in status.effects


def is_burning(world):
    return bool(world.bot.status.data.get("shared_flags", 0) & ON_FIRE) and is_hot(world.bot.status)


def touched_cells(body):
    box = body.box
    return itertools.product(*(range(grid_shift(box[i]), grid_shift(box[i + 3]) + 1) for i in range(3)))


def harm_at(world, body):
    """How much the bot touches there: 0 is nothing, lava is worse than the others."""
    worst = 0
    for cell in touched_cells(body):
        state = world.grid.get_state(*cell)
        if state.is_lava and is_hot(world.bot.status):
            return 4
        if state.name in HURTS and (state.name not in BURNS or is_hot(world.bot.status)):
            worst = 1
    return worst


def lava_beside(world, cell):
    return {(dx, dy, dz) for dx, dz in ((1, 0), (-1, 0), (0, 1), (0, -1)) for dy in (0, 1)
            if world.grid.get_state(cell.x + dx, cell.y + dy, cell.z + dz).is_lava}


def is_lava_coming(world):
    """It has just come beside the bot, which stands there. The next step of it is to the bot, in 30 ticks."""
    hazards, cell = world.bot.hazards, world.bot.bot_object.position.grid_shift()
    now = cell, lava_beside(world, cell)
    before, hazards.beside = hazards.beside, now
    return before is not None and before[0] == cell and bool(now[1] - before[1]) and is_hot(world.bot.status)


def is_short_of_air(world):
    status, now = world.bot.status, world.game_ticks
    return (status.air < SHORT_OF_AIR and world.bot.hazards.no_air_until <= now and is_under_water(world)
            and not {"water_breathing", "conduit_power"} & status.effects.keys())


def is_under_water(world):
    return world.grid.get_state(*world.bot.bot_object.position_eyelevel.grid_shift().tuple).is_water


@alarm(urgency=HEAT)
def hazards(world):
    if world.bot.status.game_mode not in ("survival", "adventure"):
        return None
    is_coming = is_lava_coming(world)
    if harm_at(world, world.bot.bot_object) or is_coming:
        return "get out"
    if is_short_of_air(world):
        return "come up"
    if is_burning(world) and world.bot.hazards.no_water_until <= world.game_ticks:
        return "put out the flames"
    return None


# ---- out of it

def foresee(world, body, way, is_jumping, enough):
    """How much it hurts to go there, by the physics, and whether the bot is out of it at the end."""
    physics, body = Physics(world.grid), copy.deepcopy(body)
    hurt, out, top = 0, 0, body.y
    for _ in range(FORESEEN_TICKS):
        body.direction, body.is_jumping = way, is_jumping
        physics.tick(body)
        harm = harm_at(world, body)
        hurt += harm + 0.01  # of two ways the shorter one
        top = max(top, body.y)
        out = 0 if harm else out + 1
        if hurt >= enough or top - body.y > MAX_FALL and not any(physics.fluid_heights(body.aabb)):
            return math.inf
        if out >= SAFE_TICKS and (body.on_ground or physics.fluid_heights(body.aabb)[0] > 0):
            return hurt
    return math.inf


def best_way_out(world, body):
    """The keys to press, or None."""
    best, least = None, math.inf
    for is_jumping in (False, True):
        for way in WAYS:
            hurt = foresee(world, body, way, is_jumping, least)
            if hurt < least:
                best, least = (way, is_jumping), hurt
    return best


def towards_ground(world, body):
    """When it is too far to foresee: straight to the nearest place where one can stand."""
    here = body.position.grid_shift()
    cells = []
    for dx, dy, dz in itertools.product(range(-10, 11), range(-1, 3), range(-10, 11)):
        cell = here.offset(dx, dy, dz)
        below, at, above = (world.grid.get_state(cell.x, cell.y + i, cell.z) for i in (-1, 0, 1))
        if below.is_full and not (at.collision or above.collision or at.is_harmful or above.is_harmful):
            cells.append(cell)
    if not cells:
        return Vector2D(0, 0), True
    nearest = min(cells, key=lambda cell: (cell - here).size)
    way = Vector2D(nearest.x + 0.5 - body.x, nearest.z + 0.5 - body.z)
    if way.size > 0:
        way.normalize()
    return way, True


@skill("get out", title=lambda world: "get out of here")
async def get_out(job):
    world, body = job.world, job.body
    if not harm_at(world, body):
        return await leave_the_lava(job)
    fluids = job.bot.physics.fluid_heights
    for _ in range(MAX_TICKS):
        keys = best_way_out(world, body)
        if keys is None and body.on_ground and not any(fluids(body.aabb)):  # not when it bobs above the lava
            await hit_it(job)
            keys = Vector2D(0, 0), False
        way, is_jumping = keys or towards_ground(world, body)
        for _ in range(KEPT_TICKS):
            body.direction, body.is_jumping = way, is_jumping
            await job.tick()
            if not harm_at(world, body) and (body.on_ground or fluids(body.aabb)[0] > 0):
                return None
    raise Failed(Reason.STUCK, "cannot get out of here")


async def hit_it(job):
    """Fire goes out with one blow. For when there is an abyss on every side. What stays is better than the fall."""
    world, body = job.world, job.body
    for cell in touched_cells(body):
        state = world.grid.get_state(*cell)
        if state.name in HURTS and state.hardness == 0:
            coords = Vector(*cell)
            aim = aim_at(world.grid, body.position_eyelevel, coords, lambda block: False)
            if aim is not None:
                await dig(job, coords, aim[1])
                return


async def leave_the_lava(job):
    """To the nearest cell that has none around."""
    grid = job.world.grid
    start = grid.standing_on(job.body.aabb)
    if start is None:
        return
    cells = [cell for d in itertools.product(range(-6, 7), range(-1, 2), range(-6, 7))
             if grid.get_state(*(cell := start.offset(*d)).offset(dy=-1).tuple).collision
             and not any(grid.get_state(cell.x + dx, cell.y + dy, cell.z + dz).is_lava
                         for dx, dy, dz in itertools.product((-2, -1, 0, 1, 2), (0, 1), (-2, -1, 0, 1, 2)))]
    path = await find_path(job, start, cells, ()) if cells else None
    if path is None:
        raise Failed(Reason.NO_PATH, "lava comes and I have nowhere to go")
    await walk(job, path, set())


# ---- the flames

@skill("put out the flames", title=lambda world: "put out the flames")
async def put_out(job):
    world, grid = job.world, job.world.grid
    await job.until(lambda: grid.standing_on(job.body.aabb), MAX_FALL_TICKS, Reason.MOVED, "in the air")
    start = grid.standing_on(job.body.aabb)
    cells = [cell for d in itertools.product(range(-WATER_NEAR, WATER_NEAR + 1), range(-3, 3),
                                             range(-WATER_NEAR, WATER_NEAR + 1))
             if grid.get_state(*(cell := start.offset(*d)).tuple).is_water]
    path = await find_path(job, start, cells, ()) if cells else None
    if path is None or len(path) > MAX_WAY_TO_WATER:
        world.bot.hazards.no_water_until = world.game_ticks + PATIENCE
        raise Failed(Reason.NOT_FOUND, "there is no water near")
    await walk(job, path, set())
    await job.until(lambda: not is_burning(world), 20, Reason.REFUSED, "I still burn")


# ---- air

def way_to_air(grid, start):
    """Cells of water from the head to the nearest one with air, or None."""
    came_from, waiting = {start: None}, deque([start])
    while waiting and len(came_from) < MAX_CELLS_OF_WATER:
        cell = waiting.popleft()
        for dx, dy, dz in ((0, 1, 0), (1, 0, 0), (-1, 0, 0), (0, 0, 1), (0, 0, -1), (0, -1, 0)):
            there = cell.offset(dx, dy, dz)
            state = grid.get_state(*there.tuple)
            if there in came_from or state.collision or state.is_harmful or state.block_id is None:
                continue
            came_from[there] = cell
            if not state.is_water:
                way = [there]
                while came_from[way[-1]] is not None:
                    way.append(came_from[way[-1]])
                return way[::-1]
            if not grid.get_state(there.x, there.y - 1, there.z).collision:  # there is room for the legs
                waiting.append(there)
    return None


@skill("come up", title=lambda world: "come up for air")
async def come_up(job):
    world, body = job.world, job.body
    way = way_to_air(world.grid, body.position_eyelevel.grid_shift())
    if way is None:
        world.bot.hazards.no_air_until = world.game_ticks + PATIENCE
        raise Failed(Reason.NO_PATH, "there is no way to the air")
    for _ in range(MAX_TICKS):
        if not is_under_water(world) or not way:
            return
        head = body.position_eyelevel
        target = way[0].offset(0.5, 0.5, 0.5)
        across = Vector(target.x - head.x, 0, target.z - head.z).size
        if across < 0.2 and abs(target.y - head.y) < 0.4 and len(way) > 1:
            way.pop(0)
            continue
        body.direction = job.bot.physics.keys_to_stop_at(body, target.x, target.z)
        body.is_jumping = target.y > head.y - 0.1
        body.is_sneaking = target.y < head.y - 0.4
        await job.tick()

"""Breaking blocks: how long it takes, where to stand for it and what to hit first.

The rules are those of the official game: Player.getDestroySpeed, BlockState.getDestroyProgress, and
MultiPlayerGameMode of the client for the order of what is sent.
"""

import math

from . import config, packets, utils
from .gridspace import GridSpace
from .jobs import Failed, Reason
from .skills import hold_item

REACH = 4.5  # from the eyes to the nearest point of the block
PAUSE = 5  # ticks between two blocks
MAX_ANSWER_TICKS = 40
MAX_DIG_TICKS = 1200  # what takes longer is not worth it
MAX_IN_THE_WAY = 6
MAX_LANDING_TICKS = 20
STILL = 0.003  # blocks per tick

# Points of a block to aim at: the middle, and near the middle of each side.
AIMS = [(0.5, 0.5, 0.5), (0.5, 0.05, 0.5), (0.5, 0.95, 0.5), (0.5, 0.5, 0.05), (0.5, 0.5, 0.95), (0.05, 0.5, 0.5),
        (0.95, 0.5, 0.5)]

DOWN, UP, NORTH, SOUTH, WEST, EAST = range(6)


# ---- how long it takes

def tool_rules(world, state, item):
    """Speed of the item with the block, and whether the block drops something."""
    tool = None if item is None else item.get("tool")
    if tool is None:
        return 1.0, not state.needs_tool
    rules, speed, *_ = tool
    speeds, drops = [], []
    for of_blocks, rule_speed, is_correct in rules:
        if isinstance(of_blocks, str):
            applies = world.is_in_tag("block", state.block_id, of_blocks.removeprefix("minecraft:"))
        else:
            applies = state.block_id in of_blocks
        if applies:
            if rule_speed is not None:
                speeds.append(rule_speed)
            if is_correct is not None:
                drops.append(is_correct)
    return next(iter(speeds), speed), not state.needs_tool or next(iter(drops), False)


def progress_per_tick(world, state, item):
    """The block breaks when the sum is 1. Zero when it cannot be broken."""
    if state.hardness < 0:
        return 0.0
    if state.hardness == 0:
        return math.inf
    body, effects = world.bot.bot_object, world.bot.status.effects
    speed, drops = tool_rules(world, state, item)
    if speed > 1:
        speed += body.attributes.get("mining_efficiency", 0.0)
    haste = max(effects.get("haste", -1), effects.get("conduit_power", -1))
    speed *= 1 + (haste + 1) * 0.2
    if "mining_fatigue" in effects:
        speed *= 0.3 ** (effects["mining_fatigue"] + 1)
    speed *= body.attributes.get("block_break_speed", 1.0)
    if world.grid.get_state(*body.position_eyelevel.grid_shift().tuple).is_water:
        speed *= body.attributes.get("submerged_mining_speed", 0.2)
    if not body.on_ground:
        speed /= 5
    return speed / state.hardness / (30 if drops else 100)


def best_tool(world, state):
    """Name of the item from the inventory that breaks the block the fastest; None when the hand is as good."""
    best, name = progress_per_tick(world, state, None), None
    for _, item in world.inventory.occupied_slots():
        if (progress := progress_per_tick(world, state, item)) > best * 1.001:
            best, name = progress, item.name
    return name


# ---- where from

def distance_to_block(point, coords):
    return math.hypot(*(max(low - p, 0, p - low - 1)
                        for p, low in zip(point.tuple, coords.tuple, strict=True)))


def eyes_in(state):
    """Of the bot when it stands in the cell."""
    return utils.Vector(state.center_x, state.platform_y + config.PLAYER_EYELEVEL, state.center_z)


def aim_at(grid, eyes, coords, may_break):
    """Where to look to hit the block, or what the bot may break before it: the block that is hit and the point.

    May_break gets the block that is in the way. None when it is too far, or there is something else in the way.
    """
    if distance_to_block(eyes, coords) > REACH:
        return None
    in_the_way = None
    for aim in AIMS:
        point = coords.offset(*aim)
        way = point - eyes
        hit = grid.raycast_to_block(eyes, way, max_distance=min(1, REACH / way.size))
        if hit is None:
            continue
        if hit.coords == coords:
            return hit, point
        if in_the_way is None and may_break(hit):
            in_the_way = hit, point
    return in_the_way


def cells_around(grid, coords, among=None):
    """Cells to stand in from which the block is near enough, only from the given ones if there are any. Between them
    also None, for a pause. Not in water, where the bot swims up and down.
    """
    space = GridSpace(grid)
    radius = math.ceil(REACH)
    for dx in range(-radius, radius + 1):
        yield None
        for dz in range(-radius, radius + 1):
            for dy in range(-radius - 2, radius):
                cell = coords.offset(dx, dy, dz)
                if (dx, dz) == (0, 0) and dy > 0 or among and cell not in among:
                    continue
                if distance_to_block(cell.offset(0.5, config.PLAYER_EYELEVEL, 0.5), coords) > REACH + 1:
                    continue
                state = space.get_state_coords(cell)
                if state.can_stand and not state.can_hold:
                    yield state


def cells_to_dig_from(grid, coords, may_break, among=None):
    """Not those where the bot would have to dig what it stands on."""
    for state in cells_around(grid, coords, among):
        aim = state and aim_at(grid, eyes_in(state), coords, may_break)
        if state is None:
            yield None
        elif aim is not None and aim[0].coords != state.coords.offset(dy=-1):
            yield state.coords


# ---- and how

def face_of(eyes, coords):
    """Side of the block that the bot sees the most of."""
    dx, dy, dz = (eyes - coords.offset(0.5, 0.5, 0.5)).tuple
    size = max(abs(dx), abs(dy), abs(dz))
    if size == abs(dy):
        return UP if dy > 0 else DOWN
    if size == abs(dz):
        return SOUTH if dz > 0 else NORTH
    return EAST if dx > 0 else WEST


async def stand_still(job):
    """After walking the bot still slides, and would look beside the point that it has chosen. Not on ice for ever."""
    for _ in range(MAX_LANDING_TICKS):
        speed = job.body.velocities
        if job.body.on_ground and math.hypot(speed.x, speed.z) < STILL:
            return
        await job.tick()


def looks_at(grid, body, coords):
    """Whether the block is the first one where the bot looks. The official client digs no other."""
    look = utils.yaw_pitch_to_vector(body.yaw, body.pitch)
    hit = grid.raycast_to_block(body.position_eyelevel, look, max_distance=REACH + 0.001)
    return hit is not None and hit.coords == coords


async def dig(job, coords, point, may_go_on=lambda: True):
    """Looks at the point and breaks the block with the best tool the bot has.

    Done when the server says that the block is not there. It asks in every tick whether it may go on, because anything
    can change while it turns, takes a tool and digs.
    """
    world, grid = job.world, job.world.grid
    await job.until(lambda: job.body.on_ground, MAX_LANDING_TICKS, Reason.MOVED, "nothing to stand on")
    state = grid.get_state(*coords.tuple)
    tool = best_tool(world, state)
    if tool is not None:
        await hold_item(job, tool)
    ticks = ticks_to_dig(world, state)
    if ticks > MAX_DIG_TICKS:
        raise Failed(Reason.MISSING, f"cannot break {state.name}")
    if distance_to_block(job.body.position_eyelevel, coords) > REACH:
        raise Failed(Reason.MOVED, f"too far from {state.name} at {coords}")
    job.bot.turn_to_point(job.body, point)
    await job.tick()  # the server has to know where the bot looks
    protocol, face = world.protocol, face_of(job.body.position_eyelevel, coords)

    def send(action):
        job.bot.sequence += 1
        protocol.send("player_action", packets.player_action(action, coords, face, job.bot.sequence))

    def is_broken():
        """Another state is not enough, leaves change it when a log beside them has gone."""
        return grid.get_state(*coords.tuple).block_id not in (state.block_id, None)

    def check():
        if not may_go_on():
            raise Failed(Reason.BLOCKED, f"I must not break {state.name} at {coords} any more")
        if distance_to_block(job.body.position_eyelevel, coords) > REACH:
            raise Failed(Reason.MOVED, f"too far from {state.name} at {coords}")
        if not looks_at(grid, job.body, coords):
            raise Failed(Reason.MOVED, f"I do not see {state.name} at {coords} any more")

    if is_broken():
        raise Failed(Reason.MOVED, f"{state.name} at {coords} is not there any more")
    check()
    is_digging = True
    send(packets.DIG_START)
    protocol.send("punch")
    try:
        progress = 0.0
        dug = 0
        while ticks > 0 and progress < 1:
            dug += 1
            if dug > MAX_DIG_TICKS:  # it has got slower
                raise Failed(Reason.MISSING, f"cannot break {state.name}")
            await job.tick()
            if is_broken():  # by somebody else
                is_digging = not grid.get_state(*coords.tuple).is_air
                return
            check()
            progress += progress_per_tick(world, state, world.inventory.held_item)
            protocol.send("punch")
        if ticks > 0:
            send(packets.DIG_STOP)
        is_digging = False
    finally:
        if is_digging and world.protocol is protocol:
            send(packets.DIG_ABORT)
    await job.until(is_broken, MAX_ANSWER_TICKS, Reason.REFUSED, f"the server did not let me break {state.name}")
    await job.wait(PAUSE)


def ticks_to_dig(world, state):
    """With what the bot holds. Zero when the first click is enough."""
    progress = progress_per_tick(world, state, world.inventory.held_item)
    if progress >= 1:
        return 0
    return math.inf if progress == 0 else math.ceil(1 / progress)

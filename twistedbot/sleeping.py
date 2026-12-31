"""Sleeping in a bed. It skips the night, when the mobs are, and the bot comes back there after it has died.

The rules are those of the official server, ServerPlayer.startSleepInBed.
"""

from . import gamedata, logbot, packets
from .blocks import state
from .jobs import Failed, Reason, need, skill
from .using import click, click_on, is_replaceable, place, reach, repeat

log = logbot.getlogger("SLEEPING")

DAY = 24000  # ticks
DARK = range(12542, 23460)  # of a day, when the sky is clear
DUSK = 11500  # a room is built before the mobs come
MAX_WAY = 48  # blocks to a bed
MAX_BEDS = 3  # that it tries
SIDEWAYS, UP_OR_DOWN = 3, 2  # the bed must not be further
MAX_ANSWER_TICKS = 20
BEDS = {block["name"] for block in gamedata.BLOCKS if block["name"].endswith("_bed")}
HEADS = frozenset(number for number in range(gamedata.STATE_COUNT)
                  if state(number).name in BEDS and state(number).properties["part"] == "head")
FORGET = 12000  # ticks, until the next night
REFUSALS = {
    "no_sleep": "it is not night", "too_far_away": "the bed is too far",
    "obstructed": "there is something above the bed", "occupied": "somebody else is in the bed",
    "not_safe": "there are monsters near the bed",
}


def is_dark(clock):
    return clock.ticks is not None and clock.ticks % DAY in DARK


def is_evening(clock):
    """Or night."""
    return clock.ticks is not None and DUSK <= clock.ticks % DAY < DARK.stop


def bed_of(world):
    """Where the bot lies, or None."""
    return world.bot.status.data.get("sleeping_pos")


def get_up(world):
    if bed_of(world) is not None and world.protocol is not None:
        world.protocol.send("player_command", packets.player_command(world.bot.eid, packets.STOP_SLEEPING))


@need
def night(world):
    """Only while it has nothing else to do: an order does not wait until the morning."""
    is_night = world.dimension.name == "overworld" and is_dark(world.day_clock)
    return sleep_at_night if is_night and world.bot.jobs.command is None else None


async def sleep_at_night(job):
    await sleep(job)
    await job.wait(MAX_ANSWER_TICKS)
    if is_dark(job.world.day_clock):  # others are awake, or the time stands still
        raise Failed(Reason.REFUSED, "I got up and it is still night")


def own_bed(world):
    return next((item.name for _, item in world.inventory.occupied_slots() if item.name in BEDS), None)


async def beds_near(job):
    """The heads of beds in which nobody lies, the nearest first."""
    grid, here, found = job.world.grid, job.body.position, []
    for chunk in list(grid.chunks.values()):
        if max(abs(chunk.x * 16 + 8 - here.x), abs(chunk.z * 16 + 8 - here.z)) <= MAX_WAY + 8:
            found += [coords for coords in chunk.find(HEADS) if coords.distance(here) <= MAX_WAY
                      and grid.get_state(*coords.tuple).properties["occupied"] == "false"
                      and job.bot.bad_beds.get(coords, 0) <= job.world.game_ticks]
            await job.pause()
    return sorted(found, key=lambda coords: coords.distance(here))[:MAX_BEDS]


class NotNow(Failed):
    """Another bed would not help."""


@skill("sleep", title=lambda world: "sleep")
async def sleep(job):
    """Until the morning. In a bed that is near, otherwise in its own one."""
    world = job.world
    if world.dimension.name != "overworld":
        raise Failed(Reason.REFUSED, f"a bed explodes in {world.dimension.name}")
    reason = None
    for coords in await beds_near(job):
        try:
            return await sleep_in(job, coords)
        except NotNow:
            raise
        except Failed as e:
            log.msg(e.detail)
            reason = e
            job.bot.bad_beds[coords] = world.game_ticks + FORGET
    name = own_bed(world)
    if name is None:
        raise reason or Failed(Reason.MISSING, "I have no bed and see none")
    coords = place_for_bed(world)
    if coords is None:
        raise Failed(Reason.NOT_FOUND, "there is no room for my bed")
    await place(job, name, coords)
    job.bot.placed_bed = coords
    await sleep_in(job, coords)


async def sleep_in(job, coords):
    grid, status = job.world.grid, job.bot.status

    def find(eyes):
        x, y, z = (eyes - coords.offset(0.5, job.body.position_eyelevel.y - job.body.position.y, 0.5)).tuple
        is_near = max(abs(x), abs(z)) <= SIDEWAYS and abs(y) <= UP_OR_DOWN
        return click_on(grid, eyes, coords) if is_near else None

    async def act():
        await reach(job, coords, find)
        status.overlay = None
        await click(job, find)
    await repeat(job, act)
    try:
        await job.until(lambda: bed_of(job.world) or status.overlay, MAX_ANSWER_TICKS, Reason.REFUSED,
                        f"the server does not let me sleep in the bed at {coords}")
        if bed_of(job.world) is None:
            why = (status.overlay or "").removeprefix("block.minecraft.bed.")
            raise (NotNow if why in ("no_sleep", "not_safe") else Failed)(
                Reason.REFUSED, f"cannot sleep, {REFUSALS.get(why, why)}")
        log.msg(f"sleep in the bed at {coords}")
        while bed_of(job.world) is not None:
            await job.tick()
    finally:
        get_up(job.world)


def place_for_bed(world):
    """The middle of nine free cells on firm ground, so that it does not matter where the bot looks."""
    here = world.grid.standing_on(world.bot.bot_object.aabb)
    if here is None:
        return None
    around = [here.offset(dx, dy, dz) for dx in range(-3, 4) for dz in range(-3, 4) for dy in (0, 1, -1)]
    around = [cell for cell in around if max(abs(cell.x - here.x), abs(cell.z - here.z)) > 1]
    for cell in sorted(around, key=lambda cell: cell.distance(here)):
        if all(is_free(world, cell.offset(dx, 0, dz)) for dx in (-1, 0, 1) for dz in (-1, 0, 1)):
            return cell
    return None


def is_free(world, cell):
    """Also with grass, which goes away."""
    grid = world.grid
    below = grid.get_state(*cell.offset(dy=-1).tuple)
    states = [grid.get_state(*cell.offset(dy=dy).tuple) for dy in (0, 1)]
    return (all(is_replaceable(world, state) and not state.fluid_amount and not state.is_harmful for state in states)
            and any(box[4] == 1 for box in below.outline))

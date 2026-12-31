"""A hut for the night when there is no bed: blocks around the bot, so close that there is room for nothing else.

Nothing gets to the bot there and nothing sees it. In the morning, or before it goes somewhere else, the bot takes the
blocks with it again.
"""

from . import gamedata, logbot
from .collecting import pick_up
from .digging import dig
from .gridspace import GridSpace
from .jobs import Failed, Reason, need, skill
from .moving import travel
from .skills import hold_item
from .sleeping import is_dark
from .using import PAUSE, click, click_on, click_to_place, is_from_item, is_replaceable

log = logbot.getlogger("SHELTER")

SIDES = (1, 0), (-1, 0), (0, 1), (0, -1)
PLANKS = [name for name in gamedata.ITEM_IDS if name.endswith("_planks")]
MATERIAL = ["dirt", "cobblestone", "cobbled_deepslate", "netherrack", *PLANKS]  # the bot can get them back by hand
MAX_PLACES = 300  # cells that it compares
MAX_WAY = 10  # blocks to the hut
MAX_ATTEMPTS = 3
SLOW = 0.1  # blocks per tick
JUMP_TICKS = 30  # a jump has 12
DROPS_NEAR = 4  # blocks
WAIT_FOR_DROPS = 15  # ticks


def openings(grid, cell):
    """The cells beside the body and above it through which something could come. The one above is the last."""
    around = [cell.offset(dx, dy, dz) for dy in (0, 1) for dx, dz in SIDES]
    return [place for place in [*around, cell.offset(dy=2)] if not grid.get_state(*place.tuple).is_full]


def material_in(items):
    """How many blocks the bot has for it, by their name."""
    counts = {}
    for item in items:
        if item.name in MATERIAL:
            counts[item.name] = counts.get(item.name, 0) + item.count
    return counts


def is_place_for_hut(world, cell):
    """The bot can stand there, and place a block wherever there is none. The walls stand on the ground."""
    grid = world.grid
    here = grid.get_state(*cell.tuple)
    if here.fluid_amount or here.collision or not grid.get_state(*cell.offset(dy=-1).tuple).is_full:
        return False
    for place in openings(grid, cell):
        state = grid.get_state(*place.tuple)
        if state.fluid_amount or not is_replaceable(world, state):
            return False
        if place.y == cell.y and not grid.get_state(*place.offset(dy=-1).tuple).is_full:
            return False
    return True


async def places_for_hut(job):
    """Those that need the fewest blocks first, for example in a corner or beside a tree."""
    grid, start = job.world.grid, job.world.grid.standing_on(job.body.aabb)
    if start is None:
        raise Failed(Reason.MOVED, "in the air")
    space, seen, waiting, found = GridSpace(grid, start), {start}, [start], []
    for cell in waiting:
        if is_place_for_hut(job.world, cell):
            found.append((len(openings(grid, cell)) + cell.distance(start) / 4, len(found), cell))
        for state in space.neighbours_of(cell):
            if state.coords not in seen and len(seen) < MAX_PLACES and state.coords.distance(start) <= MAX_WAY:
                seen.add(state.coords)
                waiting.append(state.coords)
        await job.pause()
    return [cell for _, _, cell in sorted(found)]


@skill("take shelter", title=lambda world: "take shelter")
async def take_shelter(job):
    """Closed in when it is done."""
    reason = None
    for cell in (await places_for_hut(job))[:MAX_ATTEMPTS]:
        try:
            return await build(job, cell)
        except Failed as e:
            if e.reason is Reason.MISSING:
                raise
            log.msg(e.detail)
            reason = e
            await open_up(job)
    raise reason or Failed(Reason.NOT_FOUND, "there is no place for my hut")


async def build(job, cell):
    world, grid = job.world, job.world.grid
    await travel(job, cell)
    needed = len(openings(grid, cell)) + 1  # one more can have to hold the roof
    have = sum(material_in(item for _, item in world.inventory.occupied_slots()).values())
    if have < needed:
        raise Failed(Reason.MISSING, f"I need {needed} blocks for my hut, such as planks, and have {have}")
    while places := openings(grid, cell):
        if grid.standing_on(job.body.aabb) != cell:
            raise Failed(Reason.MOVED, "something has pushed me out of my hut")
        place, roof = places[0], cell.offset(dy=2)
        if place != roof:
            await put(job, place)
        elif click_to_place(world, job.body.position_eyelevel, roof, "") is not None:
            await put(job, roof)
        else:
            await put(job, support_for(world, roof), is_jumping=True)
    log.msg(f"closed in at {cell}")


def support_for(world, roof):
    """A place beside the roof, on a wall, for a block that the roof can be fixed to."""
    grid = world.grid
    for dx, dz in SIDES:
        place = roof.offset(dx, 0, dz)
        if is_replaceable(world, grid.get_state(*place.tuple)) and grid.get_state(*place.offset(dy=-1).tuple).is_full:
            return place
    raise Failed(Reason.BLOCKED, "there is nothing that could hold the roof of my hut")


async def put(job, place, is_jumping=False):
    """From where the bot is. It sees the top of a wall only when it jumps."""
    world = job.world
    name = next(iter(material_in(item for _, item in world.inventory.occupied_slots())), None)
    if name is None:
        raise Failed(Reason.MISSING, "I have no more blocks for my hut")

    def find(eyes):
        return click_to_place(world, eyes, place, name)

    await hold_item(job, name)
    reason = None
    for _ in range(MAX_ATTEMPTS):
        try:
            if is_jumping:
                await jump_until(job, lambda: find(job.body.position_eyelevel))
            await click(job, find, is_sneaking=not is_jumping)
        except Failed as e:
            reason = e
        if is_from_item(world, world.grid.get_state(*place.tuple), name):
            job.bot.shelter.append(place)
            await job.until(lambda: job.body.on_ground, JUMP_TICKS, Reason.MOVED, "nothing to stand on")
            return
        await job.wait(PAUSE)
    raise Failed(Reason.BLOCKED, f"cannot place {name} at {place}" + (f", {reason.detail}" if reason else ""))


async def jump_until(job, is_there):
    """At the top of the jump, where the bot moves so slowly that it still looks at the same point a tick later."""
    await job.until(lambda: job.body.on_ground, JUMP_TICKS, Reason.MOVED, "nothing to stand on")
    for _ in range(JUMP_TICKS):
        if abs(job.body.velocities.y) < SLOW and is_there():
            return
        job.body.is_jumping = True
        await job.tick()
    raise Failed(Reason.BLOCKED, "I do not see over the wall")


async def open_up(job):
    """Takes its blocks away again, the last one first, and with it."""
    grid, shelter = job.world.grid, job.bot.shelter
    if not shelter:
        return
    while shelter:
        place = shelter[-1]
        for _ in range(MAX_ATTEMPTS):
            chosen = click_on(grid, job.body.position_eyelevel, place)
            if grid.get_state(*place.tuple).name not in MATERIAL or chosen is None:
                break
            try:
                await dig(job, place, chosen.point)
            except Failed as e:
                log.msg(e.detail)
                await job.wait(PAUSE)
        shelter.remove(place)
    await job.wait(WAIT_FOR_DROPS)
    for entity in job.world.entities.near(job.body.position, DROPS_NEAR):
        if entity.name == "item" and entity.data.get("item") and entity.data["item"].name in MATERIAL:
            try:
                await pick_up(job, entity)
            except Failed as e:
                log.msg(e.detail)


@need
def leaving(world):
    """In the morning, and before the bot does anything else."""
    bot = world.bot
    if not bot.shelter:
        return None
    command = bot.jobs.command
    stays = is_dark(world.day_clock) if command is None else command.skill.name in ("take shelter", "stay in shelter")
    return None if stays else open_up


@skill("stay in shelter", title=lambda world: "stay in my hut until the morning")
async def stay(job):
    await take_shelter(job)
    while is_dark(job.world.day_clock):
        await job.look_after_itself()
        await job.tick()
    await open_up(job)

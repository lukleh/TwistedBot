"""A hut for the night when there is no bed: blocks around the bot, so close that there is room for nothing else.

Nothing gets to the bot there and nothing sees it. In the morning, or before it goes somewhere else, the bot takes the
blocks with it again.
"""

from collections import Counter

from . import gamedata, logbot
from .collecting import pick_up
from .digging import dig
from .gridspace import GridSpace
from .jobs import PATIENCE, Failed, Reason, alarm, skill
from .moving import travel
from .skills import hold_item
from .sleeping import is_dark
from .using import PAUSE, click, click_on, click_to_place, is_from_item, is_replaceable

log = logbot.getlogger("SHELTER")

SIDES = (1, 0), (-1, 0), (0, 1), (0, -1)
PLANKS = [name for name in gamedata.ITEM_IDS if name.endswith("_planks")]
MATERIAL = ["dirt", *PLANKS, "cobblestone", "cobbled_deepslate", "netherrack"]  # without a pickaxe the last are lost
MAX_PLACES = 300  # cells that it compares
MAX_WAY = 10  # blocks to the hut
MAX_ATTEMPTS = 3
SLOW = 0.1  # blocks per tick
JUMP_TICKS = 30  # a jump has 12
DROPS_NEAR = 4  # blocks
WAIT_FOR_DROPS = 15  # ticks
MAX_WAIT_TICKS = 100  # until the server has said what became of a click
FAR = 8  # blocks; a hut that the bot is not in any more, for example after it has died, stays there
BEFORE_ORDERS = -1  # but after every danger


class Hut:
    """What the bot has placed around itself. The grid takes a block out as soon as it changes, so what is left here is
    its own, also when somebody has placed the same again."""

    def __init__(self, world, order):
        self.grid, self.dimension = world.grid, world.dimension.name
        self.order = order  # for which it stands, or None
        self.is_ready = False
        self.blocks = {}  # coordinates: name
        self.sent = {}  # coordinates: name and tick, of clicks without an answer
        self.retry_at = 0
        self.watched = [self.blocks]
        self.grid.watches.append(self.watched)

    def settle(self, world):
        for place, (name, tick) in list(self.sent.items()):
            if is_from_item(world, self.grid.get_state(*place.tuple), name):
                self.blocks[place] = name
                del self.sent[place]
            elif world.game_ticks - tick > MAX_WAIT_TICKS:
                del self.sent[place]

    def is_wanted(self, world):
        """While the order runs that has built it. Without an order until the morning."""
        command = world.bot.jobs.command
        return self.order is command if command is not None else self.is_ready and is_dark(world.day_clock)

    def is_over(self, world):
        """There is nothing left, or the bot is elsewhere."""
        here = world.bot.bot_object.position
        return self.grid is not world.grid or not self.sent and all(place.distance(here) > FAR for place in self.blocks)

    def forget(self, world):
        self.grid.watches[:] = [watched for watched in self.grid.watches if watched is not self.watched]
        world.bot.hut = None


def openings(grid, cell):
    """The cells beside the body and above it through which something could come. The one above is the last."""
    around = [cell.offset(dx, dy, dz) for dy in (0, 1) for dx, dz in SIDES]
    return [place for place in [*around, cell.offset(dy=2)] if not grid.get_state(*place.tuple).is_full]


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


def needs_support(world, cell):
    """There is nothing beside the roof or above it that could hold it."""
    roof = cell.offset(dy=2)
    around = [roof.offset(dx, 0, dz) for dx, dz in SIDES] + [roof.offset(dy=1)]
    return all(is_replaceable(world, world.grid.get_state(*place.tuple)) for place in around)


def blocks_for_hut(world, cell):
    places = openings(world.grid, cell)
    return len(places) + (cell.offset(dy=2) in places and needs_support(world, cell))


async def places_for_hut(job):
    """Those that need the fewest blocks first, for example in a corner or beside a tree."""
    grid, start = job.world.grid, job.world.grid.standing_on(job.body.aabb)
    if start is None:
        raise Failed(Reason.MOVED, "in the air")
    space, seen, waiting, found = GridSpace(grid, start), {start}, [start], []
    for cell in waiting:
        if is_place_for_hut(job.world, cell):
            found.append((blocks_for_hut(job.world, cell) + cell.distance(start) / 4, len(found), cell))
        for state in space.neighbours_of(cell):
            if state.coords not in seen and len(seen) < MAX_PLACES and state.coords.distance(start) <= MAX_WAY:
                seen.add(state.coords)
                waiting.append(state.coords)
        await job.pause()
    return [cell for _, _, cell in sorted(found)]


@skill("take shelter", title=lambda world: "take shelter")
async def take_shelter(job):
    """Closed in when it is done. When a danger has come meanwhile, it looks for a place again where it is then."""
    reason, tried = None, set()
    while len(tried) < MAX_ATTEMPTS:
        await job.look_after_itself()
        interruptions = job.interruptions
        cell = next((cell for cell in await places_for_hut(job) if cell not in tried), None)
        if cell is None:
            break
        try:
            return await build(job, cell)
        except Failed as e:
            log.msg(e.detail)
            reason = e
            await open_hut(job)
            if e.reason is Reason.MISSING:
                break
            if job.interruptions == interruptions:
                tried.add(cell)
            await job.tick()
    raise reason or Failed(Reason.NOT_FOUND, "there is no place for my hut")


async def build(job, cell):
    world, grid = job.world, job.world.grid
    await travel(job, cell, comes_back=False)
    needed, have = blocks_for_hut(world, cell), sum(material_of(world).values())
    if have < needed:
        raise Failed(Reason.MISSING, f"I need {needed} blocks for my hut, such as planks, and have {have}")
    if job.bot.hut is not None:
        job.bot.hut.forget(world)
    hut = job.bot.hut = Hut(world, job.order)
    while places := openings(grid, cell):
        if grid.standing_on(job.body.aabb) != cell:
            raise Failed(Reason.MOVED, "something has pushed me out of my hut")
        place, roof = places[0], cell.offset(dy=2)
        if place != roof:
            await put(job, hut, place)
        elif needs_support(world, cell):
            await put(job, hut, support_for(world, roof), is_jumping=True)
        else:
            await put(job, hut, roof)
    hut.is_ready = True
    log.msg(f"closed in at {cell}")


def material_of(world):
    """How many blocks the bot has for it by their name, the best first."""
    counts = Counter()
    for _, item in world.inventory.occupied_slots():
        counts[item.name] += item.count
    return {name: counts[name] for name in MATERIAL if name in counts}


def support_for(world, roof):
    """A place beside the roof, on a wall, for a block that the roof can be fixed to."""
    grid = world.grid
    for dx, dz in SIDES:
        place = roof.offset(dx, 0, dz)
        if grid.get_state(*place.offset(dy=-1).tuple).is_full:
            return place
    raise Failed(Reason.BLOCKED, "there is nothing that could hold the roof of my hut")


async def put(job, hut, place, is_jumping=False):
    """From where the bot is. It sees the top of a wall only when it jumps."""
    world = job.world
    name = next(iter(material_of(world)), None)
    if name is None:
        raise Failed(Reason.MISSING, "I have no more blocks for my hut")

    def find(eyes):
        return click_to_place(world, eyes, place, name)

    def on_sent():
        hut.sent[place] = name, world.game_ticks

    await hold_item(job, name)
    reason = None
    for _ in range(MAX_ATTEMPTS):
        try:
            if is_jumping:
                await jump_until(job, lambda: find(job.body.position_eyelevel))
            await click(job, find, is_sneaking=not is_jumping, on_sent=on_sent)
        except Failed as e:
            reason = e
        hut.settle(world)
        if is_from_item(world, world.grid.get_state(*place.tuple), name):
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


# ---- opening it again

@alarm(urgency=BEFORE_ORDERS)
def hut_in_the_way(world):
    """In the morning, before every other order, and when it did not get ready, whatever the reason was."""
    hut = world.bot.hut
    if hut is None or hut.is_wanted(world) or hut.retry_at > world.game_ticks:
        return None
    return "open my hut"


@skill("open my hut", title=lambda world: "open my hut")
async def open_hut(job):
    """Takes its blocks away, the last one first, and with it."""
    world, hut = job.world, job.bot.hut
    if hut is None:
        return
    await job.until(lambda: hut.settle(world) or not hut.sent, MAX_WAIT_TICKS + 1, Reason.REFUSED,
                    "the server does not answer")
    if not hut.is_over(world):
        for place in reversed(list(hut.blocks)):
            await take_away(job, hut, place)
        await pick_up_blocks(job)
    if hut.is_over(world):
        hut.forget(world)
        return
    hut.order, hut.retry_at = None, world.game_ticks + PATIENCE
    raise Failed(Reason.REFUSED, "I cannot open my hut")


async def take_away(job, hut, place):
    for _ in range(MAX_ATTEMPTS):
        point = click_on(hut.grid, job.body.position_eyelevel, place)
        if place not in hut.blocks or point is None:
            return
        try:
            await dig(job, place, point.point, may_go_on=lambda: place in hut.blocks)
        except Failed as e:
            log.msg(e.detail)
            await job.wait(PAUSE)


async def pick_up_blocks(job):
    await job.wait(WAIT_FOR_DROPS)
    was_busy, job.is_busy_with_itself = job.is_busy_with_itself, True  # it does not go to bed on the way
    try:
        for entity in job.world.entities.near(job.body.position, DROPS_NEAR):
            if entity.name == "item" and entity.data.get("item") and entity.data["item"].name in MATERIAL:
                try:
                    await pick_up(job, entity)
                except Failed as e:
                    log.msg(e.detail)
    finally:
        job.is_busy_with_itself = was_busy


@skill("stay in shelter", title=lambda world: "stay in my hut until the morning")
async def stay(job):
    await take_shelter(job)
    while is_dark(job.world.day_clock):
        await job.look_after_itself()
        await job.tick()
    await open_hut(job)

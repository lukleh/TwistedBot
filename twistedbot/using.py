"""Clicking on blocks: placing, opening, using. The bot goes where it can reach the place, and looks there.

The rules are those of the official game: BlockItem.place, ServerPlayerGameMode.useItemOn and MultiPlayerGameMode of the
client. The world can change while the bot walks and turns, so what to click is chosen again right before the click.
"""

import functools
from dataclasses import dataclass

from . import gamedata, logbot, packets, utils
from .axisbox import AABB
from .digging import DOWN, EAST, NORTH, REACH, SOUTH, UP, WEST, cells_around, dig, eyes_in, face_of, stand_still
from .digging import aim_at as aim_at_block
from .inventory import FIRST_ACTIVE_SLOT, MAIN_SLOT, OFFHAND_SLOT
from .jobs import Failed, Reason, skill
from .moving import travel
from .skills import hold_item

log = logbot.getlogger("USING")

MAX_ATTEMPTS = 5
MAX_ANSWER_TICKS = 100
PAUSE = 5  # ticks between two clicks, or after one that has not worked
BLOCK_NAMES = {block["name"] for block in gamedata.BLOCKS}
MERGING = {"snow", "scaffolding", "vine", "glow_lichen", "sculk_vein", "resin_clump"}  # with more of the same
WITH_WINDOW = {"chest", "trapped_chest", "ender_chest", "barrel", "furnace", "blast_furnace", "smoker",
               "crafting_table", *(name for name in BLOCK_NAMES if name.endswith(("copper_chest", "shulker_box")))}
# they take the click whatever the bot holds
ONLY_BY_REDSTONE = {"iron_door", "iron_trapdoor"}
INSIDE = 0.001  # of the block, so that the ray does not end just before it

NORMALS = {UP: (0, 1, 0), NORTH: (0, 0, -1), SOUTH: (0, 0, 1), WEST: (-1, 0, 0), EAST: (1, 0, 0), DOWN: (0, -1, 0)}


@dataclass(frozen=True)
class Click:
    coords: utils.Vector
    face: int
    point: utils.Vector


# ---- what to click

def click_on(grid, eyes, coords):
    """To use the block. None when the bot does not see it from there."""
    aim = aim_at_block(grid, eyes, coords, lambda hit: False)
    return None if aim is None else Click(coords, face_of(eyes, coords), aim[1])


def is_replaceable(world, state, item_name=None):
    """Whether the block from the item can be placed there, instead of what is there now. By canBeReplaced of Block and
    SnowLayerBlock."""
    if state.is_air:
        return True
    return (state.block_id is not None and world.is_in_tag("block", state.block_id, "replaceable")
            and state.name != item_name and state.properties.get("layers", "1") == "1")


def takes_it_in(state, face, item_name):
    """Whether a block of the same kind gets bigger, instead of a new one beside it."""
    if state.name != item_name:
        return False
    return state.name in MERGING or (state.properties.get("type"), face) in (("bottom", UP), ("top", DOWN))


def click_to_place(world, eyes, cell, item_name):
    """A side of a neighbouring block, or the grass that is there. None when the bot sees nothing that would do."""
    grid = world.grid
    state = grid.get_state(*cell.tuple)
    if not is_replaceable(world, state, item_name):
        return None
    if state.outline:  # it is in the way of all others
        click = click_on(grid, eyes, cell)
        return click and Click(cell, UP, click.point)
    for face, normal in NORMALS.items():
        coords = cell - utils.Vector(*normal)
        neighbour = grid.get_state(*coords.tuple)
        if is_replaceable(world, neighbour, item_name) or takes_it_in(neighbour, face, item_name):
            continue  # it would be placed there and not beside it
        for box in neighbour.outline:
            point = middle_of_side(coords, box, normal)
            way = point - eyes
            if sum(a * b for a, b in zip(way.tuple, normal, strict=True)) >= 0 or way.size > REACH:
                continue
            hit = grid.raycast_to_block(eyes, way, max_distance=1 + INSIDE)
            if hit is not None and hit.coords == coords:
                return Click(coords, face, point)
    return None


def is_from_item(world, state, item_name):
    """Whether it is what the item places. Some have another block on a wall, and seeds or redstone have other names."""
    if item_name in BLOCK_NAMES:
        return state.name in (item_name, wall_name(item_name))
    return not is_replaceable(world, state)


def wall_name(name):
    """torch -> wall_torch, soul_torch -> soul_wall_torch, oak_sign -> oak_wall_sign"""
    *kind, last = name.replace("hanging_sign", "hanging-sign").split("_")
    return "_".join([*kind, "wall", last]).replace("-", "_")


def middle_of_side(coords, box, normal):
    return coords.offset(*((box[i + 3] if n > 0 else box[i]) if n else (box[i] + box[i + 3]) / 2
                           for i, n in enumerate(normal)))


def is_in_cell(aabb, cell):
    return aabb.collides(AABB(*cell.tuple, *cell.offset(1, 1, 1).tuple))


# ---- going there and clicking

async def reach(job, coords, find, keep_out=()):
    """Goes where `find`, which gets the position of the eyes, finds something. Not to the cells to keep out of, neither
    with the head."""
    grid, avoid, useless = job.world.grid, set(), set()
    for _ in range(MAX_ATTEMPTS):
        await stand_still(job)
        here = grid.standing_on(job.body.aabb)
        if here is not None and find(job.body.position_eyelevel) and not any(
                is_in_cell(job.body.aabb, cell) for cell in keep_out):
            return
        useless.add(here)
        cells = set()
        for state in cells_around(grid, coords):
            if state is None:
                await job.pause()
            elif (state.coords not in useless and not {state.coords, state.coords.offset(dy=1)} & set(keep_out)
                  and find(eyes_in(state))):
                cells.add(state.coords)
        if not cells:
            raise Failed(Reason.NO_PATH, f"there is no place from which I could reach {coords}")
        try:
            await travel(job, cells, avoid=avoid)
        except Failed as e:
            if e.reason is Reason.NO_PATH:
                raise Failed(Reason.NO_PATH, f"cannot get to {coords}") from e
            log.msg(e.detail)
            await job.wait(PAUSE)
    raise Failed(Reason.STUCK, f"cannot get to {coords}")


async def click(job, find, is_sneaking=False, on_sent=lambda: None):
    """Done when the server says that it has done it, whatever that was. The changed blocks have come before.

    On_sent is called with the click. Who asks for it knows also when the job ends before the answer."""
    chosen = find(job.body.position_eyelevel)
    if chosen is None:
        raise Failed(Reason.MOVED, "it cannot be reached from here any more")
    job.bot.turn_to_point(job.body, chosen.point)
    job.body.is_sneaking = is_sneaking
    await job.tick()  # the server has to know where the bot looks
    now = find(job.body.position_eyelevel)
    if now is None or (now.coords, now.face) != (chosen.coords, chosen.face):
        raise Failed(Reason.MOVED, "something has changed before the click")
    job.body.is_sneaking = is_sneaking
    job.bot.sequence += 1
    number, protocol = job.bot.sequence, job.world.protocol
    protocol.send("use_item_on", packets.use_item_on(now.coords, now.face, now.point - now.coords, number))
    protocol.send("punch")
    on_sent()
    await job.until(lambda: job.bot.acknowledged >= number, MAX_ANSWER_TICKS, Reason.REFUSED,
                    "the server does not answer")


async def repeat(job, act):
    """Again when the bot or a block has moved in the meantime."""
    for attempt in range(MAX_ATTEMPTS):
        try:
            return await act()
        except Failed as e:
            if e.reason is not Reason.MOVED or attempt == MAX_ATTEMPTS - 1:
                raise
            log.msg(e.detail)
            await job.wait(PAUSE)


# ---- skills

@skill("place", title=lambda world, item_name, coords: f"place {item_name} at {coords}")
async def place(job, item_name, coords):
    """Sneaking, because otherwise it would open a chest or a door that it clicks on."""
    world, grid = job.world, job.world.grid

    def find(eyes):
        return click_to_place(world, eyes, coords, item_name)

    async def act():
        before = grid.get_state(*coords.tuple)
        if not is_replaceable(world, before, item_name):
            raise Failed(Reason.BLOCKED, f"there is {before.name} at {coords}")
        if world.inventory.find_item(item_name) is None:
            raise Failed(Reason.MISSING, f"don't have {item_name} in my inventory")
        await reach(job, coords, find, keep_out=[coords])
        await hold_item(job, item_name)
        await click(job, find, is_sneaking=True)
        if not is_from_item(world, grid.get_state(*coords.tuple), item_name):
            raise Failed(Reason.REFUSED, f"the server did not let me place {item_name} at {coords}")
    await repeat(job, act)
    await job.wait(PAUSE)


def is_harmless(item):
    """A click with it on a block does nothing by itself."""
    return item is None or item.name.endswith(("_pickaxe", "_sword"))


async def free_hand(job, may_hold=is_harmless):
    """A block that does nothing with the click leaves it to the item, which would be placed there or used."""
    inventory = job.world.inventory
    if may_hold(inventory.held_item):
        return
    row = inventory.slots[FIRST_ACTIVE_SLOT:OFFHAND_SLOT]
    slot = next((i for i, item in enumerate(row) if may_hold(item)), None)
    if slot is not None:
        inventory.hold_slot(FIRST_ACTIVE_SLOT + slot)
        return
    if None not in inventory.slots[MAIN_SLOT:FIRST_ACTIVE_SLOT]:
        raise Failed(Reason.REFUSED, "I have no free hand and no room for what I hold")
    inventory.hold_slot(inventory.slots.index(None, MAIN_SLOT))
    await job.until(lambda: may_hold(inventory.held_item), MAX_ANSWER_TICKS, Reason.REFUSED,
                    "the server did not let me free my hand")


@skill("use block", title=lambda world, coords: f"use the block at {coords}")
async def use_block(job, coords):
    find = functools.partial(click_on, job.world.grid, coords=coords)

    async def act():
        await reach(job, coords, find)
        if job.world.grid.get_state(*coords.tuple).name not in WITH_WINDOW:
            await free_hand(job)
        await click(job, find)
    await repeat(job, act)
    await job.wait(PAUSE)


@skill("open", title=lambda world, coords, is_open=True: f"{'open' if is_open else 'close'} the door at {coords}")
async def set_open(job, coords, is_open=True):
    """A door, a gate or a trapdoor. They take the click whatever the bot holds."""
    grid, wanted = job.world.grid, "true" if is_open else "false"
    verb = "open" if is_open else "close"

    def is_done():
        state = grid.get_state(*coords.tuple)
        if "open" not in state.properties or state.name == "barrel":
            raise Failed(Reason.NOT_FOUND, f"there is no door at {coords}, but {state.name}")
        return state.properties["open"] == wanted

    def find(eyes):  # somebody else can have done it, then a click would undo it
        return None if is_done() else click_on(grid, eyes, coords)

    async def act():
        if is_done():
            return
        if grid.get_state(*coords.tuple).name in ONLY_BY_REDSTONE:
            raise Failed(Reason.REFUSED, f"the door at {coords} does not {verb} by hand")
        await reach(job, coords, functools.partial(click_on, grid, coords=coords))
        await click(job, find)
        if not is_done():
            raise Failed(Reason.REFUSED, f"the door at {coords} does not {verb}")
    await repeat(job, act)
    await job.wait(PAUSE)


@skill("break", title=lambda world, coords: f"break the block at {coords}")
async def break_block(job, coords):
    find = functools.partial(click_on, job.world.grid, coords=coords)

    async def act():
        if job.world.grid.get_state(*coords.tuple).is_air:
            raise Failed(Reason.NOT_FOUND, f"there is no block at {coords}")
        await reach(job, coords, find, keep_out=[coords.offset(dy=1)])
        chosen = find(job.body.position_eyelevel)
        if chosen is None:
            raise Failed(Reason.MOVED, "it cannot be reached from here any more")
        await dig(job, coords, chosen.point)
    await repeat(job, act)

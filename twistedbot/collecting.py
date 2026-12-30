"""Getting blocks for the commander: finding trees, cutting them down, picking up what falls and handing it over."""

from dataclasses import dataclass

from . import gamedata, logbot
from .digging import MAX_IN_THE_WAY, aim_at, cells_to_dig_from, dig
from .gridspace import GridSpace
from .inventory import CLICK_ONE, CLICK_STACK
from .jobs import Failed, Reason, skill
from .moving import Slices, travel
from .skills import PAUSE, commander_entity, look_at
from .utils import Vector

log = logbot.getlogger("COLLECTING")

NEAREST_BLOCKS = 4  # to which the bot looks for a path at once
MAX_FAILURES = 5  # in a row
DROPS_DISTANCE = 16
MAX_PICK_UP_TICKS = 60  # they cannot be picked up at once
HAND_OVER_DISTANCE = 4
MAX_ANSWER_TICKS = 100
MAX_TREE = 300  # logs
WAIT_FOR_COMMANDER = 1200

AROUND = [(x, y, z) for x in (-1, 0, 1) for y in (-1, 0, 1) for z in (-1, 0, 1) if x or y or z]


@dataclass(frozen=True)
class Wanted:
    """An item that is also a block, or all with a tag."""

    world: object
    name: str

    @property
    def is_tag(self):
        return self.name == "logs"

    def is_item(self, item):
        if self.is_tag:
            return self.world.is_in_tag("item", item.item_id, self.name)
        return item.name == self.name

    def is_block(self, state):
        if self.is_tag:
            return state.block_id is not None and self.world.is_in_tag("block", state.block_id, self.name)
        return state.name == self.name

    def state_ids(self):
        ids = set()
        for i, block in enumerate(gamedata.BLOCKS):
            if self.world.is_in_tag("block", i, self.name) if self.is_tag else block["name"] == self.name:
                end = gamedata.BLOCKS[i + 1]["first_state"] if i + 1 < len(gamedata.BLOCKS) else gamedata.STATE_COUNT
                ids.update(range(block["first_state"], end))
        return ids

    def held(self):
        return sum(item.count for _, item in self.world.inventory.occupied_slots() if self.is_item(item))


@skill("bring", title=lambda world, what, count: f"bring {count} {what.replace('_', ' ')}", needs_commander=True)
async def bring(job, what, count):
    wanted = Wanted(job.world, what)
    meeting_place = commander_entity(job).position
    await collect(job, wanted, count)
    await hand_over(job, wanted, count, meeting_place)


# ---- trees

async def find_trees(job, wanted):
    """Sets of the logs that are together. Only of trees that have grown: the walls of a house are made of logs too."""
    grid, slices = job.world.grid, Slices(job)
    state_ids, logs = wanted.state_ids(), set()
    for chunk in list(grid.chunks.values()):
        for number, section in enumerate(chunk.sections):
            for i in section.find(state_ids):
                logs.add(Vector(chunk.x * 16 + (i & 15), chunk.min_y + number * 16 + (i >> 8),
                                chunk.z * 16 + (i >> 4 & 15)))
            await slices.pause()
    trees = []
    while logs:
        tree, is_natural = tree_with(grid, logs.pop())
        logs -= tree
        if is_natural and len(tree) <= MAX_TREE:
            trees.append({coords for coords in tree if wanted.is_block(grid.get_state(*coords.tuple))})
        await slices.pause()
    return trees


def is_grown_leaf(state):
    return state.name.endswith("_leaves") and state.properties["persistent"] == "false"


def tree_with(grid, log_block):
    """The logs of any kind joined with this one, and whether they have leaves that nobody has placed."""
    tree, waiting, is_natural = {log_block}, [log_block], False
    while waiting and len(tree) <= MAX_TREE:
        coords = waiting.pop()
        for step in AROUND:
            near = coords.offset(*step)
            state = grid.get_state(*near.tuple)
            if is_grown_leaf(state):
                is_natural = True
            elif near not in tree and state.name.endswith("_log"):
                tree.add(near)
                waiting.append(near)
    return tree, is_natural


# ---- collecting

async def collect(job, wanted, count):
    """Until the bot has so many of them, with those it had before."""
    blocks = Blocks(job, wanted)
    lost = set()  # drops that the bot cannot pick up
    failures = 0
    while (held := wanted.held()) < count:
        drops = [e for e in job.world.entities.near(job.body.position, DROPS_DISTANCE)
                 if e.eid not in lost and "item" in e.data and e.data["item"] and wanted.is_item(e.data["item"])]
        try:
            if held + sum(e.data["item"].count for e in drops) < count and await blocks.dig_next():
                failures = 0
                continue
            if not drops:
                raise Failed(Reason.NOT_FOUND, f"I have {held} and see no more trees with {wanted.name}")
            try:
                await pick_up(job, drops[0])
            except Failed:
                lost.add(drops[0].eid)
                raise
            failures = 0
        except Failed as e:
            failures += 1
            if e.reason is Reason.NOT_FOUND or failures == MAX_FAILURES:
                raise
            log.msg(e.detail)
            await job.wait(PAUSE)


class Blocks:
    """What there is to dig, the nearest first."""

    def __init__(self, job, wanted):
        self.job = job
        self.wanted = wanted
        self.found = set()
        self.unreachable = set()
        self.reachable = set()  # cells, known after a search without a result; another one would take as long
        self.avoid = set()

    def may_break(self, state):
        return self.wanted.is_block(state) or is_grown_leaf(state)

    def remaining(self):
        grid, eyes = self.job.world.grid, self.job.body.position_eyelevel
        self.found = {c for c in self.found - self.unreachable if self.wanted.is_block(grid.get_state(*c.tuple))}
        return sorted(self.found, key=lambda c: (c.offset(0.5, 0.5, 0.5) - eyes).size)

    async def dig_next(self):
        """Returns False when there is nothing more to dig, not even after another look around."""
        while True:
            if not self.remaining():
                self.found = set().union(*await find_trees(self.job, self.wanted))
                self.reachable.clear()
            nearest = self.remaining()
            if not nearest:
                return False
            cells = await self.cells_near(nearest)
            if not cells:
                continue  # all of them were unreachable
            try:
                await travel(self.job, set().union(*cells.values()), avoid=self.avoid,
                             reachable=self.reachable)
            except Failed as e:
                if e.reason is not Reason.NO_PATH:
                    raise
                self.unreachable |= cells.keys()
                continue
            await self.dig_one_of(cells)
            return True

    async def cells_near(self, nearest):
        """From where the bot can dig some of the nearest ones."""
        cells, slices = {}, Slices(self.job)
        for coords in nearest:
            found = set(cells_to_dig_from(self.job.world.grid, coords, self.may_break))
            if self.reachable:
                found &= self.reachable
            if found:
                cells[coords] = found
            else:
                self.unreachable.add(coords)
            if len(cells) == NEAREST_BLOCKS:
                break
            await slices.pause()
        return cells

    async def dig_one_of(self, blocks):
        grid = self.job.world.grid
        for coords in blocks:
            if aim_at(grid, self.job.body.position_eyelevel, coords, self.may_break):
                break
        else:
            raise Failed(Reason.MOVED, "cannot reach the block from here")
        for _ in range(MAX_IN_THE_WAY + 1):
            aim = aim_at(grid, self.job.body.position_eyelevel, coords, self.may_break)
            if aim is None:
                break
            hit, point = aim
            await dig(self.job, hit.coords, point)
            if hit.coords == coords:
                return
        raise Failed(Reason.BLOCKED, f"something is before the block at {coords}")


async def pick_up(job, entity):
    """Goes near enough. Done when the thing is not there any more, whoever has it."""
    def is_gone():
        return job.world.entities.get_entity(entity.eid) is not entity
    for _ in range(3):  # it may be still falling
        cells = cells_to_pick_up_from(job.world.grid, entity.position)
        if cells:
            break
        await job.wait(PAUSE)
        if is_gone():
            return
    else:
        raise Failed(Reason.NO_PATH, f"cannot get to {entity.data['item']}")
    if not any(job.world.grid.standing_on(job.body.aabb) == cell for cell in cells):
        await travel(job, cells)
    await job.until(is_gone, MAX_PICK_UP_TICKS, Reason.REFUSED, f"cannot pick up {entity.data['item']}")


def cells_to_pick_up_from(grid, position):
    """A player gets what is one block from its sides, half a block under the feet or above the head."""
    space, cell, cells = GridSpace(grid), position.grid_shift(), set()
    for dx in (-1, 0, 1):
        for dy in (-2, -1, 0, 1):
            for dz in (-1, 0, 1):
                state = space.get_state_coords(cell.offset(dx, dy, dz))
                side = max(abs(state.center_x - position.x), abs(state.center_z - position.z))
                if state.can_stand and side < 1.2 and -0.4 < position.y - state.platform_y < 2.2:
                    cells.add(state.coords)
    return cells


# ---- handing over

async def hand_over(job, wanted, count, meeting_place):
    """Throws them to the commander. Done when the server has taken them from the inventory."""
    commander = job.world.commander
    if not commander.in_game:
        cell = meeting_place.grid_shift()
        await travel(job, cell, near=meeting_place)
        await job.until(lambda: commander.in_game, WAIT_FOR_COMMANDER, Reason.NOT_FOUND,
                        f"I have {count} {wanted.name} but cannot see {commander.name}")
    for attempt in range(MAX_FAILURES + 1):
        entity = commander_entity(job)
        if entity.position.distance(job.body.position) <= HAND_OVER_DISTANCE:
            break
        if attempt == MAX_FAILURES:
            raise Failed(Reason.NO_PATH, f"I have {count} {wanted.name} but cannot get to {commander.name}")
        coords = job.world.grid.standing_on(entity.aabb)
        try:
            if coords is None:
                raise Failed(Reason.NOT_FOUND, f"{commander.name} is in the air")
            await travel(job, coords, near=entity.position)
        except Failed as e:
            log.msg(e.detail)
            await job.wait(PAUSE)
    await look_at(job, commander_entity(job))
    await throw(job, wanted, count)


async def throw(job, wanted, count):
    inventory = job.world.inventory
    target = wanted.held() - count
    for slot, item in inventory.occupied_slots():
        if not wanted.is_item(item):
            continue
        if item.count <= count:
            clicks, button = 1, CLICK_STACK
            count -= item.count
        else:
            clicks, button = count, CLICK_ONE
            count = 0
        for _ in range(clicks):
            inventory.drop_slot(slot, button)
            await job.tick()
        if count == 0:
            break
    await job.until(lambda: wanted.held() <= target, MAX_ANSWER_TICKS, Reason.REFUSED,
                    "the server did not let me throw it")

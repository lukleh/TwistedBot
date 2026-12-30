"""Getting blocks for the commander: finding trees, cutting them down, picking up what falls and handing it over."""

from dataclasses import dataclass

from . import gamedata, logbot
from .digging import MAX_IN_THE_WAY, aim_at, cells_to_dig_from, dig, distance_to_block
from .gridspace import GridSpace
from .inventory import CLICK_ONE, CLICK_STACK, MAIN_SLOT, OFFHAND_SLOT
from .jobs import Failed, Reason, skill
from .moving import cell_below, place_of, travel
from .skills import PAUSE, commander_entity, look_at
from .utils import Vector

log = logbot.getlogger("COLLECTING")

NEAREST_BLOCKS = 4  # to which the bot looks for a path at once
MAX_FAILURES = 5  # in a row
DROPS_DISTANCE = 16
MAX_PICK_UP_TICKS = 60  # they cannot be picked up at once
HAND_OVER_DISTANCE = 4
MAX_ANSWER_TICKS = 100
MAX_TREE = 1000  # logs that are together
FAR = 8  # the next tree
WAIT_FOR_COMMANDER = 1200

AROUND = [(x, y, z) for x in (-1, 0, 1) for y in (-1, 0, 1) for z in (-1, 0, 1) if x or y or z]
SIDES = [step for step in AROUND if sum(map(abs, step)) == 1]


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

    def has_room(self):
        slots = self.world.inventory.slots[MAIN_SLOT:OFFHAND_SLOT]
        return any(item is None or self.is_item(item) and item.count < item.get("max_stack_size", 64)
                   for item in slots)

    def held(self):
        return sum(item.count for _, item in self.world.inventory.occupied_slots() if self.is_item(item))


@skill("bring", title=lambda world, what, count: f"bring {count} {what.replace('_', ' ')}", needs_commander=True)
async def bring(job, what, count):
    wanted = Wanted(job.world, what)
    count -= job.order.given
    if count <= 0:
        return
    meeting_place = cell_below(job.world.grid, place_of(job.world.grid, commander_entity(job))[0])
    await collect(job, wanted, count)
    await hand_over(job, wanted, count, meeting_place)


# ---- trees

async def find_trees(job, wanted):
    """Sets of the logs that are together. Only of trees that have grown: the walls of a house are made of logs too."""
    grid = job.world.grid
    state_ids, logs = wanted.state_ids(), set()
    for chunk in list(grid.chunks.values()):
        for number, section in enumerate(chunk.sections):
            for i in section.find(state_ids):
                logs.add(Vector(chunk.x * 16 + (i & 15), chunk.min_y + number * 16 + (i >> 8),
                                chunk.z * 16 + (i >> 4 & 15)))
            await job.pause()
    trees = []
    while logs:
        tree, is_natural = await tree_with(job, logs.pop())
        logs -= tree
        if is_natural:
            trees.append({coords for coords in tree if wanted.is_block(grid.get_state(*coords.tuple))})
    return trees


def is_grown_leaf(state):
    return state.name.endswith("_leaves") and state.properties["persistent"] == "false"


async def tree_with(job, log_block):
    """The logs of any kind joined with this one, and whether they are only trees.

    There is no way to be sure. A tree has leaves above it that nobody has placed, and each trunk stands on at most two
    by two blocks. When a house touches a tree, both are left alone.
    """
    grid = job.world.grid
    tree, waiting, has_leaves, on_ground = {log_block}, [log_block], False, set()
    while waiting:
        coords = waiting.pop()
        for step in AROUND:
            near = coords.offset(*step)
            state = grid.get_state(*near.tuple)
            if state.name.endswith("_log"):
                if near not in tree:
                    tree.add(near)
                    waiting.append(near)
            elif step == (0, 1, 0):
                has_leaves = has_leaves or is_grown_leaf(state)
            elif step == (0, -1, 0) and state.collision and not state.name.endswith("_leaves"):
                on_ground.add(coords)
        if len(tree) > MAX_TREE:
            return tree, False
        await job.pause()
    return tree, has_leaves and all(is_trunk(group) for group in groups_of(on_ground))


def groups_of(blocks):
    """Those that touch each other, also with an edge or a corner."""
    blocks = set(blocks)
    while blocks:
        group = waiting = {blocks.pop()}
        while waiting:
            waiting = {b.offset(*step) for b in waiting for step in AROUND} & blocks
            blocks -= waiting
            group = group | waiting
        yield group


def is_trunk(blocks):
    return all(max(sizes) - min(sizes) <= 1 for sizes in ([b.x for b in blocks], [b.z for b in blocks]))


# ---- collecting

async def collect(job, wanted, count):
    """Until the bot has so many of them, with those it had before."""
    blocks = Blocks(job, wanted)
    lost = set()  # drops that the bot cannot pick up
    failures = lost_in_a_row = 0
    while (held := wanted.held()) < count:
        if not wanted.has_room():
            raise Failed(Reason.REFUSED, f"I have {held} and no room for more {wanted.name}")
        drops = [e for e in job.world.entities.near(job.body.position, DROPS_DISTANCE)
                 if e.eid not in lost and "item" in e.data and e.data["item"] and wanted.is_item(e.data["item"])]
        is_enough = held + sum(e.data["item"].count for e in drops) >= count
        try:
            # what lies here would be too far from another tree
            if not is_enough and not (drops and blocks.are_far()) and await blocks.dig_next():
                failures = 0
                continue
            if drops:
                try:
                    await pick_up(job, drops[0])
                except Failed:
                    lost.add(drops[0].eid)
                    lost_in_a_row += 1
                    raise
                failures = lost_in_a_row = 0
                continue
        except Failed as e:
            failures += 1
            if MAX_FAILURES in (failures, lost_in_a_row):
                raise
            log.msg(e.detail)
            await job.wait(PAUSE)
            continue
        if blocks.unreachable:
            raise Failed(Reason.NO_PATH, f"I have {held} and cannot get to the other {wanted.name} that I see")
        raise Failed(Reason.NOT_FOUND, f"I have {held} and see no more trees with {wanted.name}")


class Blocks:
    """What there is to dig, the nearest first."""

    def __init__(self, job, wanted):
        self.job = job
        self.wanted = wanted
        self.trees = set()  # all logs of the trees
        self.unreachable = set()
        self.useless = set()  # pairs of a cell and a block that has turned out not to be reached from there
        self.reachable = set()  # cells, known after a search without a result; another one would take as long
        self.avoid = set()

    def may_break(self, block):
        """What is in the way. Not a log of a house, and nothing that holds lava."""
        return (block.coords in self.trees or is_grown_leaf(block.state)) and not self.holds_lava(block.coords)

    def holds_lava(self, coords):
        return any(self.job.world.grid.get_state(*coords.offset(*side).tuple).is_lava for side in SIDES)

    def remaining(self):
        grid, eyes = self.job.world.grid, self.job.body.position_eyelevel
        self.trees = {c for c in self.trees if self.wanted.is_block(grid.get_state(*c.tuple))}
        return sorted(self.trees - self.unreachable, key=lambda c: (c.offset(0.5, 0.5, 0.5) - eyes).size)

    def are_far(self):
        nearest = self.remaining()
        return not nearest or distance_to_block(self.job.body.position_eyelevel, nearest[0]) > FAR

    async def dig_next(self):
        """Returns False when there is nothing more to dig, not even after another look around."""
        while True:
            if not self.remaining():
                self.trees = set().union(*await find_trees(self.job, self.wanted))
                self.reachable.clear()
            nearest = self.remaining()
            if not nearest:
                return False
            cells = await self.cells_near(nearest)
            if not cells:
                continue  # all of them were unreachable
            try:
                await travel(self.job, set().union(*cells.values()), avoid=self.avoid, reachable=self.reachable)
            except Failed as e:
                if e.reason is not Reason.NO_PATH:
                    raise
                self.unreachable |= cells.keys()
                continue
            await self.dig_one_of(cells)
            return True

    async def cells_near(self, nearest):
        """From where the bot can dig some of the nearest ones."""
        cells = {}
        for coords in nearest:
            found = set()
            if not self.holds_lava(coords):
                for cell in cells_to_dig_from(self.job.world.grid, coords, self.may_break, self.reachable):
                    if cell is None:
                        await self.job.pause()
                    elif (cell, coords) not in self.useless:
                        found.add(cell)
            if found:
                cells[coords] = found
            else:
                self.unreachable.add(coords)
            if len(cells) == NEAREST_BLOCKS:
                break
        return cells

    async def dig_one_of(self, cells):
        """One of the blocks that can be dug from the cell where the bot is, with what is before it."""
        cell = self.job.world.grid.standing_on(self.job.body.aabb)
        blocks = [coords for coords, places in cells.items() if cell in places]
        for coords in blocks:
            if self.aim_at(coords):
                break
            self.useless.add((cell, coords))
        else:
            raise Failed(Reason.MOVED, "cannot reach the block from here")
        for _ in range(MAX_IN_THE_WAY + 1):
            aim = self.aim_at(coords)
            if aim is None:
                break
            hit, point = aim
            await dig(self.job, hit.coords, point)
            if hit.coords == coords:
                return
        self.useless.add((cell, coords))
        raise Failed(Reason.BLOCKED, f"something is before the block at {coords}")

    def aim_at(self, coords):
        """None also when the bot would have to dig what it stands on."""
        grid, body = self.job.world.grid, self.job.body
        aim = aim_at(grid, body.position_eyelevel, coords, self.may_break)
        cell = grid.standing_on(body.aabb)
        return None if aim is None or cell is None or aim[0].coords == cell.offset(dy=-1) else aim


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
    commander, grid = job.world.commander, job.world.grid
    for attempt in range(MAX_FAILURES + 1):
        try:
            if not commander.in_game:
                await travel(job, meeting_place)
                await job.until(lambda: commander.in_game, WAIT_FOR_COMMANDER, Reason.NOT_FOUND,
                                f"I have {count} {wanted.name} but cannot see {commander.name}")
            entity = commander.entity
            position, coords = place_of(grid, entity)
            is_near = position.distance(job.body.position) <= HAND_OVER_DISTANCE
            if is_near and (can_see(grid, job.body.position_eyelevel, entity.position_eyelevel)
                            or grid.standing_on(job.body.aabb) == coords):
                break
            if attempt == MAX_FAILURES:
                raise Failed(Reason.NO_PATH, f"I have {count} {wanted.name} but cannot get to {commander.name}")
            if coords is None:
                raise Failed(Reason.MOVED, f"{commander.name} is in the air")
            await travel(job, coords, near=None if is_near else position)  # near but behind a wall: go all the way
        except Failed as e:
            if attempt == MAX_FAILURES or e.reason is Reason.NOT_FOUND:
                raise
            log.msg(e.detail)
            await job.wait(PAUSE)
    await look_at(job, commander_entity(job))
    await throw(job, wanted, count)


def can_see(grid, eyes, point):
    return grid.raycast_to_block(eyes, point - eyes, max_distance=1) is None


async def throw(job, wanted, count):
    """What was thrown is counted at once. If the connection ends now, the commander gets less rather than more."""
    inventory = job.world.inventory
    before = {}
    for slot, item in inventory.occupied_slots():
        if not wanted.is_item(item):
            continue
        before[slot] = item
        clicks, button, size = (1, CLICK_STACK, item.count) if item.count <= count else (count, CLICK_ONE, 1)
        for _ in range(clicks):
            inventory.drop_slot(slot, button)
            job.order.given += size
            count -= size
            await job.tick()
        if count == 0:
            break

    def is_thrown(slot, item):
        """Not by the sum, the bot may have picked up another one."""
        now = inventory.slots[slot]
        return now is None or now.name != item.name or now.count < item.count
    await job.until(lambda: all(is_thrown(slot, item) for slot, item in before.items()), MAX_ANSWER_TICKS,
                    Reason.REFUSED, "the server did not let me throw it")

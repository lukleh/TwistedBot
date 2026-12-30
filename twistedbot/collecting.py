"""Getting blocks for the commander: finding trees, cutting them down, picking up what falls and handing it over."""

import functools
import math
from collections import Counter, deque
from dataclasses import dataclass

from . import gamedata, logbot
from .digging import MAX_IN_THE_WAY, aim_at, cells_to_dig_from, dig, distance_to_block, stand_still
from .gridspace import GridSpace
from .inventory import CLICK_ONE, MAIN_SLOT, OFFHAND_SLOT
from .jobs import Failed, Reason, skill
from .moving import cell_below, place_of, travel
from .skills import PAUSE, commander_entity
from .utils import Vector, vector_to_yaw_pitch

log = logbot.getlogger("COLLECTING")

NEAREST_BLOCKS = 4  # to which the bot looks for a path at once
MAX_FAILURES = 5  # in a row
DROPS_DISTANCE = 16
MAX_PICK_UP_TICKS = 60  # they cannot be picked up at once
HAND_OVER_DISTANCE = 4
THROWN_AT_ONCE = 8  # before the bot looks again whether the commander is there
MAX_ANSWER_TICKS = 100
MAX_TREE = 1000  # logs that are together
MAX_FROM_LEAVES = 2  # of a log with no other one under it; one of 189 trees of the official server had one farther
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

    def has_room_for(self, name, lying):
        """Whether one more block of the kind can be broken, when the bot still has to pick up those lying."""
        slots = self.world.inventory.slots[MAIN_SLOT:OFFHAND_SLOT]
        room = Counter()  # in the stacks that are not full
        for item in slots:
            if item is not None:
                room[item.name] += item.get("max_stack_size", 64) - item.count
        empty = slots.count(None) - sum(lying[other] > room[other] for other in lying if other != name)
        return room[name] + 64 * max(0, empty) > lying[name]

    def held(self):
        return sum(item.count for _, item in self.world.inventory.occupied_slots() if self.is_item(item))


@skill("bring", title=lambda world, what, count: f"bring {count} {what.replace('_', ' ')}", needs_commander=True,
       patience=WAIT_FOR_COMMANDER)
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

    There is no way to be sure. Each trunk stands on at most two by two blocks and has leaves of its own above it that
    nobody has placed, and no log hangs far from them. When a house touches a tree, both are left alone.
    """
    grid = job.world.grid
    tree, waiting, under_leaves, on_ground = {log_block}, [log_block], set(), set()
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
                if is_grown_leaf(state):
                    under_leaves.add(coords)
            elif step == (0, -1, 0) and state.collision and not state.name.endswith("_leaves"):
                on_ground.add(coords)
        if len(tree) > MAX_TREE:
            return tree, False
        await job.pause()
    trunks = list(groups_of(on_ground))
    if not under_leaves or not all(is_trunk(trunk) for trunk in trunks):
        return tree, False
    for coords in tree - on_ground:
        if is_hanging(tree, coords):
            if not is_near_leaves(grid, coords):
                return tree, False
            await job.pause()
    return tree, have_own_leaves(tree, trunks, under_leaves)


def is_hanging(tree, coords):
    return not any(coords.offset(dx, -1, dz) in tree for dx in (-1, 0, 1) for dz in (-1, 0, 1))


def is_near_leaves(grid, coords):
    around = range(-MAX_FROM_LEAVES, MAX_FROM_LEAVES + 1)
    return any(is_grown_leaf(grid.get_state(*coords.offset(dx, dy, dz).tuple))
               for dy in around for dx in around for dz in around)


def have_own_leaves(tree, trunks, under_leaves):
    """Each log belongs to the nearest trunk along the logs. A post at the end of a beam has no leaves above its
    part."""
    trunk_of = {coords: i for i, trunk in enumerate(trunks) for coords in trunk}
    waiting = deque(trunk_of)
    while waiting:
        coords = waiting.popleft()
        for step in AROUND:
            near = coords.offset(*step)
            if near in tree and near not in trunk_of:
                trunk_of[near] = trunk_of[coords]
                waiting.append(near)
    return {trunk_of[coords] for coords in under_leaves if coords in trunk_of} == set(range(len(trunks)))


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
                 if e.eid not in lost and "item" in e.data and e.data["item"] and wanted.is_item(e.data["item"])
                 and wanted.has_room_for(e.data["item"].name, Counter())]
        blocks.lying = Counter()
        for e in drops:
            blocks.lying[e.data["item"].name] += e.data["item"].count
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
        if blocks.trees - blocks.unreachable:
            raise Failed(Reason.REFUSED, f"I have {held} and no room for the other {wanted.name} that I see")
        if blocks.unreachable:
            raise Failed(Reason.NO_PATH, f"I have {held} and cannot get to the other {wanted.name} that I see")
        raise Failed(Reason.NOT_FOUND, f"I have {held} and see no more trees with {wanted.name}")


class Blocks:
    """What there is to dig, the nearest first."""

    def __init__(self, job, wanted):
        self.job = job
        self.wanted = wanted
        self.trees = set()  # all logs of the trees
        self.lying = Counter()  # what the bot is going to pick up
        self.unreachable = set()
        self.useless = set()  # pairs of a cell and a block that has turned out not to be reached from there
        self.reachable = set()  # cells, known after a search without a result; another one would take as long
        self.avoid = set()

    def may_break(self, block):
        """What is in the way. Not a log of a house, and nothing that holds lava."""
        is_ours = block.coords in self.trees and self.wanted.has_room_for(block.state.name, self.lying)
        return (is_ours or is_grown_leaf(block.state)) and not self.holds_lava(block.coords)

    def holds_lava(self, coords):
        return any(self.job.world.grid.get_state(*coords.offset(*side).tuple).is_lava for side in SIDES)

    def remaining(self):
        grid, eyes = self.job.world.grid, self.job.body.position_eyelevel
        self.trees = {c for c in self.trees if self.wanted.is_block(grid.get_state(*c.tuple))}
        kinds = {c: grid.get_state(*c.tuple).name for c in self.trees - self.unreachable}
        fitting = {kind for kind in set(kinds.values()) if self.wanted.has_room_for(kind, self.lying)}
        return sorted((c for c, kind in kinds.items() if kind in fitting),
                      key=lambda c: (c.offset(0.5, 0.5, 0.5) - eyes).size)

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
        await stand_still(self.job)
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
            await dig(self.job, hit.coords, point, lambda hit=hit: not self.holds_lava(hit.coords))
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
    """Throws them to the commander, a few at once, and goes to them again when they have moved."""
    while count > 0:
        await meet(job, wanted, count, meeting_place)
        aim_throw(job, commander_entity(job).position)
        await job.tick()  # the server has to know where the bot looks
        count -= await throw(job, wanted, count)


async def meet(job, wanted, count, meeting_place):
    """Goes where the bot can throw something to the commander, or waits for them."""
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
                return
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


def can_see(grid, eyes, point):
    return grid.raycast_to_block(eyes, point - eyes, max_distance=1) is None


def aim_throw(job, target):
    """So that it falls at the feet of the commander. When the bot looks at their eyes, it flies over them."""
    way = target - job.body.position
    distance = math.hypot(way.x, way.z)
    if distance > 0:
        job.body.yaw = vector_to_yaw_pitch(*way.tuple)[0]
    height = round(job.body.position_eyelevel.y - 0.3 - target.y, 1)
    job.body.pitch = min(range(-30, 90, 5), key=lambda pitch: abs(thrown_distance(pitch, height) - distance))


@functools.cache
def thrown_distance(pitch, height):
    """How far something thrown gets when it falls from the height. By LivingEntity.createItemStackToDrop and
    ItemEntity.tick, without the random part."""
    speed, rise = 0.3 * math.cos(math.radians(pitch)), 0.1 - 0.3 * math.sin(math.radians(pitch))
    distance = 0
    while height > 0 or rise > 0:
        rise -= 0.04
        height += rise
        distance += speed
        speed, rise = speed * 0.98, rise * 0.98
    return distance + speed * 1.43  # it slides


async def throw(job, wanted, count):
    """Throws some of them from one slot and returns how many, when the server has done it.

    One by one: a whole stack could have grown on the server by what the bot has just picked up. They are counted at
    once. If the connection ends now, the commander gets less rather than more.
    """
    inventory = job.world.inventory
    slot, item = next(((slot, item) for slot, item in inventory.occupied_slots() if wanted.is_item(item)), (None, None))
    if item is None:
        raise Failed(Reason.MISSING, f"{count} {wanted.name} are missing, I do not have them any more")
    count = min(count, item.count, THROWN_AT_ONCE)
    before = inventory.picked_up[item.name]
    job.order.given += count
    for _ in range(count):
        inventory.drop_slot(slot, CLICK_ONE)

    def is_thrown():
        now, picked_up = inventory.slots[slot], inventory.picked_up[item.name] - before
        return now is None or now.name != item.name or now.count <= item.count - count + picked_up
    await job.until(is_thrown, MAX_ANSWER_TICKS, Reason.REFUSED, "the server did not let me throw it")
    return count

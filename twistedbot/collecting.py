"""Getting blocks for the commander: finding trees, cutting them down, picking up what falls and handing it over."""

import functools
import itertools
import math
from collections import Counter
from dataclasses import dataclass

from . import gamedata, logbot
from .attached import holds_something
from .axisbox import AABB
from .digging import MAX_IN_THE_WAY, aim_at, cells_to_dig_from, dig, distance_to_block, eyes_in, stand_still
from .gridspace import GridSpace
from .inventory import MAIN_SLOT, OFFHAND_SLOT
from .jobs import Failed, Reason, skill
from .leaves import is_grown_leaf, remember_tree
from .moving import Area, cell_below, find_path, go_back_along, place_of, travel
from .skills import PAUSE, commander_entity
from .utils import Vector, vector_to_yaw_pitch

log = logbot.getlogger("COLLECTING")

NEAREST_BLOCKS = 4  # to which the bot looks for a path at once
MAX_FAR_SEARCHES = 10  # for paths to what is behind the end of a search that was too long
MAX_FAILURES = 5  # in a row
DROPS_DISTANCE = 16
MAX_PICK_UP_TICKS = 60  # they cannot be picked up at once
MAX_SILENCE = 25  # ticks in which the server says where something that falls is, at the latest
MAX_CHASE_TICKS = 600  # for something that does not stop moving, such as in a stream
MOVED = 0.2  # blocks; what lies in water moves a little all the time
HAND_OVER_DISTANCE = 4
MAX_MISSES = 20  # times in a row that the commander has moved before the bot could throw
AIM_TOLERANCE = 0.1  # blocks that the bot may slide after it has aimed
THROWN_BELOW_EYES = 0.3
LANDS_NEAR = 1.3  # from the middle of the commander, to each side
MAX_FLIGHT_TICKS = 60
# Up to 0.02 to a side and 0.1 up or down, see LivingEntity.createItemStackToDrop. The ends are rare.
PUSHES = [(0, 0, 0), *itertools.product((-0.014, 0.014), (-0.07, 0.07), (-0.014, 0.014))]
SPECIAL = {}  # by the name of an item that is not from a tree: what makes the wanted thing and the class for its source
TOO_NEAR = 2  # the bot would pick up again what it throws
THROWN_AT_ONCE = 8  # before the bot looks again whether the commander is there
MAX_ANSWER_TICKS = 100
MAX_TREE = 1000  # logs that are together
MAX_FROM_LEAVES = {"y": 3, "x": 2, "z": 2}  # by the axis of a log that is not straight above the ground
FAR = 8  # the next tree
WAIT_FOR_COMMANDER = 1200

MAX_MISSING = 8  # logs that were cut and that the bot did not get, unless it got more
STEP_BACK = 4  # blocks that the bot has to come nearer to a place that it does not see, to go on

AROUND = [(x, y, z) for x in (-1, 0, 1) for y in (-1, 0, 1) for z in (-1, 0, 1) if x or y or z]


@dataclass(frozen=True)
class Wanted:
    """An item that is also a block, or all with a tag."""

    world: object
    name: str
    where = "trees"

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

    def kind_of_block(self, state):
        """The item that comes from it, by the name of its stack."""
        return state.name

    def state_ids(self):
        ids = set()
        for i, block in enumerate(gamedata.BLOCKS):
            if self.world.is_in_tag("block", i, self.name) if self.is_tag else block["name"] == self.name:
                end = gamedata.BLOCKS[i + 1]["first_state"] if i + 1 < len(gamedata.BLOCKS) else gamedata.STATE_COUNT
                ids.update(range(block["first_state"], end))
        return ids

    def has_room(self):
        slots = self.world.inventory.slots[MAIN_SLOT:OFFHAND_SLOT]
        return any(item is None or self.is_item(item) and not item.changes
                   and item.count < item.get("max_stack_size", 64) for item in slots)

    def has_room_for(self, name, lying):
        """Whether one more block of the kind can be broken, when the bot still has to pick up those lying.

        Of a new stack only the first one: until the bot has it, a sapling from the tree can take the slot.
        """
        slots = self.world.inventory.slots[MAIN_SLOT:OFFHAND_SLOT]
        room = Counter()  # in the stacks that are not full
        for item in slots:
            if item is not None:
                room[kind_of(item)] += item.get("max_stack_size", 64) - item.count
        empty = slots.count(None) - sum(math.ceil(max(0, lying[other] - room[other]) / 64)
                                        for other in lying if other != name)
        return lying[name] < room[name] + (empty > 0)

    def held(self):
        return sum(item.count for _, item in self.world.inventory.occupied_slots() if self.is_item(item))


@skill("bring", title=lambda world, what, count: f"bring {count} {what.replace('_', ' ')}", needs_commander=True,
       patience=WAIT_FOR_COMMANDER)
async def bring(job, what, count):
    wanted, source = source_of(job.world, what)
    count -= job.order.given
    if count > 0:
        meeting_place = cell_below(job.world.grid, place_of(job.world.grid, commander_entity(job))[0])
        try:
            await collect(job, wanted, count, source, meeting_place)
            await hand_over(job, wanted, count, meeting_place)
        except Failed as e:
            confirmed = job.order.given - job.order.unconfirmed
            thrown = [f"I have thrown {confirmed} {wanted.name}"] if confirmed else []
            raise Failed(e.reason, ", ".join([e.detail, *thrown, *what_may_be_missing(job, wanted),
                                              *what_did_not_arrive(job, wanted)])) from e
    for _ in range(MAX_PICK_UP_TICKS):
        if not job.order.thrown.gone and not job.order.thrown.still_lying(job.world.entities):
            break
        await job.tick()
    if missing := what_may_be_missing(job, wanted) + what_did_not_arrive(job, wanted):
        raise Failed(Reason.REFUSED, ", ".join(missing))


def what_may_be_missing(job, wanted):
    """The server can be unclear about what the bot has thrown, and then clear about where it is."""
    if (missing := min(job.order.unconfirmed, number_not_found(job))) <= 0:
        return []
    return [f"{missing} {wanted.name} may be missing, I am not sure that I have thrown them"]


def number_not_found(job):
    """Of those that the bot has thrown, or may have."""
    thrown = job.order.thrown
    lying = sum(count for _, count in thrown.still_lying(job.world.entities))
    return job.order.given - thrown.delivered() - lying - thrown.taken["bot"]


# ---- trees

async def find_trees(job, wanted):
    """The logs that are together, each with its state. Only of trees that have grown: the walls of a house are made of
    logs too. Without those that have changed since the bot looked at them."""
    grid = job.world.grid
    state_ids, log_ids, logs = wanted.state_ids(), Wanted(job.world, "logs").state_ids(), set()
    for chunk in list(grid.chunks.values()):
        for number, section in enumerate(chunk.sections):
            for i in section.find(state_ids):
                logs.add(Vector(chunk.x * 16 + (i & 15), chunk.min_y + number * 16 + (i >> 8),
                                chunk.z * 16 + (i >> 4 & 15)))
            await job.pause()
    with grid.watching() as trees:
        while logs:
            tree = {}
            trees.append(tree)
            is_natural = await is_tree(job, logs.pop(), log_ids, tree)
            logs -= tree.keys()
            if not is_natural or not wanted.is_block(next(iter(tree.values()))):
                trees.pop()
    return trees


def kind_of(item):
    """What goes to one stack: the name, and with it what makes the item special, such as a name given by a player."""
    return f"{item.name} {item.changes}" if item.changes else item.name


def leaves_of(log_name, count):
    """What a tree with so many logs of the kind grows. The leaves of another tree can hang over a wall."""
    names = [log_name.replace("_log", "_leaves")]
    if log_name == "oak_log":
        names += ["azalea_leaves", "flowering_azalea_leaves"]
    if log_name == "jungle_log" and count == 1:  # a bush
        names.append("oak_leaves")
    return names


async def is_tree(job, log_block, log_ids, tree):
    """Fills the tree with the logs of any kind joined with this one. Returns whether they are a tree that has grown.

    The world can change during the search. A log that does is not in the tree any more, and then the answer is no.
    There is no way to be sure, so the bot rather leaves a tree alone: one that touches another tree or a house, and one
    with long branches. In the forests of the official server most of the wood is left, in the least kind two thirds.
    """
    grid = job.world.grid
    state = grid.get_state(*log_block.tuple)
    if state.id not in log_ids:
        return False
    tree[log_block] = state
    waiting, size = [log_block], 1
    is_whole, leaves_above, on_ground = True, set(), set()
    while waiting:
        coords = waiting.pop()
        for step in AROUND:
            near = coords.offset(*step)
            state = grid.get_state(*near.tuple)
            if state.block_id is None:
                is_whole = False
            elif state.id in log_ids:
                if near not in tree:
                    tree[near] = state
                    size += 1
                    waiting.append(near)
            elif step == (0, 1, 0):
                if is_grown_leaf(state):
                    leaves_above.add(state.name)
            elif step == (0, -1, 0) and state.collision and not state.name.endswith("_leaves"):
                on_ground.add(coords)
        if len(tree) > MAX_TREE:
            return False
        await job.pause()
    if len(tree) != size:
        return False
    seen = dict(tree)
    kinds = {state.name for state in seen.values()}
    if not is_whole or len(kinds) > 1:
        return False
    kind = kinds.pop()
    leaves = leaves_of(kind, size)
    if not is_plain_log(kind) or leaves_above.isdisjoint(leaves):
        return False
    trunks = list(groups_of(on_ground))
    if len(trunks) != 1 or not is_trunk(trunks[0]) or not all(is_upright(seen[coords]) for coords in on_ground):
        return False
    for coords in seen.keys() - columns_on(on_ground, seen):
        if not is_near_leaves(grid, coords, seen[coords], leaves):
            return False
        await job.pause()
    return len(tree) == size


def is_plain_log(name):
    """Wood with bark on all sides and stripped logs are only made by players."""
    return name.endswith("_log") and not name.startswith("stripped_")


def is_upright(log_state):
    """As all logs of a trunk are."""
    return log_state.properties["axis"] == "y"


def columns_on(blocks, tree):
    """The blocks and all upright ones of the tree that are straight above them."""
    columns = set()
    for coords in blocks:
        while coords in tree and is_upright(tree[coords]):
            columns.add(coords)
            coords = coords.offset(dy=1)
    return columns


def is_near_leaves(grid, coords, log_state, leaves):
    """Bent trunks are made of standing logs, beams of lying ones."""
    distance = MAX_FROM_LEAVES[log_state.properties["axis"]]
    around = range(-distance, distance + 1)
    near = (grid.get_state(*coords.offset(dx, dy, dz).tuple) for dy in around for dx in around for dz in around)
    return any(state.name in leaves and is_grown_leaf(state) for state in near)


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

def source_of(world, what):
    return SPECIAL[what](world, what) if what in SPECIAL else (Wanted(world, what), Blocks)


@skill("get", title=lambda world, what, count: f"get {count} {what.replace('_', ' ')}")
async def get(job, what, count):
    wanted, source = source_of(job.world, what)
    await collect(job, wanted, count, source)


async def collect(job, wanted, count, source, meeting_place=None):
    """Until the bot has so many of them, with those it had before."""
    blocks = source(job, wanted)
    with job.world.grid.watching() as watched:
        watched.append(blocks.trees)
        await collect_from(job, wanted, count, blocks, meeting_place)


async def collect_from(job, wanted, count, blocks, meeting_place):
    lost = set()  # drops that the bot cannot pick up
    out_of_reach = set()  # those of them that lie where it cannot get to
    known = {}  # all that it is not to forget when they are far
    has_come = False
    failures = lost_in_a_row = gained = 0
    held = wanted.held()
    while True:
        before = held
        await ask_for_content(job)  # what was picked up comes into the inventory later than it is gone from the ground
        if (held := wanted.held()) >= count:
            return
        gained += max(0, held - before)
        if not wanted.has_room():
            raise Failed(Reason.REFUSED, f"I have {held} and no room for more {wanted.name}")
        near = {e.eid: e for e in job.world.entities.near(job.body.position, DROPS_DISTANCE)}
        there = [e for e in (near | known).values() if job.world.entities.get_entity(e.eid) is e
                 and e.name == "item" and e.data.get("item") and wanted.is_item(e.data["item"])]
        drops = [e for e in there if e.eid not in lost and wanted.has_room_for(kind_of(e.data["item"]), Counter())]
        blocks.lying = Counter()
        for e in drops:
            blocks.lying[kind_of(e.data["item"])] += e.data["item"].count
        missing = blocks.cut - gained - blocks.lying.total()
        left = sum(e.data["item"].count for e in there if e.eid in out_of_reach)
        those = f". {left} {wanted.name} lie where I cannot get to, or not back" if left else ""
        is_too_much = missing > max(MAX_MISSING, gained)  # it would only cut more for nothing
        is_enough = held + blocks.lying.total() >= count
        try:
            # what lies here would be too far from another tree
            if not is_enough and not is_too_much:
                nearest = await blocks.remaining()
                if not (drops and blocks.are_far(nearest)) and await blocks.dig_next(nearest):
                    failures = 0
                    continue
            if drops and not is_too_much:
                try:
                    await blocks.pick_up(drops[0])
                except Failed as e:
                    lost.add(drops[0].eid)
                    known[drops[0].eid] = drops[0]
                    if e.reason is Reason.NO_PATH:  # that says nothing about the others
                        out_of_reach.add(drops[0].eid)
                        log.msg(e.detail)
                        continue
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
        if (left or blocks.unreachable and not is_too_much) and not has_come and await come_down(job, meeting_place):
            has_come = True
            known.update((e.eid, e) for e in there)
            failures = lost_in_a_row = 0
            lost.clear()
            out_of_reach.clear()
            blocks.forget_area()
            continue
        if is_too_much:
            gone = blocks.cut - gained - sum(e.data["item"].count for e in there)
            what = f"{gone} are gone" if gone > 0 else f"I did not get {missing}"
            raise Failed(Reason.REFUSED, f"I have {held}, and of the {blocks.cut} {wanted.name} that I have cut "
                                         f"{what}{those}")
        if why := blocks.why_no_more():
            raise Failed(Reason.MISSING, f"I have {held} and {why}{those}")
        if blocks.has_some_without_room():
            raise Failed(Reason.REFUSED, f"I have {held} and no room for the other {wanted.name} that I see{those}")
        if blocks.unreachable:
            raise Failed(Reason.NO_PATH, f"I have {held} and cannot get to the other {wanted.name} that I see, "
                                         f"or not back{those}")
        raise Failed(Reason.NOT_FOUND, f"I have {held} and see no more {wanted.where} with {wanted.name}{those}")


async def come_down(job, meeting_place):
    """The bot does not go for logs where it cannot get back. When it stands on a ledge above the commander, there is no
    way back from anywhere else, so it goes to them first. Returns whether that was so."""
    if meeting_place is None:
        return False
    start = job.world.grid.standing_on(job.body.aabb)
    if start is None or await find_path(job, start, [meeting_place], both_ways=True) is not None:
        return False
    try:
        await travel(job, meeting_place)
    except Failed as e:
        if e.reason is not Reason.NO_PATH:
            raise
        return False
    return True


class Blocks:
    """What there is to dig, the nearest first."""

    def __init__(self, job, wanted):
        self.job = job
        self.wanted = wanted
        self.cut = 0  # logs
        self.trees = {}  # all logs of the trees that have not changed since the bot has found them
        self.lying = Counter()  # what the bot is going to pick up
        self.unreachable = set()
        self.useless = set()  # pairs of a cell and a block that has turned out not to be reached from there
        self.area = None  # where the bot can get to, known after a search without a result
        self.far_searches = 0
        self.avoid = set()

    def forget_area(self):
        """The bot is somewhere else, from where it can get to other places."""
        self.area = None
        self.far_searches = 0
        self.unreachable.clear()

    def may_break(self, block):
        """A log of a tree when there is room for it, or a leaf in the way. Nothing that holds something."""
        has_room = block.coords in self.trees and self.wanted.has_room_for(
            self.wanted.kind_of_block(block.state), self.lying)
        return (has_room or is_grown_leaf(block.state)) and not self.holds_something(block.coords)

    def holds_something(self, coords):
        return holds_something(self.job.world, coords)

    def is_needed(self, coords):
        """Whether some way would be closed without the block. Asked once, right before the bot digs it."""
        return False

    def may_dig(self, coords):
        """The same, and it is not what the bot stands on. True has to hold in every tick of the digging."""
        grid = self.job.world.grid
        cell = grid.standing_on(self.job.body.aabb)
        return cell is not None and coords != cell.offset(dy=-1) and self.may_break(grid.get_block(*coords.tuple))

    async def remaining(self):
        x, y, z = self.job.body.position_eyelevel.offset(-0.5, -0.5, -0.5).tuple
        distances, fitting = [], {}
        for number, coords in enumerate(list(self.trees)):
            state = self.trees.get(coords)
            if state is not None and coords not in self.unreachable:
                kind = self.wanted.kind_of_block(state)
                if kind not in fitting:
                    fitting[kind] = self.wanted.has_room_for(kind, self.lying)
                if fitting[kind]:
                    distances.append(((coords.x - x) ** 2 + (coords.y - y) ** 2 + (coords.z - z) ** 2, number, coords))
            if number % 100 == 99:
                await self.job.pause()
        distances.sort()
        return [coords for *_, coords in distances]

    def has_some_without_room(self):
        """Asked when there is nothing more to dig."""
        return bool(self.trees.keys() - self.unreachable)

    def are_far(self, nearest):
        return not nearest or distance_to_block(self.job.body.position_eyelevel, nearest[0]) > FAR

    def why_no_more(self):
        """What the bot needs to dig at all, or None."""

    async def pick_up(self, entity):
        await pick_up(self.job, entity)

    async def go_to(self, cells, area):
        await travel(self.job, cells, avoid=self.avoid, area=area, both_ways=True)

    async def look_around(self):
        return await find_trees(self.job, self.wanted)

    async def dig_next(self, nearest):
        """Returns False when there is nothing more to dig, not even after another look around."""
        while True:
            if not nearest:
                for tree in await self.look_around():
                    self.trees.update(tree)
                    remember_tree(self.job.world, tree)
                self.area = None
                nearest = await self.remaining()
            if not nearest:
                return False
            cells = await self.cells_near(nearest)
            if cells:
                area = Area()
                try:
                    await self.go_to(set().union(*cells.values()), area)
                except Failed as e:
                    if e.reason is not Reason.NO_PATH:
                        raise
                    self.area = area if area.cells else None
                    self.unreachable |= cells.keys()
                else:
                    await self.dig_one_of(cells)
                    return True
            nearest = await self.remaining()

    async def cells_near(self, nearest):
        """From where the bot can dig some of the nearest ones. First where it surely gets to."""
        if self.area is None:
            return await self.cells_among(nearest, None)
        cells = await self.cells_among(nearest, self.area.cells)
        if not cells and not self.area.is_whole and self.far_searches < MAX_FAR_SEARCHES:
            self.far_searches += 1
            cells = await self.cells_among(nearest, None)
        if not cells:
            self.unreachable.update(nearest)
        return cells

    async def cells_among(self, nearest, among):
        cells = {}
        for coords in nearest:
            found = set()
            if not self.holds_something(coords):
                for cell in cells_to_dig_from(self.job.world.grid, coords, self.may_break, among):
                    if cell is None:
                        await self.job.pause()
                    elif (cell, coords) not in self.useless and self.may_dig_from(cell, coords):
                        found.add(cell)
            if found:
                cells[coords] = found
            elif among is None:
                self.unreachable.add(coords)
            if len(cells) == NEAREST_BLOCKS:
                break
        return cells

    def may_dig_from(self, cell, coords):
        return True

    async def dig_one_of(self, cells):
        """One of the blocks that can be dug from the cell where the bot is, with what is before it."""
        await stand_still(self.job)
        cell = self.job.world.grid.standing_on(self.job.body.aabb)
        grid = self.job.world.grid
        blocks = [coords for coords, places in cells.items() if cell in places and self.may_dig(coords)]
        for coords in blocks:
            if self.aim_at(coords):
                break
            self.useless.add((cell, coords))
        else:
            raise Failed(Reason.MOVED, "cannot reach the block from here")
        for _ in range(MAX_IN_THE_WAY + 1):
            if not self.may_break(grid.get_block(*coords.tuple)):
                return  # after what was before it
            aim = self.aim_at(coords)
            if aim is None:
                break
            hit, point = aim
            if self.is_needed(hit.coords):
                self.unreachable.add(coords)
                return
            is_ours = hit.coords in self.trees
            await dig(self.job, hit.coords, point, functools.partial(self.may_dig, hit.coords))
            self.cut += is_ours
            if hit.coords == coords:
                return
            if is_ours:
                self.lying[self.wanted.kind_of_block(hit.state)] += 1
        self.useless.add((cell, coords))
        raise Failed(Reason.BLOCKED, f"something is before the block at {coords}")

    def aim_at(self, coords):
        """None also when the bot would have to dig what it stands on."""
        grid, body = self.job.world.grid, self.job.body
        aim = aim_at(grid, body.position_eyelevel, coords, self.may_break)
        cell = grid.standing_on(body.aabb)
        return None if aim is None or cell is None or aim[0].coords == cell.offset(dy=-1) else aim


async def pick_up(job, entity, choose=None):
    """Goes near enough, and again when it turns out that the thing is elsewhere. Done when it is not there any more,
    whoever has it. Choose can leave out some of the cells to go to.

    The server says only about once a second where something flies, so the last known place can be far from it.
    """
    grid, world = job.world.grid, job.world
    ends = world.game_ticks + MAX_CHASE_TICKS
    place, cells, waited, has_path, is_there = entity.position, None, 0, True, False
    while world.entities.get_entity(entity.eid) is entity:
        if entity.position.distance(place) > MOVED:
            place, waited = entity.position, 0
        if (now := cells_to_pick_up_from(grid, entity.position)) != cells:
            cells, has_path, is_there = now, True, False
            goals = cells if choose is None else await choose(cells)
        can_wait_there = goals and has_path
        if world.game_ticks > ends:
            raise Failed(Reason.REFUSED, f"{entity.data['item']} does not stop moving")
        if can_wait_there and not (is_there and grid.standing_on(job.body.aabb) in goals):
            is_there = True  # in the middle of the cell, beside it can be too far
            try:
                await travel(job, goals, both_ways=True)
            except Failed as e:
                if e.reason is not Reason.NO_PATH:
                    raise
                has_path = False
        elif not can_wait_there and waited >= MAX_SILENCE:
            raise Failed(Reason.NO_PATH, f"cannot get to {entity.data['item']}")
        elif waited >= MAX_PICK_UP_TICKS:
            raise Failed(Reason.REFUSED, f"cannot pick up {entity.data['item']}")
        else:
            await job.tick()
            waited += 1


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
    """Throws them to the commander, a few at once, and goes to them again when they have moved. What does not get to
    them is not thrown again."""
    misses = 0
    while count > 0:
        await meet(job, wanted, meeting_place)
        thrown = await throw(job, wanted, count)
        count -= thrown
        misses = 0 if thrown else misses + 1
        if misses == MAX_MISSES:
            raise Failed(Reason.NO_PATH, f"I have {wanted.held()} {wanted.name} but {job.world.commander.name} moves "
                                         "too much")


def what_did_not_arrive(job, wanted):
    """What the commander did not pick up, by what the server says, and where it is."""
    thrown, order = job.order.thrown, job.order
    lying = Counter()
    for position, count in thrown.still_lying(job.world.entities):
        lying[position.grid_shift()] += count
    said = [f"{count} {wanted.name} did not get to you, they lie at {coords}" for coords, count in lying.items()]
    if back := thrown.taken["bot"]:
        said.append(f"I have picked up {back} {wanted.name} again")
    if (gone := number_not_found(job) - order.unconfirmed) > 0:
        said.append(f"{gone} {wanted.name} may not have got to you, I do not know where they are")
    return said


def can_hand_over(job):
    """Whether the commander is where the bot can throw something to them, now."""
    if not job.world.commander.in_game:
        return False
    grid, entity = job.world.grid, job.world.commander.entity
    position, coords = place_of(grid, entity)
    return (position.distance(job.body.position) <= HAND_OVER_DISTANCE
            and (comes_to(grid, job.body.position_eyelevel, entity.position)
                 or grid.standing_on(job.body.aabb) == coords))


async def meet(job, wanted, meeting_place):
    """Goes where the bot can throw something to the commander, or waits for them. They can go away again at once."""
    commander, grid = job.world.commander, job.world.grid
    for attempt in range(MAX_FAILURES + 1):
        try:
            if not commander.in_game:
                await go_back(job, meeting_place)
                await job.until(lambda: commander.in_game, WAIT_FOR_COMMANDER, Reason.NOT_FOUND,
                                f"I have {wanted.held()} {wanted.name} but cannot see {commander.name}")
            entity = commander.entity
            position, coords = place_of(grid, entity)
            is_near = position.distance(job.body.position) <= HAND_OVER_DISTANCE
            if can_hand_over(job):
                if position.distance(job.body.position) < TOO_NEAR:
                    await step_back(job, entity)
                return
            if attempt == MAX_FAILURES:
                raise Failed(Reason.NO_PATH, f"I have {wanted.held()} {wanted.name} but cannot get to {commander.name}")
            if coords is None:
                raise Failed(Reason.MOVED, f"{commander.name} is in the air")
            try:
                await travel(job, coords, near=None if is_near else position)  # near but behind a wall: go all the way
            except Failed as e:
                if e.reason is not Reason.NO_PATH or not await go_back_along(job, coords):
                    raise
        except Failed as e:
            if attempt == MAX_FAILURES or e.reason is Reason.NOT_FOUND:
                raise
            log.msg(e.detail)
            await job.wait(PAUSE)


async def go_back(job, place):
    """As near as it can, also when the place is so far that the server does not send it."""
    failures = 0
    while not job.world.commander.in_game and failures < MAX_FAILURES:
        area = Area()
        try:
            await travel(job, place, area=area)
            return
        except Failed as e:
            log.msg(e.detail)
        nearest = min(area.cells, key=lambda cell: (cell - place).size, default=place)
        if (job.body.position - place).size - (nearest - place).size > STEP_BACK:
            try:
                await travel(job, nearest)
                continue
            except Failed as e:
                log.msg(e.detail)
        failures += 1
        await job.wait(PAUSE)


async def step_back(job, entity):
    """Somewhere near from where the bot can throw. When there is no such place it stays, or comes back.
    It does not stop exactly in the middle, so a place can turn out to be a bad one."""
    grid = job.world.grid
    space, cells = GridSpace(grid), set()
    for coords in itertools.product(range(-3, 4), range(-1, 2), range(-3, 4)):
        await job.pause()
        state = space.get_state_coords(entity.position.grid_shift().offset(*coords))
        if not state.can_stand:
            continue
        distance = Vector(state.center_x, state.platform_y, state.center_z).distance(entity.position)
        if (TOO_NEAR + 0.3 < distance < HAND_OVER_DISTANCE - 0.3
                and comes_to(grid, eyes_in(state), entity.position)):
            cells.add(state.coords)
    commander_at = entity.position.grid_shift()
    try:
        while cells and entity.position.grid_shift() == commander_at:
            await travel(job, cells)
            await stand_still(job)
            here = grid.standing_on(job.body.aabb)
            if here not in cells or comes_to(grid, job.body.position_eyelevel, entity.position):
                return
            cells.remove(here)
            if not cells and (coords := place_of(grid, entity)[1]) is not None:
                await travel(job, coords)
    except Failed as e:
        log.msg(e.detail)


def comes_to(grid, eyes, target):
    """Whether something thrown to them lands where they can pick it up, and not before a step or a wall, in a hole or
    on the other side of an edge. The server gives each one a small push of its own, and all of them have to."""
    way = target - eyes
    distance = math.hypot(way.x, way.z)
    if distance == 0:
        return True
    pitch = throwing_pitch(eyes, target)
    speed = 0.3 * math.cos(math.radians(pitch)) / distance
    rise = 0.1 - 0.3 * math.sin(math.radians(pitch))
    hand = eyes.offset(dy=-THROWN_BELOW_EYES)
    return all(is_at_feet(landing(grid, hand, (way.x * speed + dx, rise + dy, way.z * speed + dz)), target)
               for dx, dy, dz in PUSHES)


def landing(grid, start, velocity):
    """It flies as in thrown_distance, and what it hits stops it on that axis."""
    x, y, z = start.tuple
    velocity = list(velocity)
    for _ in range(MAX_FLIGHT_TICKS):
        velocity[1] -= 0.04
        is_lying = False
        if grid.is_free(drop_box(x, y + velocity[1], z)):
            y += velocity[1]
        else:
            is_lying = velocity[1] < 0
            velocity[1] = 0
        if grid.is_free(drop_box(x + velocity[0], y, z)):
            x += velocity[0]
        else:
            velocity[0] = 0
        if grid.is_free(drop_box(x, y, z + velocity[2])):
            z += velocity[2]
        else:
            velocity[2] = 0
        drag = 0.98 * (0.6 if is_lying else 1)  # it slides
        velocity = [velocity[0] * drag, velocity[1] * 0.98, velocity[2] * drag]
        if is_lying and max(abs(velocity[0]), abs(velocity[2])) < 0.01:
            break
    return Vector(x, y, z)


def is_at_feet(position, player):
    way = position - player
    return max(abs(way.x), abs(way.z)) < LANDS_NEAR and -0.4 < way.y < 1.8


def drop_box(x, y, z):
    return AABB(x - 0.125, y, z - 0.125, x + 0.125, y + 0.25, z + 0.125)


def aim_throw(job, target):
    """So that it falls at the feet of the commander. When the bot looks at their eyes, it flies over them."""
    way = target - job.body.position
    distance = math.hypot(way.x, way.z)
    if distance > 0:
        job.body.yaw = vector_to_yaw_pitch(*way.tuple)[0]
    job.body.pitch = throwing_pitch(job.body.position_eyelevel, target)


def throwing_pitch(eyes, target):
    distance = math.hypot(target.x - eyes.x, target.z - eyes.z)
    height = round(eyes.y - THROWN_BELOW_EYES - target.y, 1)
    return min(range(-30, 90, 5), key=lambda pitch: abs(thrown_distance(pitch, height) - distance))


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


def hand_of(body):
    return body.position_eyelevel.offset(dy=-THROWN_BELOW_EYES)


async def throw(job, wanted, count):
    """Throws some of them from one slot. Returns how many were thrown, or could have been.

    One by one: a whole stack could have grown on the server by what the bot has just picked up. What the server may
    have thrown is never thrown again. So the commander rather gets less than more, and hears how many may be missing.
    Nothing is thrown when anything that matters has changed while the bot turned; the caller tries it again.
    """
    inventory, order = job.world.inventory, job.order
    before = await ask_for_content(job)
    if inventory.cursor_item is not None:  # the first click would throw it
        inventory.put_away_cursor()
        before = await ask_for_content(job)
        if inventory.cursor_item is not None:
            raise Failed(Reason.REFUSED, f"I hold {inventory.cursor_item} and have no room for it")
    if not can_hand_over(job):
        return 0
    target = commander_entity(job).position
    aim_throw(job, target)
    position, look = job.body.position, (job.body.yaw, job.body.pitch)
    await job.tick()  # the server has to know where the bot looks
    if (inventory.cursor_item is not None or not can_hand_over(job)
            or commander_entity(job).position.distance(target) > 1
            or job.body.position.distance(position) > AIM_TOLERANCE or (job.body.yaw, job.body.pitch) != look):
        return 0
    slot, item = next(((slot, item) for slot, item in inventory.occupied_slots() if wanted.is_item(item)), (None, None))
    if item is None:
        raise Failed(Reason.MISSING, f"{count} {wanted.name} are missing, I do not have them any more")
    count = min(count, item.count, THROWN_AT_ONCE)
    order.given += count
    order.unconfirmed += count
    # What somebody gives the bot raises it. What the bot picks up can lower it, before the new slots come.
    before = max(before[item.name], inventory.count_items()[item.name])
    job.world.entities.thrown = order.thrown
    hand = hand_of(job.body)
    order.thrown.hands = lambda: (hand, hand_of(job.body))  # the server can move the bot before it throws
    for _ in range(count):
        inventory.throw_one(slot)
    try:
        after = await ask_for_content(job)
    finally:
        order.thrown.hands = None
    # Less when the server has refused some, or when somebody has given the bot some. It cannot tell which.
    order.unconfirmed -= max(0, min(count, before - after[item.name]))
    return count


async def ask_for_content(job):
    """Waits until the server has done all clicks. Returns how many of each item the bot has, without those that it has
    picked up since the connection was made. So only what it throws changes the number."""
    inventory = job.world.inventory
    inventory.ask_for_content()
    try:
        await job.until(lambda: inventory.answer is not None, MAX_ANSWER_TICKS, Reason.REFUSED,
                        "the server does not answer my clicks")
    except Failed:
        inventory.unanswered = 0
        raise
    return inventory.answer

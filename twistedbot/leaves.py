"""Getting out of a tree. While the bot cuts one it climbs on the leaves and into them, and then there may be no way for
it any more. It cuts one through the leaves, but not through those that a player has placed, or that hold something.

The leaves go away when the trunk is cut. Then it can stand on the rest of the trunk, too high to jump down, and cuts
that below itself.

When it lives alone it also digs itself out of a pit, through earth and stone as they are in nature."""

import heapq
import itertools

from . import logbot, utils
from .attached import SIDES, holds_something
from .digging import aim_at, dig, stand_still
from .gridspace import MAX_FALL, GridSpace
from .jobs import Failed, Reason, is_alone, need
from .moving import MAX_POCKET, Step, walk_step

log = logbot.getlogger("LEAVES")

MAX_CELLS = 2000  # through which it looks for a way
COST_OF_CUTTING = 3  # steps, for each block
COST_INSIDE = 0.1  # of a step where it can walk now, so that it looks from all places in a long tunnel
MAX_CUTS = 40
MAX_FALL_TICKS = 40
MAX_REMEMBERED = 20000  # logs, that is hundreds of trees
EARTH = {"dirt", "grass_block", "coarse_dirt", "podzol", "rooted_dirt", "mud", "clay", "moss_block", "snow_block",
         "stone", "granite", "diorite", "andesite", "tuff", "calcite", "dripstone_block", "sandstone", "red_sandstone",
         "deepslate", "mycelium", "packed_ice", "blue_ice", "smooth_basalt", "terracotta",
         *(f"{colour}_terracotta" for colour in ("white", "orange", "yellow", "red", "brown", "light_gray")),
         "netherrack", "basalt", "blackstone", "crimson_nylium", "warped_nylium", "soul_soil", "end_stone",
         }  # sand and gravel would fall on the bot, and ice turns into water
FALLS = "sand", "gravel", "_powder", "anvil"  # how the names end


def is_grown_leaf(state):
    return state.name.endswith("_leaves") and state.properties["persistent"] == "false"


def remember_tree(world, logs):
    """Of {coords: state}. Later, without its leaves, nobody can see that the logs were a tree."""
    known = world.bot.tree_logs.setdefault(world.dimension.name, {})
    if len(known) > MAX_REMEMBERED:
        known.clear()
    known.update(logs)


def is_tree_log(world, coords):
    state = world.bot.tree_logs.get(world.dimension.name, {}).get(coords)
    return state is not None and state is world.grid.get_state(*coords.tuple)


def can_cut(world, coords):
    is_of_tree = is_leaf(world.grid, coords) or is_tree_log(world, coords)
    return (is_of_tree or is_alone(world) and is_earth(world.grid, coords)) and not holds_something(world, coords)


def is_earth(grid, coords):
    """As it is in nature, and nothing comes in or falls down when it is gone."""
    if grid.get_state(*coords.tuple).name not in EARTH:
        return False
    beside = [grid.get_state(*coords.offset(*side).tuple) for side in SIDES]
    above = grid.get_state(*coords.offset(dy=1).tuple)
    return not above.name.endswith(FALLS) and all(s.block_id is not None and not s.fluid_amount for s in beside)


def what_is(grid, coords):
    if is_leaf(grid, coords):
        return "leaves"
    return "ground" if is_earth(grid, coords) else "tree"


@need
def caught(world):
    """After a search that has not found a way from here."""
    here = world.grid.standing_on(world.bot.bot_object.aabb)
    return cut_a_way_out if here is not None and here == world.bot.no_way_from else None


async def cut_a_way_out(job):
    grid = job.world.grid
    start, job.bot.no_way_from = job.bot.no_way_from, None
    pocket = await cells_from(job, start)
    if len(pocket) >= MAX_POCKET:
        return
    way = await way_out(job, start, pocket)
    if way is None:
        raise Failed(Reason.NO_PATH, "I cannot get out of here")
    through = {what_is(grid, coords) for _, blocks in way for coords in blocks}
    log.msg(f"cut a way through the {' and '.join(sorted(through))} from {start} to {way[-1][0]}")
    for cell, leaves in way:
        for coords in leaves:
            if can_cut(job.world, coords):
                await cut(job, coords)
        await go(job, cell)


async def cells_from(job, start):
    """All that the bot can get to, but not more than the greatest pocket."""
    space, found, left = GridSpace(job.world.grid, start), {start}, [start]
    while left and len(found) < MAX_POCKET:
        for state in space.neighbours_of(left.pop()):
            if state.coords not in found:
                found.add(state.coords)
                left.append(state.coords)
        await job.pause()
    return found


async def way_out(job, start, pocket):
    """Steps with the leaves to cut before each. The way ends where the bot can go on without cutting."""
    small, order = set(pocket), itertools.count()
    costs, came_from, heap, closed = {start: 0}, {start: None}, [(0, next(order), start)], set()
    while heap and len(closed) < MAX_CELLS:
        cost, _, current = heapq.heappop(heap)
        if current in closed:
            continue
        closed.add(current)
        if current not in small:
            cells = await cells_from(job, current)
            if len(cells) >= MAX_POCKET:
                return steps_to(came_from, current)
            small |= cells
        for cell, leaves in steps_from(job.world, current):
            total = cost + (COST_INSIDE if cell in small and not leaves else 1 + COST_OF_CUTTING * len(leaves))
            if total < costs.get(cell, total + 1):
                costs[cell], came_from[cell] = total, (current, leaves)
                heapq.heappush(heap, (total, next(order), cell))
        await job.pause()
    return None


def steps_to(came_from, cell):
    steps = []
    while came_from[cell] is not None:
        before, leaves = came_from[cell]
        steps.append((cell, leaves))
        cell = before
    return steps[::-1]


def steps_from(world, cell):
    """To the four sides, also up a block, and down through the leaf or the log under the bot."""
    grid = world.grid
    for dx, dz in utils.cross:
        for dy in 1, 0:
            beside = cell.offset(dx, dy, dz)
            way = [beside.offset(dy=1), beside]
            if dy:
                way.append(cell.offset(dy=2))  # to jump
            if all(can_pass(world, coords) for coords in way):
                leaves = [coords for coords in way if grid.get_state(*coords.tuple).collision]
                yield from fall(world, beside, leaves, 0 if dy else MAX_FALL)
    below = cell.offset(dy=-1)
    if can_cut(world, below):
        yield from fall(world, below, [below], MAX_FALL - 1)


def fall(world, cell, leaves, most):
    """Where the bot lands when it comes to the cell and has cut the leaves. Other leaves hold it. A fence is too high
    to jump on it."""
    for depth in range(most + 1):
        landing = cell.offset(dy=-depth)
        if not can_pass(world, landing):
            return
        floor = world.grid.get_state(*landing.offset(dy=-1).tuple)
        if floor.collision:
            if not floor.is_harmful and max(box[4] for box in floor.collision) <= 1:
                yield landing, leaves
            return


def is_leaf(grid, coords):
    return is_grown_leaf(grid.get_state(*coords.tuple))


def can_pass(world, coords):
    state = world.grid.get_state(*coords.tuple)
    if state.collision:
        return can_cut(world, coords)
    return not (state.is_harmful or state.fluid_amount)


async def cut(job, coords):
    """With what is before it."""
    def may_cut(block):
        return can_cut(job.world, block.coords)
    for _ in range(MAX_CUTS):
        await stand_still(job)
        if not job.world.grid.get_state(*coords.tuple).collision:
            return
        aim = aim_at(job.world.grid, job.body.position_eyelevel, coords, may_cut)
        if aim is None:
            raise Failed(Reason.BLOCKED, f"I cannot cut the block at {coords}")
        hit, point = aim
        try:
            await dig(job, hit.coords, point)
        except Failed as e:
            if e.reason is not Reason.MOVED:
                raise
            log.msg(e.detail)  # leaves also go away on their own
            await job.tick()
            continue
        if hit.coords == coords:
            return


async def go(job, cell):
    grid = job.world.grid
    start = grid.standing_on(job.body.aabb)
    if start is not None and start != cell:
        await walk_step(job, Step(job.world, start, cell))
    await job.until(lambda: grid.standing_on(job.body.aabb), MAX_FALL_TICKS, Reason.MOVED, "in the air")

"""Stone, ore and earth: digging what the bot sees, and stairs down when there is nothing.

One rule is for every block that the bot takes away: it is in the ground by nature, and so is everything that touches
it; nothing flows or falls when it is gone; no way leads only over it; and the tool gets what it drops.
Another one is for every place where the bot goes: there is a way back from it, by the same rules as every other way.
So the stairs go one block down with each step.
"""

import functools
import itertools
import math
from collections import deque

from . import blocks, config, logbot
from .attached import SIDES
from .collecting import SPECIAL, Blocks, Wanted, is_plain_log, pick_up
from .digging import aim_at, dig, stand_still, tool_rules
from .grid import Grid
from .gridspace import MAX_FALL, GridSpace
from .jobs import Failed, Reason, is_alone
from .leaves import is_grown_leaf
from .moving import find_path, travel
from .pathfinding import AStar
from .places import go_far
from .utils import Vector

log = logbot.getlogger("MINING")

# What drops it without the enchantment that keeps the block, by the loot tables of the official game.
SOURCES = {
    "cobblestone": ("stone",), "cobbled_deepslate": ("deepslate",), "dirt": ("dirt", "grass_block"),
    "coal": ("coal_ore", "deepslate_coal_ore"), "raw_iron": ("iron_ore", "deepslate_iron_ore"),
    "raw_copper": ("copper_ore", "deepslate_copper_ore"), "raw_gold": ("gold_ore", "deepslate_gold_ore"),
    "diamond": ("diamond_ore", "deepslate_diamond_ore"), "emerald": ("emerald_ore", "deepslate_emerald_ore"),
    "redstone": ("redstone_ore", "deepslate_redstone_ore"), "lapis_lazuli": ("lapis_ore", "deepslate_lapis_ore"),
    "sand": ("sand",), "red_sand": ("red_sand",), "gravel": ("gravel",), "clay_ball": ("clay",),
    "granite": ("granite",), "diorite": ("diorite",), "andesite": ("andesite",), "tuff": ("tuff",),
}
FALLING = {"sand", "red_sand", "suspicious_sand", "gravel", "suspicious_gravel"}
IN_THE_GROUND = {name for names in SOURCES.values() for name in names} | {
    "coarse_dirt", "rooted_dirt", "podzol", "mycelium", "mud", "sandstone", "red_sandstone", "calcite", "snow_block",
    "terracotta", "white_terracotta", "orange_terracotta", "yellow_terracotta", "brown_terracotta", "red_terracotta",
    "light_gray_terracotta", "dripstone_block", "smooth_basalt", "moss_block"}
SNOW = "snow"  # a layer, it does not matter that it drops nothing without a shovel
# What the bot does not dig, but where nobody has built anything.
NATURE = FALLING | IN_THE_GROUND | {
    SNOW, "bedrock", "obsidian", "magma_block", "ice", "packed_ice", "blue_ice", "powder_snow", "glow_lichen",
    "pointed_dripstone", "amethyst_block", "budding_amethyst", "amethyst_cluster", "large_amethyst_bud",
    "medium_amethyst_bud", "small_amethyst_bud", "sculk", "sculk_vein", "brown_mushroom", "red_mushroom",
    "moss_carpet", "azalea", "flowering_azalea", "hanging_roots", "big_dripleaf", "big_dripleaf_stem",
    "small_dripleaf", "spore_blossom", "cave_vines", "cave_vines_plant", "sugar_cane", "cactus", "infested_stone",
    "infested_deepslate"}
NATURE_TAGS = "flowers", "replaceable"
DIRECTIONS = (1, 0), (0, 1), (-1, 0), (0, -1)
NEAR = 6  # blocks, in which the bot looks for what is everywhere
MAX_STEPS = 60
MIN_ABOVE_GROUND = 6  # above the lowest block of the world, there is bedrock below
MAX_WAY_BACK = 3000  # cells of the search for it
WAY_TO_MINE = 128  # blocks
MAX_PLACES = 3  # to which there is a way, but none back
MAX_DETOUR = 300  # cells of the search for a way around a block
AROUND = [(x, z) for x in (-1, 0, 1) for z in (-1, 0, 1) if x or z]


class Mined(Wanted):
    """An item that comes from blocks with another name."""

    is_tag = False
    where = "blocks"  # that the bot sees

    @property
    def sources(self):
        return SOURCES[self.name]

    @property
    def is_ore(self):
        return self.sources[0].endswith("_ore")

    def is_block(self, state):
        return state.name in self.sources

    def kind_of_block(self, state):
        return self.name if self.is_block(state) else state.name

    def state_ids(self):
        return set().union(*(Wanted(self.world, name).state_ids() for name in self.sources))


def has_tool_for(world, state):
    """Whether the block would drop something."""
    items = [None, *(item for _, item in world.inventory.occupied_slots())]
    return any(tool_rules(world, state, item)[1] for item in items)


class Dug(Grid):
    """The same blocks without some of them."""

    def __init__(self, grid, gone):
        super().__init__()
        self.chunks = grid.chunks
        self.gone = set(gone)

    def get_state(self, x, y, z):
        return blocks.AIR if Vector(x, y, z) in self.gone else super().get_state(x, y, z)


class Ground(Blocks):
    """What there is to dig in the ground."""

    def __init__(self, job, wanted):
        super().__init__(job, wanted)
        self.way_back = job.world.dimension.way_back
        self.steps = 0
        self.has_gone_to_mine = False
        self.direction = DIRECTIONS[0]
        self.failed = set()  # steps that did not work
        self.has_looked_everywhere = False

    # ---- what it takes away

    def is_nature(self, state):
        """Stripped logs, bark on all sides and leaves that do not wither are only made by players."""
        if state.name.endswith("_leaves"):
            return is_grown_leaf(state)
        return state.block_id is not None and (
            not state.collision and not state.outline or state.name in NATURE or is_plain_log(state.name)
            or any(self.job.world.is_in_tag("block", state.block_id, tag) for tag in NATURE_TAGS))

    def is_safe(self, coords):
        """Whether nothing flows or falls when the block is gone. It can also hold water itself."""
        grid = self.job.world.grid
        states = [grid.get_state(*coords.offset(*side).tuple) for side in ((0, 0, 0), *SIDES)]
        return (all(state.block_id is not None and state.fluid_amount == 0 for state in states)
                and grid.get_state(*coords.offset(dy=1).tuple).name not in FALLING)

    def holds_something(self, coords):
        """Also when somebody has built beside it, or when the bot needs it to come back."""
        grid = self.job.world.grid
        return (coords in self.way_back or super().holds_something(coords) or not self.is_safe(coords)
                or not all(self.is_nature(grid.get_state(*coords.offset(*side).tuple)) for side in SIDES))

    def is_needed(self, coords):
        return closes_a_way(self.job.world.grid, [coords])

    def may_dig(self, coords):
        state = self.job.world.grid.get_state(*coords.tuple)
        return super().may_dig(coords) and (self.gets(state) or not self.wanted.is_block(state))

    def may_clear(self, coords):
        """The same for a block that is only in the way of the stairs."""
        state = self.job.world.grid.get_state(*coords.tuple)
        is_plant = not state.collision and self.job.world.is_in_tag("block", state.block_id, "replaceable")
        return (not self.holds_something(coords)
                and (is_plant or state.name == SNOW or state.name in IN_THE_GROUND and self.gets(state)))

    def gets(self, state):
        """Whether the block drops something with one of the tools that the bot has now."""
        return has_tool_for(self.job.world, state)

    def may_dig_from(self, cell, coords):
        """Not what is lower than the feet, the bot would get into a hole. One block is not too much for ore."""
        return coords.y >= cell.y - self.wanted.is_ore

    async def look_around(self):
        """What the bot could see from somewhere. Ore everywhere, the first time; stone is everywhere."""
        grid, found = self.job.world.grid, {}
        if self.wanted.is_ore and not self.has_looked_everywhere:
            self.has_looked_everywhere = True
            places = await self.everywhere()
        else:
            x, y, z = self.job.body.position.grid_shift().tuple
            near = range(-NEAR, NEAR + 1)
            places = [Vector(x + dx, y + dy, z + dz) for dx, dy, dz in itertools.product(near, near, near)]
        with grid.watching() as watched:
            watched.append(found)
            for number, coords in enumerate(places):
                if number % 200 == 199:
                    await self.job.pause()
                state = grid.get_state(*coords.tuple)
                if (self.wanted.is_block(state) and coords not in self.way_back and self.is_open(coords)
                        and self.gets(state)):
                    found[coords] = state
        return [found]

    def is_open(self, coords):
        return any(not self.job.world.grid.get_state(*coords.offset(*side).tuple).is_full for side in SIDES)

    async def everywhere(self):
        ids, places = self.wanted.state_ids(), []
        for chunk in list(self.job.world.grid.chunks.values()):
            for number, section in enumerate(chunk.sections):
                places += [Vector(chunk.x * 16 + (i & 15), chunk.min_y + number * 16 + (i >> 8),
                                  chunk.z * 16 + (i >> 4 & 15)) for i in section.find(ids)]
                await self.job.pause()
        return places

    async def dig_next(self, nearest):
        if self.why_no_more():
            return False
        return await super().dig_next(nearest) or await self.dig_step()

    def why_no_more(self):
        states = [blocks.state(min(Wanted(self.job.world, name).state_ids())) for name in self.wanted.sources]
        return None if any(map(self.gets, states)) else f"no tool that gets {self.wanted.name}"

    # ---- where it goes

    async def with_way_back(self, cells, area=None):
        """Some of the cells, from where the bot can come back to where it is now."""
        start, cells = self.job.world.grid.standing_on(self.job.body.aabb), set(cells)
        if start is None:
            raise Failed(Reason.MOVED, "in the air")
        for _ in range(MAX_PLACES):
            path = await find_path(self.job, start, cells, self.avoid, area) if cells else None
            if path is None:
                break
            way = await self.find_way_back(path[-1], start)
            if way.path:
                self.keep(path + way.path)
                return {path[-1]}
            cells -= way.closed | {path[-1]}  # from where it could have got to, there is no way back either
        return set()

    def keep(self, cells):
        """What the bot stands on in them. A low block, such as mud, is in the cell itself."""
        self.way_back.update(cells, (cell.offset(dy=-1) for cell in cells))

    async def find_way_back(self, start, goal):
        way = AStar(self.job.world.grid, start, [goal])
        for _ in way:
            if len(way.closed) >= MAX_WAY_BACK:
                break
            await self.job.pause()
        return way

    async def go_to(self, cells, area):
        goals = await self.with_way_back(cells, area)
        if not goals:
            raise Failed(Reason.NO_PATH, "no path, or no way back")
        await super().go_to(goals, area)

    async def pick_up(self, entity):
        await pick_up(self.job, entity, choose=self.with_way_back)

    # ---- stairs

    async def dig_step(self):
        """One step down. Returns False when there is no good place for it, or it is deep enough."""
        grid = self.job.world.grid
        await stand_still(self.job)
        cell = grid.standing_on(self.job.body.aabb)
        if cell is None:
            raise Failed(Reason.MOVED, "in the air")
        if await self.goes_to_mine(cell):
            return True
        first = DIRECTIONS.index(self.direction)
        for way in DIRECTIONS[first:] + DIRECTIONS[:first]:
            if (self.steps < MAX_STEPS and (cell, way) not in self.failed and self.is_good_step(cell, way)
                    and not closes_a_way(grid, cells_of_step(self.end_of_step(cell, way)))):
                break
        else:
            return self.steps < MAX_STEPS and await self.leaves_dead_end(cell)
        self.direction = way
        to = self.end_of_step(cell, way)
        try:
            for coords in cells_of_step(to):
                await self.clear(coords, functools.partial(self.is_good_step, cell, way))
            self.keep([cell, to])
            await travel(self.job, to)
        except Failed:
            self.failed.add((cell, way))
            raise
        self.steps += 1
        self.job.bot.places.dug_stairs(self.job.world, cell, to)
        self.unreachable = {coords for coords in self.unreachable if coords.distance(to) > 2 * NEAR}
        return True

    async def goes_to_mine(self, cell):
        """When it lives on its own it does not dig new stairs, but goes to the end of those that it has. Once in an
        order."""
        if self.steps or self.has_gone_to_mine or not is_alone(self.job.world):
            return False
        self.has_gone_to_mine = True
        world, places = self.job.world, self.job.bot.places
        mine = places.mine_near(world, WAY_TO_MINE)
        if mine is None or mine.distance(cell) <= NEAR:
            return False
        try:
            await go_far(self.job, mine)
        except Failed as e:
            log.msg(f"I do not get to my mine at {mine}: {e.detail}")
            if e.reason is Reason.NO_PATH:
                places.forget_mine(world, mine)
            return False
        self.forget_area()
        return True

    async def leaves_dead_end(self, cell):
        """It cannot dig on from here. So it does not come back, and goes to another of its mines when it has one."""
        world, places = self.job.world, self.job.bot.places
        is_forgotten = False
        while (mine := places.mine_near(world, NEAR)) is not None:
            log.msg(f"my mine at {mine} is a dead end")
            places.forget_mine(world, mine)
            is_forgotten = True
        if not is_forgotten:
            return False
        self.steps, self.has_gone_to_mine = 0, False
        return await self.goes_to_mine(cell)

    def end_of_step(self, cell, way):
        """The lowest cell from which the bot can jump up again. One block down, but not from mud and such."""
        platform_y = GridSpace(self.job.world.grid).get_state_coords(cell).platform_y
        return Vector(cell.x + way[0], math.ceil(platform_y - config.MAX_JUMP_HEIGHT), cell.z + way[1])

    def is_good_step(self, cell, way):
        """The floor, what has to be dug for it, and the way there and back when that is gone."""
        grid, to = self.job.world.grid, self.end_of_step(cell, way)
        floor = to.offset(dy=-1)
        state, min_y = grid.get_state(*floor.tuple), self.job.world.dimension.min_y
        if not state.is_full or state.name in FALLING or state.is_harmful or floor.y < min_y + MIN_ABOVE_GROUND:
            return False
        for coords in cells_of_step(to):
            state = grid.get_state(*coords.tuple)
            if not self.is_safe(coords) or state.is_harmful:
                return False
            if (state.collision or state.outline) and not self.may_clear(coords):
                return False
        space = GridSpace(Dug(grid, cells_of_step(to)))
        here, there = space.get_state_coords(cell), space.get_state_coords(to)
        return space.can_go(here, there) and space.can_go(there, here)

    async def clear(self, coords, is_good):
        grid = self.job.world.grid
        state = grid.get_state(*coords.tuple)
        if not state.collision and not state.outline:
            return
        aim = aim_at(grid, self.job.body.position_eyelevel, coords, lambda block: False)
        if aim is None:
            raise Failed(Reason.BLOCKED, f"I do not see {state.name} at {coords}")
        is_wanted = self.wanted.is_block(state)
        await dig(self.job, coords, aim[1], is_good)
        self.cut += is_wanted


def closes_a_way(grid, gone):
    """Whether somebody can get from one place to another over these blocks, and not any more when they are gone. It
    asks only about the cells beside them, whoever has made the way and whether the bot has ever gone there."""
    before, after = GridSpace(grid), GridSpace(Dug(grid, gone))
    for cell in {coords.offset(dy=dy) for coords in gone for dy in (0, 1)}:  # low blocks are in the cell itself
        middle = before.get_state_coords(cell)
        now = after.get_state_coords(cell)
        if not middle.is_reachable or now.is_reachable and now.platform_y == middle.platform_y:
            continue
        beside = [before.get_state_coords(cell.offset(dx, dy, dz)) for dx, dz in (*AROUND, (0, 0))
                  for dy in range(-MAX_FALL, MAX_FALL + 1) if dx or dy or dz]
        ends = {state.coords for state in beside if before.can_go(middle, state)}
        good = set()  # from where all ends can be reached
        for start in [state.coords for state in beside if state.is_reachable and before.can_go(state, middle)]:
            if not reaches(after, start, ends - {start}, good):
                return True
            good.add(start)
    return False


def reaches(space, start, ends, good):
    """Whether there is a way to all ends, soon found: they are near."""
    seen, waiting, missing = {start}, deque([start]), set(ends)
    while waiting and missing and len(seen) < MAX_DETOUR:
        coords = waiting.popleft()
        if coords in good:
            return True
        missing.discard(coords)
        for state in space.neighbours_of(coords):
            if state.coords not in seen:
                seen.add(state.coords)
                missing.discard(state.coords)
                waiting.append(state.coords)
    return not missing


def cells_of_step(to):
    """From the top, also the room to jump up again."""
    return [to.offset(dy=dy) for dy in (2, 1, 0)]


SPECIAL.update({name: lambda world, what: (Mined(world, what), Ground) for name in SOURCES})

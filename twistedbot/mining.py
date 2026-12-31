"""Stone, ore and earth: digging what the bot sees, and stairs down when there is nothing.

One rule is for every block that the bot takes away: it is in the ground by nature, and so is everything that touches
it; nothing flows or falls when it is gone; the bot has not walked on it; and the tool gets what it drops. Another one
is for every place where the bot goes: there is a way back from it. So the stairs go one block down with each step.
"""

import functools
import itertools

from . import blocks, logbot
from .attached import SIDES
from .collecting import SPECIAL, Blocks, Wanted, collect, pick_up
from .digging import aim_at, dig, stand_still, tool_rules
from .jobs import Failed, Reason, skill
from .moving import find_path, travel
from .pathfinding import AStar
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
NATURE_TAGS = "logs", "leaves", "flowers", "replaceable"
DIRECTIONS = (1, 0), (0, 1), (-1, 0), (0, -1)
NEAR = 6  # blocks, in which the bot looks for what is everywhere
MAX_STEPS = 60
MIN_ABOVE_GROUND = 6  # above the lowest block of the world, there is bedrock below
MAX_WAY_BACK = 3000  # cells of the search for it
MAX_PLACES = 3  # to which there is a way, but none back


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


class Ground(Blocks):
    """What there is to dig in the ground."""

    def __init__(self, job, wanted):
        super().__init__(job, wanted)
        self.floors = set()  # under the cells where the bot has walked, it goes back over them
        self.steps = 0
        self.direction = DIRECTIONS[0]
        self.failed = set()  # steps that did not work
        self.has_looked_everywhere = False

    # ---- what it takes away

    def is_nature(self, state):
        return state.block_id is not None and (
            not state.collision and not state.outline or state.name in NATURE
            or any(self.job.world.is_in_tag("block", state.block_id, tag) for tag in NATURE_TAGS))

    def is_safe(self, coords):
        """Whether nothing flows or falls when the block is gone."""
        grid = self.job.world.grid
        around = [grid.get_state(*coords.offset(*side).tuple) for side in SIDES]
        return (all(state.block_id is not None and state.fluid_amount == 0 for state in around)
                and grid.get_state(*coords.offset(dy=1).tuple).name not in FALLING)

    def holds_something(self, coords):
        """Also when somebody has built beside it."""
        grid = self.job.world.grid
        return (super().holds_something(coords) or not self.is_safe(coords)
                or not all(self.is_nature(grid.get_state(*coords.offset(*side).tuple)) for side in SIDES))

    def may_break(self, block):
        return block.coords not in self.floors and super().may_break(block)

    def may_dig(self, coords):
        state = self.job.world.grid.get_state(*coords.tuple)
        return super().may_dig(coords) and (self.gets(state) or not self.wanted.is_block(state))

    def may_clear(self, coords):
        """The same for a block that is only in the way of the stairs."""
        state = self.job.world.grid.get_state(*coords.tuple)
        is_plant = not state.collision and self.job.world.is_in_tag("block", state.block_id, "replaceable")
        return (coords not in self.floors and not self.holds_something(coords)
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
                if (self.wanted.is_block(state) and coords not in self.floors and self.is_open(coords)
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
            if await self.is_way(path[-1], start):
                self.floors |= {cell.offset(dy=-1) for cell in path}
                return {path[-1]}
            cells.discard(path[-1])
        return set()

    async def is_way(self, start, goal):
        way = AStar(self.job.world.grid, start, [goal])
        for _ in way:
            if len(way.closed) >= MAX_WAY_BACK:
                break
            await self.job.pause()
        return way.path is not None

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
        first = DIRECTIONS.index(self.direction)
        for way in DIRECTIONS[first:] + DIRECTIONS[:first]:
            if self.steps < MAX_STEPS and (cell, way) not in self.failed and self.is_good_step(cell, way):
                break
        else:
            return False
        self.direction = way
        to = cell.offset(way[0], -1, way[1])
        try:
            for coords in cells_of_step(cell, way):
                await self.clear(coords, functools.partial(self.is_good_step, cell, way))
            self.floors |= {cell.offset(dy=-1), to.offset(dy=-1)}
            await travel(self.job, to)
        except Failed:
            self.failed.add((cell, way))
            raise
        self.steps += 1
        self.unreachable = {coords for coords in self.unreachable if coords.distance(to) > 2 * NEAR}
        return True

    def is_good_step(self, cell, way):
        """The two cells before the bot and the one under them."""
        grid = self.job.world.grid
        floor = cell.offset(way[0], -2, way[1])
        state, min_y = grid.get_state(*floor.tuple), self.job.world.dimension.min_y
        if not state.is_full or state.name in FALLING or state.is_harmful or floor.y < min_y + MIN_ABOVE_GROUND:
            return False
        for coords in cells_of_step(cell, way):
            state = grid.get_state(*coords.tuple)
            if not self.is_safe(coords) or state.fluid_amount or state.is_harmful:
                return False
            if (state.collision or state.outline) and not self.may_clear(coords):
                return False
        return True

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


def cells_of_step(cell, way):
    return [cell.offset(way[0], dy, way[1]) for dy in (1, 0, -1)]


SPECIAL.update({name: lambda world, what: (Mined(world, what), Ground) for name in SOURCES})


@skill("get", title=lambda world, what, count: f"get {count} {what.replace('_', ' ')}")
async def get(job, what, count):
    """Until the bot has so many of them, with those it had before."""
    await collect(job, *wanted_for(job.world, what, count))


def wanted_for(world, what, count):
    if what in SPECIAL:
        wanted, blocks_class = SPECIAL[what](world, what)
        return wanted, count, blocks_class
    return Wanted(world, what), count, Blocks

"""The house of the bot. It stays where it is, with a door, light, a bed, a crafting table and a furnace, and the bot
comes back to it to sleep and to make things.

It is built as the hut is, from the inside, and only when it is closed the bot makes the hole for the door.
"""

import functools
from dataclasses import dataclass

from . import logbot
from .gridspace import GridSpace
from .jobs import SKILLS, Failed, Reason, skill
from .places import go_far
from .shelter import MAX_WAY, PLANKS, build, is_place_for_hut, open_hut, openings, stand_in
from .sleeping import BEDS, is_evening
from .using import break_block, place

log = logbot.getlogger("HOME")

TABLE, FURNACE, TORCH = "crafting_table", "furnace", "torch"
DOORS = [f"{name.removesuffix('_planks')}_door" for name in PLANKS]
MATERIAL = [*PLANKS, "cobblestone", "cobbled_deepslate"]
BLOCKS = 41  # 28 in the walls, 12 in the roof and one that holds the roof
TORCHES = 3
WIDE, LONG = 3, 4  # cells inside
MAX_PLACES = 300  # cells that it looks at
MAX_SITES = 3
MAX_ATTEMPTS = 4  # when a danger comes
SIDES = (1, 0), (-1, 0), (0, 1), (0, -1)
BUILD = "build my home"
TICKS_FOR_A_BLOCK = 7  # on the way, which is not straight
MAX_TICKS_HOME = 3000  # farther away it lives as if it had none


@dataclass(frozen=True)
class Home:
    """A cell in it is so many to the right of the entrance and so many into the house, as seen from the door."""

    dimension: str
    entrance: object  # the cell behind the door
    inwards: tuple  # x and z

    def at(self, right, far, dy=0):
        x, z = self.inwards
        return self.entrance.offset(x * far - z * right, dy, z * far + x * right)

    @functools.cached_property
    def cells(self):
        """In such an order that each is beside one before it, as the roof needs it."""
        return [self.at(right, far) for far in range(LONG) for right in (0, -1, 1)]

    @property
    def door(self):
        return self.at(0, -1)

    @property
    def bed(self):
        """Its foot. The bot stands before it when it places it, so the head comes to the wall."""
        return self.at(-1, 2)

    @property
    def table(self):
        return self.at(1, 3)

    @property
    def furnace(self):
        return self.at(1, 2)

    @property
    def chest(self):
        """Beside the furnace. It comes later, so it does not belong to what makes the home whole."""
        return self.at(1, 1)

    @property
    def lights(self):
        return [self.at(1, 0), self.at(-1, -2), self.at(1, -2)]

    def is_whole(self, world):
        """As far as the bot sees it."""
        grid = world.grid
        if not all(grid.is_loaded(cell.x, cell.z) for cell in self.cells):
            return True
        there = {cell: grid.get_state(*cell.tuple).name for cell in (self.door, self.bed, self.table, self.furnace)}
        return (there[self.door] in DOORS and there[self.bed] in BEDS and there[self.table] == TABLE
                and there[self.furnace] == FURNACE and set(openings(grid, *self.cells)) <= {
                    self.door, self.door.offset(dy=1)})

    def ticks_away(self, world):
        return self.entrance.distance(world.bot.bot_object.position) * TICKS_FOR_A_BLOCK


def home_of(world):
    """When it is not too far."""
    home = world.bot.places.home
    is_there = home is not None and home.dimension == world.dimension.name and home.ticks_away(world) <= MAX_TICKS_HOME
    return home if is_there and home.is_whole(world) else None


async def go_home(job, home):
    await go_far(job, home.entrance)
    if job.world.grid.standing_on(job.body.aabb) not in home.cells:
        await stand_in(job, home.entrance)
    await close(job, home)


async def close(job, home):
    if job.world.grid.get_state(*home.door.tuple).properties.get("open") == "true":
        await SKILLS["open"].run(job, home.door, is_open=False)


# ---- building it

@skill(BUILD, title=lambda world: BUILD)
async def build_home(job):
    """Where it has stood before, when only something is missing there."""
    old, reason = job.bot.places.home, None
    is_here = old is not None and old.dimension == job.world.dimension.name and old.entrance.distance(
        job.body.position) <= MAX_WAY
    for site in [old] if is_here else (await sites(job))[:MAX_SITES]:
        try:
            await build_at(job, site)
            named = job.bot.places.named.get("home")
            if named is None or old is not None and named == (old.dimension, old.entrance):  # not by a player
                job.bot.places.remember(job.world, "home", site.entrance)
            if site != old:
                job.bot.places.chest = None
            job.bot.places.home = site
            log.msg(f"my home is at {site.entrance}")
            return
        except Failed as e:
            log.msg(f"no home at {site.entrance}: {e.detail}")
            reason = e
            await open_hut(job)
            if e.reason is Reason.MISSING:
                break
    raise reason or Failed(Reason.NOT_FOUND, "there is no level ground for my home")


async def sites(job):
    """Those that need the fewest blocks first."""
    grid, start = job.world.grid, job.world.grid.standing_on(job.body.aabb)
    if start is None:
        raise Failed(Reason.MOVED, "in the air")
    space, seen, waiting, found = GridSpace(grid, start), {start}, [start], []
    for cell in waiting:
        for inwards in SIDES:
            site = Home(job.world.dimension.name, cell, inwards)
            if space.get_state_coords(site.at(0, -2)).can_stand and is_place_for_hut(job.world, *site.cells):
                found.append((len(openings(grid, *site.cells)) + cell.distance(start), len(found), site))
        for state in space.neighbours_of(cell):
            if state.coords not in seen and len(seen) < MAX_PLACES and state.coords.distance(start) <= MAX_WAY:
                seen.add(state.coords)
                waiting.append(state.coords)
        await job.pause()
    return [site for _, _, site in sorted(found)]


async def build_at(job, site):
    """When something has driven it away, it goes on with what is there."""
    for attempt in range(MAX_ATTEMPTS):
        await job.look_after_itself()
        interruptions = job.interruptions
        try:
            if not is_door(job.world, site):
                await build(job, site.cells, MATERIAL)
            await furnish(job, site)
            break
        except Failed as e:
            if job.interruptions == interruptions or attempt == MAX_ATTEMPTS - 1:
                raise
            log.msg(f"on with my home after a danger: {e.detail}")
            await job.tick()
    if job.bot.hut is not None:
        job.bot.hut.forget(job.world)  # it stays
    for coords in site.lights[1:]:
        await put(job, coords, [TORCH], is_needed=False)


def is_door(world, site):
    return world.grid.get_state(*site.door.tuple).name in DOORS


async def furnish(job, site):
    await stand_in(job, site.at(0, 1))
    await put(job, site.table, [TABLE])
    await put(job, site.furnace, [FURNACE])
    await put(job, site.lights[0], [TORCH], is_needed=False)
    if not is_there(job.world, site.bed, BEDS):
        await stand_in(job, site.at(-1, 1))
        await put(job, site.bed, BEDS)
    if not is_door(job.world, site):
        await stand_in(job, site.entrance)
        for dy in (1, 0):
            if job.world.grid.get_state(*site.door.offset(dy=dy).tuple).collision:
                await break_block(job, site.door.offset(dy=dy))
        await put(job, site.door, DOORS)


def is_there(world, coords, names):
    name = world.grid.get_state(*coords.tuple).name
    return name in names or TORCH in names and name == "wall_torch"


async def put(job, coords, names, is_needed=True):
    """One of these, unless there is one."""
    if is_there(job.world, coords, names):
        return
    name = next((item.name for _, item in job.world.inventory.occupied_slots() if item.name in names), None)
    try:
        if name is None:
            raise Failed(Reason.MISSING, f"I have no {names[0].replace('_', ' ')} for my home")
        await place(job, name, coords)
    except Failed as e:
        if is_needed:
            raise
        log.msg(e.detail)


def is_too_late(world):
    """It takes about a minute and a half."""
    clock = world.day_clock
    return clock.ticks is None or is_evening(clock) or clock.ticks % 24000 > 9500


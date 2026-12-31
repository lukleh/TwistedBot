"""Hunting animals for meat, leather, feathers and wool.

A herd is for the bot what trees are when it needs logs, see collecting. It leaves the animals that somebody keeps:
those with a name, on a lead, in a boat or a minecart, and those that cannot get far, because there is a fence around.
"""

from weakref import WeakKeyDictionary

from . import gamedata, logbot
from .collecting import SPECIAL, Blocks, Wanted, pick_up
from .danger import Mob, cell_of, sees, strike, take_steps
from .gridspace import GridSpace
from .moving import can_come_back, path_there_and_back, search
from .pathfinding import AStar

log = logbot.getlogger("HUNTING")

LARGEST = Mob(0, height=2.5, width=1.4)  # for those whose size the bot does not know
COW = Mob(0, health=10, height=1.4, width=0.9)
ANIMALS = {
    "cow": COW, "mooshroom": COW, "pig": Mob(0, health=10, height=0.9, width=0.9),
    "sheep": Mob(0, health=8, height=1.3, width=0.9), "chicken": Mob(0, health=4, height=0.7, width=0.4),
    "rabbit": Mob(0, health=3, height=0.6, width=0.49),
}
SOURCES = {  # by the loot tables of the official game
    "beef": ("cow", "mooshroom"), "leather": ("cow", "mooshroom"), "porkchop": ("pig",), "mutton": ("sheep",),
    "chicken": ("chicken",), "feather": ("chicken",), "rabbit": ("rabbit",), "rabbit_hide": ("rabbit",),
    "rabbit_foot": ("rabbit",),  # one of ten
}
MEAT = "meat"  # any of it
KINDS_OF_MEAT = "beef", "porkchop", "mutton", "chicken", "rabbit"
COLOURS = ("white", "orange", "magenta", "light_blue", "yellow", "lime", "pink", "gray", "light_gray", "cyan", "purple",
           "blue", "brown", "green", "red", "black")  # in the order of their numbers
COLOUR, SHEARED = 15, 16  # bits of the wool
SEEN_FROM = 64  # blocks
NEAR = 8  # what lies around is picked up before the bot goes to an animal that is farther
PEN = 200  # cells; who cannot get to so many is kept by somebody
MAX_HUNT = 900  # ticks for one animal
MAX_CELLS = 3000  # of a search for the way to one, which are enough for a detour of its own length
UNREACHABLE_TICKS = 2400  # until it tries again; the animal walks around
MAX_WAIT = 100  # ticks until it has landed
# A blow with a sword also hits who is so near to the animal, to the sides and up, and to the bot. By
# Player.doSweepAttack it is 1, 0.25 and 3 blocks. The rest is for those who walk before the server gets the blow.
SWEEP = 1.5, 0.75
SWEEP_REACH = 4
ALIVE = {name for name, fields in zip(gamedata.ENTITIES, gamedata.ENTITY_FIELDS, strict=True)
         if "health" in fields}


unreachable = WeakKeyDictionary()  # animal: until which tick the bot does not try to get to it


class Caught(Wanted):
    """What an animal drops."""

    is_tag = False
    where = "animals"

    def is_item(self, item):
        return item.name in KINDS_OF_MEAT if self.name == MEAT else item.name == self.name

    def items_from(self, animal):
        """The names of what it drops and the bot wants."""
        if self.name.endswith("_wool"):
            wool = animal.data.get("wool", 0)
            is_right = animal.name == "sheep" and not wool & SHEARED and self.name == f"{COLOURS[wool & COLOUR]}_wool"
            return [self.name] if is_right else []
        kinds = KINDS_OF_MEAT if self.name == MEAT else (self.name,)
        return [kind for kind in kinds if animal.name in SOURCES[kind]]


class Herd(Blocks):
    """The animals that the bot sees, the nearest first."""

    async def remaining(self):
        now = self.job.world.game_ticks
        self.unreachable |= {animal for animal in self.wild_ones() if unreachable.get(animal, 0) > now}
        return [animal for animal in self.wild_ones() if self.may_hunt(animal) and animal not in self.unreachable]

    def wild_ones(self):
        return [animal for animal in self.job.world.entities.near(self.job.body.position, SEEN_FROM)
                if animal.name in ANIMALS and is_wild(animal) and self.wanted.items_from(animal)]

    def may_hunt(self, animal):
        """The rule for the choice and for every blow. What it drops has to have room beside what lies there."""
        return is_wild(animal) and any(self.wanted.has_room_for(name, self.lying)
                                       for name in self.wanted.items_from(animal))

    def has_some_without_room(self):
        return any(not self.may_hunt(animal) for animal in self.wild_ones())

    def are_far(self, nearest):
        return not nearest or nearest[0].position.distance(self.job.body.position) > NEAR

    async def dig_next(self, nearest):
        """Kills one."""
        await self.job.look_after_itself()
        for animal in nearest:
            if not await self.is_penned(animal) and await self.hunt(animal, ANIMALS[animal.name]):
                return True
            log.msg(f"cannot get to the {animal.name} at {animal.position.grid_shift()}")
            self.unreachable.add(animal)
            unreachable[animal] = self.job.world.game_ticks + UNREACHABLE_TICKS
        return False

    async def is_penned(self, animal):
        grid = self.job.world.grid
        for _ in range(MAX_WAIT):  # it can jump
            if (start := cell_of(grid, animal, ANIMALS[animal.name])) is not None:
                break
            await self.job.tick()
        else:
            return True
        space, seen, waiting = GridSpace(grid, start), {start}, [start]
        while waiting and len(seen) < PEN:
            for state in space.neighbours_of(waiting.pop()):
                if state.coords not in seen:
                    seen.add(state.coords)
                    waiting.append(state.coords)
            await self.job.pause()
        return len(seen) < PEN

    async def hunt(self, animal, mob):
        """Returns whether it is dead, or gone in another way."""
        world, ends = self.job.world, self.job.world.game_ticks + MAX_HUNT

        def may_hit():
            return self.may_hunt(animal) and may_hold(world.inventory.held_item)

        def may_hold(item):
            return has_no_sweep(item) or not is_anybody_beside(world, animal, mob)

        while world.entities.get_entity(animal.eid) is animal and animal.data.get("health", 1) > 0:
            if world.game_ticks > ends or not self.may_hunt(animal):
                return False
            if (sees(world.grid, self.job.body.position_eyelevel, animal, mob)
                    and await strike(self.job, animal, mob, may_hit, may_hold)):
                await self.job.tick()
            elif not await self.go_nearer(animal, mob):
                return False
        return True

    async def go_nearer(self, animal, mob):
        """Half of the way, because the animal does not stay there. Not down to where there is no way back from."""
        job = self.job
        start, goal = job.world.grid.standing_on(job.body.aabb), cell_of(job.world.grid, animal, mob)
        if start is None or goal is None or start == goal:
            await job.tick()
            return True
        path = (await search(job, AStar(job.world.grid, start, [goal]), MAX_CELLS)).path
        if path is None:
            return False
        path = path[:max(4, len(path) // 2)]
        if not await can_come_back(job, path):
            return False
        await take_steps(job, path)
        await job.tick()
        return True


    async def pick_up(self, entity):
        """Not from where the bot could not come back either."""
        async def choose(cells):
            path = await path_there_and_back(self.job, cells)
            return path[-1:] if path else ()

        await pick_up(self.job, entity, choose)


def has_no_sweep(item):
    return item is None or not item.name.endswith("_sword")


def is_anybody_beside(world, animal, mob):
    """Whether a blow with a sword could hit somebody else too. Anybody counts: an animal without a name can be behind
    a fence."""
    body, (sideways, up) = world.bot.bot_object, SWEEP
    for other in world.entities.near(animal.position, 8):
        if other is animal or other.eid == world.bot.eid or other.name not in ALIVE:
            continue
        way = other.position - animal.position
        kind = ANIMALS.get(other.name, LARGEST)
        near = (mob.width + kind.width) / 2 + sideways
        if (max(abs(way.x), abs(way.z)) < near and -kind.height - up < way.y < mob.height + up
                and other.position.distance(body.position) < SWEEP_REACH):
            return True
    return False


def is_wild(animal):
    return not (animal.data.get("baby") or animal.data.get("custom_name") or animal.is_on_lead
                or animal.vehicle is not None)


SPECIAL.update({name: lambda world, what: (Caught(world, what), Herd)
                for name in (MEAT, *SOURCES, *(f"{colour}_wool" for colour in COLOURS))})

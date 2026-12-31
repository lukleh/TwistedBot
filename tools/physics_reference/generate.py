"""Random arenas for the referee. The same seed gives the same arenas."""

import math
import random
from dataclasses import replace

from arena import Arena

from twistedbot import blocks, gamedata

TICKS = 60
FLOOR = 100
RADIUS = 6
HALF_WIDTH = 0.30000001192092896  # of the player, a float in the official code

# Where the middle of the arena is: negative coordinates, a border of chunks, and where doubles are less exact
ORIGINS = [(0, 0), (-8, -8), (1_000_003, -3_000_005)]

STONE = next(b["first_state"] for b in gamedata.BLOCKS if b["name"] == "stone")

# Name of the arena -> beginnings and ends of the names of its blocks; the others that it has are stone
FAMILIES = {
    "ice": ("ice", "packed_ice", "blue_ice"),
    "sticky ground": ("soul_sand", "mud", "honey_block"),
    "bouncy ground": ("slime_block", "white_bed", "straw_bed", "shelf_mushroom"),
    "honey": ("honey_block",),
    "scaffolding": ("scaffolding",),
    "climbing": ("ladder", "vine", "twisting_vines", "cave_vines", "oak_trapdoor"),
    "water": ("water",),
    "steps": ("oak_slab", "oak_stairs", "snow", "white_carpet", "farmland", "chest", "lantern", "stone"),
    "fences": ("oak_fence", "oak_fence_gate", "cobblestone_wall", "glass_pane", "oak_door"),
}

# These have a side that is or is not solid, or let water flow over them, against what their shape says
SIDES_OF_WATER = ("ice", "packed_ice", "soul_sand", "mud", "honey_block", "snow", "oak_stairs", "oak_leaves",
                  "chorus_flower", "oak_fence_gate", "white_carpet", "stone_pressure_plate", "white_banner",
                  "potted_fern")

# The rest of those that let water flow over them, or do not, against what their shape says
EDGES_OF_WATER = ("azalea", "big_dripleaf", "candle", "chorus_plant", "cocoa", "comparator", "repeater",
                  "copper_golem_statue", "skeleton_skull", "end_rod", "flower_pot", "heavy_core", "ice_crystal",
                  "ladder", "lily_pad", "pitcher_crop", "scaffolding", "sea_pickle", "shelf_mushroom",
                  "cobblestone_wall", "dead_tube_coral", "dead_tube_coral_fan", "sculk_vein", "oak_sign")

# Shown, but not counted: the bot avoids them, except for the last one. The arm of a piston reaches out of its own
# block, and there only fences and walls are looked for. It is inside the piston, where hardly anybody gets.
UNCOUNTED = ("cobweb", "powder_snow", "sweet_berry_bush", "bubble_column", "lava", "cactus", "magma_block",
             "piston_head")
SPECIAL = ("piston_head", "moving_piston")  # the second one exists only while a piston moves


def _by_name():
    out = {}
    for i in range(gamedata.STATE_COUNT):
        out.setdefault(blocks.state(i).name, []).append(i)
    return out


def kinds_of_states():
    """One state for each distinct combination of the shape and of everything that changes the movement.

    Blocks with rules of their own differ by the name as well. Those that the bot avoids are left out.
    """
    with_rules = {"scaffolding", "honey_block", "slime_block", "shelf_mushroom", "ladder"}
    kinds = {}
    for i in range(gamedata.STATE_COUNT):
        s = blocks.state(i)
        if s.is_harmful or s.is_air or s.name in SPECIAL:
            continue
        rule = s.name if s.name in with_rules else s.name.endswith("_bed") and s.name.startswith("straw")
        key = (tuple(s.collision), s.is_water, s.fluid_height, s.is_falling_fluid, s.is_climbable, s.friction,
               s.speed_factor, s.jump_factor, rule, s.name.endswith("_bed"),
               s.properties.get("open") if s.name.endswith("trapdoor") else None)
        if s.name == "scaffolding":
            key += s.properties["bottom"], s.properties["distance"] == "0"
        kinds.setdefault(key, i)
    plain = (tuple(), False, 0, False, False, 0.6, 1, 1, False, False, None)
    kinds.pop(plain, None)  # flowers and such are air for the player
    return list(kinds.values())


class Generator:
    def __init__(self, seed):
        self.random = random.Random(seed)
        self.states = _by_name()
        self.kinds = kinds_of_states()
        self.harmless = [i for i in range(gamedata.STATE_COUNT)
                         if not (s := blocks.state(i)).is_harmful and s.name not in SPECIAL]

    def arenas(self, count, rounds):
        """`rounds` arenas for each kind of a state, and `count` for each of the other sorts of arenas."""
        for state in self.kinds * rounds:
            yield self.arena("shapes", [state])
        for _ in range(count):
            yield from self.sorts()
        yield from self.exact()

    def few(self, rounds, together=6):
        """To choose the saved cases from: arenas with several kinds of blocks, and a few of each other sort."""
        for _ in range(rounds):
            kinds = self.random.sample(self.kinds, len(self.kinds))
            for i in range(0, len(kinds), together):
                yield self.arena("shapes", kinds[i:i + together])
        yield from self.sorts()
        yield from self.exact()
        for _ in range(8):
            yield from self.rare_rules()

    def sorts(self):
        """One arena of each sort, and one of them once more with other attributes."""
        arenas = [*self.usual_sorts(), *self.rare_rules()]
        yield from arenas
        yield replace(self.random.choice(arenas), kind="other attributes", attributes=self.attributes())

    def usual_sorts(self):
        yield self.arena("mixed", self.random.sample(self.harmless, 6))
        yield self.arena("stone", [STONE])
        for name, blocks_of in FAMILIES.items():
            yield self.arena(name, [self.pick(n) for n in blocks_of for _ in range(2)])
        dry = [state for state in self.harmless if not blocks.state(state).is_water]
        yield self.arena("sprinting", self.random.sample(dry, 6), keys=self.keys(jumps=0, sneaks=0, sprints=0.7))
        yield self.arena("knockback", self.random.sample(self.kinds, 4), velocities=self.velocities())
        yield self.arena("far away", self.random.sample(self.kinds, 4), origin=ORIGINS[2])

    def rare_rules(self):
        """Arenas in which the rules matter that hardly ever do."""
        yield self.ladders()
        yield self.streams()
        yield self.corners()
        yield self.corners(low=True)
        yield self.edges()
        yield self.borders()
        yield self.pillars()
        ground = [self.pick(name) for name in ("water", "water", "soul_sand", "honey_block", "ice", "slime_block")]
        yield self.arena("attributes", self.random.sample(self.kinds, 2) + ground, attributes=self.attributes())

    def uncounted(self, count):
        for name in UNCOUNTED:
            for _ in range(count):
                yield self.arena(name, [self.pick(name)])

    def left_out(self):
        """Names of the blocks that are in no arena at all, neither counted nor not."""
        used = {blocks.state(i).name for i in self.harmless} | set(UNCOUNTED)
        return sorted(name for name, states in self.states.items()
                      if name not in used and not blocks.state(states[0]).is_air)

    def pick(self, name):
        return self.random.choice(self.states[name])

    def pick_dry(self, name):
        """Without water in the same block, which would hide what the block itself does."""
        return self.random.choice([s for s in self.states[name] if not blocks.state(s).is_water])

    # ---- parts of an arena

    def floor(self, ground=(), share=0.3):
        """Stone, with some of the other blocks in it."""
        cells = {(x, FLOOR, z): self.random.choice(ground) if ground and self.random.random() < share else STONE
                 for x in range(-RADIUS, RADIUS + 1) for z in range(-RADIUS, RADIUS + 1)}
        cells[0, FLOOR, 0] = STONE  # nobody can get into a fence, and to begin inside one is not the same
        return cells

    def direction(self):
        """Any, one of the axes, or an exact diagonal, where x and z are hit together."""
        r = self.random.random()
        if r < 0.1:
            return 0.0, 0.0
        if r < 0.6:
            angle = self.random.random() * 2 * math.pi
            return math.cos(angle), math.sin(angle)
        if r < 0.85:
            return self.random.choice([(1.0, 0.0), (-1.0, 0.0), (0.0, 1.0), (0.0, -1.0)])
        x, z = self.random.choice((-1, 1)), self.random.choice((-1, 1))
        return x * math.sqrt(0.5), z * math.sqrt(0.5)

    def keys(self, jumps=0.4, sneaks=0.15, sprints=0.0):
        keys = []
        while len(keys) < TICKS:
            key = (*self.direction(), *(self.random.random() < share for share in (jumps, sneaks, sprints)))
            keys += [key] * self.random.randrange(3, 20)
        return keys[:TICKS]

    def attributes(self):
        """Without another size and without a step height of zero, which only commands set. There the physics is not
        always the same as the official code; a few such arenas that are the same come from exact_rules."""
        r = self.random
        values = {
            "movement_speed": r.choice((0.0, 0.05, 0.13, 0.2, 0.5)), "jump_strength": r.choice((0.0, 0.3, 0.6, 1.0)),
            "step_height": r.choice((0.3, 1.0, 1.5)), "gravity": r.choice((0.0, 0.01, 0.04, 0.16)),
            "sneaking_speed": r.choice((0.0, 0.5, 1.0)), "movement_efficiency": r.choice((0.3, 1.0)),
            "water_movement_efficiency": r.choice((0.33, 1.0)), "air_drag_modifier": r.choice((0.0, 0.5, 3.0)),
            "friction_modifier": r.choice((0.0, 0.5, 2.0)), "bounciness": r.choice((0.3, 1.0)),
        }
        return {name: values[name] for name in r.sample(sorted(values), r.randrange(1, 5))}

    def velocities(self):
        return {tick: (self.random.uniform(-1, 1), self.random.uniform(-0.5, 1), self.random.uniform(-1, 1))
                for tick in self.random.sample(range(TICKS), 4)}

    def finish(self, kind, cells, start=(0.5, FLOOR + 1.0, 0.5), origin=None, keys=None, **more):
        dx, dz = origin or self.random.choice(ORIGINS[:2])
        return Arena(kind, {(x + dx, y, z + dz): state for (x, y, z), state in cells.items()},
                     (start[0] + dx, start[1], start[2] + dz), keys or self.keys(),
                     seed=self.random.randrange(1 << 30), **more)

    # ---- sorts of arenas

    def arena(self, kind, pool, **more):
        """Low piles of the blocks all around."""
        cells = self.floor(pool)
        for x in range(1 - RADIUS, RADIUS):
            for z in range(1 - RADIUS, RADIUS):
                if (x, z) != (0, 0) and self.random.random() < 0.35:
                    for y in range(self.random.choice((1, 1, 1, 2, 3))):
                        cells[x, FLOOR + 1 + y, z] = self.random.choice(pool)
        return self.finish(kind, cells, **more)

    def ladders(self):
        """Columns to climb next to walls, with trapdoors over them and with the player close to them."""
        cells = self.floor()
        for x in range(1 - RADIUS, RADIUS):
            for z in range(1 - RADIUS, RADIUS):
                r = self.random.random()
                if r < 0.25:
                    height = self.random.randrange(1, 5)
                    state = self.pick(self.random.choice(("ladder", "ladder", "vine", "weeping_vines_plant")))
                    for y in range(1, height + 1):
                        cells[x, FLOOR + y, z] = state
                    if self.random.random() < 0.5:
                        facing = blocks.state(state).properties.get("facing")
                        cells[x, FLOOR + height + 1, z] = self.random.choice([
                            s for s in self.states["oak_trapdoor"] if blocks.state(s).properties["facing"] == facing
                        ] or [STONE])
                elif r < 0.45 and (x, z) != (0, 0):
                    for y in range(1, self.random.randrange(2, 6)):
                        cells[x, FLOOR + y, z] = STONE
        return self.finish("ladders", cells, keys=self.keys(jumps=0.3, sneaks=0.25))

    def streams(self):
        """Water that flows and falls, with walls and other blocks at its side. None at the start, because our
        collisions are not exact for a player who is inside a block already."""
        cells = self.floor([self.pick("water")])
        solid = self.random.sample(self.harmless, 6) + [STONE] * 3 + [self.pick(n) for n in SIDES_OF_WATER]
        for x in range(-RADIUS, RADIUS + 1):
            for z in range(-RADIUS, RADIUS + 1):
                for y in range(1, self.random.choice((1, 2, 2, 3, 4))):
                    cells[x, FLOOR + y, z] = self.pick("water")
                if self.random.random() < 0.25 and (x, z) != (0, 0):
                    cells[x, FLOOR + 1, z] = self.random.choice(solid)
                if self.random.random() < 0.2:
                    cells.pop((x, FLOOR, z))
        return self.finish("streams", cells)

    def exact(self):
        """Built by hand, for rules that a random arena seldom needs."""
        def find(name, **properties):
            return next(i for i in self.states[name] if properties.items() <= blocks.state(i).properties.items())

        def build(kind, cells, x, z, jump=False, sneak=False, start=(0.5, FLOOR + 1.0, 0.5), wait=0, **more):
            """With the same keys all the time, after `wait` ticks without any."""
            keys = [(0.0, 0.0, False, False, False)] * wait + [(x, z, jump, sneak, False)] * (TICKS - wait)
            return self.finish(kind, self.floor() | {(i, FLOOR + j, k): s for (i, j, k), s in cells.items()},
                               start, (0, 0), keys, **more)

        area = [(x, z) for x in range(-3, 4) for z in range(-3, 4)]
        ladder = find("ladder", facing="west", waterlogged="false")
        water, falling = find("water", level="0"), find("water", level="8")
        wall = {(1, y, z): STONE for y in range(1, 7) for z in range(-3, 4)}
        for facing in ("west", "north"):
            trapdoor = find("oak_trapdoor", facing=facing, open="true", waterlogged="false")
            yield build("trapdoor over a ladder", wall | {(0, y, 0): ladder for y in (1, 2, 3)}
                        | {(0, 4, 0): trapdoor, (0, 5, 0): trapdoor}, 1.0, 0.0)
        yield build("lying", {(x, 2, z): STONE for x, z in area}, 0.6, 0.8)
        for side in SIDES_OF_WATER:
            state = find(side, layers="8") if side == "snow" else self.pick_dry(side)
            yield build("falling water", {(x, y, z): falling for x, z in area for y in (1, 2, 3)}
                        | {(1, y, z): state for y in (1, 2, 3) for z in range(-3, 4)}, 0.0, 0.0, jump=True)
        for side in SIDES_OF_WATER + EDGES_OF_WATER:
            state = self.pick_dry(side)
            yield build("water at an edge", {(x, 1, z): water for x, z in area if x < 1}
                        | {(1, y, z): state if y else water for y in (0, 1) for z in range(-3, 4)}, 0.0, 0.0)
        yield build("wall above the water", {(x, 1, z): falling for x, z in area}
                    | {(1, 2, z): STONE for z in range(-3, 4)}, 0.0, 0.0, jump=True)
        flush = 1 - HALF_WIDTH, FLOOR + 1.0, 0.5
        for behind in (water, find("oak_sign", waterlogged="false")):
            yield build("jump out of water", {(0, 1, z): water for z in range(-3, 4)}
                        | {(1, 1, z): STONE for z in range(-3, 4)} | {(1, 2, 0): behind}, 1.0, 0.0, True, start=flush)
        for on_ground, depth in ((True, 1), (False, 5)):
            yield build("depth strider", {(x, y, z): water for x, z in area for y in range(1, depth + 1)}, 0.6, 0.8,
                        jump=not on_ground,
                        attributes={"water_movement_efficiency": 0.5, "movement_speed": 0.2, "gravity": 0.04})
        for left, right in (("ice", "slime_block"), ("slime_block", "ice"), ("blue_ice", "stone")):
            yield build("between two blocks", {(x, 0, z): find(left if x < 0 else right) for x, z in area}, 0.0, 1.0,
                        start=(0.0, FLOOR + 1.0, 0.5))
        ground = {(0, 0, 1): find("slime_block"), (1, 0, 0): find("ice"), (1, 0, 1): find("honey_block")}
        place = 1.0385849590209177  # where only the last digit of the distance says which of the two is nearer
        yield build("between two blocks", ground, 0.0, 0.0, start=(place, FLOOR + 1.0, place),
                    velocities={2: (0.01, -0.08, 0.01)})
        yield from self.exact_rules(find, build, area)

    def exact_rules(self, find, build, area):
        """Each of them for one rule that the arenas above may miss."""
        water, slab = find("water", level="0"), find("stone_slab", type="bottom", waterlogged="false")
        diagonal = math.sqrt(0.5)
        for name in ("soul_sand", "honey_block"):  # the block below does not slow down who swims over it
            yield build("swimming over " + name, {(x, 0, z): find(name) for x, z in area}
                        | {(x, y, z): water for x, z in area for y in (1, 2)}, 0.6, 0.8, jump=True)
        yield build("no gravity in water", {(x, y, z): water for x, z in area for y in range(1, 6)}, 0.0, 0.0,
                    start=(0.5, FLOOR + 3.0, 0.5), velocities={2: (0.1, -0.2, 0.0)}, attributes={"gravity": 0.0})
        for step_height, block in ((0.5, slab), (1.0, STONE)):
            yield build("step of the exact height", {(2, 1, z): block for z in range(-3, 4)}, 1.0, 0.0,
                        attributes={"step_height": step_height})
        ledge = {(x, 0, z): 0 for x in range(2, 7) for z in range(-6, 7)}
        yield build("down a step of the exact height", ledge | {(x, -1, z): STONE for x, _, z in ledge}, 1.0, 0.0,
                    sneak=True, attributes={"step_height": 1.0})
        yield build("sneaking over a corner", {(1, 0, 1): 0}, diagonal, diagonal, sneak=True)
        yield build("jump when thrown up", {}, 0.0, 0.0, jump=True, wait=5, velocities={5: (0.0, 0.9, 0.0)})
        yield build("too weak to jump", {}, 1.0, 0.0, jump=True, attributes={"jump_strength": 0.0})

        # sneaking over an edge in the air, where it matters what has ended the fall and when
        abyss = {(x, 0, z): 0 for x, z in area if (x, z) != (0, 0)}
        honey = {(1, y, z): find("honey_block") for y in range(1, 8) for z in range(-1, 4)}
        for y, z in ((2.7, 1.19), (2.9, 1.22), (3.4, 1.16)):
            yield build("from honey over an edge", abyss | honey, 0.8, 0.6, sneak=True, start=(0.63, FLOOR + y, z))
        yield build("from water over an edge", abyss | {(x, 1, z): water for x in (-1, 0, 1) for z in range(-1, 4)},
                    0.0, 1.0, sneak=True, start=(0.5, FLOOR + 3.0, 1.1))
        for bottom, distance in (("false", "0"), ("true", "0"), ("true", "1")):
            scaffolding = find("scaffolding", bottom=bottom, distance=distance, waterlogged="false")
            yield build("down in scaffolding", {(0, y, 0): scaffolding for y in (1, 2, 3)}, 0.0, 0.0, sneak=True,
                        start=(0.5, FLOOR + 4.0, 0.5))
        wet = find("scaffolding", bottom="true", distance="1", waterlogged="true")
        yield build("through wet scaffolding", {(x, y, z): wet for x, z in area if (x, z) != (0, 0)
                                                for y in range(1, 1 + (x + 2 * z) % 4)}, 0.6, 0.8, jump=True)
        ladder = find("ladder", facing="west", waterlogged="false")
        wall = {(1, y, z): STONE for y in range(1, 7) for z in range(-3, 4)}
        yield build("from a ladder over an edge", abyss | wall | {(0, y, z): ladder for y in range(1, 6)
                                                                  for z in range(4)},
                    0.0, 1.0, sneak=True, start=(0.5, FLOOR + 4.0, 0.5), wait=19)
        for name in ("iron_trapdoor", "spruce_trapdoor"):
            trapdoor = find(name, facing="west", open="true", waterlogged="false")
            yield build("trapdoor over a ladder", wall | {(0, y, 0): ladder for y in (1, 2, 3)}
                        | {(0, 4, 0): trapdoor}, 1.0, 0.0)
        for name, value in (("air_drag_modifier", 0.5), ("friction_modifier", 0.5), ("bounciness", 0.5),
                            ("scale", 0.5), ("scale", 1.5)):
            yield build(f"{name} {value}", {(3, y, z): STONE for y in (1, 2) for z in range(-3, 4)}
                        | {(x, 3, z): STONE for x, z in area}, 0.8, 0.6, jump=True, attributes={name: value})
        ceiling = {(0, 0, 0): STONE, (1, 1, 0): STONE, (1, 2, 0): STONE}  # in the first tick it has its usual size
        yield build("small at a wall", ceiling, 1.0, 0.0, start=(0.69, FLOOR + 1.0, 0.5), attributes={"scale": 0.5})
        for block in (self.pick_dry("oak_fence"), slab):  # a very thin space is empty beside them, not beside stone
            yield build("sneaking without steps", {(0, 0, 0): find("stone_slab", type="top", waterlogged="false"),
                                                   (1, 0, 0): block}, 1.0, 0.0, sneak=True, wait=2,
                        start=(0.69, FLOOR + 1.0, 0.5), velocities={2: (0.75, -0.08, 0.0)},
                        attributes={"step_height": 0.0})
        yield build("into the abyss", {(x, 0, z): 0 for x, z in area}, 0.1, 0.0, start=(0.5, -40.0, 0.5))  # no ground
        yield build("bounciness on honey", {(x, 0, z): find("honey_block") for x, z in area}, 0.0, 0.0,
                    start=(0.5, FLOOR + 3.0, 0.5), attributes={"bounciness": 1.0})
        yield build("bounciness and drag", {}, 0.0, 0.0, start=(0.5, FLOOR + 3.0, 0.5),
                    attributes={"bounciness": 1.0, "air_drag_modifier": 3.0})
        yield build("small beside honey", {(1, y, z): find("honey_block") for y in range(1, 8) for z in range(-3, 4)},
                    1.0, 0.3, start=(0.6, FLOOR + 6.0, -2.0), attributes={"scale": 0.5})
        lava = find("lava", level="0")
        yield build("in lava", {(x, y, z): lava for x, z in area for y in (1, 2)}, 0.6, 0.8, jump=True, wait=30,
                    start=(0.5, FLOOR + 4.0, 0.5))
        shallow = find("water", level="6")  # deep enough to swim in only for the small one
        yield build("small in shallow water", {(x, 1, z): shallow for x, z in area}, 0.0, 0.0, jump=True,
                    attributes={"scale": 0.2})
        # the official code tries more heights for a step than the edges of these signs [VoxelShape.getCoords]
        sign = find("oak_wall_hanging_sign", facing="west", waterlogged="false")
        yield build("thrown under signs", {(-2, 1, -2): sign, (-2, 2, 0): sign},
                    diagonal, diagonal, velocities={0: (-1.96, -1.2, -1.89)})

    def borders(self):
        """A flat floor of blocks that slow down or bounce, where the player stands on several of them at once."""
        ground = [self.pick(n) for n in ("ice", "blue_ice", "soul_sand", "honey_block", "slime_block", "oak_fence")]
        start = [self.random.choice((0.0, 0.25, 0.5, 1.0)) for _ in range(2)]
        return self.finish("borders", self.floor(ground, 0.8), (start[0], FLOOR + 1.5, start[1]))

    def pillars(self):
        """High walls of honey to slide down, some of them under water at the bottom."""
        cells = self.floor([self.pick("honey_block"), self.pick("water")])
        for x in range(1 - RADIUS, RADIUS):
            for z in range(1 - RADIUS, RADIUS):
                if (x, z) != (0, 0) and self.random.random() < 0.3:
                    for y in range(1, 7):
                        cells[x, FLOOR + y, z] = self.pick("honey_block")
                elif self.random.random() < 0.2:
                    cells[x, FLOOR + 1, z] = self.pick("water")
        return self.finish("pillars", cells, (0.5, FLOOR + 6.0, 0.5), keys=self.keys(jumps=0.2, sneaks=0.3))

    def corners(self, low=False):
        """The player starts exactly at a wall, and walks along it, into corners and through narrow gaps."""
        cells = self.floor()
        for x in range(1 - RADIUS, RADIUS):
            for z in range(1 - RADIUS, RADIUS):
                if (x, z) != (0, 0) and self.random.random() < 0.3:
                    cells[x, FLOOR + 1, z] = cells[x, FLOOR + 2, z] = STONE
        if low:  # two blocks high, or lower, where the player has to stay crouched
            ceiling = self.pick("oak_slab") if self.random.random() < 0.5 else STONE
            for x in range(1 - RADIUS, RADIUS):
                for z in range(1 - RADIUS, RADIUS):
                    if self.random.random() < 0.6:
                        cells.setdefault((x, FLOOR + 2 + (ceiling == STONE), z), ceiling)
            if self.random.random() < 0.7:  # or the player has to lie down at once
                cells.pop((0, FLOOR + 2, 0), None)

        def place():
            return self.random.choice((HALF_WIDTH, 0.3, 0.5, 0.7, 1 - HALF_WIDTH))
        keys = []
        while len(keys) < TICKS:
            keys += self.keys(sneaks=0.35 if low else 0.1)[:self.random.randrange(5, 30)]
        return self.finish("low ceilings" if low else "corners", cells, (place(), FLOOR + 1.0, place()),
                           keys=keys[:TICKS])

    def edges(self):
        """Sneaking on a floor with holes, with steps down and with some water."""
        lower = [self.pick(n) for n in (
            "oak_slab", "snow", "farmland", "soul_sand", "oak_stairs", "oak_fence", "water")]
        cells = {place: state for place, state in self.floor(lower, 0.4).items()
                 if place == (0, FLOOR, 0) or self.random.random() < 0.7}
        for x, y, z in list(cells):
            cells[x, y - 1, z] = STONE
        return self.finish("edges", cells, keys=self.keys(jumps=0.3, sneaks=0.7))

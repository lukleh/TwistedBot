"""Block states, built from the generated data. A state is a block with all its properties, such as an open door."""

import copy
import functools
import math

from . import gamedata

WATER = {"water", "flowing_water"}
LAVA = {"lava", "flowing_lava"}
FIRE = {"fire", "soul_fire"}
CAMPFIRES = {"campfire", "soul_campfire"}
PORTALS = {"nether_portal", "end_portal", "end_gateway"}

# The bot must neither stand on these nor move through them. Lava is recognised by its fluid.
HARMFUL = FIRE | CAMPFIRES | {
    "cactus", "magma_block", "sweet_berry_bush", "wither_rose", "pointed_dripstone", "lava_cauldron",
    # not harmful, but the bot would get stuck or leave the dimension
    "cobweb", "powder_snow", "bubble_column",
    # shifted from the middle of their block by a distance that depends on the place, which the shapes do not have
    "bamboo", "sulfur_spike",
} | PORTALS

# How much a block slows down whoever moves through it (x and z, y); from Entity.makeStuckInBlock.
STUCK_SPEED = {"cobweb": (0.25, 0.05000000074505806), "sweet_berry_bush": (0.800000011920929, 0.75),
               "powder_snow": (0.8999999761581421, 1.5)}


class BlockState:
    def __init__(self, state_id, block, block_id, offset):
        def of_state(key):
            value = block[key]
            return value[offset] if isinstance(value, list) else value

        self.id = state_id
        self.name = block["name"]
        self.block_id = block_id  # in the registry of blocks, tags have these
        self.hardness = block["hardness"]  # -1 for what cannot be broken
        self.needs_tool = block["needs_tool"]  # to drop something
        self.properties = {}
        remaining = offset
        for name, values in reversed(block["properties"]):  # the last property changes the fastest
            remaining, index = divmod(remaining, len(values))
            self.properties[name] = values[index]
        self.collision = [tuple(box) for box in gamedata.SHAPES[of_state("collision")]]
        self.outline = [tuple(box) for box in gamedata.SHAPES[of_state("outline")]]
        self.height = max((box[4] for box in self.collision), default=0)
        self.is_full = self.collision == [(0, 0, 0, 1, 1, 1)]
        self.fluid, self.fluid_amount, self.fluid_height = gamedata.FLUIDS[of_state("fluid")]
        self.friction = block["friction"]
        self.speed_factor = block["speed_factor"]
        self.jump_factor = block["jump_factor"]
        self.is_air = self.name in ("air", "cave_air", "void_air")
        self.is_water = self.fluid in WATER
        self.is_lava = self.fluid in LAVA
        self.is_falling_fluid = self.name in ("water", "lava") and int(self.properties["level"]) >= 8
        self.is_sign = self.name in gamedata.SIGNS
        self.is_climbable = self.name in gamedata.CLIMBABLE
        self.is_closed_door = (self.name.endswith("_door") and self.name != "iron_door"
                               and self.properties["open"] == "false")  # that opens by hand
        self.is_harmful = self.is_lava or self.name in HARMFUL
        self.stuck_speed = STUCK_SPEED.get(self.name)

    @functools.cached_property
    def passage(self):
        """What is in the way of somebody who opens doors."""
        if not self.is_closed_door:
            return self.collision
        properties = gamedata.BLOCKS[self.block_id]["properties"]
        names = [name for name, _ in properties]
        place = names.index("open")
        values = properties[place][1]
        step = math.prod(len(values) for _, values in properties[place + 1:])
        return state(self.id + (values.index("true") - values.index("false")) * step).collision

    def __repr__(self):
        if not self.properties:
            return self.name
        return f"{self.name}[{','.join(f'{k}={v}' for k, v in sorted(self.properties.items()))}]"


_block_of_state = [
    (i, block) for i, block in enumerate(gamedata.BLOCKS)
    for _ in range(
        (gamedata.BLOCKS[i + 1]["first_state"] if i + 1 < len(gamedata.BLOCKS) else gamedata.STATE_COUNT)
        - block["first_state"]
    )
]
_states = {}


def state(state_id):
    try:
        return _states[state_id]
    except KeyError:
        if not 0 <= state_id < gamedata.STATE_COUNT:
            raise ValueError(f"unknown block state {state_id}") from None
        block_id, block = _block_of_state[state_id]
        _states[state_id] = BlockState(state_id, block, block_id, state_id - block["first_state"])
        return _states[state_id]


AIR = state(0)

# Where the server has not sent anything. Nothing stops the bot there, and it must not go there.
UNKNOWN = copy.copy(AIR)
UNKNOWN.id = None
UNKNOWN.name = "unknown"
UNKNOWN.block_id = None
UNKNOWN.hardness = -1
UNKNOWN.is_air = False
UNKNOWN.is_harmful = True

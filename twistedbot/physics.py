"""Movement of the player, one tick at a time, the way Minecraft 26.4.1 does it.

The names in brackets are the methods of the official server that the code follows. The server repeats the
collisions and sends the bot back when they differ, so those have to be exact. The official code has some numbers in
floats, and the same ones are rounded here, so the results are equal to the last digits. tools/physics_reference
compares them with the official code, run it after every change here.

Left out, because the bot avoids them or never does them: swimming, sprinting in water and jumping from a sprint,
gliding, potion effects, walking on powder snow, flying, going up and down in scaffolding, and being inside a block.
The edges of powder snow and of bubble columns are not exact. The size of the player follows its attribute here, but
the search for a path knows only the normal one.
"""

import functools
import math
import re

from . import collisions, config, gamedata, utils
from .axisbox import AABB
from .collisions import f32
from .utils import Vector

# What the server limits the values to [Attributes]
ATTRIBUTE_RANGES = {
    "movement_speed": (0.0, 1024.0),
    "gravity": (-1.0, 1.0),
    "jump_strength": (0.0, 32.0),
    "step_height": (0.0, 10.0),
    "sneaking_speed": (0.0, 1.0),
    "movement_efficiency": (0.0, 1.0),
    "water_movement_efficiency": (0.0, 1.0),
    "air_drag_modifier": (0.0, 2048.0),
    "friction_modifier": (0.0, 2048.0),
    "bounciness": (0.0, 1.0),
    "scale": (0.0625, 16.0),
}

# Defaults of a player [Player.createAttributes]
ATTRIBUTES = {
    "movement_speed": f32(0.1),
    "gravity": 0.08,
    "jump_strength": f32(0.42),
    "step_height": 0.6,
    "sneaking_speed": 0.3,
    "movement_efficiency": 0.0,
    "water_movement_efficiency": 0.0,
    "air_drag_modifier": 1.0,
    "friction_modifier": 1.0,
    "bounciness": 0.0,
    "scale": 1.0,
}

# How high the eyes are in each of the poses, which are known here by their height [Avatar.POSES]
EYE_LEVELS = {
    config.PLAYER_HEIGHT: config.PLAYER_EYELEVEL,
    config.PLAYER_SNEAKING_HEIGHT: config.PLAYER_SNEAKING_EYELEVEL,
    config.PLAYER_LYING_HEIGHT: config.PLAYER_LYING_EYELEVEL,
}

INPUT_FACTOR = f32(0.98)
DRAG_VERTICAL = f32(0.98)
DRAG_AIR = f32(0.91)
DRAG_WATER = f32(0.8)
DRAG_WATER_EFFICIENT = f32(0.54600006)
DRAG_LAVA = 0.5
ACCELERATION_AIR = f32(0.02)
ACCELERATION_AIR_SPRINTING = f32(0.025999999)
SPRINTING = 0.30000001192092896  # is added to the speed [LivingEntity.SPEED_MODIFIER_SPRINTING]
ACCELERATION_LIQUID = f32(0.02)
JUMP_IN_LIQUID = f32(0.04)
JUMP_OUT_OF_LIQUID = f32(0.3)
JUMP_DELAY = 10  # ticks between jumps when the key is held
CLIMB_UP = 0.2
CLIMB_MAX = f32(0.15)
SHALLOW_LIQUID = 0.4
CURRENT_WATER = 0.014
CURRENT_LAVA = 0.0023333333333333335
CURRENT_MIN = 0.0045000000000000005
FULL_FLUID = f32(8 / 9)
MIN_SPEED = 0.003
NOTHING = f32(1e-5)
BELOW_FEET = f32(0.2)  # where the block is that one steps on [Entity.getOnPosLegacy]
BELOW_MOVEMENT = f32(0.500001)  # and the one that slows down [Entity.getBlockPosBelowThatAffectsMyMovement]
SPEED_ON_HONEY = 0.05

# How much of the speed of a fall a block gives back [Block.getBounceRestitution]
BOUNCINESS = {"slime_block": 1.0, "shelf_mushroom": 0.75} | {
    block["name"]: 0.75 for block in gamedata.BLOCKS if block["name"].endswith("_bed") and block["name"] != "straw_bed"}

# Fluids flow over the edge above these, although they have a collision shape, and not over the others, although
# they have none. From the tag blocks_fluid_flow, which the generated data do not have.
FLOWN_OVER = re.compile(
    r"azalea|flowering_azalea|big_dripleaf|(.+_)?candle|.+_carpet|chorus_.+|cocoa|comparator|repeater|"
    r".*copper_golem_statue|(?!piston).+_(head|skull)|end_rod|flower_pot|potted_.+|heavy_core|ice_crystal|ladder|lily_pad|"
    r"pitcher_crop|scaffolding|sea_pickle|shelf_mushroom|snow")
FLOW_STOPPED_BY = re.compile(
    r".+_(fence_gate|pressure_plate|wall|banner)|dead_.+_coral(_fan|_wall_fan)?|moving_piston|sculk_vein")


class BotObject:
    """Body of the bot: where it is, how it moves and which keys are pressed."""

    def __init__(self):
        self.velocities = Vector(0.0, 0.0, 0.0)
        self.yaw = 0.0
        self.pitch = 0.0
        self.on_ground = False
        self.supporting = None  # place of the block that carries the bot
        self.is_supported = True  # False when no such block was found in the last move, although on the ground
        self.is_collided_horizontally = False
        self.fall_distance = 0.0
        self.attributes = dict(ATTRIBUTES)
        self.scale = self.attributes["scale"]  # that it has now, see update_size
        self.stuck_speed = None  # set by a cobweb and such, slows down the next move
        self.jump_delay = 0
        # keys for the next tick
        self.direction = utils.Vector2D(0, 0)  # unit vector, or zero
        self.is_jumping = False
        self.is_sneaking = False
        self.is_sprinting = False
        self.x = self.y = self.z = 0.0
        self.set_pose(config.PLAYER_HEIGHT)

    def set_xyz(self, x, y, z):
        self.x = x
        self.y = y
        self.z = z
        self.aabb = AABB.from_player_coords(self.position, self.height, self.radius)

    def set_pose(self, height):
        """`height` is the one of a player of the normal size. [Entity.refreshDimensions]"""
        self.pose = height
        self.height = self.scaled(height)
        self.radius = self.scaled(2 * config.PLAYER_RADIUS) / 2
        self.set_xyz(self.x, self.y, self.z)

    def set_attribute(self, name, value):
        self.attributes[name] = value

    def update_size(self):
        """The size does not change with the attribute but at the end of the next tick, after the movement.
        [LivingEntity.refreshDirtyAttributes]"""
        if self.scale != self.attributes["scale"]:
            self.scale = self.attributes["scale"]
            self.set_pose(self.pose)

    def scaled(self, size):
        return f32(f32(size) * f32(self.scale))

    @property
    def position(self):
        return Vector(self.x, self.y, self.z)

    @property
    def box(self):
        return (*self.aabb.mins, *self.aabb.maxs)

    @property
    def position_eyelevel(self):
        eyelevel = config.PLAYER_SNEAKING_EYELEVEL if self.is_sneaking else config.PLAYER_EYELEVEL
        return Vector(self.x, self.y + self.scaled(eyelevel), self.z)


class Physics:
    def __init__(self, grid):
        self.grid = grid

    def tick(self, b):
        """[Player.tick, LivingEntity.aiStep]"""
        water, lava = self.fluid_heights(b.aabb)
        self.push_by_current(b, water, lava)
        if b.jump_delay > 0:
            b.jump_delay -= 1
        v = b.velocities
        if v.x * v.x + v.z * v.z < 9e-6:
            v.x = v.z = 0.0
        if abs(v.y) < MIN_SPEED:
            v.y = 0.0
        self.jump(b, max(water, lava))
        direction = self.pressed_direction(b)
        start = b.position.tuple
        if water > 0:
            movement = self.travel_in_water(b, direction)
        elif lava > 0:
            movement = self.travel_in_lava(b, direction, lava)
        else:
            movement = self.travel_in_air(b, direction)
        self.apply_effects_from_blocks(b, start, movement, lava > 0)
        b.update_size()
        self.update_pose(b)

    # ---- travelling

    @staticmethod
    def pressed_direction(b):
        """The keys as the official code gets them, (x, z). [LivingEntity.applyInput, Entity.getInputVector]"""
        factor = b.attributes["sneaking_speed"] if b.is_sneaking else 1.0
        x = f32(f32(b.direction.x * factor) * INPUT_FACTOR)
        z = f32(f32(b.direction.z * factor) * INPUT_FACTOR)
        size_pow = x * x + z * z
        if size_pow < 1e-7:
            return 0.0, 0.0
        size = math.sqrt(size_pow) if size_pow > 1 else 1.0
        return x / size, z / size

    def jump(self, b, liquid_height):
        """[LivingEntity.jumpInLiquid, LivingEntity.jumpFromGround]"""
        if not b.is_jumping:
            b.jump_delay = 0
        elif liquid_height > (self.shallow_liquid(b) if b.on_ground else 0.0):
            b.velocities.y += JUMP_IN_LIQUID
        elif b.on_ground and b.jump_delay == 0:
            factor = self._feet_state(b).jump_factor
            if factor == 1:
                factor = self.state_below(b).jump_factor
            power = f32(f32(b.attributes["jump_strength"]) * factor)
            if power > NOTHING:
                b.velocities.y = max(power, b.velocities.y)
            b.jump_delay = JUMP_DELAY

    @staticmethod
    def shallow_liquid(b):
        """[Entity.getFluidJumpThreshold]"""
        return SHALLOW_LIQUID if b.scaled(EYE_LEVELS[b.pose]) >= SHALLOW_LIQUID else 0.0

    @staticmethod
    def acceleration_in_air(b, friction):
        """[LivingEntity.getFrictionInfluencedSpeed]"""
        if not b.on_ground:
            return ACCELERATION_AIR_SPRINTING if b.is_sprinting else ACCELERATION_AIR
        speed = f32(b.attributes["movement_speed"] * (1 + SPRINTING * b.is_sprinting))
        return f32(speed * _grip(friction)) if f32(friction) > 0.6 else speed

    def acceleration(self, b):
        """How much the keys can change the speed in one tick."""
        if any(self.fluid_heights(b.aabb)):
            return ACCELERATION_LIQUID
        return self.acceleration_in_air(b, self.friction_below(b))

    def friction_below(self, b):
        return _modified(self.state_below(b).friction, b.attributes["friction_modifier"])

    def keys_to_reach_velocity(self, b, x, z):
        """Direction to press so that the speed in the next tick gets as close to the given one as possible."""
        acceleration = self.acceleration(b) * INPUT_FACTOR
        if acceleration <= 0:
            return utils.Vector2D(0, 0)
        direction = utils.Vector2D((x - b.velocities.x) / acceleration, (z - b.velocities.z) / acceleration)
        if direction.size > 1:
            direction.normalize()
        return direction

    def keys_to_stop_at(self, b, x, z):
        """Direction to press to get to the place and stop there."""
        acceleration = self.acceleration(b)

        def speed(distance):
            """From which it is possible to brake in the distance, with some of the strength left for the other axis."""
            return math.copysign(min(abs(distance), math.sqrt(abs(distance) * acceleration)), distance)
        return self.keys_to_reach_velocity(b, speed(x - b.x), speed(z - b.z))

    def travel_in_air(self, b, direction):
        """[LivingEntity.travelInAir]"""
        friction = self.friction_below(b) if b.on_ground else 1.0
        _accelerate(b.velocities, direction, self.acceleration_in_air(b, friction))
        if self.is_on_ladder(b):
            self.hold_ladder(b)
        movement = self.move(b)
        v = b.velocities
        if (b.is_collided_horizontally or b.is_jumping) and self.is_on_ladder(b):
            v.y = CLIMB_UP
        modifier = b.attributes["air_drag_modifier"]
        drag = f32(friction * _modified(DRAG_AIR, modifier))
        v.y = (v.y - b.attributes["gravity"]) * _modified(DRAG_VERTICAL, modifier)
        v.x *= drag
        v.z *= drag
        return movement

    def hold_ladder(self, b):
        """[LivingEntity.handleOnClimbable]"""
        b.fall_distance = 0.0
        v = b.velocities
        v.x = _clamp(v.x, CLIMB_MAX)
        v.z = _clamp(v.z, CLIMB_MAX)
        v.y = max(v.y, -CLIMB_MAX)
        if v.y < 0 and b.is_sneaking and self._feet_state(b).name != "scaffolding":
            v.y = 0.0

    def travel_in_water(self, b, direction):
        """[LivingEntity.travelInWater]"""
        is_falling, start_y = b.velocities.y <= 0, b.y
        drag, acceleration = DRAG_WATER, ACCELERATION_LIQUID
        efficiency = f32(b.attributes["water_movement_efficiency"])
        if not b.on_ground:
            efficiency *= 0.5
        if efficiency > 0:
            drag = f32(drag + f32(f32(DRAG_WATER_EFFICIENT - drag) * efficiency))
            speed = f32(b.attributes["movement_speed"])
            acceleration = f32(acceleration + f32(f32(speed - acceleration) * efficiency))
        _accelerate(b.velocities, direction, acceleration)
        movement = self.move(b)
        v = b.velocities
        if b.is_collided_horizontally and self.is_on_ladder(b):
            v.y = CLIMB_UP
        v.x *= drag
        v.y = _sink(v.y * DRAG_WATER, b.attributes["gravity"], is_falling)
        v.z *= drag
        self.jump_out_of_liquid(b, start_y)
        return movement

    def travel_in_lava(self, b, direction, height):
        """[LivingEntity.travelInLava]"""
        is_falling, start_y = b.velocities.y <= 0, b.y
        _accelerate(b.velocities, direction, ACCELERATION_LIQUID)
        movement = self.move(b)
        v = b.velocities
        gravity = b.attributes["gravity"]
        v.x *= DRAG_LAVA
        v.y = v.y * DRAG_LAVA if height > self.shallow_liquid(b) else _sink(v.y * DRAG_WATER, gravity, is_falling)
        v.z *= DRAG_LAVA
        v.y -= gravity / 4
        self.jump_out_of_liquid(b, start_y)
        return movement

    def jump_out_of_liquid(self, b, start_y):
        """[LivingEntity.jumpOutOfFluid]"""
        if not (b.is_jumping and b.is_collided_horizontally):
            return
        v = b.velocities
        box = collisions.moved(b.box, v.x, v.y + f32(0.6) - b.y + start_y, v.z)
        if self._is_free(b, box) and not any(
                state.is_water or state.is_lava for *_, state in self._cells_in(box)):
            v.y = JUMP_OUT_OF_LIQUID

    # ---- collisions

    def move(self, b):
        """Move the bot and return the movement that it wanted. [Entity.move]"""
        v = b.velocities
        wanted = v.tuple
        if b.stuck_speed is not None:
            horizontal, vertical = b.stuck_speed
            wanted = v.x * horizontal, v.y * vertical, v.z * horizontal
            v.x = v.y = v.z = 0.0
            b.stuck_speed = None
        if b.is_sneaking:
            wanted = self.back_off_from_edge(b, wanted)
        done = collisions.collide(
            self.grid, b.box, wanted, f32(b.attributes["step_height"]), b.on_ground, b.is_sneaking)
        done_pow = _size_pow(done)
        if done_pow > 1e-7 or _size_pow(wanted) - done_pow < 1e-7:  # a wall stops the last bit of a movement at once
            b.set_xyz(b.x + done[0], b.y + done[1], b.z + done[2])
        blocked_x = abs(wanted[0] - done[0]) >= NOTHING
        blocked_z = abs(wanted[2] - done[2]) >= NOTHING
        blocked_y = wanted[1] != done[1]
        b.is_collided_horizontally = blocked_x or blocked_z
        b.on_ground = blocked_y and wanted[1] < 0
        self._find_supporting_block(b, done)
        self._bounce(b, blocked_x, blocked_y, blocked_z, done[1])
        factor = self.speed_factor(b)
        v.x *= factor
        v.z *= factor
        return wanted

    def _bounce(self, b, blocked_x, blocked_y, blocked_z, moved_y):
        """Stop in the blocked directions, or give some of the speed back. [Entity.restituteMovementAfterCollisions]"""
        v = b.velocities
        bounciness = 0.0 if b.is_sneaking else b.attributes["bounciness"]
        if blocked_x:
            v.x *= -bounciness
        if blocked_z:
            v.z *= -bounciness
        if not blocked_y:
            return
        gravity = b.attributes["gravity"]
        if b.on_ground:
            block = self.state_below(b, BELOW_FEET).name
            if b.is_sneaking or -v.y <= gravity or block == "honey_block":
                bounciness = 0.0
            else:
                bounciness = max(bounciness, BOUNCINESS.get(block, 0.0))
        if bounciness <= 0 or not v.y:
            v.y = 0.0
            return
        t = moved_y / v.y
        drag = _modified(DRAG_VERTICAL, b.attributes["air_drag_modifier"])
        v.y = (t * gravity - v.y) * (1 + t * (drag - 1)) * bounciness

    def _find_supporting_block(self, b, done):
        """[Entity.checkSupportingBlock]"""
        if not b.on_ground:
            b.supporting, b.is_supported = None, True
            return
        min_x, min_y, min_z, max_x, _, max_z = b.box
        box = min_x, min_y - 1e-6, min_z, max_x, min_y, max_z
        position = b.position.tuple
        found = collisions.supporting_block(self.grid, box, position, b.is_sneaking)
        if found is not None or not b.is_supported:
            b.supporting = found
        else:  # it has just gone over the edge, the block is where it was before
            box = collisions.moved(box, -done[0], 0.0, -done[2])
            b.supporting = found = collisions.supporting_block(self.grid, box, position, b.is_sneaking)
        b.is_supported = found is not None

    def back_off_from_edge(self, b, wanted):
        """A sneaking player does not fall off. [Player.maybeBackOffFromEdge]"""
        x, y, z = wanted
        step_height = f32(b.attributes["step_height"])
        if y > 0 or not (b.on_ground or b.fall_distance < step_height
                         and not self._can_fall(b, 0.0, 0.0, step_height - b.fall_distance)):
            return wanted
        step_x, step_z = math.copysign(0.05, x), math.copysign(0.05, z)
        while x and self._can_fall(b, x, 0.0, step_height):
            x = 0.0 if abs(x) <= 0.05 else x - step_x
        while z and self._can_fall(b, 0.0, z, step_height):
            z = 0.0 if abs(z) <= 0.05 else z - step_z
        while x and z and self._can_fall(b, x, z, step_height):
            x = 0.0 if abs(x) <= 0.05 else x - step_x
            z = 0.0 if abs(z) <= 0.05 else z - step_z
        return x, y, z

    def _can_fall(self, b, dx, dz, height):
        """[Player.canFallAtLeast]"""
        min_x, min_y, min_z, max_x, _, max_z = b.box
        e = collisions.EPSILON
        return self._is_free(b, (min_x + e + dx, min_y - height - e, min_z + e + dz,
                                 max_x - e + dx, min_y, max_z - e + dz))

    def _is_free(self, b, box):
        return collisions.is_free(self.grid, box, b.y, b.is_sneaking)

    def update_pose(self, b):
        """Stand, crouch, or lie down when there is no room for more. [Player.updatePlayerPose]"""
        wanted = config.PLAYER_SNEAKING_HEIGHT if b.is_sneaking else config.PLAYER_HEIGHT
        if self._has_room(b, wanted):
            height = wanted
        elif not self._has_room(b, config.PLAYER_LYING_HEIGHT):
            return
        elif self._has_room(b, config.PLAYER_SNEAKING_HEIGHT):
            height = config.PLAYER_SNEAKING_HEIGHT
        else:
            height = config.PLAYER_LYING_HEIGHT
        if height != b.pose:
            b.set_pose(height)

    def _has_room(self, b, height):
        min_x, min_y, min_z, max_x, _, max_z = b.box
        box = min_x, min_y, min_z, max_x, b.y + b.scaled(height), max_z
        return self._is_free(b, collisions.deflated(box, collisions.EPSILON))

    # ---- blocks around

    def _feet_state(self, b):
        return self.grid.get_state(math.floor(b.x), math.floor(b.y), math.floor(b.z))

    def state_below(self, b, distance=BELOW_MOVEMENT):
        """The block that carries the bot, which is not the one under its middle at an edge. [Entity.getOnPos]"""
        y = math.floor(b.y - distance)
        if b.supporting is None:
            return self.grid.get_state(math.floor(b.x), y, math.floor(b.z))
        state = self.grid.get_state(*b.supporting)
        if state.height > 1:  # fences and walls
            return state
        return self.grid.get_state(b.supporting[0], y, b.supporting[2])

    def speed_factor(self, b):
        """[LivingEntity.getBlockSpeedFactor]"""
        feet = self._feet_state(b)
        factor = feet.speed_factor
        if factor == 1 and feet.name not in ("water", "bubble_column"):
            factor = self.state_below(b).speed_factor
        if factor == 1:
            return 1.0
        factor = f32(factor)
        return f32(factor + f32(f32(b.attributes["movement_efficiency"]) * f32(1 - factor)))

    def is_on_ladder(self, b):
        """[LivingEntity.onClimbable]"""
        state = self._feet_state(b)
        if state.is_climbable:
            return True
        if state.name.endswith("_trapdoor") and state.properties["open"] == "true":
            below = self.grid.get_state(math.floor(b.x), math.floor(b.y) - 1, math.floor(b.z))
            return below.name == "ladder" and below.properties["facing"] == state.properties["facing"]
        return False

    def apply_effects_from_blocks(self, b, start, movement, is_in_lava):
        """[Entity.applyEffectsFromBlocks]"""
        v = b.velocities
        if b.on_ground and abs(v.y) < 0.1 and not b.is_sneaking:
            if self.state_below(b, BELOW_FEET).name == "slime_block":  # [SlimeBlock.stepOn]
                factor = 0.4 + abs(v.y) * 0.2
                v.x *= factor
                v.z *= factor
        multiplier = 0.5 if is_in_lava else 1.0
        for x, y, z, state, lowest in self._cells_touched(b, start, movement):
            if state.is_water and lowest < y + self._surface(x, y, z, state):
                multiplier = 0.0
            if state.name == "honey_block":
                self.slide_down_honey(b, x, y, z)
            elif state.stuck_speed is not None and (state.name != "powder_snow" or self._feet_state(b) is state):
                b.stuck_speed = state.stuck_speed
                b.fall_distance = 0.0
            elif state.name == "bubble_column" and b.y - 1 < y < b.y + b.height:
                self.rise_in_bubbles(b, x, y, z, state)
        # the blocks have ended the fall before this tick is added [Entity.updateFallDistanceAndCheckFallDamage]
        b.fall_distance = 0.0 if b.on_ground else (b.fall_distance + max(0.0, start[1] - b.y)) * multiplier

    def _cells_touched(self, b, start, movement):
        """Blocks that the bot went through, each once, and how low it was there. [Entity.checkInsideBlocks]"""
        box = collisions.deflated(b.box, NOTHING)
        back = [s - e for s, e in zip(start, b.position.tuple, strict=True)]
        if not any(back):
            yield from ((*cell, box[1]) for cell in self._cells_in(box))
            return
        seen = set()
        for axis in collisions.axis_order(movement):
            if back[axis]:
                there = collisions.moved(box, *back)
                back[axis] = 0.0
                way = _around(there, collisions.moved(box, *back))
                for cell in self._cells_in(way):
                    if cell[:3] not in seen:
                        seen.add(cell[:3])
                        yield *cell, way[1]

    def _cells_in(self, box):
        """(x, y, z, state) for each cell that the box reaches into, or that it touches from below."""
        min_x, min_y, min_z, max_x, max_y, max_z = box
        for x in range(math.floor(min_x), math.floor(max_x) + 1):
            for y in range(math.floor(min_y), math.floor(max_y) + 1):
                for z in range(math.floor(min_z), math.floor(max_z) + 1):
                    yield x, y, z, self.grid.get_state(x, y, z)

    @staticmethod
    def slide_down_honey(b, x, y, z):
        """Honey on the side holds who falls along it. [HoneyBlock.entityInside]"""
        v = b.velocities
        falling = v.y / DRAG_VERTICAL + 0.08
        if b.on_ground or b.y > y + 0.9375 - 1e-7 or falling >= -0.08:
            return
        if max(abs(x + 0.5 - b.x), abs(z + 0.5 - b.z)) + 1e-7 <= 0.4375 + b.radius:
            return
        if falling < -0.13:
            v.x *= -SPEED_ON_HONEY / falling
            v.z *= -SPEED_ON_HONEY / falling
        v.y = (-SPEED_ON_HONEY - 0.08) * DRAG_VERTICAL
        b.fall_distance = 0.0

    def rise_in_bubbles(self, b, x, y, z, state):
        """[BubbleColumnBlock.entityInside], but the official code leaves out some columns at the edge."""
        v = b.velocities
        above = self.grid.get_state(x, y + 1, z)
        at_top = not above.collision and above.fluid == "empty"
        if state.properties["drag"] == "true":
            v.y = max(-0.9 if at_top else -0.3, v.y - 0.03)
        else:
            v.y = min(1.8, v.y + 0.1) if at_top else min(0.7, v.y + 0.06)
        if not at_top:
            b.fall_distance = 0.0

    # ---- fluids

    def _fluids_in(self, aabb):
        """Fluids that the player touches: place, state and the height of the surface above the feet."""
        box = collisions.deflated((*aabb.mins, *aabb.maxs), 0.001)
        for x, y, z, state in self._cells_in(box):
            if state.is_water or state.is_lava:
                top = y + self._surface(x, y, z, state)
                if top >= box[1]:
                    yield x, y, z, state, top - aabb.min_y

    def _surface(self, x, y, z, state):
        """How much of the block the fluid fills. [FlowingFluid.getHeight]"""
        above = self.grid.get_state(x, y + 1, z)
        is_full = above.is_water if state.is_water else above.is_lava
        return 1.0 if is_full else f32(state.fluid_height)

    def fluid_heights(self, aabb):
        """Depth of water and of lava. [EntityFluidInteraction.update]"""
        water = lava = 0.0
        for *_, state, height in self._fluids_in(aabb):
            if state.is_water:
                water = max(water, height)
            else:
                lava = max(lava, height)
        return water, lava

    def push_by_current(self, b, water, lava):
        """[EntityFluidInteraction.applyCurrentsTo]"""
        if not water and not lava:
            return
        push_x = push_y = push_z = 0.0
        for is_water, scale in ((True, CURRENT_WATER), (False, CURRENT_LAVA)):
            count, deepest = 0, 0.0
            total = (0.0, 0.0, 0.0)
            for x, y, z, state, height in self._fluids_in(b.aabb):
                if state.is_water == is_water:
                    deepest = max(deepest, height)
                    flow = self.flow(x, y, z, state)
                    if deepest < SHALLOW_LIQUID:
                        flow = [f * deepest for f in flow]
                    total = [t + f for t, f in zip(total, flow, strict=True)]
                    count += 1
            if _size_pow(total) >= NOTHING:
                push_x += total[0] * (1 / count) * scale
                push_y += total[1] * (1 / count) * scale
                push_z += total[2] * (1 / count) * scale
        v = b.velocities
        push = push_x, push_y, push_z
        x, z = v.x + push_x, v.z + push_z
        if x * x + z * z < 9e-6 and NOTHING < math.sqrt(_size_pow(push)) < CURRENT_MIN:
            push = [p * CURRENT_MIN for p in _normalized(*push)]
        b.velocities = Vector(v.x + push[0], v.y + push[1], v.z + push[2])

    def flow(self, x, y, z, state):
        """Direction in which the fluid flows. [FlowingFluid.getFlow]"""
        own = f32(state.fluid_height)
        flow_x = flow_z = 0.0
        for i, j in SIDES:
            side = self.grid.get_state(x + i, y, z + j)
            if side.fluid != "empty" and side.is_water != state.is_water:
                continue
            difference = 0.0
            if side.fluid_height > 0:
                difference = f32(own - f32(side.fluid_height))
            elif not _stops_flow(side):
                below = self.grid.get_state(x + i, y - 1, z + j)
                if below.fluid_height > 0 and below.is_water == state.is_water:
                    difference = f32(own - f32(f32(below.fluid_height) - FULL_FLUID))
            flow_x += i * difference
            flow_z += j * difference
        if state.is_falling_fluid and any(
                self._is_wall(x + i, y + k, z + j, i, j, state) for i, j in SIDES for k in (0, 1)):
            flow_x, _, flow_z = _normalized(flow_x, 0.0, flow_z)
            return _normalized(flow_x, -6.0, flow_z)
        return _normalized(flow_x, 0.0, flow_z)

    def _is_wall(self, x, y, z, dx, dz, fluid):
        """[FlowingFluid.isSolidFace]"""
        state = self.grid.get_state(x, y, z)
        if state.is_water and fluid.is_water or state.is_lava and fluid.is_lava:
            return False
        return state.name not in ("ice", "frosted_ice", "brittle_ice") and collisions.has_full_side(state, dx, dz)


SIDES = ((0, -1), (1, 0), (0, 1), (-1, 0))


@functools.cache
def _grip(friction):
    """How much of its speed the player gets on the ground."""
    friction = f32(friction)
    return f32(f32(0.21600002) / f32(f32(friction * friction) * friction))


@functools.cache
def _modified(friction, modifier):
    """[LivingEntity.computeModifiedFriction]"""
    return max(0.0, min(1.0, f32(1 - f32(f32(1 - f32(friction)) * f32(modifier)))))


@functools.cache
def _stops_flow(state):
    if state.is_sign or FLOW_STOPPED_BY.fullmatch(state.name):
        return True
    return bool(state.collision) and not FLOWN_OVER.fullmatch(state.name)


def _sink(speed, gravity, is_falling):
    """[LivingEntity.getFluidFallingAdjustedMovement]"""
    if gravity == 0:
        return speed
    if is_falling and abs(speed - 0.005) >= 0.003 and abs(speed - gravity / 16) < 0.003:
        return -0.003
    return speed - gravity / 16


def _accelerate(velocities, direction, acceleration):
    velocities.x += direction[0] * acceleration
    velocities.z += direction[1] * acceleration


def _clamp(value, limit):
    return max(-limit, min(limit, value))


def _size_pow(v):
    return v[0] * v[0] + v[1] * v[1] + v[2] * v[2]


def _normalized(x, y, z):
    """[Vec3.normalize]"""
    size = math.sqrt(x * x + y * y + z * z)
    return (0.0, 0.0, 0.0) if size < NOTHING else (x / size, y / size, z / size)


def _around(a, b):
    """The smallest box with both of them inside."""
    return tuple(min(p, q) if i < 3 else max(p, q) for i, (p, q) in enumerate(zip(a, b, strict=True)))

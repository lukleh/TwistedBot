"""Movement of the player, one tick at a time, the way Minecraft 26.4.1 does it.

The names in brackets are the methods of the official server that the code follows. The server repeats the
collisions and sends the bot back when they differ, so those have to be exact. Left out, because the bot avoids
them or never does them: swimming and sprinting, gliding, potion effects, and sliding down the side of honey.
"""

import math

from . import config, utils
from .axisbox import AABB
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
}

# Defaults of a player [Player.createAttributes]
ATTRIBUTES = {
    "movement_speed": 0.1,
    "gravity": 0.08,
    "jump_strength": 0.42,
    "step_height": 0.6,
    "sneaking_speed": 0.3,
    "movement_efficiency": 0.0,
    "water_movement_efficiency": 0.0,
}

INPUT_FACTOR = 0.98
DRAG_VERTICAL = 0.98
DRAG_AIR = 0.91
DRAG_WATER = 0.8
DRAG_LAVA = 0.5
ACCELERATION_AIR = 0.02
ACCELERATION_LIQUID = 0.02
JUMP_IN_LIQUID = 0.04
JUMP_OUT_OF_LIQUID = 0.3
JUMP_DELAY = 10  # ticks between jumps when the key is held
CLIMB_UP = 0.2
CLIMB_MAX = 0.15
SHALLOW_LIQUID = 0.4
CURRENT_WATER = 0.014
CURRENT_LAVA = 0.0023333333333333335
CURRENT_MIN = 0.0045
FULL_FLUID = 8 / 9
MIN_SPEED = 0.003
EPSILON = 1e-7


class BotObject:
    """Body of the bot: where it is, how it moves and which keys are pressed."""

    def __init__(self):
        self.velocities = Vector(0.0, 0.0, 0.0)
        self.yaw = 0.0
        self.pitch = 0.0
        self.on_ground = False
        self.is_collided_horizontally = False
        self.attributes = dict(ATTRIBUTES)
        self.stuck_speed = None  # set by a cobweb and such, slows down the next move
        self.jump_delay = 0
        # keys for the next tick
        self.direction = utils.Vector2D(0, 0)  # unit vector, or zero
        self.is_jumping = False
        self.is_sneaking = False
        self.hold_position_flag = True
        self.set_xyz(0.0, 0.0, 0.0)

    def set_xyz(self, x, y, z):
        self.x = x
        self.y = y
        self.z = z
        self.aabb = AABB.from_player_coords(self.position)

    @property
    def position(self):
        return Vector(self.x, self.y, self.z)

    @property
    def position_eyelevel(self):
        eyelevel = config.PLAYER_SNEAKING_EYELEVEL if self.is_sneaking else config.PLAYER_EYELEVEL
        return Vector(self.x, self.y + eyelevel, self.z)


class Physics:
    def __init__(self, grid):
        self.grid = grid

    def tick(self, b):
        """[LivingEntity.aiStep]"""
        water, lava = self.fluid_heights(b.aabb)
        self.push_by_current(b, water, lava)
        if b.jump_delay > 0:
            b.jump_delay -= 1
        v = b.velocities
        if math.hypot(v.x, v.z) < MIN_SPEED:
            v.x = v.z = 0.0
        if abs(v.y) < MIN_SPEED:
            v.y = 0.0
        self.jump(b, max(water, lava))
        factor = INPUT_FACTOR * (b.attributes["sneaking_speed"] if b.is_sneaking else 1.0)
        direction = Vector(b.direction.x * factor, 0, b.direction.z * factor)
        if water > 0:
            self.travel_in_water(b, direction)
        elif lava > 0:
            self.travel_in_lava(b, direction, lava)
        else:
            self.travel_in_air(b, direction)
        self.apply_effects_from_blocks(b)

    # ---- travelling

    def jump(self, b, liquid_height):
        if not b.is_jumping:
            b.jump_delay = 0
        elif liquid_height > (SHALLOW_LIQUID if b.on_ground else 0.0):
            b.velocities.y += JUMP_IN_LIQUID
        elif b.on_ground and b.jump_delay == 0:
            factor = self._feet_state(b).jump_factor
            if factor == 1:
                factor = self.state_below(b).jump_factor
            b.velocities.y = max(b.attributes["jump_strength"] * factor, b.velocities.y)
            b.jump_delay = JUMP_DELAY

    @staticmethod
    def acceleration_in_air(b, friction):
        """[LivingEntity.getFrictionInfluencedSpeed]"""
        if not b.on_ground:
            return ACCELERATION_AIR
        return b.attributes["movement_speed"] * (0.216 / friction ** 3 if friction > 0.6 else 1)

    def acceleration(self, b):
        """How much the keys can change the speed in one tick."""
        if any(self.fluid_heights(b.aabb)):
            return ACCELERATION_LIQUID
        return self.acceleration_in_air(b, self.state_below(b).friction)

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
        friction = self.state_below(b).friction if b.on_ground else 1.0
        _accelerate(b.velocities, direction, self.acceleration_in_air(b, friction))
        if self.is_on_ladder(b):
            v = b.velocities
            v.x = _clamp(v.x, CLIMB_MAX)
            v.z = _clamp(v.z, CLIMB_MAX)
            v.y = max(v.y, -CLIMB_MAX)
            if v.y < 0 and b.is_sneaking and self._feet_state(b).name != "scaffolding":
                v.y = 0.0
        self.move(b)
        v = b.velocities
        if (b.is_collided_horizontally or b.is_jumping) and self.is_on_ladder(b):
            v.y = CLIMB_UP
        v.y = (v.y - b.attributes["gravity"]) * DRAG_VERTICAL
        v.x *= friction * DRAG_AIR
        v.z *= friction * DRAG_AIR

    def travel_in_water(self, b, direction):
        """[LivingEntity.travelInWater]"""
        start_y = b.y
        drag, acceleration = DRAG_WATER, ACCELERATION_LIQUID
        efficiency = b.attributes["water_movement_efficiency"] * (1.0 if b.on_ground else 0.5)
        drag += (0.546 - drag) * efficiency
        acceleration += (b.attributes["movement_speed"] - acceleration) * efficiency
        _accelerate(b.velocities, direction, acceleration)
        self.move(b)
        v = b.velocities
        if b.is_collided_horizontally and self.is_on_ladder(b):
            v.y = CLIMB_UP
        v.x *= drag
        v.y = v.y * DRAG_WATER - b.attributes["gravity"] / 16
        v.z *= drag
        self.jump_out_of_liquid(b, start_y)

    def travel_in_lava(self, b, direction, height):
        """[LivingEntity.travelInLava]"""
        start_y = b.y
        _accelerate(b.velocities, direction, ACCELERATION_LIQUID)
        self.move(b)
        v = b.velocities
        gravity = b.attributes["gravity"]
        v.x *= DRAG_LAVA
        v.y = v.y * DRAG_LAVA if height > SHALLOW_LIQUID else v.y * DRAG_WATER - gravity / 16
        v.z *= DRAG_LAVA
        v.y -= gravity / 4
        self.jump_out_of_liquid(b, start_y)

    def jump_out_of_liquid(self, b, start_y):
        """[LivingEntity.jumpOutOfFluid]"""
        if not (b.is_jumping and b.is_collided_horizontally):
            return
        v = b.velocities
        bb = b.aabb.offset(v.x, v.y + 0.6 - b.y + start_y, v.z)
        if self.grid.is_free(bb) and not self.grid.is_any_liquid(bb):
            v.y = JUMP_OUT_OF_LIQUID

    # ---- collisions

    def move(self, b):
        """[Entity.move]"""
        v = b.velocities
        wanted = v.copy()
        if b.stuck_speed is not None:
            horizontal, vertical = b.stuck_speed
            wanted = Vector(v.x * horizontal, v.y * vertical, v.z * horizontal)
            v.x = v.y = v.z = 0.0
            b.stuck_speed = None
        if b.is_sneaking:
            self.back_off_from_edge(b, wanted)
        done = self.collide(b, wanted)
        b.set_xyz(b.x + done.x, b.y + done.y, b.z + done.z)
        blocked_x = abs(wanted.x - done.x) >= 1e-5
        blocked_z = abs(wanted.z - done.z) >= 1e-5
        blocked_y = wanted.y != done.y
        b.is_collided_horizontally = blocked_x or blocked_z
        b.on_ground = blocked_y and wanted.y < 0
        if blocked_x:
            v.x = 0.0
        if blocked_z:
            v.z = 0.0
        if blocked_y:
            v.y = self._bounce(b, done.y) if b.on_ground else 0.0
        factor = self.speed_factor(b)
        v.x *= factor
        v.z *= factor

    def _bounce(self, b, moved_y):
        """[Entity.restituteMovementAfterCollisions]"""
        v = b.velocities
        gravity = b.attributes["gravity"]
        name = self.state_below(b, 0.2).name
        bounciness = 1.0 if name == "slime_block" else 0.75 if name.endswith("_bed") or name == "shelf_mushroom" else 0
        if b.is_sneaking or not bounciness or -v.y <= gravity:
            return 0.0
        t = moved_y / v.y
        return (t * gravity - v.y) * (1 + (DRAG_VERTICAL - 1) * t) * bounciness

    def collide(self, b, wanted):
        """How far the bot gets, with the step up to a slab or stairs. [Entity.collide]"""
        shapes = self.grid.collision_aabbs_in(b.aabb.extend_to(*wanted.tuple))
        done = _sweep(b.aabb, wanted, shapes)
        hit_ground = done.y != wanted.y and wanted.y < 0
        step_height = b.attributes["step_height"]
        if not (hit_ground or b.on_ground) or (done.x == wanted.x and done.z == wanted.z):
            return done
        base = b.aabb.offset(dy=done.y) if hit_ground else b.aabb
        region = base.extend_to(wanted.x, step_height, wanted.z)
        if not hit_ground:
            region = region.extend_to(dy=-1e-5)
        shapes = self.grid.collision_aabbs_in(region)
        heights = {edge - base.min_y for box in shapes for edge in (box.min_y, box.max_y)}
        for height in sorted(heights):
            if not 0 <= height <= step_height + EPSILON or abs(height - done.y) < EPSILON:
                continue
            step = _sweep(base, Vector(wanted.x, height, wanted.z), shapes)
            if step.x ** 2 + step.z ** 2 > done.x ** 2 + done.z ** 2:
                return Vector(step.x, step.y + base.min_y - b.aabb.min_y, step.z)
        return done

    def back_off_from_edge(self, b, wanted):
        """A sneaking player does not fall off. [Player.maybeBackOffFromEdge]"""
        step_height = b.attributes["step_height"]
        if wanted.y > 0 or not (b.on_ground or not self._can_fall(b, 0, 0, step_height)):
            return
        while wanted.x and self._can_fall(b, wanted.x, 0, step_height):
            wanted.x = _shrink(wanted.x)
        while wanted.z and self._can_fall(b, 0, wanted.z, step_height):
            wanted.z = _shrink(wanted.z)
        while wanted.x and wanted.z and self._can_fall(b, wanted.x, wanted.z, step_height):
            wanted.x = _shrink(wanted.x)
            wanted.z = _shrink(wanted.z)

    def _can_fall(self, b, dx, dz, height):
        bb = b.aabb
        return self.grid.is_free(AABB(bb.min_x + dx, bb.min_y - height, bb.min_z + dz,
                                      bb.max_x + dx, bb.min_y, bb.max_z + dz))

    # ---- blocks around

    def _feet_state(self, b):
        return self.grid.get_state(utils.grid_shift(b.x), utils.grid_shift(b.y), utils.grid_shift(b.z))

    def state_below(self, b, distance=0.500001):
        """The block that carries the bot, which is not the one under its middle at an edge. [Entity.getOnPos]"""
        x, z = utils.grid_shift(b.x), utils.grid_shift(b.z)
        y = utils.grid_shift(b.y - distance)
        if b.on_ground:
            bb = b.aabb
            slab = AABB(bb.min_x, bb.min_y - 1e-3, bb.min_z, bb.max_x, bb.min_y, bb.max_z)
            carrying = [blk for blk in self.grid.blocks_in_aabb(slab.extend_to(dy=-0.5))
                        if any(AABB(*box).offset(blk.x, blk.y, blk.z).collides(slab) for box in blk.state.collision)]
            if carrying:
                best = min(carrying, key=lambda blk: (blk.coords.offset(0.5, 0.5, 0.5) - b.position).size_pow)
                x, z = best.x, best.z
                if best.state.collision and max(box[4] for box in best.state.collision) > 1:  # fences and walls
                    y = best.y
        return self.grid.get_state(x, y, z)

    def speed_factor(self, b):
        """[Entity.getBlockSpeedFactor]"""
        feet = self._feet_state(b)
        factor = feet.speed_factor
        if factor == 1 and feet.name not in ("water", "bubble_column"):
            factor = self.state_below(b).speed_factor
        return factor + (1 - factor) * b.attributes["movement_efficiency"]

    def is_on_ladder(self, b):
        """[LivingEntity.onClimbable]"""
        state = self._feet_state(b)
        if state.is_climbable:
            return True
        if state.name.endswith("_trapdoor") and state.properties["open"] == "true":
            below = self.grid.get_state(utils.grid_shift(b.x), utils.grid_shift(b.y) - 1, utils.grid_shift(b.z))
            return below.name == "ladder" and below.properties["facing"] == state.properties["facing"]
        return False

    def apply_effects_from_blocks(self, b):
        """[Entity.applyEffectsFromBlocks]"""
        v = b.velocities
        if b.on_ground and abs(v.y) < 0.1 and not b.is_sneaking and self.state_below(b, 0.2).name == "slime_block":
            v.x *= 0.4 + 0.2 * abs(v.y)
            v.z *= 0.4 + 0.2 * abs(v.y)
        for blk in self.grid.blocks_in_aabb(b.aabb.expand(-1e-5, -1e-5, -1e-5)):
            if blk.state.stuck_speed is not None:
                b.stuck_speed = blk.state.stuck_speed
            elif blk.state.name == "bubble_column":
                at_top = self.grid.get_state(blk.x, blk.y + 1, blk.z).is_air
                if blk.state.properties["drag"] == "true":
                    v.y = max(-0.9 if at_top else -0.3, v.y - 0.03)
                else:
                    v.y = min(1.8, v.y + 0.1) if at_top else min(0.7, v.y + 0.06)

    # ---- fluids

    def _fluids_in(self, aabb):
        """Fluid blocks that the player touches, with the height of the surface above the feet."""
        bb = aabb.expand(-0.001, -0.001, -0.001)
        for blk in self.grid.blocks_in_aabb(bb):
            if blk.state.is_water or blk.state.is_lava:
                top = blk.y + self.grid.fluid_height(blk)
                if top >= bb.min_y:
                    yield blk, top - aabb.min_y

    def fluid_heights(self, aabb):
        """Depth of water and of lava. [EntityFluidInteraction]"""
        water = lava = 0.0
        for blk, height in self._fluids_in(aabb):
            if blk.state.is_water:
                water = max(water, height)
            else:
                lava = max(lava, height)
        return water, lava

    def push_by_current(self, b, water, lava):
        if not water and not lava:
            return
        push = Vector(0.0, 0.0, 0.0)
        for is_water, scale in ((True, CURRENT_WATER), (False, CURRENT_LAVA)):
            flows = []
            deepest = 0.0
            for blk, height in self._fluids_in(b.aabb):
                if blk.state.is_water == is_water:
                    deepest = max(deepest, height)
                    flow = self.flow(blk)
                    flows.append(flow * deepest if deepest < SHALLOW_LIQUID else flow)
            total = sum(flows, Vector(0.0, 0.0, 0.0))
            if total.size_pow >= 1e-5:
                push = push + total * (scale / len(flows))
        v = b.velocities
        if math.hypot(v.x + push.x, v.z + push.z) < MIN_SPEED and 1e-5 < push.size < CURRENT_MIN:
            push.normalize()
            push = push * CURRENT_MIN
        b.velocities = v + push

    def flow(self, blk):
        """Direction in which the fluid flows. [FlowingFluid.getFlow]"""
        own = blk.state.fluid_height
        flow = Vector(0.0, 0.0, 0.0)
        for i, j in utils.cross:
            side = self.grid.get_state(blk.x + i, blk.y, blk.z + j)
            if side.fluid != "empty" and side.is_water != blk.state.is_water:
                continue
            difference = 0.0
            if side.fluid_height > 0:
                difference = own - side.fluid_height
            elif not side.collision and not side.is_sign:
                below = self.grid.get_state(blk.x + i, blk.y - 1, blk.z + j)
                if below.fluid_height > 0 and below.is_water == blk.state.is_water:
                    difference = own - (below.fluid_height - FULL_FLUID)
            flow = flow + Vector(i, 0, j) * difference
        if blk.state.is_falling_fluid and any(
                self._is_wall(blk.x + i, blk.y + k, blk.z + j) for i, j in utils.cross for k in (0, 1)):
            flow.normalize()
            flow.y -= 6.0
        flow.normalize()
        return flow

    def _is_wall(self, x, y, z):
        state = self.grid.get_state(x, y, z)
        return state.collision == [(0, 0, 0, 1, 1, 1)] and not state.name.endswith("ice")


def _accelerate(velocities, direction, acceleration):
    velocities.x += direction.x * acceleration
    velocities.z += direction.z * acceleration


def _clamp(value, limit):
    return max(-limit, min(limit, value))


def _shrink(value):
    return 0.0 if abs(value) <= 0.05 else value - math.copysign(0.05, value)


def _sweep(bb, wanted, shapes):
    """Move the box along the axes one after another. [Entity.collideWithShapes]"""
    order = (1, 2, 0) if abs(wanted.x) < abs(wanted.z) else (1, 0, 2)
    done = [0.0, 0.0, 0.0]
    for axis in order:
        d = wanted.tuple[axis]
        if d == 0:
            continue
        moved = bb.offset(*done)
        for box in shapes:
            d = _clip(moved, box, d, axis)
        done[axis] = d
    return Vector(*done)


def _clip(bb, box, d, axis):
    if abs(d) < EPSILON:
        return 0.0
    for i in range(3):
        if i != axis and (bb.maxs[i] - EPSILON <= box.mins[i] or bb.mins[i] + EPSILON >= box.maxs[i]):
            return d
    if d > 0:
        gap = box.mins[axis] - bb.maxs[axis]
        return min(d, gap) if gap >= -EPSILON else d
    gap = box.maxs[axis] - bb.mins[axis]
    return max(d, gap) if gap <= EPSILON else d

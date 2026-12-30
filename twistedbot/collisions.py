"""Collisions of the player with blocks, exactly as Minecraft 26.4.1 computes them.

The names in brackets are the methods of the official server that the code follows. A box is a tuple
(min x, min y, min z, max x, max y, max z). A shape is the list of boxes of one block. It matters which boxes belong
together, and in which order the blocks come, because a movement that gets shorter than EPSILON at one of them
stops completely at the next one.
"""

import functools
import struct
from math import floor

EPSILON = 1e-7
ABOVE = 9.999999747378752e-06  # float 1e-5

_float = struct.Struct("f")
_SCAFFOLDING_BOTTOM = [(0, 0, 0, 1, 0.125, 1)]


def f32(value):
    """What is left of the number in a float of Java."""
    return _float.unpack(_float.pack(value))[0]


def shape_of(state, y, feet_y, is_sneaking):
    """Boxes of a block at the height y for a player with the feet at feet_y. [BlockState.getCollisionShape]"""
    if state.name != "scaffolding":
        return state.collision
    # [ScaffoldingBlock.getCollisionShape] solid only for who stands on it, and does not want to go down
    if feet_y > y + 1 - ABOVE and not is_sneaking:
        return state.collision
    if state.properties["bottom"] == "true" and state.properties["distance"] != "0" and feet_y > y - ABOVE:
        return _SCAFFOLDING_BOTTOM
    return []


def _shapes_with_places(grid, box, feet_y, is_sneaking):
    """(place, state, shape) of the blocks that reach into the box. [BlockCollisions.computeNext]"""
    min_x, min_y, min_z, max_x, max_y, max_z = box
    first_x, last_x = floor(min_x - EPSILON), floor(max_x + EPSILON)
    first_y, last_y = floor(min_y - EPSILON), floor(max_y + EPSILON)
    is_empty = min(max_x - min_x, max_y - min_y, max_z - min_z) < EPSILON  # but not for full blocks [Shapes.create]
    get_state = grid.get_state
    for z in range(floor(min_z - EPSILON), floor(max_z + EPSILON) + 1):
        for y in range(first_y - 1, last_y + 1):
            for x in range(first_x, last_x + 1):
                state = get_state(x, y, z)
                if not state.collision or y < first_y and state.height <= 1:
                    continue
                if state.is_full:
                    if min_x < x + 1 and max_x > x and min_y < y + 1 and max_y > y and min_z < z + 1 and max_z > z:
                        yield (x, y, z), state, [(x, y, z, x + 1, y + 1, z + 1)]
                    continue
                if is_empty:
                    continue
                shape = [(a + x, b + y, c + z, d + x, e + y, f + z)
                         for a, b, c, d, e, f in shape_of(state, y, feet_y, is_sneaking)]
                for a, b, c, d, e, f in shape:
                    if (min_x < d - EPSILON and max_x > a + EPSILON and min_y < e - EPSILON and max_y > b + EPSILON
                            and min_z < f - EPSILON and max_z > c + EPSILON):
                        yield (x, y, z), state, shape
                        break


def is_free(grid, box, feet_y, is_sneaking):
    """[CollisionGetter.noCollision]"""
    return next(_shapes_with_places(grid, box, feet_y, is_sneaking), None) is None


def supporting_block(grid, box, position, is_sneaking):
    """The nearest of the blocks that reach into the box, None without any. [CollisionGetter.findSupportingBlock]"""
    best = None
    for (x, y, z), *_ in _shapes_with_places(grid, box, position[1], is_sneaking):
        dx, dy, dz = x + 0.5 - position[0], y + 0.5 - position[1], z + 0.5 - position[2]
        distance = dx * dx + dy * dy + dz * dz  # not ** 2, which rounds differently and decides ties
        if best is None or (-distance, y, z, x) > best:
            best = -distance, y, z, x
    return best and (best[3], best[1], best[2])


def extended(box, dx, dy, dz):
    """[AABB.expandTowards]"""
    min_x, min_y, min_z, max_x, max_y, max_z = box
    return (min_x + dx if dx < 0 else min_x, min_y + dy if dy < 0 else min_y, min_z + dz if dz < 0 else min_z,
            max_x + dx if dx > 0 else max_x, max_y + dy if dy > 0 else max_y, max_z + dz if dz > 0 else max_z)


def moved(box, dx, dy, dz):
    min_x, min_y, min_z, max_x, max_y, max_z = box
    return min_x + dx, min_y + dy, min_z + dz, max_x + dx, max_y + dy, max_z + dz


def deflated(box, d):
    min_x, min_y, min_z, max_x, max_y, max_z = box
    return min_x + d, min_y + d, min_z + d, max_x - d, max_y - d, max_z - d


def axis_order(movement):
    """[Direction.axisStepOrder]"""
    return (1, 2, 0) if abs(movement[0]) < abs(movement[2]) else (1, 0, 2)


def sweep(movement, box, shapes):
    """How far the box gets along the axes, one after another. [Entity.collideWithShapes]"""
    if not shapes:
        return movement
    done = [0.0, 0.0, 0.0]
    for axis in axis_order(movement):
        if movement[axis] != 0:
            done[axis] = _collide(axis, moved(box, *done), shapes, movement[axis])
    return tuple(done)


def _collide(axis, box, shapes, d):
    """[Shapes.collide, VoxelShape.collideX]"""
    i, j = (axis + 1) % 3, (axis + 2) % 3
    low_i, high_i = box[i] + EPSILON, box[i + 3] - EPSILON
    low_j, high_j = box[j] + EPSILON, box[j + 3] - EPSILON
    for shape in shapes:
        if -EPSILON < d < EPSILON:
            return 0.0
        for other in shape:
            if high_i < other[i] or low_i >= other[i + 3] or high_j < other[j] or low_j >= other[j + 3]:
                continue
            if d > 0:
                gap = other[axis] - box[axis + 3]
                if -EPSILON <= gap < d:
                    d = gap
            else:
                gap = other[axis + 3] - box[axis]
                if EPSILON >= gap > d:
                    d = gap
    return d


def collide(grid, box, movement, step_height, on_ground, is_sneaking):
    """How far the player gets, with a step up to a slab or stairs. [Entity.collide]"""
    feet_y = box[1]
    shapes = [shape for *_, shape in _shapes_with_places(grid, extended(box, *movement), feet_y, is_sneaking)]
    done = sweep(movement, box, shapes)
    hit_ground = done[1] != movement[1] and movement[1] < 0
    if step_height <= 0 or not (hit_ground or on_ground) or (done[0] == movement[0] and done[2] == movement[2]):
        return done
    base = moved(box, 0.0, done[1], 0.0) if hit_ground else box
    region = extended(base, movement[0], step_height, movement[2])
    if not hit_ground:
        region = extended(region, 0.0, -ABOVE, 0.0)
    found = list(_shapes_with_places(grid, region, feet_y, is_sneaking))
    shapes = [shape for *_, shape in found]
    reached = done[0] * done[0] + done[2] * done[2]
    for height in _step_heights(base[1], found, step_height, f32(done[1])):
        step = sweep((movement[0], height, movement[2]), base, shapes)
        if step[0] * step[0] + step[2] * step[2] > reached:
            return step[0], step[1] - (box[1] - base[1]), step[2]
    return done


def _step_heights(feet_y, found, highest, done):
    """Heights to try, from the lowest. [Entity.collectCandidateStepUpHeights]"""
    levels = {y + level for (_, y, _), state, _ in found for level in _levels(state)}
    return sorted({height for level in levels if 0 <= (height := f32(level - feet_y)) <= highest and height != done})


@functools.cache
def _levels(state):
    """Heights at which the official code cuts the shape, more than the edges of its boxes. [VoxelShape.getCoords]

    A box that fits into a grid of halves, quarters or eighths brings all the levels of that grid. [Shapes.create]
    """
    if state.name.endswith("anvil"):  # made of boxes that are larger than the ones in the data
        return {0, 0.25, 0.3125, 0.5, 0.625, 0.75, 1}
    levels = set()
    for box in state.collision:
        parts = [_parts(box[axis], box[axis + 3]) for axis in range(3)]
        levels.update((box[1], box[4]) if None in parts else (i / parts[1] for i in range(parts[1] + 1)))
    return levels


def _parts(low, high):
    """How many equal parts of a block are enough for both edges, None when 8 are not. [Shapes.findBits]"""
    if 0 <= low and high <= 1:
        return next((n for n in (1, 2, 4, 8) if (low * n).is_integer() and (high * n).is_integer()), None)


@functools.cache
def has_full_side(state, dx, dz):
    """Whether the whole side in the direction is solid. [BlockState.isFaceSturdy]"""
    if state.name in ("soul_sand", "mud", "honey_block") or state.name == "snow" and state.properties["layers"] == "8":
        return True
    if state.name.endswith("_leaves") or state.name == "chorus_flower":
        return False
    axis, along = (0, 2) if dx else (2, 0)
    boxes = [b for b in state.collision if (b[axis + 3] >= 1 if dx + dz > 0 else b[axis] <= 0)]
    cuts_along = sorted({0, 1, *(b[along] for b in boxes), *(b[along + 3] for b in boxes)})
    cuts_up = sorted({0, 1, *(b[1] for b in boxes), *(b[4] for b in boxes)})
    return all(any(b[along] <= p and b[along + 3] >= q and b[1] <= r and b[4] >= s for b in boxes)
               for p, q in zip(cuts_along, cuts_along[1:], strict=False) if p >= 0 and q <= 1
               for r, s in zip(cuts_up, cuts_up[1:], strict=False) if r >= 0 and s <= 1)

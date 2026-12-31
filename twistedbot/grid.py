"""Blocks of one dimension that the server has sent, and questions about them."""

import contextlib
import math

from . import blocks, fops, logbot, utils
from .axisbox import AABB
from .fops import TOLERANCE

log = logbot.getlogger("GRID")

MAX_BOX_HEIGHT = 1.5  # fences and walls reach into the block above them


class Block:
    """A block state at a place."""

    def __init__(self, x, y, z, state):
        self.x = x
        self.y = y
        self.z = z
        self.state = state

    def __repr__(self):
        return f"{self.name} at {self.coords}"

    @property
    def coords(self):
        return utils.Vector(self.x, self.y, self.z)

    @property
    def name(self):
        return self.state.name.replace("_", " ")


class Grid:
    def __init__(self):
        self.chunks = {}
        self.watches = []
        self.areas = None  # the graph for long ways, when somebody has asked for it
        self.kept = []  # also dicts by coordinates; of these only a change takes a block out, not a chunk that has gone

    def is_loaded(self, x, z):
        return (x >> 4, z >> 4) in self.chunks

    def load_chunk(self, chunk):
        self.forget_chunk(chunk.x, chunk.z)
        self.chunks[chunk.x, chunk.z] = chunk
        if self.areas is not None:
            self.areas.on_chunk(chunk.x, chunk.z)

    def unload_chunk(self, x, z):
        self.forget_chunk(x, z)
        self.chunks.pop((x, z), None)
        if self.areas is not None:
            self.areas.on_chunk(x, z)

    def get_state(self, x, y, z):
        chunk = self.chunks.get((x >> 4, z >> 4))
        return blocks.UNKNOWN if chunk is None else blocks.state(chunk.get(x, y, z))

    def get_block(self, x, y, z):
        return Block(x, y, z, self.get_state(x, y, z))

    def change_block(self, x, y, z, state_id):
        chunk = self.chunks.get((x >> 4, z >> 4))
        if chunk is None:
            return
        if (self.watches or self.kept) and chunk.get(x, y, z) != state_id:
            coords = utils.Vector(x, y, z)
            for places in [*self.watched_places(), *self.kept]:
                places.pop(coords, None)
        if self.areas is not None:
            self.areas.on_change(x, y, z)
        chunk.set(x, y, z, state_id)

    @contextlib.contextmanager
    def watching(self):
        """A list for dicts by coordinates. The grid removes from them every block that changes, or that the bot does
        not see any more. What is still there has been the same all the time, not only the same again."""
        watched = []
        self.watches.append(watched)
        try:
            yield watched
        finally:
            self.watches = [other for other in self.watches if other is not watched]

    def watched_places(self):
        return [places for watched in self.watches for places in watched]

    def forget_chunk(self, x, z):
        for places in self.watched_places():
            for coords in [c for c in places if (c.x >> 4, c.z >> 4) == (x, z)]:
                del places[coords]

    def blocks_in_aabb(self, bb):
        """Blocks whose cell the box overlaps; touching its side is not enough."""
        for x in _cells(bb.min_x, bb.max_x):
            for y in _cells(bb.min_y, bb.max_y):
                for z in _cells(bb.min_z, bb.max_z):
                    yield self.get_block(x, y, z)

    def collision_aabbs_in(self, bb):
        """Collision boxes of all the blocks that can reach into the box."""
        out = []
        for blk in self.blocks_in_aabb(bb.extend_to(dy=1 - MAX_BOX_HEIGHT)):
            for box in blk.state.collision:
                out.append(AABB(*box).offset(blk.x, blk.y, blk.z))
        return out

    def is_free(self, bb, opens_doors=False, get_state=None):
        """The same as that nothing of collision_aabbs_in collides with it, except for closed doors when it opens them.
        The search for a way spends most of its time here, so it makes no objects, and it has a quicker get_state."""
        get_state = get_state or self.get_state
        low_x, low_y, low_z = bb.min_x + TOLERANCE, bb.min_y + TOLERANCE, bb.min_z + TOLERANCE
        high_x, high_y, high_z = bb.max_x - TOLERANCE, bb.max_y - TOLERANCE, bb.max_z - TOLERANCE
        heights = _cells(bb.min_y + 1 - MAX_BOX_HEIGHT, bb.max_y)
        for x in _cells(bb.min_x, bb.max_x):
            for z in _cells(bb.min_z, bb.max_z):
                for y in heights:
                    state = get_state(x, y, z)
                    for x0, y0, z0, x1, y1, z1 in state.passage if opens_doors else state.collision:
                        if (y1 + y > low_y and y0 + y < high_y and x1 + x > low_x and x0 + x < high_x
                                and z1 + z > low_z and z0 + z < high_z):
                            return False
        return True

    def aabb_in_complete_chunks(self, bb):
        return all(self.is_loaded(x, z)
                   for x in _cells(bb.min_x, bb.max_x) for z in _cells(bb.min_z, bb.max_z))

    def standing_on(self, bb):
        """Coordinates of the cell with the feet of a standing, climbing or swimming player; None in the air."""
        center = utils.Vector(bb.gridpos_x, utils.grid_shift(bb.min_y + TOLERANCE), bb.gridpos_z)
        best = None
        for box in self.collision_aabbs_in(bb.extend_to(dy=-0.01)):
            if not fops.eq(box.max_y, bb.min_y) or not box.collides(bb.offset(dy=-0.01)):
                continue
            x, z = utils.grid_shift(box.min_x), utils.grid_shift(box.min_z)
            if (x, z) == (center.x, center.z):
                return center
            if best is None:
                best = utils.Vector(x, center.y, z)
        if best is not None:
            return best
        state = self.get_state(center.x, center.y, center.z)
        return center if state.is_climbable or state.is_water else None

    def raycast_to_block(self, position, direction, max_distance=40, sees_through_plants=False):
        """The first block that the ray hits, None when there is none in the distance. A click hits grass and torches
        too, but mobs see through everything that does not stop them."""
        origin = position.tuple
        step = direction.tuple
        cell = [utils.grid_shift(c) for c in origin]
        advance = [int(math.copysign(1, d)) for d in step]
        per_cell = [abs(1 / d) if d else math.inf for d in step]
        next_border = [
            math.inf if not d else (c + (1 if d > 0 else 0) - o) / d for c, d, o in zip(cell, step, origin, strict=True)
        ]
        travelled = 0
        while travelled <= max_distance:
            state = self.get_state(*cell)
            if state is blocks.UNKNOWN:
                return None
            boxes = state.collision if sees_through_plants else state.outline
            if any(_ray_hits(origin, step, box, cell) for box in boxes):
                return Block(*cell, state)
            axis = next_border.index(min(next_border))
            travelled = next_border[axis]
            next_border[axis] += per_cell[axis]
            cell[axis] += advance[axis]
        return None


def _cells(low, high):
    first = utils.grid_shift(low + TOLERANCE)
    return range(first, max(first + 1, math.ceil(high - TOLERANCE)))


def _ray_hits(origin, direction, box, cell):
    enter, leave = 0.0, math.inf
    for i in range(3):
        low, high = box[i] + cell[i] - origin[i], box[i + 3] + cell[i] - origin[i]
        if direction[i] == 0:
            if low > 0 or high < 0:
                return False
            continue
        near, far = sorted((low / direction[i], high / direction[i]))
        enter, leave = max(enter, near), min(leave, far)
    return enter <= leave

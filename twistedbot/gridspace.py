"""Where the bot can stand and between which cells it can move. It opens the doors on its way."""

import math

from . import config, fops, utils
from .axisbox import AABB

# The bot walks through the middle of blocks, so only this part of a block has to be free.
NEAR = 0.5 - config.PLAYER_RADIUS
FAR = 0.5 + config.PLAYER_RADIUS

THIN = 0.25  # width of the post of a fence
MAX_FALL = 3
SAFE_FOR_FARMLAND = 0.5  # blocks to fall; from higher it can turn into dirt, and the crop is lost
SLIPPERY = 0.6  # friction of ordinary blocks; the bot slides on those that have more


def top_of(state, is_post_floor=False):
    """Height of the collision shape under the feet of someone in the middle of the block, None when it is free.

    Infinite for a thin post, such as a lightning rod or a brewing stand. The bot would slip from it when it jumps
    there, so it can only be a floor for the bot that already stands on it. Lower ones, such as a lantern, are
    stepped over.
    """
    boxes = [
        box for box in state.collision
        if fops.lt(box[0], FAR) and fops.gt(box[3], NEAR) and fops.lt(box[2], FAR) and fops.gt(box[5], NEAR)
    ]
    if not boxes:
        return None
    top = max(box[4] for box in boxes)
    is_wide = any(box[4] == top and max(box[3] - box[0], box[5] - box[2]) > THIN for box in boxes)
    return top if is_wide or is_post_floor or fops.lte(top, config.STEP_HEIGHT) else math.inf


class NodeState:
    """The bot with its feet in the cell x, y, z. At the start it is already there, whatever it stands on."""

    def __init__(self, space, x, y, z, is_start=False):
        self.x = x
        self.y = y
        self.z = z
        self.coords = utils.Vector(x, y, z)
        self.center_x = x + 0.5
        self.center_z = z + 0.5
        below, self.block, above = (space.block_at(x, y + i, z) for i in (-1, 0, 1))
        self.can_hold = self.block.is_water or self.block.is_climbable
        floor = self._floor(top_of(below, is_start), top_of(self.block, is_start))
        self.platform_y = y if floor is None else floor
        harmful = self.block.is_harmful or above.is_harmful or (floor is not None and below.is_harmful)
        self.can_be = (
            not harmful  # so it is not unknown either
            and (floor is not None or self.can_hold or is_start)  # in the air it does not matter
            and space.is_free(AABB(x + NEAR, self.platform_y, z + NEAR,
                                   x + FAR, self.platform_y + config.PLAYER_HEIGHT, z + FAR))
        )
        self.can_stand = self.can_be and floor is not None
        jump_factor = below.jump_factor if self.block.jump_factor == 1 else self.block.jump_factor
        self.max_rise = config.MAX_JUMP_HEIGHT if jump_factor == 1 else config.STEP_HEIGHT  # honey holds the bot
        self.is_slippery = max(below.friction, self.block.friction) > SLIPPERY

    def _floor(self, top_below, top_here):
        if top_here is not None:  # a slab, a carpet, soul sand...
            return self.y + top_here if top_here < 1 else None
        if top_below is not None and 1 <= top_below < math.inf:  # more than 1 for fences and walls
            return self.y + top_below - 1
        return None

    def __repr__(self):
        return f"{'ON' if self.can_stand else 'IN'} {self.coords} {self.block}"

    @property
    def is_reachable(self):
        return self.can_stand or (self.can_be and self.can_hold)

    def vertical_center_in(self, center):
        return self._contains(center.x, center.z)

    def base_in(self, bb):
        return self._contains(bb.min_x, bb.min_z) and self._contains(bb.max_x, bb.max_z)

    def _contains(self, x, z):
        return (fops.lte(self.x, x) and fops.lte(x, self.x + 1)
                and fops.lte(self.z, z) and fops.lte(z, self.z + 1))

    def touch_platform(self, position):
        if self.can_stand and fops.eq(position.y, self.platform_y):
            return True
        return self.can_hold and fops.lte(self.y, position.y) and position.y < self.y + 1


class GridSpace:
    def __init__(self, grid, start=None):
        self.grid = grid
        self.start = start
        self.cache = {}
        self.blocks = {}  # each block is asked for many times
        self.columns = {}  # what the bot needs free on its way is the same for most of the neighbours of a cell

    def block_at(self, x, y, z):
        key = x, y, z
        try:
            return self.blocks[key]
        except KeyError:
            state = self.blocks[key] = self.grid.get_state(x, y, z)
            return state

    def is_free(self, box):
        return self.grid.is_free(box, True, self.block_at)  # it opens doors

    def get_state_coords(self, coords):
        return self.get_state(coords.x, coords.y, coords.z)

    def get_state(self, x, y, z):
        key = (x, y, z)
        state = self.cache.get(key)
        if state is None:
            state = NodeState(self, x, y, z, is_start=key == (self.start and self.start.tuple))
            self.cache[key] = state
        return state

    def neighbours_of(self, coords):
        base = self.get_state_coords(coords)
        for i, j in utils.adjacency:
            for k in range(2, -MAX_FALL - 1, -1):  # 2 when the bot stands on farmland and such, lower than a block
                to_state = self.get_state(base.x + i, base.y + k, base.z + j)
                if self.can_go(base, to_state):
                    yield to_state
        for k in (1, -1):
            to_state = self.get_state(base.x, base.y + k, base.z)
            if self.can_go(base, to_state):
                yield to_state

    def leading_to(self, state):
        """The cells from which the bot can go to this one."""
        columns = [(i, j, k) for i, j in utils.adjacency for k in range(-2, MAX_FALL + 1)]
        for i, j, k in [*columns, (0, 0, 1), (0, 0, -1)]:
            from_state = self.get_state(state.x + i, state.y + k, state.z + j)
            is_start = self.start is not None and from_state.coords == self.start
            if (is_start or from_state.is_reachable) and self.can_go(from_state, state):
                yield from_state

    def can_go(self, from_state, to_state):
        """Whether the bot can get to a neighbouring column, or up and down in the same one."""
        if not to_state.is_reachable:
            return False
        dx = to_state.x - from_state.x
        dz = to_state.z - from_state.z
        if abs(dx) > 1 or abs(dz) > 1:
            return False
        if dx == 0 and dz == 0:
            return self._can_go_vertically(from_state, to_state)
        start, end = from_state.platform_y, to_state.platform_y
        rise = end - start
        if from_state.can_hold and not from_state.can_stand:
            # In water or on a ladder the bot is anywhere within the cell and can get up to the next one.
            if rise > 1 or (rise > 0 and dx != 0 and dz != 0):
                return False
        elif fops.gt(rise, from_state.max_rise):
            return False
        if -rise > MAX_FALL or dx != 0 and dz != 0 and not self._is_corner_harmless(from_state, to_state):
            return False
        level = max(start, end)
        highest = level + config.PLAYER_HEIGHT  # what the head can touch on the way
        if fops.gt(rise, config.STEP_HEIGHT):
            highest = max(highest, start + config.MAX_JUMP_HEIGHT + config.PLAYER_HEIGHT)
        return (
            self._is_harmless(from_state, highest)
            and self._is_harmless(to_state, highest)
            and self._is_column_free(from_state, start, level)
            and self._is_column_free(to_state, end, level)
            and self.is_free(AABB(
                min(from_state.x, to_state.x) + NEAR, level, min(from_state.z, to_state.z) + NEAR,
                max(from_state.x, to_state.x) + FAR, level + config.PLAYER_HEIGHT,
                max(from_state.z, to_state.z) + FAR))
        )

    @staticmethod
    def spoils_farmland(from_state, to_state):
        """Walking on it does no harm, and neither does a jump up to it."""
        fall = from_state.platform_y - to_state.platform_y
        return to_state.block.name == "farmland" and fops.gt(fall, SAFE_FOR_FARMLAND)

    def _can_go_vertically(self, from_state, to_state):
        if to_state.y > from_state.y:
            if not from_state.can_hold:  # jump to the end of a ladder
                rise = to_state.platform_y - from_state.platform_y
                return (from_state.can_stand and to_state.can_hold and fops.lte(rise, from_state.max_rise)
                        and self._is_harmless(to_state, to_state.platform_y + config.PLAYER_HEIGHT))
            return to_state.y - from_state.y == 1 and from_state.can_be
        return (from_state.y - to_state.y == 1
                and self._is_harmless(to_state, from_state.platform_y + config.PLAYER_HEIGHT)
                and self._is_column_free(to_state, to_state.platform_y, from_state.platform_y))

    def _is_harmless(self, state, top):
        """Whether there is nothing harmful in the column from the feet up to the height."""
        key = state.x, state.y, state.z, top
        if key not in self.columns:
            self.columns[key] = not any(self.block_at(state.x, y, state.z).is_harmful
                                        for y in range(state.y, utils.grid_shift(top - fops.TOLERANCE) + 1))
        return self.columns[key]

    def _is_column_free(self, state, bottom, level):
        """Room to jump up from the bottom to the level, or to fall down from it."""
        key = state.x, state.z, bottom, level, "free"
        if key not in self.columns:
            self.columns[key] = self.is_free(AABB(
                state.x + NEAR, bottom, state.z + NEAR,
                state.x + FAR, level + config.PLAYER_HEIGHT, state.z + FAR))
        return self.columns[key]

    def is_danger_behind(self, from_state, to_state):
        """Whether the bot would touch something harmful if it went a little too far."""
        dx, dz = to_state.x - from_state.x, to_state.z - from_state.z
        return any(
            self.block_at(to_state.x + i, y, to_state.z + j).is_harmful
            for i in {0, dx} for j in {0, dz} if i or j
            for y in range(to_state.y, max(from_state.y, to_state.y) + 3))

    def _is_corner_harmless(self, from_state, to_state):
        """On a diagonal the bot brushes the two blocks beside it."""
        start, end = from_state.platform_y, to_state.platform_y
        rises = to_state.y > from_state.y
        head = max(start, end) + config.PLAYER_HEIGHT
        if fops.gt(end, start):  # maybe within one cell, such as from the ground to farmland
            head = max(head, start + config.MAX_JUMP_HEIGHT + config.PLAYER_HEIGHT)
        top = max(max(from_state.y, to_state.y) + 1 + rises, utils.grid_shift(head - fops.TOLERANCE))
        for x, z in ((from_state.x, to_state.z), (to_state.x, from_state.z)):
            for y in range(min(from_state.y, to_state.y) - 1, top + 1):
                if self.block_at(x, y, z).is_harmful:
                    return False
        return True

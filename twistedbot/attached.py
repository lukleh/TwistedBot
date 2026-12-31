"""What would fall down, or flow in, when a block is gone."""

# what players put on blocks
ON_THE_SIDE = "ladder", "_button", "lever", "tripwire_hook", "bell"
BELOW = "lantern", "hanging_sign", "chain", "bell", "_button", "lever"
ON_TOP = ("torch", "sign", "_banner", "_button", "lever", "lantern", "rail", "redstone_wire", "repeater", "comparator",
          "_pressure_plate", "candle", "_door", "flower_pot", "bell")
HANGING = {"item_frame": 0, "glow_item_frame": 0, "painting": 2}  # and how many blocks they cover to each side
LOOKS = (0, -1, 0), (0, 1, 0), (0, 0, -1), (0, 0, 1), (-1, 0, 0), (1, 0, 0)  # by the number of the direction

SIDES = (1, 0, 0), (-1, 0, 0), (0, 1, 0), (0, -1, 0), (0, 0, 1), (0, 0, -1)


def is_fixed(state, height):
    """Whether something next to a log, or above or below it, is there only as long as the log is."""
    if state.block_id is None:
        return False
    if height == 0:
        return "wall_" in state.name or state.name.endswith(ON_THE_SIDE)
    return state.name.endswith(ON_TOP if height > 0 else BELOW)


def hangs_on(entity, coords):
    """The server sends the block where a frame or the middle of a painting is, and the side where it looks."""
    side = LOOKS[entity.extra]
    way = (coords - entity.position.grid_shift()).tuple
    return all(distance == -step if step else abs(distance) <= HANGING[entity.name]
               for distance, step in zip(way, side, strict=True))


def holds_something(world, coords):
    """Lava, or a thing that a player has put on it and that would fall down."""
    for side in SIDES:
        state = world.grid.get_state(*coords.offset(*side).tuple)
        if state.is_lava or is_fixed(state, side[1]):
            return True
    return any(hangs_on(entity, coords) for entity in world.entities.entities.values() if entity.name in HANGING)

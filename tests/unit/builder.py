"""A small world for tests: y 0 is the ground, the feet of the bot are at y 1."""

from twistedbot import blocks, gamedata
from twistedbot.chunk import Chunk, Section
from twistedbot.grid import Grid

NO_LIGHT = bytes(6)  # at the end of a chunk


def make_grid(changes=(), ground="stone", radius=2):
    grid = Grid()
    for x in range(-radius, radius):
        for z in range(-radius, radius):
            grid.load_chunk(Chunk(x, z, -16, [Section.air() for _ in range(4)]))
    if ground:
        fill(grid, (-16 * radius, 0, -16 * radius), (16 * radius - 1, 0, 16 * radius - 1), ground)
    for start, end, name, *properties in changes:
        fill(grid, start, end, name, **(properties[0] if properties else {}))
    return grid


def find_state(name, **properties):
    """Id of the first state of a block that has the given properties. Dry, unless asked for."""
    block = next(b for b in gamedata.BLOCKS if b["name"] == name)
    if "waterlogged" in dict(block["properties"]):
        properties.setdefault("waterlogged", "false")
    state_id = block["first_state"]
    while not properties.items() <= blocks.state(state_id).properties.items():
        state_id += 1
    if blocks.state(state_id).name != name:
        raise KeyError(f"no state {name} {properties}")
    return state_id


def fill(grid, start, end, name, **properties):
    state = find_state(name, **properties)
    for x in range(start[0], end[0] + 1):
        for y in range(start[1], end[1] + 1):
            for z in range(start[2], end[2] + 1):
                grid.change_block(x, y, z, state)

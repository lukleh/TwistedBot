import struct

import pytest
from builder import NO_LIGHT, find_state, make_grid

from twistedbot import blocks, gamedata, wire
from twistedbot.chunk import Section
from twistedbot.packets import level_chunk_with_light
from twistedbot.utils import Vector, vector_to_yaw_pitch, yaw_pitch_to_vector


def test_data():
    assert (gamedata.VERSION, gamedata.PROTOCOL) == ("26.4.1", 779)
    assert blocks.state(0).name == "air"
    stairs = blocks.state(find_state("oak_stairs", facing="north", half="bottom", shape="straight"))
    assert sorted(stairs.collision) == [(0, 0, 0, 1, 0.5, 1), (0, 0.5, 0, 1, 1, 0.5)]
    assert blocks.state(find_state("oak_door", open="false")).collision
    with pytest.raises(ValueError):
        blocks.state(gamedata.STATE_COUNT)


def test_names_of_blocks():
    """A block with another name in a new version would be harmless without a warning."""
    names = {block["name"] for block in gamedata.BLOCKS}
    assert blocks.HARMFUL | blocks.STUCK_SPEED.keys() | blocks.CAMPFIRES | blocks.PORTALS <= names
    fluids = {name for name, *_ in gamedata.FLUIDS}
    assert {"water", "lava"} <= fluids


def packed(bits, values):
    per_long = 64 // bits
    longs = [sum(v << (i * bits) for i, v in enumerate(values[n:n + per_long]))
             for n in range(0, len(values), per_long)]
    return struct.pack(f">{len(longs)}Q", *longs)


@pytest.mark.parametrize("bits,palette", [(4, [0, 10, 20]), (5, list(range(100, 120))), (16, None)])
def test_section(bits, palette):
    """An index is y, z, x from the highest bits."""
    size = len(palette) if palette else 37840
    values = [(i * 7) % size for i in range(4096)]
    data = bytes([bits]) + (wire.varint(len(palette)) + b"".join(map(wire.varint, palette)) if palette else b"")
    r = wire.Reader(data + packed(bits, values))
    section = Section.read(r)
    assert r.remaining == 0
    expected = [palette[v] if palette else v for v in values]
    assert [section.get(i) for i in range(4096)] == expected
    section.set(100, 5)
    expected[100] = 5
    assert [section.get(i) for i in range(4096)] == expected


@pytest.mark.parametrize("data", [
    b"\0" + wire.varint(37840), b"\0" + wire.varint(-1),
    b"\x04\x02" + wire.varint(1) + wire.varint(37840) + packed(4, [0] * 4096),
])
def test_section_with_a_wrong_palette(data):
    with pytest.raises(wire.WireError):
        Section.read(wire.Reader(data))


@pytest.mark.parametrize("index", [0, 1000, 4095])
@pytest.mark.parametrize("bits,palette,wrong", [
    (4, 2, 2), (4, 15, 15), (5, 17, 17), (5, 17, 31), (6, 40, 40), (7, 70, 127), (8, 200, 255),
    (16, 0, 37840), (16, 0, 65535),
])
def test_section_with_a_wrong_block(bits, palette, wrong, index):
    """It would end the bot when it gets there, or the bot would fall through it."""
    values = [1] * 4096
    head = bytes([bits]) + (wire.varint(palette) + b"\1" * palette if palette else b"")
    assert Section.read(wire.Reader(head + packed(bits, values))).get(index) == 1
    values[index] = wrong
    with pytest.raises(wire.WireError):
        Section.read(wire.Reader(head + packed(bits, values)))


@pytest.mark.parametrize("bits,size,free", [(5, 17, 8), (5, 9, 8), (6, 40, 4), (7, 70, 8)])
def test_bits_after_the_last_block_mean_nothing(bits, size, free):
    """Longs of 12 numbers with 5 bits have place for 4104 of them. Each long also has bits that belong to none."""
    values = [i % size for i in range(4096)]
    longs = struct.unpack(">" + "Q" * -(-4096 // (64 // bits)), packed(bits, values + [(1 << bits) - 1] * free))
    rest = 64 // bits * bits
    data = struct.pack(f">{len(longs)}Q", *(n | (1 << 64) - (1 << rest) for n in longs))
    section = Section.read(wire.Reader(bytes([bits]) + wire.varint(size) + bytes(range(size)) + data))
    assert [section.get(i) for i in range(4096)] == values


def test_chunk_packet():
    single = b"\0\x01" b"\0\0" + b"\0" + wire.varint(9) + b"\0" + wire.varint(1)
    many_biomes = b"\0\0\0\0" + b"\0" + wire.varint(1) + b"\x02" + wire.varint(3) + b"\x01\x02\x03" + b"\0" * 1024
    sections = single + many_biomes
    data = (struct.pack(">ii", -1, 2) + b"\x01" + b"\x01" + b"\x01" + b"\0" * 8
            + wire.varint(len(sections)) + sections + b"\0" + NO_LIGHT)
    chunk = level_chunk_with_light(wire.Reader(data))["chunk"]
    chunk.min_y = -64
    assert (chunk.x, chunk.z, len(chunk.sections)) == (-1, 2, 2)
    assert (chunk.get(-1, -64, 32), chunk.get(-1, -48, 32), chunk.get(-1, 300, 32)) == (9, 1, 0)


def test_standing_on():
    from twistedbot.axisbox import AABB
    grid = make_grid([((5, 1, 5), (5, 1, 5), "stone_slab", {"type": "bottom"}), ((8, 1, 8), (8, 1, 8), "oak_fence")])

    def standing(x, y, z):
        return grid.standing_on(AABB.from_player_coords(Vector(x, y, z)))
    assert standing(0.5, 1, 0.5) == Vector(0, 1, 0)
    assert standing(5.5, 1.5, 5.5) == Vector(5, 1, 5)
    assert standing(8.5, 2.5, 8.5) == Vector(8, 2, 8)
    assert standing(0.5, 1.4, 0.5) is None


@pytest.mark.parametrize("vector,yaw,pitch", [
    ((0, 0, 1), 0, 0), ((-1, 0, 0), 90, 0), ((1, 0, 0), -90, 0), ((0, 1, 1), 0, -45), ((0, -1, 1), 0, 45),
    ((0, 3, 4), 0, -36.8699),
])
def test_look(vector, yaw, pitch):
    assert vector_to_yaw_pitch(*vector) == pytest.approx((yaw, pitch), abs=1e-4)
    back = yaw_pitch_to_vector(yaw, pitch)
    size = Vector(*vector).size
    assert back.tuple == pytest.approx(tuple(c / size for c in vector), abs=1e-6)


def test_raycast():
    grid = make_grid([((5, 2, 0), (5, 2, 0), "stone"), ((3, 2, 0), (3, 2, 0), "stone_slab", {"type": "bottom"})])

    def look(*direction, **kwargs):
        block = grid.raycast_to_block(Vector(0.5, 2.62, 0.5), Vector(*direction), **kwargs)
        return block and block.coords.tuple
    assert look(1, 0, 0) == (5, 2, 0)  # over the slab
    assert look(1, 0, 0, max_distance=3) is None
    assert look(0, -1, 0) == (0, 0, 0)
    assert look(0, 1, 0) is None

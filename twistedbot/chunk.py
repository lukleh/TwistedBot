"""Chunks: columns of 16x16 blocks, divided into sections 16 blocks high."""

import array
import sys

from . import gamedata, wire
from .utils import Vector

SECTION_SIZE = 16 * 16 * 16
DIRECT_BITS = (gamedata.STATE_COUNT - 1).bit_length()


def read_state(reader):
    """State id of a block. A wrong one must not get into the world, it would fail only when something looks at it."""
    state_id = reader.varint()
    if not 0 <= state_id < gamedata.STATE_COUNT:
        raise wire.WireError(f"unknown block state {state_id}")
    return state_id


class Section:
    """Block state ids of 16x16x16 blocks.

    They stay packed as the server sent them, 64 bit longs with indexes to a palette, because most of them are
    never read. The first change that does not fit in the palette unpacks the section.
    """

    def __init__(self, bits, palette, longs):
        self.bits = bits
        self.palette = palette  # None when the longs hold the state ids themselves
        self.longs = longs
        self.unpacked = None

    @classmethod
    def read(cls, reader):
        bits = reader.u8()
        if bits == 0:
            return cls(0, [read_state(reader)], None)
        if bits <= 8:
            bits = max(bits, 4)
            palette = reader.list(lambda: read_state(reader))
        else:
            bits = DIRECT_BITS
            palette = None
        longs = read_longs(reader, SECTION_SIZE, bits)
        check_longs(longs, SECTION_SIZE, bits, gamedata.STATE_COUNT if palette is None else len(palette))
        return cls(bits, palette, longs)

    @classmethod
    def air(cls):
        return cls(0, [0], None)

    def get(self, index):
        if self.unpacked is not None:
            return self.unpacked[index]
        if self.bits == 0:
            return self.palette[0]
        per_long = 64 // self.bits
        value = self.longs[index // per_long] >> (index % per_long * self.bits) & ((1 << self.bits) - 1)
        return value if self.palette is None else self.palette[value]

    def find(self, state_ids):
        """Indexes of the blocks with these states. Quick when there are none."""
        if self.palette is not None and state_ids.isdisjoint(self.palette):
            return []
        return [i for i in range(SECTION_SIZE) if self.get(i) in state_ids]

    def set(self, index, state_id):
        if self.unpacked is None:
            self.unpacked = array.array("H", [self.get(i) for i in range(SECTION_SIZE)])
            self.longs = self.palette = None
        self.unpacked[index] = state_id


def read_longs(reader, entries, bits):
    """Packed array; its length is not sent, it follows from the number of entries."""
    count = -(-entries // (64 // bits))
    longs = array.array("Q", bytes(reader.bytes(count * 8)))
    if sys.byteorder == "little":
        longs.byteswap()
    return longs


def check_longs(longs, entries, bits, limit):
    """All the entries must be lower than the limit. The bits that are left after the last one mean nothing."""
    mask, per_long = (1 << bits) - 1, 64 // bits
    if limit > mask:
        return
    in_last = entries - (len(longs) - 1) * per_long
    last = longs[-1] & ((1 << in_last * bits) - 1)
    for long in {*longs[:-1], last}:  # most of them repeat
        for shift in range(0, per_long * bits, bits):
            if long >> shift & mask >= limit:
                raise wire.WireError(f"block {long >> shift & mask} in a section that has {limit}")


class Chunk:
    def __init__(self, x, z, min_y, sections):
        self.x = x
        self.z = z
        self.min_y = min_y
        self.sections = sections

    def find(self, state_ids):
        """Where the blocks with these states are."""
        for number, section in enumerate(self.sections):
            for i in section.find(state_ids):
                yield Vector(self.x * 16 + (i & 15), self.min_y + number * 16 + (i >> 8), self.z * 16 + (i >> 4 & 15))

    def _locate(self, x, y, z):
        return (y - self.min_y) >> 4, (y & 15) << 8 | (z & 15) << 4 | x & 15

    def get(self, x, y, z):
        number = (y - self.min_y) >> 4
        if not 0 <= number < len(self.sections):
            return 0
        section = self.sections[number]
        if section.bits == 0 and section.unpacked is None:
            return section.palette[0]
        return section.get((y & 15) << 8 | (z & 15) << 4 | x & 15)

    def set(self, x, y, z, state_id):
        section, index = self._locate(x, y, z)
        if 0 <= section < len(self.sections):
            self.sections[section].set(index, state_id)



"""Packet framing: every packet starts with its length and may be compressed."""

import zlib

from . import gamedata
from .wire import Reader, WireError, varint

MAX_PACKET = 8 * 1024 * 1024


class FrameDecoder:
    """Cuts a stream of bytes into packets."""

    def __init__(self):
        self.buffer = bytearray()
        self.compressed = False

    def feed(self, data):
        self.buffer += data

    def next_packet(self):
        """Id and body of the next packet, None when it has not arrived whole.

        One at a time, because handling a packet can turn the compression on for the next one.
        """
        length = self._take_length()
        if length is None:
            return None
        reader = Reader(bytes(self.buffer[:length]))
        del self.buffer[:length]
        if self.compressed:
            size = reader.varint()
            if size:
                reader = Reader(self._inflate(reader.rest(), size))
        return reader.varint(), reader

    def _take_length(self):
        length = 0
        for i in range(3):
            if i >= len(self.buffer):
                return None
            length |= (self.buffer[i] & 0x7F) << (7 * i)
            if not self.buffer[i] & 0x80:
                if length == 0:
                    raise WireError("empty frame")
                if len(self.buffer) < i + 1 + length:
                    return None
                del self.buffer[:i + 1]
                return length
        raise WireError("frame is too long")

    @staticmethod
    def _inflate(data, size):
        if not 0 < size <= MAX_PACKET:
            raise WireError(f"packet of {size} bytes is too long")
        try:
            out = zlib.decompressobj().decompress(data, size + 1)
        except zlib.error as e:
            raise WireError(f"cannot decompress a packet: {e}") from e
        if len(out) != size:
            raise WireError(f"packet has {len(out)} bytes instead of {size}")
        return out


def encode(state, name, body=b"", threshold=None):
    """Frame of a serverbound packet. The threshold is None until the compression is on."""
    packet = varint(gamedata.PACKET_IDS[state]["serverbound"][name]) + body
    if threshold is not None:
        if len(packet) >= threshold:
            packet = varint(len(packet)) + zlib.compress(packet)
        else:
            packet = b"\x00" + packet
    return varint(len(packet)) + packet

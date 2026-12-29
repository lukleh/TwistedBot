"""Primitive types of the Minecraft protocol: numbers, strings, positions, NBT and text components."""

import struct
import uuid

MAX_NBT_DEPTH = 512


class WireError(Exception):
    """The data does not follow the protocol."""


class Reader:
    def __init__(self, data):
        self.data = data
        self.pos = 0

    @property
    def remaining(self):
        return len(self.data) - self.pos

    def bytes(self, count):
        if count < 0 or count > self.remaining:
            raise WireError(f"need {count} bytes, {self.remaining} left")
        self.pos += count
        return self.data[self.pos - count:self.pos]

    def rest(self):
        return self.bytes(self.remaining)

    def _unpack(self, fmt, size):
        return struct.unpack(fmt, self.bytes(size))[0]

    def u8(self):
        return self._unpack(">B", 1)

    def i8(self):
        return self._unpack(">b", 1)

    def bool(self):
        return self.u8() != 0

    def i16(self):
        return self._unpack(">h", 2)

    def u16(self):
        return self._unpack(">H", 2)

    def i32(self):
        return self._unpack(">i", 4)

    def i64(self):
        return self._unpack(">q", 8)

    def f32(self):
        return self._unpack(">f", 4)

    def f64(self):
        return self._unpack(">d", 8)

    def _varint(self, max_bytes, bits):
        value = 0
        for i in range(max_bytes):
            byte = self.u8()
            value |= (byte & 0x7F) << (7 * i)
            if not byte & 0x80:
                value &= (1 << bits) - 1
                return value - (1 << bits) if value >> (bits - 1) else value
        raise WireError("variable length number is too long")

    def varint(self):
        return self._varint(5, 32)

    def varlong(self):
        return self._varint(10, 64)

    def string(self):
        return self.bytes(self.varint()).decode("utf-8", "replace")

    def uuid(self):
        return uuid.UUID(bytes=bytes(self.bytes(16)))

    def position(self):
        """Block position packed in 64 bits: x 26, z 26, y 12."""
        value = self.i64()
        return value >> 38, _signed(value & 0xFFF, 12), _signed(value >> 12 & 0x3FFFFFF, 26)

    def angle(self):
        """Angle in degrees, sent as 1/256 of a turn."""
        return self.i8() * 360 / 256

    def optional(self, read):
        return read() if self.bool() else None

    def list(self, read):
        count = self.varint()
        if count < 0 or count > self.remaining:  # every element takes at least one byte
            raise WireError(f"list of {count} elements does not fit in {self.remaining} bytes")
        return [read() for _ in range(count)]

    def nbt(self):
        """NBT as sent over the network: the root tag has no name."""
        tag = self.u8()
        return None if tag == 0 else self._nbt_payload(tag, 0)

    def _nbt_string(self):
        """In the UTF-8 of Java, where characters above U+FFFF are written as two surrogates and zero as C0 80."""
        data = self.bytes(self.u16())
        try:
            text = data.replace(b"\xc0\x80", b"\0").decode("utf-8", "surrogatepass")
        except UnicodeDecodeError:
            return data.decode("utf-8", "replace")
        return text.encode("utf-16-le", "surrogatepass").decode("utf-16-le", "replace")

    def _nbt_count(self, size):
        count = self.i32()
        if count < 0 or count * size > self.remaining:
            raise WireError(f"NBT array of {count} elements does not fit")
        return count

    def _nbt_payload(self, tag, depth):
        if depth > MAX_NBT_DEPTH:
            raise WireError("NBT is nested too deeply")
        match tag:
            case 1:
                return self.i8()
            case 2:
                return self.i16()
            case 3:
                return self.i32()
            case 4:
                return self.i64()
            case 5:
                return self.f32()
            case 6:
                return self.f64()
            case 7:
                return bytes(self.bytes(self._nbt_count(1)))
            case 8:
                return self._nbt_string()
            case 9:
                element = self.u8()
                count = self.i32()
                if element == 0 or count <= 0:
                    return []
                if count > self.remaining:
                    raise WireError(f"NBT list of {count} elements does not fit")
                return [self._nbt_payload(element, depth + 1) for _ in range(count)]
            case 10:
                out = {}
                while (child := self.u8()) != 0:
                    name = self._nbt_string()
                    out[name] = self._nbt_payload(child, depth + 1)
                return out
            case 11:
                count = self._nbt_count(4)
                return list(struct.unpack(f">{count}i", self.bytes(count * 4)))
            case 12:
                count = self._nbt_count(8)
                return list(struct.unpack(f">{count}q", self.bytes(count * 8)))
        raise WireError(f"unknown NBT tag {tag}")

    def text(self):
        """Text component as plain text."""
        return plain_text(self.nbt())


def _signed(value, bits):
    return value - (1 << bits) if value >> (bits - 1) else value


def plain_text(component):
    """The readable part of a text component. Translations stay as their key followed by the arguments."""
    if component is None:
        return ""
    if isinstance(component, str):
        return component
    if isinstance(component, list):
        return "".join(plain_text(c) for c in component)
    if not isinstance(component, dict):
        return str(component)
    if "" in component:  # element of a mixed NBT list
        return plain_text(component[""])
    out = component.get("text", "")
    if "translate" in component:
        args = [plain_text(a) for a in component.get("with", [])]
        out = component.get("fallback") or component["translate"]
        if args:
            out += " [" + ", ".join(args) + "]"
    return str(out) + plain_text(component.get("extra"))


def varint(value):
    value &= 0xFFFFFFFF
    out = bytearray()
    while value > 0x7F:
        out.append(value & 0x7F | 0x80)
        value >>= 7
    out.append(value)
    return bytes(out)


def string(value):
    data = value.encode("utf-8")
    return varint(len(data)) + data


def boolean(value):
    return b"\x01" if value else b"\x00"


def position(x, y, z):
    return struct.pack(">Q", (x & 0x3FFFFFF) << 38 | (z & 0x3FFFFFF) << 12 | y & 0xFFF)

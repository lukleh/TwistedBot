"""The binary format of the templates of structures, read as plain values."""

import gzip
import struct

NUMBERS = {1: ">b", 2: ">h", 3: ">i", 4: ">q", 5: ">f", 6: ">d"}
ARRAYS = {7: ("b", 1), 11: ("i", 4), 12: ("q", 8)}


def load(content):
    data = gzip.decompress(content)
    at = 0

    def number(form):
        nonlocal at
        value = struct.unpack_from(form, data, at)[0]
        at += struct.calcsize(form)
        return value

    def text():
        nonlocal at
        size = number(">H")
        at += size
        return data[at - size:at].decode("utf8", "replace")

    def value(kind):
        nonlocal at
        if kind in NUMBERS:
            return number(NUMBERS[kind])
        if kind == 8:
            return text()
        if kind == 9:
            of, size = number(">b"), number(">i")
            return [value(of) for _ in range(size)]
        if kind == 10:
            out = {}
            while of := number(">b"):
                name = text()
                out[name] = value(of)
            return out
        if kind in ARRAYS:
            form, size = ARRAYS[kind]
            count = number(">i")
            at += count * size
            return struct.unpack_from(f">{count}{form}", data, at - count * size)
        raise SystemExit(f"nobody knows the kind {kind} of value in a template")

    kind = number(">b")
    text()
    return value(kind)

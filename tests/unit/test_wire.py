import importlib.util
import json
import struct
import zlib
from pathlib import Path

import pytest

from twistedbot import entity_data, gamedata, packets, wire
from twistedbot.components import ItemStack, item_stack, typed_component
from twistedbot.connection import offline_uuid
from twistedbot.frames import FrameDecoder, encode
from twistedbot.wire import Reader, WireError


def read(kind, data):
    r = Reader(bytes.fromhex(data) if isinstance(data, str) else data)
    value = kind(r)
    assert r.remaining == 0
    return value


# Values from the documentation of the protocol
@pytest.mark.parametrize("value,data", [
    (0, "00"), (127, "7f"), (128, "8001"), (255, "ff01"), (25565, "ddc701"), (2147483647, "ffffffff07"),
    (-1, "ffffffff0f"), (-2147483648, "8080808008"),
])
def test_varint(value, data):
    assert wire.varint(value).hex() == data
    assert read(Reader.varint, data) == value


@pytest.mark.parametrize("data", ["80", "ffffffffff01"])
def test_varint_rejected(data):
    with pytest.raises(WireError):
        Reader(bytes.fromhex(data)).varint()


# Encoded by the classes of the official server
@pytest.mark.parametrize("value,data", [((-1, 64, -1), "fffffffffffff040"), ((100, -60, -200), "0000193ffff38fc4")])
def test_position(value, data):
    assert read(Reader.position, data) == value
    assert wire.position(*value).hex() == data


def test_offline_uuid():
    assert str(offline_uuid("TwistedBot")) == "e5d18e4c-8ae6-3d4d-a938-c54c76509849"


@pytest.mark.parametrize("count", [-1, 3, 2**31 - 1])
def test_list_longer_than_the_data(count):
    r = Reader(wire.varint(count) + b"\0\0")
    with pytest.raises(WireError):
        r.list(r.u8)


def nbt_string(text):
    return struct.pack(">H", len(text.encode())) + text.encode()


def test_nbt_text():
    # {text: "a", extra: [{"": "b"}, {translate: "k", with: [5]}]}
    data = (b"\x0a" b"\x08" + nbt_string("text") + nbt_string("a")
            + b"\x09" + nbt_string("extra") + b"\x0a" + struct.pack(">i", 2)
            + b"\x08" + nbt_string("") + nbt_string("b") + b"\0"
            + b"\x08" + nbt_string("translate") + nbt_string("k")
            + b"\x09" + nbt_string("with") + b"\x03" + struct.pack(">ii", 1, 5) + b"\0" + b"\0")
    assert read(Reader.text, data) == "abk [5]"
    assert read(Reader.text, b"\x08" + nbt_string("žluťoučký")) == "žluťoučký"


def test_nbt_text_of_java():
    """Java writes an emoji as two surrogates of three bytes, and the zero as two bytes."""
    text = bytes.fromhex("eda0bcedbfa0") + b"\xc0\x80" + "ž".encode()
    assert read(Reader.text, b"\x08" + struct.pack(">H", len(text)) + text) == "\U0001f3e0\0ž"
    broken = b"a\xff" + bytes.fromhex("eda0bc")
    assert read(Reader.text, b"\x08" + struct.pack(">H", len(broken)) + broken).startswith("a\ufffd")


@pytest.mark.parametrize("data", [
    b"\x0d", b"\x07\x7f\xff\xff\xff", b"\x0c\xff\xff\xff\xff", b"\x09\x01\x7f\xff\xff\xff", b"\x0a\x01",
    b"\x09" + b"\x09\0\0\0\x01" * 600,
])
def test_nbt_rejected(data):
    with pytest.raises(WireError):
        Reader(data).nbt()


# ---- frames

def packets_from(decoder, data):
    decoder.feed(data)
    out = []
    while (packet := decoder.next_packet()) is not None:
        out.append((packet[0], packet[1].rest()))
    return out


@pytest.mark.parametrize("threshold", [None, 0, 64])
def test_frames_in_pieces(threshold):
    keep_alive = gamedata.PACKET_IDS["play"]["serverbound"]["keep_alive"]
    bodies = [b"", b"12345678", b"x" * 1000]
    stream = b"".join(encode("play", "keep_alive", b, threshold) for b in bodies)
    decoder = FrameDecoder()
    decoder.compressed = threshold is not None
    got = [p for i in range(len(stream)) for p in packets_from(decoder, stream[i:i + 1])]
    assert got == [(keep_alive, b) for b in bodies]
    if threshold is not None:
        assert len(stream) < 200


def test_small_packets_are_not_compressed():
    assert encode("play", "keep_alive", b"12345678", 256)[1] == 0


@pytest.mark.parametrize("compressed,data", [
    (False, b"\x00"),  # empty
    (False, b"\xff\xff\xff\x01"),  # length in four bytes
    (True, b"\x03\x05\x01\x02"),  # not zlib
    (True, wire.varint(1 + len(zlib.compress(b"abcdef"))) + b"\x05" + zlib.compress(b"abcdef")),  # longer than it says
    (True, wire.varint(1 + len(zlib.compress(b"abcdef"))) + b"\x07" + zlib.compress(b"abcdef")),  # shorter
    (True, b"\x05\xff\xff\xff\xff\x07"),  # would need two gigabytes
])
def test_bad_frames(compressed, data):
    decoder = FrameDecoder()
    decoder.compressed = compressed
    decoder.feed(data)
    with pytest.raises(WireError):
        decoder.next_packet()


# ---- packets, the examples come from the classes of the official server

def test_add_entity():
    data = ("ac02" + "00" * 16 + "4a" + struct.pack(">ddd", 1.5, 64, -2.5).hex() + "00" + "20" + "40" + "80" + "00")
    p = read(packets.add_entity, data)
    assert (p["eid"], p["position"].tuple) == (300, (1.5, 64, -2.5))
    assert gamedata.ENTITIES[p["etype"]] == "item"
    assert (p["pitch"], p["yaw"], abs(p["head_yaw"])) == (45, 90, 180)


def test_set_entity_data():
    assert read(packets.set_entity_data, "ac02000002061405ff") == {"eid": 300, "data": {0: 2, 6: 5}}
    assert read(packets.set_entity_data, "ac02ff") == {"eid": 300, "data": {}}
    assert entity_data.named(gamedata.ENTITIES.index("cow"), {0: 2, 9: 10.0}) == {"shared_flags": 2, "health": 10.0}
    with pytest.raises(WireError):
        read(packets.set_entity_data, "ac020063" + "02ff")  # no such kind
    with pytest.raises(WireError):
        entity_data.named(gamedata.ENTITIES.index("cow"), {90: 1})


@pytest.mark.parametrize("data,name", [
    ("010a100101ff", "block"), ("010a107901ff", "dust_pillar"), ("010a107d01ff", "block_crumble")])
def test_particles_of_a_block(data, name):
    """The cloud of a potion with particles of stone, written by the official server."""
    assert read(packets.set_entity_data, data)["data"] == {10: (name, 1)}


def test_values_inside_of_components():
    """A shulker box with a diamond pickaxe that has damage 7, and a compass to a lodestone."""
    components = gamedata.COMPONENTS.index
    pickaxe = (wire.varint(gamedata.ITEM_IDS["diamond_pickaxe"]) + b"\1" + b"\1\0"
               + wire.varint(components("damage")) + b"\7")
    box = item_stack(wire.Reader(b"\1" + wire.varint(gamedata.ITEM_IDS["shulker_box"]) + b"\1\0"
                                 + wire.varint(components("container")) + b"\2\0\1" + pickaxe))
    nothing, inside = box.get("container")
    assert (nothing, inside.name, inside.count, inside.get("damage")) == (None, "diamond_pickaxe", 1, 7)
    compass = item_stack(wire.Reader(b"\1" + wire.varint(gamedata.ITEM_IDS["compass"]) + b"\1\0"
                                     + wire.varint(components("lodestone_tracker")) + b"\1" + wire.string("a:b")
                                     + wire.position(100, 64, -200) + b"\1"))
    assert compass.get("lodestone_tracker") == (("a:b", (100, 64, -200)), True)


def test_set_equipment():
    """Another slot follows when the highest bit is set."""
    dirt = gamedata.ITEM_IDS["dirt"]
    p = read(packets.set_equipment, b"\x07" + b"\x80\x01" + wire.varint(dirt) + b"\0\0" + b"\x05\0")
    assert (p["eid"], p["equipment"]["mainhand"].name, p["equipment"]["head"]) == (7, "dirt", None)
    with pytest.raises(WireError):
        read(packets.set_equipment, b"\x07\x08\0")


def test_damage_event():
    """Numbers of entities are sent plus one. An arrow (6) that player 299 has shot, and nobody."""
    p = read(packets.damage_event, b"\x01\x02" + wire.varint(300) + wire.varint(7) + b"\0")
    assert (p["eid"], p["attacker"], p["direct"]) == (1, 299, 6)
    p = read(packets.damage_event, b"\x01\x02\0\0\0")
    assert (p["attacker"], p["direct"]) == (None, None)


@pytest.mark.parametrize("flags,attributes,data", [(0, False, False), (1, True, False), (2, False, True)])
def test_respawn_flags(flags, attributes, data):
    p = read(packets.respawn, b"\0" + wire.string("minecraft:overworld") + b"\0\0\0\0\0\0" + bytes([flags]))
    assert (p["keep_attributes"], p["keep_data"]) == (attributes, data)


def test_move_entity_steps():
    """On the ground, two steps; each is 10 ticks and a change in 1/4096 of a block."""
    step = b"\x0a" + struct.pack(">hhh", 4096, -8, 1)
    data = b"\x07" + b"\x05" + b"\x01" + step + step
    assert read(packets.move_entity_pos, data) == {"eid": 7, "delta": (8192, -16, 2)}
    assert read(packets.move_entity_pos, b"\x07\x01" + step[1:]) == {"eid": 7, "delta": (4096, -8, 1)}


def test_section_blocks_update():
    section = (-1 & 0x3FFFFF) << 42 | (2 & 0x3FFFFF) << 20 | (-4 & 0xFFFFF)
    change = 9 << 12 | 1 << 8 | 2 << 4 | 3  # x 1, z 2, y 3
    data = struct.pack(">Q", section) + b"\x01" + wire.varint(change)
    assert read(packets.section_blocks_update, data) == {"changes": [(-15, -61, 34, 9)]}


@pytest.mark.parametrize("state", [37840, 10 ** 9])
def test_changes_to_a_wrong_block(state):
    with pytest.raises(WireError):
        packets.block_update(Reader(bytes(8) + wire.varint(state)))
    with pytest.raises(WireError):
        packets.section_blocks_update(Reader(bytes(8) + b"\x01" + wire.varint(state << 12 & 0x7FFFFFFF)))


def test_low_precision_vector():
    assert packets.low_precision_vec3(Reader(b"\0")).tuple == (0, 0, 0)
    packed = 1 | 32766 << 3 | 16383 << 18 | 0 << 33  # scale 1; the biggest, zero and the smallest value
    data = struct.pack("<H", packed & 0xFFFF) + struct.pack(">I", packed >> 16)
    assert packets.low_precision_vec3(Reader(data)).tuple == (1, 0, -1)


def test_item_stack():
    stone, name = gamedata.ITEM_IDS["stone"], gamedata.COMPONENTS.index("custom_name")
    data = (wire.varint(5) + wire.varint(stone) + b"\x01\x01" + wire.varint(name) + b"\x08" + nbt_string("x")
            + wire.varint(gamedata.COMPONENTS.index("lore")) + b"\x00")
    r = Reader(data)
    stack = item_stack(r)
    assert (stack.name, stack.count) == ("stone", 5)
    assert stack.get("custom_name") == "x"
    assert stack.get("lore", "none") == "none"  # taken away
    assert stack.get("max_stack_size") == 64  # like every stone
    assert item_stack(r) is None
    assert r.remaining == 0


REAL = json.loads(Path(__file__).with_name("packets.json").read_text())


@pytest.mark.parametrize("name,data", [(name, data) for name, bodies in REAL.items() for data in bodies])
def test_real_packet(name, data):
    """Bodies that the official server has sent. Everything in them has to be understood."""
    read(packets.CLIENTBOUND[name], data)
    with pytest.raises(WireError):
        read(packets.CLIENTBOUND[name], data[:-2])


def test_real_values():
    """The same as what the server was told to do when they were recorded."""
    def values(name):
        return [read(packets.CLIENTBOUND[name], data) for data in REAL[name]]
    assert [(gamedata.EFFECTS[p["effect"]], p["strength"], p["duration"]) for p in values("update_mob_effect")] \
        == [("hunger", 200, 60)]
    assert "bow" in [p["equipment"]["mainhand"].name for p in values("set_equipment")]
    assert gamedata.MENUS[values("open_screen")[0]["menu"]] == "crafting"


def test_components_of_every_item():
    for item_id, name in enumerate(gamedata.ITEMS):
        stack = ItemStack(item_id, 1)
        assert stack.get("max_stack_size") in (1, 16, 64), name
    axe = ItemStack(gamedata.ITEM_IDS["iron_axe"], 1, {"damage": 10})
    assert (axe.get("max_damage"), axe.get("damage"), axe.get("food")) == (250, 10, None)
    axe.get("tool")[0].clear()  # what a plugin does to one of them is not seen by the others
    rules, *_ = axe.get("tool")
    assert ("minecraft:mineable/axe", 6.0, True) in rules


def test_facts_about_blocks():
    """From the Minecraft Wiki."""
    facts = {b["name"]: (b["hardness"], b["needs_tool"]) for b in gamedata.BLOCKS}
    assert facts["stone"] == (1.5, True)
    assert facts["obsidian"] == (50, True)
    assert facts["oak_log"] == (2, False)
    assert facts["dirt"] == (0.5, False)
    assert facts["bedrock"][0] == -1


EXAMPLES = json.loads(Path(__file__).with_name("components.json").read_text())


@pytest.mark.parametrize("name,data", [(name, data) for name, values in EXAMPLES.items() for data in values])
def test_component(name, data):
    """The shortest and the longest value among those that items have from the start; update.py writes them."""
    kind, _ = read(typed_component, data)
    assert gamedata.COMPONENTS[kind] == name


@pytest.mark.parametrize("names,different", [
    ([*gamedata.COMPONENTS, "new"], "new"),
    (gamedata.COMPONENTS[1:], "custom_data"),
    (["new", *gamedata.COMPONENTS[1:]], "custom_data, new"),
], ids=["added", "removed", "renamed"])
def test_components_of_another_version(monkeypatch, names, different):
    """The import has to fail and say what is different."""
    monkeypatch.setattr(gamedata, "COMPONENTS", names)
    spec = importlib.util.find_spec("twistedbot.components")
    with pytest.raises(ImportError, match=f": {different}$"):
        spec.loader.exec_module(importlib.util.module_from_spec(spec))


def test_move_with_bad_number_is_not_sent():
    from twistedbot.utils import Vector
    with pytest.raises(ValueError):
        packets.move_player_pos_rot(Vector(float("nan"), 0, 0), 0, 0, True, False)

"""Layout of the packets that the bot understands. The rest is skipped.

CLIENTBOUND has decoders of the packets of the play phase, which return the arguments of the event of the same
name (see eventregister). The functions at the end build the bodies of the serverbound packets.
"""

import math
import struct

from . import gamedata, wire
from .chunk import SECTION_SIZE, Chunk, Section, read_longs, read_state
from .components import item_stack
from .utils import Vector

# flags of player_position
REL_X, REL_Y, REL_Z, REL_YAW, REL_PITCH, REL_DX, REL_DY, REL_DZ, REL_ROTATE = (1 << i for i in range(9))

KEEP_ATTRIBUTES = 1  # among the flags of respawn

ENTITY_POSE_INDEX = 6
POSE_CROUCHING = 5


def vec3(r):
    return Vector(r.f64(), r.f64(), r.f64())


def block_pos(r):
    return Vector(*r.position())


def low_precision_vec3(r):
    """Velocity in blocks per tick, usually in 6 bytes. [network.LpVec3]"""
    first = r.u8()
    if first == 0:
        return Vector(0.0, 0.0, 0.0)
    bits = first | r.u8() << 8 | (r.i32() & 0xFFFFFFFF) << 16
    scale = first & 3
    if first & 4:
        scale |= (r.varint() & 0xFFFFFFFF) << 2
    return Vector(*((min(bits >> shift & 0x7FFF, 32766) * 2 / 32766 - 1) * scale for shift in (3, 18, 33)))


def spawn_info(r):
    info = {"dimension_type": r.varint(), "dimension": r.string(), "game_mode": r.varint()}
    r.varint()  # previous game mode
    r.bool()  # flat world
    r.optional(lambda: (r.string(), r.position()))  # last death
    r.varint()  # portal cooldown
    r.varint()  # sea level
    return info


def login(r):
    eid = r.i32()
    r.bool()  # hardcore
    r.list(r.string)  # dimensions
    r.varint()  # max players
    r.varint()  # view distance
    r.varint()  # simulation distance
    r.bool()  # reduced debug info
    r.bool()  # death screen
    r.bool()  # limited crafting
    return {"eid": eid, **spawn_info(r)}


def respawn(r):
    return {**spawn_info(r), "keep_attributes": bool(r.u8() & KEEP_ATTRIBUTES)}


def player_position(r):
    return {"teleport_id": r.varint(), "position": vec3(r), "velocity": vec3(r),
            "yaw": r.f32(), "pitch": r.f32(), "relative": r.i32()}


def player_rotation(r):
    return {"yaw": r.f32(), "relative_yaw": r.bool(), "pitch": r.f32(), "relative_pitch": r.bool()}


def set_health(r):
    return {"health": r.f32(), "food": r.varint(), "saturation": r.f32()}


def update_attributes(r):
    eid = r.varint()

    def attribute():
        return r.varint(), r.f64(), r.list(lambda: (r.string(), r.f64(), r.varint()))
    return {"eid": eid, "attributes": r.list(attribute)}


# ---- players and chat

def game_profile(r):
    name = r.string()
    r.list(lambda: (r.string(), r.string(), r.optional(r.string)))
    return name


def player_info_update(r):
    actions = r.u8()
    names = {}
    for _ in range(r.varint()):
        uuid = r.uuid()
        if actions & 0x01:
            names[uuid] = game_profile(r)
        if actions & 0x02:
            r.optional(lambda: (r.uuid(), r.i64(), r.bytes(r.varint()), r.bytes(r.varint())))
        if actions & 0x04:
            r.varint()  # game mode
        if actions & 0x08:
            r.bool()  # listed
        if actions & 0x10:
            r.varint()  # latency
        if actions & 0x20:
            r.optional(r.nbt)  # display name
        if actions & 0x40:
            r.varint()  # order
        if actions & 0x80:
            r.bool()  # hat
    return {"names": names}


def player_info_remove(r):
    return {"uuids": r.list(r.uuid)}


def player_chat(r):
    r.varint()  # index among all messages
    sender = r.uuid()
    r.varint()  # index among messages of the sender
    signature = r.optional(lambda: r.bytes(256))
    message = r.string()
    r.i64()  # time
    r.i64()  # salt
    r.list(lambda: r.varint() or r.bytes(256))  # messages seen before
    r.optional(r.nbt)  # changed by the server
    if r.varint() == 2:
        r.bytes(r.varint())  # filtered characters
    return {"sender": sender, "message": message, "signed": signature is not None, "chat_type": r.varint() - 1}


def system_chat(r):
    return {"message": r.text(), "overlay": r.bool()}


# ---- blocks


def skip_biomes(r):
    bits = r.u8()
    if bits == 0:
        r.varint()
        return
    if bits <= 8:
        r.list(r.varint)
    read_longs(r, SECTION_SIZE, bits)


def level_chunk_with_light(r):
    x, z = r.i32(), r.i32()
    for _ in range(r.varint()):  # heightmaps
        r.varint()
        r.bytes(r.varint() * 8)
    data = wire.Reader(r.bytes(r.varint()))
    sections = []
    while data.remaining:
        data.i16()  # number of blocks
        data.i16()  # number of fluids
        sections.append(Section.read(data))
        skip_biomes(data)
    signs = []

    def block_entity():
        xz, y = r.u8(), r.i16()
        r.varint()  # type
        lines = sign_lines(r.nbt())
        if lines is not None:
            signs.append((Vector(x * 16 + (xz >> 4), y, z * 16 + (xz & 15)), lines))
    r.list(block_entity)
    return {"chunk": Chunk(x, z, None, sections), "signs": signs}


def forget_level_chunk(r):
    z, x = r.i32(), r.i32()
    return {"x": x, "z": z}


def block_update(r):
    return {"changes": [(*r.position(), read_state(r))]}


def section_blocks_update(r):
    packed = r.i64() & 0xFFFFFFFFFFFFFFFF
    x, z, y = (_signed(packed >> 42, 22) * 16, _signed(packed >> 20 & 0x3FFFFF, 22) * 16,
               _signed(packed & 0xFFFFF, 20) * 16)
    changes = [(x + (v >> 8 & 15), y + (v & 15), z + (v >> 4 & 15), v >> 12) for v in r.list(r.varlong)]
    if not all(0 <= state_id < gamedata.STATE_COUNT for *_, state_id in changes):
        raise wire.WireError("unknown block state among the changes")
    return {"changes": changes}


def _signed(value, bits):
    return value - (1 << bits) if value >> (bits - 1) else value


def block_entity_data(r):
    coords = block_pos(r)
    r.varint()  # type
    return {"coords": coords, "lines": sign_lines(r.nbt())}


def sign_lines(tag):
    """The four lines on the front of a sign, None for other block entities."""
    front = tag.get("front_text") if isinstance(tag, dict) else None
    if not isinstance(front, dict):
        return None
    lines = [wire.plain_text(m) for m in front.get("messages", [])]
    return (lines + [""] * 4)[:4]


# ---- entities

def add_entity(r):
    eid = r.varint()
    return {"eid": eid, "uuid": r.uuid(), "etype": r.varint(), "position": vec3(r),
            "velocity": low_precision_vec3(r), "pitch": r.angle(), "yaw": r.angle(), "head_yaw": r.angle()}


def remove_entities(r):
    return {"eids": r.list(r.varint)}


def move_entity_pos(r):
    """The move is in 1/4096 of a block. It can have several steps, each from the end of the previous one."""
    eid, steps = r.varint(), r.varint() >> 1
    if steps == 0:
        return {"eid": eid, "delta": (r.i16(), r.i16(), r.i16())}
    r.bool()  # start immediately
    delta = (0, 0, 0)
    for _ in range(steps):
        r.varint()  # ticks
        delta = tuple(d + r.i16() for d in delta)
    return {"eid": eid, "delta": delta}


def move_entity_pos_rot(r):
    return {**move_entity_pos(r), "yaw": r.angle(), "pitch": r.angle()}


def move_entity_rot(r):
    eid = r.varint()
    r.bool()  # on ground
    return {"eid": eid, "yaw": r.angle(), "pitch": r.angle()}


def rotate_head(r):
    return {"eid": r.varint(), "head_yaw": r.angle()}


def entity_position_sync(r):
    eid = r.varint()
    if r.varint() == 0:
        position = vec3(r)
    else:
        path = r.list(lambda: (vec3(r), r.varint()))
        if not path:
            raise wire.WireError("empty path of an entity")
        position = path[-1][0]
        r.bool()  # start immediately
    return {"eid": eid, "position": position, "yaw": r.f32(), "pitch": r.f32(), "head_yaw": r.f32()}


def teleport_entity(r):
    eid, position = r.varint(), vec3(r)
    vec3(r)  # velocity
    return {"eid": eid, "position": position, "yaw": r.f32(), "pitch": r.f32(), "relative": r.i32()}


def set_passengers(r):
    return {"vehicle": r.varint(), "passengers": r.list(r.varint)}


def set_entity_motion(r):
    return {"eid": r.varint(), "velocity": low_precision_vec3(r)}


def add_entity_motion(r):
    return {"eid": r.varint(), "velocity": low_precision_vec3(r)}


def set_entity_data(r):
    """Only the pose. It is among the first fields, which have simple types; what follows is not needed."""
    readers = {0: r.i8, 1: r.varint, 6: lambda: r.optional(r.nbt), 8: r.bool, 20: r.varint}
    eid, pose = r.varint(), None
    while (index := r.u8()) <= ENTITY_POSE_INDEX:
        serializer = r.varint()
        if serializer not in readers:
            raise wire.WireError(f"unexpected type {serializer} of entity field {index}")
        value = readers[serializer]()
        if index == ENTITY_POSE_INDEX:
            pose = value
    return {"eid": eid, "pose": pose}


# ---- inventory

def container_set_content(r):
    return {"window_id": r.varint(), "state_id": r.varint(),
            "slots": r.list(lambda: item_stack(r)), "carried": item_stack(r)}


def container_set_slot(r):
    return {"window_id": r.varint(), "state_id": r.varint(), "slot": r.i16(), "itemstack": item_stack(r)}


def set_player_inventory(r):
    return {"index": r.varint(), "itemstack": item_stack(r)}


def set_cursor_item(r):
    return {"itemstack": item_stack(r)}


def set_held_slot(r):
    return {"active_slot": r.varint()}


def open_screen(r):
    return {"window_id": r.varint()}


def mount_screen_open(r):
    return {"window_id": r.varint()}


def container_close(r):
    return {"window_id": r.varint()}


CLIENTBOUND = {f.__name__: f for f in (
    login, respawn, player_position, player_rotation, set_health, update_attributes,
    player_info_update, player_info_remove, player_chat, system_chat,
    level_chunk_with_light, forget_level_chunk, block_update, section_blocks_update, block_entity_data,
    add_entity, remove_entities, move_entity_pos, move_entity_pos_rot, move_entity_rot, rotate_head,
    entity_position_sync, teleport_entity, set_passengers, set_entity_motion, add_entity_motion, set_entity_data,
    container_set_content, container_set_slot, set_player_inventory, set_cursor_item, set_held_slot,
    open_screen, mount_screen_open, container_close,
)}


# ---- serverbound

def intention(protocol, host, port):
    return wire.varint(protocol) + wire.string(host) + struct.pack(">H", port) + wire.varint(2)


def client_information(locale, view_distance):
    return (wire.string(locale) + struct.pack(">b", view_distance)
            + wire.varint(0) + b"\x01" + b"\x7f"  # all chat, with colours, all parts of the skin
            + wire.varint(1) + b"\x00" + b"\x01" + wire.varint(2))  # right hand, no filter, listed, few particles


def accept_teleportation(teleport_id, position, yaw, pitch):
    return wire.varint(teleport_id) + struct.pack(">dddff", *position.tuple, yaw, pitch)


def move_player_pos_rot(position, yaw, pitch, on_ground, collided):
    if not all(map(math.isfinite, (*position.tuple, yaw, pitch))):
        raise ValueError(f"cannot move to {position} {yaw} {pitch}")
    return struct.pack(">dddffB", *position.tuple, yaw, pitch, on_ground | collided << 1)


def player_input(jump, sneak):
    return struct.pack(">B", jump << 4 | sneak << 5)


def chat(message, timestamp, seen):
    """Without a signature, which servers in offline mode accept. Seen is the number of signed messages received."""
    return (wire.string(message) + struct.pack(">qq", timestamp, 0) + b"\x00"
            + wire.varint(seen) + b"\x00\x00\x00" + b"\x01")


def container_click(window_id, state_id, slot, button, mode):
    """Says that nothing changed and nothing is held, so the server answers with everything that did."""
    return (wire.varint(window_id) + wire.varint(state_id) + struct.pack(">hb", slot, button) + wire.varint(mode)
            + b"\0\0")

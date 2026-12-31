"""Layout of the packets that the bot understands. The rest is skipped.

CLIENTBOUND has decoders of the packets of the play phase, which return the arguments of the event of the same
name (see eventregister). The functions at the end build the bodies of the serverbound packets.
"""

import math
import struct

from . import entity_data, gamedata, wire
from .chunk import SECTION_SIZE, Chunk, Section, read_longs, read_state
from .components import item_stack
from .utils import Vector

# flags of player_position
REL_X, REL_Y, REL_Z, REL_YAW, REL_PITCH, REL_DX, REL_DY, REL_DZ, REL_ROTATE = (1 << i for i in range(9))

KEEP_ATTRIBUTES, KEEP_ENTITY_DATA = 1, 2  # flags of respawn

GAME_MODE_CHANGED = 3  # among the kinds of game_event

POSE_CROUCHING = 5
EQUIPMENT_SLOTS = ("mainhand", "offhand", "feet", "legs", "chest", "head", "body", "saddle")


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
    info = spawn_info(r)
    r.bool()  # online mode
    r.bool()  # only signed messages
    return {"eid": eid, **info}


def respawn(r):
    info, flags = spawn_info(r), r.u8()
    return {**info, "keep_attributes": bool(flags & KEEP_ATTRIBUTES), "keep_data": bool(flags & KEEP_ENTITY_DATA)}


def player_position(r):
    return {"teleport_id": r.varint(), "position": vec3(r), "velocity": vec3(r),
            "yaw": r.f32(), "pitch": r.f32(), "relative": r.i32()}


def player_rotation(r):
    return {"yaw": r.f32(), "relative_yaw": r.bool(), "pitch": r.f32(), "relative_pitch": r.bool()}


def player_look_at(r):
    """Turn the bot to a point, from its eyes or from its feet. When it is an entity, the point is where it was."""
    out = {"from_eyes": r.varint() == 1, "point": vec3(r)}
    if r.bool():
        r.varint(), r.varint()  # the entity, and its feet or eyes
    return out


def set_health(r):
    return {"health": r.f32(), "food": r.varint(), "saturation": r.f32()}


def set_experience(r):
    return {"progress": r.f32(), "level": r.varint(), "total": r.varint()}


def game_event(r):
    """A change of the game mode, rain and so on."""
    return {"kind": r.u8(), "value": r.f32()}


def set_time(r):
    """Ticks since the world began, and for some of the clocks (day and night) ticks, a part of a tick and speed."""
    return {"game_time": r.i64(),
            "clocks": dict(r.list(lambda: (r.varint(), (r.varlong(), r.f32(), r.f32()))))}


def update_mob_effect(r):
    out = {"eid": r.varint(), "effect": r.varint(), "strength": r.varint(), "duration": r.varint()}
    r.u8()  # how it is shown
    return out


def remove_mob_effect(r):
    return {"eid": r.varint(), "effect": r.varint()}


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
    names, game_modes = {}, {}
    for _ in range(r.varint()):
        uuid = r.uuid()
        if actions & 0x01:
            names[uuid] = game_profile(r)
        if actions & 0x02:
            r.optional(lambda: (r.uuid(), r.i64(), r.bytes(r.varint()), r.bytes(r.varint())))
        if actions & 0x04:
            game_modes[uuid] = r.varint()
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
    return {"names": names, "game_modes": game_modes}


def player_info_remove(r):
    return {"uuids": r.list(r.uuid)}


def chat_decoration(r):
    return r.string(), r.list(r.varint), r.nbt()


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
    chat_type = r.varint() - 1
    if chat_type == -1:  # it is not in the registry, how to show and how to read it aloud follows
        chat_decoration(r)
        chat_decoration(r)
    r.nbt()  # name of the sender
    r.optional(r.nbt)  # name of the receiver
    return {"sender": sender, "message": message, "signed": signature is not None, "chat_type": chat_type}


STOP_SLEEPING, START_SPRINTING, STOP_SPRINTING = 0, 1, 2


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


def skip_light(r):
    for _ in range(4):  # which sections have light from the sky or from blocks, and which have none
        r.bytes(r.varint())
    for _ in range(2):
        r.list(lambda: r.bytes(r.varint()))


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
    skip_light(r)
    return {"chunk": Chunk(x, z, None, sections), "signs": signs}


def block_changed_ack(r):
    """Everything that the bot did to blocks up to this number is done, and the blocks were sent before."""
    return {"sequence": r.varint()}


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
            "velocity": low_precision_vec3(r), "pitch": r.angle(), "yaw": r.angle(), "head_yaw": r.angle(),
            "extra": r.varint()}  # depends on the kind, for example the block of a falling block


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
    look = {"yaw": r.f32(), "pitch": r.f32(), "head_yaw": r.f32()}
    r.bool()  # on ground
    return {"eid": eid, "position": position, **look}


def teleport_entity(r):
    eid, position, velocity = r.varint(), vec3(r), vec3(r)
    look = {"yaw": r.f32(), "pitch": r.f32(), "relative": r.i32()}
    r.bool()  # on ground
    return {"eid": eid, "position": position, "velocity": velocity, **look}


def set_passengers(r):
    return {"vehicle": r.varint(), "passengers": r.list(r.varint)}


def set_entity_link(r):
    """A lead. Who holds it is 0 when nobody does any more."""
    return {"eid": r.i32(), "holder": r.i32()}


def set_entity_motion(r):
    return {"eid": r.varint(), "velocity": low_precision_vec3(r)}


def add_entity_motion(r):
    return {"eid": r.varint(), "velocity": low_precision_vec3(r)}


def set_entity_data(r):
    """Only the fields that have changed."""
    return {"eid": r.varint(), "data": entity_data.read(r)}


def set_equipment(r):
    """What the entity holds and wears now, only the slots that have changed."""
    eid, equipment, more = r.varint(), {}, True
    while more:
        slot = r.u8()
        more = slot & 0x80
        slot &= 0x7F
        if slot >= len(EQUIPMENT_SLOTS):
            raise wire.WireError(f"unknown equipment slot {slot}")
        equipment[EQUIPMENT_SLOTS[slot]] = item_stack(r)
    return {"eid": eid, "equipment": equipment}


def take_item_entity(r):
    """Somebody has picked up an item from the ground, or an arrow or a ball of experience."""
    return {"eid": r.varint(), "taker": r.varint(), "count": r.varint()}


def damage_event(r):
    """The attacker is None when nobody did it. An arrow is the direct cause and who shot it the attacker.

    The kind is an index to connection.registries["minecraft:damage_type"].
    """
    return {"eid": r.varint(), "kind": r.varint(), "attacker": entity_data.number_or_none(r),
            "direct": entity_data.number_or_none(r), "position": r.optional(lambda: vec3(r))}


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


def container_set_data(r):
    """A number that the window shows, for example how far a furnace is."""
    return {"window_id": r.varint(), "index": r.i16(), "value": r.i16()}


def open_screen(r):
    return {"window_id": r.varint(), "menu": r.varint(), "title": r.text()}


def mount_screen_open(r):
    return {"window_id": r.varint(), "columns": r.varint(), "eid": r.i32()}


def container_close(r):
    return {"window_id": r.varint()}


CLIENTBOUND = {f.__name__: f for f in (
    login, respawn, player_position, player_rotation, player_look_at, set_health, update_attributes, set_experience,
    game_event, set_time, update_mob_effect, remove_mob_effect,
    player_info_update, player_info_remove, player_chat, system_chat,
    level_chunk_with_light, forget_level_chunk, block_update, section_blocks_update, block_entity_data,
    block_changed_ack,
    add_entity, remove_entities, move_entity_pos, move_entity_pos_rot, move_entity_rot, rotate_head,
    entity_position_sync, teleport_entity, set_passengers, set_entity_link, set_entity_motion, add_entity_motion,
    set_entity_data,
    set_equipment, take_item_entity, damage_event,
    container_set_content, container_set_slot, set_player_inventory, set_cursor_item, set_held_slot,
    open_screen, mount_screen_open, container_close, container_set_data,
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


def player_input(jump, sneak, sprint=False):
    return struct.pack(">B", jump << 4 | sneak << 5 | sprint << 6)


def chat(message, timestamp, seen):
    """Without a signature, which servers in offline mode accept. Seen is the number of signed messages received."""
    return (wire.string(message) + struct.pack(">qq", timestamp, 0) + b"\x00"
            + wire.varint(seen) + b"\x00\x00\x00" + b"\x01")


DIG_START, DIG_ABORT, DIG_STOP = 0, 2, 3


def player_action(action, coords, face, sequence):
    """Digging. The server answers with block_changed_ack and the same sequence, after the change of the block."""
    return wire.varint(action) + wire.position(*coords.tuple) + struct.pack(">b", face) + wire.varint(sequence)


def use_item_on(coords, face, point, sequence):
    """A click with the main hand. The point is from the corner of the block. The server answers like to digging."""
    return (wire.varint(0) + wire.position(*coords.tuple) + wire.varint(face)
            + struct.pack(">fff??", *point.tuple, False, False) + wire.varint(sequence))


def use_item(sequence, yaw, pitch):
    """With the main hand, for example to eat."""
    return wire.varint(0) + wire.varint(sequence) + struct.pack(">ff", yaw, pitch)


def player_command(eid, action):
    return wire.varint(eid) + wire.varint(action) + wire.varint(0)


def attack(eid):
    """The server refuses it when the bot is too far or something is between."""
    return wire.varint(eid)


def container_click(window_id, state_id, slot, button, mode):
    """Says that nothing changed and nothing is held, so the server answers with everything that did."""
    return (wire.varint(window_id) + wire.varint(state_id) + struct.pack(">hb", slot, button) + wire.varint(mode)
            + b"\0\0")

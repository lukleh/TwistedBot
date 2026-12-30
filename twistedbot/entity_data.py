"""What the server says about an entity besides its place: health, burning, what an item on the ground is and so on.

The values have no length on the wire, so every kind has to be understood. Which entity has which fields is in
gamedata.ENTITY_FIELDS.
"""

from . import gamedata
from .components import f32, f64, holder, i32, item_stack, lst, opt, patch, profile, rec, string, text, uuid, v
from .wire import Reader, WireError

END = 0xFF
POSE = 6  # the number of the field, the same for every entity
position = Reader.position

PARTICLES = {  # the others have nothing but the kind
    "block": v,
    "block_marker": v,
    "dust_pillar": v,
    "block_crumble": v,
    "geyser": i32,
    "geyser_base": rec(i32, f32),
    "geyser_poof": rec(i32, f32),
    "geyser_plume": i32,
    "dragon_breath": f32,
    "dust": rec(i32, f32),
    "dust_color_transition": rec(i32, i32, f32),
    "effect": rec(i32, f32),
    "entity_effect": i32,
    "falling_dust": v,
    "tinted_leaves": i32,
    "sculk_charge": f32,
    "flash": i32,
    "instant_effect": rec(i32, f32),
    "item": rec(v, v, patch),
    "vibration": rec(lambda r: position(r) if r.varint() == 0 else (r.varint(), r.f32()), v),
    "trail": rec(f64, f64, f64, i32, v),
    "current_down": f32,
    "bubble_column_up": f32,
    "shriek": v,
}

if different := PARTICLES.keys() ^ set(gamedata.PARTICLES_WITH_DATA):
    raise ImportError(f"entity_data.py and the data file differ in particles: {', '.join(sorted(different))}")


def particle(r):
    kind = r.varint()
    if not 0 <= kind < len(gamedata.PARTICLES):
        raise WireError(f"unknown particle {kind}")
    name = gamedata.PARTICLES[kind]
    return name, PARTICLES[name](r) if name in PARTICLES else None


def number_or_none(r):
    """Sent as the number plus one, 0 for none."""
    number = r.varint()
    return number - 1 if number else None


KINDS = {
    "byte": Reader.i8,
    "int": v,
    "long": Reader.varlong,
    "float": f32,
    "string": string,
    "component": text,
    "optional_component": opt(text),
    "item_stack": item_stack,
    "boolean": Reader.bool,
    "rotations": rec(f32, f32, f32),
    "block_pos": position,
    "optional_block_pos": opt(position),
    "optional_living_entity_reference": opt(uuid),
    "particle": particle,
    "particles": lst(particle),
    "villager_data": rec(v, v, v),
    "optional_global_pos": opt(rec(string, position)),
    "painting_variant": holder(rec(v, v, string, opt(text), opt(text))),
    "vector3": rec(f32, f32, f32),
    "quaternion": rec(f32, f32, f32, f32),
    "resolvable_profile": profile,
    # one number, an id in a registry or a choice from a list; an absent state of a block is 0, which is also air
    **dict.fromkeys(("direction", "block_state", "optional_block_state", "pose", "cat_variant", "cat_sound_variant",
                     "cow_variant", "cow_sound_variant", "wolf_variant", "wolf_sound_variant", "frog_variant",
                     "pig_variant", "pig_sound_variant", "chicken_variant", "chicken_sound_variant",
                     "zombie_nautilus_variant", "sniffer_state", "armadillo_state", "copper_golem_state",
                     "weathering_copper_state", "humanoid_arm", "dye_color"), v),
    "optional_unsigned_int": number_or_none,
}

if different := KINDS.keys() ^ set(gamedata.ENTITY_VALUE_KINDS):
    raise ImportError(f"entity_data.py and the data file differ in kinds: {', '.join(sorted(different))}")
if different := PARTICLES.keys() - set(gamedata.PARTICLES):
    raise ImportError(f"particles that the data file does not have: {', '.join(sorted(different))}")
READERS = [KINDS[name] for name in gamedata.ENTITY_VALUE_KINDS]  # by the number on the wire


def read(r):
    """Number of the field -> its new value"""
    data = {}
    while (index := r.u8()) != END:
        kind = r.varint()
        if not 0 <= kind < len(READERS):
            raise WireError(f"unknown kind {kind} of entity field {index}")
        data[index] = READERS[kind](r)
    return data


def named(etype, data):
    """The same with the names of the fields."""
    names = gamedata.ENTITY_FIELDS[etype]
    if not all(index < len(names) for index in data):
        raise WireError(f"{gamedata.ENTITIES[etype]} has no fields {sorted(data)}")
    return {names[index]: value for index, value in data.items()}

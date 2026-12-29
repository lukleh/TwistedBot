"""Item stacks. Their data components have no length on the wire, so every kind has to be understood to skip it.

COMPONENTS follows the order of the registry minecraft:data_component_type.
"""

from . import gamedata
from .wire import Reader, WireError

i32, f32, f64, i64 = Reader.i32, Reader.f32, Reader.f64, Reader.i64
v, boolean, string, uuid, nbt = Reader.varint, Reader.bool, Reader.string, Reader.uuid, Reader.nbt
text = nbt


def unit(r):
    return True


def opt(read):
    return lambda r: read(r) if r.bool() else None


def lst(read):
    def read_list(r):
        count = r.varint()
        if count < 0 or count > r.remaining:
            raise WireError(f"list of {count} elements does not fit")
        return [read(r) for _ in range(count)]
    return read_list


def rec(*reads):
    return lambda r: tuple(read(r) for read in reads)


def either(first, second):
    return lambda r: first(r) if r.bool() else second(r)


def holder(direct):
    """Id in a registry plus one, or 0 and the value itself."""
    def read_holder(r):
        n = r.varint()
        return direct(r) if n == 0 else n - 1
    return read_holder


def holderset(r):
    """Number of ids plus one and the ids, or 0 and the name of a tag."""
    n = r.varint()
    return r.string() if n == 0 else [r.varint() for _ in range(n - 1)]


def tagged(reads):
    def read_tagged(r):
        kind = r.varint()
        if kind not in reads:
            raise WireError(f"unknown kind {kind}")
        return kind, reads[kind](r)
    return read_tagged


def patch(r):
    """Differences from the usual components of the item."""
    added, removed = r.varint(), r.varint()
    out = {}
    for _ in range(added):
        kind = r.varint()
        out[kind] = component(r, kind)
    for _ in range(removed):
        out[r.varint()] = None
    return out


def component(r, kind):
    if not 0 <= kind < len(COMPONENTS):
        raise WireError(f"unknown data component {kind}")
    return COMPONENTS[kind](r)


def typed_component(r):
    kind = r.varint()
    return kind, component(r, kind)


def template(r):
    """Item stack inside of a component; unlike elsewhere the item is before the count."""
    return r.varint(), r.varint(), patch(r)


def effect_details(r):
    return r.varint(), r.varint(), r.bool(), r.bool(), r.bool(), opt(effect_details)(r)


sound = holder(rec(string, opt(f32)))
osound = opt(sound)
effect = rec(v, effect_details)
consume_effect = tagged({0: rec(lst(effect), f32), 1: holderset, 2: unit, 3: rec(f32, boolean), 4: sound})
display = tagged({0: unit, 1: unit, 2: text})
properties = lst(rec(string, string, opt(string)))
profile = rec(either(rec(uuid, string, properties), rec(opt(string), opt(uuid), properties)),
              opt(string), opt(string), opt(string), opt(boolean))
block_predicate = rec(
    opt(holderset),
    opt(lst(rec(string, either(string, rec(opt(string), opt(string)))))),
    opt(nbt),
    lst(typed_component),
    lst(rec(either(v, v), nbt)),
)
kinetic = opt(rec(v, f32, f32))
explosion = rec(v, lst(i32), lst(i32), boolean, boolean)
trim_material = holder(rec(string, text))
trim_pattern = holder(rec(string, text, boolean))
sign = rec(text, text, text, text, opt(rec(text, text, text, text)), v, boolean)
number_or_name = either(i32, string)
float_or_name = either(f32, string)

COMPONENTS = [
    nbt, v, v, v, unit, rec(boolean, boolean, f32), text, f32, v, text,  # 0 custom_data
    string, lst(text), v, lst(rec(v, v)), lst(block_predicate), lst(block_predicate),  # 10 item_model
    lst(rec(v, string, f64, v, v, display)),  # 16 attribute_modifiers
    rec(lst(f32), lst(boolean), lst(string), lst(i32)), rec(boolean, boolean, lst(v)), v,  # 17 custom_model_data
    unit, boolean, nbt, rec(v, f32, boolean),  # 20 creative_slot_lock
    rec(f32, v, osound, boolean, lst(consume_effect)), template, rec(f32, opt(string)), holderset,  # 24 consumable
    rec(lst(rec(holderset, opt(f32), opt(boolean))), f32, v, boolean), rec(v, f32),  # 28 tool
    rec(f32, f32, f32, f32, f32, f32),  # 30 attack_range
    v, rec(v, osound, opt(string), opt(string), opt(holderset),  # 31 enchantable, 32 equippable
           boolean, boolean, boolean, boolean, boolean, osound),
    holderset, unit, string, lst(consume_effect),  # 33 repairable
    rec(f32, f32, lst(rec(f32, opt(holderset), f32, f32)), f32, f32, f32, opt(holderset), osound, osound),  # 37
    rec(boolean, boolean, osound, osound),  # 38 piercing_weapon
    rec(v, v, kinetic, kinetic, kinetic, f32, f32, osound, osound), rec(v, v), rec(v, v), v,  # 39 kinetic_weapon
    v, v, nbt, lst(rec(v, v)), v, i32, v, nbt, v, lst(template), lst(template),  # 43 block_transformer
    rec(opt(v), opt(i32), lst(effect), opt(string)), f32, lst(rec(v, v)),  # 54 potion_contents
    lst(rec(string, opt(string))),  # 57 writable_book_content
    rec(string, opt(string), string, v, lst(rec(text, opt(text))), boolean),  # 58 written_book_content
    rec(trim_material, trim_pattern), nbt, rec(v, nbt), nbt, rec(v, nbt),  # 59 trim
    holder(rec(sound, f32, f32, v, text)), trim_material, v,  # 64 instrument
    holder(rec(sound, text, f32, v)), holderset, nbt,  # 67 jukebox_playable
    rec(opt(rec(string, i64)), boolean), explosion, rec(v, lst(explosion)), profile, string,  # 70 lodestone_tracker
    lst(rec(holder(rec(string, string)), v)), v,  # 75 banner_patterns
    rec(opt(template), opt(template), opt(template), opt(template)), lst(opt(template)),  # 77 pot_decorations
    lst(rec(string, string)), lst(rec(v, nbt, v, v)), template, nbt, nbt, sound,  # 79 block_state
    number_or_name, rec(number_or_name, float_or_name), rec(number_or_name, float_or_name),  # 85 compostable
    rec(holderset, f32),  # 88 mob_visibility
    *[v] * 21,  # 89 villager/variant
    holder(rec(v, v, string, opt(text), opt(text))),  # 110 painting/variant
    *[v] * 8,  # 111 llama/variant
    sign, sign, unit, v,  # 119 sign_text_front
]

if len(COMPONENTS) != len(gamedata.COMPONENTS):
    raise ImportError("components.py does not match the version of Minecraft in the data file")


class ItemStack:
    def __init__(self, item_id, count):
        self.name = gamedata.ITEMS[item_id]
        self.count = count

    def __repr__(self):
        return f"{self.count}x {self.name}"


def item_stack(r):
    """An item stack, None for an empty slot."""
    count = r.varint()
    if count <= 0:
        return None
    stack = ItemStack(r.varint(), count)
    patch(r)
    return stack

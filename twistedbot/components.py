"""Item stacks. Their data components have no length on the wire, so every kind has to be understood to skip it."""

import copy
import functools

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
        kind = r.varint()
        if not 0 <= kind < len(COMPONENTS):
            raise WireError(f"unknown data component {kind}")
        out[kind] = None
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
    item_id, count = r.varint(), r.varint()
    return changed_stack(r, item_id, count)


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

DECODERS = {
    "custom_data": nbt,
    "max_stack_size": v,
    "max_damage": v,
    "damage": v,
    "unbreakable": unit,
    "use_effects": rec(boolean, boolean, f32),
    "custom_name": text,
    "minimum_attack_charge": f32,
    "damage_type": v,
    "item_name": text,
    "item_model": string,
    "lore": lst(text),
    "rarity": v,
    "enchantments": lst(rec(v, v)),
    "can_place_on": lst(block_predicate),
    "can_break": lst(block_predicate),
    "attribute_modifiers": lst(rec(v, string, f64, v, v, display)),
    "custom_model_data": rec(lst(f32), lst(boolean), lst(string), lst(i32)),
    "tooltip_display": rec(boolean, boolean, lst(v)),
    "repair_cost": v,
    "creative_slot_lock": unit,
    "enchantment_glint_override": boolean,
    "intangible_projectile": nbt,
    "food": rec(v, f32, boolean),
    "consumable": rec(f32, v, osound, boolean, lst(consume_effect)),
    "use_remainder": template,
    "use_cooldown": rec(f32, opt(string)),
    "damage_resistant": holderset,
    "tool": rec(lst(rec(holderset, opt(f32), opt(boolean))), f32, v, boolean),
    "weapon": rec(v, f32),
    "attack_range": rec(f32, f32, f32, f32, f32, f32),
    "enchantable": v,
    "equippable": rec(v, osound, opt(string), opt(string), opt(holderset), boolean, boolean, boolean, boolean,
                      boolean, osound),
    "repairable": holderset,
    "glider": unit,
    "tooltip_style": string,
    "death_protection": lst(consume_effect),
    "blocks_attacks": rec(f32, f32, lst(rec(f32, opt(holderset), f32, f32)), f32, f32, f32, opt(holderset), osound,
                          osound),
    "piercing_weapon": rec(boolean, boolean, osound, osound),
    "kinetic_weapon": rec(v, v, kinetic, kinetic, kinetic, f32, f32, osound, osound),
    "attack_animation": rec(v, v),
    "interact_animation": rec(v, v),
    "additional_trade_cost": v,
    "block_transformer": v,
    "villager_food": v,
    "dispense_behavior": nbt,
    "stored_enchantments": lst(rec(v, v)),
    "dye": v,
    "dyed_color": i32,
    "map_id": v,
    "map_decorations": nbt,
    "map_post_processing": v,
    "charged_projectiles": lst(template),
    "bundle_contents": lst(template),
    "potion_contents": rec(opt(v), opt(i32), lst(effect), opt(string)),
    "potion_duration_scale": f32,
    "suspicious_stew_effects": lst(rec(v, v)),
    "writable_book_content": lst(rec(string, opt(string))),
    "written_book_content": rec(string, opt(string), string, v, lst(rec(text, opt(text))), boolean),
    "trim": rec(trim_material, trim_pattern),
    "debug_stick_state": nbt,
    "entity_data": rec(v, nbt),
    "bucket_entity_data": nbt,
    "block_entity_data": rec(v, nbt),
    "instrument": holder(rec(sound, f32, f32, v, text)),
    "provides_trim_material": trim_material,
    "ominous_bottle_amplifier": v,
    "jukebox_playable": holder(rec(sound, text, f32, v)),
    "provides_banner_patterns": holderset,
    "recipes": nbt,
    "lodestone_tracker": rec(opt(rec(string, Reader.position)), boolean),
    "firework_explosion": explosion,
    "fireworks": rec(v, lst(explosion)),
    "profile": profile,
    "note_block_sound": string,
    "banner_patterns": lst(rec(holder(rec(string, string)), v)),
    "base_color": v,
    "pot_decorations": rec(opt(template), opt(template), opt(template), opt(template)),
    "container": lst(opt(template)),
    "block_state": lst(rec(string, string)),
    "bees": lst(rec(v, nbt, v, v)),
    "sulfur_cube_content": template,
    "lock": nbt,
    "container_loot": nbt,
    "break_sound": sound,
    "compostable": number_or_name,
    "cooking_fuel": rec(number_or_name, float_or_name),
    "brewing_fuel": rec(number_or_name, float_or_name),
    "mob_visibility": rec(holderset, f32),
    "villager/variant": v,
    "wolf/variant": v,
    "wolf/sound_variant": v,
    "wolf/collar": v,
    "fox/variant": v,
    "salmon/size": v,
    "parrot/variant": v,
    "tropical_fish/pattern": v,
    "tropical_fish/base_color": v,
    "tropical_fish/pattern_color": v,
    "mooshroom/variant": v,
    "rabbit/variant": v,
    "pig/variant": v,
    "pig/sound_variant": v,
    "cow/variant": v,
    "cow/sound_variant": v,
    "chicken/variant": v,
    "chicken/sound_variant": v,
    "zombie_nautilus/variant": v,
    "frog/variant": v,
    "horse/variant": v,
    "painting/variant": holder(rec(v, v, string, opt(text), opt(text))),
    "llama/variant": v,
    "axolotl/variant": v,
    "cat/variant": v,
    "cat/sound_variant": v,
    "cat/collar": v,
    "sheep/color": v,
    "shulker/color": v,
    "provides_pottery_pattern": v,
    "sign_text_front": sign,
    "sign_text_back": sign,
    "waxed": unit,
    "cushion/color": v,
}

if different := DECODERS.keys() ^ set(gamedata.COMPONENTS):
    raise ImportError(f"components.py and the data file differ in components: {', '.join(sorted(different))}")
COMPONENTS = [DECODERS[name] for name in gamedata.COMPONENTS]  # by the number on the wire


@functools.cache
def usual_components(item_id):
    """What the item has from the start: name -> value."""
    out = {}
    for index in gamedata.ITEM_COMPONENTS[item_id]:
        kind, value = typed_component(Reader(bytes.fromhex(gamedata.COMPONENT_VALUES[index])))
        out[gamedata.COMPONENTS[kind]] = value
    return out


class ItemStack:
    """Changes are the components in which it differs from others of its kind, None for those it does not have."""

    def __init__(self, item_id, count, changes=None):
        self.item_id = item_id
        self.name = gamedata.ITEMS[item_id]
        self.count = count
        self.changes = changes or {}

    def get(self, component, default=None):
        """Value of a data component, for example damage or max_stack_size. See DECODERS for the form."""
        value = self.changes[component] if component in self.changes \
            else copy.deepcopy(usual_components(self.item_id).get(component))  # the usual ones belong to all stacks
        return default if value is None else value

    def __repr__(self):
        return f"{self.count}x {self.name}"


def item_stack(r):
    """An item stack, None for an empty slot."""
    count = r.varint()
    if count <= 0:
        return None
    return changed_stack(r, r.varint(), count)


def changed_stack(r, item_id, count):
    return ItemStack(item_id, count, {gamedata.COMPONENTS[kind]: value for kind, value in patch(r).items()})

"""What is good to know of a thing beside the ways: armour, damage, light, health."""

from .book import used
from .game import strip


def add(book, game):
    for name, components in game.components.items():
        facts = book.facts[f"item:{name}"]
        for modifier in components.get("attribute_modifiers", []):
            kind, amount = strip(modifier["type"]), modifier["amount"]
            if kind == "armor" and amount:
                facts["armour"] = amount
            elif kind == "attack_damage":
                facts["damage"] = 1 + amount  # the hand alone does one
    for block, light in game.tables["light"]:
        book.facts[f"block:{block}"]["light"] = int(light)
    for block, hardness in game.hardness.items():
        book.facts[f"block:{block}"]["hardness"] = hardness
    for mob, attributes in game.attributes.items():
        facts = book.facts[f"mob:{mob}"]
        facts["health"] = attributes["max_health"]
        if damage := attributes.get("attack_damage"):
            facts["damage"] = damage
        if armour := attributes.get("armor"):
            facts["armour"] = armour
        if game.category[mob] == "monster":
            facts["hostile"] = True


def special_ones(book):
    """Who has ripe wheat, a farmer or a pickaxe with silk touch has wheat, a villager and a pickaxe."""
    special = {}
    for w in book.ways:
        for name in [g[0] for g in w["gives"]]:
            plain, brace, _ = name.partition("{")
            if brace:
                special.setdefault(plain, set()).add(name)
    for plain, names in sorted(special.items()):
        book.way("none", plain, used(sorted(names)), source="a special one is one too")

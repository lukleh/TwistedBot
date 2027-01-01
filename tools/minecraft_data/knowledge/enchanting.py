"""Enchantments: from the table, with a book at the anvil, and what each does."""

import json

from . import costs
from .book import item, part, there, used
from .game import strip

TABLE_LEVEL = 30  # with all fifteen shelves
SHELVES = 15
PRICE = 3  # levels and lapis for the best one of the three
ANVILS = ["block:anvil", "block:chipped_anvil", "block:damaged_anvil"]
USES_OF_ANVIL = 25  # known: one use in eight or so makes it worse, and the third time it is gone


def add(book, game):
    drawn = game.tag("in_enchanting_table", "enchantment")
    shelves = there("block:bookshelf", SHELVES)
    paid = points(TABLE_LEVEL) - points(TABLE_LEVEL - PRICE)
    for name in [*(n for n, c in game.components.items() if "enchantable" in c), "book"]:
        value = game.components[name].get("enchantable", {"value": 1})["value"]
        fit = [n for n in drawn if name == "book" or name in game.any_of(game.enchantments[n]["supported_items"])]
        result = "enchanted_book" if name == "book" else name
        for enchantment, chance in first_drawn(game, fit, value).items():
            book.way("enchant", {item(result, enchantment): chance}, used(item(name)),
                     used(item("lapis_lazuli"), PRICE), used("other:experience", paid),
                     there("other:experience", points(TABLE_LEVEL) - paid),
                     there("block:enchanting_table"), shelves, ticks=costs.ENCHANT,
                     source="EnchantmentMenu.getEnchantmentList")
    for enchantment, content in game.enchantments.items():
        for name in game.any_of(content["supported_items"]):
            levels = max(1, content["anvil_cost"] // 2)
            book.way("anvil", item(name, enchantment), used(item(name)), used(item("enchanted_book", enchantment)),
                     used("other:experience", points(levels)), part(ANVILS, USES_OF_ANVIL), ticks=costs.ENCHANT,
                     source="AnvilMenu.createResult")
        with_it = [item(n, enchantment) for n in ["enchanted_book", *game.any_of(content["supported_items"])]]
        book.way("none", f"enchantment:{enchantment}", there(with_it), source="an item that has it")
        for step in content.get("effects", {}).get("minecraft:location_changed", []):
            if state := step["effect"].get("block_state"):  # who walks over water with it makes ice
                book.way("place", f"block:{strip(state['id'])}", there(f"enchantment:{enchantment}"),
                         there("block:water"), ticks=costs.WALK, source=f"enchantment/{enchantment}")
        book.facts[f"enchantment:{enchantment}"] = {"highest": content["max_level"], "weight": content["weight"]}
    for kind, sentences in json.loads((game.here / "says.json").read_text()).items():
        if set(sentences) != set(game.registries.get("mob_effect" if kind == "effect" else "", game.enchantments)):
            raise SystemExit(f"says.json has not a sentence for each {kind}")
        for name, says in sentences.items():
            book.facts[f"{kind}:{name}"]["says"] = says


def points(level):
    """Experience from nothing to that level, by Player.getXpNeededForNextLevel."""
    return sum(7 + 2 * n if n < 15 else 37 + 5 * (n - 15) if n < 30 else 112 + 9 * (n - 30) for n in range(level))


def first_drawn(game, fit, value):
    """enchantment -> the chance that it is the first one drawn. Others may come with it, which is not counted."""
    out = dict.fromkeys(fit, 0)
    steps, half = 10, value // 4 + 1
    cases = [(a, b, c, d) for a in range(half) for b in range(half) for c in range(steps) for d in range(steps)]
    for a, b, c, d in cases:
        level = TABLE_LEVEL + 1 + a + b
        level = max(1, round(level * (1 + ((c + 0.5) / steps + (d + 0.5) / steps - 1) * 0.15)))
        possible = {n: game.enchantments[n]["weight"] for n in fit if reaches(game.enchantments[n], level)}
        for n, weight in possible.items():
            out[n] += weight / sum(possible.values()) / len(cases)
    return {n: chance for n, chance in out.items() if chance > 0}


def reaches(content, level):
    """Whether some level of the enchantment costs so much."""
    def cost(key, n):
        return content[key]["base"] + content[key]["per_level_above_first"] * (n - 1)
    return any(cost("min_cost", n) <= level <= cost("max_cost", n) for n in range(1, content["max_level"] + 1))

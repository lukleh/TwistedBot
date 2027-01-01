"""Recipes, and what items are good for by their components: fuel, food, compost, what is left of them."""

import collections

from . import costs
from .book import item, items, there, used
from .game import strip
from .places import maps

# These change what is put in and give no other item: colours, copies of a pattern, repairs, bigger maps.
CHANGES_ONLY = {"crafting_dye", "crafting_special_bannerduplicate", "crafting_special_firework_star_fade",
                "crafting_special_mapextending", "crafting_special_repairitem", "crafting_special_shielddecoration",
                "smithing_trim"}  # what of this is a way for somebody stands under "Left out" in KNOWLEDGE.md
# Where the recipe names its ingredients, one place for each.
PARTS = {"crafting_transmute": ("input", "material"), "crafting_special_firework_rocket": ("shell", "fuel"),
         "crafting_special_firework_star": ("fuel", "dye"),
         "crafting_decorated_pot": ("back", "front", "left", "right"),
         "crafting_special_bookcloning": ("source", "material")}
OVENS = {"smelting": "furnace", "blasting": "blast_furnace", "smoking": "smoker"}
HEAT = "other:heat"


def add(book, game):
    for name, recipe in game.files("recipe"):
        add_recipe(book, game, f"recipe/{name}", strip(recipe["type"]), recipe)
    add_components(book, game)


def add_recipe(book, game, source, kind, recipe):
    if kind in CHANGES_ONLY or kind in ("brewing", "crafting_imbue"):  # those two are in potions.py
        return
    if kind in OVENS or kind == "campfire_cooking":
        return cook(book, game, source, kind, recipe)
    if recipe.get("add_material_count_to_result"):  # copies of what is put in, which stays
        for name in game.any_of(recipe["input"]):
            if name in maps(game):  # the copy shows the same place, so it is no way to another one
                continue
            craft(book, game, source, name, 2, [name, recipe["material"]], True)
        return
    result = strip(recipe["result"]["id"])
    count = recipe["result"].get("count", 1)
    if kind == "stonecutting":
        return book.way("cut stone", {item(result): count}, used(items(game.any_of(recipe["ingredient"]))),
                        there("block:stonecutter"), ticks=costs.CUT_STONE, source=source)
    if kind == "smithing_transform":
        needs = [used(items(game.any_of(recipe[part]))) for part in ("base", "addition", "template")]
        return book.way("smith", item(result), *needs, there("block:smithing_table"), ticks=costs.SMITH, source=source)
    if kind == "crafting_shaped":
        rows = [row for row in recipe["pattern"] if row.strip()]
        used_columns = [i for row in rows for i, c in enumerate(row) if c != " "]
        parts = [recipe["key"][c] for row in rows for c in row if c != " "]
        is_small = len(rows) <= 2 and max(used_columns) - min(used_columns) < 2
    elif kind == "crafting_shapeless":
        parts = recipe["ingredients"]
        is_small = len(parts) <= 4
    elif kind in PARTS:
        parts = [recipe[part] for part in PARTS[kind]]
        if kind == "crafting_special_bookcloning":
            count += 1  # the first one stays
        is_small = kind != "crafting_decorated_pot"  # that has one place in the middle of each side
    else:
        raise SystemExit(f"{source}: nobody knows recipes of the type {kind}")
    craft(book, game, source, result, count, parts, is_small)


def craft(book, game, source, result, count, parts, is_small):
    needs, left, itself = collections.Counter(), collections.Counter(), 0
    remains = dict(game.tables["remainder"])
    for part in parts:
        names = game.any_of(part)
        if len(names) > 1:  # to make it from itself, such as a colour from the same colour, is no way to it
            names = [n for n in names if n != result]
        if names == [result]:
            itself += 1
        else:
            needs[tuple(names)] += 1
            if len(names) == 1 and names[0] in remains:
                left[item(remains[names[0]])] += 1
    if itself >= count:
        raise SystemExit(f"{source}: takes as many {result} as it gives")
    station = [] if is_small else [there("block:crafting_table")]
    book.way("craft", {item(result): count - itself} | left, *(used(items(n), c) for n, c in needs.items()), *station,
             ticks=costs.CRAFT if is_small else costs.CRAFT_AT_TABLE, itself=itself, source=source)


def cook(book, game, source, kind, recipe):
    """The files give the same time for all ovens. That a smoker and a blast furnace need half of it, and that their
    fuel burns half as long, is said beside them for the blocks in predicate/block/fast_cooking."""
    result, count = strip(recipe["result"]["id"]), recipe["result"].get("count", 1)
    gives = {item(result): count, "other:experience": recipe["experience"]}
    food = used(items(game.any_of(recipe["ingredient"])))
    time = recipe["cookingtime"]
    if kind == "campfire_cooking":
        return book.way("cook on fire", gives, food, there(["block:campfire", "block:soul_campfire"]), ticks=costs.USE,
                        wait=time / costs.CAMPFIRE_SLOTS, source=source)
    oven = OVENS[kind]
    speed = cooking_number(game, "context_float_provider/cooking/speed_default", oven)
    if speed != cooking_number(game, "context_int_provider/cooking/time_coal", oven, of_burning=True):
        raise SystemExit(f"a {oven} cooks and burns at different speeds, so a piece needs another number of heat")
    book.way("smelt", gives, food, used(HEAT, time), there(f"block:{oven}"), ticks=costs.LOAD_FURNACE,
             wait=time / speed, source=source)


def cooking_number(game, name, oven, of_burning=False):
    """What such a file gives for that oven; of a burning time only by how much it is divided."""
    files = dict(game.files(name.partition("/")[0]))
    value = files[name.partition("/")[2]]
    if of_burning:
        value = value["right"]
    while isinstance(value, dict | str):
        if isinstance(value, str):
            value = files[strip(value)]
        elif strip(value["type"]) == "conditional":
            fast = game.any_of(dict(game.files("predicate"))[strip(value["condition"])]["blocks"], "block")
            value = value["on_true" if oven in fast else "on_false"]
        else:
            raise SystemExit(f"{name}: nobody knows {value}")
    return value


# ---- components

def add_components(book, game):
    numbers = dict(game.files("context_int_provider"))
    remains = dict(game.tables["remainder"])
    for name, components in game.components.items():
        facts = book.facts[item(name)]
        facts["stack"] = components["max_stack_size"]
        if "max_damage" in components:
            facts["durability"] = components["max_damage"]
        if fuel := components.get("cooking_fuel"):
            facts["fuel"] = numbers[strip(fuel["burn_time"])]["left"]
            left = {item(remains[name]): 1} if name in remains else {}
            book.way("smelt", {HEAT: facts["fuel"]} | left, used(item(name)),
                     source=f"component cooking_fuel of {name}")
        if compost := components.get("compostable"):
            chance = chance_of_layer(numbers[strip(compost["layers"])])
            facts["compost"] = chance
            # The first layer always works, six more have to, and the eighth comes by itself.
            book.way("use on block", {"block:composter{level=8}": 1 / (1 + 6 / chance)}, used(item(name)),
                     there("block:composter"), ticks=costs.USE, source=f"component compostable of {name}")
        if "consumable" in components:
            consume(book, name, components, facts)


def chance_of_layer(value):
    parts = value["default"]["distribution"] if isinstance(value, dict) else [{"data": value, "weight": 1}]
    return sum(p["data"] * p["weight"] for p in parts) / sum(p["weight"] for p in parts)


def consume(book, name, components, facts):
    gives = {}
    if food := components.get("food"):
        facts["food"], facts["saturation"] = food["nutrition"], food["saturation"]
        gives["other:food"] = (food["nutrition"], 1)
    if left := components.get("use_remainder"):
        gives[item(strip(left["id"]))] = 1
    if gives:
        ticks = round(components["consumable"].get("consume_seconds", costs.EAT / 20) * 20)
        action = "drink" if components["consumable"].get("animation") == "drink" else "eat"
        book.way(action, gives, used(item(name)), ticks=ticks, source=f"component consumable of {name}")



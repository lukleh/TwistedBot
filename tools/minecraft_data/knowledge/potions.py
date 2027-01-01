"""Potions, tipped arrows, and the effects of all that is eaten or drunk."""

import collections

from . import costs
from .book import item, there, used
from .game import strip

FORMS = ("potion", "splash_potion", "lingering_potion", "tipped_arrow")


def add(book, game):
    for name, recipe in game.files("recipe"):
        kind, source = strip(recipe["type"]), f"recipe/{name}"
        if kind == "brewing":
            brew(book, game, source, recipe)
        elif kind == "crafting_imbue":  # in the middle, and one of the material in each other place of the table
            arrow = strip(recipe["result"]["id"])
            for potion in game.registries["potion"]:
                book.way("craft", {item(arrow, potion): recipe["result"]["count"]},
                         used(item(strip(recipe["source"]), potion)), used(item(strip(recipe["material"])), 8),
                         there("block:crafting_table"), ticks=costs.CRAFT_AT_TABLE, source=source)
        elif name.startswith("suspicious_stew_from_"):
            bowl, *mushrooms, flower = [[item(n) for n in game.any_of(i)] for i in recipe["ingredients"]]
            for effect in recipe["result"]["components"]["minecraft:suspicious_stew_effects"]:
                stew = item("suspicious_stew", strip(effect["id"]))
                book.way("craft", stew, used(bowl), used(mushrooms[0], len(mushrooms)), used(flower), ticks=costs.CRAFT,
                         source=source)
                book.facts[stew]["effects"] = [{"name": strip(effect["id"]), "level": 1, "ticks": effect["duration"]}]
    for stew in [name for name in book.facts if name.startswith("item:suspicious_stew{")]:
        food = game.components["suspicious_stew"]["food"]["nutrition"]
        book.way("eat", {f"effect:{stew[21:-1]}": 1, "other:food": (food, 1), item("bowl"): 1}, used(stew),
                 ticks=costs.EAT, source="SuspiciousStewEffects")
    effects(book, game)


def brew(book, game, source, recipe):
    """Three at once. The fuel is put in by hand, a piece for some of them."""
    numbers = dict(game.files("context_int_provider"))
    fuels = {n: numbers[strip(c["brewing_fuel"]["uses"])] for n, c in game.components.items() if "brewing_fuel" in c}
    before = item(strip(recipe["input"]["item"]), strip(recipe["input"]["potion_contents"]["potions"]))
    potion = strip(recipe["output"]["components"]["minecraft:potion_contents"]["potion"])
    after = item(strip(recipe["output"]["id"]), potion)
    for fuel, uses in fuels.items():
        book.way("brew", {after: 3}, used(before, 3),
                 used([item(n) for n in game.any_of(recipe["reagent"]["item"])]), used(item(fuel), 1 / uses),
                 there("block:brewing_stand"), ticks=costs.LOAD_STAND, wait=costs.BREW, source=source)


def effects(book, game):
    of_potion = collections.defaultdict(list)
    for potion, effect, level, ticks in game.tables["potion"]:
        of_potion[potion].append({"name": effect, "level": int(level) + 1, "ticks": int(ticks)})
    for potion, found in of_potion.items():
        for form, action in zip(FORMS, ("drink", "throw", "throw", None), strict=True):
            scale = game.components[form].get("potion_duration_scale", 1)
            shorter = [e | {"ticks": max(1, round(e["ticks"] * scale))} for e in found]
            book.facts[item(form, potion)]["effects"] = shorter
            if not action:  # an arrow is for others
                continue
            gives = {f"effect:{e['name']}": 1 for e in found}
            if left := game.components[form].get("use_remainder"):
                gives[item(strip(left["id"]))] = 1
            book.way(action, gives, used(item(form, potion)), ticks=costs.EAT if action == "drink" else costs.USE,
                     source=f"Potions, {potion}")
    if water := game.components["potion"].get("use_remainder"):
        for potion in [p for p in game.registries["potion"] if p not in of_potion]:
            book.way("drink", item(strip(water["id"])), used(item("potion", potion)), ticks=costs.EAT,
                     source=f"Potions, {potion}")
    for name, components in game.components.items():
        for action, done in (("eat", components.get("consumable", {}).get("on_consume_effects", [])),
                             ("none", components.get("death_protection", {}).get("death_effects", []))):
            for one in done:
                if strip(one["type"]) == "apply_effects":
                    chance = one.get("probability", 1)
                    found = [{"name": strip(e["id"]), "level": e.get("amplifier", 0) + 1, "ticks": e["duration"]}
                             for e in one["effects"]]
                    book.facts[item(name)].setdefault("effects", []).extend(found)
                    if action == "eat":  # nobody dies to have them
                        book.way("eat", {f"effect:{e['name']}": chance for e in found}, used(item(name)),
                                 ticks=costs.EAT, source=f"component consumable of {name}")

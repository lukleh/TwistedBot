"""Blocks that come from what the player does with an item: placed, planted, put into a pot, changed by a tool."""

from . import costs
from .book import item, tool, used
from .game import strip

FULL_CAULDRONS = {"water_cauldron", "lava_cauldron", "powder_snow_cauldron"}  # placed empty; filling is in rules.json


def add(book, game):
    for block, name in game.item_of.items():
        if name == "air" or block in FULL_CAULDRONS:
            continue
        under = under_plant(game, block)
        if under:
            book.way("plant", f"block:{block}", used(item(name)), used([f"block:{b}" for b in under]),
                     ticks=costs.PLACE, source=f"tags/block/{support(game, block)}")
        else:
            book.way("place", f"block:{block}", used(item(name)), ticks=costs.PLACE, source=f"item {name}")
    for pot, plant in game.tables["pot"]:
        if plant != "air":
            book.way("use on block", f"block:{pot}", used("block:flower_pot"), used(item(game.item_of[plant])),
                     ticks=costs.USE, source=f"FlowerPotBlock of {pot}")
    for cake, candle in game.tables["candle_cake"]:
        book.way("use on block", f"block:{cake}", used("block:cake"), used(item(candle)), ticks=costs.USE,
                 source=f"CandleCakeBlock of {cake}")
    changing(book, game)


def support(game, block):
    """The tag with the blocks on which a plant can stand, if there is one."""
    for name in (f"supports_{block}", "supports_crops" if block in game.tag("crops", "block") else ""):
        if f"data/minecraft/tags/block/{name}.json" in game.names:
            return name
    return None


def under_plant(game, block):
    name = support(game, block)
    return game.tag(name, "block") if name else []


def changing(book, game):
    """An axe takes the bark off, a hoe makes farmland, honeycomb keeps copper as it is, and so on."""
    for name, steps in game.files("block_transformer"):
        items = [i for i in game.items if game.components[i].get("block_transformer") == f"minecraft:{name}"]
        items = items or [name]  # honeycomb is used up; its class says it, and not its components
        lasts = all("max_damage" in game.components[i] for i in items)
        need = tool({item(i): costs.USE for i in items}) if lasts else used([item(i) for i in items])
        for step in steps:
            for rule in step["block_state_provider"]["rules"]:
                then = rule["then"]
                to = strip(then["source"]["id"] if "source" in then else then["id"])
                gives = {f"block:{to}": 1}
                if "loot" in step:
                    gives |= dict.fromkeys(items_in(game.loot[strip(step["loot"])]), 1)
                book.way("use on block", gives, used([f"block:{b}" for b in matched(game, rule["if_true"])]), need,
                         ticks=0 if lasts else costs.USE, source=f"block_transformer/{name}")


def items_in(table):
    return [item(strip(e["name"])) for pool in table["pools"] for e in pool["entries"]]


def matched(game, predicate):
    """The blocks for which it is true, without what it says about the block above."""
    kind = strip(predicate["type"])
    if kind == "all_of":
        return next(m for p in predicate["predicates"] if "offset" not in p for m in [matched(game, p)])
    if kind == "matching_blocks":
        return game.any_of(predicate["blocks"], "block")
    if kind == "matching_block_tag":
        return game.tag(strip(predicate["tag"]), "block")
    raise SystemExit(f"nobody knows predicates of the type {kind}")

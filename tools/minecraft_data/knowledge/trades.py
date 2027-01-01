"""Villagers and wandering traders.

A villager has two of the trades of its level. Who wants another one breaks its job block and places it again, while
nobody has traded with it, or looks for another villager. A higher level comes by trading: each trade gives points, and
what was traded for them is there afterwards.
"""

import collections
import math

from . import costs
from .book import item, there, used
from .drops import ENCHANTS, enchantments_of
from .game import many, strip

TO_PLAYER = 4.5  # 3 to 6 points for each trade


def add(book, game):
    jobs = collections.defaultdict(list)
    for job, block in game.tables["job"]:
        jobs[job].append(f"block:{block}")
    for job, blocks in jobs.items():
        book.way("wait", f"mob:villager{{{job}}}", used("mob:villager"), there(blocks), ticks=costs.USE,
                 wait=costs.TAKES_JOB, source="AssignProfessionFromJobSite")
    trades = dict(game.files("villager_trade"))
    points = {int(level): int(n) for level, n in game.tables["level"]}
    for name, content in game.files("trade_set"):
        offered = game.any_of(content["trades"], "villager_trade")
        who, _, level = name.partition("/")
        level = int(level.removeprefix("level_")) if level.startswith("level_") else 1
        whom = ["mob:wandering_trader"] if who == "wandering_trader" else [grown(who, n) for n in points if n >= level]
        chance = min(1, content["amount"] / len(offered))
        for trade in offered:
            one(book, game, f"villager_trade/{trade}", trades[trade], whom, level, chance)
            if who in jobs:
                for higher in range(level + 1, max(points) + 1):
                    raised(book, f"villager_trade/{trade}", trades[trade], who, higher, chance,
                           points[higher] - points[higher - 1])


def grown(job, level):
    return f"mob:villager{{{job}}}" if level == 1 else f"mob:villager{{{job},level={level}}}"


def raised(book, source, trade, job, level, chance, points):
    """One trade again and again until the villager has the points for the next level."""
    if "merchant_predicate" in trade:  # only some of them have it
        return
    runs, uses = math.ceil(points / trade.get("xp", 1)), trade.get("max_uses", 4)
    gives = {grown(job, level): 1, item(strip(trade["gives"]["id"])): runs * trade["gives"].get("count", 1),
             "other:experience": runs * TO_PLAYER}
    needs = wanted(trade)
    for m in many(trade.get("given_item_modifier", [])):
        if strip(m["type"]) in ENCHANTS:
            needs["item:emerald"] += price(strip(m["type"]), m)
    book.way("trade", gives, *(used(n, runs * min(64, c)) for n, c in needs.items()), used(grown(job, level - 1)),
             once=costs.OTHER_VILLAGER * (1 / chance - 1), ticks=runs * costs.TRADE,
             wait=costs.RESTOCK * (math.ceil(runs / uses) - 1), source=f"{source}, Villager.increaseMerchantCareer")


def wanted(trade):
    needs = collections.Counter()
    for want in [trade["wants"], *many(trade.get("additional_wants", []))]:
        needs[item(strip(want["id"]))] += want.get("count", 1)
    return needs


def one(book, game, source, trade, whom, level, chance):
    name = strip(trade["gives"]["id"])
    count = trade["gives"].get("count", 1)
    kinds, dearer = {}, 0
    for m in many(trade.get("given_item_modifier", [])):
        kind = strip(m["type"])
        if kind in ENCHANTS:
            kinds = enchantments_of(game, kind, m)
            if name != "enchanted_book":
                kinds = {n: s for n, s in kinds.items() if name in game.any_of(game.enchantments[n]["supported_items"])}
                kinds = {n: s / sum(kinds.values()) for n, s in kinds.items()}
            dearer = price(kind, m)
        elif kind == "set_random_potion":
            names = game.any_of(m["options"], "potion")
            kinds = {n: 1 / len(names) for n in names}
        elif kind == "set_potion":
            kinds = {strip(m["id"]): 1}
        elif kind not in ("filtered", "exploration_map", "set_random_dyes", "set_stew_effect"):
            raise SystemExit(f"{source}: nobody knows modifiers of the type {kind}")
    double = set(game.any_of(trade["double_trade_price_enchantments"], "enchantment")
                 if "double_trade_price_enchantments" in trade else ())
    when = []
    if predicate := trade.get("merchant_predicate"):
        variants = many(predicate["predicate"]["minecraft:predicates"]["minecraft:villager/variant"])
        when = [("villager of", 0, 0, sorted(strip(v) for v in variants))]
    needs = wanted(trade)
    if not kinds or name not in ("enchanted_book", "tipped_arrow", "potion"):
        kinds[""] = 1  # an enchanted sword is a sword, whatever it has
    for what, share in kinds.items():  # a villager has one of them, and always the same
        more = dearer * (2 if what in double else 1)
        wants = [used(n, min(64, c + (more if n == "item:emerald" else 0))) for n, c in needs.items()]
        book.way("trade", {item(name, what): count, "other:experience": TO_PLAYER}, *wants,
                 there(whom, 1 if level == 1 else 1 / (chance * share)),  # each of them has to be raised
                 ticks=costs.TRADE, wait=costs.RESTOCK / trade.get("max_uses", 4), when=when, source=source,
                 once=costs.OTHER_VILLAGER * (1 / (chance * share) - 1))


def price(kind, m):
    """What an enchantment adds to the emeralds, on average: by its level, or by the levels that it was drawn with."""
    if kind == "enchant_with_levels":
        levels = m["levels"]
        return levels if isinstance(levels, int) else (levels["min"] + levels["max"]) / 2
    return costs.BOOK_PRICE

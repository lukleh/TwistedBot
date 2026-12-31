"""Why some things cannot be had in survival. What has neither a way nor a reason is missing, and a test finds it.

Reasons are by rule where there is one: a block that is in the world and never becomes an item cannot be picked up, and
what a special thing is made of has to be there. The others stand in rules.json under "none", each with its reason.
"""

import collections
import json

from .book import item
from .potions import FORMS
from .rules import names

KINDS = {"item": "item", "block": "block", "mob_effect": "effect"}


def add(book, game):
    can = reached(book)
    known = book.known = all_things(book, game)
    for name in game.items:
        thing, block = f"item:{name}", f"block:{name}"
        if thing not in can and block in can:
            book.none[thing] = "nobody can pick it up"
    for entry in json.loads((game.here / "rules.json").read_text())["none"]:
        for thing in [t for text in entry["things"] for t in matching(game, text, known)]:
            if thing in can:
                raise SystemExit(f"{thing} has a reason not to be there, and there is a way to it")
            book.none.setdefault(thing, entry["says"])
    for thing in sorted(known - can):
        plain = thing.partition("{")[0]
        if plain != thing and plain in book.none:
            book.none.setdefault(thing, book.none[plain])


def all_things(book, game):
    """What the ways speak of, and all that the game has a name for, so that nothing is left out silently."""
    out = {g[0] for w in book.ways for g in w["gives"]} | {t for w in book.ways for n in w["needs"] for t in n.of}
    out |= {f"{kind}:{n}" for registry, kind in KINDS.items() for n in game.registries[registry]}
    out |= {f"mob:{n}" for n in game.attributes} | {f"enchantment:{n}" for n in game.enchantments}
    out |= {f"place:{n}" for kind in ("worldgen/structure", "worldgen/biome") for n, _ in game.files(kind)}
    return out | {item(form, n) for form in FORMS for n in game.registries["potion"]}


def matching(game, text, known):
    kind, _, name = text.partition(":")
    if name.startswith("*"):
        return [t for t in sorted(known) if t.startswith(kind + ":") and t.endswith(name[1:])]
    return names(game, text, {})


def reached(book):
    """All that somebody with empty hands can get, however long it takes."""
    needed_by = collections.defaultdict(list)
    open_needs = []
    can, new = set(), []
    for i, way in enumerate(book.ways):
        open_needs.append(len(way["needs"]) + (way["itself"] > 0))
        for j, need in enumerate(way["needs"]):
            for thing in need.of:
                needed_by[thing].append((i, j))
        if not open_needs[i]:
            new += [g[0] for g in way["gives"]]
    met = set()
    while new:
        thing = new.pop()
        if thing in can:
            continue
        can.add(thing)
        for i, j in needed_by[thing]:
            if (i, j) not in met:
                met.add((i, j))
                open_needs[i] -= 1
                if not open_needs[i]:
                    new += [g[0] for g in book.ways[i]["gives"]]
    return can

"""Ways that no data file has, because a method does them. They stand in rules.json.

    says     what happens, for people
    class    where it is written, with the methods
    for      name -> values, to write a rule once for many: a list, a tag such as "#item:wool", or a table of Know.java,
             "@weathers" for a pair of names "from,to", or "@colour"
    action   one of those in book.py
    gives    thing -> number
    uses     thing -> number that is used up
    with     things that are there afterwards
    tools    things that wear out by one use
    fight    a mob that has to be killed for it, with any weapon
    ticks, once, wait, grows, danger, itself, when: as in book.py; a word is one of costs.py

"item:a|item:b" is any of them, and "item:#planks" any of the tag.
"""

import itertools
import json

from . import costs
from .book import there, tool, used
from .hands import Hands

FIELDS = {"says", "class", "for", "action", "gives", "uses", "with", "tools", "fight", "ticks", "once", "wait", "grows",
          "danger", "itself", "when"}


def load(game):
    return json.loads((game.here / "rules.json").read_text())["rules"]


def add(book, game):
    hands = Hands(game)
    for rule in load(game):
        if unknown := set(rule) - FIELDS:
            raise SystemExit(f"{rule['says']}: nobody knows {sorted(unknown)}")
        for values in choices(game, rule.get("for", {})):
            one(book, game, hands, rule, values)


def choices(game, given):
    """[{name: value}, ...]: all combinations."""
    parts, tables = [], game.tables | {"colour": [[to.removesuffix("_concrete")] for _, to in game.tables["concrete"]]}
    for names, values in given.items():
        names = names.split(",")
        if isinstance(values, str) and values.startswith("@"):
            rows = tables[values[1:]]
        else:
            rows = [v if isinstance(v, list) else [v] for v in expand(game, values)]
        parts.append([dict(zip(names, row, strict=True)) for row in rows])
    for combination in itertools.product(*parts):
        yield {k: v for part in combination for k, v in part.items()}


def expand(game, values):
    if isinstance(values, str):
        kind, _, name = values[1:].partition(":")
        return game.tag(name, "entity_type" if kind == "mob" else kind)
    return values


def names(game, text, values):
    out = []
    for part in text.format_map(Braces(values)).split("|"):
        kind, _, name = part.partition(":")
        if name.startswith("#"):
            out += [f"{kind}:{n}" for n in game.tag(name[1:], "entity_type" if kind == "mob" else kind)]
        else:
            out.append(part)
    return out


class Braces(dict):
    """"{colour}" is a value of the rule, and "{age=7}" is a property and stays."""

    def __missing__(self, key):
        return "{" + key + "}"


def one(book, game, hands, rule, values):
    needs = [used(names(game, k, values), n) for k, n in rule.get("uses", {}).items()]
    needs += [there(names(game, k, values)) for k in rule.get("with", [])]
    cost = {k: number(rule.get(k, 0), values) for k in ("once", "ticks", "wait", "grows", "danger", "itself")}
    if "tools" in rule:
        needs.append(tool(dict.fromkeys(names(game, rule["tools"], values), cost.pop("ticks"))))
    if "fight" in rule:
        mob = names(game, "mob:" + rule["fight"], values)[0]
        needs += [used(mob), hands.fighting(mob[4:].partition("{")[0])]
        cost["danger"] += hands.danger(mob[4:].partition("{")[0])
    gives = {names(game, k, values)[0]: n for k, n in rule["gives"].items()}
    book.way(rule["action"], gives, *needs, **cost, when=[tuple(c) for c in rule.get("when", [])], source=rule["class"])


def number(cost, values):
    """Also a value of the rule, or a name in costs.py."""
    if isinstance(cost, str):
        return values[cost[1:-1]] if cost.startswith("{") else getattr(costs, cost)
    return cost

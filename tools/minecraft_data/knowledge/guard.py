"""Stops the update when a method has changed that a rule is about, or when there is a new one that may need a rule.

methods.json has a sum of each method that somebody has read, from Know.java:

    in rules       those that rules.json names, also where a mob comes and what it wears. Read them again when they
                   change, and look whether the rule still holds
    gives nothing  those where a player does something and gets nothing that is not known from the data
    not read yet   should be empty

After reading, `know.py WORK --read` writes the new sums.
"""

import collections
import json

# Where a player gets something: he uses a hand, an item or bone meal on something, or it grows, or it dies.
GATES = {"mobInteract", "useItemOn", "useWithoutItem", "useOn", "use", "randomTick", "performBonemeal",
         "dropCustomDeathLoot", "dropAllDeathLoot", "populateDefaultEquipmentSlots"}


def of_rules(rules):
    """What the rules name: "Class.method, Other.method"."""
    return {name for rule in rules for name in rule["class"].split(", ")}


def check(known, sums, rules):
    """What is wrong, as sentences. `sums` has all methods of the game."""
    found, named = [], of_rules(rules)
    for name in sorted(named - set(sums)):
        found.append(f"{name} is in a rule and not in the game")
    for name in sorted(named - set(known["in rules"])):
        found.append(f"{name} is in a rule, and nobody has said that it was read")
    for name, total in sorted({**known["gives nothing"], **known["in rules"]}.items()):
        if name not in sums:
            found.append(f"{name} was read and is gone")
        elif sums[name] != total:
            found.append(f"{name} has changed since it was read")
    seen = {*named, *known["gives nothing"], *known["not read yet"]}
    for name in sorted(sums):
        if name.rpartition(".")[2] in GATES and name not in seen:
            found.append(f"{name} is new: write a rule, or that it gives nothing")
    return found


def path(game):
    return game.here / "methods.json"


def sums_of(game):
    out = {}
    for name, total in game.tables["method"]:
        out[name] = out[name] + total if name in out else total  # some classes have the same name
    return out


def guard(game, rules):
    found = check(json.loads(path(game).read_text()), sums_of(game), rules)
    if found := found + worn(game.tables["wears"], rules):
        raise SystemExit("\n".join([*found, "Read them, change rules.json or methods.json, then: know.py WORK --read"]))


# These put something into a hand, and it is no mob that drops it, or it does not drop.
NOT_WORN = {"UseBonemeal.start", "Fox$FoxEatBerriesGoal.pickSweetBerries", "Panda.mobInteract", "Witch.aiStep",
            "Vex.populateDefaultEquipmentSlots", "Illusioner.finalizeSpawn"}


def worn(wears, rules):
    """What methods put on mobs, by Know.java, and no rule says it: [method, item], ..."""
    said = collections.defaultdict(set)
    for rule in rules:
        for name in rule["class"].split(", "):
            said[name] |= {*rule.get("holds", {}), *rule.get("always", {})}
    return [f"{method} gives a mob {thing}, and no rule under wears says it" for method, thing in wears
            if method not in NOT_WORN and thing not in said[method]]


def accept(game, rules):
    """Somebody has read them all."""
    known, sums = json.loads(path(game).read_text()), sums_of(game)
    known["in rules"] = {n: sums[n] for n in sorted(of_rules(rules) & set(sums))}
    known["gives nothing"] = {n: sums[n] for n in sorted(known["gives nothing"]) if n in sums}
    done = {*known["in rules"], *known["gives nothing"]}
    known["not read yet"] = sorted(set(known["not read yet"]) & set(sums) - done)
    path(game).write_text(json.dumps(known, indent=1) + "\n")

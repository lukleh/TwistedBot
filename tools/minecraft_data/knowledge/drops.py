"""What a loot table gives: each item with the expected number, the chance of any, and what it needs for that.

Fortune and looting are left out, so it is a little less than a player with both gets. An explosion is left out too.
A need is one of these, see `needs_of`:

    ("silk", "")             a tool with silk touch
    ("shears", "")
    ("tool", names)          one of these tools
    ("state", "age=7")       the block is in this state, which is not the one that it has at first
    ("is", "color=white")    the mob is one of these
    ("killer", "frog{...}")  another mob has to kill it
    ("victim", "zombie")     whom a charged creeper kills
    ("fire", "")             the mob burns
    ("sent back", "fireball")  what it shoots kills it
    ("lightning", "")
    ("biome", names)
    ("not", need)            the need may not be there. Nobody has to do that, so it is left out in the end
"""

import collections
import itertools
import typing

from .game import many, strip

BOTH_HALVES = {"half", "part"}  # a door and a bed drop from one half of them, and break as a whole
CLUSTERS = {"up", "down", "north", "south", "east", "west"}  # something on the sides of a block, always on one


class Drop(typing.NamedTuple):
    item: str  # with its property, such as "potion{healing}"
    mean: float
    chance: float
    needs: frozenset


def drops(game, table):
    return collect(entries_of(game, table))


def collect(found):
    out = {}
    for d in found:
        key = d.item, wanted(d.needs)
        mean, miss = out.get(key, (0, 1))
        out[key] = mean + d.mean, miss * (1 - d.chance)
    return [Drop(item, mean, 1 - miss, needs) for (item, needs), (mean, miss) in out.items() if mean > 0]


def wanted(needs):
    return frozenset(n for n in needs if n[0] != "not")


def contradict(needs):
    """Whether one of them forbids another one. Without a frog means without a frog of any kind."""
    return any(n[0] == "not" and any(m == n[1] or m[0] == n[1][0] == "killer" and m[1].startswith(n[1][1] + "{")
                                     for m in needs) for n in needs)


def entries_of(game, table):
    for pool in table.get("pools", []):
        rolls = average(pool["rolls"])
        entries = [e | {"modifier": many(e.get("modifier")) + many(pool.get("modifier"))} for e in pool["entries"]]
        for share, needs in cases(game, pool.get("condition")):
            for d in one_roll(game, entries, needs):
                yield Drop(d.item, share * rolls * d.mean, share * (1 - (1 - d.chance) ** rolls), d.needs)


def one_roll(game, entries, needs):
    """One of the entries is drawn, by weight, of those whose needs are there."""
    ready = [[(share, needs | more) for share, more in cases(game, e.get("condition"))] for e in entries]
    weights = [e.get("weight", 1) for e in entries]
    for e, weight, r in zip(entries, weights, ready, strict=True):
        for share, all_needs in r:
            total = sum(w for w, others in zip(weights, ready, strict=True)
                        if any(wanted(n) <= all_needs and not contradict(n | all_needs) for _, n in others))
            for d in entry(game, e, all_needs):
                part = share * weight / total
                yield Drop(d.item, part * d.mean, part * d.chance, d.needs)


def entry(game, e, needs):
    """What one entry gives when its condition is true already."""
    kind = strip(e["type"])
    if kind == "empty":
        return
    if kind == "item":
        yield from amounts(game, strip(e["name"]), many(e.get("modifier")), needs)
    elif kind == "tag":
        names = game.tag(strip(e["items"][1:]))
        for name in names:
            yield Drop(name, 1 / len(names), 1 / len(names), needs)
    elif kind == "loot_table":
        value = e["value"]
        table = game.loot[strip(value)] if isinstance(value, str) else value
        for d in drops(game, table):
            yield d._replace(needs=d.needs | needs)
            if d.item in game.smelted and any(strip(m["type"]) == "furnace_smelt" for m in many(e.get("modifier"))):
                yield Drop(game.smelted[d.item], d.mean, d.chance, d.needs | needs | {("fire", "")})
    elif kind == "alternatives":  # the first one whose condition is true
        rest = 1
        for child in e["children"]:
            missed = 1
            for share, more in cases(game, child.get("condition")):
                if contradict(needs | more):
                    continue
                for d in entry(game, child, needs | more):
                    yield Drop(d.item, rest * share * d.mean, rest * share * d.chance, d.needs)
                if wanted(more) <= needs:
                    missed -= share
            rest *= missed
            if rest <= 0:
                return
    elif kind == "dynamic":  # what is inside, which the table does not know
        yield Drop("dynamic:" + strip(e["name"]), 1, 1, needs)
    else:
        raise SystemExit(f"nobody knows entries of loot of the type {kind}")


def ages(table):
    """The ages of the plant for which the table says something."""
    if isinstance(table, dict):
        own = {table["state"]["age"]} if "age" in table.get("state", {}) else set()
        return own.union(*map(ages, table.values()))
    return set().union(*map(ages, table)) if isinstance(table, list) else set()


def at_age(table, age):
    """The table for a plant of this age, without a question about it."""
    if isinstance(table, list):
        return [at_age(t, age) for t in table]
    if not isinstance(table, dict):
        return table
    if "age" in table.get("state", {}):
        return {"type": "all_of", "terms": []} if table["state"]["age"] == age else NEVER
    return {k: at_age(v, age) for k, v in table.items()}


NEVER = {"type": "random_chance", "chance": 0}

# ---- conditions

def cases(game, condition):
    """[(chance, needs), ...]: each is one way in which the condition is true."""
    found = [(1, frozenset())]
    for c in many(condition):
        found = [(a * b, x | y) for (a, x), (b, y) in itertools.product(found, one_condition(game, c))
                 if not contradict(x | y)]
    return found


def one_condition(game, c):
    always = [(1, frozenset())]
    if isinstance(c, str):
        c = named_condition(game, c)
    kind = strip(c["type"])
    if kind in ("survives_explosion", "killed_by_player"):
        return always
    if kind == "all_of":
        return cases(game, c["terms"])
    if kind == "any_of":
        found = [one for term in c["terms"] for one in one_condition(game, term)]
        return [f for f in found if not f[1]][:1] or found
    if kind == "inverted":
        inner = one_condition(game, c["term"])
        if all(len(needs) == 1 for _, needs in inner):
            return [(1, frozenset(("not", n) for _, needs in inner for n in needs))]
        raise SystemExit(f"nobody knows when this is not true: {c['term']}")
    if kind == "random_chance":
        return [(average(c["chance"]), frozenset())]
    if kind == "random_chance_with_enchanted_bonus":
        return [(c["unenchanted_chance"], frozenset())]
    if kind == "table_bonus":
        return [(c["chances"][0], frozenset())]
    need = need_of(game, kind, c)
    return [(1, frozenset([need]))] if need else always


def named_condition(game, name):
    c = dict(game.files("predicate"))[strip(name)]
    if strip(name) in ("tool/can_silk_touch", "tool/can_shear"):
        return {"type": "silk" if strip(name) == "tool/can_silk_touch" else "shears"}
    return c


def need_of(game, kind, c):
    """What is needed for a condition, or nothing when it is so in any case."""
    if kind in ("silk", "shears"):
        return (kind, "")
    if kind == "match_tool":
        return ("tool", tuple(game.any_of(c["predicate"]["items"])))
    if kind == "match_block":
        first = game.first_state[strip(c["blocks"])]
        state = {k: v for k, v in c.get("state", {}).items() if first[k] != v and k not in BOTH_HALVES}
        return ("state", ",".join(f"{k}={v}" for k, v in sorted(state.items()))) if state else None
    predicate = c["predicate"]
    if kind == "location_check":
        return ("biome", tuple(game.any_of(predicate["biomes"], "worldgen/biome"))) if "biomes" in predicate else None
    if kind == "damage_source_properties":
        if "source_entity" in predicate:
            return ("killer", mob_with(predicate["source_entity"]))
        if any(t["id"] == "#minecraft:is_lightning" for t in predicate["tags"]):
            return ("lightning", "")
        if "direct_entity" in predicate:
            return ("sent back", strip(predicate["direct_entity"]["minecraft:entity_type"]))
        raise SystemExit(f"nobody knows what kills like this: {predicate}")
    if kind == "entity_properties":
        if c["entity"] == "attacker":
            return ("killer", strip(predicate["minecraft:entity_type"].lstrip("#")))
        if c["entity"] == "direct_attacker" or predicate.get("minecraft:flags", {}).get("is_on_fire"):
            return ("fire", "")
        if "minecraft:entity_type" in predicate:
            return ("victim", strip(predicate["minecraft:entity_type"]))
        what = properties(predicate)
        return ("is", what) if what else None
    raise SystemExit(f"nobody knows conditions of the type {kind}")


def mob_with(predicate):
    what = properties(predicate)
    return strip(predicate["minecraft:entity_type"]) + (f"{{{what}}}" if what else "")


def properties(predicate):
    """What is special about a mob, in the order of the file. What most of them are is left out."""
    out = []
    for key, value in predicate.items():
        key = strip(key)
        if key == "components":
            out += [f"{k.rpartition('/')[2]}={strip(v)}" for k, v in value.items()]
        elif key == "flags" and value.get("is_baby"):
            out.append("baby")
        elif key == "vehicle":
            out.append("riding=" + strip(value["minecraft:entity_type"]))
        elif key == "type_specific/raider":
            out.append("captain")
        elif key not in ("entity_type", "type_specific/sheep", "type_specific/cube_mob", "type_specific/fishing_hook"):
            raise SystemExit(f"nobody knows what {key} of a mob means: {value}")
    return ",".join(out)


# ---- numbers

def spread(value):
    """number -> its chance"""
    if isinstance(value, int | float):
        return {value: 1}
    kind = strip(value.get("type", "uniform"))
    if kind == "constant":
        return {value["value"]: 1}
    if kind == "uniform":
        low, high = average(value["min"]), average(value["max"])
        if low == int(low) and high == int(high):
            numbers = range(int(low), int(high) + 1)
            return dict.fromkeys(numbers, 1 / len(numbers))
        return {(low + high) / 2: 1}
    if kind == "binomial":
        n, p = int(average(value["n"])), average(value["p"])
        return binomial(n, p)
    raise SystemExit(f"nobody knows numbers of the type {kind}")


def binomial(n, p):
    out = {0: 1.0}
    for _ in range(n):
        more = collections.Counter()
        for k, chance in out.items():
            more[k] += chance * (1 - p)
            more[k + 1] += chance * p
        out = dict(more)
    return out


def average(value):
    return sum(k * p for k, p in spread(value).items())


def add(a, b):
    out = collections.Counter()
    for (x, p), (y, q) in itertools.product(a.items(), b.items()):
        out[x + y] += p * q
    return dict(out)


def amounts(game, name, modifiers, needs):
    """How many of the item come, and as what: a potion of one kind, a book with one of some enchantments."""
    count, kinds, cooked, sides = {1: 1}, None, False, False
    for m in modifiers:
        kind = strip(m["type"])
        met = [n for share, n in cases(game, m.get("condition")) if share]
        if kind == "furnace_smelt":
            cooked = True
            continue
        if not any(n <= needs for n in met):  # it is not in that state
            is_side = any(k == "state" and what.partition("=")[0] in CLUSTERS for n in met for k, what in n)
            if not is_side or sides:
                continue
            sides = True  # it is on one side at least
        if kind == "set_count":
            count = add(count, spread(m["count"])) if m.get("add") else spread(m["count"])
        elif kind == "apply_bonus" and strip(m["formula"]) == "binomial_with_bonus_count":
            count = add(count, binomial(m["parameters"]["extra"], m["parameters"]["probability"]))
        elif kind == "limit_count":
            limit = m["limit"]
            low, high = (limit, limit) if isinstance(limit, int) else (limit.get("min"), limit.get("max"))
            clamped = collections.Counter()
            for k, p in count.items():
                clamped[max(k if low is None else low, min(k, k if high is None else high))] += p
            count = clamped
        elif kind in ENCHANTS and name in ("book", "enchanted_book"):
            name, kinds = "enchanted_book", enchantments_of(game, kind, m)
        elif kind == "set_potion" and name == "arrow":  # it stays a plain one that has the potion
            continue
        elif kind == "set_potion":
            kinds = {strip(m["id"]): 1}
        elif kind not in KEEPS_THE_ITEM:
            raise SystemExit(f"nobody knows modifiers of loot of the type {kind}")
    count = {k: p for k, p in count.items() if k > 0}
    mean, chance = sum(k * p for k, p in count.items()), min(1, sum(count.values()))
    if mean <= 0:
        return
    for what, share in (kinds or {"": 1}).items():
        yield Drop(name + (f"{{{what}}}" if what else ""), mean * share, chance * share, needs)
    if cooked:
        yield Drop(game.smelted[name], mean, chance, needs | {("fire", "")})


ENCHANTS = {"enchant_randomly", "enchant_with_levels", "set_enchantments"}
# These change the damage, a name or how full it is. Those of fortune and looting are left out.
KEEPS_THE_ITEM = {"explosion_decay", "copy_components", "copy_state", "set_damage", "set_name", "set_components",
                  "set_instrument", "set_ominous_bottle_amplifier", "set_stew_effect", "exploration_map", "filtered",
                  "enchanted_count_increase", "apply_bonus"} | ENCHANTS


def enchantments_of(game, kind, m):
    """enchantment -> its share. Drawn by levels, the weights count; at random all are the same."""
    if kind == "set_enchantments":
        return {strip(n): 1 for n in m["enchantments"]}
    names = game.any_of(m["options"], "enchantment")
    weights = [game.enchantments[n]["weight"] if kind == "enchant_with_levels" else 1 for n in names]
    return {n: w / sum(weights) for n, w in zip(names, weights, strict=True)}

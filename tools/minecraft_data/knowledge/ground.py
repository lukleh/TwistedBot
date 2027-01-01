"""Where the blocks, mobs, chests and lying items of the world are: ways to find them."""

import collections

from . import costs, rules
from .book import item, part, there, used
from .game import END, NETHER, OVERWORLD, strip
from .hands import Hands
from .places import any_structure, spawns_of
from .world import SKIPPED, heights, times

NOBODY = {"air", "cave_air", "void_air", "barrier", "jigsaw", "structure_block", "structure_void"}


def add(book, game, places, world):
    features = by_biome(game, places, world)
    structures = places.contents
    ground(book, game, places, world, features)
    if new := set(world.mentions) - world.used_classes - SKIPPED:
        raise SystemExit(f"nobody has looked at what these classes place: {sorted(new)}")
    asked = asked_states(book)
    growing(book, places, features, asked)
    built(book, places, structures, asked)
    in_structures(book, game, places, structures)
    in_features(book, places, features)
    living(book, game, places)


def by_biome(game, places, world):
    """biome -> thing -> how many places in a chunk have it"""
    out, known = {}, {}
    for biome in places.biomes:
        out[biome] = collections.Counter()
        for step in game.biomes[biome]["features"]:
            for name in [step] if isinstance(step, str) else step:
                if name not in known:
                    known[name] = world.feature(name)
                for thing, n in known[name].items():
                    out[biome][thing] += n
    return out


def asked_states(book):
    """Blocks in a state that some way needs, such as ripe wheat: block -> [(name, properties), ...]"""
    out = collections.defaultdict(set)
    for w in book.ways:
        for need in w["needs"]:
            for name in need.of:
                kind, _, rest = name.partition(":")
                block, brace, what = rest.partition("{")
                if kind == "block" and brace and "=" in what:
                    out[block].add((name, frozenset(tuple(p.split("=")) for p in what[:-1].split(","))))
    return out


def names_of(thing, asked):
    """The names of a block in one state."""
    _, block, state = thing
    return [f"block:{block}"] + [name for name, wanted in asked.get(block, ()) if wanted <= state]


# ---- the ground: counted in worlds

class Ore:
    """One kind of ore in one dimension, by the files."""

    def __init__(self):
        self.best = 0  # blocks in the 16 layers of a chunk where there are most
        self.biomes = set()
        self.low, self.high, self.most = 320, -64, None


def ores_of(world, places):
    """ore -> where -> Ore"""
    out = collections.defaultdict(lambda: collections.defaultdict(Ore))
    for biome in places.biomes:
        content = world.game.biomes[biome]
        for name in (n for step in content["features"] for n in ([step] if isinstance(step, str) else step)):
            placed = world.placed.get(strip(name), {})
            feature = placed.get("feature")
            feature = world.features.get(strip(feature)) if isinstance(feature, str) else feature
            if not feature or strip(feature["type"]) not in ("ore", "scattered_ore"):
                continue
            low, high, spread, most = heights(placed["placement"]) or (-64, 320, 128, None)
            here = times(placed["placement"]) * feature["size"] * 0.6 * min(1, 16 / spread)
            for target in feature["targets"]:
                ore = out[world.game.any_of(target["state"], "block")[0].partition("[")[0]][places.biomes[biome][0]]
                if here > ore.best:
                    ore.best, ore.most = here, most
                ore.biomes.add(biome)
                ore.low, ore.high = min(ore.low, low), max(ore.high, high)
    return out


def ground(book, game, places, world, features):
    """Rock, earth, ore and liquids. What was not counted anywhere is taken from the files."""
    ores, made_of = ores_of(world, places), world.ground()
    hands, pickaxe = Hands(game), there([item(n) for n in game.tag("pickaxes")])
    for block in sorted({*ores, *(b for blocks in made_of.values() for b in blocks)} - NOBODY):
        for where in (OVERWORLD, NETHER, END):
            ore = ores.get(block, {}).get(where)
            if block not in made_of[where] and ore is None:
                continue
            place, biomes = there(f"place:{where}"), biomes_with(block, where, places, made_of, ore, features)
            once = 0 if biomes is None else places.finding_biome(biomes)
            only = () if biomes is None else (("biome", 0, 0, sorted(biomes)),)

            def danger(ticks, where=where, biomes=biomes):
                return places.danger_of_looking(where, hands, ticks, biomes)

            if block in world.counted[where]["blocks"]:
                _, in_view, best, layer, low, high, chunks = world.counted[where]["blocks"][block]
                source = f"counted in worlds, {block}"
                if in_view:
                    near = chunks if only else 1  # where it is at all, there are so many more of it
                    ticks = min(costs.FAR, max(5, costs.IN_VIEW * near / in_view))
                    under = where != OVERWORLD or high <= costs.SURFACE
                    book.way("find", f"block:{block}", place, once=once, ticks=ticks, source=source,
                             danger=danger(ticks) if under else 0, when=[*only, ("height", low, high, [])])
                ticks = min(costs.FAR, max(30, costs.TUNNEL / best))
                book.way("mine", f"block:{block}", place, pickaxe, once=costs.DIG_DOWN + once, ticks=ticks,
                         danger=danger(ticks), when=[*only, ("height", layer, layer + 16, [])], source=source)
            elif ore:
                ticks = min(costs.FAR, max(30, costs.TUNNEL / ore.best))
                low, high = (ore.low, ore.high) if ore.most is None else (ore.most - 8, ore.most + 8)
                book.way("mine", f"block:{block}", place, pickaxe, once=costs.DIG_DOWN + once, ticks=ticks,
                         danger=danger(ticks), when=[*only, ("height", low, high, [])],
                         source=f"worldgen/feature, ore {block}")
            else:
                book.way("find", f"block:{block}", place, once=once or costs.RARE_GROUND, ticks=costs.IN_STRUCTURE,
                         when=only, source=f"worldgen/material_rule, {block}")


def biomes_with(block, where, places, made_of, ore, features):
    """The biomes that have it in their ground, as ore or by another feature, or None when it is almost everywhere."""
    found = made_of[where].get(block, set())
    if found is None:
        return None
    found = {b for b in found if b in places.biomes} | (ore.biomes if ore else set())
    found |= {b for b, things in features.items() if places.biomes[b][0] == where
              and any(thing[:2] == ("block", block) for thing in things)}
    return None if everywhere(places, found, where) else found


def everywhere(places, biomes, where):
    return places.land(biomes)[where] > costs.EVERYWHERE


def in_biomes(places, biomes, where):
    """The condition that says where, when it is not everywhere."""
    return () if everywhere(places, biomes, where) else (("biome", 0, 0, sorted(biomes)),)


# ---- plants, trees and what else features put there

def growing(book, places, features, asked):
    rate = collections.defaultdict(dict)  # name -> biome -> how many places in a chunk
    for biome, things in features.items():
        for thing, n in things.items():
            if thing[0] == "block" and thing[1] not in NOBODY:
                for name in names_of(thing, asked):
                    rate[name][biome] = rate[name].get(biome, 0) + n
    counted = {(g["gives"][0][0], n) for g in book.ways if g["source"].startswith(("counted", "worldgen/feature, ore"))
               for need in g["needs"] for n in need.of}
    for name, found in sorted(rate.items()):
        for where in sorted({places.biomes[b][0] for b in found}):
            here = {b: n for b, n in found.items() if places.biomes[b][0] == where}
            if (name, f"place:{where}") in counted:
                continue
            biomes, once, ticks = best_biomes(places, here)
            book.way("find", name, there(f"place:{where}"), once=once, ticks=ticks,
                     when=in_biomes(places, biomes, where), source=f"worldgen/placed_feature, {name.partition(':')[2]}")


def best_biomes(places, rate):
    """Those with the most, and as many more as make it cheaper to find one: (biomes, once, ticks for each)."""
    best = None
    chosen, land, total = [], 0, 0
    for biome in sorted(rate, key=lambda b: (-rate[b], b)):
        share = places.biomes[biome][1]
        chosen.append(biome)
        land, total = land + share, total + share * rate[biome]
        mean = total / land
        once = min(costs.FAR, places.finding_biome(chosen) + 8 / mean)
        ticks = min(costs.FAR, costs.NEXT_PLANT / mean ** 0.5)
        if best is None or once + ticks < best[1] + best[2]:
            best = list(chosen), once, ticks
    return best


# ---- structures

def built(book, places, structures, asked):
    """Blocks of structures. A structure has only so many, so each one that is taken uses up a part of it."""
    parts = collections.defaultdict(lambda: collections.defaultdict(list))  # name -> how many -> structures
    for structure, (things, by_code) in structures.items():
        found = collections.Counter()
        for thing, n in [*things.items(), *((t, costs.IN_CODE) for t in by_code)]:
            if thing[0] == "block" and thing[1] not in NOBODY:
                for name in names_of(thing, asked):
                    found[name] += n
        for name, n in found.items():
            parts[name][1 << int(max(1, n)).bit_length() - 1].append(structure)
    for name, sizes in sorted(parts.items()):
        for n, where in sorted(sizes.items()):
            book.way("find", name, part(any_structure(places, where), n), ticks=costs.IN_STRUCTURE,
                     source="structures with " + name.partition(":")[2])


def in_structures(book, game, places, structures):
    """Chests, vaults, mobs, lying items and pots."""
    where = collections.defaultdict(list)
    for structure, both in structures.items():
        for thing in {t for things in both for t in things}:
            if thing[0] != "block":
                where[thing].append(structure)
    for thing, names in sorted(where.items()):
        kind, what = thing[:2]
        nearby = any_structure(places, names)
        source = f"structures with {what}"
        if kind == "loot":
            book.way("find", f"loot:{what}", part(nearby, costs.CHESTS), ticks=costs.IN_STRUCTURE, source=source)
        elif kind == "key":
            book.way("find", f"loot:{thing[2]}", part(nearby, costs.CHESTS), used(item(what)),
                     ticks=costs.IN_STRUCTURE, source=f"a vault in {names[0]}")
        elif kind == "reward":  # when all that the spawner calls is dead
            share, ominous = thing[2:]
            omen = [part("effect:trial_omen", costs.CHESTS)] if ominous else []
            book.way("kill", {f"loot:{what}": share}, part(nearby, costs.CHESTS), Hands(game).fighting("zombie"), *omen,
                     ticks=costs.TRIAL, danger=costs.TRIAL_DANGER * (2 if ominous else 1),
                     source=f"trial_spawner, {what}")
        elif kind == "mob" and what.partition("{")[0] in game.attributes:
            book.way("find", f"mob:{what}", part(nearby, costs.MOBS), ticks=costs.LOOK_AROUND, source=source)
        elif kind == "spawner":
            book.way("find", f"mob:{what}", there(nearby), ticks=costs.AT_SPAWNER, source=source)
        elif kind == "item":
            name = item(*what.rstrip("}").split("{")) if "{" in what else item(what)
            book.way("open", name, part(nearby, 1), ticks=costs.OPEN, source=source)
        elif kind == "pot":  # the tool has to break it, or it comes as a whole
            pot = f"block:decorated_pot{{{what}}}"
            book.way("find", pot, part(nearby, 1), ticks=costs.IN_STRUCTURE, source=source)
            tools = [item(n) for n in game.tag("breaks_decorated_pots")]
            book.way("dig", item(what), used(pot), there(tools), ticks=costs.NEXT_BLOCK,
                     source="loot_table/blocks/decorated_pot")


def in_features(book, places, features):
    """Loot and mobs at features, such as the room with a spawner."""
    where = collections.defaultdict(dict)
    for biome, things in features.items():
        for thing, n in things.items():
            if thing[0] in ("loot", "spawner", "room"):
                where[thing][biome] = n
    for (kind, what, *_), found in sorted(where.items(), key=lambda pair: pair[0][:2]):
        for dimension in sorted({places.biomes[b][0] for b in found}):
            here = {b: n for b, n in found.items() if places.biomes[b][0] == dimension}
            biomes, once, ticks = best_biomes(places, here)
            need, when = there(f"place:{dimension}"), in_biomes(places, biomes, dimension)
            source = f"worldgen/placed_feature, {what}"
            if kind == "spawner":
                book.way("find", f"mob:{what}", need, once=once + costs.ROOM, ticks=costs.AT_SPAWNER, when=when,
                         source=source)
            elif kind == "room":
                book.way("find", f"block:{what}", need, once=costs.ROOM, ticks=costs.IN_STRUCTURE, when=when,
                         source=source)
            else:
                in_room = what.startswith("chests/")
                book.way("find", f"loot:{what}", need, once=once, ticks=costs.ROOM if in_room else ticks, when=when,
                         source=source)


# ---- mobs that come by themselves

OF_KINDS = ("chicken", "frog")  # each kind lays or leaves something else


def kinds_of(game, mob, biomes):
    """biome -> the kind of the mob there: the one that has the highest priority of those that fit."""
    rows = []
    for name, content in game.files(f"{mob}_variant"):
        for c in content["spawn_conditions"]:
            wants = c.get("condition", {}).get("biomes")
            rows.append((c["priority"], name, biomes if wants is None else game.any_of(wants, "worldgen/biome")))
    rows.sort(reverse=True)
    return {b: next(name for _, name, fits in rows if b in fits) for b in biomes}


def living(book, game, places):
    """What biomes and structures call. Each mob has a method that says whether it may come at a place, and "spawns" in
    rules.json says what stands in it:

        with    what has to be there
        when    as in book.py
        on      a tag of blocks: it comes only on these
        in      a tag of biomes: it is so only there. "out": it is so everywhere else
        share   of the places that fit, in how many it may come
    """
    shares = collections.defaultdict(dict)  # mob -> biome -> its share of those of its kind
    for biome in places.biomes:
        for entries in spawns_of(game, biome).values():
            total = sum(e["weight"] for e in entries)
            for e in entries:
                mob = strip(e["type"])
                shares[mob][biome] = shares[mob].get(biome, 0) + e["weight"] / total
    for mob in OF_KINDS:
        kinds = kinds_of(game, mob, list(shares[mob]))
        for biome, share in shares[mob].items():
            shares[f"{mob}{{variant={kinds[biome]}}}"][biome] = share
    allowed, hands = collections.defaultdict(list), Hands(game)
    for rule in rules.load(game, "spawns"):
        allowed[rule["class"].partition(", ")[0]].append(rule)
    for mob, found in sorted(shares.items()):
        method = game.allowed[mob.partition("{")[0]]
        if method not in allowed:
            raise SystemExit(f"{mob}: nobody has read {method}, which says where it comes")
        for where in sorted({places.biomes[b][0] for b in found}):
            for rule in allowed[method]:
                here = {b: n for b, n in found.items() if places.biomes[b][0] == where and fits(game, rule, b)}
                if not here:
                    continue
                biomes, once, _ = best_biomes(places, here)
                share = max(here[b] for b in biomes) * rule.get("share", 1)
                ticks = min(costs.FAR, costs.NEXT_MOB / share ** 0.5)
                # the End is dark and the light of the Nether is no matter for them, so these are about the overworld
                need = [there(n) for n in rule.get("with", ()) if where == OVERWORLD]
                when = [tuple(c) for c in rule.get("when", ()) if where == OVERWORLD]
                if "on" in rule:
                    when.append(("on", 0, 0, sorted(game.tag(rule["on"], "block"))))
                book.way("find", f"mob:{mob}", there(f"place:{where}"), *need, once=once, ticks=ticks,
                         danger=places.danger_of_looking(where, hands, ticks, biomes) if where != OVERWORLD else 0,
                         when=[*in_biomes(places, biomes, where), *when], source=f"worldgen/biome, {method}")
    for name, content in places.structures.items():
        for entries in content.get("spawn_overrides", {}).values():
            for mob in sorted({strip(e["type"]) for e in entries["spawns"]}):
                book.way("find", f"mob:{mob}", there(f"place:{name}"), ticks=costs.AT_SPAWNER,
                         source=f"worldgen/structure/{name}, spawns")


def fits(game, rule, biome):
    if "in" in rule:
        return biome in game.tag(rule["in"], "worldgen/biome")
    return "out" not in rule or biome not in game.tag(rule["out"], "worldgen/biome")

"""Dimensions, biomes and structures: how much of the land they are, and how long it takes to find one."""

import collections
import json
import math

from . import costs
from .book import there, used
from .game import END, NETHER, OUTER_END, OVERWORLD, many, strip

# The biomes of the End are not in the reports. The island with the dragon is one of them; the others lie outside.
END_SHARES = {"the_end": 1, "end_highlands": 0.3, "end_midlands": 0.3, "small_end_islands": 0.1, "end_barrens": 0.3}
# Where the climate of a place lies as a rule: it is spread like a bell around 0, so wide.
CLIMATE = {"temperature": 0.45, "humidity": 0.35, "continentalness": 0.4, "erosion": 0.4, "weirdness": 0.45}


class Places:
    def __init__(self, game):
        self.game = game
        self.biomes = {}  # biome -> (where, its share of the land there)
        for dimension, report in ((OVERWORLD, "overworld"), (NETHER, "nether")):
            for biome, share in shares(game, report).items():
                self.biomes[biome] = dimension, share
        for biome, share in END_SHARES.items():
            self.biomes[biome] = END if biome == "the_end" else OUTER_END, share
        self.never = [b for b, _ in game.files("worldgen/biome") if b not in self.biomes]
        self.structures = dict(game.files("worldgen/structure"))
        self.sets = {}  # structure -> its set
        self.members = {}  # set -> structure -> weight
        for name, content in game.files("worldgen/structure_set"):
            self.members[name] = {strip(s["structure"]): s["weight"] for s in content["structures"]}
            self.sets |= dict.fromkeys(self.members[name], name)
        self.placement = {n: c["placement"] for n, c in game.files("worldgen/structure_set")}

    def biomes_of(self, structure):
        return [b for b in self.game.any_of(self.structures[structure]["biomes"], "worldgen/biome") if b in self.biomes]

    def land(self, biomes):
        """where -> the share that these biomes have there together"""
        out = collections.defaultdict(float)
        for b in biomes:
            where, share = self.biomes[b]
            out[where] += share
        return {where: min(1, share) for where, share in out.items()}

    def share(self, structure):
        """where -> the share of the grid on which this one of its set stands"""
        members = self.members[self.sets[structure]]
        fits = {m: set(self.biomes_of(m)) for m in members}
        out = collections.defaultdict(float)
        for b in self.biomes_of(structure):
            where, share = self.biomes[b]
            out[where] += share * members[structure] / sum(w for m, w in members.items() if b in fits[m])
        return out

    def finding(self, structure, share):
        """Ticks until one is found, when `share` of its grid has one."""
        placement = self.placement[self.sets[structure]]
        if strip(placement["type"]) == "concentric_rings":
            return costs.WALK * placement["distance"] * 4 * 16
        strip_width = costs.SEEN_UNDERGROUND if "underground" in self.structures[structure]["step"] else costs.SEEN
        cell = (placement["spacing"] * 16) ** 2 / placement.get("frequency", 1)
        ticks = costs.WALK * cell / share / strip_width
        return min(ticks, costs.FAR) * costs.HIDDEN.get(structure, 1)


def maps(game):
    """A map with a place on it -> the structures of which it shows the nearest."""
    out = {}

    def look(entry, name):
        for m in many(entry):
            if strip(m["type"]) == "exploration_map":
                out[name] = game.any_of(m["destination"], "worldgen/structure")

    def inside(table):
        if isinstance(table, list):
            for t in table:
                inside(t)
        elif isinstance(table, dict):
            if "name" in table and "modifier" in table:
                look(table["modifier"], strip(table["name"]))
            inside(list(table.values()))

    for table in game.loot.values():
        inside(table)
    for _, trade in game.files("villager_trade"):
        look(trade.get("given_item_modifier", []), strip(trade["gives"]["id"]))
    return out


def shares(game, report):
    """biome -> its share of the land, from the climate that it wants."""
    parameters = json.loads((game.reports / f"biome_parameters/minecraft/{report}.json").read_text())["biomes"]
    out = collections.defaultdict(float)
    for entry in parameters:
        volume = 1
        for name, wide in CLIMATE.items():
            low, high = span(entry["parameters"][name])
            volume *= bell(high / wide) - bell(low / wide)
        on_top = span(entry["parameters"]["depth"])[0] < 0.1
        out[strip(entry["biome"])] += volume * (1 if on_top else costs.CAVE_BIOMES)
    total = sum(out.values())
    return {b: v / total for b, v in out.items()}


def span(value):
    return value if isinstance(value, list) else (value - 0.05, value + 0.05)


def bell(x):
    return (1 + math.erf(x / math.sqrt(2))) / 2


def finding_biome(share):
    return min(costs.FAR, costs.WALK * costs.PATCH * (1 / share - 1))


def add(book, places):
    for biome, (where, share) in places.biomes.items():
        if biome == END:  # that is the dimension itself
            continue
        book.way("find", f"place:{biome}", there(f"place:{where}"), once=finding_biome(share),
                 source=f"worldgen/biome/{biome}")
    for biome in places.never:
        book.none[f"place:{biome}"] = "no dimension has this biome"
    for name, found in maps(places.game).items():
        for structure in found:
            where = next(iter(places.share(structure)), None)
            if where:
                book.way("find", {f"place:{structure}": 1 / len(found)}, there(f"item:{name}"), there(f"place:{where}"),
                         ticks=costs.WALK * costs.ON_THE_MAP, source=f"exploration_map, {name}")
    for name in places.structures:
        shared = places.share(name)
        source = f"worldgen/structure_set/{places.sets[name]}"
        for where, share in shared.items():
            need = [used("item:ender_eye", costs.EYES_THROWN)] if name == "stronghold" else []
            book.way("follow eyes" if need else "find", f"place:{name}", there(f"place:{where}"), *need,
                     ticks=places.finding(name, share) + costs.LOOK_AROUND, source=source)
    for name, members in places.members.items():
        if len(members) == 1:
            continue
        if name in places.structures or name in places.biomes:
            raise SystemExit(f"{name} is a structure or a biome and a set too")
        together = collections.defaultdict(float)
        for member in members:
            for where, share in places.share(member).items():
                together[where] += share
        for where, share in together.items():
            ticks = places.finding(next(iter(members)), min(1, share)) + costs.LOOK_AROUND
            book.way("find", f"place:{name}", there(f"place:{where}"), ticks=ticks,
                     source=f"worldgen/structure_set/{name}")


def any_structure(places, names):
    """The names as they are, with the set beside them when all of a set are there: that one is found sooner."""
    out = list(names)
    for name, members in places.members.items():
        if len(members) > 1 and all(m in names for m in members):
            out.append(name)
    return [f"place:{n}" for n in out]

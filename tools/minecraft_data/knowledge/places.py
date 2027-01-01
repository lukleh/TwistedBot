"""Dimensions, biomes and structures: where they are, how long it takes to find one, and what waits there."""

import collections

from . import costs
from .book import there, used
from .game import END, NETHER, OUTER_END, many, strip
from .hands import Hands
from .world import level


class Places:
    def __init__(self, game, world):
        self.game = game
        self.biomes = {END: (END, 1)}  # biome -> (where, its share of the land there, or of the rock at its height)
        self.walk = {END: 0}  # biome -> blocks until one sees it, measured by Biomes.java
        self.under = {}  # biome in caves -> (the lowest and the highest place with much of it)
        for line in game.walks:
            where, biome, kind, share, blocks, low, high = line
            self.biomes[biome] = OUTER_END if where == END else where, float(share)
            self.walk[biome] = float(blocks) * (costs.SLOWER_UNDERGROUND if kind == "under" else 1)
            if kind == "under":
                self.under[biome] = int(low), int(high)
        self.never = [b for b, _ in game.files("worldgen/biome") if b not in self.biomes]
        self.structures = dict(game.files("worldgen/structure"))
        self.sets = {}  # structure -> its set
        self.members = {}  # set -> structure -> weight
        for name, content in game.files("worldgen/structure_set"):
            self.members[name] = {strip(s["structure"]): s["weight"] for s in content["structures"]}
            self.sets |= dict.fromkeys(self.members[name], name)
        self.placement = {n: c["placement"] for n, c in game.files("worldgen/structure_set")}
        self.contents = {name: world.structure(name) for name in self.structures}

    def biomes_of(self, structure):
        return [b for b in self.game.any_of(self.structures[structure]["biomes"], "worldgen/biome") if b in self.biomes]

    def land(self, biomes):
        """where -> the share that these biomes have there together. Those in caves count when there are no others."""
        out = collections.defaultdict(float)
        for b in biomes:
            if b not in self.under or all(o in self.under for o in biomes):
                where, share = self.biomes[b]
                out[where] += share
        return {where: min(1, share) for where, share in out.items()}

    def finding_biome(self, biomes):
        """Ticks until one of these is seen: each comes as often as in the walks of Biomes.java."""
        blocks = [self.walk[b] for b in biomes]
        return min(costs.FAR, costs.WALK / sum(1 / b for b in blocks)) if all(blocks) else 0

    def share(self, structure):
        """where -> the share of the grid on which this one of its set stands"""
        members = self.members[self.sets[structure]]
        fits = {m: set(self.biomes_of(m)) for m in members}
        out = collections.defaultdict(float)
        for b in self.biomes_of(structure):
            where, share = self.biomes[b]
            out[where] += share * members[structure] / sum(w for m, w in members.items() if b in fits[m])
        return out

    def cell(self, structure):
        """Blocks of land for each place where one of its set could be."""
        placement = self.placement[self.sets[structure]]
        return (placement["spacing"] * 16) ** 2 / placement.get("frequency", 1)

    def finding(self, structure, share):
        """Ticks until one is found, when `share` of its grid has one."""
        placement = self.placement[self.sets[structure]]
        if strip(placement["type"]) == "concentric_rings":
            return costs.WALK * placement["distance"] * 4 * 16
        # a fortress is called underground too, but the caves of the Nether are wide
        hidden = "underground" in self.structures[structure]["step"] and NETHER not in self.share(structure)
        strip_width = costs.SEEN_UNDERGROUND if hidden else costs.SEEN
        ticks = costs.WALK * self.cell(structure) / share / strip_width
        return min(ticks, costs.FAR) * costs.HIDDEN.get(structure, 1)

    def about(self, structure):
        """What is good to know before going there, as conditions."""
        content = self.structures[structure]
        height = content.get("start_height")
        if height and "project_start_to_heightmap" not in content:  # else it is counted from the ground
            yield height_of(height.get("min_inclusive", height), height.get("max_inclusive", height))
        biomes = self.biomes_of(structure)
        if set(biomes) <= set(self.game.tag("is_ocean", "worldgen/biome")):
            yield "under water", 0, 0, []
        if mobs := self.fighters(structure):
            yield "mobs", 0, 0, mobs

    def fighters(self, structure):
        """The monsters that wait there. Those of a trial come when somebody is near, and are counted with its chest."""
        found = {thing[1].partition("{")[0] for things in self.contents[structure] for thing in things
                 if thing[0] in ("mob", "spawner")}
        for entries in self.structures[structure].get("spawn_overrides", {}).values():
            found |= {strip(e["type"]) for e in entries["spawns"]}
        found |= {mob for mob, place in costs.CALLED.items() if place == structure}
        return sorted(m for m in found if self.game.category.get(m) == "monster")

    def danger(self, structure, hands):
        """Health that it costs to go in, when somebody meets each kind of them once."""
        trial = any(thing[0] == "reward" for thing in self.contents[structure][0])
        if trial:  # one of its rooms wakes up on the way
            return costs.TRIAL_DANGER
        return sum(met(m, hands) for m in self.fighters(structure))

    def danger_of_looking(self, where, hands, ticks, biomes=None):
        """Health that it costs to walk about for so long where monsters come by themselves: in caves and outside of the
        overworld. By day there are none on its land."""
        total = of = 0
        for biome in biomes or [b for b, (place, _) in self.biomes.items() if place == where]:
            share = self.biomes[biome][1]
            entries = spawns_of(self.game, biome).get("monster", [])
            weights = sum(e["weight"] for e in entries)
            of += share
            total += share * sum(e["weight"] * met(strip(e["type"]), hands) for e in entries) / max(1, weights)
        return total / of * ticks / costs.MEETING


def met(mob, hands):
    return hands.danger(mob) * costs.MEETS.get(mob, 1)


def spawns_of(game, biome):
    """category -> the mobs that come there by themselves"""
    spawns = game.biomes[biome]["attributes"]["minecraft:gameplay/natural_mob_spawns"]
    return spawns.get("argument", {}).get("spawns_by_category", {})


def height_of(low, high):
    return "height", level(low), level(high), []


def maps(game):
    """A map with a place on it -> [the structures of which it shows the nearest, ...]. Chests have maps of one name
    for different places, and nobody knows before he looks at it which one it is."""
    out = collections.defaultdict(list)

    def look(entry, name):
        for m in many(entry):
            if strip(m["type"]) == "exploration_map":
                places = game.any_of(m["destination"], "worldgen/structure")
                if places not in out[name]:
                    out[name].append(places)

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


def add(book, places):
    hands = Hands(places.game)
    for biome, (where, _) in places.biomes.items():
        if biome == END:  # that is the dimension itself
            continue
        book.way("find", f"place:{biome}", there(f"place:{where}"), once=places.finding_biome([biome]),
                 when=[("height", *places.under[biome], [])] if biome in places.under else (),
                 source=f"worldgen/biome/{biome}")
    for biome in places.never:
        book.none[f"place:{biome}"] = "no dimension has this biome"
    for name, kinds in maps(places.game).items():  # a map shows one place, and the next one needs another map
        chances = {s: chance / len(kinds) for found in kinds for s, chance in nearest(places, found).items()}
        where = next(iter(places.share(next(iter(chances)))))
        book.way("find", {f"place:{s}": chance for s, chance in chances.items()}, used(f"item:{name}"),
                 there(f"place:{where}"), ticks=costs.WALK * costs.ON_THE_MAP,
                 danger=sum(places.danger(s, hands) * chance for s, chance in chances.items()),
                 when=places.about(*chances) if len(chances) == 1 else (), source=f"exploration_map, {name}")
    for name in places.structures:
        shared = places.share(name)
        source = f"worldgen/structure_set/{places.sets[name]}"
        for where, share in shared.items():
            need = [used("item:ender_eye", costs.EYES_THROWN)] if name == "stronghold" else []
            book.way("follow eyes" if need else "find", f"place:{name}", there(f"place:{where}"), *need,
                     ticks=places.finding(name, share) + costs.LOOK_AROUND, danger=places.danger(name, hands),
                     when=places.about(name), source=source)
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
            here = [m for m in members if where in places.share(m)]
            ticks = places.finding(here[0], min(1, share)) + costs.LOOK_AROUND
            book.way("find", f"place:{name}", there(f"place:{where}"), ticks=ticks,
                     danger=sum(places.danger(m, hands) * places.share(m)[where] for m in here) / share,
                     when=[("one of", 0, 0, sorted(here))], source=f"worldgen/structure_set/{name}")


def nearest(places, structures):
    """structure -> the chance that the nearest of them all is of this kind, by how many there are on the same land."""
    often = {s: sum(places.share(s).values()) / places.cell(s) for s in structures}
    return {s: n / sum(often.values()) for s, n in often.items() if n}


def any_structure(places, names):
    """The names as they are, with the set beside them when all of a set are there: that one is found sooner."""
    out = list(names)
    for name, members in places.members.items():
        if len(members) > 1 and all(m in names for m in members):
            out.append(name)
    return [f"place:{n}" for n in out]

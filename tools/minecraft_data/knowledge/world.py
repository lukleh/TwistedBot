"""What the generator of the world puts where: blocks with their state, loot, mobs, items, in features and structures.

Three sources: the files for features, pools and templates; for structures that code builds, what the class mentions;
and `counted.json`, for the ground itself.
"""

import collections
import functools
import json

from . import nbt
from .game import DATA, many, strip

# These say where something may be, or what gives way to it. They place nothing.
NOT_PLACED = {
    "accepted_neighbors", "allowed_placement", "allowed_search_condition", "allowed_tree_position", "biome_is",
    "blocks", "can_be_placed_on", "can_place_on", "can_replace", "continue_through", "display", "feature", "features",
    "fluids", "if_true", "input_predicate", "location_predicate", "muddy_roots_in", "noise", "predicate", "predicates",
    "project_through", "random_name", "replaceable_blocks", "tag", "target", "target_condition", "type",
    "valid_base_block", "valid_blocks",
}
# Structures that code builds: the start of the name of the class, the directory of its templates, its structures.
BUILT_BY_CODE = (
    ("BuriedTreasure", None, ["buried_treasure"]), ("DesertPyramid", None, ["desert_pyramid"]),
    ("EndCity", "end_city", ["end_city"]), ("Igloo", "igloo", ["igloo"]), ("JungleTemple", None, ["jungle_pyramid"]),
    ("Mineshaft", None, ["mineshaft", "mineshaft_mesa"]), ("NetherFortress", None, ["fortress"]),
    ("NetherFossil", "nether_fossils", ["nether_fossil"]), ("OceanMonument", None, ["monument"]),
    ("OceanRuin", "underwater_ruin", ["ocean_ruin_cold", "ocean_ruin_warm"]),
    ("RuinedPortal", "ruined_portal", ["ruined_portal", "ruined_portal_desert", "ruined_portal_jungle",
                                       "ruined_portal_mountain", "ruined_portal_nether", "ruined_portal_ocean",
                                       "ruined_portal_swamp"]),
    ("BlackstoneReplaceProcessor", None, ["ruined_portal_nether"]),
    ("Shipwreck", "shipwreck", ["shipwreck", "shipwreck_beached"]), ("Stronghold", None, ["stronghold"]),
    ("SwampHut", None, ["swamp_hut"]), ("WoodlandMansion", "woodland_mansion", ["mansion"]),
)
# What a class only looks at, or takes away.
LOOKED_AT = {
    "BuriedTreasure": {"andesite", "diorite", "granite", "sand", "sandstone", "stone"},
    "OceanMonument": {"blue_ice", "ice", "packed_ice"},
    "BlueIceFeature": {"ice", "packed_ice"}, "IcebergFeature": {"ice", "snow"},
    "HugeFungusFeature": {"nether_wart_block"}, "TreeFeature": {"vine"},
}
NOTHING = {"air", "cave_air", "void_air", "water", "lava", "barrier", "jigsaw", "structure_block", "structure_void"}
# The class of a feature or a decorator is called like its type. These are not.
CLASS_OF = {"freeze_top_layer": "SnowAndFreezeFeature", "monster_room": "MonsterRoomFeature"}
# Placed through the method of a block, which the feature does not mention.
BY_THE_BLOCK = {"chorus_plant": ["chorus_plant", "chorus_flower"]}
# Classes that place nothing of their own, or nothing where a player gets to. A new one stops the update.
SKIPPED = {
    "Aquifer$NoiseBasedAquifer", "BlendingData", "BlockAgeProcessor", "BlockIgnoreProcessor", "BlockPredicate",
    "BonusChestFeature", "ChunkTerrainBuilder", "CountOnEveryLayerPlacement", "DebugLevelSource", "EndPodiumFeature",
    "FeaturePoolElement", "FlatLevelGeneratorPresets$Bootstrap", "FlatLevelGeneratorSettings", "Heightmap",
    "JigsawReplacementProcessor", "LavaSubmergedBlockProcessor", "MaterialSystem", "NoiseBasedChunkGenerator",
    "NoiseColumn", "NoiseGeneratorSettings", "PatrolSpawner", "PhantomSpawner", "RetroGen", "SinglePoolElement",
    "SpeleothemUtils", "StructurePiece", "StructurePiece$BlockSelector", "StructureTemplate",
    "StructureTemplate$Palette", "StructureTemplate$SimplePalette", "SurfaceExtensions", "TemplateStructurePiece",
    "VoidStartPlatformFeature", "WorldPresets$Bootstrap",
}
MIXED = {  # one class for two structures, but they differ in this
    "ocean_ruin_warm": ("cold", "gravel"), "ocean_ruin_cold": ("warm", "suspicious_sand"),
}
# Rules of the ground that put blocks down, and where their names are. The bands of the badlands are made by code.
GROUND = {"block": ["result_state"], "ore_vein": ["filler_block", "ore_block", "raw_ore_block"], "bandlands": []}
COLOURS = ("white", "orange", "yellow", "brown", "red", "light_gray")
BANDS = ["terracotta", *(f"{colour}_terracotta" for colour in COLOURS)]

TRIES_THAT_GROW = 0.1  # a guess: most tries of a patch are on a slope, on another plant or in the air


def state(value):
    """(block, properties) of a state, however it is written."""
    if isinstance(value, dict):
        return strip(value["id"]), frozenset((k, str(v)) for k, v in value.get("properties", {}).items())
    name, _, rest = value.partition("[")
    return strip(name), frozenset(tuple(p.split("=")) for p in rest.rstrip("]").split(",") if p)


def number(value):
    """What is expected of a number for the generator."""
    if isinstance(value, int | float):
        return value
    kind = strip(value.get("type", "uniform"))
    if kind == "constant":
        return value["value"]
    if kind == "weighted_list":
        total = sum(d["weight"] for d in value["distribution"])
        return sum(number(d["data"]) * d["weight"] for d in value["distribution"]) / total
    if kind in ("uniform", "biased_to_bottom", "trapezoid", "clamped_normal", "very_biased_to_bottom"):
        low, high = (value.get("min_inclusive", value.get("min")), value.get("max_inclusive", value.get("max")))
        return (low + high) / 2
    if kind == "clamped":
        return number(value["source"])
    raise SystemExit(f"nobody knows numbers of the type {kind} in the generator of the world")


def times(placement):
    """How often one placement comes to be in a chunk. A count after the place was chosen is for tries around it."""
    out, chosen = 1, False
    for p in placement:
        kind = strip(p["type"])
        chosen = chosen or kind == "in_square"
        if kind == "count":
            n = number(p["count"])
            out *= max(1, n * TRIES_THAT_GROW) if chosen else n
        elif kind == "count_on_every_layer":
            out *= number(p["count"]) * 3
        elif kind == "rarity_filter":
            out /= p["chance"]
        elif kind == "noise_threshold_count":
            out *= (p["above_noise"] + p["below_noise"]) / 2
        elif kind == "noise_based_count":
            out *= max(1, p["noise_to_count_ratio"] / 4)
        elif kind == "surface_relative_threshold_filter":
            out /= 2
    return out


def heights(placement):
    """(from, to, over how many blocks it is spread, where the most are) for what is under the ground, or None."""
    for p in placement:
        if strip(p["type"]) == "height_range":
            height = p["height"]
            if "min_inclusive" not in height:
                return None
            low, high = level(height["min_inclusive"]), level(height["max_inclusive"])
            middle = strip(height["type"]) == "trapezoid"
            return low, high, max(16, (high - low) * (0.5 if middle else 1)), (low + high) / 2 if middle else None
    return None


def level(anchor):
    if "above_bottom" in anchor:
        return anchor["above_bottom"] - 64
    return anchor["absolute"] if "absolute" in anchor else 320 - anchor["below_top"]


# What a trial spawner gives when its file does not say it, from TrialSpawnerConfig$Builder.
REWARDS = [{"data": "spawners/trial_chamber/consumables"}, {"data": "spawners/trial_chamber/key"}]


class World:
    """Things are ("block", name, properties), ("loot", table), ("mob", name), ("item", name), ("key", item, table)."""

    def __init__(self, game):
        self.game = game
        self.blocks = set(game.blocks)
        self.features = dict(game.files("worldgen/feature"))
        self.placed = dict(game.files("worldgen/placed_feature"))
        self.providers = dict(game.files("worldgen/block_state_provider"))
        self.pools = dict(game.files("worldgen/template_pool"))
        self.processors = dict(game.files("worldgen/processor_list"))
        self.mentions = collections.defaultdict(list)
        for of, thing in game.tables["mentions"]:
            self.mentions[of].append(thing)
        self.templates = {n[len(DATA + "structure/"):-4] for n in game.names
                          if n.startswith(DATA + "structure/") and n.endswith(".nbt")}
        self.read = {}
        self.depth = []
        self.used_classes = set()

    # ---- templates

    @functools.cached_property
    def spawners(self):
        return dict(self.game.files("trial_spawner"))

    def template(self, name):
        """(thing -> how many, the pools that go on from here)"""
        if name not in self.templates:  # some pools name one that is not there, and the game leaves it out too
            return {}, set()
        if name not in self.read:
            content = nbt.load(self.game.jar.read(f"{DATA}structure/{name}.nbt"))
            palette = [state(p) for p in (content.get("palettes") or [content["palette"]])[0]]
            things, pools = collections.Counter(), set()
            for other in (content.get("palettes") or [])[1:]:
                for p in other:
                    things["block", *state(p)] += 1
            for b in content["blocks"]:
                more = b.get("nbt", {})
                if more.get("pool"):
                    pools.add(strip(more["pool"]))
                where = state(more["final_state"]) if more.get("final_state") else palette[b["state"]]
                things["block", *where] += 1
                self.inside(things, more)
            for e in content.get("entities", []):
                self.entity(things, e["nbt"])
            self.read[name] = things, pools
        return self.read[name]

    def inside(self, things, more):
        """What the data of one block say."""
        if "LootTable" in more:
            things["loot", strip(more["LootTable"])] += 1
        if "config" in more:  # a vault
            things["key", strip(more["config"]["key_item"]["id"]), strip(more["config"]["loot_table"])] += 1
        for name in ("normal_config", "ominous_config"):
            if name in more:
                config = self.spawners[strip(more[name])]
                for potential in config["spawn_potentials"]:
                    things["mob", strip(potential["data"]["entity"]["id"])] += 6  # so many of one spawner
                tables = config.get("loot_tables_to_eject", REWARDS)
                for table in tables:
                    share = table.get("weight", 1) / sum(t.get("weight", 1) for t in tables)
                    things["reward", strip(table["data"]), share, name == "ominous_config"] += 1
        if "SpawnData" in more:
            things["spawner", strip(more["SpawnData"]["entity"]["id"])] += 1
        for i in [*more.get("Items", []), *many(more.get("item"))]:
            things["item", item_name(i)] += i.get("count", 1)
        for i in set(strip(s["id"]) for s in more.get("sherds", {}).values()) - {"brick"}:
            things["pot", i] += 1

    @staticmethod
    def entity(things, data):
        name = strip(data["id"])
        things["mob", name] += 1
        job = strip(data.get("VillagerData", {}).get("profession", "none"))
        if job != "none":
            things["mob", f"{name}{{{job}}}"] += 1
        if isinstance(data.get("Item"), dict):
            things["item", item_name(data["Item"])] += 1

    # ---- features

    def feature(self, value):
        """thing -> how often it is placed for one placement of the feature"""
        if isinstance(value, str):
            name = strip(value)
            if name in self.depth:
                return {}
            self.depth.append(name)
            try:
                return self.feature(self.features[name]) if name in self.features else self.placement(self.placed[name])
            finally:
                self.depth.pop()
        if "placement" in value:
            return self.placement(value)
        kind, out = strip(value["type"]), collections.Counter()
        if kind == "random_selector":
            rest = 1
            for option in value["features"]:
                mix(out, self.feature(option["feature"]), rest * option["chance"])
                rest *= 1 - option["chance"]
            mix(out, self.feature(value["default"]), rest)
            return out
        if kind == "random_boolean_selector":
            for side in ("feature_true", "feature_false"):
                mix(out, self.feature(value[side]), 0.5)
            return out
        inner = [v for k, v in value.items() if k in ("feature", "features") or k.endswith("_feature")]
        nested = [f for v in inner for f in many(v)]
        if kind in ("simple_random_selector", "weighted_random_selector"):
            weights = [f.get("weight", 1) if isinstance(f, dict) else 1 for f in nested]
            for f, weight in zip(nested, weights, strict=True):
                f = f["data"] if isinstance(f, dict) and "data" in f else f
                mix(out, self.feature(f), weight / sum(weights))
            return out
        for f in nested:
            mix(out, self.feature(f), 1)
        size = value["size"] * 0.6 if kind in ("ore", "scattered_ore") else 1
        mix(out, self.states({k: v for k, v in value.items() if not k.endswith("feature")}), size)
        for name in {kind, *(strip(d["type"]) for d in value.get("decorators", []))}:
            for ending in ("Feature", "Decorator"):
                camel = CLASS_OF.get(name) or name.removesuffix("_feature").title().replace("_", "") + ending
                mix(out, self.mentioned(camel), 1)
            for block in BY_THE_BLOCK.get(name, []):
                out["block", block, frozenset()] += 1
        if kind == "monster_room":  # it is far under the ground, and costs more to find than its number says
            return collections.Counter({("room", *thing[1:]) if thing[0] == "block" else thing: n
                                        for thing, n in out.items()})
        return out

    def placement(self, value):
        out = collections.Counter()
        mix(out, self.feature(value["feature"]), times(value["placement"]))
        return out

    def states(self, value, key=""):
        """All states in a part of a file, by how likely each is."""
        out = collections.Counter()
        if isinstance(value, dict):
            if strip(str(value.get("type"))) == "random_block":
                names = self.game.any_of(value["blocks"], "block")
                return {("block", n, frozenset()): 1 / len(names) for n in names}
            if "id" in value and strip(str(value["id"])) in self.blocks:
                return {("block", *state(value)): 1}
            for k, v in value.items():
                if k == "loot_table":
                    out["loot", strip(v)] += 1
                elif k not in NOT_PLACED or k == "blocks" and isinstance(v, dict):
                    mix(out, self.states(v, k), 1)
        elif isinstance(value, list):
            weights = [v["weight"] if isinstance(v, dict) and "data" in v and "weight" in v else None for v in value]
            for v, weight in zip(value, weights, strict=True):
                mix(out, self.states(v, key), 1 if weight is None else weight / sum(w or 0 for w in weights))
        elif isinstance(value, str) and value.startswith("minecraft:"):
            name = strip(value.partition("[")[0])
            if key != "type" and name in self.blocks:
                out["block", *state(value)] += 1
            elif name in self.providers and "provider" in key:
                return self.states(self.providers[name])
            elif name in self.templates:
                mix(out, self.template(name)[0], 1)
            elif name in self.processors and "processors" in key:
                return self.states(self.processors[name])
        return out

    def mentioned(self, start):
        """What the classes place whose name starts so."""
        out = collections.Counter()
        for name, things in self.mentions.items():
            if not name.startswith(start):
                continue
            self.used_classes.add(name)
            spawner = "block:spawner" in things
            for thing in things:
                kind, _, what = thing.partition(":")
                if kind == "block":
                    looked_at = next((v for k, v in LOOKED_AT.items() if name.startswith(k)), set())
                    replaced = name == "BlackstoneReplaceProcessor" and "blackstone" not in what
                    if what not in NOTHING | looked_at and not replaced:
                        out["block", what, frozenset()] += 1
                elif kind != "mob" or not name.endswith("Structure"):  # those have it in their file too
                    out["spawner" if kind == "mob" and spawner else kind, what] += 1
        return out

    # ---- structures

    def structure(self, name):
        """(thing -> how many one part of the structure has, the things that code puts there, nobody knows how many)"""
        things, by_code = collections.Counter(), collections.Counter()
        content = self.game.structures[name]
        if strip(content["type"]) == "jigsaw":
            self.pieces(things, content)
        for start, directory, structures in BUILT_BY_CODE:
            if name not in structures:
                continue
            not_here = MIXED.get(name, ())
            for t in self.templates:
                if directory and t.startswith(directory + "/") and not any(w in t for w in not_here):
                    most(things, self.template(t)[0])
            for thing, n in self.mentioned(start).items():
                if not any(w in thing[1] for w in not_here):
                    by_code[thing] += n
        if not things and not by_code:
            raise SystemExit(f"nobody knows what is in the structure {name}")
        return things, by_code

    def pieces(self, things, content):
        """Follow the pools from the first one. Names in aliases stand for pools too."""
        todo, seen = [strip(content["start_pool"])], set()
        todo += [strip(n) for n in texts(content.get("pool_aliases", []))]
        while todo:
            pool = todo.pop()
            if pool in seen or pool not in self.pools:
                continue
            seen.add(pool)
            todo.append(strip(self.pools[pool].get("fallback", "")))
            for e in self.pools[pool]["elements"]:
                for one in [e["element"], *e["element"].get("elements", [])]:
                    if "location" in one:
                        inside, more = self.template(strip(one["location"]))
                        most(things, inside)
                        todo += more
                    if "feature" in one:
                        most(things, self.feature(one["feature"]))
                    if "processors" in one:
                        changed = self.states(one["processors"], "processors")
                        most(things, {k: 3 for k in changed})

    # ---- the ground

    @functools.cached_property
    def counted(self):
        return json.loads((self.game.here / "counted.json").read_text())

    def ground(self):
        """dimension -> block -> the biomes of whose ground it is, or None when that does not matter"""
        rules, out = dict(self.game.files("worldgen/material_rule")), {}
        for where, name in (("overworld", "overworld"), ("the_nether", "nether"), ("the_end", "end")):
            settings = dict(self.game.files("worldgen/noise_settings"))[name]
            found = out[where] = {state(settings["default_fluid"])[0]: None}
            self.by_rule(found, settings["material_rule"], rules, None)
        for thing in self.mentions["OreVeinRule$VeinType"]:
            out["overworld"].setdefault(thing.removeprefix("block:"), None)
        self.used_classes |= {"OreVeinRule$VeinType"}
        out["overworld"] |= dict.fromkeys(("water", "lava"))
        return {where: {b: biomes for b, biomes in blocks.items() if b != "air"} for where, blocks in out.items()}

    def by_rule(self, found, rule, rules, biomes):
        """Follow one rule of the ground. What it puts down inside a question for a biome is only in that biome."""
        if isinstance(rule, str):
            return self.by_rule(found, rules[strip(rule)], rules, biomes)
        kind = strip(rule["type"])
        if kind == "sequence":
            for one in rule["sequence"]:
                self.by_rule(found, one, rules, biomes)
        elif kind == "condition":
            asked = rule["if_true"]
            if isinstance(asked, dict) and strip(asked["type"]) == "biome":
                here = set(self.game.any_of(asked["biome_is"], "worldgen/biome"))
                biomes = here if biomes is None else biomes & here
            self.by_rule(found, rule["then_run"], rules, biomes)
        elif kind in GROUND:
            blocks = [state(rule[key])[0] for key in GROUND[kind]] or BANDS
            for block in blocks:
                everywhere = biomes is None or found.get(block, biomes) is None
                found[block] = None if everywhere else biomes | found.get(block, set())
        else:
            raise SystemExit(f"nobody knows rules of the ground of the type {kind}")


def item_name(data):
    potion = data.get("components", {}).get("minecraft:potion_contents", {}).get("potion")
    return strip(data["id"]) + (f"{{{strip(potion)}}}" if potion else "")


def texts(value):
    if isinstance(value, dict):
        value = list(value.values())
    if isinstance(value, list):
        for v in value:
            yield from texts(v)
    elif isinstance(value, str):
        yield value


def mix(into, more, share):
    for thing, n in more.items():
        into[thing] += n * share


def most(into, more):
    for thing, n in more.items():
        into[thing] = max(into[thing], n)

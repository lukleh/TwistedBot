"""What is read: the data pack in the jar of the official server, its reports, and the tables that Know.java prints."""

import collections
import functools
import json
import zipfile
from pathlib import Path

PREFIX = "minecraft:"
DATA = "data/minecraft/"
OVERWORLD, NETHER, END, OUTER_END = "overworld", "the_nether", "the_end", "outer_end"


def strip(name):
    return name.removeprefix(PREFIX)


def many(value):
    """A list, also where the data have only the one thing itself, or nothing."""
    if value is None:
        return []
    return value if isinstance(value, list) else [value]


class Game:
    here = Path(__file__).resolve().parent

    def __init__(self, work):
        """`work` is a directory in which update.py has kept what the generators have written."""
        self.jar = zipfile.ZipFile(next((work / "versions").glob("*/*.jar")))
        self.names = sorted(self.jar.namelist())
        self.reports = work / "reports"
        self.version = json.loads(self.jar.read("version.json"))["id"]
        registries = json.loads((self.reports / "registries.json").read_text())
        self.registries = {strip(k): [strip(n) for n in v["entries"]] for k, v in registries.items()}
        self.items, self.blocks = self.registries["item"], self.registries["block"]
        # of Biomes.java: dimension, biome, top or under, share, blocks until it is seen, the lowest and highest place
        self.walks = [line.split(" ")[1:] for line in (work / "biomes.txt").read_text().splitlines()]
        self.tables = collections.defaultdict(list)  # what Know.java prints: kind -> [[name, value...], ...]
        for line in (work / "know.txt").read_text().splitlines():
            kind, *values = line.split(" ")
            self.tables[kind].append(values)
        self.components = {}
        for item in self.items:
            report = json.loads((self.reports / f"minecraft/components/item/{item}.json").read_text())
            self.components[item] = {strip(k): v for k, v in report["components"].items()}
        self.tags = {}
        self.first_state = {}  # block -> property -> value, as it is when nobody has changed it
        for name, block in json.loads((self.reports / "blocks.json").read_text()).items():
            self.first_state[strip(name)] = next(s.get("properties", {}) for s in block["states"] if s.get("default"))
        self.hardness, self.needs_tool = {}, {}
        for line in (work / "blocks.txt").read_text().splitlines():
            if line.startswith("B "):
                _, name, _, _, _, hardness, needs_tool = line.split(" ")
                self.hardness[name], self.needs_tool[name] = float(hardness), needs_tool == "true"
        self.category = {n: v for n, v in self.tables["entity"]}  # mob -> monster, creature, misc...
        self.attributes = collections.defaultdict(dict)  # mob -> attribute -> value
        for mob, name, value in self.tables["attribute"]:
            self.attributes[mob][name] = float(value)
        self.allowed = dict(self.tables["allowed"])  # mob -> the method that says where it comes by itself
        self.item_of = dict(self.tables["item"])  # block -> what places it, air for nothing

    def files(self, kind):
        """[(name, content), ...] of all files of a kind, such as recipe or worldgen/biome."""
        start = DATA + kind + "/"
        return [(n[len(start):-5], json.loads(self.jar.read(n))) for n in self.names
                if n.startswith(start) and n.endswith(".json")]

    @functools.cached_property
    def loot(self):
        return dict(self.files("loot_table"))

    @functools.cached_property
    def biomes(self):
        return dict(self.files("worldgen/biome"))

    @functools.cached_property
    def structures(self):
        return dict(self.files("worldgen/structure"))

    @functools.cached_property
    def enchantments(self):
        return dict(self.files("enchantment"))

    @functools.cached_property
    def smelted(self):
        """What comes of an item in a furnace."""
        recipes = [r for _, r in self.files("recipe") if strip(r["type"]) == "smelting"]
        return {name: strip(r["result"]["id"]) for r in recipes for name in self.any_of(r["ingredient"])}

    def tag(self, name, kind="item"):
        """What is in a tag, with nested tags resolved, in the order of the file."""
        if (name, kind) not in self.tags:
            out = []
            for value in json.loads(self.jar.read(f"{DATA}tags/{kind}/{name}.json"))["values"]:
                value = value if isinstance(value, str) else value["id"]
                out += self.tag(strip(value[1:]), kind) if value.startswith("#") else [strip(value)]
            self.tags[name, kind] = list(dict.fromkeys(out))
        return self.tags[name, kind]

    def any_of(self, value, kind="item"):
        """The names that a value stands for: one, a tag, or a list of both."""
        out = []
        for v in many(value):
            if isinstance(v, dict):
                v = v.get("item") or v.get("items") or v.get("id")
                out += self.any_of(v, kind)
            else:
                out += self.tag(strip(v[1:]), kind) if v.startswith("#") else [strip(v)]
        return list(dict.fromkeys(out))

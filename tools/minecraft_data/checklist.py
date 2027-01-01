"""Regenerate tools/minecraft_data/mechanics.json, the list of what a player can do or meet in the official server.

    uv run tools/minecraft_data/checklist.py 26.4.1

Needs Docker, like update.py. Blocks, items and entities that work alike share a line, which names all of them.
checklist.json says by hand what the bot can do: the live tests that show it or a part of it (partly), or why it is
left out on purpose.
It also has the lines of the sections BY_HAND, for what cannot be read from the server; look for new ones there.
CHECKLIST.md is made from both:

    uv run tools/minecraft_data/checklist.py --only-text
"""

import argparse
import gzip
import json
import re
import tempfile
import zipfile
from collections import defaultdict
from pathlib import Path

from update import HERE, OUTPUT, docker, download_server, strip

DATA = json.loads(gzip.decompress(OUTPUT.read_bytes()))  # what the bot knows, see update.py
MECHANICS = HERE / "mechanics.json"
STATUS = HERE / "checklist.json"
TEXT = HERE.parent.parent / "CHECKLIST.md"

SECTIONS = {
    "break": "Breaking blocks, by the tool",
    "place": "Placing blocks, by how they turn and join",
    "use block": "Using a block",
    "use item on block": "Using an item on a block",
    "use item": "Using an item",
    "item with": "What else items do, by their data",
    "use entity": "Using an entity",
    "entity": "Living with entities: hit, avoid, follow",
    "window": "Windows",
    "recipe": "Recipes, by type",
    "touch": "Blocks that act on who touches them",
    "hit": "Blocks that react to a hit or a projectile",
    "signal": "Blocks that give a redstone signal",
    "effect": "Effects",
    "damage": "Kinds of damage",
    "enchantment": "Enchantments",
    "send": "What a client can tell the server",
}
BY_HAND = {
    "body": "Own body and inventory",
    "move": "Moving",
    "fight": "Fighting",
    "world": "What happens by itself",
    "live": "Living from the world",
    "redstone": "Redstone and machines",
    "dimension": "Other dimensions",
}
METHODS = {
    ("block", "useWithoutItem"): "use block", ("block", "useItemOn"): "use item on block",
    ("item", "useOn"): "use item on block", ("item", "use"): "use item", ("item", "releaseUsing"): "use item",
    ("item", "interactLivingEntity"): "use entity", ("entity", "mobInteract"): "use entity",
    ("entity", "interact"): "use entity", ("entity", "category"): "entity", ("item", "place"): "place",
    ("block", "entityInside"): "touch", ("block", "stepOn"): "touch", ("block", "fallOn"): "touch",
    ("block", "attack"): "hit", ("block", "onProjectileHit"): "hit", ("block", "isSignalSource"): "signal",
}


def words(class_name):
    """DoorBlock -> door"""
    name = re.sub(r"(?<=.)(Block|Item|Entity)$", "", class_name).removeprefix("Abstract")
    return re.sub(r"(?<=[a-z0-9])(?=[A-Z])", " ", name or "Block").lower()


def class_lines(rows):
    lines = defaultdict(set)
    for row in rows:
        kind, method, class_name, name = row.split(" ")
        if (kind, method) == ("item", "useOn") and class_name == "BlockItem":
            continue  # they are placed
        lines[f"{METHODS[kind, method]}: {words(class_name)}"].add(name)
    return lines


def break_lines(jar):
    tools = {tool: read_tag(jar, f"mineable/{tool}") for tool in ("pickaxe", "axe", "shovel", "hoe")}
    tiers = {tier: read_tag(jar, f"needs_{tier}_tool") for tier in ("stone", "iron", "diamond")}
    lines = defaultdict(set)
    for block in DATA["blocks"]:
        name = block["name"]
        tool = next((t for t, names in tools.items() if name in names), "any tool")
        if block["hardness"] < 0:
            tool = "cannot be broken"
        elif block["hardness"] == 0:
            tool = "at once"
        elif block["needs_tool"]:
            tier = next((f" of {t} or better" for t, names in tiers.items() if name in names), "")
            tool += f"{tier}, drops nothing without it"
        lines[f"break: {tool}"].add(name)
    return lines


def read_tag(jar, name):
    out = set()
    for value in json.loads(jar.read(f"data/minecraft/tags/block/{name}.json"))["values"]:
        out |= read_tag(jar, strip(value[1:])) if value.startswith("#") else {strip(value)}
    return out


def data_lines(jar):
    lines = defaultdict(set)
    for path in jar.namelist():
        match = re.fullmatch(r"data/minecraft/(recipe|damage_type|enchantment)/(.+)\.json", path)
        if match and match[1] == "recipe":
            lines[f"recipe: {strip(json.loads(jar.read(path))['type'])}"].add(match[2])
        elif match:
            lines[f"{match[1].removesuffix('_type')}: {match[2]}"] = set()
    return lines


def item_lines():
    """Components that all items have are left out, for example the size of a stack."""
    lines = defaultdict(set)
    for name, components in zip(DATA["items"], DATA["item_components"], strict=True):
        for number in components:
            lines[f"item with: {component_of(number)}"].add(name)
    return {line: names for line, names in lines.items() if len(names) < len(DATA["items"])}


def component_of(number):
    """The value starts with the number of its kind."""
    value = DATA["component_values"][number]
    data, kind, shift = bytes.fromhex(value) if isinstance(value, str) else value, 0, 0
    for byte in data:
        kind |= (byte & 0x7F) << shift
        shift += 7
        if byte < 0x80:
            return DATA["components"][kind]
    raise SystemExit(f"component value {number} has no kind")


def build(version, work):
    release, server = download_server(version)
    (work / "server.jar").write_bytes(server)
    script = ("set -e; java -DbundlerMainClass=net.minecraft.data.Main -jar server.jar --help > /dev/null; "
              "java -cp \"$(find versions libraries -name '*.jar' | tr '\\n' ':')\" Mechanics.java mechanics.txt")
    container = docker("create", "-w", "/w", f"eclipse-temurin:{release['javaVersion']['majorVersion']}-jdk",
                       "sh", "-c", script)
    try:
        for path in (work / "server.jar", HERE / "Mechanics.java"):
            docker("cp", "-q", str(path), f"{container}:/w/{path.name}")
        docker("start", "-a", container)
        docker("cp", "-q", f"{container}:/w/mechanics.txt", str(work / "mechanics.txt"))
        docker("cp", "-q", f"{container}:/w/versions", str(work / "versions"))
    finally:
        docker("rm", "-f", container)
    with zipfile.ZipFile(next((work / "versions").glob("*/*.jar"))) as jar:
        if json.loads(jar.read("version.json"))["id"] != DATA["version"]:
            raise SystemExit(f"run update.py first, the bot has the data of {DATA["version"]}")
        lines = break_lines(jar) | data_lines(jar)
    lines |= class_lines((work / "mechanics.txt").read_text().splitlines()) | item_lines()
    lines |= {f"window: {name}": set() for name in DATA["menus"]}
    lines |= {f"effect: {name}": set() for name in DATA["effects"]}
    lines |= {f"send: {name}": set() for name in DATA["packets"]["play"]["serverbound"]}
    order = list(SECTIONS)
    lines = {line: sorted(lines[line]) for line in sorted(lines, key=lambda k: (order.index(k.split(": ")[0]), k))}
    return {"version": DATA["version"], "lines": lines}


def text(mechanics, status):
    out = ["# What the bot can do", "",
           f"What a player can do or meet in Minecraft {mechanics['version']}. Made by "
           "`tools/minecraft_data/checklist.py`; do not edit it here.", "",
           f"The sections from *{SECTIONS['break']}* on are generated from the official server. The sections before "
           "are written by hand in `tools/minecraft_data/checklist.json`, because the server has no list of such "
           "things. They can miss something. So can the generated ones, when a thing is in none of the lists they "
           "are made from. Add what you find.", "",
           "Done means that a test on the official server shows it. Things that work alike share a line. "
           "`[~]` is done in part, and counts as to do. A line with *first* is needed to live alone for three days.",
           "", "| | done | to do | left out |",
           "|---|---:|---:|---:|"]
    body = []
    totals = [0, 0, 0]
    every = {line: [] for line in status if line.split(": ")[0] in BY_HAND} | mechanics["lines"]
    for section, title in (BY_HAND | SECTIONS).items():
        lines = {k: v for k, v in every.items() if k.split(": ")[0] == section}
        numbers = [0, 0, 0]
        body += ["", f"## {title}", ""]
        for line, names in lines.items():
            entry = status.get(line, {})
            state = 0 if entry.get("tests") else 2 if "left_out" in entry else 1
            numbers[state] += 1
            name = line.split(": ", 1)[1].replace("_", " ")
            same = [name.replace(" ", "_")]
            some = ", ".join(names[:4]) + (f" and {len(names) - 4} more" if len(names) > 4 else "")
            mark = "x" if state == 0 else "~" if "partly" in entry else " "
            body.append(f"- [{mark}] {name}" + (f": {some}" if names and names != same else "")
                        + (" *first*" if entry.get("first") else "")
                        + (f" (left out: {entry['left_out']})" if state == 2 else ""))
        out.append(f"| {title} | " + " | ".join(map(str, numbers)) + " |")
        totals = [a + b for a, b in zip(totals, numbers, strict=True)]
    out.append("| **All** | " + " | ".join(f"**{n}**" for n in totals) + " |")
    return "\n".join(out + body) + "\n"


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("version", nargs="?", default=DATA["version"])
    parser.add_argument("--only-text", action="store_true", help="make only CHECKLIST.md")
    args = parser.parse_args()
    if not args.only_text:
        with tempfile.TemporaryDirectory() as work:
            MECHANICS.write_text(json.dumps(build(args.version, Path(work)), indent=1) + "\n")
    mechanics, status = json.loads(MECHANICS.read_text()), json.loads(STATUS.read_text())
    TEXT.write_text(text(mechanics, status))
    print(f"{TEXT}: {TEXT.read_text().count('- [')} lines")


if __name__ == "__main__":
    main()

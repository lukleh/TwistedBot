"""Regenerate the data in internal/data and the examples for the tests from Mojang's official server jar.

    uv run tools/minecraft_data/update.py 26.4.1

Needs Docker, for the Java version the server requires. Everything comes from the official jar: Mojang's own
data generator (which does not start a server) and Extract.java, which reads the block shapes, the data
components of the items and the fields of the entities. Bodies.java writes how big the entities are into bodies.json.
What there is in the game and how to get it goes into know.json.gz, see know.py.
"""

import argparse
import gzip
import hashlib
import itertools
import json
import shutil
import subprocess
import tempfile
import urllib.request
import zipfile
from pathlib import Path

import know

HERE = Path(__file__).resolve().parent
OUTPUT = HERE.parent.parent / "internal" / "data" / "minecraft.json.gz"
BODIES = OUTPUT.with_name("bodies.json")
EXAMPLES = HERE.parent.parent / "internal" / "protocol" / "testdata" / "components.json"
MANIFEST = "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"
PREFIX = "minecraft:"


def fetch(url):
    with urllib.request.urlopen(url, timeout=120) as response:
        return response.read()


def docker(*args):
    return subprocess.run(["docker", *args], check=True, stdout=subprocess.PIPE, text=True).stdout.strip()


def strip(name):
    return name.removeprefix(PREFIX)


def run_generators(server_jar, java_version, out_dir):
    for name in ("reports", "versions"):  # from the last time
        shutil.rmtree(out_dir / name, ignore_errors=True)
    script = (
        "set -e; java -DbundlerMainClass=net.minecraft.data.Main -jar server.jar --reports; "
        "java -cp \"$(find versions libraries -name '*.jar' | tr '\\n' ':')\" Extract.java "
        "blocks.txt components.txt entities.txt; "
        "java -cp \"$(find versions libraries -name '*.jar' | tr '\\n' ':')\" Know.java know.txt; "
        "java -cp \"$(find versions libraries -name '*.jar' | tr '\\n' ':')\" Bodies.java bodies.json; "
        "java -cp \"$(find versions libraries -name '*.jar' | tr '\\n' ':')\" Biomes.java biomes.txt"
    )
    image = f"eclipse-temurin:{java_version}-jdk"
    container = docker("create", "-w", "/w", image, "sh", "-c", script)
    try:
        docker("cp", "-q", str(server_jar), f"{container}:/w/server.jar")
        for name in ("Extract.java", "Know.java", "Bodies.java", "Biomes.java"):
            docker("cp", "-q", str(HERE / name), f"{container}:/w/{name}")
        docker("start", "-a", container)
        docker("cp", "-q", f"{container}:/w/generated/reports", str(out_dir / "reports"))
        for name in ("blocks.txt", "components.txt", "entities.txt", "know.txt", "bodies.json", "biomes.txt"):
            docker("cp", "-q", f"{container}:/w/{name}", str(out_dir / name))
        docker("cp", "-q", f"{container}:/w/versions", str(out_dir / "versions"))
    finally:
        docker("rm", "-f", container)


def registry(registries, name):
    entries = registries[PREFIX + name]["entries"]
    names = sorted(entries, key=lambda n: entries[n]["protocol_id"])
    if [entries[n]["protocol_id"] for n in names] != list(range(len(names))):
        raise SystemExit(f"registry {name} has gaps in its ids")
    return [strip(n) for n in names]


def tag(jar, name, kind="block"):
    """Names of the blocks or items in a tag, with nested tags resolved."""
    out = set()
    for value in json.loads(jar.read(f"data/minecraft/tags/{kind}/{name}.json"))["values"]:
        if value.startswith("#"):
            out |= tag(jar, strip(value[1:]), kind)
        else:
            out.add(strip(value))
    return out


class Table(list):
    """A list without duplicates; `add` returns the index of the value."""

    def __init__(self):
        super().__init__()
        self.index = {}

    def add(self, value):
        key = json.dumps(value)
        if key not in self.index:
            self.index[key] = len(self)
            self.append(value)
        return self.index[key]


def number(text):
    value = float(text)
    return int(value) if value.is_integer() else value


def properties_of(report, name):
    """[[property, values], ...], ordered so that state ids count through the values, last one fastest."""
    states = [s.get("properties", {}) for s in report[PREFIX + name]["states"]]
    values = {n: list(dict.fromkeys(s[n] for s in states)) for n in states[0]}

    def first_change(n):  # the report does not always list the properties in the order that ids follow
        return next((i for i, s in enumerate(states) if s[n] != states[0][n]), len(states))

    ordered = {n: values[n] for n in sorted(values, key=first_change, reverse=True)}
    if [dict(zip(ordered, c, strict=True)) for c in itertools.product(*ordered.values())] != states:
        raise SystemExit(f"states of {name} are not in the expected order")
    return [[n, v] for n, v in ordered.items()]


def parse_blocks(lines, report):
    shapes, fluids, blocks = Table(), Table(), []

    def shape(text):
        return shapes.add([] if text == "-" else [[number(n) for n in box.split(",")] for box in text.split(";")])

    next_id = 0
    for line in lines:
        kind, *fields = line.split(" ")
        if kind == "B":
            name, friction, speed, jump, hardness, needs_tool = fields
            blocks.append({
                "name": name, "first_state": next_id, "properties": properties_of(report, name),
                "friction": number(friction), "speed_factor": number(speed), "jump_factor": number(jump),
                "hardness": number(hardness), "needs_tool": needs_tool == "true",
                "collision": [], "outline": [], "fluid": [],
            })
        else:
            state_id, collision, outline, fluid, amount, height = fields
            if int(state_id) != next_id:
                raise SystemExit(f"block state {state_id} is out of order, expected {next_id}")
            next_id += 1
            blocks[-1]["collision"].append(shape(collision))
            blocks[-1]["outline"].append(shape(outline))
            blocks[-1]["fluid"].append(fluids.add([fluid, int(amount), number(height)]))
    for block in blocks:
        for key in ("collision", "outline", "fluid"):
            if len(set(block[key])) == 1:  # the same for every state: keep the value once
                block[key] = block[key][0]
    return {"blocks": blocks, "shapes": shapes, "fluids": fluids, "state_count": next_id}


def parse_components(lines, items):
    """The components that items have from the start: a table with them in hex, and for each item its lines there."""
    values, of_item = Table(), {name: [] for name in items}
    for line in sorted(lines):  # Java gives them in another order each time
        item, _, data = line.split(" ")
        of_item[item].append(values.add(data))
    return {"component_values": values, "item_components": list(of_item.values())}


def examples_of(lines):
    """component -> the shortest and the longest of its values in hex"""
    values = {}
    for line in lines:
        _, name, data = line.split(" ")
        values.setdefault(name, set()).add(data)
    return {name: sorted({min(v, key=lambda d: (len(d), d)), max(v, key=lambda d: (len(d), d))})
            for name, v in sorted(values.items())}


def parse_entities(lines, entities):
    """Kinds of values, names of the fields of each entity, and particles. DATA_HEALTH_ID is called health."""
    kinds, particles, fields = [], [], {name: [] for name in entities}
    for line in lines:
        kind, *rest = line.split(" ")
        if kind == "P":
            particles.append(rest[0])
            continue
        if kind == "S":
            names, number, name = kinds, *rest
        else:
            names, number, name = fields[rest[0]], *rest[1:]
        if int(number) != len(names):
            raise SystemExit(f"{line} is out of order, expected {len(names)}")
        name = name.lower()
        names.append(name if kind == "S" else name.removeprefix("data_").removesuffix("_id"))
    for entity, names in fields.items():
        if not names or len(set(names)) != len(names):
            raise SystemExit(f"fields of {entity} are missing or not unique: {names}")
    return {"particles_with_data": particles, "entity_value_kinds": kinds, "entity_fields": list(fields.values())}


def trim(pattern):
    """Without empty rows and columns at the edges, like the server."""
    rows = [row.ljust(max(map(len, pattern))) for row in pattern]
    for _ in range(2):  # the columns are the rows of the pattern on its side
        used = [i for i, row in enumerate(rows) if row.strip()]
        rows = ["".join(column) for column in zip(*rows[used[0]:used[-1] + 1], strict=True)]
    return rows


def parse_recipes(jar):
    """What can be crafted: [item, count, width, places], where each place is empty or an index to `ingredients`, the
    items that can be there. The width is 0 when it does not matter where they are. Those that change what is put
    there (colours, repairs, fireworks...) are left out."""
    ingredients, recipes = Table(), []

    def ingredient(value):
        values = value if isinstance(value, list) else [value]
        return ingredients.add(sorted(set().union(*(
            tag(jar, strip(v[1:]), "item") if v.startswith("#") else {strip(v)} for v in values))))

    for path in sorted(jar.namelist()):
        if not (path.startswith("data/minecraft/recipe/") and path.endswith(".json")):
            continue
        recipe = json.loads(jar.read(path))
        kind = strip(recipe["type"])
        if kind not in ("crafting_shaped", "crafting_shapeless") or "components" in recipe["result"]:
            continue
        if kind == "crafting_shaped":
            pattern = trim(recipe["pattern"])
            width = len(pattern[0])
            keys = {" ": None} | {key: ingredient(value) for key, value in recipe["key"].items()}
            places = [keys[key] for row in pattern for key in row]
        else:
            width, places = 0, [ingredient(value) for value in recipe["ingredients"]]
        recipes.append([strip(recipe["result"]["id"]), recipe["result"].get("count", 1), width, places])
    return {"ingredients": ingredients, "recipes": recipes}


def download_server(version):
    manifest = json.loads(fetch(MANIFEST))
    if version == "latest":
        version = manifest["latest"]["release"]
    release = json.loads(fetch(next(v["url"] for v in manifest["versions"] if v["id"] == version)))
    server = fetch(release["downloads"]["server"]["url"])
    if hashlib.sha1(server).hexdigest() != release["downloads"]["server"]["sha1"]:
        raise SystemExit("the downloaded server does not match its checksum")
    return release, server


def prepare(version, server_jar, work):
    """Everything that is read later, in the directory `work`: the jar of the server, its reports, what Java prints."""
    if server_jar:
        (work / "server.jar").write_bytes(server_jar.read_bytes())
        with zipfile.ZipFile(work / "server.jar") as jar:
            java_version = json.loads(jar.read("version.json"))["java_version"]
    else:
        release, server = download_server(version)
        (work / "server.jar").write_bytes(server)
        java_version = release["javaVersion"]["majorVersion"]
    run_generators(work / "server.jar", java_version, work)


def build(work):
    reports = {n: json.loads((work / "reports" / f"{n}.json").read_text()) for n in ("packets", "registries", "blocks")}
    with zipfile.ZipFile(next((work / "versions").glob("*/*.jar"))) as jar:
        info = json.loads(jar.read("version.json"))
        climbable = sorted(tag(jar, "climbable"))
        signs = sorted(tag(jar, "all_signs"))
        recipes = parse_recipes(jar)
    lines = {n: (work / f"{n}.txt").read_text().splitlines() for n in ("blocks", "components", "entities")}
    items, entities = registry(reports["registries"], "item"), registry(reports["registries"], "entity_type")
    return {
        "version": info["id"],
        "protocol": info["protocol_version"],
        "packets": {
            state: {side: {strip(n): p["protocol_id"] for n, p in packets.items()} for side, packets in sides.items()}
            for state, sides in reports["packets"].items()
        },
        "items": items,
        "entities": entities,
        "components": registry(reports["registries"], "data_component_type"),
        "attributes": registry(reports["registries"], "attribute"),
        "effects": registry(reports["registries"], "mob_effect"),
        "menus": registry(reports["registries"], "menu"),
        "particles": registry(reports["registries"], "particle_type"),
        "climbable": climbable,
        "signs": signs,
        **recipes,
        **parse_blocks(lines["blocks"], reports["blocks"]),
        **parse_components(lines["components"], items),
        **parse_entities(lines["entities"], entities),
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("version", help="Minecraft release, for example 26.4.1, or 'latest'")
    parser.add_argument("--server", type=Path, help="this jar of the official server, instead of one from Mojang")
    parser.add_argument("--work", type=Path, help="keep what the generators have written here, for know.py")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as temporary:
        work = args.work or Path(temporary)
        work.mkdir(parents=True, exist_ok=True)
        prepare(args.version, args.server, work)
        data = build(work)
        examples = examples_of((work / "components.txt").read_text().splitlines())
        bodies = (work / "bodies.json").read_text()
        know.write(work)
    OUTPUT.write_bytes(gzip.compress(json.dumps(data, separators=(",", ":")).encode(), compresslevel=9, mtime=0))
    BODIES.write_text(bodies)
    EXAMPLES.write_text(json.dumps(examples, indent=1) + "\n")
    print(f"{OUTPUT}: Minecraft {data['version']}, protocol {data['protocol']}, {len(data['blocks'])} blocks, "
          f"{data['state_count']} states, {len(data['shapes'])} shapes, {OUTPUT.stat().st_size} bytes")
    print(f"{EXAMPLES}: examples of {len(examples)} from {len(data['components'])} components")


if __name__ == "__main__":
    main()

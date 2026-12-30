"""Regenerate twistedbot/data/minecraft.json.gz and the examples for the tests from Mojang's official server jar.

    uv run tools/minecraft_data/update.py 26.4.1

Needs Docker, for the Java version the server requires. Everything comes from the official jar: Mojang's own
data generator (which does not start a server) and Extract.java, which reads the block shapes and
examples of the data components.
"""

import argparse
import gzip
import hashlib
import itertools
import json
import subprocess
import tempfile
import urllib.request
import zipfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
OUTPUT = HERE.parent.parent / "twistedbot" / "data" / "minecraft.json.gz"
EXAMPLES = HERE.parent.parent / "tests" / "unit" / "components.json"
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
    script = (
        "set -e; java -DbundlerMainClass=net.minecraft.data.Main -jar server.jar --reports; "
        "java -cp \"$(find versions libraries -name '*.jar' | tr '\\n' ':')\" Extract.java blocks.txt components.txt"
    )
    image = f"eclipse-temurin:{java_version}-jdk"
    container = docker("create", "-w", "/w", image, "sh", "-c", script)
    try:
        docker("cp", "-q", str(server_jar), f"{container}:/w/server.jar")
        docker("cp", "-q", str(HERE / "Extract.java"), f"{container}:/w/Extract.java")
        docker("start", "-a", container)
        docker("cp", "-q", f"{container}:/w/generated/reports", str(out_dir / "reports"))
        docker("cp", "-q", f"{container}:/w/blocks.txt", str(out_dir / "blocks.txt"))
        docker("cp", "-q", f"{container}:/w/components.txt", str(out_dir / "components.txt"))
        docker("cp", "-q", f"{container}:/w/versions", str(out_dir / "versions"))
    finally:
        docker("rm", "-f", container)


def registry(registries, name):
    entries = registries[PREFIX + name]["entries"]
    names = sorted(entries, key=lambda n: entries[n]["protocol_id"])
    if [entries[n]["protocol_id"] for n in names] != list(range(len(names))):
        raise SystemExit(f"registry {name} has gaps in its ids")
    return [strip(n) for n in names]


def tag(jar, name):
    """Names of the blocks in a block tag, with nested tags resolved."""
    out = set()
    for value in json.loads(jar.read(f"data/minecraft/tags/block/{name}.json"))["values"]:
        if value.startswith("#"):
            out |= tag(jar, strip(value[1:]))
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
            name, friction, speed, jump = fields
            blocks.append({
                "name": name, "first_state": next_id, "properties": properties_of(report, name),
                "friction": number(friction), "speed_factor": number(speed), "jump_factor": number(jump),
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


def parse_components(lines):
    """name -> its examples in hex, without duplicates"""
    examples = {}
    for name, data in sorted(line.split(" ") for line in lines):
        if data not in examples.setdefault(name, []):
            examples[name].append(data)
    return examples


def build(version, work):
    manifest = json.loads(fetch(MANIFEST))
    if version == "latest":
        version = manifest["latest"]["release"]
    release = json.loads(fetch(next(v["url"] for v in manifest["versions"] if v["id"] == version)))
    server = fetch(release["downloads"]["server"]["url"])
    if hashlib.sha1(server).hexdigest() != release["downloads"]["server"]["sha1"]:
        raise SystemExit("the downloaded server does not match its checksum")
    (work / "server.jar").write_bytes(server)
    run_generators(work / "server.jar", release["javaVersion"]["majorVersion"], work)

    reports = {n: json.loads((work / "reports" / f"{n}.json").read_text()) for n in ("packets", "registries", "blocks")}
    with zipfile.ZipFile(next((work / "versions").glob("*/*.jar"))) as jar:
        info = json.loads(jar.read("version.json"))
        climbable = sorted(tag(jar, "climbable"))
        signs = sorted(tag(jar, "all_signs"))
    return {
        "version": info["id"],
        "protocol": info["protocol_version"],
        "packets": {
            state: {side: {strip(n): p["protocol_id"] for n, p in packets.items()} for side, packets in sides.items()}
            for state, sides in reports["packets"].items()
        },
        "items": registry(reports["registries"], "item"),
        "entities": registry(reports["registries"], "entity_type"),
        "components": registry(reports["registries"], "data_component_type"),
        "attributes": registry(reports["registries"], "attribute"),
        "climbable": climbable,
        "signs": signs,
        **parse_blocks((work / "blocks.txt").read_text().splitlines(), reports["blocks"]),
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("version", help="Minecraft release, for example 26.4.1, or 'latest'")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as work:
        data = build(args.version, Path(work))
        examples = parse_components((Path(work) / "components.txt").read_text().splitlines())
    OUTPUT.write_bytes(gzip.compress(json.dumps(data, separators=(",", ":")).encode(), mtime=0))
    EXAMPLES.write_text(json.dumps(examples, indent=1) + "\n")
    print(f"{OUTPUT}: Minecraft {data['version']}, protocol {data['protocol']}, {len(data['blocks'])} blocks, "
          f"{data['state_count']} states, {len(data['shapes'])} shapes, {OUTPUT.stat().st_size} bytes")
    print(f"{EXAMPLES}: examples of {len(examples)} from {len(data['components'])} components")


if __name__ == "__main__":
    main()

"""Regenerate the packets for the tests of the Go bot and the names in twistedbot/data/wire.json.gz.

    uv run tools/minecraft_data/packets.py 26.4.1
    uv run tools/minecraft_data/packets.py --server-jar server.jar

Needs Docker, like update.py. Packets.java writes both with the code of the official server. wire.json.gz has names of
what the server sends as a number and what is not in minecraft.json.gz: sounds and their sources, kinds of blocks that
have data, and potions with their effects. And rules of the dimensions that the server does not send, such as where a
bed explodes.
"""

import argparse
import gzip
import json
import tempfile
from pathlib import Path

import update

ROOT = update.HERE.parent.parent
PACKETS = ROOT / "internal" / "protocol" / "testdata" / "packets.txt"
OUTPUT = ROOT / "twistedbot" / "data" / "wire.json.gz"


def run(server_jar, java_version, out_dir):
    script = (
        "set -e; java -DbundlerMainClass=net.minecraft.data.Main -jar server.jar --help > /dev/null; "
        "java -cp \"$(find versions libraries -name '*.jar' | tr '\\n' ':')\" Packets.java packets.txt names.txt"
    )
    container = update.docker("create", "-w", "/w", f"eclipse-temurin:{java_version}-jdk", "sh", "-c", script)
    try:
        update.docker("cp", "-q", str(server_jar), f"{container}:/w/server.jar")
        update.docker("cp", "-q", str(update.HERE / "Packets.java"), f"{container}:/w/Packets.java")
        update.docker("start", "-a", container)
        for name in ("packets.txt", "names.txt"):
            update.docker("cp", "-q", f"{container}:/w/{name}", str(out_dir / name))
    finally:
        update.docker("rm", "-f", container)


def parse_names(lines):
    names, dimensions, effects = {"sound": [], "sound_source": [], "block_entity": [], "potion": []}, {}, []
    for line in lines:
        kind, number, name, *more = line.split(" ")
        if kind == "dimension":
            dimensions[update.strip(number)] = json.loads(name)
            continue
        if int(number) != len(names[kind]):
            raise SystemExit(f"{line} is out of order, expected {len(names[kind])}")
        names[kind].append(update.strip(name))
        if kind == "potion":
            effects.append(json.loads(more[0]))
    return {
        "sounds": names["sound"], "sound_sources": names["sound_source"], "block_entities": names["block_entity"],
        "potions": list(zip(names["potion"], effects, strict=True)), "dimensions": dimensions,
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("version", nargs="?", help="Minecraft release, for example 26.4.1, or 'latest'")
    parser.add_argument("--server-jar", type=Path, help="the official one, when it is already here")
    parser.add_argument("--java", type=int, default=25, help="version of Java for --server-jar")
    args = parser.parse_args()
    if bool(args.version) == bool(args.server_jar):
        parser.error("give a version or a jar")
    with tempfile.TemporaryDirectory() as work:
        jar, java = args.server_jar, args.java
        if jar is None:
            release, server = update.download_server(args.version)
            jar, java = Path(work) / "server.jar", release["javaVersion"]["majorVersion"]
            jar.write_bytes(server)
        run(jar.resolve(), java, Path(work))
        packets = (Path(work) / "packets.txt").read_text()
        names = parse_names((Path(work) / "names.txt").read_text().splitlines())
    PACKETS.write_text(packets)
    OUTPUT.write_bytes(gzip.compress(json.dumps(names, separators=(",", ":")).encode(), compresslevel=9, mtime=0))
    print(f"{PACKETS}: {len(packets.splitlines())} packets")
    print(f"{OUTPUT}: {len(names['sounds'])} sounds, {len(names['block_entities'])} kinds of blocks with data")


if __name__ == "__main__":
    main()

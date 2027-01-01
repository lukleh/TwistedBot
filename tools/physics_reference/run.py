"""Compare the physics of the bot, internal/physics, with the movement code of the official server, tick by tick.

    uv run tools/physics_reference/run.py --eula
    uv run tools/physics_reference/run.py --eula --java /path/to/jdk --server /path/to/server.jar
    uv run tools/physics_reference/run.py --eula --save

Referee.java moves a real player object inside the official server through random arenas, and our physics gets the
same blocks and keys. Without --java and --server it needs Docker, and the server is downloaded from Mojang. The server
runs in a temporary directory and listens only on this computer, on a port that the system chooses. It does not start
without the end user license agreement of Minecraft, and --eula says that you agree to it: https://aka.ms/MinecraftEULA

A tick is the same when position and velocity differ by less than TOLERANCE. The official server itself accepts
a quarter of a block, but a small error grows when it decides whether a corner is hit, so that is no measure. The
code computes in doubles, with some constants and products in floats, and does the same operations as the official
one, so nothing but the last digits may differ. A float is exact to 6e-8, and where one is forgotten, the difference
is over the tolerance soon.

--save writes internal/physics/testdata/physics_cases.json.gz, from which a unit test repeats the comparison without
Java.
"""

import argparse
import contextlib
import gzip
import hashlib
import json
import math
import os
import signal
import subprocess
import sys
import tarfile
import tempfile
import urllib.request
import zipfile
from collections import Counter
from dataclasses import replace
from pathlib import Path

from arena import commands, first_difference, read_answers, to_json
from generate import Generator
from ours import STATES, VERSION, replay

HERE = Path(__file__).resolve().parent
CASES = HERE.parent.parent / "internal" / "physics" / "testdata" / "physics_cases.json.gz"
MANIFEST = "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"
TOLERANCE = 1e-9
SAVED_DIGITS = 7
SAVED_ROUNDS = 15  # how many arenas for each kind of a block to choose from
TIMEOUT = 600

PROPERTIES = """\
server-ip=127.0.0.1
server-port=0
online-mode=false
white-list=true
enable-status=false
enable-query=false
enable-rcon=false
management-server-enabled=false
level-type=minecraft\\:flat
generator-settings={"layers"\\:[],"biome"\\:"minecraft\\:plains"}
generate-structures=false
difficulty=peaceful
view-distance=2
simulation-distance=2
max-tick-time=-1
"""


def fetch(url):
    with urllib.request.urlopen(url, timeout=120) as response:
        return response.read()


def download(version, work):
    """The official server, and the version of Java that it needs."""
    manifest = json.loads(fetch(MANIFEST))
    release = json.loads(fetch(next(v["url"] for v in manifest["versions"] if v["id"] == version)))
    server = fetch(release["downloads"]["server"]["url"])
    if hashlib.sha1(server).hexdigest() != release["downloads"]["server"]["sha1"]:
        raise SystemExit("the downloaded server does not match its checksum")
    (work / "server.jar").write_bytes(server)
    return work / "server.jar", release["javaVersion"]["majorVersion"]


def unpack(server_jar, directory):
    """The jar of the server is only a box with the real one and with its libraries."""
    with zipfile.ZipFile(server_jar) as jar:
        for name in jar.namelist():
            if name.startswith(("META-INF/versions/", "META-INF/libraries/")) and name.endswith(".jar"):
                jar.extract(name, directory)
    return directory / "META-INF"


def java_command(classpath, memory="1500M"):
    return [f"-Xmx{memory}", "--add-opens", "java.base/java.lang=ALL-UNNAMED", "-cp", classpath,
            "Referee.java", "arenas.txt", "answers.txt"]


def run_local(java, jars, work):
    # Referee.java ends itself when this process is gone, because nobody else would stop it
    java = java / "bin" / "java" if (java / "bin" / "java").exists() else java
    with open(work / "log.txt", "w") as log:
        subprocess.run([java, *java_command(os.pathsep.join(str(j) for j in jars))], cwd=work, timeout=TIMEOUT,
                       stdout=log, stderr=subprocess.STDOUT, stdin=subprocess.DEVNULL, check=True)


def run_docker(java_version, work):
    """In a container without a network. It gets the files through its input and writes the answers to its output.

    The input stays open as long as we wait. When it closes, for whatever reason, the container ends and docker removes
    it. So docker itself is never stopped, also not by a Ctrl+C: between making a container and starting it, it would
    leave it there.
    """
    classpath = "$(find jars -name '*.jar' | tr '\\n' ':')"
    command = " ".join(java_command(f'"{classpath}"'))
    script = (f"tar xf - && {{ java {command} >&2 & java=$!; exec 3<&0; {{ cat <&3 >/dev/null; kill $java; }} & "
              "wait $java && cat answers.txt; }")
    docker = ["docker", "run", "--rm", "-i", "--network", "none", "-w", "/w", f"eclipse-temurin:{java_version}-jdk",
              "sh", "-c", script]
    names = sorted(work.iterdir())
    with open(work / "log.txt", "w") as log, open(work / "answers.txt", "w") as answers:
        process = subprocess.Popen(docker, stdin=subprocess.PIPE, stdout=answers, stderr=log, start_new_session=True)
        try:
            with tarfile.open(fileobj=process.stdin, mode="w|") as tar:
                for name in names:
                    tar.add(name, name.name)
            process.stdin.flush()
            process.wait(TIMEOUT)
        except BrokenPipeError:
            pass  # it has ended, the log says why
        finally:
            with contextlib.suppress(BrokenPipeError):
                process.stdin.close()
            process.wait()
    if process.returncode:
        raise subprocess.CalledProcessError(process.returncode, "docker run")


def end_of_log(work):
    log = work / "log.txt"
    return "\n".join(log.read_text().splitlines()[-40:]) if log.exists() else ""


def ask_referee(todo, version, java, server):
    """What the official code does in the arenas."""
    with tempfile.TemporaryDirectory(prefix="physics-reference-") as work:
        work = Path(work)
        java_version = None
        if server is None:
            server, java_version = download(version, work)
        jars = server if server.is_dir() else unpack(server, work / "jars")
        for name in ("versions", "libraries"):
            if not (jars / name).is_dir():
                raise SystemExit(f"{jars} is not an unpacked server, it has no {name}")
        (work / "Referee.java").write_bytes((HERE / "Referee.java").read_bytes())
        (work / "eula.txt").write_text("eula=true\n")
        (work / "server.properties").write_text(PROPERTIES)
        (work / "arenas.txt").write_text("".join(f"{line}\n" for a in todo for line in commands(a)))
        try:
            if java:
                names = ("versions", "libraries")
                run_local(java, [j.resolve() for n in names for j in (jars / n).rglob("*.jar")], work)
            else:
                run_docker(java_version, work)
        except subprocess.TimeoutExpired:
            raise SystemExit(f"the referee took more than {TIMEOUT} s:\n{end_of_log(work)}") from None
        except subprocess.CalledProcessError as e:
            raise SystemExit(f"{e}\n{end_of_log(work)}") from None
        answers = read_answers((work / "answers.txt").read_text().splitlines())
    if len(answers) != len(todo) or any(len(a.ticks) != len(t.keys) for a, t in zip(answers, todo, strict=True)):
        raise SystemExit("the referee did not answer everything")
    return answers


# ---- report

def describe(arena, number, difference):
    tick, distance, ours, theirs = difference
    names = Counter(STATES[s].name for (_, y, _), s in arena.blocks.items())
    def line(who, state):
        position, velocity, on_ground = state
        return f"    {who:8} at {position}, velocity {velocity}, {'on the ground' if on_ground else 'in the air'}"
    return "\n".join([
        f"  {arena.kind} (arena {number}), tick {tick}: {distance:.2g} apart, keys {arena.keys[tick]}, "
        f"blocks {', '.join(n for n, _ in names.most_common(6))}", line("ours", ours), line("official", theirs)])


def report(todo, answers, shown, tolerance):
    """Print how many arenas are the same and return the numbers of the others."""
    totals, different = {}, []
    ticks = 0
    ours = replay(todo, [answer.changes for answer in answers])
    for number, (arena, answer, own) in enumerate(zip(todo, answers, ours, strict=True)):
        difference = first_difference(own, answer, tolerance)
        ticks += len(arena.keys) if difference is None else difference[0] + 1
        total = totals.setdefault(arena.kind, [0, 0])
        total[0] += difference is None
        total[1] += 1
        if difference:
            different.append((number, difference))
    for kind, (same, count) in totals.items():
        print(f"  {kind:22} {same:5} of {count:5} arenas the same")
    print(f"  {'together':22} {len(todo) - len(different):5} of {len(todo):5}; {ticks} ticks")
    for number, difference in different[:shown]:
        print(describe(todo[number], number, difference))
    if len(different) > shown:
        print(f"  ... and {len(different) - shown} more")
    return [number for number, _ in different]


# ---- saved cases

def without_far_blocks(arena, answer):
    """The path decides which blocks can matter: the ones that it touches and their neighbours."""
    near = {(math.floor(x) + i, math.floor(z) + j)
            for (x, _, z), *_ in answer.ticks for i in range(-3, 4) for j in range(-3, 4)}
    return replace(arena, blocks={p: s for p, s in arena.blocks.items() if (p[0], p[2]) in near})


def kinds_that_matter(cases, kinds):
    """For each case the kinds of blocks without which the player would get elsewhere."""
    tries = [(number, kind) for number, (arena, _) in enumerate(cases)
             for kind in kinds.intersection(arena.blocks.values())]
    without = [replace(cases[number][0], blocks={p: s for p, s in cases[number][0].blocks.items() if s != kind})
               for number, kind in tries]
    paths = replay(without, [cases[number][1].changes for number, _ in tries])
    out = [set() for _ in cases]
    for (number, kind), path in zip(tries, paths, strict=True):
        answer = cases[number][1]
        if any(math.dist(p, q) > 1e-3 for (p, *_), (q, *_) in zip(answer.ticks, path, strict=True)):
            out[number].add(kind)
    return out


def save(generator, ask):
    """Write a few arenas in which every kind of a block matters, and some of each other sort."""
    todo = list(generator.few(SAVED_ROUNDS))
    kinds = set(generator.kinds)
    cases = [(without_far_blocks(arena, answer), answer) for arena, answer in zip(todo, ask(todo), strict=True)]
    ours = replay([arena for arena, _ in cases], [answer.changes for _, answer in cases])
    if any(first_difference(own, answer, TOLERANCE) for own, (_, answer) in zip(ours, cases, strict=True)):
        raise SystemExit("the physics is not the same as the official code, nothing is saved")
    chosen = [case for case in cases if case[0].kind != "shapes"]
    shapes = [case for case in cases if case[0].kind == "shapes"]
    choice = list(zip(kinds_that_matter(shapes, kinds), shapes, strict=True))
    missing = set(kinds)
    while missing and choice:
        best = max(choice, key=lambda c: len(c[0] & missing))
        if not best[0] & missing:
            break
        missing -= best[0]
        chosen.append(best[1])
    data = {"version": VERSION, "digits": SAVED_DIGITS,
            "cases": [to_json(*case, SAVED_DIGITS, lambda s: STATES[s].text) for case in chosen]}
    CASES.write_bytes(gzip.compress(json.dumps(data, separators=(",", ":")).encode(), mtime=0))
    print(f"{CASES}: {len(chosen)} arenas, {CASES.stat().st_size} bytes, {len(kinds) - len(missing)} of {len(kinds)} "
          f"kinds of blocks change the path")
    if missing:
        print("  not these:", ", ".join(sorted(STATES[s].text for s in missing)))


def main():
    for number in (signal.SIGTERM, signal.SIGHUP):  # otherwise the server would go on without us
        signal.signal(number, lambda n, _: sys.exit(128 + n))
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--eula", action="store_true", help="you agree to the EULA of Minecraft")
    parser.add_argument("--seed", type=int, default=1)
    parser.add_argument("--count", type=int, default=40, help="arenas of each sort, default 40")
    parser.add_argument("--rounds", type=int, default=1, help="arenas for each shape, default 1")
    parser.add_argument("--show", type=int, default=5, help="how many differences to describe, default 5")
    parser.add_argument("--tolerance", type=float, default=TOLERANCE, help="default %(default)s")
    parser.add_argument("--version", default=VERSION, help="Minecraft release, default %(default)s")
    parser.add_argument("--java", type=Path, help="directory of a JDK, or its java, instead of Docker")
    parser.add_argument("--server", type=Path, help="server.jar from Mojang, or a directory with its versions/ and "
                        "libraries/; needs --java")
    parser.add_argument("--save", action="store_true", help=f"write {CASES.name} for the unit test")
    args = parser.parse_args()
    if not args.eula:
        parser.error("the server needs --eula, see https://aka.ms/MinecraftEULA")
    if (args.java is None) != (args.server is None):
        parser.error("--java and --server belong together")

    def ask(todo):
        return ask_referee(todo, args.version, args.java, args.server)

    generator = Generator(args.seed)
    if args.save:
        save(generator, ask)
        return
    todo = list(generator.arenas(args.count, args.rounds))
    uncounted = list(generator.uncounted(min(args.count, 10)))
    print(f"seed {args.seed}: {len(todo)} arenas, {len(generator.kinds)} kinds of blocks")
    answers = ask(todo + uncounted)
    different = report(todo, answers[:len(todo)], args.show, args.tolerance)
    print("Not in any arena:", ", ".join(generator.left_out()))
    print("Not counted, only compared:")
    report(uncounted, answers[len(todo):], 0, args.tolerance)
    sys.exit(1 if different else 0)


if __name__ == "__main__":
    main()

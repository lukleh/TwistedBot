"""Let the bot live through situations in one and the same world, and score what comes out.

    uv run tools/scenarios/run.py --eula --java /path/to/java --server /path/to/server.jar --world /path/to/save
    uv run tools/scenarios/run.py ... --edit
    uv run tools/scenarios/run.py ... --only village,forest_at_dusk --repeat 3 --save before.json
    uv run tools/scenarios/run.py ... --repeat 3 --compare before.json

The tests in tests/e2e ask whether one action works. This asks how the bot copes when things come together: hunger,
monsters, a night that falls, a house that it must not take apart. Each run is in a new copy of the saved world, so the
ground is always the same. The mobs are not, so a single run says little.

When there is no saved world yet, it is made from a seed and the commands in world.txt. --edit opens the saved world
itself on localhost:25580 for players, in creative mode, until Enter is pressed. What they build there stays, and all
later runs start with it.

The scores are what the official server has counted for the player, not what the bot believes. The server listens only
on this computer. It does not start without the end user license agreement of Minecraft, and --eula says that you agree
to it: https://aka.ms/MinecraftEULA
"""

import argparse
import contextlib
import json
import os
import re
import shutil
import socket
import statistics
import subprocess
import sys
import tempfile
import time
from collections import Counter
from concurrent.futures import ThreadPoolExecutor
from dataclasses import dataclass
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent.parent
sys.path[:0] = [str(ROOT), str(ROOT / "tests" / "e2e")]

SEED = 103
MORNING, DUSK, NIGHT = 0, 11000, 13500
PASSWORD = "scenario"
HOUSE, HOUSE_LOGS = "-21 -64 3 -15 319 9", 16  # that of world.txt, from the bottom to the top of the world
EDIT_PORT = 25580
SITE = 48  # blocks around the place of a scenario that are there from the start
EVERY = 5  # seconds between two looks
NEAR = 3  # blocks: who stays within them has not got on
BUILT = re.compile(r"_(planks|stairs|slab|fence|fence_gate|door|trapdoor|bed|wool|pane|carpet|wall|bricks|torch)$"
                   r"|^(cobblestone|glass|torch|hay_block|bell|chest|barrel|lantern|campfire|dirt_path|farmland)$")
PROPERTIES = """\
server-ip=127.0.0.1
server-port={port}
online-mode=false
white-list=false
enable-rcon=true
rcon.port={rcon}
rcon.password={password}
level-seed={seed}
difficulty={difficulty}
gamemode={gamemode}
spawn-protection=0
view-distance=6
simulation-distance=6
"""


@dataclass(frozen=True)
class Scenario:
    name: str
    x: int
    z: int
    time: int = MORNING
    minutes: float = 15
    order: str = "live"
    with_player: bool = False  # somebody whom the bot should protect, who does nothing
    gives: tuple = ()
    zombies: int = 0  # that come to them


SCENARIOS = [
    Scenario("forest", 0, 0),
    Scenario("village", 336, 1456),
    Scenario("dark_forest", -192, 192),
    Scenario("swamp", -448, -96),
    Scenario("hills", -416, -416),
    Scenario("snow_slope", 640, -704),
    Scenario("forest_at_dusk", 0, 0, DUSK, 6),
    Scenario("swamp_at_dusk", -448, -96, DUSK, 6),
    Scenario("player_in_danger", 336, 1300, NIGHT, 3, "follow", True, ("iron_sword",), 3),
]
SCORES = ["deaths", "damage", "tools_min", "food_min", "bed_min", "stuck_min", "broken", "player_deaths",
          "player_damage"]  # the smaller the better


# ---- one scenario, in a process of its own because the classes of the tests take names and ports from the environment

def play(scenario, folder):
    import conftest as c
    rcon, bot, player = c.Server().rcon, c.Bot(), c.Player(c.HOST, c.PORT, c.COMMANDER)
    names = [c.BOT, c.COMMANDER]
    try:
        c.wait_until(lambda: set(names) <= set(rcon("list").partition(": ")[2].split(", ")), 60, "both have joined")
        for name in names:
            rcon(f"gamemode survival {name}")
            rcon(f"effect give {name} resistance 30 9 true")
        put_on_land(rcon, scenario, c.BOT)
        rcon(f"tp {c.COMMANDER} {c.BOT}")
        for name in names:
            rcon(f"execute at {name} run spawnpoint {name}")
        for item in scenario.gives:
            rcon(f"item replace entity {c.BOT} hotbar.0 with {item}")
        time.sleep(5)  # until the ground is there
        player.say(scenario.order)
        time.sleep(1)
        if scenario.with_player:
            for name in names:
                rcon(f"effect clear {name}")
            for number in range(scenario.zombies):
                rcon(f"execute at {c.COMMANDER} positioned ~{8 + 2 * number} ~ ~8 positioned over motion_blocking run "
                     "summon zombie ~ ~ ~ {PersistenceRequired:1b}")
        else:
            player.close()
        found = watch(scenario, bot, rcon, c.BOT)
        # The server counts what the bot breaks, but not where. The world is thrown away, so the logs can be counted so.
        answer = rcon(f"execute if loaded -18 0 6 run fill {HOUSE} air replace oak_log")
    finally:
        with contextlib.suppress(OSError):
            player.close()
        bot.stop()
        (folder / f"{scenario.name}.log").write_text(bot.log)
    c.wait_until(lambda: c.BOT not in rcon("list"), 30, "the bot has left")  # the server has written what it counted
    found["errors"] = bot.log.count("Traceback") + bot.log.count("Unhandled")
    found |= of_server(folder, rcon, c.BOT)
    if "filled" in answer:
        found["broken"] += max(0, HOUSE_LOGS - int(re.search(r"filled (\d+)", answer)[1]))
    if scenario.with_player:
        theirs = of_server(folder, rcon, c.COMMANDER)
        found |= {"player_deaths": theirs["deaths"], "player_damage": theirs["damage"]}
    return found


def put_on_land(rcon, scenario, name):
    for i in range(20):
        if "Could not" not in rcon(f"spreadplayers {scenario.x + 16 * i} {scenario.z} 0 3 false {name}"):
            return
    raise SystemExit(f"{scenario.name}: there is no land")


def watch(scenario, bot, rcon, name):
    """When it had each thing for the first time, and for how long it did not get on while something was missing."""
    start = time.monotonic()
    first, place, since, stuck = {}, None, start, 0
    while (now := time.monotonic()) - start < scenario.minutes * 60 and bot.process.poll() is None:
        items = set(re.findall(r'id: "minecraft:(\w+)"', rcon(f"data get entity {name} Inventory")))
        minutes = round((now - start) / 60, 1)
        if any(i.endswith("_sword") for i in items) and any(i.endswith("_axe") for i in items):
            first.setdefault("tools_min", minutes)
        if items & {"beef", "porkchop", "mutton", "chicken", "rabbit", "bread", "apple"}:
            first.setdefault("food_min", minutes)
        if any(i.endswith("_bed") for i in items):
            first.setdefault("bed_min", minutes)
        here = [float(n) for n in re.findall(r"(-?[\d.E-]+)d", rcon(f"data get entity {name} Pos"))]
        is_night = int(re.sub(r"\D", "", rcon("time query time")) or 0) % 24000 > 12500
        if len(here) == 3 and (place is None or max(abs(a - b) for a, b in zip(here, place, strict=True)) > NEAR):
            place, since = here, now
        elif is_night:
            since = now  # it should stay where it is
        elif len(first) < 3 and scenario.order == "live":
            stuck = max(stuck, now - since)
        time.sleep(EVERY)
    never = {} if scenario.order != "live" else dict.fromkeys(("tools_min", "food_min", "bed_min"))
    return never | first | {"stuck_min": round(stuck / 60, 1), "ended_early": bot.process.poll() is not None}


def of_server(folder, rcon, name):
    rcon("save-all flush")
    ids = {entry["name"]: entry["uuid"] for entry in json.loads((folder / "usercache.json").read_text())}
    counts = json.loads(next((folder / "world").rglob(f"stats/{ids[name]}.json")).read_text())["stats"]
    def of(kind):
        found = counts.get(f"minecraft:{kind}", {})
        return Counter({key.removeprefix("minecraft:"): count for key, count in found.items()})
    own = of("used")
    broken = {block: count - own[block] for block, count in of("mined").items() if BUILT.search(block)}
    return {"deaths": of("custom")["deaths"], "damage": of("custom")["damage_taken"] / 10,
            "broken": sum(count for count in broken.values() if count > 0)}


# ---- the servers

def free_ports(count):
    with contextlib.ExitStack() as stack:
        sockets = [stack.enter_context(socket.socket()) for _ in range(count)]
        for s in sockets:
            s.bind(("127.0.0.1", 0))
        return [s.getsockname()[1] for s in sockets]


@contextlib.contextmanager
def server(args, folder, port=None, gamemode="survival", difficulty="normal"):
    """In the folder, with the world that is there. Yields its two ports."""
    free, rcon_port = free_ports(2)
    port = port or free
    (folder / "eula.txt").write_text("eula=true\n")
    (folder / "server.properties").write_text(PROPERTIES.format(
        port=port, rcon=rcon_port, password=PASSWORD, seed=SEED, gamemode=gamemode, difficulty=difficulty))
    with open(folder / "out.txt", "w") as out:
        process = subprocess.Popen([args.java, "-Xmx2000M", "-jar", args.server.resolve(), "nogui"], cwd=folder,
                                   stdin=subprocess.PIPE, stdout=out, stderr=subprocess.STDOUT)
    try:
        end = time.monotonic() + 120
        while "Done (" not in (log := (folder / "out.txt").read_text()):
            if process.poll() is not None or time.monotonic() > end:
                raise SystemExit(f"the server does not start:\n{log[-2000:]}")
            time.sleep(0.5)
        yield port, rcon_port
    finally:
        with contextlib.suppress(OSError):
            process.stdin.write(b"stop\n")
            process.stdin.flush()
        try:
            process.wait(60)
        except subprocess.TimeoutExpired:
            process.kill()


def load(rcon, x, z):
    rcon(f"forceload add {x - SITE} {z - SITE} {x + SITE} {z + SITE}")
    end = time.monotonic() + 120
    for corner_x in (x - SITE, x + SITE):
        for corner_z in (z - SITE, z + SITE):
            while "passed" not in rcon(f"execute if loaded {corner_x} 0 {corner_z}"):
                if time.monotonic() > end:
                    raise SystemExit(f"the ground at {x} {z} does not come")
                time.sleep(0.5)


def ground_at(rcon, x, z):
    """The lowest of some places, because there can be a tree."""
    found = []
    for dx in (-3, 0, 3):
        for dz in (-3, 0, 3):
            rcon(f"execute positioned {x + dx} 0 {z + dz} positioned over motion_blocking_no_leaves "
                 "run summon marker ~ ~ ~ {Tags:[ground]}")
            found.append(float(re.search(r"(-?[\d.]+)d", rcon("data get entity @e[tag=ground,limit=1] Pos[1]"))[1]))
            rcon("kill @e[tag=ground]")
    return round(min(found))


def make_world(args):
    """The save is only there when it is complete."""
    from rcon import Rcon
    with tempfile.TemporaryDirectory(prefix="scenarios-") as work:
        with server(args, Path(work), difficulty="peaceful") as (_, rcon_port):
            rcon = Rcon("127.0.0.1", rcon_port, PASSWORD)
            rcon("gamerule advance_time false")
            for x, z in {(s.x, s.z) for s in SCENARIOS}:
                load(rcon, x, z)
            ground = {}  # before anything is built there
            for line in (HERE / "world.txt").read_text().splitlines():
                if line and not line.startswith("#"):
                    x, z, command = re.fullmatch(r"\[(\S+) (\S+)\] (.*)", line).groups()
                    place = int(x), int(z)
                    if place not in ground:
                        ground[place] = ground_at(rcon, *place)
                    answer = rcon(f"execute positioned {x} {ground[place]} {z} run {command}")
                    if not re.search("^Successfully|^Changed|^No blocks", answer):
                        raise SystemExit(f"{line}: {answer}")
            rcon("forceload remove all")
            rcon("gamerule advance_time true")
            rcon.close()
        args.world.parent.mkdir(parents=True, exist_ok=True)
        shutil.move(Path(work) / "world", args.world)
    print(f"made the world {args.world}")


def edit(args):
    with tempfile.TemporaryDirectory(prefix="scenarios-") as work:
        (Path(work) / "world").symlink_to(args.world.resolve(), target_is_directory=True)
        with server(args, Path(work), EDIT_PORT, "creative", "peaceful"):
            input(f"The world is open on localhost:{EDIT_PORT}. Enter closes and saves it. ")


def run_group(scenarios, args, folder):
    """All that begin at the same time of the day, on one server."""
    from rcon import Rcon
    shutil.copytree(args.world, folder / "world")
    with server(args, folder) as (port, rcon_port):
        rcon = Rcon("127.0.0.1", rcon_port, PASSWORD)
        rcon(f"time set {scenarios[0].time}")
        rcon.close()
        env = os.environ | {"TWISTEDBOT_TEST_PORT": str(port), "TWISTEDBOT_TEST_RCON_PORT": str(rcon_port),
                            "TWISTEDBOT_TEST_RCON_PASSWORD": PASSWORD}
        children = [subprocess.Popen(
            [sys.executable, __file__, "--play", s.name, "--folder", folder, "--minutes", str(s.minutes)],
            stdout=subprocess.PIPE, text=True, cwd=ROOT, env=env | {"PYTEST_XDIST_WORKER": f"gw{number}"})
            for number, s in enumerate(scenarios)]
        found = {}
        for s, child in zip(scenarios, children, strict=True):
            answer = child.communicate()[0].strip().splitlines()
            found[s.name] = json.loads(answer[-1]) if child.returncode == 0 and answer else {"failed": True}
        return found


# ---- the table

def middle(runs, score):
    """Of all runs. What the bot never got is worse than any time."""
    values = [run.get(score, 0) for run in runs if not run.get("failed")]
    if not values or all(score not in run for run in runs):
        return "-"
    values = sorted(float("inf") if value is None else value for value in values)
    value = statistics.median_high(values)
    return "never" if value == float("inf") else f"{value:g}"


def table(results, before):
    head = ["scenario", "runs", *SCORES]
    rows = []
    for name, runs in results.items():
        row = [name, f"{sum(not run.get('failed') for run in runs)}/{len(runs)}"]
        for score in SCORES:
            now, old = middle(runs, score), middle(before.get(name, []), score) if before else "-"
            row.append(now if old in ("-", now) else f"{old} > {now}")
        rows.append(row)
    widths = [max(len(row[i]) for row in [head, *rows]) for i in range(len(head))]
    return "\n".join("  ".join(cell.ljust(width) for cell, width in zip(row, widths, strict=True)).rstrip()
                     for row in [head, *rows])


def main():
    parser = argparse.ArgumentParser(description=__doc__.partition("\n")[0])
    parser.add_argument("--eula", action="store_true", help="you agree to https://aka.ms/MinecraftEULA")
    parser.add_argument("--java", default="java")
    parser.add_argument("--server", type=Path, help="the server.jar")
    parser.add_argument("--world", type=Path, default=Path("scenarios-world"), help="the saved world")
    parser.add_argument("--edit", action="store_true", help="open the saved world to build in it")
    parser.add_argument("--only", help="names with commas between them")
    parser.add_argument("--repeat", type=int, default=1)
    parser.add_argument("--minutes", type=float, help="shorter or longer than usual")
    parser.add_argument("--save", type=Path)
    parser.add_argument("--compare", type=Path, help="what an earlier run has saved")
    parser.add_argument("--logs", type=Path, help="where to keep the logs of the bots")
    parser.add_argument("--play", help=argparse.SUPPRESS)
    parser.add_argument("--folder", type=Path, help=argparse.SUPPRESS)
    args = parser.parse_args()
    if args.minutes:
        SCENARIOS[:] = [Scenario(**vars(s) | {"minutes": args.minutes}) for s in SCENARIOS]
    if args.play:
        print(json.dumps(play(next(s for s in SCENARIOS if s.name == args.play), args.folder)))
        return
    if not args.eula or args.server is None:
        parser.error("it needs --server, and --eula when you agree")
    if not args.world.exists():
        make_world(args)
    if args.edit:
        edit(args)
        return
    chosen = set(args.only.split(",")) if args.only else {s.name for s in SCENARIOS}
    if unknown := chosen - {s.name for s in SCENARIOS}:
        parser.error(f"there is no {', '.join(sorted(unknown))}")
    groups = {}
    for s in SCENARIOS:
        if s.name in chosen:
            groups.setdefault(s.time, []).append(s)
    results = {s.name: [] for s in SCENARIOS if s.name in chosen}
    with tempfile.TemporaryDirectory(prefix="scenarios-") as work, ThreadPoolExecutor(len(groups)) as pool:
        for number in range(args.repeat):
            folders = [Path(work) / f"{number}-{start}" for start in groups]
            for folder, found in zip(folders, pool.map(run_group, groups.values(), [args] * len(groups), folders),
                                     strict=True):
                for name, run in found.items():
                    results[name].append(run)
                    print(f"{number + 1}: {name}: {json.dumps(run)}", flush=True)
                if args.logs:
                    args.logs.mkdir(parents=True, exist_ok=True)
                    for log in folder.glob("*.log"):
                        shutil.copy(log, args.logs / f"{number + 1}-{log.name}")
                shutil.rmtree(folder, ignore_errors=True)
            if args.save:
                args.save.write_text(json.dumps(results, indent=1) + "\n")
    print("\n" + table(results, json.loads(args.compare.read_text()) if args.compare else None))


if __name__ == "__main__":
    main()

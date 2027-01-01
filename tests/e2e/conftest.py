"""Tests against a real Minecraft server; README says how to run it.

What the bot does is checked on the server through RCON, not by what the bot believes.
"""

import atexit
import fcntl
import functools
import math
import os
import re
import shutil
import subprocess
import tempfile
import threading
import time

import pytest
from player import Player
from rcon import Rcon

HOST = "127.0.0.1"
PORT = int(os.environ.get("TWISTEDBOT_TEST_PORT", 25565))
RCON_PORT = int(os.environ.get("TWISTEDBOT_TEST_RCON_PORT", 25575))
RCON_PASSWORD = os.environ.get("TWISTEDBOT_TEST_RCON_PASSWORD", "test")
# Tests running at the same time (pytest -n 4) have players and a place of their own.
WORKER = int(os.environ.get("PYTEST_XDIST_WORKER", "gw0").removeprefix("gw"))
BOT, COMMANDER, STRANGER = (f"{name}_{WORKER}" for name in ("e2e_bot", "e2e_commander", "e2e_stranger"))
# Names of signs. The bot also sees those in the places next to its own.
BASE, TOUR = f"base{WORKER}", f"tour{WORKER}"
MIDDLE = 64 * WORKER  # x of the middle; the commands in the tests count from it with ~

ROOT = os.path.join(os.path.dirname(__file__), "..", "..")

ATTEMPTS = os.path.join(tempfile.gettempdir(), f"twistedbot_test_attempts_{WORKER}.jsonl")

FLOOR = -60  # y of the feet on the ground of a flat world


def wait_until(condition, timeout=20, what=None):
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        if result := condition():
            return result
        time.sleep(0.1)
    raise AssertionError(f"did not happen in {timeout} s: {what() if callable(what) else what or condition}")


class Server:
    def __init__(self):
        self.rcon = Rcon(HOST, RCON_PORT, RCON_PASSWORD)

    def __call__(self, *commands):
        for command in commands:
            answer = self.rcon(f"execute positioned {MIDDLE}.0 0.0 0.0 run {command}")
            if re.search(r"<--\[HERE\]|^Unknown|^Incorrect|^No entity|^That position|^Could not", answer):
                raise AssertionError(f"{command}: {answer}")
        return answer

    def players(self):
        return self("list").partition(": ")[2].split(", ")

    def data(self, name, path):
        answer = self.rcon(f"data get entity {name} {path}")
        return answer.partition("entity data: ")[2]

    def position(self, name=BOT):
        """The x counts from the middle, as in the commands."""
        x, y, z = (float(n) for n in re.findall(r"(-?[\d.E-]+)d", self.data(name, "Pos")))
        return x - MIDDLE, y, z

    def distance(self, x, z, name=BOT):
        position = self.position(name)
        return math.hypot(position[0] - x, position[2] - z)

    def cell(self, name=BOT):
        position = self.position(name)
        return tuple(int(c // 1) for c in position)

    def health(self, name=BOT):
        return float(self.data(name, "Health").rstrip("f"))

    def clear(self):
        """An empty flat place around the middle of the world."""
        self(f"fill ~-20 {FLOOR} -20 ~20 {FLOOR + 14} 20 air strict",
             f"fill ~-20 {FLOOR - 1} -20 ~20 {FLOOR - 1} 20 grass_block strict",
             f"fill ~-20 {FLOOR - 2} -20 ~20 {FLOOR - 3} 20 dirt strict")
        self.rcon(f"execute positioned {MIDDLE} {FLOOR} 0 run kill @e[type=!player,distance=..32]")

    def sign(self, x, y, z, *lines, block="oak_sign", before=""):
        lines = [*lines, "", "", ""][:4]
        text = ",".join(f'"{line}"' for line in lines)
        self(f"{before}setblock ~{x} {y} {z} {block}{{front_text:{{messages:[{text}]}}}}")
        time.sleep(0.2)  # until the players get it


@functools.cache
def program():
    """The bot to test, with its options. When nothing else is said, it is built from the code here."""
    if given := os.environ.get("TWISTEDBOT_TEST_PROGRAM"):
        return given.split()
    folder = tempfile.mkdtemp(prefix="twistedbot_test_")
    atexit.register(shutil.rmtree, folder)
    subprocess.run(["go", "build", "-o", folder, "./cmd/twistedbot"], check=True, cwd=ROOT)
    return [os.path.join(folder, "twistedbot")]


class Process:
    """The bot, started the way a user does it."""

    def __init__(self, program, *args):
        self.lines = []
        self.process = subprocess.Popen(
            [*program, *args], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
            text=True, bufsize=1, cwd=ROOT)
        threading.Thread(target=lambda: self.lines.extend(iter(self.process.stdout.readline, "")), daemon=True).start()

    def write(self, line):
        self.process.stdin.write(line + "\n")
        self.process.stdin.flush()

    @property
    def log(self):
        return "".join(list(self.lines))

    def count(self, text):
        return self.log.count(text)

    def wait_for(self, text, timeout=20):
        wait_until(lambda: text in self.log, timeout, f"{text!r} in the log:\n{self.log[-3000:]}")

    def stop(self):
        if self.process.poll() is None:
            self.process.terminate()
        try:
            self.process.wait(10)
        except subprocess.TimeoutExpired:
            self.process.kill()
            raise


class Bot(Process):
    def __init__(self, *args, port=PORT, name=BOT, options=("--idle",)):
        """Idle, otherwise it cuts the trees of the tests as soon as it has no order."""
        self.name = name
        self.teleports = 0  # how many times the server is expected to say where the bot is
        super().__init__(program(), "--serverport", str(port), "--botname", name, "--commandername", COMMANDER,
                         "--attempts", ATTEMPTS, *([] if "--memory" in options else ["--forgets"]), *options, *args)


@pytest.fixture(autouse=True)
def turn(request):
    """A test marked with `alone` changes the whole server, so it waits for the others on that server and they
    wait for it."""
    with open(os.path.join(tempfile.gettempdir(), f"twistedbot_test_turn_{PORT}.lock"), "w") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX if request.node.get_closest_marker("alone") else fcntl.LOCK_SH)
        yield


@pytest.fixture(scope="session")
def server():
    server = Server()
    server("whitelist off", "time set noon")
    for rule in ("advance_time", "advance_weather", "spawn_mobs"):
        server(f"gamerule {rule} false")
    server("forceload add ~-20 -20 ~20 20")
    yield server
    server.rcon.close()


@pytest.fixture
def arena(server):
    """Empty also afterwards: the bots of the next places would see the trees and cut them."""
    server.clear()
    yield server
    server.clear()


@pytest.fixture
def commander(server):
    player = Player(HOST, PORT, COMMANDER)
    wait_until(lambda: server.health(COMMANDER) > 0, what="the commander is alive")
    server(f"gamemode creative {COMMANDER}", f"tp {COMMANDER} ~0.5 {FLOOR} -8.5 0 0")
    yield player
    player.close()
    wait_until(lambda: COMMANDER not in server.players(), what="the commander left")


def join(server, x=0, y=FLOOR, z=0, **kwargs):
    bot = Bot(**kwargs)
    try:
        wait_until(lambda: BOT in server.players(), what=f"the bot joined:\n{bot.log}")
        # An answer to the first position that comes before the first tick of the server makes it send another one.
        time.sleep(0.5)
        if bot.count("I am dead"):  # since the test before; it comes back to life at another moment
            wait_until(lambda: bot.count("] dimension ") > 1, what="the bot came back to life")
            time.sleep(0.5)
        bot.teleports = bot.count("received location")
        server(f"gamemode survival {BOT}", f"clear {BOT}", f"tp {BOT} ~{x + 0.5} {y} {z + 0.5}",
               f"effect give {BOT} instant_health")
        bot.teleports += 1
        wait_until(lambda: bot.count("received location") == bot.teleports, what="the bot was moved to the start")
        time.sleep(0.5)
    except BaseException:
        print(bot.log)
        bot.stop()
        raise
    return bot


@pytest.fixture
def hill(arena, commander):
    """Stone under two blocks of earth. The bot starts on it, with a wooden pickaxe."""
    y = FLOOR
    arena(f"fill ~-9 {y} -9 ~9 {y + 9} 9 stone", f"fill ~-9 {y + 10} -9 ~9 {y + 11} 9 dirt",
          f"fill ~-9 {y + 12} -9 ~9 {y + 12} 9 grass_block",
          f"fill ~-9 {y + 13} -9 ~9 {y + 17} 9 air")  # a hut from the test before; clear does not get so high
    return y + 13


@pytest.fixture
def bot(arena, commander, request):
    """The bot in the middle, after the commander, so that it knows about them."""
    if "hill" in request.fixturenames:  # before the bot comes, or it would remember air where the stone is
        bot = join(arena, y=request.getfixturevalue("hill"))
        arena(f"give {BOT} wooden_pickaxe")
    else:
        bot = join(arena)
    yield bot
    print(bot.log)  # shown when the test fails
    bot.stop()
    wait_until(lambda: BOT not in arena.players(), what="the bot left")
    assert "goroutine " not in bot.log, bot.log
    # The server moves a player back when it does not agree with the physics.
    assert bot.count("received location") == bot.teleports, "the server corrected the position:\n" + bot.log

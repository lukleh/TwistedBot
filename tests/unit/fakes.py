"""A connection that only remembers what the bot sends, and short ways to tell the world something."""

from builder import fill

from twistedbot import gamedata
from twistedbot.components import ItemStack
from twistedbot.gamedata import ITEM_IDS
from twistedbot.utils import Vector


class Recorder:
    def __init__(self):
        self.sent = []
        self.chat = []
        self.registries = {}
        self.tags = {}
        self.uuid = "mine"

    def send(self, name, body=b""):
        self.sent.append((name, body))

    def send_chat(self, message):
        self.chat.append(message)

    def send_command(self, command):
        self.chat.append("/" + command)


def came(world, name, **fields):
    world.updates.packet(name, fields)


def said(world):
    for _ in range(3000):
        world.chat.tick()
    return world.protocol.chat


def sign(world, x, *lines):
    world.sign_waypoints.update_sign(Vector(x, 0, 0), [*lines, "", "", ""][:4])


def stack(name, count=1):
    return ItemStack(ITEM_IDS[name], count)


def swaps(world):
    return [body for name, body in world.protocol.sent if name == "container_click"]


# as in the tag of the official server
LOGS = [name for name in ITEM_IDS if name.endswith(("_log", "_wood", "_stem", "_hyphae")) and name != "mushroom_stem"]
LEAVES = {"distance": "1", "persistent": "false"}


def tags():
    def ids(names, kind):
        numbers = {b["name"]: i for i, b in enumerate(gamedata.BLOCKS)} if kind == "block" else ITEM_IDS
        return frozenset(numbers[n] for n in names)
    return {
        "minecraft:block": {"minecraft:logs": ids(LOGS, "block"), "minecraft:mineable/axe": ids(LOGS, "block"),
                            "minecraft:mineable/pickaxe": ids(["stone", "iron_ore", "obsidian"], "block"),
                            "minecraft:incorrect_for_wooden_tool": ids(["iron_ore", "obsidian"], "block")},
        "minecraft:item": {"minecraft:logs": ids(LOGS, "item")},
    }


def tree(grid, x, z, height=5, kind="oak"):
    fill(grid, (x - 1, height - 1, z - 1), (x + 1, height + 1, z + 1), f"{kind}_leaves", **LEAVES)
    fill(grid, (x, 1, z), (x, height, z), f"{kind}_log", axis="y")

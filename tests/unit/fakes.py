"""A connection that only remembers what the bot sends, and short ways to tell the world something."""

from twistedbot.components import ItemStack
from twistedbot.gamedata import ITEM_IDS
from twistedbot.utils import Vector


class Recorder:
    def __init__(self):
        self.sent = []
        self.chat = []
        self.registries = {}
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

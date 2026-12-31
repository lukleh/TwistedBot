import asyncio
import time

from . import config, logbot
from .botentity import BotEntity
from .chat import Chat
from .dayclock import DayClock
from .entities import Entities
from .eventregister import EventRegister
from .grid import Grid
from .inventory import Inventory
from .signwaypoints import SignWayPoints
from .status import GAME_MODES
from .updates import Updates

log = logbot.getlogger("WORLD")


class Dimension:
    def __init__(self, name):
        self.name = name
        self.min_y = 0
        self.way_back = set()  # what the bot needs to come up from where it has dug, also after it was not connected
        self.forget()

    def forget(self):
        """Drop what the server sends again. The waypoints stay, players expect the bot to know them."""
        self.entities = Entities()
        self.grid = Grid()
        if hasattr(self, "sign_waypoints"):
            self.sign_waypoints.grid = self.grid
        else:
            self.sign_waypoints = SignWayPoints(self.grid)


class World:
    def __init__(self, commander_name, bot_name, attempts=None):
        self.eventregister = EventRegister(self)
        self.commander = Commander(self, commander_name)
        self.chat = Chat(self)
        self.dimensions = {}
        self.dimension = self.get_dimension("overworld")
        self.inventory = Inventory(self)
        self.players = {}  # uuid -> name
        self.game_modes = {}  # uuid -> number of the game mode
        self.bot = BotEntity(self, bot_name, attempts)
        self.game_ticks = 0
        self.game_time = None  # ticks since the world began, by the last message of the server
        self.day_clock = DayClock()
        self.logged_in = False
        self.protocol = None  # the connection
        self.updates = Updates(self)
        self.eventregister.setup()  # plugins can use what is above

    def is_in_tag(self, registry, number, tag):
        """Whether the server counts the block, item... among those with the tag, for example logs."""
        return number in self.protocol.tags.get(f"minecraft:{registry}", {}).get(f"minecraft:{tag}", ())

    @property
    def day_time(self):
        """Ticks since the first morning, a day has 24000. None when the server has not said it."""
        return self.day_clock.ticks

    @property
    def grid(self):
        return self.dimension.grid

    @property
    def entities(self):
        return self.dimension.entities

    @property
    def sign_waypoints(self):
        return self.dimension.sign_waypoints

    def tick(self):
        if self.logged_in:
            self.bot.tick()
            self.chat.tick()
            self.entities.thrown.on_tick()
            self.game_ticks += 1

    async def run(self):
        next_tick_time = time.monotonic()
        while True:
            # Late ticks are caught up with, but after a longer pause the server would not accept so many at once.
            now = time.monotonic()
            next_tick_time = max(next_tick_time + config.TIME_STEP, now - 5 * config.TIME_STEP)
            await asyncio.sleep(max(0, next_tick_time - now))
            self.tick()

    def get_dimension(self, name):
        if name not in self.dimensions:
            self.dimensions[name] = Dimension(name)
        return self.dimensions[name]

    def dimension_change(self, name, min_y):
        """The bot has joined, died or gone through a portal. The server sends the surroundings again."""
        self.dimension.forget()
        self.dimension = self.get_dimension(name)
        self.dimension.forget()
        self.dimension.min_y = min_y
        self.bot.on_new_surroundings()
        log.msg(f"dimension {name}")

    def on_connection_lost(self):
        self.logged_in = False
        self.protocol = None
        self.players.clear()
        self.game_modes.clear()
        self.chat.clear()
        self.dimension.forget()
        self.inventory.clear()
        self.bot.on_new_surroundings()


class Commander:
    def __init__(self, world, name):
        self.world = world
        self.name = name

    def is_name(self, name):
        return name.lower() == self.name.lower()

    @property
    def entity(self):
        """The commander, None when not near the bot."""
        return self.world.entities.find_player(self.name)

    @property
    def game_mode(self):
        """None when the server has not said it."""
        uuid = next((uuid for uuid, name in self.world.players.items() if self.is_name(name)), None)
        number = self.world.game_modes.get(uuid)
        return None if number is None else GAME_MODES[number]

    @property
    def in_game(self):
        return self.entity is not None

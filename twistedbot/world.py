import time

from . import config, logbot, utils
from .botentity import BotEntity
from .chat import Chat
from .entities import Entities
from .eventregister import EventRegister
from .grid import Grid
from .inventory import Inventory
from .signwaypoints import SignWayPoints

log = logbot.getlogger("WORLD")


class Dimension:
    def __init__(self, name):
        self.name = name
        self.min_y = 0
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
    def __init__(self, host=None, port=None, commander_name=None, bot_name=None):
        self.server_host = host
        self.server_port = port
        self.eventregister = EventRegister(self)
        self.commander = Commander(self, commander_name)
        self.chat = Chat(self)
        self.dimensions = {}
        self.dimension = self.get_dimension("overworld")
        self.inventory = Inventory(self)
        self.players = {}  # uuid -> name
        self.bot = BotEntity(self, bot_name)
        self.game_ticks = 0
        self.logged_in = False
        self.protocol = None
        self.factory = None
        self.eventregister.setup()  # plugins can use what is above
        self.next_tick_time = time.monotonic()
        utils.do_later(config.TIME_STEP, self.tick)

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
            self.game_ticks += 1
        # Late ticks are caught up with, but after a longer pause the server would not accept so many at once.
        now = time.monotonic()
        self.next_tick_time = max(self.next_tick_time + config.TIME_STEP, now - 5 * config.TIME_STEP)
        utils.do_later(max(0, self.next_tick_time - now), self.tick)

    def on_shutdown(self):
        log.msg("Shutdown")
        self.factory.log_connection_lost = False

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
    def in_game(self):
        return self.entity is not None

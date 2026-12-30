"""How the bot is: its health, hunger, effects and so on, as the server says."""

from . import gamedata

GAME_MODES = ("survival", "creative", "adventure", "spectator")
FULL_AIR = 300


class Status:
    """None means that the server has not said it yet."""

    def __init__(self):
        self.health = None  # 20 is full, one heart has two
        self.food = None  # 20 is full
        self.saturation = None
        self.level = None
        self.level_progress = None  # from 0 to 1
        self.game_mode = None
        self.effects = {}  # name -> strength from 0, for example {"haste": 1} for haste II
        self.overlay = None  # the last text over the hotbar, such as why the bot cannot sleep
        self.data = {}  # fields of the entity, see gamedata.ENTITY_FIELDS

    @property
    def air(self):
        """Ticks until the bot starts to drown."""
        return self.data.get("air_supply", FULL_AIR)

    def set_game_mode(self, number):
        self.game_mode = GAME_MODES[number]

    def respawned(self, keep_data):
        """The server sends the effects again."""
        self.effects = {}
        if not keep_data:
            self.data = {}

    def add_effect(self, effect, strength):
        self.effects[gamedata.EFFECTS[effect]] = strength

    def remove_effect(self, effect):
        self.effects.pop(gamedata.EFFECTS[effect], None)

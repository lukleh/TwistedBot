from twistedbot import gamedata
from twistedbot.mining import SOURCES
from twistedbot.plugins.base import PluginChatBase
from twistedbot.utils import Vector

SKILLS = {"use": ("use block", {}), "break": ("break", {}), "open": ("open", {"is_open": True}),
          "close": ("open", {"is_open": False})}
MAX_COORDINATE = 30_000_000
MAX_COUNT = 2304


class Debug(PluginChatBase):
    @property
    def command_verb(self):
        return "debug"

    @property
    def help(self):
        return ("'debug inventoryselect item' takes the item in hand, such as 'debug inventoryselect iron pickaxe', "
                "'debug get 5 cobblestone', 'debug place item x y z', 'debug use x y z', also break, open and close")

    def command(self, verb, args):
        if not args:
            self.send_chat_message("debug what?")
            return
        subject, *args = args
        if subject == "inventoryselect":
            if not args:
                self.send_chat_message("specify item")
            elif item_name := self.item(args):
                self.world.bot.jobs.order("hold item", item_name=item_name)
        elif subject == "get":
            if len(args) < 2 or not (args[0].isascii() and args[0].isdigit() and 0 < int(args[0]) <= MAX_COUNT):
                self.send_chat_message("get how many of what?")
            elif item_name := self.item(args[1:]):
                if item_name in SOURCES or item_name.endswith("_log"):
                    self.world.bot.jobs.order("get", what=item_name, count=int(args[0]))
                else:
                    self.send_chat_message(f"I do not know where {item_name} comes from")
        elif subject != "place" and subject not in SKILLS:
            self.send_chat_message("unknown subject")
        elif (coords := coordinates(args[-3:])) is None:
            self.send_chat_message("where? Three whole numbers, for example 10 64 -3")
        elif subject in SKILLS:
            name, more = SKILLS[subject]
            self.world.bot.jobs.order(name, coords=coords, **more)
        elif not args[:-3]:
            self.send_chat_message("place what?")
        elif item_name := self.item(args[:-3]):
            self.world.bot.jobs.order("place", item_name=item_name, coords=coords)

    def item(self, words):
        name = "_".join(words).removeprefix("minecraft:")
        if name in gamedata.ITEM_IDS:
            return name
        self.send_chat_message(f"unknown item {name}")
        return None


def coordinates(words):
    try:
        numbers = [int(word) for word in words]
    except ValueError:
        return None
    return Vector(*numbers) if len(numbers) == 3 and max(map(abs, numbers)) <= MAX_COORDINATE else None


plugin = Debug

from twistedbot import gamedata
from twistedbot.collecting import SPECIAL
from twistedbot.plugins.base import PluginChatBase
from twistedbot.utils import Vector

SKILLS = {"use": ("use block", {}), "break": ("break", {}), "open": ("open", {"is_open": True}),
          "close": ("open", {"is_open": False})}
WINDOWS = {"put", "take", "smelt"}
MAX_COORDINATE = 30_000_000
MAX_COUNT = 2304  # as much as the bot can carry


class Debug(PluginChatBase):
    @property
    def command_verb(self):
        return "debug"

    @property
    def help(self):
        return ("'debug inventoryselect item' takes the item in hand, such as 'debug inventoryselect iron pickaxe', "
                "'debug get 5 beef' or 'debug get 5 cobblestone', 'debug place item x y z', 'debug use x y z', "
                "also break, open and close, "
                "'debug put 5 item x y z', also take, 'debug smelt 5 item with fuel x y z', "
                "'debug craft 5 item' or 'debug craft 5 item at x y z' with a crafting table, "
                "'debug explore' goes where it has not been, "
                "'debug shelter' builds a hut for the night around the bot")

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
        elif subject == "shelter":
            self.world.bot.jobs.order("take shelter")
        elif subject == "get":
            if len(args) < 2 or not is_count(args[0]):
                self.send_chat_message("get how many of what?")
            elif item_name := args[1] if args[1:] == ["meat"] else self.item(args[1:]):
                if item_name in SPECIAL or item_name.endswith("_log"):
                    self.world.bot.jobs.order("get", what=item_name, count=int(args[0]))
                else:
                    self.send_chat_message(f"I do not know where {item_name} comes from")
        elif subject == "explore":
            self.world.bot.jobs.order("explore")
        elif subject == "craft":
            self.craft(args)
        elif subject != "place" and subject not in SKILLS and subject not in WINDOWS:
            self.send_chat_message("unknown subject")
        elif (coords := coordinates(args[-3:])) is None:
            self.send_chat_message("where? Three whole numbers, for example 10 64 -3")
        elif subject in SKILLS:
            name, more = SKILLS[subject]
            self.world.bot.jobs.order(name, coords=coords, **more)
        elif subject in WINDOWS:
            self.window(subject, args[:-3], coords)
        elif not args[:-3]:
            self.send_chat_message("place what?")
        elif item_name := self.item(args[:-3]):
            self.world.bot.jobs.order("place", item_name=item_name, coords=coords)

    def craft(self, args):
        coords = None
        if "at" in args:
            args, place = args[:args.index("at")], args[args.index("at") + 1:]
            if (coords := coordinates(place)) is None:
                self.send_chat_message("where? Three whole numbers, for example 10 64 -3")
                return
        count, *words = args or [""]
        if not (is_count(count) and words):
            self.send_chat_message("craft how many of what?")
        elif item_name := self.item(words):
            self.world.bot.jobs.order("craft", item_name=item_name, count=int(count), coords=coords)

    def window(self, subject, args, coords):
        count, *words = args or [""]
        fuel = {}
        if subject == "smelt" and "with" in words:
            at = words.index("with")
            words, fuel_name = words[:at], self.item(words[at + 1:])
            if fuel_name is None:
                return
            fuel = {"fuel": fuel_name}
        if not (is_count(count) and words) or subject == "smelt" and not fuel:
            self.send_chat_message(f"{subject} how many of what?")
        elif item_name := self.item(words):
            self.world.bot.jobs.order(subject, item_name=item_name, count=int(count), coords=coords, **fuel)

    def item(self, words):
        name = "_".join(words).removeprefix("minecraft:")
        if name in gamedata.ITEM_IDS:
            return name
        self.send_chat_message(f"unknown item {name}")
        return None


def is_count(word):
    return word.isdecimal() and 0 < int(word) <= MAX_COUNT


def coordinates(words):
    try:
        numbers = [int(word) for word in words]
    except ValueError:
        return None
    return Vector(*numbers) if len(numbers) == 3 and max(map(abs, numbers)) <= MAX_COORDINATE else None


plugin = Debug

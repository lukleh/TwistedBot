from twistedbot import gamedata
from twistedbot.collecting import SPECIAL
from twistedbot.plugins.base import PluginChatBase

MAX_COUNT = 640


class Bring(PluginChatBase):
    @property
    def command_verb(self):
        return "bring"

    @property
    def help(self):
        return ("bring you logs from trees, what is in the ground, or what animals drop, for example 'bring 10 logs', "
                "'bring 5 birch logs', 'bring 20 cobblestone', 'bring 5 beef' or 'bring 5 meat'")

    def command(self, verb, args):
        if len(args) < 2 or not (args[0].isascii() and args[0].isdigit() and 0 < int(args[0]) <= MAX_COUNT):
            self.send_chat_message(f"bring how many of what? From 1 to {MAX_COUNT}, for example 'bring 10 logs'")
            return
        what = "_".join(args[1:]).removeprefix("minecraft:").removesuffix("s")
        if what == "log":
            what = "logs"
        elif what not in SPECIAL and (not what.endswith("_log") or what not in gamedata.ITEM_IDS):
            self.send_chat_message("I can only bring logs so far, what is in the ground, like cobblestone, "
                                   "and what animals drop, like beef")
            return
        self.world.bot.jobs.order("bring", what=what, count=int(args[0]))


plugin = Bring

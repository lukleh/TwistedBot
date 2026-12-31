from twistedbot.jobs import LIVE_ALONE
from twistedbot.plugins.base import PluginChatBase


class Live(PluginChatBase):
    @property
    def command_verb(self):
        return "live"

    @property
    def help(self):
        return "bot lives on its own: gets wood, tools, food and a bed, and is safe at night"

    def command(self, verb, args):
        self.world.bot.jobs.order(LIVE_ALONE)


plugin = Live

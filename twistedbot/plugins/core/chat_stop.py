from twistedbot.plugins.base import PluginChatBase


class Stop(PluginChatBase):
    @property
    def command_verb(self):
        return "stop"

    @property
    def help(self):
        return "cancel current activity"

    def command(self, verb, args):
        self.world.bot.behavior_tree.stop()


plugin = Stop

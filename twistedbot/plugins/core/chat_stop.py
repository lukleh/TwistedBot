from twistedbot.plugins.base import PluginChatBase


class Stop(PluginChatBase):
    @property
    def command_verb(self):
        return "stop"

    @property
    def help(self):
        return "cancel current activity and wait for the next order"

    def command(self, verb, args):
        self.world.bot.jobs.stop()


plugin = Stop

from twistedbot.plugins.base import PluginChatBase


class Follow(PluginChatBase):
    @property
    def command_verb(self):
        return "follow"

    @property
    def help(self):
        return "bot starts following you"

    def command(self, verb, args):
        self.world.bot.jobs.order("follow")


plugin = Follow

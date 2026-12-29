from twistedbot.plugins.base import PluginEventHandlerBase


class GeneralEvents(PluginEventHandlerBase):
    def on_death(self):
        self.world.bot.on_death()


plugin = GeneralEvents

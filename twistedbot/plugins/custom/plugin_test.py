from twistedbot import logbot
from twistedbot.plugins.base import PluginEventHandlerBase

log = logbot.getlogger("TEST PLUGIN")


class PTest(PluginEventHandlerBase):
    """An example. Put your own plugins next to it."""

    def on_death(self, event):
        log.msg("the bot has died")


plugin = PTest

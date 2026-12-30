from twistedbot.plugins.base import PluginChatBase


class Look(PluginChatBase):
    @property
    def command_verb(self):
        return "look"

    @property
    def help(self):
        return "'look at me' bot keep looking at you"

    def command(self, verb, args):
        if args == ["at", "me"]:
            self.world.bot.jobs.order("look at player")
        else:
            self.send_chat_message("look at what?")


plugin = Look

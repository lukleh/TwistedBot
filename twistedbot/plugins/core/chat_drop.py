from twistedbot.plugins.base import PluginChatBase


class Drop(PluginChatBase):
    @property
    def command_verb(self):
        return "drop"

    @property
    def help(self):
        return "'drop inventory' drops all items from inventory"

    def command(self, verb, args):
        if args:
            what = args[0]
            if what == "inventory":
                self.world.bot.jobs.order("drop inventory")
            else:
                self.send_chat_message("unknown subject")
        else:
            self.send_chat_message("drop what?")


plugin = Drop

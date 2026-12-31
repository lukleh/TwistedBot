from twistedbot.plugins.base import PluginChatBase


class Go(PluginChatBase):
    @property
    def command_verb(self):
        return "go"

    @property
    def help(self):
        return ("go to specific sign, can be group name and order separated with space, or to a place that you told me "
                "to remember")

    def command(self, verb, args):
        name = " ".join(args)
        if self.world.bot.places.find(self.world, name) is not None:
            self.world.bot.jobs.order("go to place", name=name)
        elif args:
            self.world.bot.jobs.order("go to sign", sign_name=" ".join(args))
        else:
            self.send_chat_message("go where?")


plugin = Go

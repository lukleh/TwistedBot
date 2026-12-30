from twistedbot.plugins.base import PluginChatBase


class Go(PluginChatBase):
    @property
    def command_verb(self):
        return "go"

    @property
    def help(self):
        return "go to specific sign, can be group name and order separated with space"

    def command(self, verb, args):
        if args:
            self.world.bot.jobs.order("go to sign", sign_name=" ".join(args))
        else:
            self.send_chat_message("go where?")


plugin = Go

from twistedbot.plugins.base import PluginChatBase


class Remember(PluginChatBase):
    @property
    def command_verb(self):
        return "remember"

    @property
    def help(self):
        return "remember where I am by a name, for example 'remember home', and 'go home' brings me there again"

    def command(self, verb, args):
        name, bot = " ".join(args), self.world.bot
        cell = self.world.grid.standing_on(bot.bot_object.aabb)
        if not name:
            self.send_chat_message("remember it as what?")
        elif cell is None:
            self.send_chat_message("not in the air")
        else:
            bot.places.remember(self.world, name, cell)
            self.send_chat_message(f"this is {name} now")


plugin = Remember

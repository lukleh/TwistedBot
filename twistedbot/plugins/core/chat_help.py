from twistedbot.plugins.base import PluginChatBase


class Help(PluginChatBase):
    @property
    def command_verb(self):
        return "help"

    @property
    def help(self):
        return "without argument shows available commands or help for a specific command"

    def command(self, verb, args):
        if not args:
            msg = [f"{self.command_verb} [COMMAND]"]
            msg.append(" ".join(self.world.eventregister.chat_commands.keys()))
            self.send_chat_message(msg)
        else:
            cmd = args[0]
            if cmd in self.world.eventregister.chat_commands:
                self.send_chat_message(self.world.eventregister.chat_commands[cmd].help)
            else:
                self.send_chat_message(f"unknown command {cmd}")


plugin = Help

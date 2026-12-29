from twistedbot import gamedata
from twistedbot.behavior_tree import InventorySelectActive
from twistedbot.plugins.base import PluginChatBase


class Debug(PluginChatBase):
    @property
    def command_verb(self):
        return "debug"

    @property
    def help(self):
        return "'debug inventoryselect item' takes the item in hand, for example 'debug inventoryselect iron pickaxe'"

    def command(self, verb, args):
        if not args:
            self.send_chat_message("debug what?")
        elif args[0] != "inventoryselect":
            self.send_chat_message("unknown subject")
        elif not args[1:]:
            self.send_chat_message("specify item")
        else:
            item_name = "_".join(args[1:]).removeprefix("minecraft:")
            if item_name in gamedata.ITEM_IDS:
                self.world.bot.behavior_tree.new_command(InventorySelectActive, item_name=item_name)
            else:
                self.send_chat_message(f"unknown item {item_name}")


plugin = Debug

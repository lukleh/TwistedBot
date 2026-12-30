from twistedbot.behavior_tree import ShowPlayerCursor
from twistedbot.plugins.base import PluginChatBase


def join_to_lines(parts, size):
    """As few lines as possible, because the chat is slow."""
    lines = []
    for part in parts:
        if lines and len(lines[-1]) + len(", ") + len(part) <= size:
            lines[-1] += ", " + part
        else:
            lines.append(part)
    return lines


class Show(PluginChatBase):
    @property
    def command_verb(self):
        return "show"

    @property
    def help(self):
        return ["show [sign, inventory, cursor]",
                "sign - show waypoint, group or waypoints in group",
                "inventory - prints bot inventory",
                "cursor - prints block you are pointing at with your cursor"]

    def command(self, verb, args):
        if args:
            what = args[0]
            if what == "sign":
                sign_name = " ".join(args[1:])
                if not sign_name:
                    self.send_chat_message("show which sign?")
                    return
                sign = self.world.sign_waypoints.find(sign_name)
                if sign is not None:
                    self.send_chat_message(str(sign))
                    return
                if not self.world.sign_waypoints.has_group(sign_name):
                    self.send_chat_message(f"no group named {sign_name}")
                    return
                for sign in self.world.sign_waypoints.group(sign_name):
                    self.send_chat_message(str(sign))
            elif what == "inventory":
                content = [f"slot {slot_id} {item}" for slot_id, item in self.world.inventory.occupied_slots()]
                self.send_chat_message(join_to_lines(content, self.world.chat.line_size) or "inventory is empty")
            elif what == "cursor":
                self.world.bot.behavior_tree.new_command(ShowPlayerCursor)
            else:
                self.send_chat_message("I can show sign, inventory and cursor")
        else:
            self.send_chat_message("show what?")


plugin = Show

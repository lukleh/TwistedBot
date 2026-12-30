from twistedbot.entities import EntityPlayer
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


NEARBY = 16  # blocks
MOST = 20  # entities, more would fill the chat for a long time


def describe_status(world):
    """What the bot knows about itself, in parts."""
    if world.bot.jobs.job is not None:
        yield world.bot.jobs.job.title
    status = world.bot.status
    if status.health is None:
        yield "I do not know yet"
        return
    yield f"{status.game_mode}, health {status.health:g}, food {status.food}, air {status.air}, level {status.level}"
    for name, strength in status.effects.items():
        yield f"{name} {strength + 1}"
    if world.day_time is not None:
        yield f"day {world.day_time // 24000}, time {world.day_time % 24000}"


def describe_entity(entity):
    text = f"player {entity.username}" if isinstance(entity, EntityPlayer) else entity.name
    if item := entity.data.get("item"):
        text += f" {item}"
    if "health" in entity.data:
        text += f" health {entity.data['health']:g}"
    if entity.data.get("baby"):
        text += " baby"
    if held := entity.equipment.get("mainhand"):
        text += f" holding {held}"
    return f"{text} at {entity.position.grid_shift()}"


class Show(PluginChatBase):
    @property
    def command_verb(self):
        return "show"

    @property
    def help(self):
        return ["show [sign, inventory, status, nearby, cursor]",
                "sign - show waypoint, group or waypoints in group",
                "inventory - prints bot inventory",
                "status - what the bot does, health, food, effects and time",
                "nearby - what is around the bot",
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
            elif what == "status":
                self.send_chat_message(join_to_lines(describe_status(self.world), self.world.chat.line_size))
            elif what == "nearby":
                entities = self.world.entities.near(self.world.bot.bot_object.position, NEARBY)
                content = [describe_entity(entity) for entity in entities[:MOST]]
                if len(entities) > MOST:
                    content.append(f"and {len(entities) - MOST} more")
                self.send_chat_message(join_to_lines(content, self.world.chat.line_size) or "there is nothing")
            elif what == "cursor":
                self.world.bot.jobs.order("show cursor")
            else:
                self.send_chat_message("I can show sign, inventory, status, nearby and cursor")
        else:
            self.send_chat_message("show what?")


plugin = Show

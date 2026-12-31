"""What the server says changes the world."""

import math

from . import entity_data, gamedata, logbot, packets, utils
from .components import ItemStack
from .dayclock import DayClock
from .entities import PLAYER, Entity, EntityPlayer
from .physics import ATTRIBUTE_RANGES
from .status import Status

log = logbot.getlogger("UPDATES")

DAY_CLOCK = "minecraft:overworld"
SPRINTING = "minecraft:sprinting"
CHAT_TYPES = {"minecraft:chat", "minecraft:msg_command_incoming"}


class Updates:
    """The receiver of what comes through the connection.

    The world changes first and then the plugins hear about it. An error in a plugin is its own problem. An error here
    means that the world is not what the bot thinks, so it is left to the connection.
    """

    def __init__(self, world):
        self.world = world

    def connected(self, connection):
        self.world.protocol = connection
        self.world.eventregister.fire("on_connection_made")

    def disconnected(self):
        self.world.on_connection_lost()
        self.world.eventregister.fire("on_connection_lost")

    def game_left(self):
        self.world.logged_in = False

    def packet(self, name, fields):
        handler = getattr(self, f"on_{name}", None)
        if handler is not None:
            handler(**fields)
        self.world.eventregister.fire(f"on_{name}", **fields)

    # ---- the bot

    def on_login(self, eid, dimension_type, dimension, game_mode):
        log.msg(f"logged in, eid {eid}, game mode {game_mode}")
        self.world.bot.eid = eid
        self.world.bot.status = Status()
        self.world.bot.status.set_game_mode(game_mode)
        self.world.logged_in = True
        self.world.players.clear()
        self.world.inventory.clear()
        self.world.day_clock = DayClock()
        self.new_dimension(dimension_type, dimension)

    def on_respawn(self, dimension_type, dimension, game_mode, keep_attributes, keep_data):
        self.world.inventory.close_window()
        self.world.inventory.unanswered = 0  # the server ignores the clicks of the dead
        old = self.world.bot.bot_object
        self.new_dimension(dimension_type, dimension)
        if keep_data:  # the next position of the bot can be relative to it
            b_obj = self.world.bot.bot_object
            b_obj.velocities, b_obj.yaw, b_obj.pitch = old.velocities, old.yaw, old.pitch
        self.world.bot.status.set_game_mode(game_mode)
        self.world.bot.status.respawned(keep_data)
        if keep_attributes:  # the server does not send them again
            for name, value in old.attributes.items():
                self.world.bot.bot_object.set_attribute(name, value)
        self.world.inventory.send_active_slot()  # after a death the server does not say which one it is

    def new_dimension(self, dimension_type, dimension):
        _, data = self.world.protocol.registries["minecraft:dimension_type"][dimension_type]
        self.world.dimension_change(dimension.removeprefix("minecraft:"), data["min_y"])

    def on_player_position(self, teleport_id, position, velocity, yaw, pitch, relative):
        b_obj = self.world.bot.bot_object
        position, velocity, yaw, pitch = place_after(
            (position, velocity, yaw, pitch), relative, (b_obj.position, b_obj.velocities, b_obj.yaw, b_obj.pitch))
        log.msg(f"received location {position}")
        self.world.bot.new_location(position, velocity, yaw, pitch)
        self.world.protocol.send("accept_teleportation",
                                 packets.accept_teleportation(teleport_id, position, yaw, pitch))

    def on_player_rotation(self, yaw, relative_yaw, pitch, relative_pitch):
        b_obj = self.world.bot.bot_object
        b_obj.yaw = yaw + (b_obj.yaw if relative_yaw else 0)
        b_obj.pitch = max(-90.0, min(90.0, pitch + (b_obj.pitch if relative_pitch else 0)))

    def on_player_look_at(self, from_eyes, point):
        b_obj = self.world.bot.bot_object
        start = b_obj.position_eyelevel if from_eyes else b_obj.position
        b_obj.yaw, b_obj.pitch = utils.vector_to_yaw_pitch(*(point - start).tuple)

    def on_game_event(self, kind, value):
        if kind == packets.GAME_MODE_CHANGED:
            self.world.bot.status.set_game_mode(int(value))

    def on_set_time(self, game_time, clocks):
        self.world.day_clock.advance(game_time)
        self.world.game_time = game_time
        for clock, state in clocks.items():
            if self.world.protocol.registries["minecraft:world_clock"][clock][0] == DAY_CLOCK:
                self.world.day_clock.set(*state)

    def on_set_experience(self, progress, level, total):
        self.world.bot.status.level = level
        self.world.bot.status.level_progress = progress

    def on_update_mob_effect(self, eid, effect, strength, duration):
        if eid == self.world.bot.eid:
            self.world.bot.status.add_effect(effect, strength)

    def on_remove_mob_effect(self, eid, effect):
        if eid == self.world.bot.eid:
            self.world.bot.status.remove_effect(effect)

    def on_set_health(self, health, food, saturation):
        status = self.world.bot.status
        status.health, status.food, status.saturation = health, food, saturation
        if health <= 0:
            self.world.bot.on_death()
            self.world.eventregister.fire("on_death")
        else:
            self.world.bot.jobs.on_alive()

    def on_update_attributes(self, eid, attributes):
        if eid == self.world.bot.eid:
            for attribute, base, modifiers in attributes:
                name = gamedata.ATTRIBUTES[attribute].rpartition(".")[2]
                modifiers = [modifier for modifier in modifiers if modifier[0] != SPRINTING]  # the physics adds it
                self.world.bot.bot_object.set_attribute(name, attribute_value(name, base, modifiers))

    # ---- players and chat

    def on_player_info_update(self, names, game_modes):
        self.world.players.update(names)
        self.world.game_modes.update(game_modes)

    def on_player_info_remove(self, uuids):
        for uuid in uuids:
            self.world.players.pop(uuid, None)
            self.world.game_modes.pop(uuid, None)

    def on_player_chat(self, sender, message, chat_type, signed):
        types = self.world.protocol.registries["minecraft:chat_type"]
        if sender == self.world.protocol.uuid or not 0 <= chat_type < len(types) \
                or types[chat_type][0] not in CHAT_TYPES:
            return
        name = self.world.players.get(sender)
        self.world.chat.on_chat(name, message)
        self.world.eventregister.fire("on_chat", sender=name, message=message)

    def on_system_chat(self, message, overlay):
        log.msg(f"server: {message}")
        if overlay:
            self.world.bot.status.overlay = message

    # ---- blocks

    def on_level_chunk_with_light(self, chunk, signs):
        chunk.min_y = self.world.dimension.min_y
        self.world.grid.load_chunk(chunk)
        for coords, lines in signs:
            self.world.sign_waypoints.update_sign(coords, lines)

    def on_forget_level_chunk(self, x, z):
        self.world.grid.unload_chunk(x, z)

    def on_block_update(self, changes):
        for x, y, z, state_id in changes:
            self.world.grid.change_block(x, y, z, state_id)
            self.world.sign_waypoints.forget_broken(utils.Vector(x, y, z))

    on_section_blocks_update = on_block_update

    def on_block_entity_data(self, coords, lines):
        if lines is not None:
            self.world.sign_waypoints.update_sign(coords, lines)

    # ---- entities

    def on_add_entity(self, eid, uuid, etype, position, velocity, yaw, pitch, head_yaw, extra):
        kwargs = {"eid": eid, "etype": etype, "position": position, "velocity": velocity,
                  "yaw": yaw, "pitch": pitch, "head_yaw": head_yaw, "extra": extra}
        if etype == PLAYER:
            self.world.entities.add(EntityPlayer(username=self.world.players.get(uuid, ""), **kwargs))
        else:
            self.world.entities.add(Entity(**kwargs))

    def on_remove_entities(self, eids):
        self.world.entities.remove(eids)

    def on_move_entity_pos(self, eid, delta):
        self.world.entities.move(eid, delta)

    def on_move_entity_pos_rot(self, eid, delta, yaw, pitch):
        self.world.entities.move(eid, delta)
        self.world.entities.look(eid, yaw=yaw, pitch=pitch)

    def on_move_entity_rot(self, eid, yaw, pitch):
        self.world.entities.look(eid, yaw=yaw, pitch=pitch)

    def on_rotate_head(self, eid, head_yaw):
        self.world.entities.look(eid, head_yaw=head_yaw)

    def on_entity_position_sync(self, eid, position, yaw, pitch, head_yaw):
        self.world.entities.teleport(eid, position)
        self.world.entities.look(eid, yaw=yaw, pitch=pitch, head_yaw=head_yaw)

    def on_teleport_entity(self, eid, position, velocity, yaw, pitch, relative):
        entity = self.world.entities.get_entity(eid)
        if entity is None:
            return
        position, entity.velocity, yaw, pitch = place_after(
            (position, velocity, yaw, pitch), relative,
            (entity.position, entity.velocity, entity.body_yaw, entity.pitch))
        self.world.entities.teleport(eid, position)
        self.world.entities.look(eid, yaw=yaw, pitch=pitch)

    def on_set_passengers(self, vehicle, passengers):
        self.world.entities.set_passengers(vehicle, passengers)

    def on_set_entity_link(self, eid, holder):
        if (entity := self.world.entities.get_entity(eid)) is not None:
            entity.is_on_lead = holder != 0

    def on_set_entity_motion(self, eid, velocity):
        if eid == self.world.bot.eid:
            self.world.bot.bot_object.velocities = velocity
        elif (entity := self.world.entities.get_entity(eid)) is not None:
            entity.velocity = velocity

    def on_add_entity_motion(self, eid, velocity):
        if eid == self.world.bot.eid:
            b_obj = self.world.bot.bot_object
            b_obj.velocities = b_obj.velocities + velocity
        elif (entity := self.world.entities.get_entity(eid)) is not None:
            entity.velocity = entity.velocity + velocity

    def on_damage_event(self, eid, kind, attacker, direct, position):
        if eid == self.world.bot.eid:
            entity = self.world.entities.get_entity(attacker)
            log.msg(f"hit by {entity.name if entity else 'nobody that I see'} at {entity.position if entity else '?'}, "
                    f"I am at {self.world.bot.bot_object.position}, my health was {self.world.bot.status.health}")
            self.world.bot.dangers.on_hit(entity, self.world.game_ticks)

    def on_set_entity_data(self, eid, data):
        entity = self.world.entities.get_entity(eid)
        if eid == self.world.bot.eid:
            self.world.bot.status.data.update(entity_data.named(PLAYER, data))
        elif entity is not None:
            old = entity.data.get("item")
            entity.data.update(entity_data.named(entity.etype, data))
            if old is not None and entity.name == "item" and (new := entity.data["item"]) and new.count > old.count:
                self.world.entities.thrown.on_grown(entity, new.count - old.count)

    def on_set_equipment(self, eid, equipment):
        entity = self.world.entities.get_entity(eid)
        if entity is not None:
            entity.equipment.update(equipment)

    def on_take_item_entity(self, eid, taker, count):
        """The count is what was left. When a player has taken a part before, the server has not said so."""
        entity = self.world.entities.get_entity(eid)
        stack = entity and entity.data.get("item")
        if entity is not None:
            commander = self.world.commander.entity
            self.world.entities.thrown.on_taken(entity, "bot" if taker == self.world.bot.eid else "commander"
                                                if commander is not None and taker == commander.eid else "somebody")
        if stack and taker == self.world.bot.eid:
            self.world.inventory.picked_up[stack.name] += count
        if stack and stack.count > count:
            entity.data["item"] = ItemStack(stack.item_id, stack.count - count, stack.changes)

    def on_block_changed_ack(self, sequence):
        self.world.bot.acknowledged = sequence
        if self.world.bot.hut is not None:
            self.world.bot.hut.on_answer(self.world, sequence)

    # ---- inventory

    def on_container_set_content(self, window_id, state_id, slots, carried):
        self.world.inventory.set_slots(window_id, slots, carried)

    def on_container_set_slot(self, window_id, state_id, slot, itemstack):
        self.world.inventory.set_slot(window_id, slot, itemstack)

    def on_set_player_inventory(self, index, itemstack):
        self.world.inventory.set_by_index(index, itemstack)

    def on_set_cursor_item(self, itemstack):
        self.world.inventory.cursor_item = itemstack

    def on_set_held_slot(self, active_slot):
        self.world.inventory.active_slot = active_slot

    def on_open_screen(self, window_id, menu, title):
        self.world.inventory.window_opened(window_id, gamedata.MENUS[menu])

    def on_mount_screen_open(self, window_id, columns, eid):
        self.world.inventory.window_opened(window_id)

    def on_container_set_data(self, window_id, index, value):
        self.world.inventory.set_window_data(window_id, index, value)

    def on_container_close(self, window_id):
        self.world.inventory.window_closed()


def place_after(given, relative, current):
    """Position, velocity, yaw and pitch after a teleport. The flags say what is an addition to the current ones."""
    position, velocity, yaw, pitch = given
    old_position, old_velocity, old_yaw, old_pitch = current
    if relative & packets.REL_YAW:
        yaw += old_yaw
    if relative & packets.REL_PITCH:
        pitch += old_pitch
    pitch = max(-90.0, min(90.0, pitch))
    if relative & packets.REL_ROTATE:
        old_velocity = utils.rotate_vector(old_velocity, old_yaw - yaw, old_pitch - pitch)
    return (add_relative(position, old_position, relative), add_relative(velocity, old_velocity, relative >> 5),
            yaw, pitch)


def add_relative(given, current, flags):
    """The lowest three flags say which coordinates are an addition to the current ones."""
    return utils.Vector(given.x + (current.x if flags & 1 else 0),
                        given.y + (current.y if flags & 2 else 0),
                        given.z + (current.z if flags & 4 else 0))


def attribute_value(name, base, modifiers):
    """Modifiers of kind 0 are added, then those of kind 1 multiply the base and those of kind 2 the total."""
    value = base + sum(amount for _, amount, kind in modifiers if kind == 0)
    total = value + sum(value * amount for _, amount, kind in modifiers if kind == 1)
    for _, amount, kind in modifiers:
        if kind == 2:
            total *= 1 + amount
    lowest, highest = ATTRIBUTE_RANGES.get(name, (-math.inf, math.inf))
    return max(lowest, min(highest, total))


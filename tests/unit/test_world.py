"""Signs, chat, inventory and events, with a protocol that only remembers what the bot sends."""

import asyncio
import struct

import pytest
from builder import find_state

from twistedbot import config, gamedata, packets, wire
from twistedbot.behavior_tree import FollowPlayer, GoToSign, InventorySelectActive, Status, WalkSigns
from twistedbot.components import ItemStack
from twistedbot.entities import PLAYER, Entity, EntityPlayer
from twistedbot.gamedata import ITEM_IDS
from twistedbot.plugins.base import PluginChatBase, PluginEventHandlerBase
from twistedbot.updates import attribute_value
from twistedbot.utils import Vector, printable, yaw_pitch_to_vector
from twistedbot.world import World


class Recorder:
    def __init__(self):
        self.sent = []
        self.chat = []
        self.registries = {}
        self.uuid = "mine"

    def send(self, name, body=b""):
        self.sent.append((name, body))

    def send_chat(self, message):
        self.chat.append(message)

    def send_command(self, command):
        self.chat.append("/" + command)


@pytest.fixture
def world():
    world = World("Boss", "bot")
    world.protocol = Recorder()
    world.logged_in = True
    world.entities.add(EntityPlayer(username="Boss", eid=5, etype=PLAYER, position=Vector(0, 0, 0)))
    return world


def came(world, name, **fields):
    world.updates.packet(name, fields)


def said(world):
    for _ in range(3000):
        world.chat.tick()
    return world.protocol.chat


# ---- signs

def sign(world, x, *lines):
    world.sign_waypoints.update_sign(Vector(x, 0, 0), [*lines, "", "", ""][:4])


def order(step, count, group="tour"):
    current, forward, out = None, True, []
    for _ in range(count):
        current, forward = step(group, current, forward)
        out.append(current.value)
    return out


def test_sign_formats(world):
    signs = world.sign_waypoints
    sign(world, 1, " WayPoint ", "My   Home")
    sign(world, 2, "waypoint", "3,5", "Tour", "kitchen")
    sign(world, 3, "hello", "nowhere")
    sign(world, 4, "waypoint", "nan", "tour")
    assert signs.find("my home").coords.x == 1
    assert signs.find("kitchen").coords.x == signs.find("tour 3.5").coords.x == 2
    assert signs.find("nowhere") is signs.find("tour 3") is signs.find("tour") is None
    assert signs.find("nan").coords.x == 4
    assert len(signs.group("tour")) == 1


def test_orders(world):
    for x, n in enumerate(("10", "2", "1", "2")):
        sign(world, x, "waypoint", n, "tour")
    assert order(world.sign_waypoints.next_rotate, 6) == [1, 2, 2, 10, 1, 2]
    assert order(world.sign_waypoints.next_circulate, 8) == [1, 2, 2, 10, 2, 2, 1, 2]


def test_one_sign_and_changed_sign(world):
    sign(world, 1, "waypoint", "1", "tour")
    assert order(world.sign_waypoints.next_circulate, 3) == [1, 1, 1]
    sign(world, 1, "something", "else")
    assert not world.sign_waypoints.has_group("tour")


def place_sign(world, x, *lines):
    from twistedbot.chunk import Chunk, Section
    if not world.grid.is_loaded(x, 0):
        world.grid.load_chunk(Chunk(x >> 4, 0, 0, [Section.air()]))
    world.grid.change_block(x, 0, 0, find_state("oak_sign"))
    sign(world, x, *lines)


def test_moved_sign(world):
    place_sign(world, 1, "waypoint", "home")
    place_sign(world, 2, "waypoint", "1", "tour")
    world.grid.change_block(1, 0, 0, 0)
    world.grid.change_block(2, 0, 0, 0)
    place_sign(world, 3, "waypoint", "home")
    place_sign(world, 4, "waypoint", "1", "tour")
    assert world.sign_waypoints.find("home").coords.x == 3
    assert world.sign_waypoints.find("tour 1").coords.x == 4
    place_sign(world, 5, "waypoint", "home")  # the newest of those that exist
    assert world.sign_waypoints.find("home").coords.x == 5


def test_number_without_group_is_a_name(world):
    sign(world, 1, "waypoint", "5")
    sign(world, 2, "waypoint", "6", "", "six")
    sign(world, 3, "waypoint", "7", "tour")
    signs = world.sign_waypoints
    assert signs.find("5").coords.x == 1
    assert signs.find("six").coords.x == 2
    assert signs.find("6") is signs.find("7") is None


def test_sign_with_changed_number(world):
    """The tour goes on from the new number."""
    for x in (1, 2, 3):
        sign(world, x, "waypoint", str(x), "tour")
    walk = WalkSigns(world, group="tour", walk_type="rotate")
    assert next(walk.choices_queue).travel_coords.x == 1
    sign(world, 1, "waypoint", "1.5", "tour")
    assert next(walk.choices_queue).travel_coords.x == 2


@pytest.mark.parametrize("walk_type", ["rotate", "circulate"])
@pytest.mark.parametrize("lines", [("waypoint", "shop", "tour"), ("waypoint", "9", "other"), ("hello",)])
def test_sign_that_left_the_group(world, walk_type, lines):
    for x in (1, 2, 3):
        sign(world, x, "waypoint", str(x), "tour")
    walk = WalkSigns(world, group="tour", walk_type=walk_type)
    assert next(walk.choices_queue).travel_coords.x == 1
    sign(world, 1, *lines)
    assert next(walk.choices_queue).travel_coords.x == 2


def test_sign_placed_again_is_the_newest(world):
    place_sign(world, 1, "waypoint", "home")
    place_sign(world, 2, "waypoint", "home")
    came(world, "block_update", changes=[(1, 0, 0, 0)])
    came(world, "block_update", changes=[(1, 0, 0, find_state("oak_sign"))])
    sign(world, 1, "waypoint", "home")
    assert world.sign_waypoints.find("home").coords.x == 1


def test_sign_that_is_sent_again_is_not_newer(world):
    """As after a death, when the server sends the chunks again."""
    place_sign(world, 1, "waypoint", "home")
    place_sign(world, 2, "waypoint", "home")
    place_sign(world, 1, "waypoint", "home")
    assert world.sign_waypoints.find("home").coords.x == 2
    place_sign(world, 1, "waypoint", "home", "", "changed")
    assert world.sign_waypoints.find("home").coords.x == 1


# ---- commands

@pytest.fixture
def following(world, monkeypatch):
    """The bot has followed the commander, came back after a lost connection and does not see them."""
    world.said = []
    monkeypatch.setattr(world.chat, "send_chat_message", world.said.append)
    tree = world.bot.behavior_tree
    tree.new_command(FollowPlayer)
    tree.check_new_command()
    commander = world.commander.entity
    tree.restart()
    world.entities.remove([commander.eid])
    tree.check_new_command()
    tree.select_goal()
    assert tree.current_behavior.name == "doing nothing"
    return tree, commander


def test_follows_again_when_the_commander_comes_later(world, following):
    tree, commander = following
    tree.restart()  # once more, before they are here
    tree.check_new_command()
    world.entities.add(commander)
    tree.select_goal()
    tree.check_new_command()
    assert tree.current_behavior.name == "following Boss"
    assert "cannot start following Boss" not in world.said


# What starts each command that takes some time, and what it is called then.
LONG_COMMANDS = {
    "go home": "go to home", "rotate tour": 'rotate signs in group "tour"',
    "circulate tour": 'circulate signs in group "tour"', "follow": "following Boss",
    "look at me": "look at player Boss", "show cursor": "show player Boss cursor",
    "drop inventory": "drop inventory", "debug inventoryselect bread": "hold item bread",
}
SHORT_COMMANDS = {"help", "stop"}


def test_every_command_is_known_here(world):
    """So that a new one is not forgotten in the test below."""
    assert {c.split()[0] for c in LONG_COMMANDS} | SHORT_COMMANDS == {
        verb for verb, plugin in world.eventregister.chat_commands.items() if ".core." in type(plugin).__module__}


@pytest.mark.parametrize("command,name", LONG_COMMANDS.items())
@pytest.mark.parametrize("commander_is_late", [False, True])
@pytest.mark.parametrize("restarts", [1, 2])
def test_every_command_goes_on_after_a_restart(world, command, name, commander_is_late, restarts):
    sign(world, 1, "waypoint", "home")
    sign(world, 2, "waypoint", "1", "tour")
    sign(world, 3, "waypoint", "2", "tour")
    world.inventory.set_slot(0, 9, 20, stack("bread"))
    tree, commander = world.bot.behavior_tree, world.commander.entity
    world.chat.process_command_line(command)
    tree.check_new_command()
    assert tree.current_behavior.name == name
    for _ in range(restarts):
        world.bot.on_new_surroundings()
        if commander_is_late:
            world.entities.remove([commander.eid])
            tree.check_new_command()
    world.entities.add(commander)
    tree.check_new_command()
    assert tree.current_behavior.name == name


def test_new_command_replaces_the_waiting_one(world, following):
    tree, commander = following
    sign(world, 1, "waypoint", "home")
    tree.new_command(GoToSign, sign_name="home")
    tree.check_new_command()
    world.entities.add(commander)
    tree.check_new_command()
    assert tree.current_behavior.name == "go to home"


def test_stop_cancels_the_waiting_command(world, following):
    tree, commander = following
    tree.stop()
    world.entities.add(commander)
    tree.select_goal()
    tree.check_new_command()
    assert tree.current_behavior.name == "look at player Boss"


def test_new_follow_without_commander_is_refused(world, following):
    tree, _ = following
    tree.new_command(FollowPlayer)
    tree.check_new_command()
    assert tree.user_command is None
    assert "cannot start following Boss" in world.said


# ---- chat

def test_only_commander_is_obeyed(world):
    world.chat.on_chat("Bossy", "help")
    world.chat.on_chat(None, "help")
    assert said(world) == []
    world.chat.on_chat("boss", "\u00a7aHELP go")
    assert said(world) == ["go to specific sign, can be group name and order separated with space"]


@pytest.mark.parametrize("command,answer", [
    ("nonsense", "Unknown command: nonsense"), ("go", "go where?"), ("drop", "drop what?"),
    ("rotate", "which sign group"),
    ("show sign", "show which sign?"), ("show inventory", "inventory is empty"),
    ("debug inventoryselect x", "unknown item"),
    ("help nonsense", "unknown command"), ("look away", "look at what?"),
])
def test_wrong_commands(world, command, answer):
    world.chat.process_command_line(command)
    assert answer in said(world)[0]


@pytest.mark.parametrize("server_ticks,limit", [(1, 200), (0.5, 200), (1, 81)])
def test_chat_rate(world, server_ticks, limit):
    """The server kicks when its counter gets over 200; it adds 20 for a message and takes 1 every tick. Its ticks can
    be slower than those of the bot, and server.properties can lower the limit."""
    world.chat.send_chat_message([f"m{i}" for i in range(30)])
    counter = seen = 0
    for _ in range(1500):
        world.chat.tick()
        counter = max(0, counter - server_ticks) + 20 * (len(world.protocol.chat) - seen)
        seen = len(world.protocol.chat)
        assert counter < limit
    assert world.protocol.chat == [f"m{i}" for i in range(30)]


def test_long_line_is_divided(world, monkeypatch):
    monkeypatch.setattr(config, "WHISPER", True)
    world.chat.send_chat_message("x" * 600)
    parts = said(world)
    assert all(len(p) <= 256 and p.startswith("/tell Boss ") for p in parts)
    assert sum(p.count("x") for p in parts) == 600


def test_length_is_in_utf16(world):
    """The server disconnects a client that sends more than 256 units of UTF-16; an emoji has two."""
    world.chat.send_chat_message("a" + "\U0001f3e0" * 200)
    parts = said(world)
    assert "".join(parts) == "a" + "\U0001f3e0" * 200
    assert all(len(p.encode("utf-16-le")) <= 512 for p in parts)


@pytest.mark.parametrize("text", [
    "x" * 256 + "/op stranger", "/op stranger", "\u00a7/op stranger", "\x01/op stranger", " \u00a0/op stranger",
    "x" * 256 + "\u00a7/op stranger", "x" * 256 + " /op stranger",
])
def test_text_is_never_a_command(world, text):
    """It can come from a sign that anybody has written. The protocol leaves out some characters."""
    world.chat.send_chat_message(text)
    parts = [printable(p).lstrip() for p in said(world)]
    assert "./op stranger" in parts
    assert not [p for p in parts if p.startswith("/")]


def test_only_the_last_cursor_is_said(world):
    for i in range(50):
        world.chat.send_chat_message(f"cursor {i}", replaces="cursor")
        world.chat.send_chat_message(f"other {i}") if i < 2 else None
    assert said(world) == ["other 0", "other 1", "cursor 49"]


def test_silent_without_commander(world):
    world.entities.remove([5])
    world.chat.send_chat_message("hello")
    assert said(world) == []


def test_queued_lines_are_not_sent_after_the_commander_left(world):
    chat, commander = world.chat, world.commander.entity
    chat.send_chat_message(["one", "two"])
    chat.tick()
    world.entities.remove([commander.eid])
    chat.tick()
    world.entities.add(commander)
    assert said(world) == ["one"]


# ---- inventory

def stack(name, count=1):
    return ItemStack(ITEM_IDS[name], count)


def test_inventory_numbers(world):
    inventory = world.inventory
    for index, name in ((0, "stone"), (9, "dirt"), (36, "iron_boots"), (39, "iron_helmet"), (40, "shield")):
        inventory.set_by_index(index, stack(name))
    assert [(i, s.name) for i, s in inventory.occupied_slots()] == [
        (5, "iron_helmet"), (8, "iron_boots"), (9, "dirt"), (36, "stone"), (45, "shield")]
    inventory.set_slot(0, 7, 0, stack("bread"))
    assert 0 not in [i for i, _ in inventory.occupied_slots()]
    inventory.set_slot(3, 7, 10, stack("bread"))
    assert inventory.find_item("bread") is None


@pytest.mark.parametrize("whisper", [False, True])
def test_show_inventory(world, monkeypatch, whisper):
    """In few messages, none of which breaks in the middle of an item."""
    monkeypatch.setattr(config, "WHISPER", whisper)
    for slot in range(1, 46):
        world.inventory.set_slot(0, 1, slot, stack("waxed_weathered_cut_copper_stairs", 64))
    world.chat.process_command_line("show inventory")
    parts = said(world)
    items = [item for part in parts for item in part.removeprefix("/tell Boss ").split(", ")]
    assert items == [f"slot {slot} 64x waxed_weathered_cut_copper_stairs" for slot in range(1, 46)]
    assert len(parts) == 9 and all(len(p) <= 256 for p in parts)


def test_hold_and_drop(world):
    inventory = world.inventory
    inventory.set_slot(0, 9, 20, stack("bread"))
    inventory.hold_slot(20)
    assert world.protocol.sent == [("container_click", bytes([0, 9, 0, 20, 0, 2, 0, 0])), ("set_carried_item", b"\0\0")]
    world.protocol.sent.clear()
    inventory.drop_slot(38)
    assert world.protocol.sent == [("container_click", bytes([0, 9, 0, 38, 1, 4, 0, 0]))]
    world.protocol.sent.clear()
    inventory.hold_slot(38)
    assert world.protocol.sent == [("set_carried_item", b"\0\x02")]


def swaps(world):
    return [body for name, body in world.protocol.sent if name == "container_click"]


def run(action, ticks):
    for _ in range(ticks):
        if action.status == Status.running:
            action.tick()


def test_swaps_once_on_a_slow_connection(world):
    """The second swap would put the bread back."""
    inventory = world.inventory
    inventory.set_slot(0, 7, 20, stack("bread"))
    action = InventorySelectActive(world, item_name="bread")
    run(action, 30)
    assert len(swaps(world)) == 1
    inventory.set_slot(0, 8, 10, stack("dirt"))  # picked up meanwhile, not an answer
    run(action, 10)
    inventory.set_slot(0, 9, 20, None)
    run(action, 10)
    inventory.set_slot(0, 9, 36, stack("bread"))
    run(action, 5)
    assert action.status == Status.success
    assert len(swaps(world)) == 1
    assert said(world) == ["hold item bread finished"]


def test_swap_without_an_answer(world):
    world.inventory.set_slot(0, 7, 20, stack("bread"))
    action = InventorySelectActive(world, item_name="bread")
    run(action, 200)
    assert action.status == Status.failure
    assert len(swaps(world)) == 1
    assert said(world) == ["hold item bread failed, the server did not accept it"]


def test_status(world):
    world.bot.eid = 1
    status = world.bot.status
    came(world, "set_health", health=7.5, food=18, saturation=2.0)
    came(world, "set_experience", progress=0.5, level=3, total=30)
    came(world, "game_event", kind=3, value=1.0)
    came(world, "game_event", kind=7, value=0.0)  # rain
    came(world, "set_entity_data", eid=1, data={1: 120})
    haste, speed = gamedata.EFFECTS.index("haste"), gamedata.EFFECTS.index("speed")
    came(world, "update_mob_effect", eid=1, effect=haste, strength=1, duration=100)
    came(world, "update_mob_effect", eid=1, effect=speed, strength=0, duration=100)
    came(world, "update_mob_effect", eid=5, effect=4, strength=9, duration=100)  # somebody else
    came(world, "remove_mob_effect", eid=1, effect=speed)
    came(world, "remove_mob_effect", eid=1, effect=speed)  # once more
    assert (status.health, status.food, status.saturation, status.level, status.level_progress, status.air,
            status.game_mode, status.effects) == (7.5, 18, 2.0, 3, 0.5, 120, "creative", {"haste": 1})
    world.protocol.registries["minecraft:world_clock"] = [("minecraft:the_end", None), ("minecraft:overworld", None)]
    came(world, "set_time", game_time=99, clocks={0: (5, 0.0, 1.0), 1: (24999, 0.0, 1.0)})
    came(world, "set_time", game_time=100, clocks={})
    assert (world.game_time, world.day_time) == (100, 25000)
    world.chat.process_command_line("show status")
    assert said(world) == ["creative, health 7.5, food 18, air 120, level 3, haste 2, day 1, time 1000"]


@pytest.mark.parametrize("keep_data,air", [(True, 120), (False, 300)])
def test_status_after_a_respawn(world, keep_data, air):
    """The server sends the effects again, the fields of the entity only when they were not kept."""
    world.protocol.registries["minecraft:dimension_type"] = [("overworld", {"min_y": -64})]
    world.bot.eid = 1
    came(world, "set_entity_data", eid=1, data={1: 120})
    came(world, "update_mob_effect", eid=1, effect=0, strength=1, duration=100)
    came(world, "respawn", dimension_type=0, dimension="minecraft:overworld", game_mode=2, keep_attributes=True,
         keep_data=keep_data)
    assert (world.bot.status.air, world.bot.status.effects, world.bot.status.game_mode) == (air, {}, "adventure")


def test_status_after_a_new_login(world):
    """The server says everything again."""
    world.protocol.registries["minecraft:dimension_type"] = [("overworld", {"min_y": -64})]
    world.bot.eid = 1
    came(world, "set_health", health=7.5, food=18, saturation=2.0)
    came(world, "update_mob_effect", eid=1, effect=0, strength=1, duration=100)
    world.day_clock.set(5, 0.0, 1.0)
    came(world, "login", eid=2, dimension_type=0, dimension="minecraft:overworld", game_mode=3)
    status = world.bot.status
    assert (status.health, status.effects, status.game_mode, world.day_time) == (None, {}, "spectator", None)


def test_status_that_is_not_known(world):
    world.chat.process_command_line("show status")
    assert said(world) == ["I do not know yet"]


def test_nearby(world):
    def add(eid, name, x):
        came(world, "add_entity", eid=eid, uuid=eid, etype=gamedata.ENTITIES.index(name), position=Vector(x, 64.5, 0),
             velocity=Vector(0, 1, 0), yaw=0, pitch=0, head_yaw=0, extra=0)
    world.bot.bot_object.set_xyz(0, 64, 0)  # the commander is farther
    world.chat.process_command_line("show nearby")
    assert said(world) == ["there is nothing"]
    add(7, "zombie", 9)
    add(8, "item", 3)
    add(9, "cow", 17)
    came(world, "set_entity_data", eid=8, data={8: stack("dirt", 5)})
    came(world, "set_entity_data", eid=7, data={9: 20.0})
    came(world, "set_entity_data", eid=7, data={16: True})
    came(world, "set_equipment", eid=7, equipment={"mainhand": stack("bow"), "head": stack("stone")})
    came(world, "set_equipment", eid=7, equipment={"head": None})
    assert world.entities.get_entity(7).equipment["head"] is None
    assert world.entities.get_entity(7).velocity.y == 1
    came(world, "set_entity_motion", eid=7, velocity=Vector(1, 0, 0))
    assert world.entities.get_entity(7).velocity.tuple == (1, 0, 0)
    world.protocol.chat.clear()
    world.chat.process_command_line("show nearby")
    assert said(world) == ["item 5x dirt at <3 64 0>, zombie health 20 baby holding 1x bow at <9 64 0>"]


def test_changes_in_another_window(world):
    """While a chest is open, changes of the inventory come only with the numbers of its window."""
    inventory = world.inventory
    came(world, "open_screen", window_id=4, menu=2, title="Chest")
    came(world, "container_set_content", window_id=4, state_id=1, slots=[stack("apple")] * 27 + [None] * 36,
         carried=None)
    assert inventory.occupied_slots() == []
    came(world, "container_set_slot", window_id=4, state_id=1, slot=26, itemstack=stack("dirt"))
    came(world, "container_set_slot", window_id=4, state_id=1, slot=27, itemstack=stack("bread"))
    came(world, "container_set_slot", window_id=4, state_id=1, slot=62, itemstack=stack("stone"))
    assert [(i, s.name) for i, s in inventory.occupied_slots()] == [(9, "bread"), (44, "stone")]


def test_crafter(world):
    """Nine slots, those of the player and then one more, by the official CrafterMenu."""
    inventory, bread = world.inventory, stack("bread")
    came(world, "open_screen", window_id=4, menu=gamedata.MENUS.index("crafter_3x3"), title="")
    came(world, "container_set_content", window_id=4, state_id=1, carried=None,
         slots=[stack("apple")] * 9 + [bread] + [None] * 34 + [stack("dirt")] + [stack("apple")])
    assert [(i, s.name) for i, s in inventory.occupied_slots()] == [(9, "bread"), (44, "dirt")]
    for slot in (8, 45):
        came(world, "container_set_slot", window_id=4, state_id=1, slot=slot, itemstack=stack("apple"))
    came(world, "container_set_slot", window_id=4, state_id=1, slot=36, itemstack=stack("stone"))
    assert [(i, s.name) for i, s in inventory.occupied_slots()] == [(9, "bread"), (36, "stone"), (44, "dirt")]
    came(world, "container_close", window_id=4)
    came(world, "open_screen", window_id=5, menu=gamedata.MENUS.index("generic_9x1"), title="")
    came(world, "container_set_content", window_id=5, state_id=1, carried=None,
         slots=[None] * 9 + [bread] + [None] * 35)
    assert [(i, s.name) for i, s in inventory.occupied_slots()] == [(9, "bread")]


@pytest.mark.parametrize("how", ["server", "respawn"])
def test_window_is_closed(world, how):
    world.protocol.registries["minecraft:dimension_type"] = [("overworld", {"min_y": -64})]
    came(world, "open_screen", window_id=4, menu=2, title="Chest")
    came(world, "set_cursor_item", itemstack=stack("dirt"))
    if how == "server":
        came(world, "container_close", window_id=4)
    else:
        came(world, "respawn", dimension_type=0, dimension="minecraft:overworld", game_mode=0, keep_attributes=False,
             keep_data=False)
        assert ("container_close", b"\4") in world.protocol.sent
    assert (world.inventory.opened_window, world.inventory.cursor_item) == (None, None)


def test_many_nearby(world):
    for eid in range(100, 130):
        world.entities.add(Entity(eid=eid, etype=gamedata.ENTITIES.index("cow"), position=Vector(1, 0, 0)))
    world.chat.process_command_line("show nearby")
    text = ", ".join(said(world))
    assert text.count("cow at") == 19 and text.endswith("and 11 more")  # the commander is the nearest


def test_empty_slot_is_used_for_holding(world):
    inventory = world.inventory
    inventory.set_slot(0, 9, 36, stack("dirt"))
    inventory.set_slot(0, 9, 37, stack("dirt"))
    inventory.set_slot(0, 9, 20, stack("bread"))
    inventory.hold_slot(20)
    assert inventory.active_slot == 2


def test_selected_slot_after_death(world):
    """The server selects the first one or keeps the old one, depending on a game rule, and does not say it."""
    world.inventory.active_slot = 5
    respawn(world, 0)
    assert world.inventory.active_slot == 5
    assert world.protocol.sent == [("set_carried_item", b"\0\x05")]


# ---- the bot

def respawn(world, flags):
    """The packet as the official server writes it, to the same dimension."""
    world.protocol.registries["minecraft:dimension_type"] = [("minecraft:overworld", {"min_y": -64})]
    body = (wire.varint(0) + wire.string("minecraft:overworld") + b"\0" + wire.varint(-1) + b"\0\0" + b"\0\0"
            + bytes([flags]))
    r = wire.Reader(body)
    world.updates.packet("respawn", packets.respawn(r))
    assert r.remaining == 0


@pytest.mark.parametrize("flags,speed", [(3, 0.03), (1, 0.03), (2, 0.1), (0, 0.1)])
def test_attributes_in_another_dimension(world, flags, speed):
    """Flag 1 says that they stay. After a death (0) the server sends them again."""
    world.bot.bot_object.attributes["movement_speed"] = 0.03
    respawn(world, flags)
    assert world.bot.bot_object.attributes["movement_speed"] == pytest.approx(speed)


MOTION = packets.REL_DX | packets.REL_DY | packets.REL_DZ


@pytest.mark.parametrize("relative,yaw,pitch,velocity", [
    (0, 90, 10, Vector(0, 0, 0)),
    (packets.REL_YAW, 100, 10, Vector(0, 0, 0)),
    (packets.REL_PITCH, 90, 30, Vector(0, 0, 0)),
    (MOTION, 90, 10, Vector(0, 0, 1)),
])
def test_relative_teleport(world, relative, yaw, pitch, velocity):
    b_obj = world.bot.bot_object
    b_obj.set_xyz(1, 2, 3)
    b_obj.yaw, b_obj.pitch, b_obj.velocities = 10.0, 20.0, Vector(0, 0, 1)
    came(world, "player_position", teleport_id=7, position=Vector(5, 6, 7), velocity=Vector(0, 0, 0),
                             yaw=90.0, pitch=10.0, relative=relative | packets.REL_Y)
    assert (b_obj.position, b_obj.velocities) == (Vector(5, 8, 7), velocity)
    assert (b_obj.yaw, b_obj.pitch) == (yaw, pitch)
    assert world.protocol.sent == [
        ("accept_teleportation", packets.accept_teleportation(7, Vector(5, 8, 7), yaw, pitch))]


@pytest.mark.parametrize("relative,yaw", [(0, 90), (packets.REL_YAW, 100)])
def test_velocity_turns_with_the_bot(world, relative, yaw):
    """What moved forward still moves forward, as through the portals of the Nether."""
    b_obj = world.bot.bot_object
    b_obj.yaw, b_obj.velocities = 10.0, yaw_pitch_to_vector(10, 0)
    came(world, "player_position", teleport_id=7, position=Vector(5, 6, 7), velocity=Vector(0, 0, 0),
                             yaw=90.0, pitch=0.0, relative=relative | MOTION | packets.REL_ROTATE)
    assert b_obj.velocities.tuple == pytest.approx(yaw_pitch_to_vector(yaw, 0).tuple)


# ---- entities

def test_rider_is_where_the_vehicle_is(world):
    from twistedbot.gamedata import ENTITIES
    boat = Entity(eid=8, etype=ENTITIES.index("oak_boat"), position=Vector(10, 64, 0))
    world.entities.add(boat)
    came(world, "set_passengers", vehicle=8, passengers=[5])
    came(world, "move_entity_pos", eid=8, delta=(4096, 0, 0))
    assert world.commander.entity.position == Vector(11, 63.59, 0)
    came(world, "set_passengers", vehicle=8, passengers=[])
    came(world, "move_entity_pos", eid=8, delta=(4096, 0, 0))
    assert world.commander.entity.position.x == 11
    came(world, "set_passengers", vehicle=8, passengers=[5])
    came(world, "remove_entities", eids=[8])
    assert world.commander.entity.vehicle is None


@pytest.mark.parametrize("keep_data,after", [
    (True, (135, 20, Vector(0.1, 0, 0.2))), (False, (0, 0, Vector(0, 0, 0)))])
def test_portal(world, keep_data, after):
    """The server sends the position on the other side relative to how the bot looked and moved."""
    world.protocol.registries["minecraft:dimension_type"] = [("overworld", {"min_y": -64})]
    b_obj = world.bot.bot_object
    b_obj.yaw, b_obj.pitch, b_obj.velocities = 135, 20, Vector(0.1, 0, 0.2)
    came(world, "respawn", dimension_type=0, dimension="minecraft:the_nether", game_mode=0, keep_attributes=True,
         keep_data=keep_data)
    came(world, "player_position", teleport_id=1, position=Vector(1, 2, 3), velocity=Vector(0, 0, 0),
         yaw=0.0, pitch=0.0, relative=MOTION | packets.REL_YAW | packets.REL_PITCH | packets.REL_ROTATE)
    b_obj = world.bot.bot_object
    assert (b_obj.yaw, b_obj.pitch, b_obj.velocities) == after


@pytest.mark.parametrize("taken,left", [(60, 4), (64, 64)])
def test_part_of_an_item_is_picked_up(world, taken, left):
    """The server says 64 also when a player took only a part of them. Then nobody knows how many are left."""
    came(world, "add_entity", eid=50, uuid=1, etype=gamedata.ENTITIES.index("item"), position=Vector(0, 0, 0),
         velocity=Vector(0, 0, 0), yaw=0, pitch=0, head_yaw=0, extra=0)
    field = gamedata.ENTITY_FIELDS[gamedata.ENTITIES.index("item")].index("item")
    came(world, "set_entity_data", eid=50, data={field: ItemStack(gamedata.ITEM_IDS["wheat"], 64)})
    came(world, "take_item_entity", eid=50, taker=7, count=taken)
    assert world.entities.get_entity(50).data["item"].count == left
    came(world, "take_item_entity", eid=51, taker=7, count=1)  # nobody knows it


@pytest.mark.parametrize("from_eyes,point,yaw,pitch", [
    (True, (10, 65.62, 20), 0, 0), (True, (0, 65.62, 10), 90, 0), (False, (10, 74, 20), 0, -45)])
def test_look_at(world, from_eyes, point, yaw, pitch):
    b_obj = world.bot.bot_object
    b_obj.set_xyz(10, 64, 10)
    body = bytes([from_eyes]) + struct.pack(">3d", *point) + b"\1\7\1"
    world.updates.packet("player_look_at", packets.player_look_at(wire.Reader(body)))
    assert (round(b_obj.yaw, 4), round(b_obj.pitch, 4)) == (yaw, pitch)


def test_empty_frame(world):
    from twistedbot.plugins.core.chat_show import describe_entity
    frame = Entity(eid=1, etype=gamedata.ENTITIES.index("item_frame"), position=Vector(1, 64, 1))
    frame.data["item"] = None
    assert describe_entity(frame) == "item_frame at <1 64 1>"


def test_velocity_of_an_entity(world):
    """Also after a teleport. The turn by 90 degrees makes south (z) from east (x), like for the bot."""
    world.entities.add(Entity(eid=8, etype=0, position=Vector(1, 2, 3), yaw=0.0))
    entity = world.entities.get_entity(8)

    def teleport(relative, yaw=0.0):
        body = wire.varint(8) + struct.pack(">6d2fi?", 10, 64, 5, 0, 0.5, 0, yaw, 0.0, relative, True)
        world.updates.packet("teleport_entity", packets.teleport_entity(wire.Reader(body)))
    came(world, "set_entity_motion", eid=8, velocity=Vector(1, 0, 0))
    came(world, "add_entity_motion", eid=8, velocity=Vector(1, 0, 0))
    assert entity.velocity == Vector(2, 0, 0)
    teleport(MOTION)
    assert (entity.position, entity.velocity) == (Vector(10, 64, 5), Vector(2, 0.5, 0))
    teleport(MOTION | packets.REL_ROTATE, yaw=90.0)
    assert (round(entity.velocity.x, 6), entity.velocity.y, round(entity.velocity.z, 6)) == (0, 1, 2)
    came(world, "entity_position_sync", eid=8, position=Vector(0, 0, 0), yaw=0.0, pitch=0.0, head_yaw=0.0)
    assert round(entity.velocity.z, 6) == 2
    teleport(0)
    assert entity.velocity == Vector(0, 0.5, 0)


# ---- events

def test_plugins_hear_about_it_when_the_world_has_changed(world):
    seen = []

    class Reads(PluginEventHandlerBase):
        def on_set_held_slot(self, event):
            seen.append((event.active_slot, self.world.inventory.active_slot))
            raise RuntimeError("broken")

    world.eventregister.register_plugin(Reads)
    came(world, "set_held_slot", active_slot=4)
    assert seen == [(4, 4)]


def test_nothing_is_done_outside_the_game(world):
    heard = []

    class Listens(PluginEventHandlerBase):
        def on_connection_lost(self, event):
            heard.append(world.protocol)

    world.eventregister.register_plugin(Listens)
    world.updates.game_left()
    assert not world.logged_in
    world.logged_in = True
    world.updates.disconnected()
    assert not world.logged_in and world.protocol is None and heard == [None]
    assert not world.commander.in_game


def test_death(world):
    heard = []

    class Listens(PluginEventHandlerBase):
        def on_death(self, event):
            heard.append("death")

    async def die():
        came(world, "set_health", health=0.5, food=0, saturation=0.0)
        assert not world.bot.i_am_dead and not heard
        came(world, "set_health", health=0.0, food=0, saturation=0.0)
    world.eventregister.register_plugin(Listens)
    asyncio.run(die())
    assert world.bot.i_am_dead and heard == ["death"]


@pytest.mark.parametrize("cause", ["restart", "stop", "new_command"])
def test_behaviour_that_cannot_be_cancelled(world, cause):
    """It is an error of the bot, not of the command or the message that has caused it, and the program ends."""
    class Broken:
        priority = None

        def cancel(self):
            raise ValueError("mine")
    tree, errors = world.bot.behavior_tree, []

    async def run():
        asyncio.get_running_loop().set_exception_handler(lambda loop, context: errors.append(context["exception"]))
        tree.bqueue = [Broken()]
        if cause == "new_command":
            world.chat.process_command_line("follow")
        else:
            getattr(tree, cause)()
    asyncio.run(run())
    assert [str(e) for e in errors] == ["mine"]


def test_error_in_an_update_is_not_hidden(world):
    with pytest.raises(KeyError):
        came(world, "respawn", dimension_type=0, dimension="minecraft:the_end", game_mode=0, keep_attributes=True,
             keep_data=True)


@pytest.mark.parametrize("sender,chat_type,heard", [
    ("boss", 0, False), ("boss", 1, True), ("boss", 2, True), ("boss", -1, False), ("boss", 3, False),
    ("mine", 1, False), ("other", 1, False),
])
def test_who_can_command(world, sender, chat_type, heard):
    """Only messages of the commander to everyone or to the bot, not what the server or a plugin of it writes."""
    world.protocol.registries["minecraft:chat_type"] = [
        ("minecraft:say_command", None), ("minecraft:msg_command_incoming", None), ("minecraft:chat", None)]
    world.players.update({"boss": "Boss", "mine": "Boss", "other": "Other"})
    told = []
    world.eventregister.events["on_chat"].subscribe(lambda event: told.append(event.sender))
    came(world, "player_chat", sender=sender, message="nonsense", signed=False, chat_type=chat_type)
    assert told == ([world.players[sender]] if heard or sender == "other" else [])
    assert said(world) == (["Unknown command: nonsense"] if heard else [])


# ---- places that the server has not sent

def test_unknown_is_not_air(world):
    from twistedbot.chunk import Chunk, Section
    world.grid.load_chunk(Chunk(0, 0, 0, [Section.air()]))
    assert world.grid.get_state(15, 5, 0).is_air
    assert not world.grid.get_state(16, 5, 0).is_air
    assert world.grid.get_state(16, 5, 0).is_harmful
    world.grid.change_block(15, 5, 0, find_state("stone"))
    assert world.grid.raycast_to_block(Vector(10.5, 5.5, 0.5), Vector(1, 0, 0)).coords.x == 15
    world.grid.load_chunk(Chunk(2, 0, 0, [Section.air()]))
    world.grid.change_block(35, 5, 0, find_state("stone"))
    assert world.grid.raycast_to_block(Vector(20.5, 5.5, 0.5), Vector(1, 0, 0)) is None  # it cannot be seen


def test_broken_plugin_is_skipped(world):
    class NoHelp(PluginChatBase):
        command_verb = "mine"

        def command(self, verb, args):
            pass

    world.eventregister.register_plugin(NoHelp)
    assert "mine" not in world.eventregister.chat_commands


@pytest.mark.parametrize("wrong", ["none", "raises"])
def test_plugin_with_broken_aliases_is_skipped(world, wrong):
    class Broken(PluginChatBase):
        command_verb = "mine"
        help = "nothing"
        aliases = None if wrong == "none" else property(lambda self: self.nope)

        def command(self, verb, args):
            pass

        def on_system_chat(self, event):
            raise AssertionError("half registered")

    handlers = len(world.eventregister.events["on_system_chat"].handlers)
    world.eventregister.register_plugin(Broken)
    assert "mine" not in world.eventregister.chat_commands
    assert len(world.eventregister.events["on_system_chat"].handlers) == handlers


def test_plugin_can_use_the_world_when_created(monkeypatch):
    seen = []

    class Reads(PluginEventHandlerBase):
        def __init__(self, world):
            super().__init__(world)
            seen.append((world.bot.name, world.chat, world.commander.name))

    monkeypatch.setattr("twistedbot.plugins.custom.plugs", [Reads])
    World("Boss", "bot")
    assert seen[0][0] == "bot"


def test_values_of_an_event_are_its_own(world):
    kept = []

    class Keeps(PluginEventHandlerBase):
        def on_container_set_content(self, event):
            kept.append(event.slots)

        def on_set_entity_motion(self, event):
            event.velocity.normalize()

    world.eventregister.register_plugin(Keeps)
    world.bot.eid = 1
    came(world, "container_set_content", window_id=0, state_id=1, slots=[None] * 46, carried=None)
    came(world, "container_set_slot", window_id=0, state_id=1, slot=36, itemstack=stack("dirt"))
    assert kept[0][36] is None
    came(world, "set_entity_motion", eid=1, velocity=Vector(3, 0, 0))
    assert world.bot.bot_object.velocities == Vector(3, 0, 0)


def test_async_handler_is_refused(world, caplog):
    class Async(PluginEventHandlerBase):
        async def on_death(self, event):
            pass

    before = len(world.eventregister.events["on_death"].handlers)
    world.eventregister.register_plugin(Async)
    assert len(world.eventregister.events["on_death"].handlers) == before
    assert "cannot be async" in caplog.text


def test_event(world):
    """Everything that is known, with names. What one plugin does to its event is not seen by the next one."""
    seen = []

    class Changes(PluginEventHandlerBase):
        def on_set_health(self, event):
            seen.append((event.health, event.food, event.saturation))
            event.health = 99

    class Later(Changes):
        pass

    for plugin in (Changes, Later):
        world.eventregister.register_plugin(plugin)
    came(world, "set_health", health=7.5, food=18, saturation=2.0)
    assert seen == [(7.5, 18, 2.0)] * 2


@pytest.mark.parametrize("kind", ["type hint", "built in", "old"])
def test_start_does_not_depend_on_how_a_handler_is_written(world, kind):
    class Listens(PluginEventHandlerBase):
        if kind == "type hint":
            def on_death(self, event: OnlyForTheTypeChecker):  # noqa: F821
                pass
        elif kind == "built in":
            on_death = [].append
        else:
            def on_death(self, one, two):
                pass

    world.eventregister.register_plugin(Listens)
    world.eventregister.fire("on_death")


def test_error_in_a_plugin_does_not_stop_the_others(world):
    calls = []

    class Broken(PluginEventHandlerBase):
        def on_system_chat(self, event):
            raise RuntimeError("broken")

    class Child(Broken):
        def on_system_chat(self, event):
            calls.append(event.message)

    class Inherits(Child):
        pass

    class Static(PluginEventHandlerBase):
        @staticmethod
        def on_system_chat(event):
            raise RuntimeError("broken")

    for plugin in (Broken, Static, Child, Inherits):
        world.eventregister.register_plugin(plugin)
    world.eventregister.fire("on_system_chat", message="hi", overlay=False)
    assert calls == ["hi", "hi"]


def test_attribute_modifiers():
    assert attribute_value("movement_speed", 0.1, []) == 0.1
    assert (attribute_value("movement_speed", 10, [("a", 0.5, 2), ("b", 2, 0), ("c", 0.5, 1), ("d", 0.5, 1)])
            == (12 + 6 + 6) * 1.5)
    assert attribute_value("movement_speed", 0.1, [("slowness", -1.05, 2)]) == 0  # Slowness VII

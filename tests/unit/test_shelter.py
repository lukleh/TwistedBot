"""The hut for the night. The server places and breaks blocks as the official one does."""

import random

import pytest
from builder import fill, find_state
from fakes import said, stack
from test_collecting import DiggingServer, play
from test_danger import field  # noqa: F401, a fixture
from test_using import UsingServer

from twistedbot import living, shelter, wire
from twistedbot.digging import tool_rules
from twistedbot.jobs import Failed, Reason
from twistedbot.utils import Vector

MIDNIGHT, NOON = 18000, 6000


class HutServer(DiggingServer):
    def __init__(self, world):
        super().__init__(world)
        self.using = UsingServer(world)

    def tick(self):
        inventory = self.world.inventory
        for name, body in self.protocol.sent[self.seen:]:
            if name == "player_input":
                self.using.is_sneaking = bool(body[0] & 32)
            elif name == "use_item_on":
                item, before = inventory.held_item, len(self.using.changed)
                self.using.click(wire.Reader(body))
                if len(self.using.changed) > before:
                    slot = inventory.find_item(item.name)
                    inventory.set_slot(0, slot, stack(item.name, item.count - 1) if item.count > 1 else None)
        super().tick()

    def break_block(self, coords, state):
        super().break_block(coords, state)
        if state.name in shelter.MATERIAL and tool_rules(self.world, state, self.world.inventory.held_item)[1]:
            here = self.world.bot.bot_object.position  # they fly a little away from there, at most a block
            x, z = (middle + max(-1, min(1, middle - from_)) for middle, from_ in (
                (coords[0] + 0.5, here.x), (coords[2] + 0.5, here.z)))
            self.drop(state.name, Vector(x, 1.0, z))


@pytest.fixture
def server(field):  # noqa: F811
    field.dimension.name = "overworld"
    field.day_clock.set(MIDNIGHT, 0, 0)
    field.inventory.set_slot(0, 36, stack("oak_planks", 12))
    return HutServer(field)


def order(world, server, name, ticks=1500, **args):
    world.bot.jobs.order(name, **args)
    play(world, server, ticks)
    return world.bot.jobs.history[-1] if world.bot.jobs.history else None


def idle(world, server, ticks):
    """Without the end that play has when there is no order."""
    for _ in range(ticks):
        play(world, server, 1)


def cell(world):
    return world.grid.standing_on(world.bot.bot_object.aabb)


def is_closed(world):
    return shelter.openings(world.grid, cell(world)) == []


def held(world, name="oak_planks"):
    return sum(item.count for _, item in world.inventory.occupied_slots() if item.name == name)


def count(world, name="oak_planks"):
    return sum(world.grid.get_state(x, y, z).name == name
               for x in range(-12, 13) for y in range(1, 6) for z in range(-12, 13))


def test_hut_in_the_open(field, server):  # noqa: F811
    """Eight blocks around the bot, the roof, and one that holds it."""
    assert order(field, server, "take shelter").reason is None
    assert is_closed(field) and count(field) == 10 and held(field) == 2


def test_hut_beside_a_tree(field, server):  # noqa: F811
    """It holds the roof."""
    fill(field.grid, (4, 1, 0), (4, 5, 0), "oak_log")
    assert order(field, server, "take shelter").reason is None
    assert is_closed(field) and count(field) == 7


def test_too_few_blocks(field, server):  # noqa: F811
    """It does not begin a hut that would stay open."""
    field.inventory.set_slot(0, 36, stack("oak_planks", 9))
    outcome = order(field, server, "take shelter")
    assert outcome.reason is Reason.MISSING and "need 10" in outcome.detail and count(field) == 0


def test_not_in_water_or_on_a_slab(field, server):  # noqa: F811
    fill(field.grid, (-48, 0, -48), (47, 0, 47), "oak_slab", type="bottom")
    fill(field.grid, (-48, -1, -48), (47, -1, 47), "stone")
    field.bot.bot_object.set_xyz(0.5, 0.5, 0.5)
    assert order(field, server, "take shelter").reason is Reason.NOT_FOUND and count(field) == 0


def test_comes_out_in_the_morning(field, server):  # noqa: F811
    """With all its blocks."""
    field.bot.jobs.order("stay in shelter")
    play(field, server, 1500)
    assert is_closed(field) and field.bot.jobs.command is not None
    field.day_clock.set(NOON, 0, 0)
    play(field, server, 3000)
    assert field.bot.jobs.history[-1].reason is None and field.bot.hut is None
    assert count(field) == 0 and held(field) == 12


def test_opens_it_in_the_morning_without_an_order(field, server):  # noqa: F811
    order(field, server, "take shelter")
    idle(field, server, 300)
    assert is_closed(field)
    field.day_clock.set(NOON, 0, 0)
    idle(field, server, 1500)
    assert count(field) == 0 and field.bot.hut is None and held(field) == 12


@pytest.mark.parametrize("name,args", [("nothing", {}), ("hold item", {"item_name": "stick"}), ("drop inventory", {})])
def test_opens_it_before_an_order(field, server, name, args):  # noqa: F811
    """Also before one for which the bot does not walk."""
    field.inventory.set_slot(0, 20, stack("stick"))
    order(field, server, "take shelter")
    done = len(field.bot.jobs.history)
    field.bot.jobs.order(name, **args)
    play(field, server, 1500, until=lambda: field.bot.jobs.job and field.bot.jobs.job.order.is_command)
    assert count(field) == 0 and field.bot.hut is None
    assert [outcome.skill for outcome in list(field.bot.jobs.history)[done:]][-1] == "open my hut"


def test_hut_that_is_far_away(field, server):  # noqa: F811
    """The bot has died in the meantime and is elsewhere."""
    order(field, server, "take shelter")
    field.bot.bot_object.set_xyz(20.5, 1, 20.5)
    order(field, server, "nothing", 100)
    assert field.bot.hut is None and count(field) == 10


@pytest.mark.parametrize("name", ["chest", "dirt", "oak_planks"])
def test_somebody_else_has_changed_a_block(field, server, name):  # noqa: F811
    """The bot takes only its own, also when the other one is of the same kind."""
    order(field, server, "take shelter")
    place = list(field.bot.hut.blocks)[2]
    field.grid.change_block(*place.tuple, 0)
    field.grid.change_block(*place.tuple, find_state(name))
    order(field, server, "nothing")
    assert count(field) == (name == "oak_planks") and field.grid.get_state(*place.tuple).name == name


def test_somebody_else_has_placed_it_first(field, server):  # noqa: F811
    """While the bot was turning there."""
    field.bot.jobs.order("take shelter")
    turn, places = field.bot.turn_to_point, []

    def turn_and_place(body, point):
        turn(body, point)
        if not places:
            places.append(shelter.openings(field.grid, cell(field))[0])
            field.grid.change_block(*places[0].tuple, find_state("oak_planks"))
    field.bot.turn_to_point = turn_and_place
    play(field, server, 1500)
    assert is_closed(field) and len(field.bot.hut.blocks) == 9
    order(field, server, "nothing")
    assert count(field) == 1 and field.grid.get_state(*places[0].tuple).name == "oak_planks"


def test_changes_while_it_digs(field, server):  # noqa: F811
    order(field, server, "take shelter")
    field.bot.jobs.order("nothing")
    play(field, server, 1500, until=lambda: server.started)
    place = Vector(*server.started[0])
    field.grid.change_block(*place.tuple, 0)
    field.grid.change_block(*place.tuple, find_state("oak_planks"))
    play(field, server, 1500)
    idle(field, server, 1500)
    assert field.grid.get_state(*place.tuple).name == "oak_planks" and count(field) == 1


@pytest.mark.parametrize("ends", ["stop", "order", "right after a click", "no blocks left"])
def test_nothing_is_left_of_a_hut_that_did_not_get_ready(field, server, ends):  # noqa: F811
    field.bot.jobs.order("take shelter")
    ticks = 0
    while len(server.using.clicks) < 4:
        play(field, server, 1)
        ticks += 1
        assert ticks < 1500
    if ends != "right after a click":
        idle(field, server, 4)
    if ends == "no blocks left":
        field.inventory.set_slot(0, field.inventory.find_item("oak_planks"), None)
    elif ends == "stop":
        field.bot.jobs.stop()
    else:
        field.bot.jobs.order("nothing")
    idle(field, server, 1500)
    assert count(field) == 0 and field.bot.hut is None and field.grid.watches == field.grid.kept == []


def test_the_answer_comes_after_the_end(field, server):  # noqa: F811
    """The block of the last click appears later."""
    field.bot.jobs.order("take shelter")
    late, click = [], server.using.click
    server.using.click = lambda reader: late.append(reader)
    play(field, server, 200, until=lambda: late)
    field.bot.jobs.stop()
    idle(field, server, 20)
    server.using.is_late = True
    click(late[0])
    assert count(field) == 1
    server.using.click = click
    idle(field, server, 500)
    assert count(field) == 0


def test_server_that_does_not_let_it_out(field, server):  # noqa: F811
    """The bot does the order, and tries it again."""
    order(field, server, "take shelter")
    server.allows = False
    field.inventory.set_slot(0, 20, stack("stick"))
    outcome = order(field, server, "hold item", 8000, item_name="stick")
    assert (outcome.skill, outcome.reason) == ("hold item", None) and is_closed(field)
    field.day_clock.set(NOON, 0, 0)
    assert field.bot.hut is not None
    server.allows = True
    idle(field, server, 2500)
    assert count(field) == 0 and field.bot.hut is None


def test_exactly_enough_blocks(field, server):  # noqa: F811
    """Nothing for the support of the roof beside a tree."""
    fill(field.grid, (4, 1, 0), (4, 5, 0), "oak_log")
    field.inventory.set_slot(0, 36, stack("oak_planks", 7))
    assert order(field, server, "take shelter").reason is None and is_closed(field)


def test_takes_stone_last(field, server):  # noqa: F811
    """Without a pickaxe it does not get it back."""
    field.inventory.set_slot(0, 37, stack("cobblestone", 20))
    order(field, server, "take shelter")
    assert count(field) == 10 and count(field, "cobblestone") == 0


def test_server_that_does_not_allow_it(field, server):  # noqa: F811
    server.using.allows = False
    outcome = order(field, server, "take shelter", 4000)
    assert outcome.reason is Reason.BLOCKED and field.bot.jobs.command is None


def test_nothing_is_left_when_the_server_does_not_allow_more(field, server, monkeypatch):  # noqa: F811
    click = server.using.click

    def click_until(reader):
        server.using.allows = len(server.using.clicks) < 4
        click(reader)
    monkeypatch.setattr(server.using, "click", click_until)
    outcome = order(field, server, "take shelter", 4000)
    assert outcome.reason is Reason.BLOCKED and count(field) == 0


def test_not_in_a_pool(field, server):  # noqa: F811
    """It would need the fewest blocks there."""
    fill(field.grid, (0, -1, 0), (0, -1, 0), "stone")
    fill(field.grid, (0, 0, 0), (0, 0, 0), "water")
    field.bot.bot_object.set_xyz(0.5, 0, 0.5)
    assert order(field, server, "take shelter").reason is None
    assert cell(field).y == 1 and is_closed(field)


def test_not_at_an_edge(field, server):  # noqa: F811
    """The wall would have nothing to stand on."""
    fill(field.grid, (1, 0, -48), (47, 0, 47), "air")
    assert order(field, server, "take shelter").reason is None
    assert cell(field).x == -1 and is_closed(field)


def test_every_night(field, server):  # noqa: F811
    """With the same blocks."""
    field.inventory.set_slot(0, 36, stack("oak_planks", 10))
    for _ in range(3):
        field.day_clock.set(MIDNIGHT, 0, 0)
        assert order(field, server, "take shelter").reason is None and is_closed(field)
        field.day_clock.set(NOON, 0, 0)
        idle(field, server, 1500)
        assert held(field) == 10


@pytest.mark.parametrize("name", ["cobblestone", "cobbled_deepslate", "netherrack"])
def test_stone_is_lost_without_a_pickaxe(field, server, name):  # noqa: F811
    field.inventory.set_slot(0, 36, stack(name, 12))
    order(field, server, "take shelter")
    order(field, server, "nothing", 4000)
    assert count(field, name) == 0 and held(field, name) == 2


def build_until(field, server, clicks):  # noqa: F811
    field.bot.jobs.order("take shelter")
    play(field, server, 1500, until=lambda: len(server.using.clicks) >= clicks)
    assert len(server.using.clicks) == clicks


def test_somebody_else_places_after_a_refusal(field, server):  # noqa: F811
    """The server has answered the click and there was nothing. What comes later is not from the bot."""
    server.using.allows = False
    build_until(field, server, 1)
    place = shelter.openings(field.grid, cell(field))[0]
    play(field, server, 2)
    assert field.bot.acknowledged and field.grid.get_state(*place.tuple).is_air
    field.grid.change_block(*place.tuple, find_state("oak_planks"))
    server.using.allows = True
    play(field, server, 1500)
    assert is_closed(field) and held(field) == 3
    order(field, server, "nothing")
    idle(field, server, 1500)
    assert field.grid.get_state(*place.tuple).name == "oak_planks" and count(field) == 1 and held(field) == 12


def reconnect(field, position=(0.5, 1, 0.5), changes=(), missing=()):  # noqa: F811
    """The server sends everything again, also what has changed in the meantime. Some chunks come later."""
    old, slots, protocol, eid = field.grid, field.inventory.slots, field.protocol, field.bot.eid
    field.on_connection_lost()
    field.dimension_change("overworld", 0)
    field.protocol, field.logged_in, field.bot.eid, field.inventory.slots = protocol, True, eid, slots
    for place, name in changes:
        old.chunks[place.x >> 4, place.z >> 4].set(*place.tuple, find_state(name))
    for key, chunk in old.chunks.items():
        if key not in missing:
            field.grid.load_chunk(chunk)
    field.bot.new_location(Vector(*position), Vector(0, 0, 0), 0, 0)
    field.bot.bot_object.on_ground = True
    return old


def test_stays_in_after_a_new_connection(field, server):  # noqa: F811
    """And comes out in the morning, with its blocks."""
    order(field, server, "take shelter")
    reconnect(field)
    idle(field, server, 600)
    assert is_closed(field) and count(field) == 10 and field.bot.hut is not None
    field.day_clock.set(NOON, 0, 0)
    idle(field, server, 1500)
    assert count(field) == 0 and held(field) == 12 and field.bot.hut is None


def test_leaves_what_has_changed_while_it_was_away(field, server):  # noqa: F811
    order(field, server, "take shelter")
    place = list(field.bot.hut.blocks)[2]
    reconnect(field, changes=[(place, "dirt")])
    order(field, server, "nothing")
    idle(field, server, 1500)
    assert field.grid.get_state(*place.tuple).name == "dirt" and count(field) == 0 and held(field) == 11


def test_wall_that_the_server_sends_later(field, server):  # noqa: F811
    """What the bot does not see yet is neither open nor somebody else's."""
    order(field, server, "take shelter")
    old = reconnect(field, missing=[(-1, 0)])
    idle(field, server, 100)
    assert sum(name == "player_action" for name, _ in field.protocol.sent) == 0
    field.grid.load_chunk(old.chunks[-1, 0])
    idle(field, server, 100)
    assert is_closed(field) and count(field) == 10
    field.day_clock.set(NOON, 0, 0)
    idle(field, server, 1500)
    assert count(field) == 0 and field.bot.hut is None


def test_waits_for_the_whole_hut_before_it_opens_it(field, server):  # noqa: F811
    order(field, server, "take shelter")
    old = reconnect(field, missing=[(-1, 0)])
    field.bot.jobs.order("nothing")
    play(field, server, 100)
    assert server.broken == [] and count(field) == 8
    field.grid.load_chunk(old.chunks[-1, 0])
    play(field, server, 1500, until=lambda: field.bot.jobs.job and field.bot.jobs.job.order.is_command)
    assert count(field) == 0 and field.bot.hut is None


def test_chunk_that_the_server_sends_again(field, server):  # noqa: F811
    order(field, server, "take shelter")
    chunk = field.grid.chunks[0, 0]
    field.grid.unload_chunk(0, 0)
    field.grid.load_chunk(chunk)
    field.day_clock.set(NOON, 0, 0)
    idle(field, server, 1500)
    assert count(field) == 0 and field.bot.hut is None


def test_new_connection_while_it_builds(field, server):  # noqa: F811
    """Right after a click, whose answer is lost. The order goes on with the same hut."""
    build_until(field, server, 3)
    server.using.answers = False
    play(field, server, 60, until=lambda: len(server.using.clicks) == 4)
    assert len(field.bot.hut.blocks) == 3 and count(field) == 4
    reconnect(field)
    server.using.answers = True
    play(field, server, 1500)
    assert is_closed(field) and count(field) == 10
    field.day_clock.set(NOON, 0, 0)
    idle(field, server, 1500)
    assert count(field) == 0 and held(field) == 12


def test_says_that_others_have_shut_it_in(field, server):  # noqa: F811
    """It does not dig what is not its own, and the order runs."""
    order(field, server, "take shelter")
    for place in list(field.bot.hut.blocks):
        field.grid.change_block(*place.tuple, 0)
        field.grid.change_block(*place.tuple, find_state("cobblestone"))
    outcome = order(field, server, "hold item", item_name="oak_planks")
    assert outcome.reason is None and server.broken == [] and field.bot.hut is None
    outcome = next(outcome for outcome in field.bot.jobs.history if outcome.skill == "open my hut")
    assert outcome.reason is Reason.BLOCKED and "not mine" in outcome.detail
    assert any("not mine" in text for text in said(field))


def test_second_shelter_when_the_first_does_not_open(field, server):  # noqa: F811
    """It is still the same hut."""
    order(field, server, "take shelter")
    server.allows = False
    assert order(field, server, "take shelter", 4000).reason is None and is_closed(field)
    server.allows = True
    field.day_clock.set(NOON, 0, 0)
    idle(field, server, 3000)
    assert count(field) == 0 and field.bot.hut is None and held(field) == 12


@pytest.mark.parametrize("ends", ["stop", "refused"])
def test_hut_that_is_partly_open_at_night(field, server, ends):  # noqa: F811
    """Nothing keeps the bot safe there any more. It takes away the rest without an order, still at night."""
    field.inventory.set_slot(0, 20, stack("stick"))
    order(field, server, "take shelter")
    field.bot.jobs.order("hold item", item_name="stick")
    play(field, server, 1500, until=lambda: len(server.broken) == 4)
    assert count(field) == 6
    if ends == "stop":
        field.bot.jobs.stop()
    else:
        server.allows = False
        play(field, server, 6000)
        assert field.bot.jobs.command is None and count(field) == 6
        server.allows = True
    idle(field, server, 2500)
    assert count(field) == 0 and field.bot.hut is None and held(field) == 12


@pytest.mark.parametrize("clicks", [6, 10])
def test_pushed_out_of_the_hut(field, server, clicks):  # noqa: F811
    """Also right after the last click. It takes away what it has built, and builds where it is now or there again."""
    build_until(field, server, clicks)
    field.bot.bot_object.set_xyz(3.5, 1, 0.5)
    play(field, server, 4000)
    assert field.bot.jobs.history[-1].reason is None and is_closed(field) and count(field) == 10
    field.day_clock.set(NOON, 0, 0)
    idle(field, server, 1500)
    assert count(field) == 0 and field.bot.hut is None and held(field) == 12


@pytest.mark.parametrize("name", ["dirt", "cobblestone"])
def test_holds_something_else_before_the_click(field, server, name):  # noqa: F811
    """The server has changed it while the bot was turning. The bot places only what it knows about."""
    build_until(field, server, 4)
    field.inventory.set_slot(0, 37, stack(name, 1))
    turn, turns = field.bot.turn_to_point, []

    def turn_and_change(body, point):
        turn(body, point)
        if not turns:
            turns.append(point)
            field.updates.on_set_held_slot(1)
    field.bot.turn_to_point = turn_and_change
    play(field, server, 60, until=lambda: turns)
    play(field, server, 60, until=lambda: len(server.using.clicks) >= 5)
    assert turns and len(server.using.clicks) == 5
    field.bot.jobs.stop()
    idle(field, server, 1500)
    assert count(field) == count(field, name) == 0 and held(field) == 12 and held(field, name) == 1


def test_slides_into_the_cell(field, server, monkeypatch):  # noqa: F811
    """The server places nothing into the bot, so it has to stand in the cell with its whole body."""
    travel, ways = shelter.travel, []

    async def travel_fast(job, cell, **kwargs):
        await travel(job, cell)
        if not ways:
            job.body.velocities = Vector(0, 0, -0.2)
        ways.append(cell)
    monkeypatch.setattr(shelter, "travel", travel_fast)
    assert order(field, server, "take shelter").reason is None
    assert is_closed(field) and count(field) == 10 and len(server.using.clicks) == 10


def test_builds_where_a_danger_has_driven_it(field, server, monkeypatch):  # noqa: F811
    """On the way back through the dark other monsters would only drive it away again."""
    travel, goals = shelter.travel, []

    async def driven_away(job, cell, **kwargs):
        goals.append(cell)
        if len(goals) <= shelter.MAX_ATTEMPTS:  # more often than it tries places that are not good
            job.body.set_xyz(8.5 * len(goals), 1, 0.5)
            job.interruptions += 1
            raise Failed(Reason.NO_PATH, "no path")
        await travel(job, cell, **kwargs)
    monkeypatch.setattr(shelter, "travel", driven_away)
    assert order(field, server, "take shelter").reason is None and is_closed(field)
    assert field.bot.bot_object.position.x > 8 * shelter.MAX_ATTEMPTS - 5


# ---- a room for the bed

def way_out(world, shut=()):
    """Whether something as small as a baby zombie or a spider gets from the bot to the outside: a search through all
    cells without a full block, which does not ask the code that builds the room."""
    start = cell(world)
    seen, waiting = {start}, [start]
    for here in waiting:
        if here.distance(start) > 8:
            return True
        for way in ((1, 0, 0), (-1, 0, 0), (0, 1, 0), (0, -1, 0), (0, 0, 1), (0, 0, -1)):
            there = here.offset(*way)
            if there not in seen and there not in shut and not world.grid.get_state(*there.tuple).is_full:
                seen.add(there)
                waiting.append(there)
    return False


def test_room_in_the_open(field, server):  # noqa: F811
    field.inventory.set_slot(0, 36, stack("oak_planks", 20))
    assert way_out(field)
    assert order(field, server, "take shelter", length=living.ROOM).reason is None
    assert not way_out(field) and count(field) == shelter.BLOCKS_FOR_ROOM and field.bot.hut.is_closed(field)
    assert field.bot.hut.cells[0] == cell(field) and len(field.bot.hut.cells) == 3
    x, y, z = (field.bot.hut.cells[2] + Vector(0, 2, 0)).tuple
    field.grid.change_block(x, y, z, find_state("air"))
    assert way_out(field) and not field.bot.hut.is_closed(field)


def test_too_few_blocks_for_a_room(field, server):  # noqa: F811
    field.inventory.set_slot(0, 36, stack("oak_planks", 19))
    assert order(field, server, "take shelter", length=living.ROOM).reason is Reason.MISSING and count(field) == 0


@pytest.mark.parametrize("seed", range(60))
def test_room_wherever_it_is(field, server, seed):  # noqa: F811
    """Among trees, stones and steps."""
    rand = random.Random(seed)
    for _ in range(25):
        x, z = rand.randint(-9, 9), rand.randint(-9, 9)
        if abs(x) + abs(z) > 1:
            fill(field.grid, (x, 1, z), (x + rand.randint(0, 1), rand.randint(1, 4), z), "stone")
    field.inventory.set_slot(0, 36, stack("oak_planks", 20))
    outcome = order(field, server, "take shelter", length=living.ROOM)
    if outcome.reason is None:
        assert not way_out(field)
        field.day_clock.set(NOON, 0, 0)
        idle(field, server, 3000)
        assert count(field) == 0 and field.bot.hut is None and held(field) == 20
    else:
        assert outcome.reason is Reason.NOT_FOUND and count(field) == 0

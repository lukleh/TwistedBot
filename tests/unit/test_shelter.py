"""The hut for the night. The server places and breaks blocks as the official one does."""

import pytest
from builder import fill, find_state
from fakes import stack
from test_collecting import DiggingServer, play
from test_danger import field  # noqa: F401, a fixture
from test_using import UsingServer

from twistedbot import shelter, wire
from twistedbot.jobs import Reason
from twistedbot.utils import Vector

MIDNIGHT, NOON = 18000, 6000


class HutServer(DiggingServer):
    def __init__(self, world):
        super().__init__(world)
        self.using = UsingServer(world)

    def tick(self):
        inventory = self.world.inventory
        for name, body in self.protocol.sent[self.seen:]:
            if name == "use_item_on":
                item, before = inventory.held_item, len(self.using.clicks)
                self.using.click(wire.Reader(body))
                if len(self.using.clicks) > before and self.using.allows:
                    slot = inventory.find_item(item.name)
                    inventory.set_slot(0, slot, stack(item.name, item.count - 1) if item.count > 1 else None)
        super().tick()

    def break_block(self, coords, state):
        super().break_block(coords, state)
        if state.name in shelter.MATERIAL and "stone" not in state.name:  # that needs a pickaxe
            here = self.world.bot.bot_object.position  # they fly a little away from there
            self.drop(state.name, Vector(coords[0] * 2 + 1 - here.x, 1.0, coords[2] * 2 + 1 - here.z))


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
    assert count(field) == 0 and field.bot.hut is None and field.grid.watches == []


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

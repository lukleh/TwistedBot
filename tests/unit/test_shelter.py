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
        if state.name in shelter.MATERIAL:
            self.drop(state.name, Vector(coords[0] * 2 + 0.5, 1.0, coords[2] * 2 + 0.5))  # they fly a little


@pytest.fixture
def server(field):  # noqa: F811
    field.dimension.name = "overworld"
    field.day_clock.set(MIDNIGHT, 0, 0)
    field.inventory.set_slot(0, 36, stack("oak_planks", 12))
    return HutServer(field)


def order(world, server, name, ticks=1500):
    world.bot.jobs.order(name)
    play(world, server, ticks)
    return world.bot.jobs.history[-1] if world.bot.jobs.history else None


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
    assert field.bot.jobs.history[-1].reason is None and not field.bot.shelter
    assert count(field) == 0 and held(field) == 12


def test_an_order_comes_before_the_morning(field, server):  # noqa: F811
    order(field, server, "take shelter")
    field.bot.jobs.order("nothing")
    play(field, server, 1500)
    assert count(field) == 0 and not field.bot.shelter


def test_stays_in_at_night_without_an_order(field, server):  # noqa: F811
    order(field, server, "take shelter")
    for _ in range(300):
        play(field, server, 1)
    assert is_closed(field)


def test_hut_that_is_far_away(field, server):  # noqa: F811
    """The bot has died in the meantime and is elsewhere."""
    order(field, server, "take shelter")
    field.bot.bot_object.set_xyz(20.5, 1, 20.5)
    order(field, server, "nothing")
    assert not field.bot.shelter and count(field) == 10


def test_somebody_else_has_changed_a_block(field, server):  # noqa: F811
    """The bot takes only its own."""
    order(field, server, "take shelter")
    place = field.bot.shelter[2]
    field.grid.change_block(*place.tuple, find_state("chest"))
    order(field, server, "nothing")
    assert count(field) == 0 and field.grid.get_state(*place.tuple).name == "chest"


def test_server_that_does_not_allow_it(field, server):  # noqa: F811
    server.using.allows = False
    outcome = order(field, server, "take shelter", 4000)
    assert outcome.reason is Reason.BLOCKED and field.bot.jobs.command is None


def test_nothing_is_left_of_a_hut_that_did_not_get_ready(field, server, monkeypatch):  # noqa: F811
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

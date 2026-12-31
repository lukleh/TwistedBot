"""The house that the bot builds and comes back to."""


import pytest
from fakes import stack
from test_collecting import play
from test_danger import field  # noqa: F401, a fixture
from test_shelter import HutServer, way_out

from twistedbot import home, living
from twistedbot.jobs import skill
from twistedbot.utils import Vector

GIVEN = [("oak_planks", 45), ("oak_door", 1), ("crafting_table", 1), ("furnace", 1), ("torch", 5), ("white_bed", 1),
         ("wooden_axe", 1)]


@skill("go home for test", title=lambda world: "go home")
async def go(job):
    await home.go_home(job, job.bot.places.home)


@pytest.fixture
def server(field):  # noqa: F811
    field.dimension.name = "overworld"
    field.day_clock.set(1000, 0, 0)
    for slot, (name, count) in enumerate(GIVEN, 10):
        field.inventory.set_slot(0, slot, stack(name, count))
    return HutServer(field)


def order(world, server, name, ticks=4000, **args):
    world.bot.jobs.order(name, **args)
    play(world, server, ticks)
    return world.bot.jobs.history[-1] if world.bot.jobs.history else None


def doorway(mine):
    return mine.door, mine.door.offset(dy=1)


def feet(world):
    return world.grid.standing_on(world.bot.bot_object.aabb)


def test_builds_it_and_comes_back(field, server):  # noqa: F811
    outcome = order(field, server, home.BUILD)
    assert outcome.reason is None, outcome
    mine = field.bot.places.home
    assert field.grid.get_state(*mine.at(-1, 3).tuple).properties["part"] == "head"
    assert mine.is_whole(field) and home.home_of(field) is mine and field.bot.hut is None
    order(field, server, "go for test 2", coords=mine.at(3, -8))
    assert feet(field) == mine.at(3, -8)
    outcome = order(field, server, "go home for test")
    assert outcome.reason is None, outcome
    assert feet(field) in mine.cells and mine.is_whole(field) and not way_out(field, doorway(mine))


@pytest.mark.parametrize("named", [None, Vector(5, 1, 5)])
def test_a_player_names_another_place_home(field, server, named):  # noqa: F811
    if named:
        field.bot.places.remember(field, "home", named)
    assert order(field, server, home.BUILD).reason is None
    assert field.bot.places.find(field, "home") == (named or field.bot.places.home.entrance)


@skill("go for test 2", title=lambda world, coords: "go")
async def go_to(job, coords):
    from twistedbot.moving import travel
    await travel(job, coords)


@skill("night for test", title=lambda world: "night")
async def night(job):
    await living.spend_night(job)


@pytest.mark.parametrize("right,far", [(3, -8), (-6, 6), (0, -2), (0, 1)])
def test_comes_home_in_the_evening(field, server, right, far):  # noqa: F811
    assert order(field, server, home.BUILD).reason is None
    mine = field.bot.places.home
    order(field, server, "go for test 2", coords=mine.at(right, far))
    field.day_clock.set(12100, 0, 0)
    field.bot.jobs.order("night for test")
    play(field, server, 400)
    assert feet(field) in mine.cells and mine.is_whole(field) and not way_out(field, doorway(mine))
    field.day_clock.set(12600, 0, 0)
    before = len(server.using.clicks)
    play(field, server, 100)
    assert server.using.clicks[before:]


@pytest.mark.parametrize("skill_name,args,gone", [("craft at my table", {"item_name": "chest", "count": 1}, "table"),
                                                  (living.SMELT, {"result": "iron_ingot", "count": 1}, "furnace")])
def test_finds_its_home_damaged(field, server, monkeypatch, skill_name, args, gone):  # noqa: F811
    """From far it cannot see that something is missing. In a run it asked for the table of a home that was no home any
    more, and the whole program ended. What it has with it is used then, or the step fails and the bot goes on."""
    assert order(field, server, home.BUILD).reason is None
    field.inventory.set_slot(0, 30, stack("oak_planks", 40))
    field.inventory.set_slot(0, 31, stack("raw_iron", 1))
    field.inventory.set_slot(0, 32, stack("furnace", 1))
    mine, go_home = field.bot.places.home, living.go_home

    async def finds_it_damaged(job, there):
        await go_home(job, there)
        field.grid.change_block(*getattr(mine, gone).tuple, 0)
    monkeypatch.setattr(living, "go_home", finds_it_damaged)
    outcome = order(field, server, skill_name, ticks=1000, **args)
    assert not mine.is_whole(field)
    assert outcome.skill == skill_name  # it has ended, whatever came of it

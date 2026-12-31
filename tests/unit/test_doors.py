"""Ways through doors, which the bot opens and closes behind it."""

import pytest
from builder import fill, find_state
from test_collecting import play
from test_danger import field  # noqa: F401, a fixture
from test_using import UsingServer

from twistedbot import blocks, gamedata
from twistedbot.jobs import Reason, skill
from twistedbot.moving import travel
from twistedbot.utils import Vector


@skill("go for test", title=lambda world, coords: "go")
async def go(job, coords):
    await travel(job, coords)


@pytest.mark.parametrize("name", [block["name"] for block in gamedata.BLOCKS if block["name"].endswith("_door")])
def test_passage_is_the_open_door(name):
    for facing in ("north", "south", "east", "west"):
        for hinge in ("left", "right"):
            for half in ("lower", "upper"):
                closed, is_open = (blocks.state(find_state(name, facing=facing, hinge=hinge, half=half, open=value,
                                                           powered="false")) for value in ("false", "true"))
                assert closed.passage == (closed.collision if name == "iron_door" else is_open.collision)
                assert closed.collision != is_open.collision and is_open.passage == is_open.collision


def wall_with(field, name, facing, is_open="false"):  # noqa: F811
    """From one end of the land to the other. The door is at x 5, z 3."""
    fill(field.grid, (5, 1, -48), (5, 3, 47), "bedrock")
    for y, half in ((1, "lower"), (2, "upper")):
        fill(field.grid, (5, y, 3), (5, y, 3), name, facing=facing, half=half, open=is_open)


def walk(world, coords, ticks=600, server=None):
    world.bot.jobs.order("go for test", coords=coords)
    play(world, server or UsingServer(world), ticks)
    return world.bot.jobs.history[-1]


@pytest.mark.parametrize("facing", ["east", "west"])
def test_goes_through_and_closes_it(field, facing):  # noqa: F811
    wall_with(field, "oak_door", facing)
    assert walk(field, Vector(10, 1, 0)).reason is None
    assert field.grid.standing_on(field.bot.bot_object.aabb) == Vector(10, 1, 0)
    assert field.grid.get_state(5, 1, 3).is_closed_door and field.grid.get_state(5, 2, 3).is_closed_door


def test_leaves_an_open_door_open(field):  # noqa: F811
    wall_with(field, "oak_door", "east", is_open="true")
    assert walk(field, Vector(10, 1, 0)).reason is None
    assert field.grid.get_state(5, 1, 3).properties["open"] == "true"


def test_not_through_iron(field):  # noqa: F811
    wall_with(field, "iron_door", "east")
    assert walk(field, Vector(10, 1, 0)).reason is Reason.NO_PATH


def test_ends_in_the_door(field):  # noqa: F811
    wall_with(field, "oak_door", "east")
    server = UsingServer(field)
    assert walk(field, Vector(5, 1, 3), server=server).reason is None
    assert walk(field, Vector(10, 1, 3), server=server).reason is None

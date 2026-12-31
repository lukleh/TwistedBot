"""Going where the bot has not been."""

import math

from builder import fill
from test_collecting import DiggingServer, play
from test_danger import field  # noqa: F401, a fixture

from twistedbot.jobs import Reason


def explore(world, ticks=1500):
    world.bot.jobs.order("explore")
    play(world, DiggingServer(world), ticks)
    return world.bot.jobs.history[-1]


def place(world):
    return world.grid.standing_on(world.bot.bot_object.aabb)


def distance(a, b):
    return math.hypot(a.x - b.x, a.z - b.z)


def test_goes_far_and_never_back_to_the_same_place(field):  # noqa: F811
    places = [place(field)]
    for _ in range(4):
        assert explore(field).reason is None
        assert min(distance(place(field), other) for other in places) > 20
        places.append(place(field))


def test_ends_when_it_has_been_everywhere(field):  # noqa: F811
    fill(field.grid, (-6, 1, -6), (14, 2, 6), "stone")
    fill(field.grid, (-5, 1, -5), (13, 2, 5), "air")
    assert explore(field).reason is None and place(field).x == 13
    results = [explore(field).reason for _ in range(4)]
    assert results[-1] is Reason.NO_PATH


def test_does_not_go_down_where_it_could_not_come_back(field):  # noqa: F811
    """All around is two blocks lower."""
    fill(field.grid, (-48, -1, -48), (47, 0, 47), "air")
    fill(field.grid, (-48, -2, -48), (47, -2, 47), "stone")
    fill(field.grid, (-10, 0, -3), (3, 0, 3), "stone")
    assert explore(field).reason is None and place(field).y == 1 and place(field).x == -10


def test_goes_down_stairs(field):  # noqa: F811
    fill(field.grid, (-48, -1, -48), (47, 0, 47), "air")
    fill(field.grid, (-48, -2, -48), (47, -2, 47), "stone")
    fill(field.grid, (-3, 0, -3), (3, 0, 3), "stone")
    fill(field.grid, (4, -1, 0), (4, -1, 0), "stone")
    assert explore(field).reason is None and place(field).y == -1


def test_rather_not_through_water(field):  # noqa: F811
    """On the other side of a lake it would be a little farther."""
    fill(field.grid, (6, 0, -48), (40, 0, 47), "water")
    fill(field.grid, (6, -1, -48), (40, -1, 47), "stone")
    assert explore(field).reason is None and place(field).x < 6
    assert field.grid.get_state(*place(field).tuple).name == "air"


def test_another_dimension_is_new(field):  # noqa: F811
    field.dimension.name = "overworld"
    explore(field)
    field.dimension.name = "the_nether"
    explore(field)
    assert [len(places) for places in field.bot.explored.values()] == [1, 1]

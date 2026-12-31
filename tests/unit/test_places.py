"""Places that the bot knows, and the trails between them."""

import itertools
import random

import pytest
from builder import fill
from fakes import stack
from test_collecting import DiggingServer, play
from test_danger import field  # noqa: F401, a fixture

from twistedbot import places, utils
from twistedbot.jobs import Reason
from twistedbot.utils import Vector


def walk(trails, *corners):
    """Over straight lines between the corners, a block at a time."""
    for a, b in itertools.pairwise(corners):
        length = max(abs(b[0] - a[0]), abs(b[1] - a[1]))
        for i in range(length + 1):
            trails.step(Vector(a[0] + (b[0] - a[0]) * i // length, 64, a[1] + (b[1] - a[1]) * i // length))


def length_of(route):
    return sum(a.distance(b) for a, b in itertools.pairwise(route))


def test_the_way_back():
    trails = places.Trails()
    walk(trails, (0, 0), (100, 0), (100, 100))
    route = trails.route(Vector(100, 64, 100), Vector(0, 64, 0))
    assert route[0].distance(Vector(100, 64, 100)) < 10 and route[-1] == Vector(0, 64, 0)
    assert 180 < length_of(route) < 205 and max(a.distance(b) for a, b in itertools.pairwise(route)) < 20
    assert trails.route(Vector(100, 64, 100), Vector(300, 64, 0)) is None


def test_the_shorter_of_two_ways():
    """Also when the bot has come to its old way from the side, not over the same cells."""
    trails = places.Trails()
    walk(trails, (0, 0), (0, 100), (100, 100), (100, 3), (2, 3))
    assert length_of(trails.route(Vector(100, 64, 0), Vector(0, 64, 0))) < 115


def test_no_way_over_a_teleport():
    trails = places.Trails()
    walk(trails, (0, 0), (40, 0))
    walk(trails, (200, 0), (240, 0))
    assert trails.route(Vector(240, 64, 0), Vector(0, 64, 0)) is None
    walk(trails, (0, 0), (0, 30), (240, 30), (240, 0))
    assert trails.route(Vector(240, 64, 0), Vector(0, 64, 0)) is not None  # now it has walked


def test_another_way_when_one_is_broken():
    trails = places.Trails()
    walk(trails, (0, 0), (100, 0), (100, 40), (0, 40), (0, 0))
    route = trails.route(Vector(100, 64, 0), Vector(0, 64, 0))
    assert length_of(route) < 110
    trails.forget(route[3], route[4])
    assert 170 < length_of(trails.route(Vector(100, 64, 0), Vector(0, 64, 0))) < 260


def test_no_more_points_when_it_walks_the_same_way_again():
    trails, rand = places.Trails(), random.Random(1)
    walk(trails, (0, 0), (60, 0))
    before = len(trails.links)
    for _ in range(20):
        z = rand.randint(-2, 2)
        walk(trails, (0, z), (60, z), (0, z))
    assert len(trails.links) <= before + 4


def test_leaves_out_a_point_that_it_cannot_get_to():
    """Beside a wall another part of the trail can be the nearest."""
    trails = places.Trails()
    walk(trails, (60, 0), (0, 0), (0, 45), (60, 45))
    start, goal = Vector(30, 64, 20), Vector(60, 64, 0)
    assert trails.route(start, goal)[0].z == 0
    closed = {(start, point) for point in trails.links if point.z < 40}
    route = trails.route(start, goal, closed)
    assert route[0].z == 45 and route[-1].distance(goal) < 9 and length_of(route) > 120


# ---- the bot itself

def do(world, skill, ticks=3000, **args):
    world.bot.jobs.order(skill, **args)
    play(world, DiggingServer(world), ticks)
    return world.bot.jobs.history[-1]


def feet(world):
    return world.grid.standing_on(world.bot.bot_object.aabb)


@pytest.fixture
def behind_walls(field):  # noqa: F811
    """A long corridor with turns. The bot has walked through it from its home."""
    fill(field.grid, (-40, 1, -40), (40, 3, 40), "bedrock")
    corners = [(-35, -35), (35, -35), (35, 0), (-35, 0), (-35, 35), (35, 35)]
    for a, b in itertools.pairwise(corners):
        fill(field.grid, (min(a[0], b[0]), 1, min(a[1], b[1])), (max(a[0], b[0]), 3, max(a[1], b[1])), "air")
    trails = field.bot.places.trails_of(field)
    for a, b in itertools.pairwise(corners):
        length = abs(b[0] - a[0]) + abs(b[1] - a[1])
        for i in range(length + 1):
            trails.step(Vector(a[0] + (b[0] - a[0]) * i // length, 1, a[1] + (b[1] - a[1]) * i // length))
    field.bot.places.remember(field, "home", Vector(-35, 1, -35))
    field.bot.bot_object.set_xyz(35.5, 1, 35.5)
    return field


def test_goes_home_over_its_trail(behind_walls):
    outcome = do(behind_walls, "go to place", name="home", ticks=4000)
    assert outcome.reason is None, outcome
    assert feet(behind_walls).distance(Vector(-35, 1, -35)) < 4


def test_says_when_the_only_way_is_closed(behind_walls):
    fill(behind_walls.grid, (0, 1, 0), (1, 3, 0), "bedrock")
    outcome = do(behind_walls, "go to place", name="home", ticks=6000)
    assert outcome.reason is Reason.NO_PATH and behind_walls.bot.jobs.command is None


def test_unknown_place(field):  # noqa: F811
    assert do(field, "go to place", name="mine").reason is Reason.NOT_FOUND


def test_a_place_of_another_dimension(field):  # noqa: F811
    field.bot.places.named["home"] = "the_nether", Vector(3, 1, 3)
    assert do(field, "go to place", name="home").reason is Reason.NOT_FOUND


def test_remembers_the_trail_while_it_walks(field):  # noqa: F811
    server = DiggingServer(field)
    field.bot.jobs.order("explore")
    for _ in range(600):
        field.bot.places.look(field)
        play(field, server, 1)
    assert feet(field).distance(Vector(0, 1, 0)) > 16
    route = field.bot.places.trails_of(field).route(feet(field), Vector(0, 1, 0))
    assert route and route[-1].distance(Vector(0, 1, 0)) < 2


def test_fetches_its_things(field):  # noqa: F811
    server = DiggingServer(field)
    drops = [server.drop("oak_log", Vector(20.5 + i, 1, 3.5)) for i in range(3)]
    walk_there = field.bot.places.trails_of(field)
    for x in range(21):
        walk_there.step(Vector(x, 1, 0))
    field.bot.places.remember(field, places.DIED, Vector(20, 1, 3))
    field.bot.jobs.order("fetch my things")
    play(field, server, 1500)
    assert field.bot.jobs.history[-1].reason is None and drops is not None
    assert not [e for e in field.entities.near(Vector(20, 1, 3), 8) if e.name == "item"]
    assert field.bot.places.find(field, places.DIED) is None


def test_remembers_where_it_died_only_with_things(field, monkeypatch):  # noqa: F811
    monkeypatch.setattr(utils, "do_later", lambda *args: None)
    field.bot.on_death()
    assert field.bot.places.find(field, places.DIED) is None
    field.bot.i_am_dead = False
    field.inventory.set_slot(0, 20, stack("torch", 3))
    field.bot.places.look(field)
    field.inventory.set_slot(0, 20, None)  # the server does this first
    field.game_ticks += 5
    field.bot.on_death()
    assert field.bot.places.find(field, places.DIED) == Vector(0, 1, 0)

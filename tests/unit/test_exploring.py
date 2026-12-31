"""Going where the bot has not been."""

import math

import pytest
from builder import fill
from test_collecting import DiggingServer, play
from test_danger import field  # noqa: F401, a fixture

from twistedbot import exploring, jobs, leaves
from twistedbot.jobs import Failed, Reason
from twistedbot.utils import Vector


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
        assert min(distance(place(field), other) for other in places) > 16
        places.append(place(field))


@pytest.mark.parametrize("dx,dz", [(1, 0), (-1, 0), (0, 1), (0, -1)])
def test_goes_on_outwards(field, dx, dz):  # noqa: F811
    """On open ground it had gone 150 blocks in one direction, and then in a circle back to where it had begun."""
    here = place(field)
    field.bot.explored["overworld"] = [here.offset(-dx * far, 0, -dz * far) for far in range(0, 150, 8)]
    field.bot.seen["overworld"] = {(x - dx * back, z - dz * back) for x, z in field.grid.chunks for back in range(10)}
    assert explore(field).reason is None
    there = place(field)
    assert (there.x - here.x) * dx + (there.z - here.z) * dz > 25


@pytest.mark.parametrize("side", [1, -1])
def test_goes_where_it_has_not_seen_the_land(field, side):  # noqa: F811
    """The bot sees farther than it walks. On this side it was in no place, but it saw all from the others."""
    chunks = field.grid.chunks
    field.bot.seen["overworld"] = {(x + side * far, z) for x, z in chunks for far in range(10)}
    assert explore(field).reason is None
    assert (place(field).x - 0.5) * side < -10


def test_goes_round_again_when_it_has_been_everywhere(field):  # noqa: F811
    """Trees grow and animals come. It had stopped looking for good."""
    fill(field.grid, (-6, 1, -6), (14, 2, 6), "stone")
    fill(field.grid, (-5, 1, -5), (13, 2, 5), "air")
    assert explore(field).reason is None and place(field).x == 13
    results = [explore(field).reason for _ in range(6)]
    assert results == [None] * 6 and len(field.bot.explored["overworld"]) < 20


def test_ends_when_there_is_nowhere_to_go(field):  # noqa: F811
    fill(field.grid, (-3, 1, -3), (3, 2, 3), "stone_bricks")
    fill(field.grid, (-2, 1, -2), (2, 2, 2), "air")
    assert explore(field).reason is Reason.NO_PATH


def test_digs_itself_out_of_a_pit_when_it_lives_alone(field, monkeypatch):  # noqa: F811
    monkeypatch.setattr(leaves, "is_alone", lambda world: True)
    fill(field.grid, (-30, 1, -30), (30, 2, 30), "dirt")
    fill(field.grid, (-2, 1, -2), (2, 2, 2), "air")
    assert explore(field).reason is None and place(field).y == 3


@pytest.mark.parametrize("deep", [False, True])
def test_digs_itself_out_of_its_own_tunnel(field, monkeypatch, deep):  # noqa: F811
    """Stairs of thirteen steps, closed at the top with what it does not know as its own any more. It went up and down in
    them for ever."""
    for module in (leaves, exploring):
        monkeypatch.setattr(module, "is_alone", lambda world: True)
    fill(field.grid, (-48, -16, -48), (47, 0, 47), "stone")
    for i in range(13):
        fill(field.grid, (i, -2 - i, 0), (i, -i if i else -1, 0), "air")
    fill(field.grid, (0, 0, 0), (0, 0, 0), "oak_planks")
    here = Vector(12, -14, 0) if deep else Vector(0, -2, 0)
    field.bot.bot_object.set_xyz(here.x + 0.5, here.y, 0.5)
    field.bot.explored["overworld"] = [Vector(0, -2, 0), Vector(12, -14, 0), Vector(6, -8, 0)]
    assert explore(field, 3000).reason is None and place(field).y == 1
    assert field.grid.get_state(0, 0, 0).name == "oak_planks"


def test_does_not_go_down_where_it_could_not_come_back(field):  # noqa: F811
    """All around is two blocks lower."""
    fill(field.grid, (-48, -1, -48), (47, 0, 47), "air")
    fill(field.grid, (-48, -2, -48), (47, -2, 47), "stone")
    fill(field.grid, (-10, 0, -3), (3, 0, 3), "stone")
    assert explore(field).reason is None and place(field).y == 1 and place(field).x == -10


def test_jumps_down_when_there_is_nothing_else(field):  # noqa: F811
    """From a treetop, for example. Not deeper than what does not hurt."""
    fill(field.grid, (-48, -8, -48), (47, 0, 47), "air")
    fill(field.grid, (-48, -8, -48), (0, -8, 47), "stone")
    fill(field.grid, (1, -3, -48), (47, -3, 47), "stone")
    fill(field.grid, (-3, 0, -3), (3, 0, 3), "oak_leaves")
    assert explore(field).reason is None and place(field).y == -2


def test_goes_down_stairs(field):  # noqa: F811
    fill(field.grid, (-48, -1, -48), (47, 0, 47), "air")
    fill(field.grid, (-48, -2, -48), (47, -2, 47), "stone")
    fill(field.grid, (-3, 0, -3), (3, 0, 3), "stone")
    fill(field.grid, (4, -1, 0), (4, -1, 0), "stone")
    assert explore(field).reason is None and place(field).y == -1


def test_does_not_stay_in_water(field):  # noqa: F811
    """An island with a lake all around."""
    fill(field.grid, (-48, 0, -48), (47, 0, 47), "water")
    fill(field.grid, (-48, -1, -48), (47, -1, 47), "stone")
    fill(field.grid, (-10, 0, -10), (12, 0, 10), "stone")
    assert explore(field).reason is None and place(field).y == 1


def corridor(world, start, end):
    fill(world.grid, (start - 1, 1, -1), (end + 1, 2, 1), "stone")
    fill(world.grid, (start, 1, 0), (end, 2, 0), "air")


def test_another_side_when_it_did_not_get_there(field, monkeypatch):  # noqa: F811
    """Not only another place on the same side."""
    corridor(field, -9, 30)
    goals = []

    async def walk(job, path, avoid):
        goals.append(path[-1])
        raise Failed(Reason.STUCK, "stuck")
    monkeypatch.setattr(exploring, "walk", walk)
    assert explore(field).reason is explore(field).reason is Reason.STUCK
    assert [goal.x for goal in goals] == [30, -9]


def test_another_side_when_it_has_come_back(field):  # noqa: F811
    corridor(field, -10, 13)
    assert explore(field).reason is None and place(field).x == 13
    field.bot.bot_object.set_xyz(0.5, 1, 0.5)
    assert explore(field).reason is None and place(field).x == -10


def test_takes_the_stairs(field):  # noqa: F811
    """A jump down would be shorter, but the bot could not come back that way."""
    fill(field.grid, (-48, -1, -48), (47, 0, 47), "air")
    fill(field.grid, (3, -2, -3), (17, -2, 3), "stone")
    fill(field.grid, (-2, 0, -3), (2, 0, 3), "stone")
    fill(field.grid, (3, -1, 3), (3, -1, 3), "stone")
    field.bot.jobs.order("explore")
    seen, server = set(), DiggingServer(field)
    for _ in range(600):
        play(field, server, 1)
        seen.add(place(field))
    assert place(field).y == -1 and Vector(3, 0, 3) in seen


def test_does_not_end_on_a_ladder(field):  # noqa: F811
    """There is nothing under it."""
    fill(field.grid, (-48, -8, -48), (47, 0, 47), "air")
    fill(field.grid, (0, 0, 0), (7, 0, 0), "stone")
    fill(field.grid, (9, 0, 0), (9, 9, 0), "stone")
    fill(field.grid, (8, 1, 0), (8, 4, 0), "ladder", facing="west")
    assert explore(field).reason is Reason.NO_PATH and place(field).x == 0


def test_goes_on_after_a_danger(field, monkeypatch):  # noqa: F811
    """Which has moved the bot."""
    walk, walks = exploring.walk, []

    async def interrupted(job, path, avoid):
        walks.append(path)
        if len(walks) == 1:
            field.bot.bot_object.set_xyz(5.5, 1, 5.5)
            job.interruptions += 1
        await walk(job, path, avoid)
    monkeypatch.setattr(exploring, "walk", interrupted)
    assert explore(field).reason is None and len(walks) == 2
    assert distance(place(field), Vector(0, 1, 0)) > 20


def moved_while_it_searches(world, monkeypatch, *positions):
    """A danger does it, each time that others get a chance to run."""
    moves = iter(positions)

    async def pause(job):
        if position := next(moves, None):
            world.bot.bot_object.set_xyz(*position)
            job.interruptions += 1
            await job.tick()
    monkeypatch.setattr(jobs.Job, "pause", pause)


def test_searches_again_when_a_danger_came_during_the_search(field, monkeypatch):  # noqa: F811
    """The bot is on a platform two blocks high now. The way down is over the stair, not to where the bot was."""
    fill(field.grid, (-12, 1, 1), (12, 2, 4), "stone")
    fill(field.grid, (1, 1, 0), (1, 1, 0), "stone")
    moved_while_it_searches(field, monkeypatch, (0.5, 3, 1.5))
    field.bot.jobs.order("explore")
    server, heights = DiggingServer(field), []
    for _ in range(1500):
        play(field, server, 1)
        if field.bot.bot_object.on_ground:
            heights.append(field.bot.bot_object.position.y)
        if field.bot.jobs.command is None:
            break
    assert field.bot.jobs.history[-1].reason is None and distance(place(field), Vector(0, 1, 1)) > 20
    assert 3 in heights and max(a - b for a, b in zip(heights, heights[1:], strict=False)) <= 1


@pytest.mark.parametrize("position", [(5.5, 1, 0.5), (5.5, 4, 5.5)])
def test_goes_from_where_a_danger_has_left_it(field, monkeypatch, position):  # noqa: F811
    """Too far for the old way, or still in the air."""
    moved_while_it_searches(field, monkeypatch, position)
    assert explore(field).reason is None and distance(place(field), Vector(5, 1, 0)) > 20


def test_is_not_closed_in_any_more(field, monkeypatch):  # noqa: F811
    """There was no way from the old place, but the bot is outside now."""
    corridor(field, -3, 3)
    monkeypatch.setattr(exploring, "CELLS_AT_ONCE", 1)
    moved_while_it_searches(field, monkeypatch, (0.5, 1, 5.5))
    assert explore(field).reason is None and distance(place(field), Vector(0, 1, 5)) > 20


def test_ends_when_something_moves_it_all_the_time(field, monkeypatch):  # noqa: F811
    moved_while_it_searches(field, monkeypatch, *((x % 7 + 0.5, 1, 0.5) for x in range(1000)))
    monkeypatch.setattr(exploring, "MAX_CELLS", 100)
    monkeypatch.setattr(exploring, "MIN_GAIN", 3)
    result = explore(field, 3000)
    assert result.reason is Reason.STUCK and result.detail


def flood_on_the_way(world, *parts):
    """The end of the corridor to which the bot goes, when it is not there yet, and maybe more."""
    world.bot.jobs.order("explore")
    server = DiggingServer(world)
    play(world, server, 1500, until=lambda: place(world) and place(world).x > 4)
    assert place(world).x == 5
    for start, end in parts:
        fill(world.grid, (start, 1, 0), (end, 1, 0), "water")
    play(world, server, 1500)
    return world.bot.jobs.history[-1]


def test_goes_elsewhere_when_the_place_is_flooded(field):  # noqa: F811
    corridor(field, -10, 13)
    assert flood_on_the_way(field, (13, 13)).reason is None
    assert place(field).x == -10


def test_goes_back_when_the_place_is_flooded(field):  # noqa: F811
    """It has been near the other side, but that is better than to stay in the water."""
    corridor(field, -2, 13)
    assert flood_on_the_way(field, (13, 13)).reason is None
    assert place(field).x == -2


def test_does_not_stay_in_the_water_when_all_that_is_dry_is_near(field):  # noqa: F811
    """It swims a leg, and comes out where it is dry."""
    corridor(field, -2, 13)
    result = flood_on_the_way(field, (13, 13), (-2, 5))
    assert result.reason is None and 5 < place(field).x < 13


def test_another_dimension_is_new(field):  # noqa: F811
    corridor(field, -10, 13)
    ends = []
    for name in "overworld", "the_nether":
        field.dimension.name = name
        field.bot.bot_object.set_xyz(0.5, 1, 0.5)
        explore(field)
        ends.append(place(field).x)
    assert ends == [13, 13]


def test_eats_before_it_goes(field, monkeypatch):  # noqa: F811
    eaten = []

    async def eat(job):
        eaten.append(place(field))
    monkeypatch.setattr(jobs, "NEEDS", [lambda world: eat if not eaten else None])
    assert explore(field).reason is None and eaten == [Vector(0, 1, 0)]


@pytest.mark.parametrize("has_land", [True, False])
def test_swims_when_there_is_only_the_sea(field, has_land):  # noqa: F811
    """From an iceberg that it knows. The sea is deep, and land is farther away than one leg."""
    fill(field.grid, (-48, -8, -48), (47, 0, 47), "water")
    fill(field.grid, (-46, -8, -46), (-40, 0, -40), "packed_ice")
    if has_land:
        fill(field.grid, (30, -8, 30), (47, 0, 47), "stone")
    field.bot.bot_object.set_xyz(-43.5, 1, -43.5)
    field.bot.jobs.order("explore")
    play(field, DiggingServer(field), 2500 if has_land else 800)
    here = place(field)
    if has_land:
        assert field.bot.jobs.history[-1].reason is None and here.x >= 30 and here.z >= 30 and here.y == 1
    else:
        assert distance(here, Vector(-43, 1, -43)) > 20

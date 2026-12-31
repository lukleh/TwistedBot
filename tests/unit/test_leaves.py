"""The bot in the leaves of a tree. Places from real runs, and what it must not cut."""

import pytest
from builder import fill
from fakes import LEAVES
from test_collecting import play, server  # noqa: F401, a fixture

from twistedbot import leaves, moving
from twistedbot.jobs import Failed, Reason, skill
from twistedbot.utils import Vector

GROWN, PLACED = LEAVES, {**LEAVES, "persistent": "true"}


@skill("walk for the test", title=lambda world, coords: f"walk to {coords}")
async def go(job, coords):
    await moving.travel(job, coords)


def walk(world, server, coords, ticks=2000):  # noqa: F811
    world.bot.jobs.order("walk for the test", coords=Vector(*coords))
    play(world, server, ticks)
    assert world.bot.jobs.command is None, "it has not ended"
    return world.bot.jobs.history[-1].reason


def put(world, *coords):
    world.bot.bot_object.set_xyz(coords[0] + 0.5, coords[1], coords[2] + 0.5)


def place(world):
    return world.grid.standing_on(world.bot.bot_object.aabb).tuple


def count(world, name="oak_leaves"):
    return sum(world.grid.get_state(x, y, z).name == name
               for x in range(-9, 10) for y in range(1, 12) for z in range(-9, 10))


def crown(world, kind=GROWN):
    """The bot is where the log was, with leaves on all sides and over it."""
    fill(world.grid, (-2, 2, -2), (2, 3, 2), "oak_leaves", **kind)
    fill(world.grid, (-1, 4, -1), (1, 4, 1), "oak_leaves", **kind)
    fill(world.grid, (0, 1, 0), (0, 1, 0), "oak_log", axis="y")
    fill(world.grid, (0, 2, 0), (0, 3, 0), "air")
    put(world, 0, 2, 0)


def test_gets_out_of_a_crown(world, server):  # noqa: F811
    crown(world)
    before = count(world)
    assert walk(world, server, (7, 1, 0)) is None and place(world) == (7, 1, 0)
    assert before - count(world) == 3  # it gets out over the top, because under the leaves there is only one block free


@pytest.mark.parametrize("comes_back", [False, True])
def test_goes_on_when_leaves_have_gone_away_on_their_own(world, server, monkeypatch, comes_back):  # noqa: F811
    crown(world)
    real, gone = leaves.dig, []

    async def dig(job, coords, point):
        if not gone:
            gone.append(coords)
            if not comes_back:
                fill(world.grid, coords.tuple, coords.tuple, "air")
            raise Failed(Reason.MOVED, "I do not see it any more")
        await real(job, coords, point)
    monkeypatch.setattr(leaves, "dig", dig)
    assert walk(world, server, (7, 1, 0)) is None and place(world) == (7, 1, 0) and gone


def test_does_not_cut_what_somebody_has_placed(world, server):  # noqa: F811
    crown(world, PLACED)
    before = count(world)
    assert walk(world, server, (7, 1, 0)) is Reason.NO_PATH and place(world) == (0, 2, 0)
    assert count(world) == before


def test_gets_down_from_the_top(world, server):  # noqa: F811
    """It is too high to jump."""
    fill(world.grid, (-2, 5, -2), (2, 6, 2), "oak_leaves", **GROWN)
    fill(world.grid, (0, 1, 0), (0, 5, 0), "oak_log", axis="y")
    put(world, 1, 7, 0)
    assert walk(world, server, (7, 1, 0)) is Reason.NO_PATH  # from under the leaves it is still too high
    assert place(world)[1] == 7
    fill(world.grid, (1, 1, 1), (1, 2, 1), "stone")
    world.bot.unmet.clear()
    assert walk(world, server, (7, 1, 0)) is None and place(world) == (7, 1, 0)


def bare_trunk(world, is_known=True):
    """The leaves have gone while the bot was on the top."""
    fill(world.grid, (0, 1, 0), (0, 6, 0), "oak_log", axis="y")
    logs = {coords: world.grid.get_state(*coords.tuple) for coords in (Vector(0, y, 0) for y in range(1, 7))}
    if is_known:
        leaves.remember_tree(world, logs)
    put(world, 0, 7, 0)


def test_gets_down_from_a_bare_trunk(world, server):  # noqa: F811
    bare_trunk(world)
    assert walk(world, server, (7, 1, 0)) is None and place(world) == (7, 1, 0)
    assert 2 <= 6 - count(world, "oak_log") <= 4  # the rest is low enough to jump


@pytest.mark.parametrize("why", ["it was no tree", "another log is there now", "it holds a torch", "elsewhere"])
def test_leaves_a_pillar_that_is_not_known_as_a_tree(world, server, why):  # noqa: F811
    bare_trunk(world, is_known=why != "it was no tree")
    if why == "another log is there now":
        fill(world.grid, (0, 6, 0), (0, 6, 0), "oak_log", axis="x")
    elif why == "it holds a torch":
        fill(world.grid, (1, 6, 0), (1, 6, 0), "wall_torch", facing="east")
    elif why == "elsewhere":
        world.bot.tree_logs["the_nether"] = world.bot.tree_logs.pop(world.dimension.name)
    assert walk(world, server, (7, 1, 0)) is Reason.NO_PATH and count(world, "oak_log") == 6


def test_does_not_cut_when_there_is_a_way(world, server):  # noqa: F811
    crown(world)
    before = count(world)
    fill(world.grid, (1, 2, 0), (2, 3, 0), "air")
    assert walk(world, server, (7, 1, 0)) is None and count(world) == before - 4


def test_does_not_cut_when_only_the_goal_is_closed_in(world, server):  # noqa: F811
    fill(world.grid, (6, 1, -1), (8, 3, 1), "oak_leaves", **GROWN)
    fill(world.grid, (7, 1, 0), (7, 2, 0), "air")
    before = count(world)
    assert walk(world, server, (7, 1, 0)) is Reason.NO_PATH and count(world) == before


@pytest.mark.parametrize("harm", ["lava", "fire"])
def test_does_not_cut_into_harm(world, server, harm):  # noqa: F811
    crown(world)
    for x, z in ((1, 0), (-1, 0), (0, 1)):
        fill(world.grid, (x, 2, z), (x, 3, z), harm)
    assert walk(world, server, (7, 1, 0)) is None  # by the fourth side


def test_a_closed_room_has_no_way_out(world, server):  # noqa: F811
    fill(world.grid, (-2, 1, -2), (2, 3, 2), "stone")
    fill(world.grid, (-1, 1, -1), (1, 2, 1), "air")
    assert walk(world, server, (7, 1, 0)) is Reason.NO_PATH and world.bot.unmet[leaves.caught] > 0


def test_does_not_cut_when_the_way_is_free_by_now(world, server):  # noqa: F811
    crown(world)
    fill(world.grid, (1, 2, 0), (2, 3, 0), "air")
    before = count(world)
    world.bot.no_way_from = Vector(0, 2, 0)
    assert walk(world, server, (7, 1, 0)) is None and count(world) == before
    assert leaves.caught not in world.bot.unmet


def walls(world, height=4):
    """A hole in the stone, the bot at its bottom."""
    fill(world.grid, (-4, 1, -4), (4, height, 4), "stone")
    fill(world.grid, (0, 1, 0), (0, height, 0), "air")
    put(world, 0, 1, 0)


@pytest.mark.parametrize("side", [1, -1])
def test_goes_where_there_is_less_to_cut(world, server, side):  # noqa: F811
    """On one side three leaves in a row, on the other one two on a way that is longer by a step."""
    walls(world)
    fill(world.grid, (-4, 1, 0), (4, 2, 0), "air")
    for x in side, 4 * side, -side, -2 * side, -3 * side:
        fill(world.grid, (x, 1, 0), (x, 2, 0), "oak_leaves", **GROWN)
    before = count(world)
    assert walk(world, server, (7, 1, 0)) is None and before - count(world) == 4


def test_climbs_up_through_the_leaves(world, server):  # noqa: F811
    walls(world, height=1)
    fill(world.grid, (-1, 2, -1), (1, 3, 1), "oak_leaves", **GROWN)
    fill(world.grid, (0, 2, 0), (0, 2, 0), "air")
    steps = dict(leaves.steps_from(world, Vector(0, 1, 0)))
    assert Vector(0, 3, 0) in steps[Vector(1, 2, 0)]  # otherwise it could not jump
    assert walk(world, server, (7, 1, 0)) is None


def test_goes_on_from_one_hollow_to_the_next(world, server):  # noqa: F811
    walls(world)
    fill(world.grid, (1, 1, 0), (5, 2, 0), "air")
    for x in (1, 4):
        fill(world.grid, (x, 1, 0), (x, 2, 0), "oak_leaves", **GROWN)
    assert walk(world, server, (7, 1, 0)) is None and count(world) == 0


def test_a_fence_is_no_way_out(world, server):  # noqa: F811
    """It is too high to jump on it."""
    walls(world, height=5)
    fill(world.grid, (-4, 1, 0), (4, 2, 0), "air")
    fill(world.grid, (-3, 1, 0), (-3, 1, 0), "oak_fence", east="true", west="true")
    fill(world.grid, (-4, 3, 0), (-1, 3, 0), "air")
    fill(world.grid, (2, 1, 0), (2, 2, 0), "oak_leaves", **GROWN)
    assert walk(world, server, (7, 1, 0)) is None and count(world) == 0


def test_does_not_fall_on_magma(world, server):  # noqa: F811
    walls(world)
    fill(world.grid, (0, 0, 0), (0, 0, 0), "magma_block")
    fill(world.grid, (1, 1, 0), (4, 2, 0), "air")
    fill(world.grid, (0, 3, 0), (0, 3, 0), "oak_leaves", **GROWN)
    fill(world.grid, (0, 5, 0), (0, 8, 0), "air")
    put(world, 0, 4, 0)
    assert walk(world, server, (7, 1, 0)) is Reason.NO_PATH and place(world) == (0, 4, 0)


@pytest.mark.parametrize("block,properties", [("lava", {}), ("wall_torch", {"facing": "south"})])
def test_does_not_cut_what_holds_something(world, server, block, properties):  # noqa: F811
    walls(world)
    fill(world.grid, (1, 1, 0), (1, 2, 0), "oak_leaves", **GROWN)
    fill(world.grid, (2, 1, 0), (4, 2, 0), "air")
    fill(world.grid, (1, 2, 1), (1, 2, 1), block, **properties)
    assert walk(world, server, (7, 1, 0)) is Reason.NO_PATH and count(world) == 2


def pit(world, wall="dirt", size=1):
    """In the ground, two blocks deep."""
    fill(world.grid, (-9, 1, -9), (9, 2, 9), wall)
    fill(world.grid, (-size, 1, -size), (size, 2, size), "air")
    put(world, 0, 1, 0)


@pytest.fixture
def alone(monkeypatch):
    monkeypatch.setattr(leaves, "is_alone", lambda world: True)


def test_digs_itself_out_of_a_pit_when_it_lives_alone(world, server, alone):  # noqa: F811
    pit(world)
    before = count(world, "dirt")
    assert walk(world, server, (7, 3, 0)) is None and place(world) == (7, 3, 0)
    assert 1 <= before - count(world, "dirt") <= 2


def test_does_not_dig_with_a_commander(world, server):  # noqa: F811
    pit(world)
    before = count(world, "dirt")
    assert walk(world, server, (7, 3, 0)) is Reason.NO_PATH and count(world, "dirt") == before


@pytest.mark.parametrize("wall", ["stone_bricks", "oak_planks", "gravel", "bedrock"])
def test_does_not_dig_through_what_somebody_has_built_or_what_falls(world, server, alone, wall):  # noqa: F811
    pit(world, wall)
    before = count(world, wall)
    assert walk(world, server, (7, 3, 0)) is Reason.NO_PATH and count(world, wall) == before


@pytest.mark.parametrize("name", ["water", "lava", "gravel"])
def test_does_not_let_anything_in_when_it_digs(world, server, alone, name):  # noqa: F811
    pit(world)
    fill(world.grid, (-9, 3, -9), (9, 3, 9), name)
    fill(world.grid, (-1, 3, -1), (1, 3, 1), "air")
    before = count(world, "dirt")
    assert walk(world, server, (7, 4, 0), 400) is Reason.NO_PATH and count(world, "dirt") == before


@pytest.mark.parametrize("block,comes_down", [("packed_ice", True), ("red_terracotta", True), ("netherrack", True),
                                              ("ice", False), ("quartz_block", False)])
def test_digs_itself_down_from_a_spike(world, server, alone, block, comes_down):  # noqa: F811
    """Seven blocks high, with nothing beside it. It would be there for ever."""
    fill(world.grid, (0, 1, 0), (0, 7, 0), block)
    world.bot.bot_object.set_xyz(0.5, 8, 0.5)
    before = count(world, block)
    reason = walk(world, server, (6, 1, 0))
    assert (reason is None) is comes_down
    assert (count(world, block) < before) is comes_down

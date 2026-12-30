"""Fire, lava and water without air. The bot moves by the physics that is compared with the official game."""

import pytest
from builder import fill
from test_danger import field, mob, run  # noqa: F401, a fixture

from twistedbot import hazards
from twistedbot.jobs import Reason
from twistedbot.utils import Vector


def hurt(world, ticks):
    """How much harm it touches until it is out for good."""
    total = 0
    for _ in range(ticks):
        run(world, 1)
        total += hazards.harm_at(world, world.bot.bot_object)
    assert hazards.harm_at(world, world.bot.bot_object) == 0
    return total


def pool(grid, size, fluid="lava", depth=1):
    fill(grid, (-size, 1 - depth, -size), (size, 0, size), fluid)
    fill(grid, (-size - 1, -depth, -size - 1), (size + 1, -depth, size + 1), "stone")


@pytest.mark.parametrize("name", ["fire", "soul_fire", "sweet_berry_bush"])
def test_steps_out_of_the_fire(field, name):  # noqa: F811
    fill(field.grid, (0, 1, 0), (0, 1, 0), name, **({"age": "3"} if name == "sweet_berry_bush" else {}))
    assert hurt(field, 60) <= 12


def test_does_not_step_from_one_fire_to_another(field):  # noqa: F811
    """Only one side is free."""
    fill(field.grid, (-3, 1, -3), (3, 1, 3), "fire")
    fill(field.grid, (-4, 1, 0), (-1, 1, 0), "air")
    assert hurt(field, 60) <= 12 and field.bot.bot_object.x < 0


@pytest.mark.parametrize("size,limit", [(0, 80), (1, 130), (2, 220)])
def test_gets_out_of_lava(field, size, limit):  # noqa: F811
    """20 health is 50 ticks in it, which are 200 here. Nobody moves faster in it than one block in 25 ticks."""
    pool(field.grid, size)
    assert hurt(field, 120) <= limit


def test_gets_out_of_deep_lava(field):  # noqa: F811
    pool(field.grid, 1, depth=3)
    field.bot.bot_object.set_xyz(0.5, -1, 0.5)
    assert hurt(field, 200) <= 200


def test_does_not_jump_from_the_fire_into_an_abyss(field):  # noqa: F811
    fill(field.grid, (-48, -8, -48), (47, 0, 47), "air")
    fill(field.grid, (-2, 0, 0), (0, 0, 0), "stone")
    fill(field.grid, (0, 1, 0), (0, 1, 0), "fire")
    assert hurt(field, 60) <= 20 and field.bot.bot_object.y == 1


def pillar(world, gap):
    """Fire on it, an abyss around, and another place to stand beyond the gap."""
    fill(world.grid, (-48, -8, -48), (47, 0, 47), "air")
    fill(world.grid, (0, 0, 0), (0, 0, 0), "netherrack")
    fill(world.grid, (0, 1, 0), (0, 1, 0), "fire")
    if gap:
        fill(world.grid, (gap + 1, 0, -3), (gap + 6, 0, 3), "stone")


@pytest.mark.parametrize("gap", [None, 2, 4, 8])
def test_hits_out_the_fire_when_there_is_an_abyss_on_every_side(field, gap):  # noqa: F811
    pillar(field, gap)
    seen = len(field.protocol.sent)
    for _ in range(60):
        run(field, 1)
        if any(name == "player_action" for name, _ in field.protocol.sent[seen:]):
            fill(field.grid, (0, 1, 0), (0, 1, 0), "air")  # the server does that at once
    assert field.bot.bot_object.y == 1 and hazards.harm_at(field, field.bot.bot_object) == 0
    assert field.bot.jobs.urgent is None


def test_stays_when_it_cannot_hit_it(field):  # noqa: F811
    """A campfire is not gone with one blow, and it hurts less than the fall."""
    pillar(field, 5)
    fill(field.grid, (0, 1, 0), (0, 1, 0), "campfire")
    run(field, 60)
    assert field.bot.bot_object.y > 0 and not field.bot.jobs.history  # it looks again, without a new job each time


def test_ends_in_open_water(field):  # noqa: F811
    """It does not swim on, the next danger or the order comes then."""
    fill(field.grid, (-48, -8, -48), (47, 0, 47), "water")
    fill(field.grid, (0, 0, 0), (0, 0, 0), "netherrack")
    fill(field.grid, (0, 1, 0), (0, 1, 0), "fire")
    run(field, 60)
    body = field.bot.bot_object
    assert field.bot.jobs.urgent is None and max(abs(body.x), abs(body.z)) < 5


def test_puts_out_the_flames_once(field):  # noqa: F811
    """Also when it is in the air at first."""
    fill(field.grid, (5, 0, -1), (6, 0, 1), "water")
    field.bot.bot_object.set_xyz(0.5, 2.5, 0.5)
    field.bot.bot_object.on_ground = False
    field.bot.status.data["shared_flags"] = 1
    run(field, 12)
    assert not [o for o in field.bot.jobs.history if o.skill == "put out the flames"]
    assert field.bot.jobs.urgent is not None


def test_fire_does_not_hurt_everybody(field):  # noqa: F811
    fill(field.grid, (0, 1, 0), (0, 1, 0), "fire")
    field.bot.status.effects["fire_resistance"] = 0
    run(field, 20)
    assert field.bot.jobs.urgent is None and field.bot.bot_object.position == Vector(0.5, 1, 0.5)


@pytest.mark.parametrize("game_mode", ["creative", "spectator", None])
def test_only_where_it_can_be_hurt(field, game_mode):  # noqa: F811
    fill(field.grid, (0, 1, 0), (0, 1, 0), "fire")
    field.bot.status.game_mode = game_mode
    run(field, 5)
    assert field.bot.jobs.urgent is None


def test_goes_before_a_fight(field):  # noqa: F811
    """The bot runs from the mob when the ground under it turns to lava."""
    mob(field, "zombie", 5.5)
    run(field, 5)
    assert field.bot.jobs.urgent.order.skill.name == "defend"
    x, _, z = field.bot.bot_object.position.grid_shift().tuple
    fill(field.grid, (x - 1, 0, z - 1), (x + 1, 0, z + 1), "lava")
    fill(field.grid, (x - 1, 1, z - 1), (x + 1, 1, z + 1), "lava", level="1")
    run(field, 1)
    assert field.bot.jobs.urgent.order.skill.name == "get out"


def test_leaves_before_the_lava_comes(field):  # noqa: F811
    run(field, 5)
    for x in (3, 2, 1):
        fill(field.grid, (x, 1, -1), (x, 1, 1), "lava", level=str(4 - x) if x < 3 else "0")
        run(field, 30)
        assert hazards.harm_at(field, field.bot.bot_object) == 0
    assert field.bot.bot_object.x < -0.5


def test_stays_beside_lava_that_was_there(field):  # noqa: F811
    """Digging beside a lake would never end otherwise."""
    fill(field.grid, (1, 0, 0), (3, 0, 3), "lava")
    fill(field.grid, (1, 1, 0), (1, 1, 0), "lava", level="7")
    run(field, 30)
    assert field.bot.bot_object.position == Vector(0.5, 1, 0.5)


@pytest.mark.parametrize("distance,goes", [(5, True), (20, False)])
def test_puts_out_the_flames(field, distance, goes):  # noqa: F811
    fill(field.grid, (distance, 0, -1), (distance + 1, 0, 1), "water")
    field.bot.status.data["shared_flags"] = 1
    for _ in range(120):
        run(field, 1)
        if field.bot.is_in_water(field.bot.bot_object):
            field.bot.status.data["shared_flags"] = 0
    assert (field.bot.status.data["shared_flags"] == 0) == goes
    assert field.bot.jobs.urgent is None and (goes or field.bot.bot_object.x == 0.5)


def cave(world, length):
    """Full of water, with a hole to the air at its end."""
    fill(world.grid, (-20, 1, -20), (20, 8, 20), "stone")
    fill(world.grid, (0, 2, 0), (length, 3, 1), "water")
    fill(world.grid, (length, 4, 0), (length, 5, 1), "water")
    fill(world.grid, (length, 6, 0), (length, 8, 1), "air")
    world.bot.bot_object.set_xyz(0.5, 2, 0.5)


@pytest.mark.parametrize("length", [3, 8])
def test_comes_up_from_a_cave(field, length):  # noqa: F811
    cave(field, length)
    air, least = 190, 190
    for _ in range(300):
        air = min(300, air + 4) if not hazards.is_under_water(field) else air - 1
        least = min(air, least)
        field.bot.status.data["air_supply"] = air
        run(field, 1)
    assert not hazards.is_under_water(field) and least > 0 and air > 250


def test_no_way_to_the_air(field):  # noqa: F811
    cave(field, 3)
    fill(field.grid, (3, 4, 0), (3, 8, 1), "stone")
    field.bot.status.data["air_supply"] = 100
    run(field, 30)
    outcome = field.bot.jobs.history[-1]
    assert outcome.reason is Reason.NO_PATH and field.bot.jobs.urgent is None


def test_does_not_come_up_with_enough_air(field):  # noqa: F811
    cave(field, 3)
    field.bot.status.data["air_supply"] = 250
    run(field, 5)
    assert field.bot.jobs.urgent is None


def test_swims_to_the_shore_of_a_lake(field):  # noqa: F811
    """Too far to foresee. It would be dead without an effect, but the way is the right one."""
    pool(field.grid, 6)
    field.bot.bot_object.set_xyz(3.5, 1, 0.5)
    run(field, 40)
    assert field.bot.bot_object.x > 4 and abs(field.bot.bot_object.z - 0.5) < 0.1

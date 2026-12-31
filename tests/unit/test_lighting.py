"""Torches around the commander in the evening."""

import pytest
from builder import fill
from fakes import stack
from test_collecting import play
from test_danger import field  # noqa: F401, a fixture
from test_guarding import boss  # noqa: F401, a fixture
from test_shelter import HutServer

from twistedbot import lighting
from twistedbot.utils import Vector

EVENING, NOON = 13000, 6000


@pytest.fixture
def evening(field, boss):  # noqa: F811
    field.dimension.name = "overworld"
    field.day_clock.set(EVENING, 0, 0)
    field.inventory.set_slot(0, 20, stack("torch", 3))
    return field


def torches(world):
    return [Vector(x, y, z) for x in range(-5, 30) for y in range(0, 4) for z in range(-12, 13)
            if world.grid.get_state(x, y, z).name in ("torch", "wall_torch")]


def idle(world, ticks=300, server=None):
    server = server or HutServer(world)
    for _ in range(ticks):
        play(world, server, 1)


def test_one_torch_beside_the_commander(evening, boss):  # noqa: F811
    server = HutServer(evening)
    idle(evening, server=server)
    assert len(torches(evening)) == 1 and 2 <= torches(evening)[0].distance(Vector(10, 1, 0)) <= 4
    boss.position = Vector(25.5, 1, 0.5)  # another place, further than the light reaches
    idle(evening, server=server)
    assert len(torches(evening)) == 2


@pytest.mark.parametrize("change", ["noon", "creative", "lantern", "no torch", "gone", "far"])
def test_when_there_is_no_need(evening, boss, change):  # noqa: F811
    match change:
        case "noon":
            evening.day_clock.set(NOON, 0, 0)
        case "creative":
            evening.game_modes[next(iter(evening.game_modes))] = 1
        case "lantern":
            fill(evening.grid, (13, 1, 3), (13, 1, 3), "lantern")
        case "no torch":
            evening.inventory.set_slot(0, 20, None)
        case "gone":
            evening.entities.entities.pop(boss.eid)
        case "far":
            boss.position = Vector(40.5, 1, 0.5)
    idle(evening, 200)
    assert torches(evening) == []


def test_no_trail_behind_a_commander_who_walks(evening, boss):  # noqa: F811
    server = HutServer(evening)
    for _ in range(150):
        boss.position = boss.position.offset(dx=0.1)
        play(evening, server, 1)
    assert torches(evening) == []


@pytest.mark.parametrize("name,properties,expected", [
    ("redstone_lamp", {"lit": "true"}, True), ("redstone_lamp", {"lit": "false"}, False),
    ("redstone_wall_torch", {}, False), ("copper_lantern", {}, True), ("campfire", {"lit": "false"}, False),
    ("stone", {}, False)])
def test_what_gives_light(evening, name, properties, expected):  # noqa: F811
    fill(evening.grid, (3, 1, 3), (3, 1, 3), name, **properties)
    assert lighting.is_light(evening.grid.get_state(3, 1, 3)) == expected

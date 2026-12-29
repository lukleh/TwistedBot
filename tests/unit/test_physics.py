"""Expected numbers follow from the constants and formulas in the official server, see the names in physics.py."""

import pytest
from builder import fill, make_grid

from twistedbot import utils
from twistedbot.physics import BotObject, Physics


def bot_at(x, y, z, on_ground=True):
    b = BotObject()
    b.set_xyz(x, y, z)
    b.on_ground = on_ground
    return b


def run(grid, b, ticks, direction=(0, 0), jump=False, sneak=False):
    """Positions after each tick."""
    out = []
    for _ in range(ticks):
        b.direction = utils.Vector2D(*direction)
        b.is_jumping, b.is_sneaking = jump, sneak
        Physics(grid).tick(b)
        out.append(b.position)
    return out


def steps(positions, start, axis="x"):
    values = [start] + [getattr(p, axis) for p in positions]
    return [b - a for a, b in zip(values, values[1:], strict=False)]


@pytest.mark.parametrize("ground,sneak,first,last", [
    ("stone", False, [0.098, 0.151508, 0.180723], 0.215859),
    ("stone", True, [], 0.064758),
    ("ice", False, [0.022491], 0.2079),
    ("soul_sand", False, [], 0.125384),
])
def test_walking_speed(ground, sneak, first, last):
    grid = make_grid(ground=ground, radius=3)
    b = bot_at(-40, 1, 0.5)
    run(grid, b, 5)
    moves = steps(run(grid, b, 250, (1, 0), sneak=sneak), -40)
    assert moves[:len(first)] == pytest.approx(first, abs=1e-6)
    assert moves[-1] == pytest.approx(last, abs=1e-4)


def test_jump():
    b = bot_at(0.5, 1, 0.5)
    run(make_grid(), b, 2)
    heights = [p.y - 1 for p in run(make_grid(), b, 12, jump=True)]
    assert heights[:11] == pytest.approx(
        [0.42, 0.7532, 1.001336, 1.166109, 1.249187, 1.252203, 1.176759, 1.024424, 0.796736, 0.495201, 0.121297],
        abs=1e-6)
    assert heights[11] == 0
    assert b.on_ground


def test_fall_reaches_terminal_velocity_and_lands():
    grid = make_grid(ground=None)
    b = bot_at(0.5, 0, 0.5, on_ground=False)
    run(grid, b, 600)
    assert b.velocities.y == pytest.approx(-3.92, abs=1e-3)
    b = bot_at(0.5, 5.3, 0.5, on_ground=False)
    run(make_grid(), b, 40)
    assert (b.y, b.on_ground) == (1, True)


@pytest.mark.parametrize("block,properties,height", [
    ("stone_slab", {"type": "bottom"}, 1.5), ("white_carpet", {}, 1.0625),
    ("oak_stairs", {"facing": "east", "half": "bottom", "shape": "straight"}, 2),
])
def test_steps_up(block, properties, height):
    grid = make_grid([((3, 1, 0), (3, 1, 0), block, properties)])
    b = bot_at(0.5, 1, 0.5)
    highest = max(p.y for p in run(grid, b, 25, (1, 0)))
    assert highest == height
    assert b.x > 3.5


@pytest.mark.parametrize("block", ["stone", "oak_fence"])
def test_does_not_step_on_what_is_too_high(block):
    sides = {"north": "true", "south": "true", "east": "false", "west": "false"} if block == "oak_fence" else {}
    grid = make_grid([((3, 1, -5), (3, 1, 5), block, sides)])
    b = bot_at(0.5, 1, 0.5)
    run(grid, b, 60, (1, 0))
    edge = 3 if block == "stone" else 3.375
    assert b.x == pytest.approx(edge - 0.3)
    assert b.is_collided_horizontally
    run(grid, b, 25, (1, 0), jump=True)
    assert (b.x > 3.5) == (block == "stone")


def test_ladder():
    grid = make_grid([((1, 1, 0), (1, 6, 0), "stone"), ((0, 1, 0), (0, 6, 0), "ladder", {"facing": "west"})])
    b = bot_at(0.5, 1, 0.5)
    up = steps(run(grid, b, 30, (1, 0)), 1, "y")
    assert up[-1] == pytest.approx(0.1176, abs=1e-4)
    held = run(grid, b, 5, sneak=True)
    assert held[-1].y == held[-2].y
    down = steps(run(grid, b, 5), held[-1].y, "y")
    assert down[-1] == pytest.approx(-0.15)


def test_water():
    grid = make_grid([((-5, -10, -5), (5, 10, 5), "water", {"level": "0"})], ground=None)
    b = bot_at(0.5, 0, 0.5, on_ground=False)
    sink = steps(run(grid, b, 60), 0, "y")
    assert sink[:4] == pytest.approx([0, -0.005, -0.009, -0.0122], abs=1e-6)
    assert sink[-1] == pytest.approx(-0.025, abs=1e-4)
    rise = steps(run(grid, b, 25, jump=True), b.y, "y")
    assert rise[-1] == pytest.approx(0.175, abs=2e-3)


def test_current_pushes():
    grid = make_grid([((0, 1, z), (0, 1, z), "water", {"level": str(z)}) for z in range(8)]
                     + [((x, 1, -1), (x, 2, 9), "stone") for x in (-1, 1)])
    b = bot_at(0.5, 1, 1.5)
    run(grid, b, 20)
    assert b.z > 2
    assert b.x == pytest.approx(0.5)


def test_cobweb_slows_down():
    grid = make_grid()
    fill(grid, (0, 1, 0), (30, 2, 0), "cobweb")
    b = bot_at(5.5, 1, 0.5)
    run(grid, b, 20, (1, 0))
    assert b.x - 5.5 < 0.6


def test_sneaking_does_not_fall_from_the_edge():
    grid = make_grid(ground=None)
    fill(grid, (0, 0, 0), (0, 0, 0), "stone")
    b = bot_at(0.5, 1, 0.5)
    run(grid, b, 100, (1, 0), sneak=True)
    assert (b.y, b.on_ground) == (1, True)
    run(grid, b, 20, (1, 0))
    assert b.y < 1

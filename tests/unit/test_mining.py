"""Digging in the ground. The bot moves by the physics that is compared with the official game."""

import itertools
from types import SimpleNamespace

import pytest
from builder import fill, make_grid
from fakes import came, said, stack
from test_collecting import DiggingServer, play

from twistedbot import gamedata, mining
from twistedbot.jobs import Reason, skill
from twistedbot.moving import travel
from twistedbot.utils import Vector

DROPS = {source: item for item, sources in mining.SOURCES.items() for source in sources}


class MiningServer(DiggingServer):
    """What falls lies on the next block below."""

    def __init__(self, world):
        super().__init__(world)
        ids = {b["name"]: i for i, b in enumerate(gamedata.BLOCKS)}
        block_tags = self.protocol.tags["minecraft:block"]
        block_tags["minecraft:mineable/pickaxe"] |= {ids[n] for n in (
            "deepslate", "coal_ore", "andesite", "stone_bricks", "diamond_ore")}
        block_tags["minecraft:mineable/shovel"] = frozenset(ids[n] for n in ("dirt", "grass_block", "gravel", "sand"))
        block_tags["minecraft:incorrect_for_wooden_tool"] |= {ids["diamond_ore"]}

    def break_block(self, coords, state):
        super().break_block(coords, state)
        if state.name in DROPS:
            x, y, z = coords
            while not self.world.grid.get_state(x, y - 1, z).is_full:
                y -= 1
            self.drop(DROPS[state.name], Vector(x + 0.5, float(y), z + 0.5))


@pytest.fixture
def ground(world):
    """Grass, three blocks of earth, then stone."""
    world.dimension.grid = world.sign_waypoints.grid = grid = make_grid(radius=2)
    fill(grid, (-32, -16, -32), (47, -4, 47), "stone")
    fill(grid, (-32, -3, -32), (47, -1, 47), "dirt")
    fill(grid, (-32, 0, -32), (47, 0, 47), "grass_block")
    world.dimension.min_y = -64
    world.bot.bot_object.set_xyz(0.5, 1, 0.5)
    world.bot.bot_object.on_ground = True
    world.commander.entity.position = Vector(-3.5, 1, 0.5)
    world.inventory.set_slot(0, 36, stack("wooden_pickaxe"))
    return MiningServer(world)


def get(world, server, what, count, ticks=6000, until=lambda: False):
    world.bot.jobs.order("get", what=what, count=count)
    play(world, server, ticks, until)
    assert world.bot.jobs.command is None, "it has not ended"
    return world.bot.jobs.history[-1]


def held(world, name):
    return sum(item.count for _, item in world.inventory.occupied_slots() if item.name == name)


@skill("way up", title=lambda world: "way up")
async def way_up(job):
    await travel(job, Vector(0, 1, 0))


def comes_up(world, server):
    """Without digging, over the way that there is."""
    broken = len(server.broken)
    world.bot.jobs.order("way up")
    play(world, server, 2000)
    return world.bot.jobs.history[-1].reason is None and len(server.broken) == broken


@pytest.mark.parametrize("count", [1, 12, 40])
def test_digs_stairs_to_the_stone_and_comes_up_again(world, ground, count):
    assert get(world, ground, "cobblestone", count).reason is None
    assert count <= held(world, "cobblestone") <= count + 3
    assert comes_up(world, ground)


def test_takes_the_stone_that_it_sees(world, ground):
    fill(world.grid, (5, 1, 3), (7, 3, 5), "stone")
    assert get(world, ground, "cobblestone", 5).reason is None
    assert all(y > 0 for _, (_, y, _) in ground.broken)


def test_needs_a_tool(world, ground):
    world.inventory.set_slot(0, 36, None)
    outcome = get(world, ground, "cobblestone", 1)
    assert outcome.reason is Reason.MISSING and ground.broken == []
    world.inventory.set_slot(0, 36, stack("wooden_pickaxe"))
    fill(world.grid, (5, 1, 0), (5, 1, 0), "diamond_ore")
    assert get(world, ground, "diamond", 1).reason is Reason.MISSING and ground.broken == []


def test_gets_dirt_with_a_hand(world, ground):
    world.inventory.set_slot(0, 36, None)
    assert get(world, ground, "dirt", 6).reason is None
    assert comes_up(world, ground)


def test_finds_ore_far_away(world, ground):
    fill(world.grid, (20, 1, 20), (21, 1, 20), "coal_ore")
    fill(world.grid, (4, -20, 4), (5, -19, 5), "coal_ore")
    assert get(world, ground, "coal", 2).reason is None
    assert [name for name, _ in ground.broken] == ["coal_ore"] * 2


def lies_beside(coords, others):
    return any(sum(abs(a - b) for a, b in zip(coords, other, strict=True)) == 1 for other in others)


@pytest.mark.parametrize("fluid", ["lava", "water"])
def test_does_not_open_a_way_for_what_flows(world, ground, fluid):
    """There is some of it on every side, a few blocks away."""
    cells = [(x, y, z) for x, y, z in itertools.product(range(-9, 10), range(-9, -3), range(-9, 10))
             if (x + 3 * y + 5 * z) % 11 == 0]
    for cell in cells:
        fill(world.grid, cell, cell, fluid)
    get(world, ground, "cobblestone", 20)
    assert ground.broken and not any(lies_beside(coords, cells) for _, coords in ground.broken)


def test_does_not_dig_under_what_falls(world, ground):
    fill(world.grid, (-32, -6, -32), (47, -5, 47), "gravel")
    outcome = get(world, ground, "cobblestone", 5)
    grid = world.grid
    assert outcome.reason is Reason.NOT_FOUND
    assert all(grid.get_state(x, y + 1, z).name != "gravel" for _, (x, y, z) in ground.broken)


def test_leaves_the_stone_that_holds_gravel(world, ground):
    """The bot sees it from the side, and takes the one that is farther."""
    fill(world.grid, (3, 1, 0), (3, 1, 0), "stone")
    fill(world.grid, (3, 2, 0), (3, 2, 0), "gravel")
    fill(world.grid, (0, 1, 6), (0, 1, 6), "stone")
    assert get(world, ground, "cobblestone", 1).reason is None
    assert [coords for _, coords in ground.broken] == [(0, 1, 6)]


def step(world):
    """The first step of the stairs from the start to the east, and what decides about it."""
    ground = mining.Ground(SimpleNamespace(world=world), mining.Mined(world, "cobblestone"))
    return ground, ground.is_good_step(Vector(0, 1, 0), (1, 0))


@pytest.mark.parametrize("floor,is_good", [
    ("dirt", True), ("stone", True), ("cave_air", False), ("oak_slab", False), ("gravel", False),
    ("magma_block", False), ("water", False)])
def test_steps_only_on_what_is_firm(world, ground, floor, is_good):
    fill(world.grid, (1, -1, 0), (1, -1, 0), floor)
    assert step(world)[1] is is_good


@pytest.mark.parametrize("place", [(1, 3, 0), (1, 0, 1), (2, 1, 0), (1, 1, -1)])
@pytest.mark.parametrize("name", ["water", "lava"])
def test_does_not_step_beside_what_flows(world, ground, place, name):
    fill(world.grid, place, place, name)
    assert not step(world)[1]


def test_does_not_break_its_stairs(world, ground):
    mined, _ = step(world)
    block = SimpleNamespace(coords=Vector(1, -4, 0), state=world.grid.get_state(1, -4, 0))
    mined.trees[block.coords] = block.state  # it is one of those that it wants
    assert mined.may_break(block)
    mined.floors.add(block.coords)
    assert not mined.may_break(block)


def test_does_not_dig_into_a_cave(world, ground):
    fill(world.grid, (-32, -12, -32), (47, -7, 47), "cave_air")
    get(world, ground, "cobblestone", 30)
    assert world.bot.bot_object.y > -7 and comes_up(world, ground)


def test_leaves_what_somebody_has_built(world, ground):
    fill(world.grid, (-3, 0, -3), (3, 0, 3), "stone_bricks")
    outcome = get(world, ground, "cobblestone", 5)
    assert outcome.reason is Reason.NOT_FOUND and ground.broken == []


def test_stops_above_the_bottom_of_the_world(world, ground):
    world.dimension.min_y = -16
    world.inventory.set_slot(0, 37, stack("iron_pickaxe"))
    assert get(world, ground, "diamond", 1, ticks=9000).reason is Reason.NOT_FOUND
    assert min(y for _, (_, y, _) in ground.broken) >= -16 + mining.MIN_ABOVE_GROUND


def test_lava_that_comes_while_it_digs(world, ground):
    """The bot stops when a neighbour changes."""
    world.bot.jobs.order("get", what="cobblestone", count=5)
    play(world, ground, 3000, until=lambda: ground.started)
    x, y, z = ground.started[0]
    came(world, "block_update", changes=[(x, y + 1, z, next(
        b["first_state"] for b in gamedata.BLOCKS if b["name"] == "lava"))])
    play(world, ground, 2)
    assert ground.aborted == [(x, y, z)]


def test_brings_it_to_the_commander(world, ground):
    world.chat.process_command_line("bring 5 cobblestone")
    play(world, ground, 6000)
    assert world.bot.jobs.history[-1].reason is None and held(world, "cobblestone") <= 3


@pytest.mark.parametrize("line,args", [
    ("get 5 cobblestone", {"what": "cobblestone", "count": 5}), ("get 5 birch log", {"what": "birch_log", "count": 5}),
    ("get 5 raw iron", {"what": "raw_iron", "count": 5}), ("get 5 saddle", "do not know"),
    ("get cobblestone", "how many"), ("get 0 coal", "how many"), ("get 5 nonsense", "unknown item")])
def test_command(world, line, args):
    world.chat.process_command_line("debug " + line)
    order = world.bot.jobs.command
    if isinstance(args, str):
        assert order is None and args in said(world)[-1]
    else:
        assert (order.skill.name, order.args) == ("get", args)

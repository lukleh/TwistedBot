"""Digging in the ground. The bot moves by the physics that is compared with the official game."""

import itertools
from types import SimpleNamespace

import pytest
from builder import fill, make_grid
from fakes import came, said, stack
from test_collecting import DiggingServer, play
from test_jobs import skill_named  # noqa: F401, a fixture

from twistedbot import gamedata, mining
from twistedbot.jobs import Reason, skill
from twistedbot.moving import travel
from twistedbot.utils import Vector

START = Vector(0, 1, 0)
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
        block_tags["minecraft:replaceable"] = {
            ids[n] for n in ("air", "cave_air", "water", "lava", "short_grass", "fern", "seagrass")}
        block_tags["minecraft:leaves"] = {i for n, i in ids.items() if n.endswith("_leaves")}
        block_tags["minecraft:flowers"] = {ids[n] for n in ("poppy", "flowering_azalea_leaves")}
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


@skill("way up", title=lambda world, to: "way up")
async def way_up(job, to):
    await travel(job, to)


def comes_up(world, server, to=START):
    """Without digging, over the way that there is."""
    broken = len(server.broken)
    world.bot.jobs.order("way up", to=to)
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
    mined.way_back.add(block.coords)
    assert not mined.may_break(block)


def put_on(world, coords, name, **properties):
    fill(world.grid, coords, coords, name, **properties)


def test_turns_without_breaking_its_stairs(world, ground):
    """After three steps to the east only the way back would be left."""
    world.dimension.min_y = -12
    for coords in ((4, -2, 0), (3, -2, 1), (3, -2, -1)):
        put_on(world, coords, "bedrock")
    get(world, ground, "coal", 1)
    assert len(ground.broken) == 6 and comes_up(world, ground)


def test_a_second_order_does_not_break_the_stairs_of_the_first(world, ground):
    """The first one ends under the ground, where only the way back is left."""
    for coords in ((4, -2, 0), (3, -2, 1), (3, -2, -1)):
        put_on(world, coords, "bedrock")
    assert get(world, ground, "coal", 1).reason is Reason.NOT_FOUND
    assert world.bot.bot_object.y == -2
    get(world, ground, "coal", 1)
    assert comes_up(world, ground)


def test_does_not_dig_away_the_only_way_out_of_a_pit(world, ground):
    """The bot has not come there by mining, so it has never walked over the step."""
    fill(world.grid, (0, -1, 0), (0, 0, 0), "air")
    fill(world.grid, (1, 0, 0), (1, 0, 0), "air")
    world.bot.bot_object.set_xyz(0.5, -1, 0.5)
    assert get(world, ground, "cobblestone", 1).reason is None
    assert comes_up(world, ground, Vector(2, 1, 0))


def test_step_of_mud_out_of_a_pit(world, ground):
    """Without it the bot would stand in the same cell, but too low to jump out."""
    fill(world.grid, (0, -1, 0), (0, 0, 0), "air")
    put_on(world, (1, 0, 0), "air")
    put_on(world, (1, -1, 0), "mud")
    assert mining.closes_a_way(world.grid, [Vector(1, -1, 0)])


def test_comes_up_its_old_stairs_after_a_new_start(world, ground):
    """The program was started again, so it does not know where it has walked."""
    assert get(world, ground, "cobblestone", 1).reason is None
    assert world.bot.bot_object.y < 0
    world.dimension.way_back.clear()
    get(world, ground, "cobblestone", 12)
    assert held(world, "cobblestone") >= 12 and comes_up(world, ground)


@pytest.mark.parametrize("gone,is_closed", [
    ([(3, 0, 3)], False), ([(3, -5, 3)], False), ([(1, 2, 0), (1, 1, 0), (1, 0, 0)], False),
    ([(-5, -1, 0)], True), ([(-4, -2, 0)], False), ([(12, 0, 0)], True), ([(12, -12, 5)], False)])
def test_closes_a_way(world, ground, gone, is_closed):
    """On open ground, inside it, stairs, the step out of a pit, its bottom, a bridge, and the ground far below it."""
    fill(world.grid, (-4, -1, 0), (-4, 0, 0), "air")
    fill(world.grid, (-5, 0, 0), (-5, 0, 0), "air")
    for z in (-31, 1):
        fill(world.grid, (12, -10, z), (12, 0, z + 30), "air")
    fill(world.grid, (12, -10, 0), (12, -1, 0), "air")
    fill(world.grid, (11, -10, -31), (11, 0, 31), "air")
    fill(world.grid, (13, -10, -31), (13, 0, 31), "air")
    fill(world.grid, (11, 0, 0), (13, 0, 0), "stone")
    assert mining.closes_a_way(world.grid, [Vector(*coords) for coords in gone]) == is_closed


def test_remembers_the_way_back_when_the_connection_is_lost(world, ground):
    mined, _ = step(world)
    mined.keep([Vector(0, 1, 0)])
    assert mined.holds_something(Vector(0, 0, 0))
    grid = world.grid
    world.dimension.forget()
    world.dimension.grid = grid  # the server sends the same again
    assert step(world)[0].holds_something(Vector(0, 0, 0))
    world.dimension = world.get_dimension("the_nether")
    world.dimension.grid = grid  # another place with the same coordinates
    assert not step(world)[0].holds_something(Vector(0, 0, 0))


def test_keeps_also_the_way_back_that_is_another_one(world, ground):
    """The bot falls three blocks to the east, and can come back only over the steps in the west."""
    fill(world.grid, (0, 1, 0), (0, 3, 0), "stone")
    fill(world.grid, (-1, 1, 0), (-1, 2, 0), "stone")
    put_on(world, (-2, 1, 0), "stone")
    world.bot.bot_object.set_xyz(0.5, 4, 0.5)

    async def pause():
        pass
    mined = mining.Ground(SimpleNamespace(world=world, body=world.bot.bot_object, pause=pause),
                          mining.Mined(world, "cobblestone"))
    with pytest.raises(StopIteration) as end:
        mined.with_way_back({Vector(3, 1, 0)}).send(None)
    assert end.value.value == {Vector(3, 1, 0)}
    assert all(mined.holds_something(Vector(*coords)) for coords in ((0, 3, 0), (-1, 2, 0), (-2, 1, 0)))
    assert not mined.holds_something(Vector(0, 0, 6))


@pytest.mark.parametrize("name,properties", [
    ("mud", {}), ("snow", {"layers": "2"}), ("snow", {"layers": "5"}), ("snow", {"layers": "8"})])
def test_comes_up_when_it_starts_on_a_low_block(world, ground, name, properties):
    """From such a block two blocks down are too much to jump up again."""
    top = {"mud": 0.875, "2": 0.125, "5": 0.5, "8": 0.875}[properties.get("layers", name)]
    put_on(world, (0, 0, 0), name, **properties)
    world.bot.bot_object.set_xyz(0.5, top, 0.5)
    assert get(world, ground, "cobblestone", 1).reason is None
    assert comes_up(world, ground, Vector(0, 0, 0))


@pytest.mark.parametrize("name,is_good", [
    ("mud", True), ("soul_sand", False), ("farmland", False), ("dirt_path", False), ("oak_slab", False)])
def test_no_step_beside_a_low_block_that_somebody_has_made(world, ground, name, is_good):
    mined, _ = step(world)
    put_on(world, (0, 0, 0), name)
    assert mined.is_good_step(Vector(0, 0, 0), (1, 0)) is is_good


def test_no_step_that_no_path_leads_back_from(world, ground):
    """The bot would jump into the dripstone on its way up, so it does not go there."""
    for x, z in mining.DIRECTIONS:
        fill(world.grid, (x, 3, z), (x, 3, z), "pointed_dripstone", vertical_direction="down")
        fill(world.grid, (x, 4, z), (x, 4, z), "stone")
    get(world, ground, "clay_ball", 1)
    assert comes_up(world, ground)


def test_does_not_break_the_low_block_that_it_has_walked_on(world, ground):
    mined, _ = step(world)
    put_on(world, (5, 0, 0), "mud")
    assert mined.may_clear(Vector(5, 0, 0))
    mined.keep([Vector(5, 0, 0)])
    assert not mined.may_clear(Vector(5, 0, 0))


def test_leaves_the_leaves_that_hold_water(world, ground):
    """They are before the ore, and the water would run out of them."""
    put_on(world, (3, 1, 0), "coal_ore")
    put_on(world, (1, 2, 1), "oak_log", axis="y")
    put_on(world, (1, 2, 0), "oak_leaves", persistent="false", waterlogged="true")
    assert get(world, ground, "coal", 1).reason is None
    assert [name for name, _ in ground.broken] == ["coal_ore"]


@pytest.mark.parametrize("name,properties,is_dry", [
    ("oak_leaves", {"persistent": "false", "waterlogged": "true"}, False),
    ("oak_leaves", {"persistent": "false"}, True), ("seagrass", {}, False), ("short_grass", {}, True)])
def test_breaks_nothing_that_holds_water(world, ground, name, properties, is_dry):
    mined, _ = step(world)
    put_on(world, (3, 1, 0), name, **properties)
    assert mined.is_safe(Vector(3, 1, 0)) is is_dry


@pytest.mark.parametrize("name,properties,is_natural", [
    ("stripped_oak_log", {}, False), ("oak_wood", {}, False), ("stripped_oak_wood", {}, False),
    ("oak_leaves", {"persistent": "true"}, False), ("flowering_azalea_leaves", {"persistent": "true"}, False),
    ("oak_log", {}, True), ("oak_leaves", {"persistent": "false"}, True),
    ("flowering_azalea_leaves", {"persistent": "false"}, True), ("poppy", {}, True)])
def test_leaves_the_stone_under_what_only_players_make(world, ground, name, properties, is_natural):
    put_on(world, (3, 1, 0), "stone")
    put_on(world, (3, 2, 0), name, **properties)
    put_on(world, (0, 1, 6), "stone")
    assert get(world, ground, "cobblestone", 1).reason is None
    assert [coords for _, coords in ground.broken] == [(3, 1, 0) if is_natural else (0, 1, 6)]


def test_does_not_climb_after_ore_into_a_shaft(world, ground):
    """What the ore drops falls to where the bot does not come up from."""
    fill(world.grid, (1, -2, 0), (1, -1, 0), "air")
    put_on(world, (1, 0, 0), "coal_ore")
    get(world, ground, "coal", 1)
    assert comes_up(world, ground)


def test_does_not_jump_to_ore_that_it_does_not_come_back_from(world, ground):
    fill(world.grid, (4, -3, -2), (8, 0, 2), "air")
    put_on(world, (8, -3, 0), "coal_ore")
    get(world, ground, "coal", 1)
    assert comes_up(world, ground)


@pytest.mark.parametrize("coords,name,properties", [
    ((1, 2, 0), "oak_wall_sign", {"facing": "west"}), ((1, 1, 0), "torch", {}), ((1, 1, 0), "rail", {}),
    ((1, 0, 1), "oak_planks", {}), ((1, -1, 0), "stone_bricks", {}), ((1, 0, 0), "farmland", {})])
def test_no_step_where_somebody_has_built(world, ground, coords, name, properties):
    assert step(world)[1]
    put_on(world, coords, name, **properties)
    assert not step(world)[1]


@pytest.mark.parametrize("name", ["short_grass", "snow", "fern"])
def test_steps_through_plants_and_snow(world, ground, name):
    put_on(world, (1, 1, 0), name)
    assert step(world)[1]
    assert get(world, ground, "dirt", 2).reason is None


def test_leaves_the_stone_under_a_chest(world, ground):
    put_on(world, (3, 1, 0), "stone")
    put_on(world, (3, 2, 0), "chest")
    put_on(world, (0, 1, 6), "stone")
    assert get(world, ground, "cobblestone", 1).reason is None
    assert [coords for _, coords in ground.broken] == [(0, 1, 6)]


def test_does_not_waste_ore_that_it_cannot_get(world, ground):
    """A wooden pickaxe does not get diamonds."""
    put_on(world, (1, 0, 0), "diamond_ore")
    assert not step(world)[1]
    assert get(world, ground, "cobblestone", 1).reason is None
    assert (1, 0, 0) not in [coords for _, coords in ground.broken]


def test_does_not_waste_stone_without_a_pickaxe(world, ground):
    world.inventory.set_slot(0, 36, None)
    fill(world.grid, (-32, -3, -32), (47, 0, 47), "stone")
    assert get(world, ground, "sand", 1).reason is Reason.NOT_FOUND
    assert not ground.broken


def test_stops_when_the_pickaxe_breaks(world, ground):
    put_on(world, (3, 1, 0), "stone")
    world.bot.jobs.order("get", what="cobblestone", count=1)
    play(world, ground, 2000, until=lambda: "player_action" in [name for name, _ in ground.protocol.sent])
    world.inventory.set_slot(0, 36, None)
    play(world, ground, 2000)
    outcome = world.bot.jobs.history[-1]
    assert outcome.reason is Reason.MISSING and "no tool" in outcome.detail and not ground.broken


def test_takes_what_lies_there_without_a_tool(world, ground):
    world.inventory.set_slot(0, 36, None)
    ground.drop("coal", Vector(2.5, 1.0, 0.5))
    assert get(world, ground, "coal", 1).reason is None
    outcome = get(world, ground, "coal", 2)
    assert outcome.reason is Reason.MISSING and "I have 1 and no tool" in outcome.detail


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


def test_leaves_all_places_without_a_way_back_at_once(world, ground, monkeypatch, skill_named):  # noqa: F811
    """They are down in a pit. The bot searches once more, and not once for each."""
    fill(world.grid, (4, -2, -6), (16, 0, 6), "air")
    searches, found = [], []
    search = mining.find_path

    async def count(*args):
        searches.append(args)
        return await search(*args)
    monkeypatch.setattr(mining, "find_path", count)
    other_side = Vector(-5, 1, 0)

    @skill_named("look")
    async def look(job, cells):
        found.append(await mining.Ground(job, mining.Mined(world, "cobblestone")).with_way_back(cells))
    pit = {Vector(x, -2, z) for x in range(4, 17) for z in range(-6, 7)}
    for cells, result in (pit, set()), (pit | {other_side}, {other_side}):
        searches.clear()
        world.bot.jobs.order("look", cells=cells)
        play(world, ground, 100)
        assert found.pop() == result
        assert len(searches) <= 2


@pytest.mark.parametrize("is_alone,returns", [(True, True), (False, False)])
def test_goes_back_to_its_mine(world, ground, monkeypatch, is_alone, returns):
    """And digs on there. When a player has asked, it digs where it is."""
    monkeypatch.setattr(mining, "is_alone", lambda world: is_alone)
    assert get(world, ground, "cobblestone", 3).reason is None
    mine, = world.bot.places.mines["overworld"]
    assert mine.y < -3
    comes_up(world, ground)
    away = Vector(20, 1, 12)
    comes_up(world, ground, to=away)
    ground.broken.clear()
    assert get(world, ground, "cobblestone", 6).reason is None
    near = mine if returns else away
    assert all(Vector(*coords).distance(near) < 12 for _, coords in ground.broken)
    assert len(world.bot.places.mines["overworld"]) == (1 if returns else 2)


def test_digs_new_stairs_when_the_old_ones_are_gone(world, ground, monkeypatch):
    monkeypatch.setattr(mining, "is_alone", lambda world: True)
    assert get(world, ground, "cobblestone", 3).reason is None
    mine, = world.bot.places.mines["overworld"]
    comes_up(world, ground)
    comes_up(world, ground, to=Vector(20, 1, 12))
    fill(world.grid, (-12, -12, -12), (12, 0, 12), "stone")
    assert get(world, ground, "cobblestone", 9).reason is None
    assert mine not in world.bot.places.mines["overworld"]


@pytest.mark.parametrize("has_other", [False, True])
def test_does_not_come_back_to_a_dead_end(world, ground, monkeypatch, has_other):
    """On a player's server it went to the same end of its stairs again and again and got no iron. It goes on in another
    of its mines, or digs new stairs from where it is the next time."""
    monkeypatch.setattr(mining, "is_alone", lambda world: True)
    assert get(world, ground, "cobblestone", 3).reason is None
    mine, = world.bot.places.mines["overworld"]
    comes_up(world, ground)
    away = Vector(20, 1, 12)
    comes_up(world, ground, to=away)
    if has_other:
        monkeypatch.setattr(mining, "is_alone", lambda world: False)
        assert get(world, ground, "cobblestone", 6).reason is None
        monkeypatch.setattr(mining, "is_alone", lambda world: True)
        comes_up(world, ground, to=away)
        comes_up(world, ground)
    good_step = mining.Ground.is_good_step
    monkeypatch.setattr(mining.Ground, "is_good_step", lambda self, cell, way: (
        cell.distance(mine) > 6 and good_step(self, cell, way)))
    monkeypatch.setattr(mining.Ground, "is_open", lambda self, coords: False)  # only the stairs give stone
    wanted = held(world, "cobblestone") + 3
    first = get(world, ground, "cobblestone", wanted)
    assert mine not in world.bot.places.mines["overworld"]
    assert (first.reason is None) == has_other
    if not has_other:
        comes_up(world, ground, to=away)
        assert get(world, ground, "cobblestone", wanted).reason is None
    assert len(world.bot.places.mines["overworld"]) == 1

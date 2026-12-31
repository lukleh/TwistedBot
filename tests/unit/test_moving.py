"""Paths walked with the physics, without a server: does the bot get there, and what does it touch on the way."""

import itertools
import math
import random
import time
from functools import partial
from types import SimpleNamespace

import pytest
from builder import fill, make_grid

from twistedbot import jobs, utils
from twistedbot.botentity import BotEntity
from twistedbot.dayclock import DayClock
from twistedbot.gridspace import GridSpace
from twistedbot.jobs import Failed, Job, Reason, next_tick
from twistedbot.moving import Step, cell_under, find_path, is_open_way, shorten, travel, walk, walk_step
from twistedbot.pathfinding import AStar
from twistedbot.physics import Physics

SEEDS_WITH_HARM = [30, 38, 55, 59, 123, 135, 264, 275, 508, 613, 641, 642, 687]
SEEDS_WITHOUT_PATH = {1, 2, 5, 13, 20, 24, 31, 32, 46, 69, 78}


class FakeWorld:
    def __init__(self, grid):
        self.grid = grid
        self.game_ticks = 0
        self.commander = SimpleNamespace(entity=None, game_mode="survival")
        self.bot = BotEntity(self, "bot")
        self.dimension, self.day_clock = SimpleNamespace(name="overworld"), DayClock()


class Walker:
    def __init__(self, grid, start):
        self.world = FakeWorld(grid)
        self.bot = self.world.bot
        self.body = self.bot.bot_object
        self.body.set_xyz(start[0] + 0.5, start[1], start[2] + 0.5)
        self.idle(5)

    @property
    def job(self):
        job = SimpleNamespace(world=self.world, bot=self.bot, body=self.body, tick=next_tick,
                              pause_at=time.perf_counter() + jobs.SEARCH_TIME, interruptions=0,
                              order=SimpleNamespace(walked=set()),
                              is_busy_with_itself=False)
        job.pause = partial(Job.pause, job)
        job.look_after_itself = partial(Job.look_after_itself, job)
        return job

    def tick(self):
        if self.bot.is_holding_position:
            self.bot.hold_position(self.body)
        Physics(self.world.grid).tick(self.body)
        self.body.direction = utils.Vector2D(0, 0)
        self.body.is_jumping = self.body.is_sneaking = self.body.is_sprinting = False
        self.bot.is_holding_position = True
        for block in self.world.grid.blocks_in_aabb(self.body.aabb.expand(-1e-5, -1e-5, -1e-5)):
            assert not block.state.is_harmful, f"the bot at {self.body.position} touches {block}"

    def idle(self, ticks):
        for _ in range(ticks):
            self.tick()

    def run(self, action):
        """The result of the action, which goes on after every tick."""
        while True:
            try:
                action.send(None)
            except StopIteration as e:
                return e.value
            self.tick()

    def sprint(self, path):
        self.bot.status.food = 20
        for start, target, following in zip(path[:1] + path, path, [*path[1:], None], strict=False):
            self.run(walk_step(self.job, Step(self.world, start, target, following, sprints=True)))

    def go(self, goal, sprints=False):
        """At the first attempt."""
        avoid = set()
        path = self.run(find_path(self.job, self.world.grid.standing_on(self.body.aabb), [utils.Vector(*goal)], avoid))
        assert path is not None, "no path"
        self.run(walk(self.job, path, avoid)) if not sprints else self.sprint(path)
        self.idle(60)
        assert self.world.grid.standing_on(self.body.aabb).tuple == goal


def interrupted(walker, move):
    """A job that a danger interrupts in each pause of a search."""
    job = walker.job
    old = job.pause

    async def pause():
        job.interruptions += 1
        assert job.interruptions < 200, "it searches again and again"
        move(job)
        await old()
    job.pause = pause
    return job


def test_does_not_search_again_when_a_danger_has_not_moved_it():
    """A zombie behind a fence interrupts, but it cannot come to the bot."""
    grid = make_grid(radius=1)
    fill(grid, (5, 1, 5), (7, 4, 7), "stone")
    walker = Walker(grid, (0, 1, 0))
    with pytest.raises(Failed) as failed:
        walker.run(travel(interrupted(walker, lambda job: None), utils.Vector(6, 1, 6)))
    assert failed.value.reason is Reason.NO_PATH


def test_searches_again_when_a_danger_has_moved_it():
    """It was closed in, and the flight has brought it out."""
    grid = make_grid(radius=2)
    fill(grid, (-9, 1, -9), (9, 3, 9), "stone")
    fill(grid, (-8, 1, -8), (8, 3, 8), "air")
    walker = Walker(grid, (0, 1, 0))
    moves = iter([True])
    job = interrupted(walker, lambda job: next(moves, False) and walker.body.set_xyz(12.5, 1, 0.5))
    walker.run(travel(job, utils.Vector(14, 1, 0)))
    assert grid.standing_on(walker.body.aabb).tuple == (14, 1, 0)


@pytest.mark.parametrize("goes_on", [True, False])
def test_danger_drives_it_off_its_way(goes_on):
    """It searches again from there, but not when it is to build its hut where it is."""
    walker, job = Walker(make_grid(radius=2), (0, 1, 0)), None
    ticks = itertools.count()

    async def tick():
        if next(ticks) == 20:
            walker.body.set_xyz(12.5, 1, 9.5)
            job.interruptions += 1
        await next_tick()
    job = walker.job
    job.tick = tick
    way = travel(job, utils.Vector(14, 1, 0), goes_on=goes_on)
    if goes_on:
        walker.run(way)
        assert walker.world.grid.standing_on(walker.body.aabb).tuple == (14, 1, 0)
    else:
        with pytest.raises(Failed):
            walker.run(way)
        assert walker.body.z > 8


def shaft(kind, height, above):
    """An upper floor with a hole, and in it something to climb on a wall in the south."""
    grid = make_grid(radius=1)
    fill(grid, (0, height, 0), (10, height, 10), "stone")
    fill(grid, (0, 1, 6), (10, height + 4, 6), "stone")
    properties = {"facing": "north"} if kind == "ladder" else {"south": "true"}
    fill(grid, (5, 1, 5), (5, height + above, 5), kind, **properties)
    return grid


@pytest.mark.parametrize("kind", ["ladder", "vine"])
@pytest.mark.parametrize("height", [3, 4, 6])
@pytest.mark.parametrize("above", [0, 1, 2])
@pytest.mark.parametrize("x,z", [(5, 2), (2, 5), (8, 5), (3, 3)])
def test_climbs_both_ways(kind, height, above, x, z):
    walker = Walker(shaft(kind, height, above), (x, height + 1, z))
    walker.go((5, 1, 2))
    walker.go((x, height + 1, z))


@pytest.mark.parametrize("kind,side", [("ladder", {"facing": "west"}), ("vine", {"east": "true"})])
def test_steps_from_a_ledge_on_a_ladder(kind, side):
    """The first cell with it is as high as the ledge and there is no floor under it."""
    grid = make_grid([((-2, 1, -1), (-1, 8, 9), "stone"), ((1, 1, -1), (2, 8, 9), "stone"),
                      ((0, 1, 0), (0, 3, 5), "stone")], radius=1)
    fill(grid, (0, 1, 6), (0, 4, 6), kind, **side)
    Walker(grid, (0, 4, 2)).go((0, 1, 8))


@pytest.mark.parametrize("ice", ["ice", "packed_ice", "blue_ice", "slime_block", "stone"])
def test_does_not_slide_into_lava(ice):
    grid = make_grid([((-10, 0, -10), (14, 0, 14), "lava")], radius=1)
    fill(grid, (0, 0, 0), (0, 0, 7), ice)
    fill(grid, (0, 0, 7), (7, 0, 7), ice)
    walker = Walker(grid, (0, 1, 0))
    walker.go((7, 1, 7))
    if ice != "stone":
        assert abs(walker.body.x - 7.5) < 0.15  # it has stopped before it was there


@pytest.mark.parametrize("beyond", ["lava", "air"])
@pytest.mark.parametrize("ice", ["ice", "packed_ice", "slime_block"])
@pytest.mark.parametrize("below", ["stone", "packed_ice"])
@pytest.mark.parametrize("drop", [-1, 1, 2, 3])
@pytest.mark.parametrize("turn", [False, True])
def test_steps_from_ice_to_another_height(beyond, ice, below, drop, turn):
    """On the first try, and not further than to the target. Around it is lava, or a deep fall."""
    grid = make_grid([((-3, 0, -3), (12, 0, 9), "air" if beyond == "air" else "stone"),
                      ((-3, 1, -3), (12, 1, 9), beyond)], radius=1)
    fill(grid, (0, 6, 0), (4, 6, 0), ice)
    fill(grid, (5, 6 - drop, 0), (5, 6 - drop, 3 if turn else 0), below)
    Walker(grid, (0, 7, 0)).go((5, 7 - drop, 3 if turn else 0))


@pytest.mark.parametrize("ice", ["ice", "packed_ice", "blue_ice"])
@pytest.mark.parametrize("length", [1, 2, 3])
@pytest.mark.parametrize("up", [False, True])
def test_stairs_of_ice(ice, length, up):
    grid = make_grid(radius=1)
    for i in range(4):
        fill(grid, (i * length, 1, 0), ((i + 1) * length - 1, 4 - i, 0), ice)
    ends = (0, 5, 0), (4 * length + 1, 1, 0)
    start, goal = reversed(ends) if up else ends
    Walker(grid, start).go(goal)


@pytest.mark.parametrize("ground", ["packed_ice", "stone"])
def test_too_slow_to_move(ground):
    """With Slowness VII and more the speed is zero."""
    walker = Walker(make_grid([((-2, 1, 2), (4, 1, 2), "cactus")], ground=ground), (0, 1, 0))
    walker.body.attributes["movement_speed"] = 0.0
    avoid = set()
    with pytest.raises(Failed) as failure:
        walker.run(walk(walker.job, [utils.Vector(1, 1, 1)], avoid))
    assert failure.value.reason is Reason.STUCK
    assert (walker.body.direction.x, walker.body.direction.z) == (0, 0)  # no key is pressed after giving up
    walker.idle(5)
    assert abs(walker.body.x - 0.5) < 0.01


@pytest.mark.parametrize("kind", ["ladder", "vine"])
@pytest.mark.parametrize("start", [(0, 1, 1), (0, 1, 4), (-3, 1, 5), (-3, 1, 2), (0, 1, 5)])
def test_jumps_on_a_ladder_that_starts_above_the_ground(kind, start):
    grid = make_grid([((-3, 1, 6), (3, 5, 8), "stone")], radius=1)
    fill(grid, (0, 2, 5), (0, 5, 5), kind, **({"facing": "north"} if kind == "ladder" else {"south": "true"}))
    Walker(grid, start).go((0, 6, 7))


@pytest.mark.parametrize("facing", ["north", "south", "east", "west"])
@pytest.mark.parametrize("goal", [(-5, 1, 3), (5, 1, 3), (0, 1, 3)])
def test_gets_over_a_wall_from_stairs(facing, goal):
    """The wall is only half a block higher than the stairs, but there may be a gap between them."""
    wall = {"up": "true", "east": "low", "west": "low"}
    grid = make_grid([((-12, 1, 1), (12, 1, 1), "cobblestone_wall", wall),
                      ((0, 1, 0), (0, 1, 0), "oak_stairs", {"facing": facing, "half": "bottom"})], radius=1)
    Walker(grid, (-6, 1, -1)).go(goal)


def test_jumps_from_a_slab_on_a_ladder():
    """It is only half a block higher, but there is nothing to step on, only a pit."""
    grid = make_grid([((-3, 1, 6), (3, 5, 8), "stone"), ((0, 1, 4), (0, 1, 4), "stone_slab", {"type": "bottom"}),
                      ((0, 0, 5), (0, 0, 5), "air"), ((0, 2, 5), (0, 5, 5), "ladder", {"facing": "north"})], radius=1)
    Walker(grid, (0, 1.5, 4)).go((0, 6, 7))


def test_jumps_on_a_ladder_in_a_shaft():
    grid = make_grid([((-2, 1, 3), (2, 5, 8), "stone"), ((0, 1, 5), (0, 5, 5), "air"),
                      ((0, 2, 5), (0, 5, 5), "ladder", {"facing": "north"})], radius=1)
    Walker(grid, (0, 1, 5)).go((0, 6, 7))


@pytest.mark.parametrize("post,properties,top", [
    ("lantern", {"hanging": "false"}, 0.5625), ("candle", {}, 0.375), ("brewing_stand", {}, 0.875),
    ("end_rod", {"facing": "up"}, 1), ("iron_chain", {"axis": "y"}, 1), ("oak_fence", {}, 1.5),
])
def test_leaves_a_thin_post(post, properties, top):
    """It can get there by a teleport."""
    Walker(make_grid([((0, 1, 0), (0, 1, 0), post, properties)]), (0, 1 + top, 0)).go((4, 1, 0))


@pytest.mark.parametrize("small", ["lantern", "candle", "sea_pickle"])
def test_steps_over_small_things(small):
    properties = {"hanging": "false"} if small == "lantern" else {}
    grid = make_grid([((-1, 1, -1), (9, 4, 1), "stone"), ((0, 1, 0), (8, 3, 0), "air"),
                      ((4, 1, 0), (4, 1, 0), small, properties)], radius=1)
    Walker(grid, (0, 1, 0)).go((8, 1, 0))


@pytest.mark.parametrize("place,cell", [
    ((3.5, 1.0, 0.5), (3, 1, 0)),
    ((3.5, 2.6, 0.5), None),  # in a jump
    ((9.5, 1.4, 0.5), None),  # in a jump over a trench
    ((3.5, 1.0625, 0.5), (3, 1, 0)),  # a minecart on rails
    ((14.99, 2.05, 0.5), (14, 1, 0)),  # a minecart at the top of a slope
    ((13.5, 0.5, 0.5), (13, 0, 0)),  # a boat on water
    ((6.5, 1.0, 0.5), "beside"),  # the middle is over a deep hole, the legs beside it
])
def test_cell_under_a_vehicle(place, cell):
    grid = make_grid([((6, -40, 0), (6, 0, 0), "air"), ((8, -2, -3), (11, 0, 3), "air"),
                      ((13, 0, 0), (13, 0, 0), "water"),
                      ((14, 1, 0), (14, 1, 0), "powered_rail", {"shape": "ascending_east"})], radius=1)
    found = cell_under(grid, utils.Vector(*place))
    if cell is None:
        assert found is None
    elif cell == "beside":
        assert found.y == 1 and max(abs(found.x - 6), abs(found.z)) == 1
    else:
        assert found.tuple == cell


@pytest.mark.parametrize("post,properties,top", [
    ("cobblestone_wall", {"up": "true"}, None), ("cobblestone_wall", {"up": "true"}, "lantern"),
    ("stone", {}, "lantern"), ("stone", {}, "stone_slab"),
])
def test_walks_up_low_steps_after_a_turn(post, properties, top):
    """With a jump it would not have the time to stop moving to the side, and there is lava."""
    grid = make_grid([((-6, 1, -6), (14, 1, 12), "lava")], radius=1)
    for x, z in [(-1, 1), (0, 1), (1, 1), (2, 0), *((x, 1) for x in range(4, 10))]:
        fill(grid, (x, 1, z), (x, 3, z), "stone")
    fill(grid, (3, 1, 1), (3, 3, 1), post, **properties)
    if top:
        fill(grid, (3, 4, 1), (3, 4, 1), top, **({"hanging": "false"} if top == "lantern" else {"type": "bottom"}))
    Walker(grid, (0, 4, 1)).go((8, 4, 1))


def test_no_path():
    walker = Walker(make_grid([((5, 1, 5), (9, 4, 9), "stone")]), (0, 1, 0))
    avoid = {1}
    with pytest.raises(Failed) as failure:
        walker.run(travel(walker.job, utils.Vector(7, 2, 7), avoid=avoid))
    assert failure.value.reason is Reason.NO_PATH and avoid == set()


@pytest.mark.parametrize("height,pitch", [(5, -90), (-5, 90), (0, 7)])
def test_looks_straight_up_and_down(height, pitch):
    walker = Walker(make_grid(), (0, 1, 0))
    walker.body.yaw, walker.body.pitch = 30.0, 7.0
    walker.bot.turn_to_point(walker.body, walker.body.position_eyelevel.offset(dy=height))
    assert (walker.body.yaw, walker.body.pitch) == (30, pitch)


@pytest.mark.parametrize("block", ["farmland", "dirt_path", "soul_sand"])
@pytest.mark.parametrize("harm", ["lava", "cobweb"])
@pytest.mark.parametrize("corners", [[(5, 4)], [(4, 5)], [(5, 4), (4, 5)]])
def test_jumps_diagonally_within_one_cell(block, harm, corners):
    """The block is lower than a full one, but the head of the bot still gets to the third block above the ground."""
    grid = make_grid(radius=1)
    fill(grid, (0, 0, 0), (10, 0, 10), "stone")
    fill(grid, (5, 1, 5), (5, 1, 5), block)
    for x, z in corners:
        fill(grid, (x, 3, z), (x, 3, z), harm)
    Walker(grid, (4, 1, 4)).go((5, 1, 5))


def test_goes_diagonally_under_harm_above_the_jump():
    grid = make_grid(radius=1)
    fill(grid, (0, 0, 0), (10, 0, 10), "stone")
    fill(grid, (5, 1, 5), (5, 1, 5), "soul_sand")
    fill(grid, (5, 5, 4), (5, 5, 4), "lava")
    astar = AStar(grid, utils.Vector(4, 1, 4), [utils.Vector(5, 1, 5)])
    list(astar)
    assert len(astar.path) == 2


@pytest.mark.parametrize("near,steps", [
    ((6.5, 1.0, 6.5), 2), ((6.7, 1.0, 6.7), 1),  # to someone who stands there
    ((7.5, 1.0, 7.0), 1), ((8.0, 1.0, 8.0), 0),  # to a rider beside the last cell
])
def test_stops_near(near, steps):
    path = [utils.Vector(i, 1, i) for i in range(7)]
    near = utils.Vector(*near)
    assert shorten(path, near) == path[:len(path) - steps]
    assert shorten(path, near)[-1].offset(0.5, 0, 0.5).distance(near) <= 3


def test_stays_when_it_is_near():
    path = [utils.Vector(0, 1, 0), utils.Vector(1, 1, 0)]
    assert shorten(path, utils.Vector(1.5, 1, 0.5)) == []


def test_stuck_move_is_avoided():
    walker = Walker(make_grid(), (0, 1, 0))
    walker.body.attributes["movement_speed"] = 0.0
    avoid = set()
    with pytest.raises(Failed) as failure:
        walker.run(travel(walker.job, utils.Vector(3, 1, 0), avoid=avoid))
    assert failure.value.reason is Reason.STUCK
    assert avoid == {(utils.Vector(0, 1, 0), utils.Vector(1, 1, 0))}


def test_moves_to_avoid_are_forgotten_at_the_end():
    walker = Walker(make_grid(), (0, 1, 0))
    avoid = {(utils.Vector(0, 1, 0), utils.Vector(1, 1, 0))}
    walker.run(travel(walker.job, utils.Vector(3, 1, 0), avoid=avoid))
    assert walker.world.grid.standing_on(walker.body.aabb).tuple == (3, 1, 0) and avoid == set()


def test_long_search_lets_the_game_go_on(monkeypatch):
    """And its path is not used when somebody has pushed the bot away meanwhile."""
    monkeypatch.setattr(jobs, "SEARCH_TIME", 0)
    walker = Walker(make_grid([((3, 1, -20), (3, 4, 20), "stone")]), (0, 1, 0))
    action = travel(walker.job, utils.Vector(9, 1, 0))
    action.send(None)
    walker.body.set_xyz(-4.5, 1, 0.5)
    with pytest.raises(Failed) as failure:
        walker.run(action)
    assert failure.value.reason is Reason.MOVED


def test_way_that_has_changed():
    walker = Walker(make_grid(), (0, 1, 0))
    action = travel(walker.job, utils.Vector(5, 1, 0))
    for _ in range(3):
        action.send(None)
        walker.tick()
    fill(walker.world.grid, (1, 1, -5), (1, 3, 5), "stone")
    with pytest.raises(Failed) as failure:
        walker.run(action)
    assert failure.value.reason is Reason.BLOCKED


def test_does_not_slide_when_stopped():
    grid = make_grid(ground="packed_ice")
    walker = Walker(grid, (0, 1, 0))
    walker.body.velocities.x = 0.2
    walker.idle(60)
    assert walker.body.x < 1.6


def rough_terrain(seed, harm=None):
    """Columns of random height, among them spiral stairs with corners to slide from."""
    rng = random.Random(seed)
    grid = make_grid([((-2, 1, -2), (12, 9, 5), "stone"), ((0, 1, 0), (10, 9, 3), "air")], radius=1)
    for x in range(1, 10):
        for z in range(4):
            if height := rng.choice([0, 0, 0, 1, 1, 2, 3]):
                fill(grid, (x, 1, z), (x, height, z), "stone")
            if harm and rng.random() < 0.2:
                fill(grid, (x, height + 1, z), (x, height + 1, z), harm)
    return grid


@pytest.mark.parametrize("seed", [s for s in range(80) if s not in SEEDS_WITHOUT_PATH])
def test_rough_terrain(seed):
    Walker(rough_terrain(seed), (0, 1, 1)).go((10, 1, 1))


@pytest.mark.parametrize("seed", SEEDS_WITH_HARM)
def test_does_not_touch_harm_after_a_step(seed):
    """The bot must not go too far where there is something harmful behind the place it goes to."""
    Walker(rough_terrain(seed, "cactus"), (0, 1, 1)).go((10, 1, 1))


def cocoa_over_a_vine():
    """From a jungle: the bot hung on the vine, and there was no way from there."""
    grid = make_grid(radius=1)
    fill(grid, (1, 1, 0), (1, 6, 0), "jungle_log")
    fill(grid, (0, 1, 0), (0, 1, 0), "vine", east="true")
    fill(grid, (0, 2, 0), (0, 2, 0), "cocoa", facing="east", age="1")
    fill(grid, (0, 1, 1), (0, 1, 1), "vine", north="true")
    walker = Walker(grid, (-1, 1, 0))
    walker.body.set_xyz(0.2625, 1.921, 0.5012)
    return walker


def test_gets_out_of_a_cell_in_which_it_does_not_fit():
    walker = cocoa_over_a_vine()
    walker.run(travel(walker.job, utils.Vector(-5, 1, 4)))
    assert walker.world.grid.standing_on(walker.body.aabb).tuple == (-5, 1, 4)


@pytest.mark.parametrize("block", ["stone", "fire"])
def test_does_not_get_out_through_something(block):
    walker = cocoa_over_a_vine()
    fill(walker.world.grid, (0, 2, 0), (0, 2, 0), "cocoa", facing="east", age="0")
    walker.body.x, walker.body.on_ground = 0.35, False  # it touches neither the cocoa nor the block
    fill(walker.world.grid, (-1, 1, -1), (-1, 2, 1), block)
    fill(walker.world.grid, (0, 1, -1), (0, 2, -1), "stone")
    fill(walker.world.grid, (0, 1, 1), (0, 2, 1), "stone")
    job = walker.job
    job.pause_at = 0  # the search takes more than one tick
    with pytest.raises(Failed) as failed:
        walker.run(travel(job, utils.Vector(-5, 1, 4)))
    assert failed.value.reason is Reason.NO_PATH and walker.body.x == pytest.approx(0.35)


def test_does_not_fall_from_a_vine_beside_it():
    """The only cell beside it is a vine high above the ground. On the official server this fall has cost health."""
    grid = make_grid(radius=1)
    fill(grid, (1, 7, 0), (1, 12, 0), "jungle_log")
    fill(grid, (0, 7, 0), (0, 7, 0), "vine", east="true")
    fill(grid, (0, 8, 0), (0, 8, 0), "cocoa", facing="east", age="1")
    fill(grid, (-1, 7, -1), (-1, 7, -1), "stone")
    fill(grid, (-1, 7, 0), (-1, 7, 0), "vine", north="true")
    walker = Walker(grid, (-5, 1, 0))
    walker.body.set_xyz(0.2625, 7.921, 0.5012)
    try:
        walker.run(travel(walker.job, utils.Vector(-5, 1, 4)))
    except Failed:
        pass
    assert walker.body.y > 6


@pytest.mark.parametrize("harm", ["fire", "lava"])
def test_does_not_fall_into_something_while_it_gets_out(harm):
    """It sinks on the way, and a part of it is still over its old cell. So it goes to another one first."""
    walker = cocoa_over_a_vine()
    grid = walker.world.grid
    fill(grid, (-1, -1, -1), (0, -1, 1), "stone")
    fill(grid, (-1, 0, -1), (-1, 0, 1), "air")
    fill(grid, (0, 0, 0), (0, 0, 0), harm)
    walker.body.on_ground = False
    walker.run(travel(walker.job, utils.Vector(-1, 0, 0)))  # the walker looks at what it touches
    assert grid.standing_on(walker.body.aabb).tuple == (-1, 0, 0)


def test_gets_out_past_a_corner():
    """The bot goes along the cocoa. A box around the whole way would touch it."""
    walker = cocoa_over_a_vine()
    grid = walker.world.grid
    fill(grid, (-1, -2, -1), (-1, 0, 1), "air")
    fill(grid, (0, 1, 1), (0, 1, 1), "air")
    walker.body.set_xyz(0.1, 1, 0.95)
    walker.run(travel(walker.job, utils.Vector(0, 1, 1)))
    assert grid.standing_on(walker.body.aabb).tuple == (0, 1, 1)


def test_does_not_step_on_magma_while_it_gets_out():
    """The only cells to stand on are behind it."""
    walker = cocoa_over_a_vine()
    grid = walker.world.grid
    fill(grid, (0, 1, 1), (0, 1, 1), "air")
    for x, z in ((-1, 0), (0, 1), (0, -1)):
        fill(grid, (x, 0, z), (x, 0, z), "magma_block")
    x = walker.body.x
    with pytest.raises(Failed) as failed:
        walker.run(travel(walker.job, utils.Vector(-5, 1, 4)))
    assert failed.value.reason is Reason.NO_PATH and walker.body.x == pytest.approx(x)


@pytest.mark.parametrize("seed", [66, 120, 149, 349, 391, 410])
def test_does_not_touch_harm_after_a_step_when_it_runs(seed):
    Walker(rough_terrain(seed, "cactus"), (0, 1, 1)).go((10, 1, 1), sprints=True)


@pytest.mark.parametrize("drop", [1, 2, 3])
def test_does_not_run_over_a_narrow_block_below(drop):
    grid = make_grid([((-5, 3, 0), (0, 3, 0), "stone"), ((0, 0, 1), (0, 7, 1), "stone"),
                      ((1, 3 - drop, 0), (1, 3 - drop, 5), "cobblestone_wall")], ground=None, radius=1)
    Walker(grid, (-4, 4, 0)).go((1, 4 - drop, 5), sprints=True)


def turns_of(walker, path):
    """How far the bot turns its head in each tick of the way."""
    yaws, tick = [walker.body.yaw], walker.tick

    def count():
        tick()
        yaws.append(walker.body.yaw)
    walker.tick = count
    walker.run(walk(walker.job, path, set()))
    return [(b - a + 180) % 360 - 180 for a, b in itertools.pairwise(yaws)]


def test_looks_calmly_along_the_way():
    """Over open ground the cells are in turn straight ahead and at 45 degrees. It had turned to each of them at once,
    which made it hard to watch."""
    walker = Walker(make_grid(), (0, 1, 0))
    walker.body.yaw = -90.0
    path = [utils.Vector(x, 1, x // 2) for x in range(24)]
    turns = turns_of(walker, path)
    assert max(map(abs, turns)) < 6 and sum(map(abs, turns)) < 120
    assert -80 < walker.body.yaw < -45


def test_turns_around_like_a_head():
    walker = Walker(make_grid(), (0, 1, 0))
    walker.body.yaw = 90.0
    turns = turns_of(walker, [utils.Vector(x, 1, 0) for x in range(12)])
    assert max(map(abs, turns)) <= 15 and max(abs(b - a) for a, b in itertools.pairwise([0, *turns])) <= 3.001
    assert abs(sum(turns)) == pytest.approx(180, abs=2)


def test_goes_straight_over_open_ground():
    """The cells of the way are in turn straight ahead and at 45 degrees, and the bot went from the middle of one to
    that of the next."""
    walker, places = Walker(make_grid(), (0, 1, 0)), []
    tick = walker.tick

    def note():
        tick()
        places.append((walker.body.x - 0.5, walker.body.z - 0.5))
    walker.tick = note
    path = [utils.Vector(min(x, 12) + max(0, x - 12), 1, min(x, 12)) for x in range(25)]  # at 45 degrees, then ahead
    walker.run(walk(walker.job, path, set()))
    assert utils.Vector(24, 1, 12) == walker.world.grid.standing_on(walker.body.aabb)
    ways = [math.degrees(math.atan2(d - b, c - a)) for (a, b), (c, d) in itertools.pairwise(places[5:-15])]
    assert max(abs(b - a) for a, b in itertools.pairwise(ways)) < 8  # no corner


@pytest.mark.parametrize("change", ["hole", "wall", "lava", "step", "water", "ice"])
def test_goes_from_cell_to_cell_where_something_is_near(change):
    grid = make_grid()
    walker = Walker(grid, (0, 1, 0))
    path = [utils.Vector(x, 1, 0) for x in range(9)]
    space = GridSpace(grid)
    assert is_open_way(space, walker.body, path[8])
    if change == "hole":
        fill(grid, (4, -1, 0), (4, 0, 0), "air")
    else:
        y, name = {"wall": (1, "stone"), "lava": (0, "lava"), "step": (1, "stone_slab"), "water": (0, "water"),
                   "ice": (0, "ice")}[change]
        fill(grid, (4, y, 0), (4, y, 0), name)
    space = GridSpace(grid)
    assert not is_open_way(space, walker.body, path[8]) and is_open_way(space, walker.body, path[2])


@pytest.mark.parametrize("seed", range(25))
def test_gets_there_over_ground_with_things_in_the_way(seed):
    """It goes partly straight and partly from cell to cell, and touches no lava (the walker looks after that)."""
    rng, grid = random.Random(seed), make_grid()
    for _ in range(60):
        x, z = rng.randrange(-14, 15), rng.randrange(-14, 15)
        if max(abs(x), abs(z)) > 1:
            y, name = rng.choice([(1, "stone"), (1, "oak_fence"), (0, "lava"), (0, "air"), (1, "stone_slab"),
                                  (0, "ice")])
            fill(grid, (x, y, z), (x, y, z), name)
    walker, goals = Walker(grid, (0, 1, 0)), 0
    for _ in range(12):
        goal = utils.Vector(rng.randrange(-14, 15), 1, rng.randrange(-14, 15))
        start = grid.standing_on(walker.body.aabb)
        if walker.run(find_path(walker.job, start, [goal])) is not None:
            walker.run(travel(walker.job, goal))
            assert grid.standing_on(walker.body.aabb) == goal
            goals += 1
    assert goals > 3

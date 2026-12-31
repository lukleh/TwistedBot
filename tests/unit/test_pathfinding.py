import itertools

import pytest
from builder import fill, make_grid
from test_moving import rough_terrain

from twistedbot import config, pathfinding
from twistedbot.gridspace import GridSpace
from twistedbot.pathfinding import AStar
from twistedbot.utils import Vector


def find(grid, start=(0, 1, 0), goal=(6, 1, 0)):
    astar = AStar(grid, Vector(*start), [Vector(*goal)])
    for _ in astar:
        pass
    return None if astar.path is None else [c.tuple for c in astar.path]


def corridor(*changes):
    """The only way from x 0 to x 6 leads through z 0."""
    return make_grid([((-2, 1, -1), (8, 5, -1), "stone"), ((-2, 1, 1), (8, 5, 1), "stone"),
                      ((-2, 1, 0), (-2, 5, 0), "stone"), ((8, 1, 0), (8, 5, 0), "stone"), *changes])


def test_straight():
    assert find(corridor()) == [(x, 1, 0) for x in range(7)]


def test_shortest_way_around():
    grid = make_grid([((3, 1, -3), (3, 3, 1), "stone")])
    path = find(grid)
    assert (3, 1, 2) in path
    assert len(path) == 7


BLOCKED = {
    "wall": ("stone", 3), "fence": ("oak_fence", 1), "stone wall": ("cobblestone_wall", 1), "lava": ("lava", 1),
    "fire": ("fire", 1), "cactus": ("cactus", 1), "cobweb": ("cobweb", 2), "berries": ("sweet_berry_bush", 1),
    "powder snow": ("powder_snow", 1), "glass pane": ("glass_pane", 2), "closed gate": ("oak_fence_gate", 1),
    "closed door": ("oak_door", 2), "campfire": ("campfire", 1), "portal": ("nether_portal", 2),
}


@pytest.mark.parametrize("name", BLOCKED)
def test_blocked(name):
    block, height = BLOCKED[name]
    properties = {"open": "false", "facing": "east"} if "closed" in name else {}
    grid = corridor(((3, 1, 0), (3, height, 0), block, properties))
    assert find(grid) is None


@pytest.mark.parametrize("ground", ["lava", "magma_block", "cactus"])
def test_dangerous_ground(ground):
    # Wide enough not to be jumped over, and nothing below to fall to.
    assert find(corridor(((2, 0, 0), (4, 0, 0), ground))) is None


PASSABLE = {
    "one block": ("stone", {}), "slab": ("stone_slab", {"type": "bottom"}), "stairs": ("oak_stairs", {}),
    "carpet": ("red_carpet", {}), "tall grass": ("short_grass", {}), "sign": ("oak_sign", {}),
    "torch": ("torch", {}), "water": ("water", {"level": "0"}), "rail": ("rail", {}),
    "open gate": ("oak_fence_gate", {"open": "true", "facing": "east"}),
}


@pytest.mark.parametrize("name", PASSABLE)
def test_passable(name):
    block, properties = PASSABLE[name]
    assert find(corridor(((3, 1, 0), (3, 1, 0), block, properties)))


@pytest.mark.parametrize("ground,block,possible", [
    ("farmland", "stone", True), ("dirt_path", "stone", True), ("soul_sand", "stone", True),
    ("honey_block", "stone", False), ("honey_block", "stone_slab", True), ("stone", "stone", True),
])
def test_step_up_from_ground_that_is_lower(ground, block, possible):
    """A jump reaches 1.25; from honey only half as strong."""
    grid = corridor(((-1, 0, 0), (3, 0, 0), ground), ((4, 1, 0), (7, 1, 0), "stone"), ((4, 0, 0), (7, 0, 0), "stone"))
    if block == "stone_slab":
        fill(grid, (4, 1, 0), (7, 1, 0), "stone_slab", type="bottom")
    start = (0, 1, 0) if ground == "stone" else (0, 0, 0)
    goal = (6, 2, 0) if block == "stone" else (6, 1, 0)
    assert bool(find(grid, start=start, goal=goal)) == possible


@pytest.mark.parametrize("entrance", ["stone", "farmland"])
def test_goes_around_to_a_field(entrance):
    """Down a block the bot would spoil it. When there is no other way, it goes down."""
    grid = make_grid([((1, 0, -8), (9, 0, 8), "farmland"), ((-4, 1, -8), (0, 1, 8), "stone"),
                      ((1, 0, 6), (1, 0, 6), entrance), ((-4, 1, -9), (10, 4, -9), "stone"),
                      ((-4, 1, 9), (10, 4, 9), "stone"), ((10, 1, -9), (10, 4, 9), "stone"),
                      ((-5, 1, -9), (-5, 4, 9), "stone")], radius=2)
    path = AStar(grid, Vector(-1, 2, 0), [Vector(4, 0, 0)])
    for _ in path:
        pass
    states = [path.graph.get_state_coords(coords) for coords in path.path]
    assert sum(path.graph.spoils_farmland(a, b) for a, b in itertools.pairwise(states)) == (entrance == "farmland")


def falls_on_a_long_way(*changes):
    """How often the bot falls on a field. The way starts a block higher and is nearly as long as the search goes."""
    way = [((-30, 0, 0), (30, 0, 0)), ((30, 0, 0), (30, 0, 4)), ((-30, 0, 4), (30, 0, 4)), ((-30, 0, 4), (-30, 0, 8)),
           ((-30, 0, 8), (-18, 0, 8))]
    grid = make_grid([*((*part, "stone") for part in way), ((-30, 1, 0), (-30, 1, 0), "stone"),
                      ((-29, 0, 0), (-29, 0, 0), "farmland"), *changes], ground=None)
    search = AStar(grid, Vector(-30, 2, 0), [Vector(-18, 1, 8)])
    for _ in search:
        pass
    states = [search.graph.get_state_coords(coords) for coords in search.path]
    return sum(search.graph.spoils_farmland(a, b) for a, b in itertools.pairwise(states))


def test_field_on_a_long_way_without_another():
    """What a fall on the field costs must not make the way too long, nor let the bot fall on the next one."""
    assert falls_on_a_long_way() == 1
    second = ((-1, 1, 0), (-1, 1, 0), "stone"), ((0, 0, 0), (0, 0, 0), "farmland")
    assert falls_on_a_long_way(*second) == 2
    assert falls_on_a_long_way(*second, ((0, 0, -1), (0, 0, -1), "stone")) == 1


def test_field_when_the_way_around_is_too_long():
    """It costs less than the fall, but it is longer than the search goes."""
    around = (((-30, 1, -7), (-30, 1, -1), "stone"), ((-29, 1, -7), (-29, 1, -7), "stone"),
              ((-28, 0, -7), (-28, 0, -1), "stone"))
    assert falls_on_a_long_way(*around) == 1


def test_field_after_a_lake_with_a_long_way_around():
    """It swims because the way around is too long, but that is no reason to fall on the field."""
    lake = (((-29, 0, 0), (-24, 0, 0), "water"), ((-30, 1, -7), (-30, 1, -1), "stone"),
            ((-30, 1, -7), (-23, 1, -7), "stone"), ((-23, 0, -7), (-23, 0, -1), "stone"))
    second = ((-1, 1, 0), (-1, 1, 0), "stone"), ((0, 0, 0), (0, 0, 0), "farmland")
    assert falls_on_a_long_way(*lake, *second, ((0, 0, -1), (0, 0, -1), "stone")) == 0


def swum(*lakes):
    """How many cells of water the way from (0, 1, 0) to (12, 1, 0) goes through."""
    grid = make_grid([(first, last, "water") for first, last in lakes], radius=2)
    search = AStar(grid, Vector(0, 1, 0), [Vector(12, 1, 0)])
    for _ in search:
        pass
    return sum(search.graph.get_state_coords(coords).block.is_water for coords in search.path)


def test_goes_around_a_lake():
    assert swum(((3, 0, -6), (8, 0, 6))) == 0


def test_swims_when_the_way_around_is_much_longer():
    assert swum(((3, 0, -32), (6, 0, 31))) == 4  # to the edge of what it knows


def test_swims_where_the_water_is_narrow():
    assert swum(((3, 0, -32), (8, 0, 3)), ((5, 0, 4), (5, 0, 31))) == 1


@pytest.mark.parametrize("harm", ["lava", "fire", "cobweb"])
def test_harm_at_the_head(harm):
    # going down from a block
    down = corridor(((0, 1, 0), (2, 1, 0), "stone"), ((3, 3, 0), (3, 3, 0), harm))
    assert find(down, start=(0, 2, 0)) is None
    # jumping up, the head gets over three blocks
    up = corridor(((3, 1, 0), (7, 1, 0), "stone"), ((2, 4, 0), (2, 4, 0), harm))
    assert find(up, goal=(6, 2, 0)) is None
    # walking under it is all right
    assert find(corridor(((3, 3, 0), (3, 3, 0), harm)))


@pytest.mark.parametrize("post,properties", [
    ("brewing_stand", {}), ("lightning_rod", {"facing": "up"}), ("sulfur_spike", {}), ("lava_cauldron", {}),
])
def test_does_not_step_on(post, properties):
    assert find(corridor(((3, 1, 0), (3, 1, 0), post, properties))) is None


def test_long_way_around_near_goal():
    assert find(make_grid([((2, 1, -20), (2, 3, 20), "stone")], radius=3), goal=(4, 1, 0))


def test_avoids_given_move():
    grid = make_grid()
    move = Vector(2, 1, 0), Vector(3, 1, 0)
    astar = AStar(grid, Vector(0, 1, 0), [Vector(6, 1, 0)], {move})
    list(astar)
    assert move not in list(itertools.pairwise(astar.path))
    assert len(astar.path) == 7


def test_low_ceiling():
    assert find(corridor(((3, 3, 0), (3, 3, 0), "stone")))
    assert find(corridor(((3, 2, 0), (3, 2, 0), "stone"))) is None
    # There is no room to jump on the block.
    assert find(corridor(((3, 1, 0), (3, 1, 0), "stone"), ((2, 3, 0), (2, 3, 0), "stone"))) is None


@pytest.mark.parametrize("depth,possible", [(3, True), (4, False)])
def test_falls_only_from_a_safe_height(depth, possible):
    grid = make_grid([((1, 0, -32), (31, 0, 31), "air"), ((1, -depth, -32), (31, -depth, 31), "stone")])
    assert bool(find(grid, goal=(6, 1 - depth, 0))) == possible


def test_ladder_both_ways():
    grid = make_grid([((3, 1, -32), (31, 5, 31), "stone"), ((2, 1, 0), (2, 5, 0), "ladder", {"facing": "west"})])
    up = find(grid, goal=(5, 6, 0))
    assert (2, 5, 0) in up
    assert find(grid, start=(5, 6, 0), goal=(0, 1, 0))
    fill(grid, (2, 1, 0), (2, 5, 0), "air")
    assert find(grid, goal=(5, 6, 0)) is None


def test_corners_are_not_cut():
    grid = make_grid([((1, 1, 0), (1, 2, 0), "stone")])
    path = find(grid, goal=(1, 1, 1))
    assert path == [(0, 1, 0), (0, 1, 1), (1, 1, 1)]


def test_does_not_leave_loaded_chunks():
    assert find(make_grid(), goal=(40, 1, 0)) is None


def test_steps_follow_each_other():
    grid = make_grid([((2, 1, -4), (4, 1, 4), "stone"), ((3, 2, -4), (3, 2, 4), "stone_slab", {"type": "bottom"})])
    path = find(grid)
    for a, b in itertools.pairwise(path):
        assert max(abs(a[0] - b[0]), abs(a[2] - b[2])) <= 1
    assert path[-1] == (6, 1, 0)


@pytest.mark.parametrize("name,limit,was_cut_off", [
    ("PATHFIND_MAX_NODES", 5, True), ("PATHFIND_MIN_LIMIT", 3, True), ("PATHFIND_MIN_LIMIT", 150, False)])
def test_knows_whether_it_has_seen_all(monkeypatch, name, limit, was_cut_off):
    monkeypatch.setattr(config, name, limit)
    astar = AStar(corridor(((7, 1, 0), (7, 3, 0), "stone")), Vector(0, 1, 0), [Vector(0, 2, 0)])
    for _ in astar:
        pass
    assert astar.path is None and astar.was_cut_off == was_cut_off


def search(grid, goal, start=(0, 1, 0), **options):
    astar = AStar(grid, Vector(*start), [Vector(*goal)], **options)
    for _ in astar:
        pass
    return astar


def test_soon_knows_that_there_is_no_way_up_to_a_branch():
    """A log lay on one, three blocks from the bot. It searched for more than a minute, in the dark among monsters."""
    grid = make_grid([((2, 4, 0), (4, 4, 0), "stone")], radius=6)
    astar = search(grid, (3, 5, 0))
    assert astar.path is None and astar.was_cut_off and len(astar.closed) <= 300
    whole = search(grid, (3, 5, 0), needs_all=True)
    assert whole.path is None and len(whole.closed) > 10000


def test_goal_that_only_a_long_way_leads_to():
    """The search looks from the goal after a while, and that must not stop it: from a pit with one way in, from the
    other side of a wall, and up a stair."""
    wall = make_grid([((3, 1, -40), (3, 3, 40), "stone")], radius=4)
    assert len(search(wall, (6, 1, 0)).path) > 40
    pit = make_grid([((20, 1, -5), (30, 4, 5), "stone"), ((21, 1, -4), (29, 4, 4), "air"),
                     ((30, 1, 0), (30, 2, 0), "air")], radius=4)
    assert search(pit, (25, 1, 0)).path is not None
    stair = make_grid([((10 + i, 1, 0), (10 + i, 1 + i, 0), "stone") for i in range(12)], radius=4)
    assert search(stair, (21, 13, 0)).path is not None


def test_leading_to_is_the_way_against():
    """Over rough ground: what leads to a cell is what has it as a neighbour."""
    grid = rough_terrain(7)
    space = GridSpace(grid, start=Vector(0, 1, 0))
    cells = [Vector(x, y, z) for x in range(-6, 7) for z in range(-6, 7) for y in range(0, 6)]
    states = [state for state in map(space.get_state_coords, cells) if state.is_reachable]
    there = {(state.coords, to.coords) for state in states for to in space.neighbours_of(state.coords)}
    back = {(state.coords, to.coords) for to in states for state in space.leading_to(to)}
    inside = {state.coords for state in states}
    there = {pair for pair in there if set(pair) <= inside}
    back = {pair for pair in back if set(pair) <= inside}
    assert len(there) > 200 and there == back


def test_long_search_goes_on_to_the_goal(monkeypatch):
    """Behind walls with one gap in each. It stays near the shortest way, and does not look at everything."""
    walls = [part for x in range(8, 72, 8) for gap in [12 if x % 16 else -12] for part in (
        ((x, 1, -40), (x, 4, gap - 1), "stone"), ((x, 1, gap + 1), (x, 4, 40), "stone"))]
    grid = make_grid(walls, radius=5)

    def search():
        astar = AStar(grid, Vector(0, 1, 0), [Vector(76, 1, z) for z in range(-3, 4)])
        for _ in astar:
            pass
        return len(astar.closed), len(astar.path)
    cells, steps = search()
    monkeypatch.setattr(pathfinding, "LONG_SEARCH", 10 ** 9)
    all_cells, shortest = search()
    assert cells < all_cells * 0.7 and steps < shortest * 1.2


@pytest.mark.parametrize("goals", [[(9, 1, 4)], [(9, 1, 4), (10, 1, 5), (-20, 1, 3), (0, 1, -30)]])
def test_estimate_is_never_too_much(goals):
    astar = AStar(make_grid(), Vector(0, 1, 0), [Vector(*goal) for goal in goals])
    for x, z in itertools.product(range(-24, 25, 3), repeat=2):
        ways = [(abs(x - a), abs(z - b)) for a, _, b in goals]
        least = min(max(way) + (2 ** 0.5 - 1) * min(way) for way in ways)
        assert astar._estimate(Vector(x, 1, z)) <= least + 1e-9

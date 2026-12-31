"""The graph for long ways has to say the same as the search from cell to cell."""

import asyncio
import itertools
import random
from types import SimpleNamespace

import pytest
from builder import fill, find_state, make_grid

from twistedbot import areas, moving
from twistedbot.areas import SIZE, Areas, Route, section_of
from twistedbot.gridspace import GridSpace
from twistedbot.pathfinding import AStar
from twistedbot.utils import Vector


def rough_terrain(rng):
    """Rocks with flat tops, holes, and roofs over some of it. It lies over the borders of eight sections."""
    grid = make_grid([((-20, -6, -20), (20, 0, 20), "stone")])
    for _ in range(60):
        x, z, height = rng.randrange(-20, 18), rng.randrange(-20, 18), rng.choice([1, 1, 2, 3, 4])
        fill(grid, (x, 1, z), (x + rng.randrange(6), height, z + rng.randrange(6)), "stone")
    for _ in range(12):
        x, z, depth = rng.randrange(-20, 18), rng.randrange(-20, 18), rng.choice([1, 2, 3, 4, 5])
        fill(grid, (x, 1 - depth, z), (x + rng.randrange(6), 0, z + rng.randrange(6)), "air")
    for _ in range(6):
        x, z = rng.randrange(-20, 14), rng.randrange(-20, 14)
        fill(grid, (x, 5, z), (x + 6, 5, z + 6), "stone")
    return grid


def run(search):
    for _ in search:
        pass
    return search


def route(grid, start, goals, **kwargs):
    grid.areas = grid.areas or Areas(grid)
    return run(Route(grid.areas, start, goals, **kwargs))


def standing(grid, reach=20, low=-4, high=8):
    space = GridSpace(grid)
    return [Vector(x, y, z) for x in range(-reach, reach) for z in range(-reach, reach) for y in range(low, high)
            if space.get_state(x, y, z).is_reachable]


def agrees(grid, start, goal, both_ways):
    found = route(grid, start, [goal], both_ways=both_ways)
    exact = run(AStar(grid, start, [goal], both_ways=both_ways))
    if exact.path is None:
        assert found.cells is None, (start, goal)
    else:
        assert found.cells is not None and not found.is_done, (start, goal)
        assert run(AStar(grid, start, [goal], both_ways=both_ways, among=found.cells)).path[-1] == goal
    return exact.path is not None


@pytest.mark.parametrize("seed", range(8))
def test_says_the_same_as_the_search(seed):
    """Also after blocks have changed, when only some sections are divided again."""
    rng = random.Random(seed)
    grid = rough_terrain(rng)
    results = set()
    for _ in range(3):
        cells = standing(grid)
        for _ in range(6):
            results.add(agrees(grid, *rng.sample(cells, 2), both_ways=rng.random() < 0.5))
        for _ in range(25):
            x, y, z = rng.randrange(-18, 18), rng.randrange(-1, 5), rng.randrange(-18, 18)
            grid.change_block(x, y, z, find_state(rng.choice(["air", "stone", "oak_fence", "ladder", "cactus"])))
    assert True in results


def test_cave_under_the_ground_is_another_area():
    grid = make_grid([((-20, -12, -20), (20, 0, 20), "stone"), ((-6, -8, -6), (6, -6, 6), "air")])
    cave, above = Vector(0, -8, 0), Vector(0, 1, 0)
    found = route(grid, above, [cave])
    assert found.cells is None
    assert not any(cave in area.cells for area in found.closed)


def test_drop_leads_only_down():
    """From a rock, three blocks high."""
    grid = make_grid([((0, 1, 0), (4, 3, 4), "stone")])
    top, ground = Vector(2, 4, 2), Vector(10, 1, 2)
    assert route(grid, top, [ground]).cells
    assert route(grid, ground, [top]).cells is None
    assert route(grid, top, [ground], both_ways=True).cells is None


def test_divides_only_what_a_way_needs_and_what_has_changed(monkeypatch):
    grid = make_grid(radius=5)
    start, goal = Vector(0, 1, 0), Vector(40, 1, 0)
    route(grid, start, [goal])
    first = dict(grid.areas.sections)
    assert 3 <= len(first) <= 12
    route(grid, start, [goal])
    assert grid.areas.sections == first
    fill(grid, (24, 1, 8), (24, 1, 8), "stone")
    gone = first.keys() - grid.areas.sections.keys()
    assert gone and gone <= {section_of(Vector(24, y, 8)) for y in (1, -1)}
    route(grid, start, [goal])
    again = {key for key, section in grid.areas.sections.items() if first.get(key) is not section}
    assert again and all(abs(key[0] * SIZE - 16) < SIZE for key in again)


def test_change_while_it_divides_is_not_lost():
    grid = make_grid()
    grid.areas = Areas(grid)
    dividing = grid.areas.divide((0, 0, 0))
    next(dividing)
    fill(grid, (4, 1, 4), (4, 3, 4), "stone")
    run(dividing)
    assert (0, 0, 0) not in grid.areas.sections


def test_is_done_when_it_has_seen_all():
    walled = make_grid([((-9, 1, -9), (9, 4, -9), "stone"), ((-9, 1, 9), (9, 4, 9), "stone"),
                        ((-9, 1, -9), (-9, 4, 9), "stone"), ((9, 1, -9), (9, 4, 9), "stone")])
    assert route(walled, Vector(0, 1, 0), [Vector(20, 1, 0)]).is_done
    island = Vector(0, 20, 0)
    grid = make_grid([((0, 19, 0), (0, 19, 0), "stone")])
    assert route(grid, Vector(5, 1, 5), [island]).is_done
    assert route(walled, Vector(0, 1, 0), [Vector(500, 1, 0)]).is_done


def test_gives_up_and_goes_on_the_next_time(monkeypatch):
    """The sea has thousands of cells in each section. What it has looked at counts for the next search."""
    monkeypatch.setattr(areas, "MAX_NEW", 1500)
    grid = make_grid([((-48, -4, -16), (63, 0, 15), "water")], radius=4)
    start, goal = Vector(-40, 0, 0), Vector(60, 0, 0)
    first = route(grid, start, [goal])
    assert first.cells is None and not first.is_done and len(grid.areas.sections) < 6
    for _ in range(20):
        if route(grid, start, [goal]).cells:
            break
    else:
        raise AssertionError("it never gets there")


@pytest.mark.parametrize("is_closed", [True, False])
def test_does_not_search_everything_for_a_closed_place(world, monkeypatch, is_closed):
    """Ore in the rock with a hole beside it. When the graph gives up, a look from there is enough."""
    monkeypatch.setattr(areas, "MAX_NEW", 0)
    monkeypatch.setattr(areas, "A_FEW", 1)
    world.dimension.grid = world.sign_waypoints.grid = make_grid([
        ((-48, -20, -48), (48, 0, 48), "stone"), ((20, -9, 20), (21, -7, 20), "air"),
        *([] if is_closed else [((20 + i, -8 + i, 21), (20 + i, 4, 21), "air") for i in range(9)])], radius=3)
    found, area, done = [], moving.Area(), []
    search = AStar._search

    def count(self):
        yield from search(self)
        done.append(len(self.closed))
    monkeypatch.setattr(AStar, "_search", count)

    async def go():
        found.append(await moving.find_path(SimpleNamespace(world=world, pause=pause), Vector(-20, 1, -20),
                                            [Vector(20, -9, 20)], area=area))
    asyncio.run(go())
    assert (found[0] is None) is is_closed
    if is_closed:
        assert not done and not area.is_whole and len(area.cells) >= 1000


@pytest.mark.parametrize("has_gap", [True, False])
def test_long_search_asks_the_graph(world, monkeypatch, has_gap):
    """Behind long walls. Without a gap in the last one it knows soon that there is no way, and where it can get to."""
    walls = [part for x, gap in ((8, -20), (16, 20), (24, -20), (32, 20 if has_gap else 99)) for part in (
        ((x, 1, -32), (x, 4, min(gap - 1, 47)), "stone"), ((x, 1, gap + 1), (x, 4, 47), "stone"))]
    around = [((-32, 1, -32), (47, 4, -32), "stone"), ((-32, 1, 47), (47, 4, 47), "stone"),
              ((-32, 1, -32), (-32, 4, 47), "stone"), ((47, 1, -32), (47, 4, 47), "stone")]
    world.dimension.grid = world.sign_waypoints.grid = make_grid(
        [w for w in walls if w[0][2] <= w[1][2]] + around, radius=3)
    asked, area, found = [], moving.Area(), []
    search_areas = moving.search_areas

    async def ask(*args):
        asked.append(await search_areas(*args))
        return asked[-1]
    monkeypatch.setattr(moving, "search_areas", ask)
    job = SimpleNamespace(world=world, pause=pause)
    goal = Vector(40, 1, 0)

    async def go():
        found.append(await moving.find_path(job, Vector(0, 1, 0), [goal], area=area))
    asyncio.run(go())
    assert 1 <= len(asked) <= 2  # it learns a part of the ground before the search over cells, and then the rest
    if has_gap:
        assert found[0][-1] == goal and found[0][0] == Vector(0, 1, 0)
        assert all(GridSpace(world.grid).can_go(*(GridSpace(world.grid).get_state_coords(c) for c in pair))
                   for pair in itertools.pairwise(found[0]))
    else:
        assert found == [None] and area.is_whole and Vector(30, 1, 0) in area.cells and goal not in area.cells


async def pause():
    pass

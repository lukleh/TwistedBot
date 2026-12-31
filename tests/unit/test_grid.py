"""The quick check for free space against the plain one."""

import random

from builder import fill, make_grid

from twistedbot.axisbox import AABB
from twistedbot.gridspace import GridSpace

KINDS = [("stone", {}), ("oak_fence", {}), ("oak_slab", {"type": "bottom"}), ("oak_slab", {"type": "top"}),
         ("white_carpet", {}), ("short_grass", {}), ("lantern", {}), ("oak_stairs", {}), ("lava", {}), ("ladder", {})]


def landscape(rand):
    grid = make_grid(radius=1)
    for _ in range(500):
        x, y, z = rand.randint(-9, 8), rand.randint(1, 5), rand.randint(-9, 8)
        name, properties = rand.choice(KINDS)
        fill(grid, (x, y, z), (x, y, z), name, **properties)
    return grid


def test_free_is_what_no_box_collides_with():
    rand, answers = random.Random(1), []
    grid = landscape(rand)
    for _ in range(20000):
        x, y, z = (rand.choice((rand.uniform(low, high), rand.randint(low, high) + rand.choice((0, 0.2, 0.5, 1e-7))))
                   for low, high in ((-18, 17), (-1, 7), (-18, 17)))  # also beyond the chunks and on the borders
        box = AABB(x, y, z, x + rand.choice((0.4, 0.6, 1, 1.6)), y + rand.choice((0.5, 1, 1.8, 3)), z + 0.6)
        answers.append(grid.is_free(box))
        assert answers[-1] == (not any(other.collides(box) for other in grid.collision_aabbs_in(box))), box
    assert 2000 < sum(answers) < 18000


def test_what_a_space_remembers_does_not_change_its_answers():
    """Asked in another order, and by a space that has no memory."""
    rand = random.Random(2)
    grid = landscape(rand)
    space = GridSpace(grid)
    cells = [(x, y, z) for x in range(-8, 8) for y in range(1, 5) for z in range(-8, 8)]
    rand.shuffle(cells)
    found = 0
    for cell in cells:
        state = space.get_state(*cell)
        fresh = GridSpace(grid)
        ways = [there.coords for there in space.neighbours_of(state.coords)]
        assert ways == [there.coords for there in fresh.neighbours_of(state.coords)]
        found += len(ways)
    assert found > 500

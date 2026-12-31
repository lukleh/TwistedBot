"""Places that the bot knows by a name, and the trails between them.

A search over single cells is too slow for a long way, and the server shows only what is near. So the bot remembers
points of the ways that it has walked and how they are connected. A long way goes from point to point, and only between
two of them the bot searches, with what it sees then.
"""

import heapq
import itertools

from . import logbot
from .collecting import pick_up
from .gridspace import GridSpace
from .jobs import Failed, Reason, skill
from .moving import travel

log = logbot.getlogger("PLACES")

EVERY_TICKS = 10
JUST_NOW = 40  # ticks
SPACING = 8  # blocks between two points
SAME = 5  # blocks; a point so near stands for this place too
TELEPORTED = 20  # blocks since the last look; the bot has not walked there
NEAR = 32  # blocks from a trail to where the bot is or wants to go
BESIDE_TRAIL = 4  # a block beside the trail counts as so many on it
LEG = 3  # points that it goes at once
AROUND_POINT = 2  # blocks
LOADING_TICKS = 100
MAX_BROKEN = 10  # parts of the trails that it finds broken on one way

MAX_MINES = 20

DIED = "where I died"
DROPS_NEAR = 6  # blocks


class Trails:
    """Of one dimension."""

    def __init__(self):
        self.links = {}  # {point: {point: blocks}}
        self.squares = {}  # points by where they are, to find those near a place
        self.here = None
        self.last = None  # where the bot was when it looked

    @classmethod
    def of(cls, points, links):
        """From what was written down."""
        trails = cls()
        for point in points:
            trails.add(point)
        for a, b in links:
            trails.link(a, b)
        return trails

    def add(self, point):
        self.links[point] = {}
        self.squares.setdefault(square(point), []).append(point)

    def link(self, a, b):
        self.links[a][b] = self.links[b][a] = a.distance(b)

    def leave(self):
        """What comes next is not reached from here on foot."""
        self.here = self.last = None

    def step(self, cell):
        """The bot stands there."""
        if self.last is not None and cell.distance(self.last) > TELEPORTED:
            self.leave()
        self.last = cell
        if self.here is not None and cell.distance(self.here) < SPACING:
            return
        point = self.nearest(cell, SAME)
        if point is None:
            point = cell
            self.add(point)
        if self.here is not None and self.here != point:
            self.link(point, self.here)
        self.here = point

    def near(self, cell, most):
        """Points and how far they are."""
        reach = int(most // SPACING) + 1
        x, z = square(cell)
        for dx in range(-reach, reach + 1):
            for dz in range(-reach, reach + 1):
                for point in self.squares.get((x + dx, z + dz), ()):
                    if (far := point.distance(cell)) <= most:
                        yield point, far

    def nearest(self, cell, most):
        return min(self.near(cell, most), key=lambda found: found[1], default=(None, 0))[0]

    def forget(self, a, b):
        """There is no way any more."""
        self.links[a].pop(b, None)
        self.links[b].pop(a, None)

    def route(self, start, goal, closed=()):
        """The points on the shortest known way, or None. The ground between a place and the trail is not known, so it
        leaves the trail as near to the place as it can. Closed are points that it cannot get to from the start, and
        those from which it cannot get to the goal."""
        order = itertools.count()
        ends = {point: BESIDE_TRAIL * far for point, far in self.near(goal, NEAR) if (point, goal) not in closed}
        came_from = {}
        waiting = [(BESIDE_TRAIL * far, next(order), point, None) for point, far in self.near(start, NEAR)
                   if (start, point) not in closed]
        heapq.heapify(waiting)
        while waiting:
            length, _, point, before = heapq.heappop(waiting)
            if point in came_from:
                continue
            came_from[point] = before
            if point == goal and before in ends or point in ends and not ends[point]:
                way = [point] if point in self.links else []
                while (point := came_from[point]) is not None:
                    way.append(point)
                return way[::-1]
            if point in ends:
                heapq.heappush(waiting, (length + ends[point], next(order), goal, point))
            for other, more in self.links.get(point, {}).items():
                if other not in came_from:
                    heapq.heappush(waiting, (length + more, next(order), other, point))
        return None


def square(cell):
    return cell.x // SPACING, cell.z // SPACING


class Places:
    """All that the bot remembers of where things are."""

    def __init__(self):
        self.named = {}  # {name: (name of the dimension, coords)}
        self.trails = {}  # by the name of the dimension
        self.home = None  # the house that it has built, see home.py
        self.chest = None  # how many of each it has put into the chest there, or None without one
        self.mines = {}  # the ends of the stairs that it has dug, by the name of the dimension
        self.had_things_at = None  # tick

    def trails_of(self, world):
        return self.trails.setdefault(world.dimension.name, Trails())

    def look(self, world):
        """Called in each tick in which the bot moves by itself."""
        if world.game_ticks % EVERY_TICKS:
            return
        cell = world.grid.standing_on(world.bot.bot_object.aabb)
        if cell is not None:
            self.trails_of(world).step(cell)
        if any(world.inventory.occupied_slots()):
            self.had_things_at = world.game_ticks

    def on_death(self, world):
        """The server takes the things out of the inventory before it says that the bot is dead. Nothing is remembered
        when it dies again on the way to them, without any."""
        if self.had_things_at is not None and world.game_ticks - self.had_things_at <= JUST_NOW:
            self.remember(world, DIED, world.bot.bot_object.position.grid_shift())
        self.had_things_at = None

    def leave(self):
        for trails in self.trails.values():
            trails.leave()

    def remember(self, world, name, coords):
        self.named[name] = world.dimension.name, coords
        log.msg(f"{name} is at {coords}")

    def dug_stairs(self, world, start, end):
        """The end of a mine takes the place of the one from which the bot has dug on."""
        mines = self.mines.setdefault(world.dimension.name, [])
        mines[:] = [mine for mine in mines if mine != start][1 - MAX_MINES:] + [end]

    def mine_near(self, world, most):
        """The nearest one, for who has to dig stairs, or None."""
        here = world.bot.bot_object.position
        mines = [mine for mine in self.mines.get(world.dimension.name, ()) if mine.distance(here) <= most]
        return min(mines, key=lambda mine: mine.distance(here), default=None)

    def forget_mine(self, world, mine):
        self.mines[world.dimension.name].remove(mine)

    def find(self, world, name):
        dimension, coords = self.named.get(name, (None, None))
        return coords if dimension == world.dimension.name else None


@skill("go to place", title=lambda world, name: f"go to {name}")
async def go_to_place(job, name):
    coords = job.bot.places.find(job.world, name)
    if coords is None:
        raise Failed(Reason.NOT_FOUND, f"I do not know where {name} is")
    await go_far(job, coords)


async def go_far(job, coords):
    """To the place, or beside it. Over the trails when it is not near."""
    trails = job.bot.places.trails_of(job.world)
    if job.body.position.distance(coords) <= NEAR and await goes_beside(job, coords):
        return
    closed = set()
    for _ in range(MAX_BROKEN):
        start = job.body.position.grid_shift()
        route = trails.route(start, coords, closed)
        if route is None:
            raise Failed(Reason.NO_PATH, "I do not know a way there")
        log.msg(f"over {len(route)} points to {coords}")
        if not await goes_beside(job, route[0]):
            closed.add((start, route[0]))
        elif broken := await follow(job, route):
            trails.forget(*broken)
        elif await goes_beside(job, coords):
            return
        else:
            closed.add((route[-1], coords))
    raise Failed(Reason.NO_PATH, "too much has changed on the way that I know")


async def follow(job, route):
    """From its first point. Returns the two points between which there is no way, or None at the end."""
    done = 0  # the point where it is
    while done < len(route) - 1:
        for to in dict.fromkeys((min(done + LEG, len(route) - 1), done + 1)):
            if await goes_beside(job, route[to]):
                done = to
                break
        else:
            return route[done], route[done + 1]
    return None


async def goes_beside(job, coords):
    """Whether it has got there. Blocks may have changed at the place itself."""
    grid = job.world.grid
    if not grid.is_loaded(coords.x, coords.z):
        await job.until(lambda: grid.is_loaded(coords.x, coords.z), LOADING_TICKS, Reason.NO_PATH, "it is too far")
    space, reach = GridSpace(grid), range(-AROUND_POINT, AROUND_POINT + 1)
    cells = [cell for dx in reach for dz in reach for dy in reach
             if space.get_state_coords(cell := coords.offset(dx, dy, dz)).is_reachable]
    if not cells:
        return False
    try:
        await travel(job, cells)
    except Failed as e:
        if e.reason not in (Reason.NO_PATH, Reason.STUCK):
            raise
        return False
    return True


@skill("fetch my things", title=lambda world: "fetch my things")
async def fetch_things(job):
    """From where it has died. It tries once: what has killed it can still be there."""
    places = job.bot.places
    coords = places.find(job.world, DIED)
    if coords is None:
        raise Failed(Reason.NOT_FOUND, "I have lost nothing here")
    del places.named[DIED]
    await go_far(job, coords)
    tried = set()
    while drops := [entity for entity in job.world.entities.near(coords, DROPS_NEAR)
                    if entity.name == "item" and entity.data.get("item") and entity.eid not in tried]:
        entity = min(drops, key=lambda entity: entity.position.distance(job.body.position))
        tried.add(entity.eid)
        try:
            await pick_up(job, entity)
        except Failed as e:
            log.msg(e.detail)
    if not tried:
        raise Failed(Reason.NOT_FOUND, "my things are not there any more")
    log.msg(f"I have been at {len(tried)} of my things")

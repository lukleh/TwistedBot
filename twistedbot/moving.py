"""Walking: finding a path and going along it."""

import copy
import itertools
import math
from dataclasses import dataclass, field

from . import areas, config, fops, logbot, utils
from .areas import Areas, Route
from .axisbox import AABB
from .gridspace import GridSpace
from .jobs import SKILLS, Failed, Reason
from .pathfinding import LONG_SEARCH, AStar
from .physics import Physics

log = logbot.getlogger("MOVING")

RIDEABLE_RADIUS = 0.7  # of a horse
NEAR_DISTANCE = 3  # where the bot stops when it follows
MAX_WALKED = 20000  # cells, the bot can follow somebody for days
MAX_DEPTH = 64  # of the ground under those who fly
MAX_PLACES = 3  # to which there is a way, but none back
MAX_WAY_BACK = 3000  # cells of the search for it
MAX_POCKET = 300  # cells; who can get to more is not caught
MAX_STEP_TICKS = 100  # after that the bot is stuck
MAX_SQUEEZE_TICKS = 40
LOOKS_AHEAD = 5  # cells
MAX_STRAIGHT = 10  # blocks, how far ahead it goes in a straight line over open ground
AROUND = (-0.5, 0, 0.5)  # blocks from the middle of the bot, all that has to be open ground there
TOUCHED = (-0.3, 0, 0.3)  # what the bot itself takes
NEAR_CELL = 1.5  # blocks
SLOW = 0.02  # blocks in a tick
MAX_PUSH = 3  # blocks in what is one tick for the job


@dataclass
class Area:
    """Cells that the bot can get to, by a search without a result."""

    cells: set = field(default_factory=set)
    is_whole: bool = True  # not when the search was too long


def cell_under(grid, position):
    """The cell with the feet of a vehicle, which may stand over an edge. None in the air, as for those who walk."""
    gs = GridSpace(grid)
    x, y, z = position.tuple
    r = RIDEABLE_RADIUS
    coords = grid.standing_on(AABB(x - r, y, z - r, x + r, y + 1, z + r))
    if coords is not None and gs.get_state_coords(coords).is_reachable:
        return coords
    coords = position.grid_shift()  # on rails or water
    if gs.get_state_coords(coords).is_reachable:
        return coords
    coords = coords.offset(dy=-1)  # at the top of a slope the minecart is higher than the block with the rail
    state = gs.get_state_coords(coords)
    return coords if state.is_reachable and state.block.name.endswith("rail") else None


def place_of(grid, entity):
    """Position of a player, or of what they ride, and the cell to go to. The cell is None when they are in the air."""
    if entity.vehicle is None:
        return entity.position, grid.standing_on(entity.aabb)
    return entity.vehicle.position, cell_under(grid, entity.vehicle.position)


def cell_below(grid, position):
    """Where one gets by falling from the position."""
    gs, coords = GridSpace(grid), position.grid_shift()
    for depth in range(MAX_DEPTH):
        cell = coords.offset(dy=-depth)
        if gs.get_state_coords(cell).is_reachable:
            return cell
    return coords


def cell_at_sign(grid, sign):
    """Where to go to be at the sign: a sign on a wall hangs above the place where one can stand."""
    gs = GridSpace(grid)
    for depth in range(3):
        coords = sign.coords.offset(dy=-depth)
        if gs.get_state_coords(coords).is_reachable:
            return coords
    return sign.coords


async def travel(job, coords, near=None, avoid=None, area=None, both_ways=False, goes_on=True):
    """Goes to the cell, or to the easiest one of more cells.

    Near is the position of someone the bot goes to: it stops up to two steps before the end, but close to them. Avoid
    is a set of pairs of cells between which the bot could not get, kept for the next attempt. When there is no path,
    area gets the cells that the bot can get to. Both_ways is for what the bot does on its own: it does not go where it
    could not get back from. Without goes_on it fails when a danger has driven the bot off the way.
    """
    await job.look_after_itself()
    avoid = set() if avoid is None else avoid
    grid, has_got_out = job.world.grid, False
    while True:
        interruptions, start = job.interruptions, grid.standing_on(job.body.aabb)
        try:
            return await travel_once(job, coords, near, avoid, area, both_ways)
        except Failed as e:
            if e.reason is Reason.NO_PATH and not has_got_out and job.bot.no_way_from == start:
                has_got_out = True
                await job.look_after_itself()  # there may be leaves around the bot
                if start != grid.standing_on(job.body.aabb):
                    continue
            if job.interruptions == interruptions or not goes_on:
                raise
            if e.reason is Reason.NO_PATH and start == grid.standing_on(job.body.aabb):
                raise  # the danger has not moved the bot, and another search would find the same
            log.msg(f"on the way again after a danger: {e.detail}")
            avoid.clear()
            await job.tick()


async def travel_once(job, coords, near, avoid, area, both_ways):
    grid = job.world.grid
    await get_free(job)
    start = grid.standing_on(job.body.aabb)
    if start is None:
        raise Failed(Reason.MOVED, "in the air")
    needs_all, area = area is not None, area or Area()
    path = await find_path(job, start, [coords] if isinstance(coords, utils.Vector) else coords, avoid, area, both_ways,
                           needs_all=needs_all)
    if path is None:
        avoid.clear()
        if area.is_whole and len(area.cells) < MAX_POCKET:
            job.bot.no_way_from = start
        raise Failed(Reason.NO_PATH, "no path")
    if start != grid.standing_on(job.body.aabb):
        raise Failed(Reason.MOVED, "the bot has moved during the search")
    await walk(job, path if near is None else shorten(path, near), avoid)
    avoid.clear()


async def get_free(job):
    """All paths go through the middle of the cells. When the bot has got to a cell with something in its middle or over
    it, such as a vine with cocoa above, it first goes to a neighbouring one in a straight line."""
    grid, body = job.world.grid, job.body
    start = grid.standing_on(body.aabb)
    if start is None or GridSpace(grid, start).get_state_coords(start).is_reachable:
        return
    cells = sorted(cells_beside(grid, start),
                   key=lambda cell: math.hypot(cell.center_x - body.x, cell.center_z - body.z))
    cell = next((cell for cell in cells if comes_to(grid, body, cell)), None)
    if cell is None:
        return
    log.msg(f"get out of the cell {start} to {cell}")
    for _ in range(MAX_SQUEEZE_TICKS):
        if is_in(grid, body, cell):
            return
        job.bot.is_holding_position = False
        body.direction = job.bot.physics.keys_to_stop_at(body, cell.center_x, cell.center_z)
        await job.tick()


def cells_beside(grid, coords):
    space = GridSpace(grid)
    states = [space.get_state_coords(coords.offset(dx, dy, dz)) for dx, dz in utils.adjacency for dy in (0, -1)]
    return [state for state in states if state.is_reachable]


def is_in(grid, body, cell):
    """Not only above or below it: a fall from there could hurt."""
    return cell.base_in(body.aabb) and grid.standing_on(body.aabb) == cell.coords


def comes_to(grid, body, cell):
    """Whether the bot gets to the cell in a straight line, and touches nothing on the way that harms it."""
    physics, body = Physics(grid), copy.deepcopy(body)
    for _ in range(MAX_SQUEEZE_TICKS):
        if is_in(grid, body, cell):
            return True
        body.direction = physics.keys_to_stop_at(body, cell.center_x, cell.center_z)
        physics.tick(body)
        if any(block.state.is_harmful for block in grid.blocks_in_aabb(body.aabb.extend_to(dy=-0.01))):  # also under it
            return False
    return False


async def find_path(job, start, goals, avoid=(), area=None, both_ways=False, among=None, needs_all=True):
    """Both_ways: only over steps that the bot can also go back. The area gets all cells that the bot can get to when it
    needs them, otherwise those that the search has gone through."""
    grid = job.world.grid
    astar = AStar(grid, start, goals, avoid, both_ways, among, needs_all=needs_all and area is not None)
    steps = iter(astar)
    await search(job, astar, LONG_SEARCH if among is None else math.inf, steps)
    if among is None and astar.path is None and len(astar.closed) >= LONG_SEARCH:
        # What the graph knows costs nothing, but to divide the ground costs more than to search it. So it learns a part
        # each time, and all only when the search was too long.
        for max_new in areas.A_FEW, None:
            route = await search_areas(job, start, goals, both_ways, max_new)
            if route.cells is not None:
                within = await search(job, AStar(grid, start, goals, avoid, both_ways, among=route.cells))
                if within.path is not None:
                    return within.path
            elif route.is_done or max_new and await is_enclosed(job, astar):
                log.msg(f"there is no way from {start} to one of {len(set(goals))} cells")
                if area is not None:
                    area.cells = astar.closed.union(*(there.cells for there in route.closed))
                    area.is_whole = route.is_done
                return None
            if max_new:
                await search(job, astar, steps=steps)
                if astar.path is not None or not astar.was_cut_off:
                    break
    if astar.path is None and area is not None:
        area.cells, area.is_whole = astar.closed, not astar.was_cut_off
    return astar.path


async def is_enclosed(job, astar):
    """Whether only a few cells lead to the goals. A search that needs all cells has not looked at that."""
    if astar.needs_all:
        for _ in astar.look_from_goal():
            await job.pause()
    return astar.is_enclosed


async def search_areas(job, start, goals, both_ways, max_new=None):
    grid = job.world.grid
    if grid.areas is None:
        grid.areas = Areas(grid)
    route = Route(grid.areas, start, goals, both_ways, max_new)
    for _ in route:
        await job.pause()
    return route


async def search(job, astar, max_cells=math.inf, steps=None):
    """The steps are those of a search that has begun already, to go on with it."""
    for _ in steps or astar:
        if len(astar.closed) >= max_cells:
            break
        await job.pause()
    return astar


async def path_there_and_back(job, goals, avoid=()):
    """The path to one of the cells from which the bot can also come back to where it is, or None."""
    start, goals = job.world.grid.standing_on(job.body.aabb), set(goals)
    if start is None:
        raise Failed(Reason.MOVED, "in the air")
    for _ in range(MAX_PLACES):
        path = await find_path(job, start, goals, avoid) if goals else None
        if path is None:
            return None
        way = await way_back(job, path)
        if way is None or way.path is not None:
            return path
        goals -= way.closed | {path[-1]}  # from where it could have got to, there is no way back either
    return None


async def can_come_back(job, path):
    way = await way_back(job, path)
    return way is None or way.path is not None


async def way_back(job, path):
    """The search for it, or None when it is just the same way. Mostly it is. The bot can fall three blocks but climb
    only about one, then there has to be another way. When the search does not find it soon, there is none."""
    grid = job.world.grid
    space = GridSpace(grid, start=path[-1])
    states = [space.get_state_coords(coords) for coords in reversed(path)]
    if all(space.can_go(state, following) for state, following in itertools.pairwise(states)):
        return None
    return await search(job, AStar(grid, path[-1], [path[0]]), MAX_WAY_BACK)


def shorten(path, near):
    for _ in range(2):
        if len(path) > 1 and path[-2].offset(0.5, 0, 0.5).distance(near) > NEAR_DISTANCE:
            break
        path = path[:-1]
    return path


async def go_back_along(job, place):
    """Over the cells where the bot has walked in this order, to the one that is the nearest to the place. For when the
    search finds no way, because it was cut off. Returns whether the bot has moved."""
    start = job.world.grid.standing_on(job.body.aabb)
    walked = job.order.walked
    if start is None or not walked:
        return False
    nearest = min(walked, key=lambda cell: (cell - place).size)
    path = await find_path(job, start, [nearest], among=walked) if nearest != start else None
    if path is None:
        return False
    await walk(job, path, set())
    return True


async def walk(job, path, avoid):
    walked = job.order.walked
    if len(walked) > MAX_WALKED:
        walked.clear()
    walked.update(path[:1])
    done, opened = -1, set()
    # The first step only gets the bot to the middle of the block it stands on.
    for i, (start, target, following) in enumerate(zip(path[:1] + path, path, [*path[1:], None], strict=False)):
        if i <= done:
            continue
        if not avoid and (done := await walk_straight(job, path, i, avoid)) >= i:
            continue
        try:
            for cell in dict.fromkeys((start, target)):
                await open_door(job, cell, opened)
            await walk_step(job, Step(job.world, start, target, following, ahead=ahead(path, i)))
            walked.add(target)
            if start in opened and start != target:
                await close_door(job, start)
                opened.remove(start)
        except Failed as e:
            if e.reason is Reason.STUCK:
                avoid.add((start, target))
            raise


async def open_door(job, cell, opened):
    if job.world.grid.get_state(*cell.tuple).is_closed_door:
        await job.until(lambda: math.hypot(job.body.velocities.x, job.body.velocities.z) < SLOW, MAX_STEP_TICKS,
                        Reason.MOVED, "I slide")
        await SKILLS["open"].run(job, cell)
        opened.add(cell)


async def close_door(job, cell):
    """Behind it, so that nothing comes after it. It does not matter much when that does not work."""
    try:
        await SKILLS["open"].run(job, cell, is_open=False)
    except Failed as e:
        log.msg(e.detail)


async def walk_straight(job, path, i, avoid):
    """Over open ground it goes straight at a cell further along instead of from the middle of one to that of the next,
    as long as nothing is near. Returns the index of the last cell that it has done with. The one that it goes to is
    left to a step of its own, which knows whether the bot has to stop there."""
    grid, body = job.world.grid, job.body
    if path[i].offset(0.5, 0, 0.5).distance(body.position) > MAX_PUSH:  # something has driven it off the way
        return i - 1
    goal, ticks = i, 0
    while True:
        space, before = GridSpace(grid), goal
        while goal + 1 < len(path) and is_open_way(space, body, path[goal + 1]):
            goal += 1
        if goal == before == i:  # nothing to gain
            return i - 1
        ticks = ticks + 1 if goal == before else 0
        way = utils.Vector2D(path[goal].x + 0.5 - body.x, path[goal].z + 0.5 - body.z)
        if math.hypot(way.x, way.z) < NEAR_CELL:
            return goal - 1
        if goal == before and not is_open_way(space, body, path[goal], TOUCHED):  # it has drifted, or there is a change
            k = min(range(i, goal + 1), key=lambda k: path[k].offset(0.5, 0, 0.5).distance(body.position))
            if not is_open_way(space, body, path[k], TOUCHED):
                raise Failed(Reason.BLOCKED, f"the way from {body.position} to {path[goal]} is not open any more")
            return k - 1
        if ticks > MAX_STEP_TICKS:
            start = max(i, 1)
            avoid.add((path[start - 1], path[start]))
            raise Failed(Reason.STUCK, f"stuck on the way to {path[goal]} at {body.position}")
        way.normalize()
        job.bot.is_holding_position = False
        body.direction = way
        job.bot.look_towards(body, ahead(path, goal - LOOKS_AHEAD).offset(0.5, config.PLAYER_EYELEVEL, 0.5))
        place = body.position
        await job.tick()
        if body.position.distance(place) > MAX_PUSH:  # what goes before the job has run meanwhile
            raise Failed(Reason.STUCK, f"driven from {place} to {body.position} on the way to {path[goal]}")
        if (here := grid.standing_on(body.aabb)) is not None:
            job.order.walked.add(here)


def is_open_way(space, body, coords, around=AROUND):
    """Whether all cells that the bot comes near on the straight line to this one are level ground without anything."""
    way_x, way_z = coords.x + 0.5 - body.x, coords.z + 0.5 - body.z
    length = math.hypot(way_x, way_z)
    if length > MAX_STRAIGHT:
        return False
    count, cells = math.ceil(length / 0.25) + 1, set()
    for n in range(count + 1):
        x, z = body.x + way_x * n / count, body.z + way_z * n / count
        cells.update((utils.grid_shift(x + i), utils.grid_shift(z + j)) for i in around for j in around)
    states = (space.get_state(x, coords.y, z) for x, z in cells)
    return all(state.can_stand and not state.can_hold and not state.is_slippery and state.platform_y == body.y
               and not state.block.name.endswith("_door") for state in states)


def ahead(path, i):
    """The cell to look at on the way to this one. The next cells are in turn straight ahead and at an angle."""
    return path[min(i + LOOKS_AHEAD, len(path) - 1)]


async def walk_step(job, step):
    for _ in range(MAX_STEP_TICKS + 1):
        if step.press_keys():
            return
        await job.tick()
    if not step.is_done(job.body):
        raise step.stuck(job.body)


class Step:
    """One step of a path, from the middle of a cell to a neighbouring one. Following is the cell after that, and ahead
    the one that the bot looks at."""

    def __init__(self, world, start, target, following=None, sprints=False, ahead=None):
        self.world = world
        self.bot = world.bot
        self.start_coords = start
        self.target_coords = target
        self.following_coords = following
        self.sprints = sprints
        self.ahead = ahead or target
        self.was_at_target = False

    def is_done(self, b_obj):
        gs = GridSpace(self.world.grid, start=self.start_coords)
        self.start_state = gs.get_state_coords(self.start_coords)
        self.target_state = gs.get_state_coords(self.target_coords)
        if self.start_coords != self.target_coords and not gs.can_go(self.start_state, self.target_state):
            raise Failed(Reason.BLOCKED, f"cannot go between {self.start_state} {self.target_state}")
        if max(abs(self.target_state.center_x - b_obj.x), abs(self.target_state.center_z - b_obj.z)) > 3:
            raise self.stuck(b_obj)
        if not self.was_at_target:
            self.was_at_target = self.target_state.vertical_center_in(b_obj.position)
        self.has_to_stop = self._has_to_stop(gs)
        self.has_to_brake = (self.has_to_stop or gs.is_danger_behind(self.start_state, self.target_state)
                             or self.is_on_ice and not self._goes_straight_on())
        return (self.target_state.base_in(b_obj.aabb) and self.target_state.touch_platform(b_obj.position)
                and (not self.has_to_stop or self._stands_in_the_middle(b_obj)))

    def stuck(self, b_obj):
        return Failed(Reason.STUCK, f"stuck on the way from {self.start_coords} to {self.target_coords}"
                                    f" at {b_obj.position}")

    @property
    def step(self):
        return self.target_coords.x - self.start_coords.x, self.target_coords.z - self.start_coords.z

    @property
    def is_on_ice(self):
        return self.start_state.is_slippery or self.target_state.is_slippery

    def _goes_straight_on(self):
        """Only then the bot may slide over the target with speed: along a level way that does not turn there."""
        following = self.following_coords
        return (following is not None and self.target_state.platform_y == self.start_state.platform_y
                and (following.x - self.target_coords.x, following.z - self.target_coords.z) == self.step)

    def _has_to_stop(self, gs):
        """Whether the bot could miss the next cell when it arrives with speed."""
        if self.target_state.can_hold:
            return False
        if self.following_coords is None:
            return self.target_state.is_slippery
        following = gs.get_state_coords(self.following_coords)
        step = following.x - self.target_state.x, following.z - self.target_state.z
        rises = following.platform_y - self.target_state.platform_y > config.STEP_HEIGHT
        if self.target_state.is_slippery and step != self.step:
            return True
        if (rises or step != self.step) and gs.is_danger_behind(self.target_state, following):
            return True
        return all(step) and rises

    def _stands_in_the_middle(self, b_obj):
        return (math.hypot(self.target_state.center_x - b_obj.x, self.target_state.center_z - b_obj.z) < 0.1
                and math.hypot(b_obj.velocities.x, b_obj.velocities.z) < 0.02)

    def press_keys(self):
        """Keys for the next tick. Returns True, and presses none, when the bot is there."""
        b_obj = self.bot.bot_object
        if self.is_done(b_obj):
            return True
        self.bot.is_holding_position = False
        elev = self.target_state.platform_y - b_obj.y
        on_ladder = self.bot.is_on_ladder(b_obj)
        if on_ladder or self.bot.is_in_water(b_obj):
            if fops.gt(elev, 0):
                b_obj.is_jumping = True
            elif on_ladder and not b_obj.on_ground:
                if fops.eq(elev, 0):
                    b_obj.is_sneaking = True
                else:
                    self.climb_down(b_obj)
                    return False
        elif (b_obj.on_ground and fops.gt(elev, 0) and not self._can_step_up(b_obj, elev)
              and (self.start_state.base_in(b_obj.aabb) or self.target_state.base_in(b_obj.aabb))):
            b_obj.is_jumping = True
        self.move(b_obj)
        return False

    def _can_step_up(self, b_obj, rise):
        """Whether it is enough to walk: the step is low and there is floor all the way to it."""
        if rise > config.STEP_HEIGHT or not self.target_state.can_stand:
            return False
        dx, dz = self.target_state.center_x - b_obj.x, self.target_state.center_z - b_obj.z
        count = math.ceil(math.hypot(dx, dz) / 0.05) or 1
        for i in range(count + 1):
            bb = b_obj.aabb.offset(dx * i / count, 0, dz * i / count)
            if not self.world.grid.is_free(bb):
                return True
            if self.world.grid.is_free(bb.offset(dy=-0.01)):
                return False
        return True

    def climb_down(self, b_obj):
        """Whoever touches a wall while on a ladder climbs up, so the bot keeps in the middle of the column.

        It leaves for another column only below the ceiling that may be over the way there.
        """
        if self.target_state.vertical_center_in(b_obj.position):
            b_obj.direction = self.bot.physics.keys_to_stop_at(
                b_obj, self.target_state.center_x, self.target_state.center_z)
        elif fops.lte(b_obj.y, self.start_state.platform_y):
            self.move(b_obj)

    def move(self, b_obj):
        x, z = self.target_state.center_x, self.target_state.center_z
        direction = utils.Vector2D(x - b_obj.x, z - b_obj.z)
        direction.normalize()
        self.bot.look_towards(b_obj, self.ahead.offset(0.5, config.PLAYER_EYELEVEL, 0.5))
        if self.has_to_brake:
            direction = self.bot.physics.keys_to_stop_at(b_obj, x, z)
        elif self.is_on_ice:  # do not slide to the side
            direction = self.bot.physics.keys_to_stop_at(b_obj, x + self.step[0], z + self.step[1])
        b_obj.direction = direction
        b_obj.is_sprinting = self.sprints and not self.has_to_brake and not self._goes_down()

    def _goes_down(self):
        """Here or right after it. Who runs there jumps over what is narrow below, or falls into what is beside it."""
        states = [self.start_state, self.target_state]
        if self.following_coords is not None:
            states.append(GridSpace(self.world.grid, self.start_coords).get_state_coords(self.following_coords))
        return any(after.platform_y < before.platform_y for before, after in itertools.pairwise(states))

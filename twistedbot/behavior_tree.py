import math

from twisted.internet.defer import inlineCallbacks
from twisted.internet.task import TaskFinished, TaskStopped, cooperate

from . import config, fops, logbot, utils
from .axisbox import AABB
from .gridspace import GridSpace
from .pathfinding import AStar

log = logbot.getlogger("BEHAVIOUR_TREE")


ARRIVAL_TICKS = 20  # until the bot has also received the players and signs around it


RIDEABLE_RADIUS = 0.7  # of a horse
NEAR_DISTANCE = 3  # where the bot stops when it follows


class Status:
    success = 20
    failure = 30
    running = 40
    suspended = 50


class Priorities:
    idle = 0
    user_command = 10


class BehaviorTree:
    def __init__(self, world, bot):
        self.world = world
        self.bot = bot
        self.bqueue = []
        self.running = False
        self.user_command = None
        self.is_resuming = False  # the command was given before the bot has died, reconnected...
        self.sleep_until = 0

    @property
    def current_behavior(self):
        return self.bqueue[-1]

    @property
    def recheck_goal(self):
        return self.world.game_ticks % 20 == 0

    def select_goal(self):
        """
        select survival goal if necessary, if same as current then pass
        right now only assign idle behavior
        """
        bh = LookAtPlayer(self.world)
        if not bh.is_valid():
            bh = Idle(self.world)
        if self.bqueue and self.bqueue[0].name == bh.name:
            return
        if not self.bqueue or bh.priority >= self.bqueue[0].priority:
            self.cancel_running()
            self.start(bh)

    def tick(self):
        if self.sleep_until > self.world.game_ticks:
            return
        if not self.bqueue or self.recheck_goal:
            self.select_goal()
        if not self.running:
            self.run()

    @inlineCallbacks
    def run(self):
        self.running = True
        try:
            while True:
                yield utils.reactor_break()
                if not self.world.logged_in or not self.bot.is_ready:  # changed while waiting
                    break
                self.check_new_command()
                if not self.bqueue:  # cancelled in the meantime
                    break
                b = self.current_behavior
                self.bot.bot_object.hold_position_flag = b.hold_position_flag
                if b.sleep_until > self.world.game_ticks:
                    break
                if b.status == Status.running:
                    yield b.tick()
                if b.cancelled or b.status == Status.running:
                    break
                if b.status != Status.suspended:
                    self.child_to_parent()
        except Exception:
            logbot.exit_on_error()
        finally:
            self.running = False

    def child_to_parent(self):
        child = self.bqueue.pop()
        if self.bqueue:
            self.current_behavior.from_child(child)
        else:
            self.select_goal()

    def cancel_running(self):
        if not self.bqueue:
            return
        log.msg(f"cancelling {self.bqueue[0]}")
        for b in reversed(self.bqueue):
            b.cancel()
        self.bqueue = []

    def check_new_command(self):
        if self.user_command is None:
            return
        behavior, kwargs = self.user_command
        if self.is_resuming and behavior.needs_commander and not self.world.commander.in_game:
            return  # until they come back
        self.user_command = None
        self.cancel_running()
        bh = behavior(self.world, **kwargs)
        bh.priority = Priorities.user_command
        bh.command = (behavior, kwargs)
        if bh.is_valid():
            self.start(bh)
        else:
            self.world.chat.send_chat_message(f"cannot start {bh.name}")
            self.select_goal()

    def new_command(self, behavior, **kwargs):
        self.user_command = (behavior, kwargs)
        self.is_resuming = False
        for b in self.bqueue:  # so that the command does not wait until a path is found
            b.cancel()

    def stop(self):
        self.user_command = None
        self.cancel_running()

    def restart(self):
        """The bot is somewhere else, so paths are not valid any more. Whatever it was told to do starts again."""
        if self.bqueue and self.bqueue[0].priority == Priorities.user_command and self.user_command is None:
            self.user_command = self.bqueue[0].command
        self.is_resuming = True
        self.cancel_running()
        self.sleep_until = self.world.game_ticks + ARRIVAL_TICKS

    def start(self, bh):
        self.bqueue.append(bh)
        self.world.chat.send_chat_message(f"new goal behavior is {bh.name}")


class BTbase:
    name = None
    needs_commander = False  # nothing to do when they are not around

    def __init__(self, world):
        self.world = world
        self.bot = world.bot
        self.hold_position_flag = True
        self.priority = Priorities.idle
        self.cancelled = False
        self.status = Status.running
        self.sleep_until = 0

    def __repr__(self):
        return f"{self.__class__.__name__} {self.name}"

    @property
    def bot_object(self):
        return self.bot.bot_object

    def setup(self):
        pass

    def is_valid(self):
        raise NotImplementedError()

    def tick(self):
        raise NotImplementedError()

    def from_child(self, child):
        raise NotImplementedError()

    def cancel(self):
        self.cancelled = True

    def add_subbehavior(self, behavior):
        self.bot.behavior_tree.bqueue.append(behavior)
        self.status = Status.suspended


class BTGoal(BTbase):
    """Repeats the behaviors from choices() until the goal is reached. None stands for nothing to do now."""

    def __init__(self, world):
        super().__init__(world)
        self.choices_queue = self.choices()
        self.in_setup = None
        self.stuck_moves = set()  # between which cells the bot could not get, so that it tries another way

    def choices(self):
        raise NotImplementedError()

    def cancel(self):
        super().cancel()
        if self.in_setup is not None:
            self.in_setup.cancel()

    @property
    def goal_reached(self):
        return False

    def sleep_ticks(self, tplus):
        self.sleep_until = self.world.game_ticks + tplus

    @inlineCallbacks
    def tick(self):
        if self.goal_reached:
            self.world.chat.send_chat_message(f"{self.name} finished")
            self.status = Status.success
            return
        if not self.is_valid():
            self.status = Status.failure
            return
        b = next(self.choices_queue, self)
        if b is self:
            self.status = Status.success
            return
        if b is None:
            self.sleep_ticks(20)
            return
        self.in_setup = b
        yield b.setup()
        self.in_setup = None
        if self.cancelled:
            return
        if b.is_valid():
            self.add_subbehavior(b)
        else:
            self.sleep_ticks(20)

    def from_child(self, child):
        self.status = Status.running
        if child.status == Status.failure:
            self.sleep_ticks(20)


class BTAction(BTbase):
    def __init__(self, world):
        super().__init__(world)
        self.hold_position_flag = False
        self.duration_ticks = 0

    def is_valid(self):
        return True

    def on_start(self):
        pass

    def action(self):
        raise NotImplementedError()

    def tick(self):
        if self.duration_ticks == 0:
            self.on_start()
        self.action()
        self.duration_ticks += 1


class BTSequencer(BTbase):
    def __init__(self, world):
        super().__init__(world)
        self.choices_queue = self.choices()

    def choices(self):
        raise NotImplementedError()

    @inlineCallbacks
    def tick(self):
        b = next(self.choices_queue, None)
        if b is None:
            self.status = Status.success
            return
        yield b.setup()
        if self.cancelled:
            return
        if b.is_valid():
            self.add_subbehavior(b)
        else:
            self.status = Status.failure

    def from_child(self, child):
        self.status = Status.running if child.status == Status.success else Status.failure


class Idle(BTGoal):
    name = "doing nothing"

    def is_valid(self):
        return True

    def choices(self):
        while True:
            yield None


class LookAtPlayer(BTGoal):
    needs_commander = True

    def __init__(self, world):
        super().__init__(world)
        self.name = f"look at player {world.commander.name}"

    def is_valid(self):
        return self.world.commander.in_game

    def choices(self):
        while True:
            yield PeekAtPlayer(self.world, player=self.world.commander.entity)


class ShowPlayerCursor(BTGoal):
    needs_commander = True

    def __init__(self, world):
        super().__init__(world)
        self.last_look_at = None
        self.name = f"show player {world.commander.name} cursor"

    def is_valid(self):
        return self.world.commander.in_game

    def choices(self):
        while True:
            yield ShowCursor(self.world, player=self.world.commander.entity, goal=self)


class WalkSigns(BTGoal):
    def __init__(self, world, group=None, walk_type=None):
        super().__init__(world)
        self.signpoint = None
        self.signpoint_forward_direction = True
        self.group = group
        self.next_sign = {
            "circulate": world.sign_waypoints.next_circulate,
            "rotate": world.sign_waypoints.next_rotate,
        }[walk_type]
        self.name = f'{walk_type} signs in group "{group}"'

    def is_valid(self):
        if not self.world.sign_waypoints.has_group(self.group):
            self.world.chat.send_chat_message(f"no group named '{self.group}'")
            return False
        return True

    def choices(self):
        while self.is_valid():
            if self.signpoint is not None:  # its number may have been changed
                sign = self.world.sign_waypoints.signs.get(self.signpoint.coords)
                if sign is not None and sign.is_groupable and sign.group == self.group:
                    self.signpoint = sign
            new_signpoint, self.signpoint_forward_direction = self.next_sign(
                self.group, self.signpoint, self.signpoint_forward_direction)
            if self.signpoint is not None and new_signpoint.coords == self.signpoint.coords:
                break
            self.signpoint = new_signpoint
            if self.world.sign_waypoints.check_sign(self.signpoint):
                log.msg(f"go to sign {self.signpoint}")
                yield TravelTo(self.world, coords=cell_at_sign(self.world.grid, self.signpoint),
                               avoid=self.stuck_moves)


class FollowPlayer(BTGoal):
    needs_commander = True

    def __init__(self, world):
        super().__init__(world)
        self.name = f"following {world.commander.name}"

    def is_valid(self):
        return self.world.commander.in_game

    def choices(self):
        last_coords = None
        while True:
            entity = self.world.commander.entity
            if entity.vehicle is None:
                position = entity.position
                coords = self.world.grid.standing_on(entity.aabb)
            else:
                position = entity.vehicle.position
                coords = cell_under(self.world.grid, position)
            if coords is not None and (coords != last_coords or position.distance(self.bot_object.position) > 4):
                travel = TravelTo(self.world, coords=coords, near=position, avoid=self.stuck_moves)
                yield travel
                last_coords = coords if travel.status == Status.success else None
            if self.is_valid():
                yield PeekAtPlayer(self.world, player=self.world.commander.entity)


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


def cell_at_sign(grid, sign):
    """Where to go to be at the sign: a sign on a wall hangs above the place where one can stand."""
    gs = GridSpace(grid)
    for depth in range(3):
        coords = sign.coords.offset(dy=-depth)
        if gs.get_state_coords(coords).is_reachable:
            return coords
    return sign.coords


class GoToSign(BTGoal):
    max_attempts = 5
    max_searches_without_path = 2

    def __init__(self, world, sign_name=None):
        super().__init__(world)
        self.sign_name = sign_name
        self.signpoint = None
        self.name = f"go to {sign_name}"

    @property
    def goal_reached(self):
        return (self.world.grid.standing_on(self.bot_object.aabb)
                == cell_at_sign(self.world.grid, self.signpoint))

    def is_valid(self):
        self.signpoint = self.world.sign_waypoints.find(self.sign_name)
        if self.signpoint is None or not self.world.sign_waypoints.check_sign(self.signpoint):
            self.world.chat.send_chat_message(f"cannot identify sign with name {self.sign_name}")
            return False
        return True

    def choices(self):
        without_path = 0
        for _ in range(self.max_attempts):
            travel = TravelTo(self.world, coords=cell_at_sign(self.world.grid, self.signpoint), avoid=self.stuck_moves)
            yield travel
            without_path += travel.no_path
            if without_path == self.max_searches_without_path:
                break
        self.world.chat.send_chat_message(f"cannot get to {self.sign_name}")


class TravelTo(BTSequencer):
    """Near is the position of someone the bot goes to. It stops up to two steps before the end, but close to them."""

    def __init__(self, world, coords=None, near=None, avoid=None):
        super().__init__(world)
        self.avoid = set() if avoid is None else avoid
        self.search = None
        self.no_path = False
        self.travel_coords = coords
        self.near = near
        self.path = None
        self.name = f"travel to {coords}"

    def is_valid(self):
        return self.path is not None

    @inlineCallbacks
    def setup(self):
        start = self.world.grid.standing_on(self.bot_object.aabb)
        if start is None:  # in the air
            return
        astar = AStar(self.world.grid, start, self.travel_coords, self.avoid)
        self.search = cooperate(iter(astar))
        try:
            yield self.search.whenDone()
        except TaskStopped:
            return
        if astar.path is None:
            self.no_path = True
            self.avoid.clear()
            return
        if start != self.world.grid.standing_on(self.bot_object.aabb):
            return
        self.path = astar.path if self.near is None else self.shorten(astar.path)

    def shorten(self, path):
        for _ in range(2):
            if len(path) > 1 and path[-2].offset(0.5, 0, 0.5).distance(self.near) > NEAR_DISTANCE:
                break
            path = path[:-1]
        return path

    def cancel(self):
        super().cancel()
        if self.search is not None:
            try:
                self.search.stop()
            except TaskFinished:
                pass

    def choices(self):
        # The first step only gets the bot to the middle of the block it stands on.
        for start, target, following in zip(self.path[:1] + self.path, self.path, [*self.path[1:], None], strict=False):
            yield MoveTo(self.world, start=start, target=target, following=following)
        self.avoid.clear()

    def from_child(self, child):
        super().from_child(child)
        if child.is_stuck:
            self.avoid.add((child.start_coords, child.target_coords))


class MoveTo(BTAction):
    """One step of a path, from the middle of a cell to a neighbouring one. Following is the cell after that."""

    max_ticks = 100  # after that the bot is stuck

    def __init__(self, world, target=None, start=None, following=None):
        super().__init__(world)
        self.following_coords = following
        self.is_stuck = False
        self.target_coords = target
        self.start_coords = start
        self.was_at_target = False
        self.name = f"move to {target}"

    def _check_status(self, b_obj):
        gs = GridSpace(self.world.grid, start=self.start_coords)
        self.start_state = gs.get_state_coords(self.start_coords)
        self.target_state = gs.get_state_coords(self.target_coords)
        if self.start_coords != self.target_coords and not gs.can_go(self.start_state, self.target_state):
            log.msg(f"cannot go between {self.start_state} {self.target_state}")
            return Status.failure
        too_far = max(abs(self.target_state.center_x - b_obj.x), abs(self.target_state.center_z - b_obj.z)) > 3
        if self.duration_ticks > self.max_ticks or too_far:
            log.msg(f"stuck on the way from {self.start_state} to {self.target_state} at {b_obj.position}")
            self.is_stuck = True
            return Status.failure
        if not self.was_at_target:
            self.was_at_target = self.target_state.vertical_center_in(b_obj.position)
        self.has_to_stop = self._has_to_stop(gs)
        self.has_to_brake = (self.has_to_stop or gs.is_danger_behind(self.start_state, self.target_state)
                             or self.is_on_ice and not self._goes_straight_on())
        if self.target_state.base_in(b_obj.aabb) and self.target_state.touch_platform(b_obj.position):
            if not self.has_to_stop or self._stands_in_the_middle(b_obj):
                return Status.success
        return Status.running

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

    def action(self):
        b_obj = self.bot_object
        self.status = self._check_status(b_obj)
        if self.status != Status.running:
            return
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
                    return
        elif (b_obj.on_ground and fops.gt(elev, 0) and not self._can_step_up(b_obj, elev)
              and (self.start_state.base_in(b_obj.aabb) or self.target_state.base_in(b_obj.aabb))):
            b_obj.is_jumping = True
        self.move(b_obj)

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
        if not self.was_at_target:
            self.bot.turn_to_direction(b_obj, direction.x, 0, direction.z)
        if self.has_to_brake:
            direction = self.bot.physics.keys_to_stop_at(b_obj, x, z)
        elif self.is_on_ice:  # do not slide to the side
            direction = self.bot.physics.keys_to_stop_at(b_obj, x + self.step[0], z + self.step[1])
        b_obj.direction = direction


class PeekAtPlayer(BTAction):
    def __init__(self, world, player=None):
        super().__init__(world)
        self.player = player
        self.hold_position_flag = True
        self.name = f"peek at player {player.username}"

    def on_start(self):
        self.bot.turn_to_point(self.bot_object, self.player.position_eyelevel)

    def action(self):
        if self.duration_ticks > 0:
            self.status = Status.success


class ShowCursor(BTAction):
    def __init__(self, world, player=None, goal=None):
        super().__init__(world)
        self.player = player
        self.goal = goal
        self.hold_position_flag = True
        self.name = f"show player {player.username} cursor"

    def on_start(self):
        look_vector = utils.yaw_pitch_to_vector(self.player.yaw, self.player.pitch)
        block = self.world.grid.raycast_to_block(self.player.position_eyelevel, look_vector)
        look_at = "cursor too far" if block is None else f"cursor at {block}"
        if look_at == self.goal.last_look_at:
            return
        self.goal.last_look_at = look_at
        self.world.chat.send_chat_message(look_at, replaces="cursor")
        if block is None:
            self.bot.turn_to_vector(self.bot_object, look_vector)
        else:
            self.bot.turn_to_point(self.bot_object, block.coords.offset(0.5, 0.5, 0.5))

    def action(self):
        if self.duration_ticks > 0:
            self.status = Status.success


class InventoryAction(BTAction):
    """The server answers each click with the new content of the slots, so the result is checked there."""

    max_ticks = 100

    def __init__(self, world):
        super().__init__(world)
        self.hold_position_flag = True
        self.inventory = world.inventory

    def step(self):
        """Clicks what is needed next. Returns True when nothing is."""
        raise NotImplementedError()

    def action(self):
        if self.duration_ticks % 5:  # leave the server time to answer
            return
        if self.step():
            self.status = Status.success
            self.world.chat.send_chat_message(f"{self.name} finished")
        elif self.duration_ticks >= self.max_ticks:
            self.status = Status.failure
            self.world.chat.send_chat_message(f"{self.name} failed, the server did not accept it")


class DropInventory(InventoryAction):
    name = "drop inventory"

    def step(self):
        slots = self.inventory.occupied_slots()
        for slot, _ in slots:
            self.inventory.drop_slot(slot)
        return not slots


class InventorySelectActive(InventoryAction):
    def __init__(self, world, item_name=None):
        super().__init__(world)
        self.item_name = item_name
        self.name = f"hold item {item_name}"
        self.has_swapped = False

    def is_valid(self):
        if self.inventory.find_item(self.item_name) is None:
            self.world.chat.send_chat_message(f"don't have {self.item_name} in my inventory")
            return False
        return True

    def step(self):
        held = self.inventory.held_item
        if held is not None and held.name == self.item_name:
            return True
        slot = self.inventory.find_item(self.item_name)
        if slot is None:
            return False
        if self.inventory.is_active(slot):
            self.inventory.hold_slot(slot)
        elif not self.has_swapped:  # once: before the answer to the first swap comes, another one would undo it
            self.has_swapped = True
            self.inventory.hold_slot(slot)
        return False

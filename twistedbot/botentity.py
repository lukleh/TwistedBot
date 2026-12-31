import math

from . import (  # noqa: F401, they register what the bot can do
    collecting,
    crafting,
    eating,
    exploring,
    guarding,
    hunting,
    lighting,
    living,
    logbot,
    mining,
    packets,
    shelter,
    skills,
    sleeping,
    using,
    utils,
    wearing,
    windows,
)
from .danger import Dangers
from .gridspace import SLIPPERY
from .hazards import Hazards
from .jobs import Jobs
from .physics import BotObject, Physics
from .places import Places
from .status import Status

log = logbot.getlogger("BOT_ENTITY")

RESPAWN_DELAY = 2.0
TOO_HUNGRY_TO_SPRINT = 6
MAX_TURN, MAX_TURN_CHANGE = 15, 3  # degrees in a tick, while it does nothing with what it looks at
PART_OF_TURN = 0.2  # of what is missing, in a tick
TOO_NEAR_TO_TURN = 1.2  # blocks, nearly below or above


class BotEntity:
    def __init__(self, world, name, attempts=None):
        self.world = world
        self.name = name
        self.bot_object = BotObject()
        self.eid = None
        self.status = Status()
        self.i_am_dead = False
        self.location_received = False
        self.last_input = None
        self.was_sprinting = False
        self.is_loaded = False
        self.jobs = Jobs(world, attempts)
        self.is_holding_position = True
        self.dangers = Dangers()
        self.hazards = Hazards()
        self.hut = None  # that the bot has built around itself
        self.tree_logs = {}  # of the trees that it has found: {name of the dimension: {coords: state}}
        self.seen = {}  # chunks that the server has shown it, by the name of the dimension
        self.places = Places()
        self.memory = None  # the file for them, if there is one
        self.explored = {}  # places where the bot has looked around, by the name of the dimension
        self.bad_beds = {}  # and until which tick the bot does not try them again
        self.placed_bed = None  # where its own bed stands, until it takes it again
        self.no_way_from = None  # the cell from which a search has found nearly no other
        self.unmet = {}  # needs that could not be met: until which tick it does not try again
        self.turning, self.looked_at_tick = (0.0, 0.0), 0  # degrees in a tick, of yaw and pitch
        self.sequence = 0  # of the last click on a block
        self.acknowledged = 0  # of the last one that the server has done

    @property
    def physics(self):
        return Physics(self.world.grid)

    def on_new_surroundings(self):
        self.location_received = False
        self.i_am_dead = False
        self.last_input = None
        self.was_sprinting = False
        self.is_loaded = False
        self.bot_object = BotObject()
        self.places.leave()
        self.jobs.restart()

    def new_location(self, position, velocities, yaw, pitch):
        self.bot_object.set_xyz(*position.tuple)
        self.bot_object.velocities = velocities
        self.bot_object.yaw = yaw
        self.bot_object.pitch = pitch
        self.location_received = True

    def on_death(self):
        if not self.i_am_dead:
            self.i_am_dead = True
            log.msg("I am dead")
            self.places.on_death(self.world)
            self.jobs.on_death()
            utils.do_later(RESPAWN_DELAY, self.respawn, self.world.protocol)

    def respawn(self, protocol):
        if self.i_am_dead and protocol is self.world.protocol and self.world.logged_in:
            protocol.send("client_command", b"\x00")

    @property
    def is_ready(self):
        """Without the blocks around the bot would fall through the ground."""
        return self.location_received and self.world.grid.aabb_in_complete_chunks(self.bot_object.aabb)

    def tick(self):
        if self.is_ready and not self.i_am_dead:
            if not self.is_loaded:  # the server ignores moves and keys before this
                self.is_loaded = True
                self.world.protocol.send("player_loaded")
            b_obj = self.bot_object
            self.is_holding_position = True  # unless the job moves the bot
            self.places.look(self.world)
            if self.memory is not None:
                self.memory.look(self.world.game_ticks, self.places)
            self.jobs.step()
            if self.is_holding_position:
                self.hold_position(b_obj)
            b_obj.is_sprinting = b_obj.is_sprinting and self.can_sprint(b_obj)
            self.physics.tick(b_obj)
            self.send_input(b_obj)
            self.send_location(b_obj)
            b_obj.direction = utils.Vector2D(0, 0)
            b_obj.is_jumping = False
            b_obj.is_sneaking = False
            b_obj.is_sprinting = False
        self.world.protocol.send("client_tick_end")

    def can_sprint(self, b_obj):
        """The server does not check it. Not in water, where it would swim, and not in a jump, which it makes longer."""
        food = self.status.food
        return (food is not None and food > TOO_HUNGRY_TO_SPRINT and not b_obj.is_jumping and not b_obj.is_sneaking
                and (b_obj.on_ground or self.was_sprinting)
                and not self.is_in_water(b_obj))

    def hold_position(self, b_obj):
        """Stay on a ladder, do not drown and do not slide away on ice."""
        if self.is_in_water(b_obj):
            b_obj.is_jumping = True
        elif self.is_on_ladder(b_obj) and not b_obj.on_ground:
            b_obj.is_sneaking = True
        elif b_obj.on_ground and self.physics.state_below(b_obj).friction > SLIPPERY:
            b_obj.direction = self.physics.keys_to_reach_velocity(b_obj, 0, 0)

    def send_input(self, b_obj):
        """Tell the server which keys are pressed; that is how it learns about sneaking. Of sprinting it learns from a
        packet of its own."""
        if b_obj.is_sprinting != self.was_sprinting:
            self.was_sprinting = b_obj.is_sprinting
            action = packets.START_SPRINTING if b_obj.is_sprinting else packets.STOP_SPRINTING
            self.world.protocol.send("player_command", packets.player_command(self.eid, action))
        keys = packets.player_input(jump=b_obj.is_jumping, sneak=b_obj.is_sneaking, sprint=b_obj.is_sprinting)
        if keys != self.last_input:
            self.last_input = keys
            self.world.protocol.send("player_input", keys)

    def send_location(self, b_obj):
        self.world.protocol.send("move_player_pos_rot", packets.move_player_pos_rot(
            b_obj.position, b_obj.yaw, b_obj.pitch, b_obj.on_ground, b_obj.is_collided_horizontally))

    def turn_to_point(self, b_obj, point):
        self.turn_to_vector(b_obj, point - b_obj.position_eyelevel)

    def look_towards(self, b_obj, point):
        """A part of the way in each tick, as a head turns: it gets faster, and slower before the end. For when the bot
        does nothing with what it looks at. The keys do not depend on it, so it walks the same."""
        ticks = self.world.game_ticks
        if ticks - self.looked_at_tick > 1:
            self.turning = 0.0, 0.0
        self.looked_at_tick = ticks
        way = point - b_obj.position_eyelevel
        yaw, pitch = utils.vector_to_yaw_pitch(*way.tuple)
        if math.hypot(way.x, way.z) < TOO_NEAR_TO_TURN:
            yaw = b_obj.yaw
        missing = (yaw - b_obj.yaw + 180) % 360 - 180, pitch - b_obj.pitch
        speeds = []
        for angle, speed in zip(missing, self.turning, strict=True):
            wanted = max(-MAX_TURN, min(MAX_TURN, angle * PART_OF_TURN))
            speeds.append(speed + max(-MAX_TURN_CHANGE, min(MAX_TURN_CHANGE, wanted - speed)))
        self.turning = tuple(speeds)
        b_obj.yaw += self.turning[0]
        b_obj.pitch = max(-90.0, min(90.0, b_obj.pitch + self.turning[1]))

    def turn_to_vector(self, b_obj, vect):
        """At once, for when the server checks what the bot looks at."""
        self.turning = 0.0, 0.0
        if vect.x == 0 and vect.z == 0:  # straight up or down, any yaw is right
            if vect.y != 0:
                b_obj.pitch = -90.0 if vect.y > 0 else 90.0
            return
        b_obj.yaw, b_obj.pitch = utils.vector_to_yaw_pitch(vect.x, vect.y, vect.z)

    def is_on_ladder(self, b_obj):
        return self.physics.is_on_ladder(b_obj)

    def is_in_water(self, b_obj):
        return self.physics.fluid_heights(b_obj.aabb)[0] > 0

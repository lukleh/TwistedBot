import math

from . import config, gamedata, logbot
from .axisbox import AABB
from .packets import POSE_CROUCHING
from .thrown import Thrown
from .utils import Vector

log = logbot.getlogger("ENTITIES")

ZERO = Vector(0.0, 0.0, 0.0)

PLAYER = gamedata.ENTITIES.index("player")

# How much higher than the vehicle the feet of a player are, measured on the server. About zero for the others.
RIDER_HEIGHT = {
    "minecart": -0.41, "horse": 0.84, "skeleton_horse": 0.72, "zombie_horse": 0.72, "donkey": 0.51, "mule": 0.61,
    "pig": 0.27, "strider": 1.1, "camel": 1.4, "camel_husk": 1.4, "llama": 0.77, "trader_llama": 0.77, "nautilus": 0.54,
    "zombie_nautilus": 0.54, "happy_ghast": 3.4,
}


class Entity:
    def __init__(self, eid, etype, position, yaw=0.0, pitch=0.0, head_yaw=0.0, velocity=ZERO, extra=0):
        self.eid = eid
        self.velocity = velocity  # the last that the server has sent, in blocks per tick
        self.extra = extra  # depends on the kind, for a painting or an item frame it is the side where it looks
        self.data = {}  # see gamedata.ENTITY_FIELDS; only what is not usual for the entity
        self.equipment = {}  # see packets.EQUIPMENT_SLOTS
        self.etype = etype
        self.vehicle = None
        self.is_on_lead = False
        self.position = position
        self.body_yaw = yaw
        self.pitch = pitch
        self.yaw = head_yaw  # where it looks

    def __repr__(self):
        return f"EID {self.eid} {self.name}"

    @property
    def name(self):
        return gamedata.ENTITIES[self.etype]

    @property
    def position(self):
        """The server does not send the position of those who ride, only that of the vehicle."""
        if self.vehicle is None:
            return self._position
        name = self.vehicle.name
        height = -0.41 if name.endswith("_boat") else -0.1 if name.endswith("_raft") else RIDER_HEIGHT.get(name, 0)
        return self.vehicle.position.offset(dy=height)

    @position.setter
    def position(self, position):
        self._position = position


class EntityPlayer(Entity):
    def __init__(self, username=None, **kwargs):
        super().__init__(**kwargs)
        self.username = username

    @property
    def is_sneaking(self):
        return self.data.get("pose") == POSE_CROUCHING

    @property
    def position_eyelevel(self):
        eyelevel = config.PLAYER_SNEAKING_EYELEVEL if self.is_sneaking else config.PLAYER_EYELEVEL
        return self.position.offset(dy=eyelevel)

    @property
    def aabb(self):
        return AABB.from_player_coords(self.position)


class Entities:
    """Entities around the bot. The bot itself is not among them."""

    def __init__(self):
        self.entities = {}
        self.thrown = Thrown()  # by the bot, for the order that it does now

    def get_entity(self, eid):
        return self.entities.get(eid)

    def find_player(self, name):
        for entity in self.entities.values():
            if isinstance(entity, EntityPlayer) and entity.username.lower() == name.lower():
                return entity
        return None

    def near(self, position, distance):
        """The nearest first."""
        found = [((entity.position - position).size, entity) for entity in self.entities.values()]
        return [entity for size, entity in sorted(found, key=lambda f: f[0]) if size <= distance]

    def add(self, entity):
        self.entities[entity.eid] = entity
        self.thrown.on_added(entity)

    def remove(self, eids):
        for eid in eids:
            self.set_passengers(eid, [])
            if (entity := self.entities.pop(eid, None)) is not None:
                self.thrown.on_removed(entity)

    def set_passengers(self, eid, passengers):
        """Who rides the entity now; the others have got off."""
        vehicle = self.get_entity(eid)
        if vehicle is None:
            return
        for entity in self.entities.values():
            if entity.eid in passengers:
                entity.vehicle = vehicle
            elif entity.vehicle is vehicle:
                entity.position = entity.position  # until the server says where they are
                entity.vehicle = None

    def move(self, eid, delta):
        """Move by 1/4096 of a block. The server counts from a position rounded to the same units."""
        entity = self.get_entity(eid)
        if entity is not None:
            entity.position = Vector(*(
                p if d == 0 else (math.floor(p * 4096 + 0.5) + d) / 4096
                for p, d in zip(entity.position.tuple, delta, strict=True)))

    def teleport(self, eid, position):
        entity = self.get_entity(eid)
        if entity is not None:
            entity.position = position

    def look(self, eid, yaw=None, pitch=None, head_yaw=None):
        entity = self.get_entity(eid)
        if entity is None:
            return
        if yaw is not None:
            entity.body_yaw = yaw
        if pitch is not None:
            entity.pitch = pitch
        if head_yaw is not None:
            entity.yaw = head_yaw

"""Facts about the supported Minecraft version, generated from the official server (see tools/minecraft_data)."""

import gzip
import json
from importlib.resources import files

_data = json.loads(gzip.decompress(files(__package__).joinpath("data", "minecraft.json.gz").read_bytes()))

VERSION = _data["version"]
PROTOCOL = _data["protocol"]

PACKET_IDS = _data["packets"]  # state -> "clientbound" / "serverbound" -> name -> id
PACKET_NAMES = {
    state: {side: {pid: name for name, pid in packets.items()} for side, packets in sides.items()}
    for state, sides in PACKET_IDS.items()
}

BLOCKS = _data["blocks"]
STATE_COUNT = _data["state_count"]
SHAPES = _data["shapes"]
FLUIDS = _data["fluids"]
CLIMBABLE = frozenset(_data["climbable"])
SIGNS = frozenset(_data["signs"])

ITEMS = _data["items"]
ITEM_IDS = {name: i for i, name in enumerate(ITEMS)}
INGREDIENTS = _data["ingredients"]
RECIPES = _data["recipes"]  # [item, count, width, indexes to INGREDIENTS], see parse_recipes in the tool
ENTITIES = _data["entities"]
COMPONENTS = _data["components"]
ATTRIBUTES = _data["attributes"]

EFFECTS = _data["effects"]
MENUS = _data["menus"]
PARTICLES = _data["particles"]
PARTICLES_WITH_DATA = _data["particles_with_data"]
COMPONENT_VALUES = _data["component_values"]  # in hex, as on the wire
ITEM_COMPONENTS = _data["item_components"]  # for each item indexes of what it has from the start
ENTITY_VALUE_KINDS = _data["entity_value_kinds"]
ENTITY_FIELDS = _data["entity_fields"]

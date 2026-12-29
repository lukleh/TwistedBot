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
ENTITIES = _data["entities"]
COMPONENTS = _data["components"]
ATTRIBUTES = _data["attributes"]

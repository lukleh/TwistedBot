"""Light around the commander in the evening. Monsters do not appear where a block gives any light, and the commander
sees those that come."""

from weakref import WeakKeyDictionary

from . import logbot
from .jobs import need
from .sleeping import is_evening, is_free
from .using import place

log = logbot.getlogger("LIGHTING")

TORCH = "torch"  # gives 14, one less with each block
LIGHTS = {TORCH, "soul_torch", "copper_torch", "glowstone", "shroomlight", "campfire", "soul_campfire", "end_rod",
          "beacon", "redstone_lamp", "furnace", "smoker", "blast_furnace", "lava", "fire"}
KINDS = "lantern", "wall_torch", "froglight", "copper_bulb"  # ends of names
NEAR = 8  # blocks around the commander, in which there should be a light
UP_OR_DOWN = 4
MAX_WAY = 24  # blocks from the bot to the commander
STAYS_TICKS = 60  # not while the commander walks: that would leave a trail of torches
SAME_PLACE = 3  # blocks
LOOK_TICKS = 20
BESIDE = 2  # blocks from the commander, not in the face

stays = WeakKeyDictionary()  # commander: the place, and since which tick


@need
def light_for_commander(world):
    commander, now = world.commander.entity, world.game_ticks
    if commander is None or world.commander.game_mode in ("creative", "spectator"):
        return None
    where, since = stays.get(commander, (None, now))
    if where is None or where.distance(commander.position) > SAME_PLACE:
        stays[commander] = commander.position, now
        return None
    if (now - since < STAYS_TICKS or now % LOOK_TICKS or world.inventory.find_item(TORCH) is None
            or not is_evening(world.day_clock) and world.dimension.name == "overworld"
            or commander.position.distance(world.bot.bot_object.position) > MAX_WAY
            or has_light(world, commander.position.grid_shift())):
        return None
    return light_the_place


def has_light(world, middle):
    return any(is_light(world.grid.get_state(middle.x + dx, middle.y + dy, middle.z + dz))
               for dx in range(-NEAR, NEAR + 1) for dz in range(-NEAR, NEAR + 1)
               for dy in range(-UP_OR_DOWN, UP_OR_DOWN + 1))


def is_light(state):
    """Some give it only while they burn. That of redstone torches is weak."""
    return (state.name in LIGHTS or state.name.endswith(KINDS) and not state.name.startswith("redstone")
            ) and state.properties.get("lit") != "false"


async def light_the_place(job):
    middle = job.world.commander.entity.position.grid_shift()
    around = [middle.offset(dx, dy, dz) for dx in range(-4, 5) for dz in range(-4, 5) for dy in (0, 1, -1)]
    cells = [cell for cell in around if cell.distance(middle) >= BESIDE and is_free(job.world, cell)]
    if not cells:
        return
    coords = min(cells, key=lambda cell: (cell.distance(middle), cell.distance(job.body.position)))
    await place(job, TORCH, coords)
    log.msg(f"a torch for the commander at {coords}")

"""Keeps monsters away from the commander: the bot kills them before they get to hit.

A monster near the commander is an emergency. It goes before every order and whatever else the bot does, only its own
life comes first: what comes near the bot itself is for danger.py, and it goes for nothing that it could not beat.
"""

from weakref import WeakKeyDictionary

from . import logbot
from .danger import GUARDED, MOBS, can_fight, can_win, fight, first_to_hit, sees
from .jobs import alarm, skill
from .sleeping import get_up, is_dark

log = logbot.getlogger("GUARDING")

EMERGENCY = -1  # urgency; the dangers for the bot have 0 and more
MAX_WAY = 32  # blocks from the bot
TOGETHER = 6  # blocks; those so near to the first one join the fight
LOOK_TICKS = 10  # between two looks around
UNREACHABLE_TICKS = 100

unreachable = WeakKeyDictionary()  # monster: until which tick the bot does not try to get to it


def monsters(world):
    """Those that the commander has to fear and that the bot can beat, with their kind. The nearest to the commander
    first."""
    commander = world.commander.entity
    if commander is None or world.commander.game_mode in ("creative", "spectator"):
        return []
    eyes, now, found = (commander.position_eyelevel, world.bot.bot_object.position_eyelevel), world.game_ticks, []
    for entity in world.entities.entities.values():
        mob = MOBS.get(entity.name)
        if (mob is None or not can_fight(world, entity, mob) or entity.data.get("health", 1) <= 0
                or unreachable.get(entity, 0) > now):
            continue
        if mob.is_neutral and not is_dark(world.day_clock):  # a spider in the light
            continue
        distance = entity.position.distance(commander.position)
        if (distance <= GUARDED and entity.position.distance(world.bot.bot_object.position) <= MAX_WAY
                and any(sees(world.grid, eye, entity, mob) for eye in eyes)):
            found.append((distance, entity, mob))
    found = [(entity, mob) for _, entity, mob in sorted(found, key=lambda monster: monster[0])]
    return [monster for monster in found
            if can_win(world, [other for other in found
                               if other[0].position.distance(monster[0].position) <= TOGETHER])]


@alarm(urgency=EMERGENCY)
def commander_in_danger(world):
    if (world.game_ticks % LOOK_TICKS or world.bot.status.game_mode not in ("survival", "adventure")
            or not monsters(world)):
        return None
    return "protect"


@skill("protect", title=lambda world: f"protect {world.commander.name}")
async def protect(job):
    get_up(job.world)
    while found := monsters(job.world):
        entity, mob = first_to_hit(job.world, found)
        if not await fight(job, entity, mob, found):
            log.msg(f"cannot get to {entity.name} at {entity.position}")
            unreachable[entity] = job.world.game_ticks + UNREACHABLE_TICKS
        await job.tick()

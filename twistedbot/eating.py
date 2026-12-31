"""Eating when the bot is hungry. With less than 18 of 20 it does not heal, with 6 it cannot run, with 0 it starves."""

from . import gamedata, logbot, packets
from .jobs import Failed, Reason, need, skill
from .skills import hold_item

log = logbot.getlogger("EATING")

HEALS_FROM = 18  # of 20
HUNGRY = 6
FULL = 20
MAX_ANSWER_TICKS = 40
APPLY_EFFECTS = 0  # what an item can do to who eats it
HUNGER = gamedata.EFFECTS.index("hunger")
BAD = {"suspicious_stew"}  # its effects are not in the data that the server sends


def effects_of(item):
    """Ids of the effects that the item has on who eats it. None when it does something else, like a chorus fruit."""
    names = set()
    for kind, value in item.get("consumable")[4]:
        if kind != APPLY_EFFECTS:
            return None
        names |= {effect for effect, _ in value[0]}
    return names


def choose_food(status, items):
    """What to eat now, or None. Nothing that does harm, and no golden apple. What can only make the bot hungrier, such
    as rotten flesh, just when there is nothing else and it could not run. Not more than it needs, unless it is hurt."""
    if status.food is None or status.food >= HEALS_FROM:
        return None
    foods = {}
    for item in items:
        if item.get("food") and item.get("consumable") and item.name not in BAD:
            effects = effects_of(item)
            if effects is not None and effects <= {HUNGER}:
                foods.setdefault(bool(effects), []).append(item)
    is_urgent = status.food <= HUNGRY
    safe = foods.get(False) or is_urgent and foods.get(True)
    if not safe:
        return None
    missing = FULL - status.food
    if fitting := [item for item in safe if item.get("food")[0] <= missing]:
        return max(fitting, key=lambda item: item.get("food")[:2])
    return min(safe, key=lambda item: item.get("food")[:2]) if is_urgent or status.health < FULL else None


@need(stays=True)
def hunger(world):
    if world.bot.status.game_mode not in ("survival", "adventure"):
        return None
    food = choose_food(world.bot.status, [item for _, item in world.inventory.occupied_slots()])
    return food and eat(food.name)


def eat(item_name):
    async def run(job):
        await eat_item(job, item_name)
    return run


@skill("eat", title=lambda world, item_name: f"eat {item_name}")
async def eat_item(job, item_name):
    """The server ends it, after the time that the item needs."""
    inventory, status = job.world.inventory, job.bot.status
    await hold_item(job, item_name)
    item, before = inventory.held_item, inventory.count_items()[item_name]
    if not item.get("consumable"):
        raise Failed(Reason.REFUSED, f"cannot eat {item_name}")
    ticks = round(item.get("consumable")[0] * 20)
    log.msg(f"eat {item_name}, food {status.food}, health {status.health}")
    job.bot.sequence += 1
    job.world.protocol.send("use_item", packets.use_item(job.bot.sequence, job.body.yaw, job.body.pitch))
    await job.until(lambda: inventory.count_items()[item_name] < before, ticks + MAX_ANSWER_TICKS, Reason.REFUSED,
                    f"the server does not let me eat {item_name}")

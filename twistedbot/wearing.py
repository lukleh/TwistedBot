"""Putting on the best armor that the bot has."""

from . import logbot
from .inventory import MAIN_SLOT, OFFHAND_SLOT, SWAP
from .jobs import Failed, Reason, need

log = logbot.getlogger("WEARING")

SLOTS = {"helmet": 5, "chestplate": 6, "leggings": 7, "boots": 8}
MATERIALS = "leather", "copper", "golden", "chainmail", "turtle", "iron", "diamond", "netherite"  # the best one last
MAX_ANSWER_TICKS = 40


def better_armor(inventory):
    """Slots with something better than what the bot wears: {slot to wear it: slot where it is}."""
    found = {}
    for piece, worn_slot in SLOTS.items():
        best = worth(inventory.slots[worn_slot], piece)
        for slot in range(MAIN_SLOT, OFFHAND_SLOT):
            if worth(inventory.slots[slot], piece) > best:
                best, found[worn_slot] = worth(inventory.slots[slot], piece), slot
    return found


def worth(item, piece):
    """0 for nothing, or what is no armor."""
    if item is None:
        return 0
    material, _, kind = item.name.rpartition("_")
    return MATERIALS.index(material) + 1 if kind == piece and material in MATERIALS else 0


@need(stays=True)
def armor(world):
    if world.bot.status.game_mode not in ("survival", "adventure") or not better_armor(world.inventory):
        return None
    return wear_the_best


async def wear_the_best(job):
    """It changes places with what the bot wears, so that needs no room."""
    inventory = job.world.inventory
    while better := better_armor(inventory):
        worn_slot, slot = next(iter(better.items()))
        name = inventory.slots[slot].name
        inventory.hold_slot(slot)
        inventory.click(worn_slot, inventory.active_slot, SWAP)
        await job.until(lambda: inventory.answer is not None, MAX_ANSWER_TICKS, Reason.REFUSED,
                        "the server does not answer")
        if inventory.slots[worn_slot] is None or inventory.slots[worn_slot].name != name:
            raise Failed(Reason.REFUSED, f"I cannot put on my {name}")
        log.msg(f"I wear {name}")

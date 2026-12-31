"""The chest in the home of the bot: what it does not need to carry, and what it gets back from there.

The bot remembers what is in it, so that it can count on that when it plans. It looks again each time it opens it,
because others can use the chest too.
"""

from collections import Counter

from . import gamedata, logbot
from .home import go_home, home_of, put
from .inventory import MAIN_SLOT, OFFHAND_SLOT, SHARED_SLOTS
from .jobs import Failed, Reason, skill
from .planning import HAVE, Step, have, method
from .shelter import stand_in
from .windows import window_of

log = logbot.getlogger("STORING")

CHEST = "chest"
PLACE_CHEST, PUT_AWAY, TAKE_OUT = "place my chest", "put away", "take out"
FEW_FREE = 8  # slots; with fewer it puts things away
MANY = 6  # stacks that it does not need, which are worth the way
TICKS_AT_CHEST = 60
NAMES = set(gamedata.ITEM_IDS)
LOGS = {name for name in NAMES if name.endswith(("_log", "_stem")) and not name.startswith("stripped_")}
PLANKS = {name for name in NAMES if name.endswith("_planks")}
TOOLS = {name for name in NAMES if name.endswith(("_sword", "_axe", "_pickaxe", "_shovel", "_hoe", "_bed", "bucket"))}
ARMOR = {name for name in NAMES if name.endswith(("_helmet", "_chestplate", "_leggings", "_boots"))}
KEPT = [  # so many of all of these together
    (LOGS, 32), (PLANKS, 48), ({"cobblestone"}, 64), ({"dirt"}, 32), ({"torch"}, 32), ({"coal", "charcoal"}, 32),
    ({"stick"}, 8), ({"raw_iron"}, 32), ({"iron_ingot"}, 32), ({"crafting_table"}, 1), ({"furnace"}, 1),
    *(({name}, 1) for name in TOOLS | ARMOR)]


def chest_of(world):
    """The home with a chest in it, as far as the bot knows, or None."""
    home = home_of(world)
    if home is None or world.bot.places.chest is None:
        return None
    x, y, z = home.chest.tuple
    if world.grid.is_loaded(x, z) and world.grid.get_state(x, y, z).name != CHEST:
        world.bot.places.chest = None
        return None
    return home


def surplus(world):
    """What the bot does not need to carry, with how many. Food it keeps."""
    counts, left = Counter(), Counter()
    for item in own_items(world):
        if not item.get("food"):
            counts[item.name] += item.count
    left.update(counts)
    for names, most in KEPT:
        for name in sorted(names & counts.keys(), key=lambda name: -counts[name]):
            kept = min(most, counts[name])
            left[name] -= kept
            most -= kept
    return +left


def own_items(world):
    """Without what it wears."""
    return [item for item in world.inventory.slots[MAIN_SLOT:OFFHAND_SLOT] if item is not None]


def is_worth_the_way(world):
    more = surplus(world)
    stacks = sum(item.name in more for item in own_items(world))
    is_nearly_full = SHARED_SLOTS - len(own_items(world)) < FEW_FREE
    return bool(more) and (stacks >= MANY or is_nearly_full)


async def go_to_chest(job):
    home = chest_of(job.world)
    if home is None:
        raise Failed(Reason.NOT_FOUND, "I have no chest")
    await go_home(job, home)
    await stand_in(job, home.at(0, 1))
    return home.chest


def look_into(job):
    """What the server shows in the open window."""
    inventory, found = job.world.inventory, Counter()
    for item in inventory.window_slots[:inventory.first_shared]:
        if item is not None:
            found[item.name] += item.count
    job.bot.places.chest = found


@skill(PLACE_CHEST, title=lambda world: "place a chest in my home")
async def place_chest(job):
    home = home_of(job.world)
    if home is None:
        raise Failed(Reason.NOT_FOUND, "I have no home")
    await go_home(job, home)
    await stand_in(job, home.at(0, 1))
    await put(job, home.chest, [CHEST])
    job.bot.places.chest = Counter()


@skill(PUT_AWAY, title=lambda world: "put away what I do not need")
async def put_away(job):
    coords = await go_to_chest(job)
    async with window_of(job, coords) as window:
        moved = Counter()
        for name, count in surplus(job.world).items():
            moved[name] = await window.move(name, count, window.shared_slots(), window.own_slots())
        look_into(job)
    if not +moved:
        raise Failed(Reason.REFUSED, "my chest is full")
    log.msg(f"put away {dict(+moved)} in the chest at {coords}")


@skill(TAKE_OUT, title=lambda world, name, count: f"take {count} {name} out of my chest")
async def take_out(job, name, count):
    coords = await go_to_chest(job)
    async with window_of(job, coords) as window:
        moved = await window.move(name, count, window.own_slots(), window.shared_slots())
        look_into(job)
    if moved < count:
        raise Failed(Reason.MISSING, f"there were only {moved} {name} in my chest")


# ---- for the planner

@method("chest")
def a_chest(plan):
    world = plan.job.world
    if home_of(world) is None or chest_of(world) is not None:
        yield []
    else:
        yield [have(CHEST), Step(PLACE_CHEST, (), (), TICKS_AT_CHEST + home_of(world).ticks_away(world))]


@method("order")
def in_the_bag(plan):
    world = plan.job.world
    home = chest_of(world)
    if home is None or not is_worth_the_way(world):
        yield []
    else:
        yield [Step(PUT_AWAY, (), (), TICKS_AT_CHEST + home.ticks_away(world))]


@method(HAVE)
def from_the_chest(plan, name, count):
    world = plan.job.world
    home = chest_of(world)
    planned = sum(step.args[1] for step in plan.steps if step.skill == TAKE_OUT and step.args[0] == name)
    if home is not None and world.bot.places.chest[name] - planned >= count:
        yield [Step(TAKE_OUT, (name, count), ((name, count),), TICKS_AT_CHEST + home.ticks_away(world))]

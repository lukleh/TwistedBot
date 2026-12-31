"""Living alone, without an order for every step: a list of what the bot wants to have, always the first that it does
not have yet. It looks for a place with trees or animals when it sees none. At night it sleeps or stays in a hut.

For the hut and the tools it plans the steps, see planning.py. The rest is still a routine that is written here.
"""

import functools
from collections import Counter
from dataclasses import dataclass

from . import gamedata, logbot, planning
from .collecting import collect, pick_up, source_of
from .crafting import craft
from .exploring import explore
from .hunting import COLOURS, MEAT, is_wild
from .jobs import LIVE_ALONE, SKILLS, Failed, Reason, is_alone, need, skill
from .planning import CRAFT_AT_TABLE, HAVE, Step, have, method
from .shelter import stay
from .sleeping import BEDS, MAX_ANSWER_TICKS, is_dark, is_free, own_bed, sleep
from .using import break_block, place

log = logbot.getlogger("LIVING")

TABLE = "crafting_table"
WOODS = [name.removesuffix("_planks") for name in gamedata.ITEM_IDS if name.endswith("_planks")]
LOGS = {name: f"{wood}_planks" for wood in WOODS for name in (f"{wood}_log", f"{wood}_stem")
        if name in gamedata.ITEM_IDS}
PLANKS = 4  # from a log
FOR_HUT = 10  # planks
WOOL = 3  # for a bed, of one colour
ENOUGH_FOOD = 24  # what it fills, of the 20 that a player has
MEAT_AT_ONCE = 3
SEARCHES = 3  # legs of a way to another place, before it looks at the rest of the list
NEAR = 8  # blocks to its bed, to go back there at night
GET_MORE = "get more"  # the skill
TICKS_FOR_A_LOG = 80  # a guess
MAX_WAKES = 3  # times that it goes to bed again in a night
LATER = 300  # ticks until it tries again what did not work
REST = 100  # ticks, when it has everything
WAIT_FOR_DROPS = 15
DROPS_NEAR = 5  # blocks


@dataclass(frozen=True)
class Goal:
    name: str
    is_met: object  # from the world
    reach: object  # an async function that gets the job
    key: object  # to remember that it did not work


# ---- what it has

def counts_of(world):
    counts = Counter()
    for _, item in world.inventory.occupied_slots():
        counts[item.name] += item.count
    return counts


def food_of(world):
    return sum(item.count * item.get("food")[0] for _, item in world.inventory.occupied_slots()
               if item.get("food") and item.name != "rotten_flesh")


# ---- how it gets that

@skill(GET_MORE, title=lambda world, what, more: f"get {more} more {what.replace('_', ' ')}")
async def get(job, what, more):
    wanted, source = source_of(job.world, what)
    await collect(job, wanted, wanted.held() + more, source)


async def get_food(job):
    await get(job, MEAT, MEAT_AT_ONCE)


async def make_planks(job, count):
    """So many in all. Of the logs, whatever trees they are from."""
    for name, planks in LOGS.items():
        counts = counts_of(job.world)
        missing = count - sum(counts[planks] for planks in set(LOGS.values()))
        if missing <= 0:
            return
        if counts[name]:
            await craft(job, planks, min(missing, PLANKS * counts[name]))


@skill(CRAFT_AT_TABLE, title=lambda world, item_name, count: f"craft {count} {item_name} at my table")
async def craft_at_table(job, item_name, count):
    await at_table(job, lambda coords: craft(job, item_name, count, coords))


async def at_table(job, make):
    """Places a crafting table, makes something there and takes the table with it again."""
    if not counts_of(job.world)[TABLE]:
        await make_planks(job, PLANKS)
        await craft(job, TABLE, 1)
    coords = place_for_table(job.world)
    if coords is None:
        raise Failed(Reason.NOT_FOUND, "there is no room for my crafting table")
    await place(job, TABLE, coords)
    try:
        await make(coords)
    except Failed:
        await take(job, coords, {TABLE})
        raise
    await take(job, coords, {TABLE})


def place_for_table(world):
    """A free cell on the ground near the bot, but not where it stands."""
    here = world.grid.standing_on(world.bot.bot_object.aabb)
    if here is None:
        return None
    around = [here.offset(dx, dy, dz) for dx in range(-3, 4) for dz in range(-3, 4) for dy in (0, 1, -1)
              if max(abs(dx), abs(dz)) > 1]
    return min((cell for cell in around if is_free(world, cell)), key=lambda cell: cell.distance(here), default=None)


async def take(job, coords, names):
    """What the bot has placed itself."""
    if job.world.grid.get_state(*coords.tuple).name not in names:
        return
    await break_block(job, coords)
    await job.wait(WAIT_FOR_DROPS)
    for entity in job.world.entities.near(coords, DROPS_NEAR):
        if entity.name == "item" and entity.data.get("item") and entity.data["item"].name in names:
            await pick_up(job, entity)


def wool_to_get(world):
    """The colour of which the bot has the most, or that of the sheep it sees. None without any."""
    held = counts_of(world)
    in_sight = Counter(COLOURS[entity.data.get("wool", 0) & 15] for entity in world.entities.entities.values()
                       if entity.name == "sheep" and is_wild(entity) and not entity.data.get("wool", 0) & 16)
    enough = [colour for colour in COLOURS if held[f"{colour}_wool"] + in_sight[colour] >= WOOL]
    return max(enough, key=lambda colour: held[f"{colour}_wool"], default=None)


async def get_bed(job):
    try:
        await take_bed(job)
    except Failed as e:
        log.msg(e.detail)
        job.bot.placed_bed = None
    if own_bed(job.world) is not None:
        return
    colour = wool_to_get(job.world)
    if colour is None:
        raise Failed(Reason.NOT_FOUND, "I see too few sheep of one colour for a bed")
    wool = f"{colour}_wool"
    missing = WOOL - counts_of(job.world)[wool]
    if missing > 0:
        await get(job, wool, missing)
    await make_planks(job, WOOL)
    await at_table(job, lambda coords: craft(job, f"{colour}_bed", 1, coords))


GOALS = [
    Goal("food", lambda world: food_of(world) >= ENOUGH_FOOD, get_food, "food"),
    Goal("a bed", own_bed, get_bed, "a bed"),
]


# ---- what it plans, before the other goals

PLANNED = ["hut", "tools"]


@method("hut")
def planks_for_hut(plan):
    yield [have(LOGS.values(), FOR_HUT)]


@method("tools")
def sword_and_axe(plan):
    yield [have((name for name in gamedata.ITEM_IDS if name.endswith(kind)), stays=True) for kind in ("_sword", "_axe")]


@method(HAVE, gathers=LOGS)
def cut_trees(plan, name, count):
    """Oak stands for whatever trees there are. When the bot has the logs it plans again, for the kind that they are."""
    if name == "oak_log":
        yield [Step(GET_MORE, ("logs", count), ((name, count),), TICKS_FOR_A_LOG * count)]


async def do_step(step, job):
    before = result_of(job.world, step)
    try:
        await SKILLS[step.skill].run(job, *step.args)
    except Failed as e:
        if result_of(job.world, step) <= before:
            raise
        log.msg(f"a part of it is done: {e.detail}")


def result_of(world, step):
    """How many it has of what the step gets. Only that tells whether it was of use: while the bot tries it can also eat
    something or pick something up."""
    if step.skill == GET_MORE:
        return source_of(world, step.args[0])[0].held()
    counts = counts_of(world)
    return sum(counts[name] for name, _ in step.gives)


# ---- the night

@need
def night_alone(world):
    """Whatever it is doing."""
    return spend_night if is_alone(world) and world.dimension.name == "overworld" and is_dark(world.day_clock) else None


async def spend_night(job):
    """In its bed. When mobs have driven it away from there, in a hut right where it is: on the way back through the
    dark others would only drive it further. It takes the bed with it in the morning."""
    for _ in range(MAX_WAKES):
        if not is_dark(job.world.day_clock) or not has_bed_near(job.world):
            break
        try:
            await sleep(job)
            await job.wait(MAX_ANSWER_TICKS)  # the time comes after it has got up
        except Failed as e:
            log.msg(e.detail)
            break
    if is_dark(job.world.day_clock):
        await make_planks(job, FOR_HUT)
        await stay(job)
    await take_bed(job)


def has_bed_near(world):
    placed = world.bot.placed_bed
    return own_bed(world) is not None or placed is not None and placed.distance(world.bot.bot_object.position) <= NEAR


async def take_bed(job):
    """The one that it has placed, also when a mob has driven it away from there."""
    coords, job.bot.placed_bed = job.bot.placed_bed, None
    if coords is not None:
        try:
            await take(job, coords, BEDS)
        except Failed:
            job.bot.placed_bed = coords
            raise


# ---- the day

@skill(LIVE_ALONE, title=lambda world: "live on my own", goes_on=True)
async def live(job):
    later = {}  # goals and steps that did not work: until which tick it does the others
    while True:
        await job.look_after_itself()
        goal = await next_goal(job, later)
        if goal is None:
            await job.wait(REST)
            continue
        try:
            await look_for(job, goal)
        except Failed as e:
            log.msg(f"{goal.name}: {e.detail}")
            later[goal.key] = job.world.game_ticks + LATER
        await job.tick()


async def next_goal(job, later):
    plan = await planning.make(job, PLANNED, later)
    if plan.steps:
        step = plan.first()
        log.msg(f"next: {' '.join(map(str, (step.skill, *step.args)))}, the first of {len(plan.steps)} steps")
        return Goal(step.skill, None, functools.partial(do_step, step), step.key)
    now = job.world.game_ticks
    goal = next((goal for goal in GOALS if later.get(goal.key, 0) <= now and not goal.is_met(job.world)), None)
    if goal is not None:
        log.msg(f"next: {goal.name}")
    return goal


async def look_for(job, goal):
    """Here, or some way from here."""
    for search in range(SEARCHES + 1):
        try:
            return await goal.reach(job)
        except Failed as e:
            if search == SEARCHES or e.reason not in (Reason.NOT_FOUND, Reason.NO_PATH):
                raise
            log.msg(e.detail)
        await explore(job)

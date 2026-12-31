"""Living alone, without an order for every step: goals, the most important one first, and the methods for them. The
planner makes the steps, see planning.py. At night the bot sleeps or stays in a hut, that is still a routine.
"""

import math
from collections import Counter

from . import gamedata, home, logbot, planning, storing  # noqa: F401, the last one is only for the planner
from .collecting import collect, pick_up, source_of
from .crafting import craft
from .exploring import explore
from .home import go_home, home_of
from .hunting import COLOUR, COLOURS, MEAT, SHEARED, is_wild
from .jobs import LIVE_ALONE, SKILLS, Failed, Reason, is_alone, need, skill
from .places import DIED, fetch_things
from .planning import CRAFT_AT_TABLE, HAVE, Step, have, method
from .shelter import BLOCKS_FOR_ROOM, MATERIAL, material_of, open_hut, stay, take_shelter
from .sleeping import BEDS, DARK, DAY, MAX_ANSWER_TICKS, is_dark, is_evening, is_free, own_bed, sleep, sleep_in
from .using import break_block, place
from .windows import smelt

log = logbot.getlogger("LIVING")

TABLE, FURNACE = "crafting_table", "furnace"
WOODS = [name.removesuffix("_planks") for name in gamedata.ITEM_IDS if name.endswith("_planks")]
LOGS = {name: f"{wood}_planks" for wood in WOODS for name in (f"{wood}_log", f"{wood}_stem")
        if name in gamedata.ITEM_IDS}
PLANKS = 4  # from a log
STONE_OR_BETTER = "stone", "copper", "iron", "diamond", "netherite"
IRON_OR_BETTER = "iron", "diamond", "netherite"
PICKAXES_FOR = {"cobblestone": ("wooden", "golden", *STONE_OR_BETTER), "coal": ("wooden", "golden", *STONE_OR_BETTER),
                "raw_iron": STONE_OR_BETTER}  # of these materials, with others it drops nothing
EARTH = "dirt"  # comes without a tool
SMELTED = {"charcoal": [tuple(LOGS)], "iron_ingot": [("raw_iron",)]}  # from any of these
FUELS = [(("coal", "charcoal"), 8), (tuple(sorted(set(LOGS.values()))), 1.5)]  # and how many items one smelts
TORCHES = 16
STOCK_OF_LOGS, STOCK_OF_STONE, STOCK_OF_FOOD = 32, 64, 60
FOR_HUT = 10  # planks
WOOL = [f"{colour}_wool" for colour in COLOURS]
ENOUGH_FOOD = 24  # what it fills, of the 20 that a player has
MEAT_AT_ONCE = 3
SEARCHES = 3  # legs of a way to another place, before it looks at the rest of the list
NEAR = 8  # blocks to its bed, to go back there at night
GET_MORE, TAKE_BED, EXPLORE = "get more", "take my bed", "explore"  # the skills
SMELT = "smelt at my furnace"
TICKS_TO_SMELT, TICKS_FOR_STONE, TICKS_FOR_ORE, TICKS_FOR_EARTH = 200, 60, 200, 40
TICKS_FOR_A_LOG, TICKS_FOR_AN_ANIMAL, TICKS_TO_EXPLORE, TICKS_FOR_A_BLOCK = 80, 200, 600, 5  # guesses
TICKS_TO_BUILD = 2000
COMES_HOME = 12200  # tick of the day at which it wants to be there
NEAR_HOME = 64  # blocks; it goes there to make something
WALK_IN_THE_DARK = 48  # blocks
ROOM = 3  # cells in a row: the one where it stands, and two for the bed
MAX_WAKES = 3  # times that it goes to bed again in a night
LATER = 300  # ticks until it tries again what did not work
REST = 100  # ticks, when it has everything
WAIT_FOR_DROPS = 15
DROPS_NEAR = 5  # blocks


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


async def make_planks(job, count):
    """So many in all. Of the logs, whatever trees they are from."""
    for name, planks in LOGS.items():
        counts = counts_of(job.world)
        missing = count - sum(counts[planks] for planks in set(LOGS.values()))
        if missing <= 0:
            return
        if counts[name]:
            await craft(job, planks, min(missing, PLANKS * counts[name]))


@skill(TAKE_BED, title=lambda world: "take my bed")
async def take_my_bed(job):
    """Whatever goes wrong, it does not come back for it."""
    try:
        await take_bed(job)
    except Failed:
        job.bot.placed_bed = None
        raise


@skill(CRAFT_AT_TABLE, title=lambda world, item_name, count: f"craft {count} {item_name} at my table")
async def craft_at_table(job, item_name, count):
    await at_table(job, lambda coords: craft(job, item_name, count, coords))


async def get_home(job):
    """Its home, when it is there or has gone there because it is near. Otherwise None, also when it finds there that
    something is missing: from far it cannot see that."""
    mine = home_of(job.world)
    if mine is None or mine.entrance.distance(job.body.position) > NEAR_HOME:
        return None
    try:
        await go_home(job, mine)
    except Failed as e:
        log.msg(f"I do not get home: {e.detail}")
        return None
    return home_of(job.world)


async def at_table(job, make):
    """At home when that is near. Otherwise it places a crafting table, makes something there and takes the table
    with it again."""
    if (mine := await get_home(job)) is not None:
        return await make(mine.table)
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


@skill(SMELT, title=lambda world, result, count: f"make {count} {result} in my furnace")
async def smelt_at_furnace(job, result, count):
    """Of what it has the most, whatever wood it is. Away from home it places its furnace and takes it with it again."""
    counts = counts_of(job.world)
    item_name = max((name for names in SMELTED[result] for name in names), key=lambda name: counts[name])
    burns = {name: each * counts[name] for names, each in FUELS for name in names}
    fuel = next((name for name in burns if burns[name] >= count), max(burns, key=burns.get))
    count = min(count, counts[item_name])
    if not count:
        raise Failed(Reason.MISSING, f"I have nothing to make {result} of")
    if (mine := await get_home(job)) is not None:
        return await smelt(job, item_name, count, fuel, mine.furnace)
    coords = place_for_table(job.world)
    if coords is None:
        raise Failed(Reason.NOT_FOUND, "there is no room for my furnace")
    await place(job, FURNACE, coords)
    try:
        await smelt(job, item_name, count, fuel, coords)
    except Failed:
        await take(job, coords, {FURNACE})
        raise
    await take(job, coords, {FURNACE})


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


# ---- what it plans

BASICS = ["hut", "tools", "food", "bed"]
ARMOR = ["chestplate", "leggings", "helmet", "boots"]  # a goal for each: it wears one before it has iron for all
PLANNED = [*BASICS, "shelter", "stone tools", "torches", "home", "chest", "order", "stock", "iron tools", *ARMOR]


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


@method("shelter")
def blocks_for_room(plan):
    """Earth is everywhere and needs no tool."""
    yield [] if home_of(plan.job.world) else [have(MATERIAL, BLOCKS_FOR_ROOM, stays=True)]


@method("stone tools")
def tools_of_stone(plan):
    """Or of something better. The pickaxe first, it gets the stone for the others."""
    yield [tool(kind, STONE_OR_BETTER) for kind in ("pickaxe", "sword", "axe")]


@method("torches")
def torches(plan):
    yield [have("torch", TORCHES, stays=True)]


@method("iron tools")
def tools_of_iron(plan):
    yield [tool(kind, IRON_OR_BETTER) for kind in ("pickaxe", "sword", "axe")]


@method(HAVE)
def stands_at_home(plan, name, count):
    """Near its home the bot makes things there and needs no other."""
    mine = home_of(plan.job.world)
    here = plan.job.world.bot.bot_object.position
    if name in (TABLE, FURNACE) and mine and mine.entrance.distance(here) <= NEAR_HOME:
        yield []


@method("home")
def a_home(plan):
    """With all that is in it, before it begins. It is of wood or stone. In the afternoon it waits for the next day."""
    world = plan.job.world
    if home_of(world) or home.is_too_late(world):
        yield []
    else:
        yield [have(home.MATERIAL, home.BLOCKS), have(home.DOORS), have(TABLE), have(FURNACE), have(BEDS, stays=True),
               have("torch", home.TORCHES), Step(home.BUILD, (), (), TICKS_TO_BUILD)]


@method("stock")
def stock(plan):
    """So that it has something to do and something to build with."""
    enough = [] if food_of(plan.job.world) >= STOCK_OF_FOOD else [
        Step(GET_MORE, (MEAT, MEAT_AT_ONCE), (), TICKS_FOR_AN_ANIMAL * MEAT_AT_ONCE)]
    yield [*enough, have(LOGS, STOCK_OF_LOGS, stays=True), have("cobblestone", STOCK_OF_STONE, stays=True)]


def armor(piece):
    @method(piece)
    def piece_of_armor(plan):
        yield [have([f"{material}_{piece}" for material in ("iron", "diamond", "netherite")], stays=True)]


for piece in ARMOR:
    armor(piece)


def tool(kind, materials):
    return have([f"{material}_{kind}" for material in materials], stays=True)


@method(HAVE, gathers=[EARTH])
def dig_earth(plan, name, count):
    if name == EARTH:
        yield [Step(GET_MORE, (name, count), ((name, count),), TICKS_FOR_EARTH * count)]


@method(HAVE, gathers=PICKAXES_FOR)
def dig_it(plan, name, count):
    """What the bot sees of ores, otherwise it goes on looking. Stone is everywhere below."""
    if name in PICKAXES_FOR:
        ticks = TICKS_FOR_STONE if name == "cobblestone" else TICKS_FOR_ORE
        yield [tool("pickaxe", PICKAXES_FOR[name]), Step(GET_MORE, (name, count), ((name, count),), ticks * count)]


@method(HAVE, gathers=SMELTED)
def smelt_it(plan, name, count):
    for source in SMELTED.get(name, ()):
        for fuels, burns in FUELS:
            yield [have(FURNACE, stays=True), have(source, count), have(fuels, math.ceil(count / burns)),
                   Step(SMELT, (name, count), ((name, count),), TICKS_TO_SMELT * count)]


@method("food")
def meat(plan):
    """Nothing is put aside for it: how much the bot needs is in what the food fills, and not in how many."""
    if food_of(plan.job.world) >= ENOUGH_FOOD:
        yield []
    else:
        yield [Step(GET_MORE, (MEAT, MEAT_AT_ONCE), (), TICKS_FOR_AN_ANIMAL * MEAT_AT_ONCE)]


@method("bed")
def any_bed(plan):
    yield [] if home_of(plan.job.world) else [have(BEDS, stays=True)]


@method(HAVE)
def own_bed_again(plan, name, count):
    """The one that it has placed, also when a mob has driven it away from there."""
    world = plan.job.world
    coords = world.bot.placed_bed
    if name in BEDS and coords is not None and world.grid.get_state(*coords.tuple).name == name:
        yield [Step(TAKE_BED, (), ((name, 1),), coords.distance(world.bot.bot_object.position) * TICKS_FOR_A_BLOCK)]


@method(HAVE, gathers=WOOL)
def hunt_sheep(plan, name, count):
    """Of a colour of which it sees enough. When there is none it goes on looking, white ones are the most common."""
    if name not in WOOL:
        return
    if sheep_in_sight(plan.job.world)[name] >= count:
        yield [Step(GET_MORE, (name, count), ((name, count),), TICKS_FOR_AN_ANIMAL * count)]
    if name == "white_wool":
        yield [Step(EXPLORE, (), ((name, count),), TICKS_TO_EXPLORE)]


def sheep_in_sight(world):
    """How many of each wool."""
    return Counter(WOOL[entity.data.get("wool", 0) & COLOUR] for entity in world.entities.entities.values()
                   if entity.name == "sheep" and is_wild(entity) and not entity.data.get("wool", 0) & SHEARED)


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
    """Whatever it is doing. It goes home so early that it is there before the monsters come."""
    if world.dimension.name != "overworld" or not is_alone(world) or world.day_clock.ticks is None:
        return None
    if (mine := home_of(world)) is not None:
        begins = COMES_HOME - mine.ticks_away(world)
        return spend_night if begins <= world.day_clock.ticks % DAY < DARK.stop else None
    if not is_evening(world.day_clock):
        return None
    return spend_night if is_dark(world.day_clock) or can_build_room(world) else None


def can_build_room(world):
    return own_bed(world) is not None and sum(material_of(world).values()) >= BLOCKS_FOR_ROOM


async def spend_night(job):
    """In its bed. When mobs have driven it away from there, in a hut right where it is: on the way back through the
    dark others would only drive it further. It takes the bed with it in the morning, but not from its home."""
    mine = home_of(job.world)
    if mine is not None and (not is_dark(job.world.day_clock) or mine.entrance.distance(
            job.body.position) <= WALK_IN_THE_DARK):
        try:
            await go_home(job, mine)
            return await sleep_until_morning(job, mine.bed)
        except Failed as e:
            log.msg(f"no night at home: {e.detail}")
        if not is_evening(job.world.day_clock):
            return
    if can_build_room(job.world):
        try:
            return await sleep_in_a_room(job)
        except Failed as e:
            log.msg(f"no night in a room: {e.detail}")
            await open_hut(job)
        if not is_dark(job.world.day_clock):
            return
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


async def sleep_in_a_room(job):
    """It builds the room before the monsters come, and places the bed when it is closed."""
    first, foot, _ = await take_shelter(job, ROOM)
    name = own_bed(job.world)
    if name is None:
        raise Failed(Reason.MISSING, "I have lost my bed")
    await place(job, name, foot)
    job.bot.placed_bed = foot
    await sleep_until_morning(job, foot)
    await take_bed(job)
    await open_hut(job)


async def sleep_until_morning(job, foot):
    """In a closed room."""
    while is_evening(job.world.day_clock):
        if is_dark(job.world.day_clock):
            try:
                await sleep_in(job, foot)
                await job.wait(MAX_ANSWER_TICKS)
            except Failed as e:  # monsters near the bed, but they do not get in
                log.msg(e.detail)
                await job.wait(REST)
        await job.look_after_itself()
        await job.tick()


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
    later = {}  # steps that did not work: until which tick it does the others
    while True:
        await job.look_after_itself()
        if job.bot.places.find(job.world, DIED) and not is_dark(job.world.day_clock):
            try:
                await fetch_things(job)
            except Failed as e:
                log.msg(f"I do not get my things: {e.detail}")
        plan = await planning.make(job, PLANNED, later, together=len(BASICS))
        if not plan.steps:
            await job.wait(REST)
            continue
        step = plan.first()
        log.msg(f"next: {step}, the first of {len(plan.steps)} steps")
        try:
            await look_for(job, step)
        except Failed as e:
            log.msg(f"{step}: {e.detail}")
            later[step.key] = job.world.game_ticks + LATER
        await job.tick()


async def look_for(job, step):
    """Here, or some way from here, where there are trees or room for a table."""
    for search in range(SEARCHES + 1):
        try:
            return await do_step(step, job)
        except Failed as e:
            is_place = step.skill not in (EXPLORE, TAKE_BED) and e.reason in (Reason.NOT_FOUND, Reason.NO_PATH)
            if search == SEARCHES or not is_place:
                raise
            log.msg(e.detail)
        await explore(job)

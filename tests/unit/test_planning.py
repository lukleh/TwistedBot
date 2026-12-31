"""Plans with the recipes of the game. The steps are done as the crafting code would do them, without a server."""

import dataclasses
import random
from collections import Counter

import pytest
from builder import fill
from fakes import stack
from test_danger import field  # noqa: F401, a fixture
from test_hunting import animal

from twistedbot import crafting, gamedata, jobs, living, planning
from twistedbot.components import ItemStack
from twistedbot.hunting import COLOURS
from twistedbot.jobs import Failed, Reason
from twistedbot.utils import Vector

SWORDS, AXES = ([name for name in gamedata.ITEM_IDS if name.endswith(kind)] for kind in ("_sword", "_axe"))
WOOD = ["hut", "tools"]
DONE = {"oak_planks": 10, "wooden_sword": 1, "wooden_axe": 1}


def give(world, items):
    """The bot has only these then."""
    for slot in range(9, 45):
        world.inventory.set_slot(0, slot, None)
    slot = 9
    for name, count in items.items():
        most = crafting.stack_size(name)
        while count > 0:
            world.inventory.set_slot(0, slot, stack(name, min(count, most)))
            count, slot = count - most, slot + 1


def craft(world, name, count, size=crafting.SMALL):
    """With the code that chooses what the bot puts to which place."""
    items, made = living.counts_of(world), 0
    while made < count:
        stacks = {item: crafting.stack_size(item) for item in items}
        best = crafting.plan(crafting.recipes_for(name, size), count - made, items, stacks, room=640)
        if best is None:
            raise Failed(Reason.MISSING, f"I cannot craft {name}")
        each, times, chosen = best
        items -= Counter({item: times * list(chosen.values()).count(item) for item in chosen.values()})
        items[name] += each * times
        made += each * times
    give(world, items)


@pytest.fixture
def steps(field, monkeypatch):  # noqa: F811
    """Those that the bot has done, on a world where there is birch only."""
    done = []

    def replace(name, function):
        async def run(job, *args):
            done.append((name, *args))
            function(*args)
        monkeypatch.setitem(jobs.SKILLS, name, dataclasses.replace(jobs.SKILLS[name], run=run))

    def craft_at_table(name, count):
        assert living.counts_of(field)["crafting_table"]
        craft(field, name, count, crafting.LARGE)
    kinds = {"logs": "birch_log", living.MEAT: "beef"}
    replace(living.GET_MORE,
            lambda what, more: give(field, living.counts_of(field) + Counter({kinds.get(what, what): more})))
    replace(living.EXPLORE, lambda: [animal(field, "sheep", 5.5 + i, eid=40 + i) for i in range(3)])
    replace(planning.CRAFT, lambda name, count: craft(field, name, count))
    replace(planning.CRAFT_AT_TABLE, craft_at_table)
    return done


class Runner:
    """A job without a clock, that counts how often the search lets others run."""

    def __init__(self, world):
        self.world, self.bot, self.trials = world, world.bot, 0

    async def pause(self):
        self.trials += 1


def run(coroutine):
    try:
        coroutine.send(None)
    except StopIteration as e:
        return e.value
    raise AssertionError("it waits for something")


def make(world, goals=WOOD, later=None):
    return run(planning.make(Runner(world), goals, later or {}))


def texts(plan):
    return [" ".join(map(str, (step.skill, *step.args))) for step in plan.steps]


def live(world, goals=WOOD):
    """Until there is nothing to do any more."""
    for _ in range(40):
        plan = make(world, goals)
        if not plan.steps:
            return
        run(living.do_step(plan.first(), Runner(world)))
    raise AssertionError("it never ends")


def has_all(world):
    counts = living.counts_of(world)
    return (sum(counts[name] for name in living.LOGS.values()) >= living.FOR_HUT
            and any(counts[name] for name in SWORDS) and any(counts[name] for name in AXES))


def first(world, **kwargs):
    step = make(world, **kwargs).first()
    return step.skill, *step.args


def test_new_world(field, steps):  # noqa: F811
    """10 planks for the hut, and 11 for a table, 4 sticks, a sword and an axe: 6 logs."""
    assert first(field) == (living.GET_MORE, "logs", 6)
    live(field)
    assert has_all(field) and [step[0] for step in steps].count(living.GET_MORE) == 1


def test_uses_the_wood_that_it_has(field):  # noqa: F811
    """The plan has begun with oak, but it got birch."""
    give(field, {"birch_log": 6})
    texts_of_plan = texts(make(field))
    assert texts_of_plan and not any("oak" in text or "logs" in text for text in texts_of_plan)


@pytest.mark.parametrize("items,expected", [
    (DONE, None), ({**DONE, "oak_planks": 9}, ("get more", "logs", 1)),
    ({**DONE, "oak_planks": 6, "oak_log": 1}, ("craft", "oak_planks", 4)),
    ({"stone_sword": 1, "oak_planks": 10, "stick": 2, "crafting_table": 1}, ("get more", "logs", 1)),
    ({"stone_sword": 1, "oak_planks": 13, "stick": 2, "crafting_table": 1},
     ("craft at my table", "wooden_axe", 1)),
])
def test_only_what_is_missing(field, items, expected):  # noqa: F811
    give(field, items)
    assert (first(field) if expected else make(field).steps) == (expected or [])


def test_tools_do_not_use_the_planks_of_the_hut(field, steps):  # noqa: F811
    give(field, {"oak_planks": 10, "crafting_table": 1, "stick": 4})
    live(field)
    assert has_all(field) and steps[0] == (living.GET_MORE, "logs", 2)


def test_damaged_tool_is_a_tool_but_no_material(field):  # noqa: F811
    give(field, {"oak_planks": 10, "wooden_sword": 1})
    field.inventory.set_slot(0, 30, ItemStack(gamedata.ITEM_IDS["iron_axe"], 1, {"damage": 7}))
    assert make(field).steps == []
    plan = planning.Plan(Runner(field), {})
    assert plan.free["iron_axe"] == 0
    assert run(planning.supply(plan, planning.have("iron_axe"), frozenset(), 999)) is None


def test_does_not_go_in_circles_with_dyes(field, monkeypatch):  # noqa: F811
    """Each wool can be dyed from each other one. Here the bot could get both, but knows no way for it now."""
    monkeypatch.setattr(planning, "METHODS", {**planning.METHODS, "bed": [
        lambda plan: [[planning.have("white_bed", stays=True)]]]})
    monkeypatch.setattr(planning, "GATHERED", planning.GATHERED | {"white_wool", "red_dye", "white_dye", "blue_dye"})
    planning.obtainable.cache_clear()
    try:
        assert {"red_wool", "white_bed"} <= planning.obtainable()
        give(field, DONE)
        runner = Runner(field)
        nowhere = {(living.EXPLORE,): field.game_ticks + 9}
        assert run(planning.make(runner, ["bed"], nowhere)).steps == []
        assert runner.trials <= planning.MAX_TRIALS * len(planning.DEPTHS)
        give(field, {**DONE, "crafting_table": 1, "white_dye": 3, "red_wool": 2, "blue_wool": 1})
        assert texts(make(field, goals=["bed"])) == ["craft white_wool 3", "craft at my table white_bed 1"]
    finally:
        planning.obtainable.cache_clear()


def test_every_bed_needs_a_table():
    """Also when the recipe with a dye is found first, for which the inventory is enough."""
    for colour in COLOURS:
        assert any(needs_table and any(f"{colour}_wool" in names for names, _ in parts)
                   for _, parts, needs_table in planning.parts_of(f"{colour}_bed")), colour


def test_leaves_out_what_did_not_work(field):  # noqa: F811
    """The other goal is still planned."""
    give(field, {"oak_log": 9, "crafting_table": 1})
    key = planning.Step(planning.CRAFT, ("stick",)).key
    plan = make(field, later={key: field.game_ticks + 10})
    assert texts(plan) == ["craft oak_planks 10"]
    assert "craft stick 1" in texts(make(field, later={key: field.game_ticks}))


def test_goal_without_a_way(field, monkeypatch, caplog):  # noqa: F811
    monkeypatch.setattr(planning, "METHODS", dict(planning.METHODS))
    planning.METHODS["a star"] = [lambda plan: [[planning.have("nether_star", stays=True)]]]
    planning.METHODS["broken"] = [lambda plan: 1 / 0]
    plan = make(field, goals=["a star", "broken", "unknown", "hut"])
    assert texts(plan)[0].startswith("get more logs") and len(plan.steps) == 2
    assert "ZeroDivisionError" in caplog.text and "no way to a star now" in caplog.text


@pytest.mark.parametrize("seed", range(60))
def test_gets_there_from_anything(field, steps, seed):  # noqa: F811
    """What it plans can always be crafted, and it takes no longer to plan with more things."""
    rand = random.Random(seed)
    names = [*rand.sample(sorted(planning.obtainable()), 6), *rand.sample(sorted(gamedata.ITEM_IDS), 4),
             "stick", "birch_planks", "oak_log", "red_dye", "white_dye"]
    give(field, {name: rand.randint(1, 5) for name in rand.sample(names, 9)})
    runner = Runner(field)
    run(planning.make(runner, WOOD, {}))
    assert runner.trials < 1000
    runner = Runner(field)
    run(planning.make(runner, living.BASICS, {}))
    assert runner.trials < 2500
    live(field, living.BASICS)
    assert has_all(field) and living.own_bed(field) and living.food_of(field) >= living.ENOUGH_FOOD


@pytest.mark.parametrize("held,colours,expected", [
    ({}, [0, 14, 14, 14], "get more red_wool 3"), ({}, [0, 14, 14], "explore"), ({}, [], "explore"),
    ({"white_wool": 1}, [0, 0], "get more white_wool 2"), ({"red_wool": 3}, [], "craft at my table red_bed 1"),
    ({"red_wool": 2, "white_wool": 1}, [14, 0, 0], "get more red_wool 1"),
    ({"red_wool": 1}, [0, 14], "explore"), ({"blue_bed": 1}, [0, 0, 0], None),
    ({}, [16, 16, 16], "explore")])  # sheared
def test_colour_of_the_bed(field, held, colours, expected):  # noqa: F811
    give(field, {"oak_planks": 13, "crafting_table": 1, **held})
    for i, colour in enumerate(colours):
        animal(field, "sheep", 5.5 + i, eid=40 + i, wool=colour)
    assert [*texts(make(field, ["hut", "bed"])), None][0] == expected


def test_bed_does_not_use_the_planks_of_the_hut(field):  # noqa: F811
    give(field, {"oak_planks": 10, "crafting_table": 1, "white_wool": 3})
    assert texts(make(field, ["hut", "bed"]))[0] == "get more logs 1"


@pytest.mark.parametrize("is_there", [True, False])
def test_goes_back_for_its_bed(field, is_there):  # noqa: F811
    give(field, {"oak_planks": 13, "crafting_table": 1})
    field.bot.placed_bed = Vector(9, 1, 0)
    if is_there:
        fill(field.grid, (9, 1, 0), (9, 1, 0), "red_bed", part="foot", facing="east", occupied="false")
    assert texts(make(field, ["bed"]))[0] == ("take my bed" if is_there else "explore")


@pytest.mark.parametrize("beef,expected", [(8, None), (7, "get more meat 3")])
def test_food(field, beef, expected):  # noqa: F811
    give(field, {"beef": beef})
    assert [*texts(make(field, ["food"])), None][0] == expected


def test_whole_life_is_planned_soon(field):  # noqa: F811
    """From nothing, with all goals. The first tools come before the rest."""
    runner = Runner(field)
    plan = run(planning.make(runner, living.BASICS, {}))
    assert texts(plan)[0].startswith("get more logs") and texts(plan)[-1].startswith("craft at my table white_bed")
    assert runner.trials < 2500


def test_from_a_wooden_pickaxe_to_armor(field):  # noqa: F811
    """What the game needs for each: stone does not come without a pickaxe, nor iron without one of stone."""
    give(field, {**DONE, "beef": 10, "white_bed": 1, "crafting_table": 1})
    steps = texts(make(field, living.PLANNED))
    order = ["craft at my table wooden_pickaxe 1", "get more cobblestone 3", "craft at my table stone_pickaxe 1",
             "craft at my table stone_axe 1", "craft torch 16", "craft at my table furnace 1", "get more raw_iron 3",
             "smelt at my furnace iron_ingot 3", "craft at my table iron_pickaxe 1",
             "craft at my table iron_chestplate 1", "craft at my table iron_boots 1"]
    places = [steps.index(step) for step in order]
    assert places == sorted(places)


def next_steps(world, later=None):
    return texts(run(planning.make(Runner(world), living.PLANNED, later or {}, together=len(living.BASICS))))


def test_a_sword_before_a_stock(field):  # noqa: F811
    """The wood for the first tools, not that for all it will ever need. Each goal waits for those before it."""
    assert next_steps(field)[0] == texts(make(field, living.BASICS))[0]
    give(field, {**DONE, "beef": 10, "white_bed": 1, "crafting_table": 1})
    assert next_steps(field) == ["get more logs 5", "craft oak_planks 20"]  # quicker than 20 of earth
    give(field, {**DONE, "beef": 10, "white_bed": 1, "crafting_table": 1, "dirt": 20})
    steps = next_steps(field)
    assert "craft at my table stone_pickaxe 1" in steps and not any("torch" in step or "iron" in step for step in steps)


def test_makes_armor_as_soon_as_there_is_iron_for_a_piece(field):  # noqa: F811
    """A chestplate needs 8 ingots, all four pieces 24. Without one some pillagers have nearly killed the bot, while it
    was looking for the rest of the iron."""
    after_tools = living.PLANNED[living.PLANNED.index("iron tools") + 1:]

    def next_ones():
        return texts(run(planning.make(Runner(field), after_tools, {}, together=1)))

    give(field, {"iron_ingot": 10, "crafting_table": 1})
    assert next_ones() == ["craft at my table iron_chestplate 1"]
    tools = {"crafting_table": 1, "stone_pickaxe": 1, "furnace": 1, "coal": 9}
    give(field, {"iron_ingot": 2, "iron_chestplate": 1, **tools})
    assert next_ones()[0] == "get more raw_iron 5"  # for the leggings only


def test_goes_on_with_the_next_goal_when_there_is_no_way_to_a_basic_one(field):  # noqa: F811
    give(field, {**DONE, "beef": 10, "dirt": 20})
    later = {step.key: 10 ** 6 for step in make(field, ["bed"]).steps if "wool" in str(step) or "explore" in str(step)}
    assert later
    steps = next_steps(field, later)
    assert steps and not any("bed" in step or "wool" in step for step in steps)


def test_makes_charcoal_when_there_is_no_coal(field):  # noqa: F811
    give(field, {"wooden_pickaxe": 1, "stick": 4, "oak_planks": 4, "crafting_table": 1})
    assert "get more coal 4" in texts(make(field, ["torches"]))
    steps = texts(make(field, ["torches"], {(living.GET_MORE, "coal"): 10 ** 6}))
    assert "get more coal 4" not in steps and "smelt at my furnace charcoal 4" in steps


@pytest.mark.parametrize("held,missing", [("wooden_pickaxe", "stone_pickaxe"), ("golden_pickaxe", "stone_pickaxe")])
def test_iron_needs_a_better_pickaxe(field, held, missing):  # noqa: F811
    """With these the ore breaks and drops nothing."""
    give(field, {held: 1, "crafting_table": 1, "stick": 9, "oak_planks": 9})
    steps = texts(make(field, ["iron tools"]))
    assert steps.index(f"craft at my table {missing} 1") < steps.index("get more raw_iron 3")


@pytest.mark.parametrize("seed", range(20))
def test_all_goals_are_planned_soon_from_anything(field, seed):  # noqa: F811
    rand = random.Random(seed)
    names = [*rand.sample(sorted(planning.obtainable()), 6), *rand.sample(sorted(gamedata.ITEM_IDS), 4), "oak_log"]
    give(field, {name: rand.randint(1, 5) for name in rand.sample(names, 9)})
    runner = Runner(field)
    plan = run(planning.make(runner, living.PLANNED, {}))
    assert plan.steps and runner.trials < 5000

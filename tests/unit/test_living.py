"""The routine for living alone: what it does next. The skills that it uses have their own tests."""

import dataclasses

import pytest
from builder import fill
from fakes import stack
from test_collecting import DiggingServer, play
from test_danger import field  # noqa: F401, a fixture
from test_hunting import animal

from twistedbot import jobs, living, planning
from twistedbot.jobs import Failed, Reason, skill
from twistedbot.utils import Vector

NIGHT, NOON = 14000, 6000


@pytest.fixture
def alone(field, monkeypatch):  # noqa: F811
    """What it does is only written down. Each thing gives what the goal needs."""
    field.dimension.name = "overworld"
    field.day_clock.set(NOON, 0, 0)
    done = []

    def give(name, *items):
        async def reach(job):
            done.append(name)
            if missing.get(name, 0):
                missing[name] -= 1
                raise Failed(Reason.NOT_FOUND, f"no {name}")
            for slot, item in items:
                field.inventory.set_slot(0, slot, item)
        return reach
    missing = {}
    for name, function in (
            ("get_food", give("food", (13, stack("beef", 8)))), ("get_bed", give("bed", (14, stack("red_bed"))))):
        goal = next(goal for goal in living.GOALS if goal.reach.__name__ == name)
        monkeypatch.setitem(living.__dict__, "GOALS", [
            dataclasses.replace(g, reach=function) if g is goal else g for g in living.GOALS])
        monkeypatch.setattr(living, name, function)
    for name, items in (
            (living.GET_MORE, [(10, stack("oak_planks", 21))]),  # as if it had made them of the logs
            (planning.CRAFT, [(15, stack("stick", 4)), (16, stack("crafting_table"))]),
            (planning.CRAFT_AT_TABLE, [(11, stack("wooden_sword")), (12, stack("wooden_axe"))])):
        run = give({living.GET_MORE: "logs", planning.CRAFT: "craft"}.get(name, "tools"), *items)
        monkeypatch.setitem(jobs.SKILLS, name, dataclasses.replace(
            jobs.SKILLS[name], run=lambda job, *args, run=run: run(job)))
    monkeypatch.setattr(living, "explore", give("explore"))
    monkeypatch.setattr(living, "spend_night", give("night"))
    return field, done, missing


def live(world, ticks=300):
    if world.bot.jobs.command is None:
        world.chat.process_command_line("live")
    play(world, DiggingServer(world), ticks)


def test_one_after_another(alone):
    world, done, _ = alone
    live(world)
    assert done == ["logs", "craft", "tools", "food", "bed"] and world.bot.jobs.command is not None


def test_begins_again_when_it_has_lost_something(alone):
    world, done, _ = alone
    live(world)
    done.clear()
    world.inventory.set_slot(0, 13, None)
    live(world)
    assert done == ["food"]


def test_looks_elsewhere(alone):
    world, done, missing = alone
    missing["food"] = 2
    live(world)
    assert done == ["logs", "craft", "tools", "food", "explore", "food", "explore", "food", "bed"]


def test_plans_again_when_it_got_a_part(alone, monkeypatch):
    """Two of the six logs, then no tree is left here. It does not go anywhere with them before it has tried again."""
    world, done, _ = alone
    wanted = []

    async def get(job, what, more):
        wanted.append((what, more))
        done.append("logs")
        world.inventory.set_slot(0, 20 + len(wanted), stack("oak_log", min(2, more)))
        raise Failed(Reason.NOT_FOUND, "no trees")
    monkeypatch.setitem(jobs.SKILLS, living.GET_MORE, dataclasses.replace(jobs.SKILLS[living.GET_MORE], run=get))
    live(world)
    assert wanted[:2] == [("logs", 6), ("logs", 4)] and "explore" not in done


@pytest.mark.parametrize("eats", [False, True])
def test_step_that_never_works(alone, monkeypatch, eats):
    """It does the rest meanwhile. That it has eaten something does not mean that the step was of use."""
    world, done, _ = alone
    world.inventory.set_slot(0, 30, stack("beef", 60))
    tries = []

    async def craft(job, item_name, count):
        tries.append(job.world.game_ticks)
        if eats:
            world.inventory.set_slot(0, 30, stack("beef", 60 - len(tries)))
        raise Failed(Reason.REFUSED, "the server does not let me")
    monkeypatch.setitem(jobs.SKILLS, planning.CRAFT, dataclasses.replace(jobs.SKILLS[planning.CRAFT], run=craft))
    live(world, living.LATER * 2)
    assert "bed" in done and 1 <= len(tries) <= 6


def test_does_the_rest_when_something_is_nowhere(alone):
    """And tries that again after some time."""
    world, done, missing = alone
    missing["food"] = 4
    live(world)
    assert done[-2:] == ["food", "bed"] and done.count("explore") == 3
    live(world, 400)
    assert done[-1] == "food"


def test_the_night_goes_before_everything(alone):
    world, done, _ = alone
    world.day_clock.set(NIGHT, 0, 0)
    live(world, 5)
    assert done[0] == "night"


def test_other_orders_do_not_end_at_night(alone):
    world, done, _ = alone
    world.day_clock.set(NIGHT, 0, 0)
    world.bot.jobs.order("nothing")
    play(world, DiggingServer(world), 50)
    assert "night" not in done


def sheep(world, colours):
    for i, colour in enumerate(colours):
        animal(world, "sheep", 5.5 + i, eid=40 + i, wool=colour)


@pytest.mark.parametrize("held,colours,colour", [
    ({}, [0, 14, 14, 14], "red"), ({}, [0, 14, 14], None), ({"white_wool": 1}, [0, 0], "white"),
    ({"red_wool": 3}, [], "red"), ({"red_wool": 2, "white_wool": 1}, [14, 0, 0], "red"),
    ({}, [16, 16, 16], None)])  # sheared
def test_colour_of_the_bed(field, held, colours, colour):  # noqa: F811
    for slot, (name, count) in enumerate(held.items(), 20):
        field.inventory.set_slot(0, slot, stack(name, count))
    sheep(field, colours)
    assert living.wool_to_get(field) == colour


def test_rotten_flesh_is_no_food(field):  # noqa: F811
    field.inventory.set_slot(0, 20, stack("rotten_flesh", 20))
    assert living.food_of(field) == 0
    field.inventory.set_slot(0, 21, stack("beef", 2))
    assert living.food_of(field) == 6


@skill("get a bed for the test", title=lambda world: "get a bed")
async def get_bed(job):
    await living.get_bed(job)


def test_takes_its_bed_with_it(field):  # noqa: F811
    """Also when a mob has driven it away from there. Without that it would look for sheep again."""
    fill(field.grid, (9, 1, 0), (9, 1, 0), "red_bed", part="foot", facing="east", occupied="false")
    field.bot.placed_bed = Vector(9, 1, 0)
    field.bot.jobs.order("get a bed for the test")
    play(field, DiggingServer(field), 400)
    assert field.grid.get_state(9, 1, 0).is_air and field.bot.placed_bed is None


def test_forgets_a_bed_that_is_gone(field):  # noqa: F811
    field.bot.placed_bed = Vector(900, 1, 0)
    field.bot.jobs.order("get a bed for the test")
    play(field, DiggingServer(field), 100)
    assert field.bot.placed_bed is None and "too few sheep" in field.bot.jobs.history[-1].detail


def test_goes_on_after_any_number_of_deaths(world):
    world.bot.jobs.order(jobs.LIVE_ALONE)
    for _ in range(jobs.MAX_DEATHS + 2):
        world.bot.jobs.on_death()
        world.bot.jobs.on_alive()
    assert jobs.is_alone(world)
    world.bot.jobs.order("explore")
    for _ in range(jobs.MAX_DEATHS):
        world.bot.jobs.on_death()
        world.bot.jobs.on_alive()
    assert world.bot.jobs.command is None


@skill("spend a night for the test", title=lambda world: "spend a night")
async def a_night(job):
    await living.spend_night(job)


@pytest.mark.parametrize("wakes,expected", [
    ([], ["sleep", "bed"]),  # the night is over then
    ([3], ["sleep", "sleep", "bed"]),
    ([9], ["sleep", "hut", "bed"]),  # driven away: not back through the dark
    ([3, 20], ["sleep", "sleep", "hut", "bed"]),
    ([3] * 9, ["sleep"] * 3 + ["hut", "bed"]),
])
def test_night_when_mobs_wake_it(field, monkeypatch, wakes, expected):  # noqa: F811
    """Each entry is how far from its bed the bot is when it has got rid of them."""
    done, wakes = [], list(wakes)
    field.dimension.name = "overworld"
    field.day_clock.set(NIGHT, 0, 0)
    field.inventory.set_slot(0, 10, stack("red_bed"))

    async def sleep(job):
        done.append("sleep")
        field.inventory.set_slot(0, 10, None)
        field.bot.placed_bed = Vector(0, 1, 0)
        if wakes:
            field.bot.bot_object.set_xyz(wakes.pop(0) + 0.5, 1, 0.5)
        else:
            field.day_clock.set(NOON, 0, 0)

    async def stay(job):
        done.append("hut")
        field.day_clock.set(NOON, 0, 0)

    async def take_bed(job):
        done.append("bed")
        assert not living.is_dark(field.day_clock)
    monkeypatch.setattr(living, "sleep", sleep)
    monkeypatch.setattr(living, "stay", stay)
    monkeypatch.setattr(living, "take_bed", take_bed)
    field.bot.jobs.order("spend a night for the test")
    play(field, DiggingServer(field), 200)
    assert done == expected and field.bot.jobs.history[-1].reason is None


def test_goes_to_the_hut_when_it_may_not_sleep(field, monkeypatch):  # noqa: F811
    """There are monsters near the bed."""
    done = []
    field.dimension.name = "overworld"
    field.day_clock.set(NIGHT, 0, 0)
    field.inventory.set_slot(0, 10, stack("red_bed"))

    async def sleep(job):
        raise Failed(Reason.REFUSED, "there are monsters near the bed")

    async def stay(job):
        done.append("hut")
    monkeypatch.setattr(living, "sleep", sleep)
    monkeypatch.setattr(living, "stay", stay)
    field.bot.jobs.order("spend a night for the test")
    play(field, DiggingServer(field), 100)
    assert done == ["hut"]


@pytest.mark.parametrize("ends", ["stops", "fails", "is done"])
def test_takes_its_table_with_it(field, monkeypatch, ends):  # noqa: F811
    """But not when the job is stopped: nobody would wait for that."""
    field.inventory.set_slot(0, 10, stack("crafting_table"))
    taken = []

    async def take(job, coords, names):
        await job.tick()
        taken.append(names)

    async def make(coords):
        if ends == "fails":
            raise Failed(Reason.MISSING, "no planks")
        if ends == "stops":
            await field.bot.jobs.job.wait(1000)

    async def stand(job, name, coords):
        pass
    monkeypatch.setattr(living, "take", take)
    monkeypatch.setattr(living, "place", stand)
    monkeypatch.setattr(jobs, "SKILLS", dict(jobs.SKILLS))
    skill("at table", title=lambda world: "at my table")(lambda job: living.at_table(job, make))
    field.bot.jobs.order("at table")
    play(field, DiggingServer(field), 5)
    field.bot.jobs.close("the program ends")
    assert taken == ([] if ends == "stops" else [{"crafting_table"}])
    assert field.bot.jobs.history[-1].reason is {
        "stops": Reason.CANCELLED, "fails": Reason.MISSING, "is done": None}[ends]

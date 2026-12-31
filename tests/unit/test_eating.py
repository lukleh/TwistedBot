"""What to eat, and when. The times and answers are those of the official server."""

from types import SimpleNamespace

import pytest
from fakes import stack

from twistedbot import eating, jobs
from twistedbot.jobs import NEEDS, PATIENCE, Failed, Reason


def choice(food, *names, health=20):
    chosen = eating.choose_food(SimpleNamespace(food=food, health=health), [stack(name) for name in names])
    return chosen and chosen.name


@pytest.mark.parametrize("food,health,foods,eats", [
    (None, 20, ["bread"], None),  # the server has not said it yet
    (18, 1, ["bread"], None),  # it heals
    (17, 20, ["bread"], None),  # it would waste two
    (17, 19.5, ["bread"], "bread"),  # but it is hurt and does not heal
    (17, 20, ["bread", "cookie"], "cookie"),
    (15, 20, ["bread", "cookie"], "bread"),
    (15, 20, ["cookie", "bread"], "bread"),
    (12, 20, ["cooked_beef", "pumpkin_pie"], "cooked_beef"),  # as much, but for longer
    (17, 10, ["cooked_beef", "bread"], "bread"),  # wastes less
    (6, 20, ["rotten_flesh"], "rotten_flesh"),
    (6, 20, ["rotten_flesh", "cookie"], "cookie"),
    (7, 1, ["rotten_flesh", "chicken"], None),
    (0, 1, ["spider_eye", "poisonous_potato", "pufferfish", "suspicious_stew", "chorus_fruit", "golden_apple",
            "enchanted_golden_apple", "honey_bottle", "salmon_bucket", "oak_log"], None),
    (0, 1, [], None),
])
def test_what_it_eats(food, health, foods, eats):
    assert choice(food, *foods, health=health) == eats


def hungry(world, *slots, food=10):
    world.bot.status.game_mode, world.bot.status.food, world.bot.status.health = "survival", food, 20
    for slot, item in enumerate(slots, 36):
        world.inventory.set_slot(0, slot, item)


def bites(world):
    return [body for name, body in world.protocol.sent if name == "use_item"]


def run(world, ticks):
    for _ in range(ticks):
        world.bot.jobs.step()
        world.game_ticks += 1


def test_eats_while_it_has_nothing_to_do(world):
    hungry(world, stack("oak_log"), stack("bread", 2))
    run(world, 32)
    assert len(bites(world)) == 1 and world.inventory.held_item.name == "bread"
    world.bot.status.food = 15
    world.inventory.set_slot(0, 37, stack("bread"))
    run(world, 32)
    assert len(bites(world)) == 2
    world.bot.status.food = 20
    world.inventory.set_slot(0, 37, None)
    run(world, 300)
    assert len(bites(world)) == 2


@pytest.mark.parametrize("game_mode,is_eating", [("survival", True), ("adventure", True), ("creative", False)])
def test_eats_only_when_it_can_starve(world, game_mode, is_eating):
    hungry(world, stack("bread"))
    world.bot.status.game_mode = game_mode
    run(world, 5)
    assert bool(bites(world)) == is_eating


def test_server_that_does_not_let_it_eat(world):
    """The bot does not try it all the time, and goes on with what it does."""
    hungry(world, stack("bread"))
    job = jobs.Job(world, world.bot.jobs.make_order("nothing", {}, is_command=False))
    job.running.close()  # the test runs something else
    ends = []

    async def look():
        for _ in range(3):
            await job.look_after_itself()
            ends.append(world.game_ticks)
    looking = look()
    with pytest.raises(StopIteration):
        for _ in range(1000):
            looking.send(None)
            world.game_ticks += 1
    assert len(bites(world)) == 1 and ends == [32 + 40] * 3
    world.game_ticks += PATIENCE
    run(world, 5)
    assert len(bites(world)) == 2


def test_need_of_a_plugin(world, monkeypatch):
    done = []

    async def warm_up(job):
        done.append(job.world.game_ticks)
        await job.wait(3)
        if len(done) == 2:
            raise Failed(Reason.NOT_FOUND, "no fire here")
    monkeypatch.setattr(jobs, "NEEDS", [*NEEDS, lambda world: warm_up])
    run(world, 30)
    assert done == [0, 4]


def test_eats_in_the_middle_of_another_need(world, monkeypatch):
    """A whole night in a hut is one need. The bot sat there hurt with meat in its pockets, and was as weak in the
    morning. What could make it walk away from there has to wait."""
    began = []

    async def night(job):
        began.append("night")
        for _ in range(100):
            await job.look_after_itself()
            await job.tick()

    async def go_away(job):
        began.append("away")
    monkeypatch.setattr(jobs, "NEEDS", [lambda world: night, lambda world: go_away, *NEEDS])
    hungry(world, stack("porkchop", 3))
    run(world, 60)
    assert began == ["night"] and len(bites(world)) == 1


def test_food_that_is_no_food(world):
    hungry(world, stack("oak_log"))
    world.bot.jobs.order("eat", item_name="oak_log")
    run(world, 5)
    assert world.bot.jobs.history[-1].detail == "cannot eat oak_log" and not bites(world)


def test_eats_while_it_shows_the_cursor(world):
    hungry(world, stack("bread"))
    world.commander.eid = 5
    world.bot.jobs.order("show cursor")
    run(world, 5)
    assert len(bites(world)) == 1

"""Which job runs, how it waits and ends, and the skills that do not walk far."""

import asyncio
import io
import json
import signal
from contextlib import contextmanager

import pytest
from builder import fill, make_grid
from fakes import said, sign, stack, swaps, tags, tree

from twistedbot import jobs, skills
from twistedbot.jobs import ARRIVAL_TICKS, SKILLS, Failed, Reason, skill
from twistedbot.utils import Vector


@pytest.fixture
def skill_named(monkeypatch):
    """Skills made only for one test."""
    monkeypatch.setattr(jobs, "SKILLS", dict(SKILLS))
    return lambda name, **kwargs: skill(name, title=lambda world, **args: name, **kwargs)


@contextmanager
def deadline(seconds):
    """Ends what would never end."""
    def give_up(*_):
        raise TimeoutError
    previous = signal.signal(signal.SIGALRM, give_up)
    signal.alarm(seconds)
    try:
        yield
    finally:
        signal.alarm(0)
        signal.signal(signal.SIGALRM, previous)


def step(world, ticks=1):
    for _ in range(ticks):
        world.bot.jobs.step()
        world.game_ticks += 1


def outcomes(world):
    return [(o.skill, o.reason) for o in world.bot.jobs.history if o.skill not in ("nothing", "look at player")]


# ---- one job at a time

def test_waits_only_for_ticks(world, skill_named):
    trace = []

    @skill_named("count")
    async def count(job, upto):
        for i in range(upto):
            trace.append(i)
            await job.tick()
        await job.wait(2)
        trace.append("end")
    world.bot.jobs.order("count", upto=3)
    step(world, 3)
    assert trace == [0, 1, 2]
    step(world, 2)
    assert trace[-1] == 2
    step(world)
    assert trace[-1] == "end" and outcomes(world) == [("count", None)]
    assert world.bot.jobs.history[-1].ticks == 5
    assert "count finished" in said(world)


def test_until(world, skill_named):
    found, results = [], []

    @skill_named("look")
    async def look(job, limit):
        results.append(await job.until(lambda: found and found[0], limit, Reason.REFUSED, "nobody has answered"))
    world.bot.jobs.order("look", limit=5)
    step(world, 5)
    assert not results
    found.append("yes")
    step(world)  # the last chance
    assert results == ["yes"]
    found.clear()
    world.bot.jobs.order("look", limit=5)
    step(world, 5)
    assert len(outcomes(world)) == 1
    step(world)
    assert outcomes(world)[-1] == ("look", Reason.REFUSED)
    assert "nobody has answered" in said(world)


def test_replaced_job_has_really_ended(world, skill_named):
    """Not even a skill that catches every exception can go on."""
    trace = []

    @skill_named("stubborn")
    async def stubborn(job, name):
        while True:
            try:
                trace.append(name)
                await job.tick()
            except Exception:
                trace.append("caught")
            finally:
                trace.append(f"end of {name}")
    world.bot.jobs.order("stubborn", name="a")
    step(world)
    world.bot.jobs.order("stubborn", name="b")
    assert trace == ["a"]  # not in the middle of a tick
    step(world)
    assert trace == ["a", "end of a", "b"]
    world.bot.jobs.stop()
    step(world, 3)
    assert trace == ["a", "end of a", "b", "end of b"]
    assert outcomes(world) == [("stubborn", Reason.CANCELLED)] * 2


@pytest.mark.parametrize("error,seen", [(ValueError, ValueError), (asyncio.CancelledError, RuntimeError)])
@pytest.mark.parametrize("when", ["running", "cancelled"])
def test_error_of_a_skill_is_not_hidden(world, skill_named, when, error, seen):
    """The clock of the game would end silently with CancelledError."""
    @skill_named("broken")
    async def broken(job):
        try:
            await job.tick()
        finally:
            raise error("mine")
    world.bot.jobs.order("broken")
    step(world)
    if when == "cancelled":
        world.chat.process_command_line("stop")
    with pytest.raises(seen, match="mine"):
        step(world)


def test_waiting_for_something_else_is_an_error(world, skill_named):
    @skill_named("sleepy")
    async def sleepy(job):
        await asyncio.sleep(0)
    world.bot.jobs.order("sleepy")
    with pytest.raises(TypeError, match="sleepy waits for None"):
        step(world)


def test_wrong_orders(world):
    """They are errors of the one who asks, the bot goes on."""
    with pytest.raises(KeyError):
        world.bot.jobs.order("fly")
    with pytest.raises(TypeError):
        world.bot.jobs.order("go to sign", sign="home")
    step(world)
    assert world.bot.jobs.job.title == "look at player Boss"


def test_order_without_an_argument(world, skill_named):
    @skill_named("wave")
    async def wave(job, name):
        pass
    with pytest.raises(TypeError):
        world.bot.jobs.order("wave")


def test_two_skills_with_one_name():
    with pytest.raises(ValueError):
        skill("follow", title=None)(None)


def test_nothing_happens_before_the_body_is_ready(world, skill_named):
    """Neither without the blocks around, nor when the bot is dead."""
    trace = []

    @skill_named("move")
    async def move(job):
        while True:
            trace.append(job.bot.is_ready)
            job.body.is_jumping = True
            job.bot.is_holding_position = False
            await job.tick()
    world.bot.jobs.order("move")
    world.bot.tick()
    assert trace == []
    world.dimension.grid = make_grid()
    world.bot.new_location(Vector(0.5, 1, 0.5), Vector(0, 0, 0), 0, 0)
    world.bot.jobs.sleep_until = 0
    world.bot.bot_object.on_ground = True
    world.bot.tick()
    assert trace == [True] and world.bot.bot_object.y > 1  # the keys count in the same tick
    assert not world.bot.is_holding_position
    world.bot.i_am_dead = True
    world.bot.tick()
    assert trace == [True]
    world.bot.i_am_dead = False
    world.bot.jobs.stop()
    world.bot.tick()
    assert trace == [True] and world.bot.is_holding_position


# ---- what the bot does on its own

def test_looks_at_the_commander_when_they_are_here(world):
    commander = world.commander.entity
    names = []
    for here in (True, True, False, True):
        world.entities.remove([commander.eid])
        if here:
            world.entities.add(commander)
        step(world, 2)
        names.append(world.bot.jobs.job.title)
    assert names == ["look at player Boss", "look at player Boss", "doing nothing", "look at player Boss"]


# What starts each command that takes some time, and what it is called then.
LONG_COMMANDS = {
    "go home": "go to home", "rotate tour": 'rotate signs in group "tour"',
    "circulate tour": 'circulate signs in group "tour"', "follow": "following Boss",
    "look at me": "look at player Boss", "show cursor": "show player Boss cursor",
    "bring 10 logs": "bring 10 logs", "live": "live on my own",
    "drop inventory": "drop inventory", "debug inventoryselect bread": "hold item bread",
}
SHORT_COMMANDS = {"remember", "help", "stop"}


@pytest.fixture
def ready_world(world):
    """In which every command has something to do."""
    world.dimension.grid = world.sign_waypoints.grid = make_grid()
    world.bot.bot_object.set_xyz(-5.5, 1, 0.5)
    for x, lines in enumerate([("home",), ("1", "tour"), ("2", "tour")], start=1):
        fill(world.grid, (x, 1, 0), (x, 1, 0), "oak_sign")
        world.sign_waypoints.update_sign(Vector(x, 1, 0), ["waypoint", *lines, "", ""][:4])
    world.inventory.set_slot(0, 20, stack("bread"))
    world.protocol.tags = tags()
    tree(world.grid, -9, 9)
    return world


def test_every_command_is_known_here(world):
    """A new command has to be added above, and in LONG_COMMANDS or SHORT_COMMANDS of the tests with a server."""
    assert {c.split()[0] for c in LONG_COMMANDS} | SHORT_COMMANDS == {
        verb for verb, plugin in world.eventregister.chat_commands.items() if ".core." in type(plugin).__module__}


@pytest.mark.parametrize("command,name", LONG_COMMANDS.items())
@pytest.mark.parametrize("commander_is_late", [False, True])
@pytest.mark.parametrize("restarts", [1, 2])
def test_every_command_goes_on_after_a_restart(ready_world, command, name, commander_is_late, restarts):
    world = ready_world
    commander = world.commander.entity
    world.chat.process_command_line(command)
    step(world)
    assert world.bot.jobs.job.title == name and world.bot.jobs.job.order.is_command
    for _ in range(restarts):
        world.bot.jobs.restart()
        if commander_is_late:
            world.entities.remove([commander.eid])
        before = world.bot.jobs.job
        step(world, ARRIVAL_TICKS)
        assert world.bot.jobs.job is None and before is not None
        step(world)
        assert world.bot.jobs.job is not None
    if world.commander.entity is None:
        world.entities.add(commander)
    step(world)
    assert world.bot.jobs.job.title == name and world.bot.jobs.job.order.is_command


@pytest.fixture
def waiting(world):
    """The bot has followed the commander, came back after a lost connection and does not see them."""
    commander = world.commander.entity
    world.bot.jobs.order("follow")
    step(world)
    world.bot.jobs.restart()
    world.entities.remove([commander.eid])
    step(world, ARRIVAL_TICKS + 1)
    assert world.bot.jobs.job.title == "doing nothing"
    return commander


def test_new_command_replaces_the_waiting_one(world, waiting):
    world.bot.jobs.order("drop inventory")
    step(world)
    assert world.bot.jobs.job.title == "drop inventory"
    step(world, 10)
    world.entities.add(waiting)
    step(world, 2)
    assert world.bot.jobs.job.title == "look at player Boss"


def test_stop_cancels_the_waiting_command(world, waiting):
    world.bot.jobs.stop()
    world.entities.add(waiting)
    step(world, 2)
    assert not world.bot.jobs.job.order.is_command


def test_follow_without_the_commander(world, waiting):
    world.bot.jobs.order("follow")
    step(world, 2)
    assert world.bot.jobs.command is None and outcomes(world)[-1] == ("follow", Reason.NOT_FOUND)


def health(world, points):
    world.updates.packet("set_health", {"health": points, "food": 20, "saturation": 5.0})


async def die(world):
    health(world, 0)
    health(world, 0)  # the server says it more than once


@pytest.mark.parametrize("ticks_between,gives_up", [(100, True), (jobs.DEATHS_TICKS, False)])
def test_does_not_die_again_and_again(world, ticks_between, gives_up):
    world.bot.jobs.order("follow")
    for _ in range(3):
        step(world, ARRIVAL_TICKS + 2)
        assert world.bot.jobs.job.title == "following Boss"
        asyncio.run(die(world))
        world.game_ticks += ticks_between
        world.bot.i_am_dead = False
        world.bot.jobs.restart()
        health(world, 20)
    step(world, ARRIVAL_TICKS + 2)
    assert (world.bot.jobs.command is None) == gives_up
    assert ("I have died 3 times, no more following Boss" in said(world)) == gives_up
    assert (("follow", Reason.DIED) in outcomes(world)) == gives_up


def test_death_is_counted_once_when_the_connection_is_lost(world):
    """The server says again after each connection that the bot is dead."""
    world.bot.jobs.order("follow")
    step(world, 2)
    asyncio.run(die(world))
    for _ in range(3):
        protocol = world.protocol
        world.on_connection_lost()
        world.protocol, world.logged_in = protocol, True
        world.dimension_change("overworld", 0)
        asyncio.run(die(world))
    assert len(world.bot.jobs.command.deaths) == 1


def test_attempt_is_recorded_where_it_has_ended(world):
    world.bot.jobs.attempts = io.StringIO()
    commander = world.commander.entity
    world.dimension_change("the_nether", 0)
    world.entities.add(commander)
    world.bot.jobs.order("follow")
    step(world, ARRIVAL_TICKS + 2)
    world.bot.bot_object.set_xyz(100, 50, 100)
    step(world)
    world.dimension_change("overworld", 0)
    world.bot.bot_object.set_xyz(1, 2, 3)
    step(world, ARRIVAL_TICKS + 2)
    record = json.loads(world.bot.jobs.attempts.getvalue().splitlines()[0])
    assert (record["dimension"], record["position"]) == ("the_nether", [100, 50, 100])


def test_dies_again_before_the_command_goes_on(world):
    """The bot is killed where it comes back to life."""
    def comes_back():
        commander = world.commander.entity
        world.dimension_change("overworld", 0)
        world.entities.add(commander)
        health(world, 20)

    world.bot.jobs.order("follow")
    step(world, 2)
    for deaths in (1, 2):
        asyncio.run(die(world))
        assert len(world.bot.jobs.command.deaths) == deaths
        comes_back()
        step(world, 5)
        assert world.bot.jobs.job is None
    asyncio.run(die(world))
    assert world.bot.jobs.command is None and "I have died 3 times, no more following Boss" in said(world)
    assert outcomes(world)[-1] == ("follow", Reason.DIED)
    comes_back()
    step(world, ARRIVAL_TICKS + 2)
    assert world.bot.jobs.job.title == "look at player Boss"


def test_death_without_a_command(world):
    step(world)
    for _ in range(5):
        world.bot.jobs.on_death()
    step(world)
    assert world.bot.jobs.job.title == "look at player Boss"


# ---- skills

@pytest.fixture
def travels(monkeypatch):
    """Where the skills want to go. The bot does not move; how each travel ends can be put in reasons."""
    class Travels(list):
        reasons = ()

    went = Travels()

    async def travel(job, coords, near=None, avoid=None):
        went.append(coords.x)
        await job.tick()
        if len(went) <= len(went.reasons) and (reason := went.reasons[len(went) - 1]):
            raise Failed(reason, "not today")
    monkeypatch.setattr(skills, "travel", travel)
    return went


@pytest.mark.parametrize("walk_type,way", [("rotate", [1, 2, 3, 1, 2]), ("circulate", [1, 2, 3, 2, 1, 2])])
def test_walks_signs(world, travels, walk_type, way):
    for x in (1, 2, 3):
        sign(world, x, "waypoint", str(x), "tour")
    world.bot.jobs.order("walk signs", group="tour", walk_type=walk_type)
    step(world, len(way))
    assert travels == way


def test_signs_at_one_place(ready_world):
    """They hang one above the other. The game must go on."""
    world = ready_world
    fill(world.grid, (-1, 1, 5), (1, 4, 5), "stone")
    for y in (2, 3):
        fill(world.grid, (0, y, 4), (0, y, 4), "oak_wall_sign", facing="north")
        world.sign_waypoints.update_sign(Vector(0, y, 4), ["waypoint", str(y), "both", ""])
    world.bot.bot_object.set_xyz(0.5, 1, 4.5)
    world.bot.bot_object.on_ground = True
    world.bot.jobs.order("walk signs", group="both", walk_type="rotate")
    for _ in range(10):
        with deadline(5):
            step(world)
    assert world.bot.jobs.job.ticks == 10


def test_sign_with_changed_number(world, travels):
    """The tour goes on from the new number."""
    for x in (1, 2, 3):
        sign(world, x, "waypoint", str(x), "tour")
    world.bot.jobs.order("walk signs", group="tour", walk_type="rotate")
    step(world)
    sign(world, 1, "waypoint", "2.5", "tour")
    step(world)
    assert travels == [1, 3]


@pytest.mark.parametrize("walk_type", ["rotate", "circulate"])
@pytest.mark.parametrize("lines", [("waypoint", "shop", "tour"), ("waypoint", "9", "other"), ("hello",)])
def test_sign_that_left_the_group(world, travels, walk_type, lines):
    for x in (1, 2, 3):
        sign(world, x, "waypoint", str(x), "tour")
    world.bot.jobs.order("walk signs", group="tour", walk_type=walk_type)
    step(world)
    sign(world, 1, *lines)
    step(world)
    assert travels == [1, 2]


def test_tour_goes_on_after_a_sign_it_cannot_get_to(world, travels):
    travels.reasons = [Reason.NO_PATH]
    for x in (1, 2):
        sign(world, x, "waypoint", str(x), "tour")
    world.bot.jobs.order("walk signs", group="tour", walk_type="rotate")
    step(world, skills.PAUSE + 1)
    assert travels == [1]
    step(world)
    assert travels == [1, 2]


@pytest.mark.parametrize("walk_type", ["rotate", "circulate"])
@pytest.mark.parametrize("reason", [Reason.NO_PATH, None])
def test_tour_with_one_sign(world, travels, walk_type, reason):
    travels.reasons = [reason]
    sign(world, 1, "waypoint", "1", "tour")
    world.bot.jobs.order("walk signs", group="tour", walk_type=walk_type)
    step(world, skills.PAUSE + 2)
    assert travels == [1] and outcomes(world)[0] == ("walk signs", reason)


def test_tour_that_has_got_to_its_last_sign(world, travels):
    travels.reasons = [Reason.NO_PATH]
    for x in (1, 2):
        sign(world, x, "waypoint", str(x), "tour")
    world.bot.jobs.order("walk signs", group="tour", walk_type="rotate")
    step(world, skills.PAUSE + 2)
    assert travels == [1, 2]
    sign(world, 1, "hello")
    step(world)
    assert outcomes(world) == [("walk signs", None)]


def test_tour_without_signs(world, travels):
    world.bot.jobs.order("walk signs", group="tour", walk_type="rotate")
    step(world)
    assert outcomes(world) == [("walk signs", Reason.NOT_FOUND)] and "no group named 'tour'" in said(world)


@pytest.mark.parametrize("reasons,attempts,reason", [
    ([Reason.NO_PATH] * 2, 2, Reason.NO_PATH),
    ([Reason.STUCK, Reason.NO_PATH, Reason.BLOCKED, Reason.NO_PATH], 4, Reason.NO_PATH),
    ([Reason.STUCK] * 9, 5, Reason.STUCK),
])
def test_gives_up_a_sign(ready_world, travels, reasons, attempts, reason):
    travels.reasons = reasons
    ready_world.bot.jobs.order("go to sign", sign_name="home")
    step(ready_world, skills.PAUSE + 1)
    assert travels == [1]  # there is a pause after each attempt
    step(ready_world, 200)
    assert travels == [1] * attempts
    assert outcomes(ready_world) == [("go to sign", reason)] and "cannot get to home" in said(ready_world)


def test_sign_that_has_gone_on_the_way(ready_world, travels):
    travels.reasons = [Reason.BLOCKED]
    ready_world.bot.jobs.order("go to sign", sign_name="home")
    step(ready_world)
    fill(ready_world.grid, (1, 1, 0), (1, 1, 0), "air")
    step(ready_world, 50)
    assert travels == [1] and outcomes(ready_world) == [("go to sign", Reason.NOT_FOUND)]


def test_already_at_the_sign(ready_world, travels):
    ready_world.bot.bot_object.set_xyz(1.5, 1, 0.5)
    ready_world.bot.jobs.order("go to sign", sign_name="home")
    step(ready_world)
    assert travels == [] and outcomes(ready_world) == [("go to sign", None)]


def test_follows_only_who_has_moved(ready_world, travels):
    world, commander = ready_world, ready_world.commander.entity
    travels.reasons = [None, None, Reason.NO_PATH]
    world.bot.bot_object.set_xyz(1.5, 1, 1.5)
    commander.position = Vector(3.5, 1, 1.5)
    world.bot.jobs.order("follow")
    step(world, 10)
    assert travels == [3]
    commander.position = Vector(4.5, 1, 1.5)
    step(world, 10)
    assert travels == [3, 4]
    commander.position = Vector(2.5, 1, 1.5)
    step(world, skills.PAUSE + 1)
    assert travels == [3, 4, 2]  # there is no way
    commander.position = Vector(4.5, 1, 1.5)
    step(world, 5)
    assert travels == [3, 4, 2, 4]  # the bot may have left the place it was at before


def test_swaps_once_on_a_slow_connection(world):
    """The second swap would put the bread back."""
    inventory = world.inventory
    inventory.set_slot(0, 20, stack("bread"))
    world.bot.jobs.order("hold item", item_name="bread")
    step(world, 30)
    assert len(swaps(world)) == 1
    inventory.set_slot(0, 10, stack("dirt"))  # picked up meanwhile, not an answer
    step(world, 10)
    inventory.set_slot(0, 20, None)
    step(world, 10)
    assert outcomes(world) == []
    inventory.set_slot(0, 36, stack("bread"))
    step(world, 5)
    assert outcomes(world) == [("hold item", None)] and len(swaps(world)) == 1
    assert "hold item bread finished" in said(world)


def test_holds_an_item_from_the_bottom_row(world):
    world.inventory.set_slot(0, 40, stack("bread"))
    world.bot.jobs.order("hold item", item_name="bread")
    step(world)
    assert swaps(world) == [] and world.inventory.held_item.name == "bread"
    assert world.protocol.sent == [("set_carried_item", b"\0\4")] and outcomes(world) == [("hold item", None)]


def test_swap_without_an_answer(world):
    world.inventory.set_slot(0, 20, stack("bread"))
    world.bot.jobs.order("hold item", item_name="bread")
    step(world, 200)
    assert outcomes(world) == [("hold item", Reason.REFUSED)] and len(swaps(world)) == 1
    assert "hold item bread failed, the server did not accept it" in said(world)


def test_item_that_is_not_there(world):
    world.bot.jobs.order("hold item", item_name="bread")
    step(world)
    assert outcomes(world) == [("hold item", Reason.MISSING)] and "don't have bread in my inventory" in said(world)


def test_drops_until_the_server_has_accepted_it(world):
    world.inventory.set_slot(0, 20, stack("bread"))
    world.bot.jobs.order("drop inventory")
    step(world, 8)
    assert len(swaps(world)) == 2 and outcomes(world) == []
    world.inventory.set_slot(0, 20, None)
    step(world, 5)
    assert outcomes(world) == [("drop inventory", None)] and len(swaps(world)) == 2


def test_drop_that_is_never_accepted(world):
    world.inventory.set_slot(0, 20, stack("bread"))
    world.bot.jobs.order("drop inventory")
    step(world, 300)
    assert outcomes(world) == [("drop inventory", Reason.REFUSED)] and "failed" in " ".join(said(world))


def test_cursor_is_said_once(ready_world):
    world = ready_world
    world.commander.entity.position = Vector(0.5, 1, 5.5)
    world.commander.entity.pitch = 90
    world.bot.jobs.order("show cursor")
    lines = []
    world.chat.send_chat_message = lambda text, **kwargs: lines.append(text)
    step(world, 5)
    world.commander.entity.pitch = -90
    step(world, 5)
    assert [line.split(" at ")[0] for line in lines] == ["new goal behavior is show player Boss cursor", "cursor",
                                                        "cursor too far"]


def test_stop_after_the_last_death(world):
    world.bot.jobs.order("follow")
    for _ in range(3):
        step(world, 2)
        world.bot.jobs.on_death()
        world.bot.jobs.on_alive()
    world.bot.jobs.stop()
    step(world, 30)
    assert [o.reason for o in world.bot.jobs.history if o.skill == "follow"] == [Reason.DIED]


@pytest.mark.parametrize("ticks,is_restarted", [(0, False), (2, False), (2, True), (30, True)])
def test_program_that_ends_records_the_command_once(world, ticks, is_restarted):
    world.bot.jobs.order("follow")
    step(world, min(ticks, 2))
    if is_restarted:
        world.bot.jobs.restart()
        world.entities.remove([world.commander.entity.eid])
        step(world, ticks - 2)
    world.bot.jobs.close("the bot has ended")
    follows = [o for o in world.bot.jobs.history if o.skill == "follow"]
    assert [o.reason for o in follows] == [Reason.CANCELLED]
    assert world.bot.jobs.job is None and world.bot.jobs.command is None


def test_lives_on_its_own_without_an_order(world):
    """From the start and after an order, but not after stop, and not where it cannot be hungry."""
    world.bot.status.game_mode = "creative"
    world.bot.jobs.lives_by_default = True
    step(world)
    assert world.bot.jobs.job.order.skill.name == "look at player"
    world.bot.status.game_mode = "survival"
    step(world)
    assert world.bot.jobs.job.order.skill.name == jobs.LIVE_ALONE
    world.bot.jobs.order("hold item", item_name="stick")  # it has none, so this ends
    step(world)
    assert world.bot.jobs.history[-1].skill == "hold item"
    step(world)
    assert world.bot.jobs.job.order.skill.name == jobs.LIVE_ALONE
    world.chat.process_command_line("stop")
    step(world, 3)
    assert world.bot.jobs.job.order.skill.name == "look at player"
    world.bot.jobs.order("hold item", item_name="stick")
    step(world, 2)
    assert world.bot.jobs.job.order.skill.name == jobs.LIVE_ALONE


def test_waits_for_orders_when_it_is_to_be_idle(world):
    world.bot.status.game_mode = "survival"
    step(world, 3)
    assert world.bot.jobs.job.order.skill.name == "look at player"

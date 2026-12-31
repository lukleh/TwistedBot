"""Sleeping, with a server that answers a click on a bed as the official one does."""

import pytest
from builder import fill, find_state
from fakes import came, stack
from test_danger import mob
from test_using import UsingServer, do, server  # noqa: F401

from twistedbot import blocks, gamedata, sleeping
from twistedbot.digging import looks_at
from twistedbot.jobs import PATIENCE, Reason
from twistedbot.packets import STOP_SLEEPING

NIGHT, NOON = 18000, 6000


BED_STATES = frozenset(number for number in range(gamedata.STATE_COUNT) if blocks.state(number).name in sleeping.BEDS)


@pytest.fixture
def bedroom(world, server, monkeypatch):  # noqa: F811
    """It is night. The answer is the text over the hotbar when the bot must not sleep, None when it may."""
    server.answer, server.nights = None, []
    click = server.click

    def answer(r):
        name = world.inventory.held_item and world.inventory.held_item.name
        before = len(server.clicks)
        beds, allows = [c for chunk in world.grid.chunks.values() for c in chunk.find(BED_STATES)], server.allows
        server.allows = allows and (server.is_sneaking or not any(looks_at(world.grid, world.bot.bot_object, bed)
                                                                  for bed in beds))  # a bed takes the click
        click(r)
        server.allows = allows
        coords = server.clicks[before][0]
        if "bed" in world.grid.get_state(*coords.tuple).name and not (name in sleeping.BEDS and server.is_sneaking):
            if server.answer:
                came(world, "system_chat", message=f"block.minecraft.bed.{server.answer}", overlay=True)
            else:
                world.bot.status.data["sleeping_pos"] = coords
                server.nights.append(coords)
    monkeypatch.setattr(server, "click", answer)
    world.day_clock.ticks = NIGHT
    world.bot.eid = 9
    world.inventory.slots[36] = None
    return server


def bed(world, x, z, **properties):
    for part, dz in (("foot", 0), ("head", 1)):
        state = find_state("white_bed", part=part, facing="south", occupied="false", **properties)
        world.grid.change_block(x, 1, z + dz, state)


def lies(world):
    return sleeping.bed_of(world) is not None


def commands(world):
    return [body for name, body in world.protocol.sent if name == "player_command"]


def wakes(world, server, after=100):  # noqa: F811
    """The server wakes it after that many ticks."""
    left = [after]

    def during():
        if lies(world):
            left[0] -= 1
            if left[0] == 0:
                world.bot.status.data["sleeping_pos"] = None
    return during


def test_sleeps_in_the_nearest_bed(world, bedroom):
    bed(world, 9, 4)
    bed(world, -4, 2)
    assert do(world, bedroom, "sleep", during=wakes(world, bedroom)).reason is None
    assert len(bedroom.nights) == 1 and bedroom.nights[0].x == -4 and not lies(world)


def test_stays_until_the_server_wakes_it(world, bedroom):
    bed(world, 3, 0)
    world.bot.jobs.order("sleep")
    steps(world, bedroom, 500)
    assert lies(world) and world.bot.jobs.command is not None and commands(world) == []


@pytest.mark.parametrize("answer", ["no_sleep", "too_far_away", "obstructed", "occupied", "not_safe", "something_new"])
def test_says_why_it_cannot_sleep(world, bedroom, answer):
    bed(world, 3, 0)
    bedroom.answer = answer
    outcome = do(world, bedroom, "sleep")
    assert outcome.reason is Reason.REFUSED and sleeping.REFUSALS.get(answer, answer) in outcome.detail


def test_tries_another_bed(world, bedroom, monkeypatch):
    """The nearest is behind a wall."""
    bed(world, 3, 0)
    fill(world.grid, (2, 1, -1), (4, 3, 2), "stone")
    fill(world.grid, (3, 1, 0), (3, 2, 1), "air")
    bed(world, 3, 0)
    bed(world, -8, 0)
    assert do(world, bedroom, "sleep", during=wakes(world, bedroom)).reason is None
    assert [coords.x for coords in bedroom.nights] == [-8]


def test_leaves_a_bed_in_which_somebody_lies(world, bedroom):
    for dz, part in enumerate(("foot", "head")):
        world.grid.change_block(3, 1, dz, find_state("white_bed", part=part, facing="south", occupied="true"))
    assert do(world, bedroom, "sleep").reason is Reason.MISSING and bedroom.clicks == []


def test_places_its_own_bed(world, bedroom):
    world.inventory.slots[36] = stack("white_bed")
    assert do(world, bedroom, "sleep", during=wakes(world, bedroom)).reason is None
    assert len(bedroom.nights) == 1


def walled_in(world, x, z):
    fill(world.grid, (x - 1, 1, z - 1), (x + 1, 3, z + 2), "stone")
    bed(world, x, z)


def test_uses_its_own_bed_when_the_other_one_is_walled_in(world, bedroom, monkeypatch):
    """And does not look for a way there again the whole night."""
    searches = []
    old = sleeping.reach

    async def reach(job, coords, find):
        searches.append(coords)
        await old(job, coords, find)
    monkeypatch.setattr(sleeping, "reach", reach)
    walled_in(world, 6, 0)
    world.inventory.slots[36] = stack("white_bed")
    assert do(world, bedroom, "sleep", during=wakes(world, bedroom)).reason is None
    assert do(world, bedroom, "sleep", during=wakes(world, bedroom)).reason is None
    assert len(bedroom.nights) == 2 and sum(coords.x == 6 for coords in searches) == 1


@pytest.mark.parametrize("answer,places", [("obstructed", True), ("occupied", True), ("not_safe", False),
                                           ("no_sleep", False)])
def test_uses_its_own_bed_only_when_that_can_help(world, bedroom, answer, places):
    bed(world, 3, 0)
    world.inventory.slots[36] = stack("white_bed")
    bedroom.answer = answer
    do(world, bedroom, "sleep")
    beds = [coords for chunk in world.grid.chunks.values() for coords in chunk.find(sleeping.HEADS)]
    assert len(beds) == 1 + places
    assert len(bedroom.clicks) == 1 + 2 * places  # one for each bed, and one to place it


def test_waits_when_the_night_goes_on(world, bedroom):
    """The server wakes who sleeps, but others are awake."""
    bed(world, 2, 0)
    world.bot.jobs.forget_command()
    during = wakes(world, bedroom)
    for _ in range(PATIENCE + 100):
        steps(world, bedroom, 1)
        during()
    assert len(bedroom.nights) == 1


def test_program_ends_while_it_sleeps(world, bedroom):
    """The connection is gone then."""
    bed(world, 2, 0)
    wait_around(world, bedroom, 60)
    assert lies(world)
    world.protocol = None
    world.bot.jobs.close("the bot has ended")
    assert world.bot.jobs.job is None


def test_no_room_for_its_bed(world, bedroom):
    world.inventory.slots[36] = stack("white_bed")
    fill(world.grid, (-5, 1, -5), (5, 4, 5), "stone")
    fill(world.grid, (0, 1, 0), (0, 4, 0), "air")
    outcome = do(world, bedroom, "sleep")
    assert outcome.reason is Reason.NOT_FOUND and "no room" in outcome.detail


@pytest.mark.parametrize("dimension", ["the_nether", "the_end"])
def test_does_not_touch_a_bed_where_it_explodes(world, bedroom, monkeypatch, dimension):
    bed(world, 3, 0)
    monkeypatch.setattr(world.dimension, "name", dimension)
    assert do(world, bedroom, "sleep").reason is Reason.REFUSED and bedroom.clicks == []
    assert sleeping.night(world) is None


def wait_around(world, server, ticks):  # noqa: F811
    """Without a command."""
    world.bot.jobs.forget_command()
    steps(world, server, ticks)


def steps(world, server, ticks):  # noqa: F811
    for _ in range(ticks):
        world.bot.jobs.step()
        world.game_ticks += 1
        server.tick()


@pytest.mark.parametrize("ticks,sleeps", [(NOON, False), (12541, False), (12542, True), (NIGHT + 24000 * 5, True),
                                          (23459, True), (23460, False), (None, False)])
def test_goes_to_bed_by_itself(world, bedroom, ticks, sleeps):
    bed(world, 2, 0)
    world.day_clock.ticks = ticks
    wait_around(world, bedroom, 60)
    assert lies(world) == sleeps


def test_an_order_gets_it_up(world, bedroom):
    bed(world, 2, 0)
    wait_around(world, bedroom, 60)
    assert lies(world)
    world.bot.jobs.order("hold item", item_name="white_bed")
    steps(world, bedroom, 5)
    assert [body[1] for body in commands(world)] == [STOP_SLEEPING]


def test_a_mob_gets_it_up(world, bedroom):
    bed(world, 2, 0)
    wait_around(world, bedroom, 60)
    world.bot.status.game_mode = "survival"
    mob(world, "zombie", 5.5)
    wait_around(world, bedroom, 3)
    assert world.bot.jobs.urgent is not None and commands(world)


def test_without_a_bed_it_does_not_ask_all_the_time(world, bedroom, monkeypatch):
    asked = []

    async def beds_near(job):
        asked.append(world.game_ticks)
        return []
    monkeypatch.setattr(sleeping, "beds_near", beds_near)
    wait_around(world, bedroom, PATIENCE * 2 + 10)
    assert len(asked) == 3 and all(b - a >= PATIENCE for a, b in zip(asked, asked[1:], strict=False))


def test_a_need_does_not_start_another_one(world, bedroom, monkeypatch):
    """On its way to the bed the bot looks after itself again, and it would be sent to bed again."""
    started = []

    async def act(job):
        started.append(1)
        await job.look_after_itself()
    monkeypatch.setattr("twistedbot.jobs.NEEDS", [lambda world: act if len(started) < 50 else None])
    wait_around(world, bedroom, 1)
    assert len(started) <= 2

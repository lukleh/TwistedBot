"""The commander among monsters. The bot is to kill them before they get there."""

import uuid

import pytest
from builder import fill
from fakes import stack
from test_danger import blows, field, mob, run  # noqa: F401

from twistedbot import guarding, packets
from twistedbot.dayclock import DayClock
from twistedbot.sleeping import DARK
from twistedbot.utils import Vector
from twistedbot.wire import Reader

BOSS = uuid.UUID(int=7)


@pytest.fixture
def boss(field):  # noqa: F811
    """10 blocks from the bot, which has an iron sword."""
    field.inventory.set_slot(0, 36, stack("iron_sword"))
    field.players[BOSS], field.game_modes[BOSS] = "Boss", 0
    entity = field.commander.entity
    entity.position = Vector(10.5, 1, 0.5)
    return entity


def names(world):
    return [entity.name for entity, _ in guarding.monsters(world)]


def test_kills_what_comes_near_the_commander(field, boss):  # noqa: F811
    """The zombie is too far to be a danger for the bot."""
    zombie = mob(field, "zombie", 18.5)
    field.bot.jobs.order("nothing")
    for _ in range(200):
        run(field, 1)
        if len(blows(field)) >= 2:
            break
    assert blows(field)[:2] == ["attack", "punch"]
    assert field.bot.bot_object.position.distance(zombie.position) < 4


def test_goes_after_the_one_that_goes_past_it_to_the_commander(field, boss):  # noqa: F811
    """It is near the bot, which only waited for it to come."""
    zombie = mob(field, "zombie", 5.5)
    for _ in range(40):
        run(field, 1)
        if zombie.position.x < 8:
            zombie.position = zombie.position.offset(dx=0.1)
    assert blows(field)


@pytest.mark.parametrize("change,found", [
    (None, ["zombie"]), ("far", []), ("creative", []), ("spectator", []), ("adventure", ["zombie"]), ("dead", []),
    ("hidden", []), ("no weapon", []), ("weak", []), ("away", [])])
def test_what_it_goes_for(field, boss, change, found):  # noqa: F811
    zombie = mob(field, "zombie", 18.5)
    match change:
        case "far":
            zombie.position = Vector(28.5, 1, 0.5)
        case "creative" | "adventure" | "spectator":
            field.game_modes[BOSS] = ("survival", "creative", "adventure", "spectator").index(change)
        case "dead":
            zombie.data["health"] = 0
        case "hidden":
            fill(field.grid, (15, 1, -20), (15, 5, 20), "stone")
        case "no weapon":
            field.inventory.set_slot(0, 36, None)
        case "weak":
            field.bot.status.health = 6
        case "away":
            field.entities.entities.pop(boss.eid)
    assert names(field) == found


@pytest.mark.parametrize("health,begins", [(20, True), (10, False)])
def test_begins_for_the_commander_what_it_may_not_win(field, boss, health, begins):  # noqa: F811
    """Five zombies hit it three times on a real server, and the commander never."""
    field.bot.status.health = health
    for eid in range(20, 25):
        mob(field, "zombie", 15.5, z=eid - 22, eid=eid)
    assert bool(names(field)) == begins


def test_leaves_what_it_cannot_beat_or_what_is_peaceful(field, boss):  # noqa: F811
    for eid, name in enumerate(("witch", "enderman", "cow", "spider"), 20):
        mob(field, name, 15.5, eid=eid)
    assert names(field) == []
    field.day_clock = clock = DayClock()
    clock.set(DARK[0], 0, 1)
    assert names(field) == ["spider"]


def test_hits_each_one_once_before_it_kills_them(field, boss):  # noqa: F811
    """A mob goes for who has hit it, see HurtByTargetGoal. So they let go of the commander."""
    boss.position = Vector(2.5, 1, 0.5)
    for eid, z in enumerate((-0.7, 0.5, 1.7), 20):
        mob(field, "zombie", 2.8, z=z, eid=eid)
    run(field, 12)
    hit = [reader_eid(body) for name, body in field.protocol.sent if name == "attack"]
    assert sorted(hit[:3]) == [20, 21, 22]


def reader_eid(body):
    return Reader(body).varint()


def test_the_nearest_to_the_commander_first(field, boss):  # noqa: F811
    mob(field, "zombie", 1.5, z=9.5)
    mob(field, "husk", 13.5, eid=21)
    assert names(field) == ["husk", "zombie"]


def test_one_that_it_cannot_get_to(field, boss):  # noqa: F811
    """It is on a pillar, and the bot goes on with what it did."""
    fill(field.grid, (18, 1, 0), (18, 4, 0), "stone")
    mob(field, "zombie", 18.5, y=5)
    run(field, 60)
    assert field.bot.jobs.urgent is None and names(field) == []


def test_reads_the_game_modes():
    packet = bytes([0x04, 1]) + BOSS.bytes + bytes([3])
    assert packets.player_info_update(Reader(packet)) == {"names": {}, "game_modes": {BOSS: 3}}


def test_draws_a_creeper_away_and_leaves_it_when_it_swells(field, boss):  # noqa: F811
    """One blow, and then further than 7 blocks from it before its 30 ticks are over."""
    creeper = mob(field, "creeper", 13.5)
    body = field.bot.bot_object
    for _ in range(100):
        run(field, 1)
        if "attack" in blows(field):
            break
    assert "attack" in blows(field)
    assert body.position.distance(creeper.position) > 3  # nearer it would begin to swell
    creeper.data["swell_dir"] = 1
    run(field, 29)
    assert body.position.distance(creeper.position) > 7
    assert blows(field).count("attack") == 1


@pytest.mark.parametrize("change,found", [
    (None, ["creeper"]), ("no weapon", []), ("weak", []), ("a corner", []), ("creative", [])])
def test_when_it_goes_for_a_creeper(field, boss, change, found):  # noqa: F811
    mob(field, "creeper", 16.5)
    match change:
        case "no weapon":
            field.inventory.set_slot(0, 36, None)
        case "weak":
            field.bot.status.health = 10
        case "a corner":
            fill(field.grid, (-1, 1, -1), (1, 3, -1), "stone")
            fill(field.grid, (-1, 1, 0), (-1, 3, 1), "stone")
        case "creative":
            field.game_modes[BOSS] = 1
    assert names(field) == found

import itertools
import json
import math
import re
import time

import pytest
from conftest import (
    ATTEMPTS,
    BASE,
    BOT,
    COMMANDER,
    FLOOR,
    HOST,
    MIDDLE,
    PORT,
    STRANGER,
    TOUR,
    WORKER,
    Bot,
    join,
    wait_until,
)
from delay import SlowConnection
from player import Player


def answer(commander, before, text, timeout=15):
    """Wait for a chat message of the bot with the text."""
    def find():
        return next((m for name, m in commander.chat[before:] if name == BOT and text in m), None)
    return wait_until(find, timeout, f"{text!r} in {commander.chat[before:]}")


def arrives(server, x, y, z, timeout=40):
    wait_until(lambda: server.cell() == (x, y, z), timeout,
               lambda: f"the bot at {x} {y} {z}, it is at {server.position()}")


# ---- chat

def test_answers_only_to_commander(bot, server, commander):
    answer(commander, 0, f"look at player {COMMANDER}")
    stranger = Player(HOST, PORT, STRANGER)
    try:
        before = len(commander.chat)
        stranger.say("help")
        wait_until(lambda: (STRANGER, "help") in commander.chat[before:])
        time.sleep(2)
        assert not [m for name, m in commander.chat[before:] if name == BOT]
    finally:
        stranger.close()
    before = commander.say("help")
    assert "follow" in answer(commander, before, "circulate")


def test_whispered_command_and_console(bot, commander):
    answer(commander, commander.whisper(BOT, "help go"), "go to specific sign")
    before = len(commander.chat)
    bot.write("help follow")
    answer(commander, before, "bot starts following you")


def test_whispers_when_asked(arena, commander):
    bot = join(arena)
    bot.stop()
    wait_until(lambda: BOT not in arena.players())
    bot = Bot("--whisper")
    stranger = Player(HOST, PORT, STRANGER)
    try:
        wait_until(lambda: BOT in arena.players())
        time.sleep(1)
        before = commander.say("help")
        answer(commander, before, "circulate")
        assert not [m for name, m in stranger.chat if name == BOT]
    finally:
        stranger.close()
        bot.stop()


def test_long_help_is_not_spam(bot, server, commander):
    for _ in range(8):
        commander.whisper(BOT, "help show")
        time.sleep(1.2)
    wait_until(lambda: sum("cursor - prints" in m for _, m in commander.chat) == 8, 90)
    assert BOT in server.players()


@pytest.mark.alone
def test_long_answer_on_a_slow_server(bot, arena, commander):
    """The server counts the messages in its own ticks, which are slower than those of the bot."""
    signs = [(x, z) for x in range(-6, 7, 3) for z in (4, 6, 8, 10)]
    for n, (x, z) in enumerate(signs):
        arena.sign(x, FLOOR, z, "waypoint", str(n), TOUR)
    arena("tick rate 10")
    try:
        before = commander.say(f"show sign {TOUR}")
        wait_until(lambda: sum(name == BOT and "value:" in m for name, m in commander.chat[before:]) == len(signs), 60,
                   lambda: commander.chat[before:])
    finally:
        arena("tick rate 20")
    assert "kicked" not in bot.log


# ---- walking

def show(server, bot, x, y, z):
    """The bot knows only the signs that it has seen. So it is there for a moment, and then back."""
    back = server.position()
    bot.teleports += 2
    server(f"tp {BOT} ~{x + 0.5} {y} {z + 0.5}")
    time.sleep(0.8)
    server(f"tp {BOT} ~{back[0]} {back[1]} {back[2]}")
    time.sleep(0.3)


def go(server, commander, *target):
    commander.say(f"go {BASE}")
    arrives(server, *target)


def test_go_over_obstacles(bot, arena, commander):
    """A corridor with one way through: a step, stairs, slabs, a gap to fall in and get out of."""
    y = FLOOR
    arena(f"fill ~-1 {y} 1 ~-1 {y + 4} 16 stone", f"fill ~1 {y} 1 ~1 {y + 4} 16 stone",
          f"setblock ~0 {y} 2 stone",
          f"setblock ~0 {y} 4 stone_slab", f"setblock ~0 {y} 5 stone",
          f"setblock ~0 {y + 1} 6 oak_stairs[facing=south]", f"setblock ~0 {y} 6 stone",
          f"setblock ~0 {y + 1} 7 stone", f"setblock ~0 {y} 7 stone",
          f"setblock ~0 {y - 1} 10 air",
          f"fill ~0 {y} 12 ~0 {y} 13 oak_stairs[facing=north]")
    arena.sign(0, y, 15, "waypoint", BASE)
    show(arena, bot, 0, y, 15)
    go(arena, commander, 0, y, 15)


def test_go_walks_around_danger(bot, arena, commander):
    """The straight way leads through lava, fire, a cactus, a cobweb and a closed door."""
    y = FLOOR
    arena(f"fill ~-8 {y} 3 ~8 {y + 3} 3 stone",
          f"fill ~0 {y} 3 ~0 {y + 1} 3 fire", f"setblock ~0 {y - 1} 3 netherrack",
          f"fill ~2 {y} 3 ~2 {y + 1} 3 cobweb",
          f"setblock ~4 {y} 3 iron_door[half=lower]", f"setblock ~4 {y + 1} 3 iron_door[half=upper]",
          f"fill ~7 {y} 3 ~7 {y + 1} 3 air",  # the safe way
          f"fill ~-6 {y - 1} 6 ~5 {y - 1} 6 lava", f"setblock ~6 {y - 1} 6 sand", f"setblock ~6 {y} 6 cactus",
          f"fill ~-7 {y} 6 ~-7 {y + 3} 6 stone")
    arena.sign(0, y, 9, "waypoint", BASE)
    commander.say(f"go {BASE}")
    lowest = 20
    end = time.monotonic() + 40
    while arena.cell() != (0, y, 9):
        lowest = min(lowest, arena.health())
        assert time.monotonic() < end, arena.position()
        time.sleep(0.1)
    assert lowest == 20


def test_go_up_and_down_a_ladder(bot, arena, commander):
    y = FLOOR
    arena(f"fill ~-20 {y} 5 ~20 {y + 4} 5 stone", f"fill ~0 {y} 4 ~0 {y + 4} 4 ladder[facing=north]",
          f"fill ~0 {y} 6 ~0 {y + 4} 6 ladder[facing=south]")
    arena.sign(0, y, 9, "waypoint", BASE)
    show(arena, bot, 0, y, 9)
    go(arena, commander, 0, y, 9)
    arena.sign(0, y, -3, "waypoint", "back")
    show(arena, bot, 0, y, -3)
    commander.say("go back")
    arrives(arena, 0, y, -3)


def test_go_down_through_a_hole(bot, arena, commander):
    """The ladder hangs on the far side of the hole, so the bot arrives facing it."""
    y = FLOOR
    arena(f"fill ~-4 {y + 3} -1 ~4 {y + 3} 8 stone", f"fill ~-4 {y} 6 ~4 {y + 7} 6 stone",
          f"fill ~0 {y} 5 ~0 {y + 4} 5 ladder[facing=north]", f"tp {BOT} ~0.5 {y + 4} 1.5")
    bot.teleports += 1
    arena.sign(0, y, 0, "waypoint", BASE)
    show(arena, bot, 0, y, 0)
    show(arena, bot, 0, y + 2, 5)  # the ladder too, it remembers the air that was there before
    go(arena, commander, 0, y, 0)
    arena.sign(3, y + 4, 2, "waypoint", "up")
    show(arena, bot, 3, y + 4, 2)
    commander.say("go up")
    arrives(arena, 3, y + 4, 2)


def test_go_on_ice_above_lava(bot, arena, commander):
    """A path one block wide with a corner. Sliding past the corner or the end would be deadly."""
    y = FLOOR
    arena(f"fill ~-3 {y - 1} 2 ~12 {y - 1} 14 lava", f"fill ~0 {y - 1} 1 ~0 {y - 1} 8 packed_ice",
          f"fill ~0 {y - 1} 8 ~8 {y - 1} 8 packed_ice")
    arena.sign(8, y, 8, "waypoint", BASE, block="crimson_sign")  # lava would light a fire beside another one
    go(arena, commander, 8, y, 8)
    time.sleep(2)
    assert arena.cell() == (8, y, 8)
    assert arena.health() == 20


def test_go_beside_lava_at_the_head(bot, arena, commander):
    """The jump to a block a little lower than a full one would lead diagonally between the two."""
    y = FLOOR
    arena(f"setblock ~1 {y} 1 soul_sand", f"setblock ~1 {y + 2} 0 lava strict", f"setblock ~0 {y + 2} 1 lava strict")
    arena.sign(1, y + 1, 1, "waypoint", BASE, block="crimson_sign")
    go(arena, commander, 1, y, 1)
    time.sleep(1)
    assert arena.health() == 20


@pytest.mark.parametrize("run", [0, 2, 5])
def test_gets_slow_before_a_corner_with_lava(bot, arena, commander, run):
    """It ran, turned and jumped up, and its speed carried its side into the lava behind the corner. The only way there."""
    y = FLOOR
    wait_until(lambda: not is_burning(arena), 20, "the fire of the test before is out")  # it stays over a new login
    arena(f"fill ~-3 {y} -4 ~12 {y + 6} 4 stone", f"fill ~3 {y + 1} 0 ~9 {y + 3} 0 air", f"fill ~1 {y} 0 ~2 {y + 3} 0 air",
          f"fill ~0 {y + 1} 0 ~0 {y + 3} 0 air", f"fill ~1 {y + 1} -1 ~1 {y + 3} -1 air",
          f"tp {BOT} ~{3 + run}.5 {y + 1} 0.5")
    bot.teleports += 1
    arena.sign(1, y + 1, -1, "waypoint", BASE, block="crimson_sign")
    arena(f"setblock ~0 {y + 1} -1 lava strict", f"setblock ~0 {y + 2} -1 lava strict")  # last, or it flows
    time.sleep(1)
    go(arena, commander, 1, y + 1, -1)
    time.sleep(1)
    assert arena.health() == 20 and not is_burning(arena)


def test_gets_down_from_the_tip_of_a_dripstone(bot, arena, commander):
    """It stood there until somebody attacked it, for no search found a way from a block that hurts."""
    y = FLOOR
    arena(f"setblock ~0 {y} 0 pointed_dripstone[thickness=tip,vertical_direction=up]", f"tp {BOT} ~0.5 {y + 0.7} 0.5")
    bot.teleports += 1
    arena.sign(0, y, 6, "waypoint", BASE)
    time.sleep(1)
    assert y + 0.6 < arena.position()[1] < y + 0.8
    go(arena, commander, 0, y, 6)


def test_keeps_away_from_lava_beside_a_step_up(bot, arena, commander):
    """It jumped up right beside some, drifted to the side in the air, and burned to death. There is room elsewhere."""
    y = FLOOR
    arena(f"fill ~-9 {y} 4 ~9 {y} 6 stone", f"setblock ~1 {y + 1} 4 lava strict", f"setblock ~-1 {y + 1} 4 lava strict")
    arena.sign(0, y, 10, "waypoint", BASE, block="crimson_sign")
    show(arena, bot, 0, y, 10)
    commander.say(f"go {BASE}")
    nearest, end = 9, time.monotonic() + 30
    while arena.cell() != (0, y, 10):
        x, _, z = arena.position()
        nearest = min(nearest, max(min(abs(x - 1.5), abs(x + 0.5)), abs(z - 4.5)))  # from the middle of the lava
        assert time.monotonic() < end, arena.position()
    assert nearest > 1.5 and arena.health() == 20, nearest


def test_go_down_from_ice(bot, arena, commander):
    """The lower block is the last one before the lava."""
    y = FLOOR
    arena(f"fill ~-3 {y - 1} 2 ~3 {y - 1} 14 lava", f"fill ~0 {y} 1 ~0 {y} 1 stone",
          f"fill ~0 {y + 1} 2 ~0 {y + 1} 7 packed_ice", f"setblock ~0 {y} 8 stone")
    arena.sign(0, y + 1, 8, "waypoint", BASE, block="crimson_sign")
    show(arena, bot, 0, y + 1, 8)
    show(arena, bot, 0, y + 2, 5)  # it remembers the air that was there before
    go(arena, commander, 0, y + 1, 8)
    time.sleep(2)
    assert arena.cell() == (0, y + 1, 8)
    assert arena.health() == 20
    assert "stuck" not in bot.log


def test_go_on_ice_when_too_slow(bot, arena, commander):
    y = FLOOR
    arena(f"fill ~-5 {y - 1} -2 ~5 {y - 1} 10 packed_ice", f"effect give {BOT} slowness 5 6")
    arena.sign(0, y, 6, "waypoint", BASE)
    time.sleep(0.5)
    go(arena, commander, 0, y, 6)  # when the effect ends


def test_go_up_a_ladder_that_starts_higher(bot, arena, commander):
    y = FLOOR
    arena(f"fill ~-3 {y} 2 ~3 {y + 4} 4 stone", f"fill ~0 {y + 1} 1 ~0 {y + 4} 1 ladder[facing=north]")
    arena.sign(0, y + 5, 3, "waypoint", BASE)
    show(arena, bot, 0, y + 5, 3)
    go(arena, commander, 0, y + 5, 3)
    assert "stuck" not in bot.log


def test_gets_out_of_the_water_under_a_vine(bot, arena, commander):
    """Each jump takes it above the shore, and there it holds on to the vine."""
    y = FLOOR
    arena(f"fill ~-3 {y} 2 ~3 {y} 9 stone", f"fill ~0 {y} 4 ~0 {y} 5 water", f"fill ~-1 {y + 1} 5 ~-1 {y + 7} 5 stone",
          f"fill ~0 {y + 1} 5 ~0 {y + 7} 5 vine[west=true]", f"fill ~1 {y + 1} 4 ~3 {y + 3} 5 stone",
          f"fill ~-3 {y + 1} 4 ~-1 {y + 3} 4 stone")
    arena.sign(0, y + 1, 8, "waypoint", BASE)
    show(arena, bot, 0, y + 1, 8)
    go(arena, commander, 0, y + 1, 8)
    assert "stuck" not in bot.log


def test_goes_up_before_it_goes_over_to_another_vine(bot, arena, commander):
    """The second one begins higher, with air below it. It fell between them, again and again."""
    y = FLOOR
    arena(f"fill ~1 {y} 3 ~1 {y + 7} 4 stone", f"fill ~0 {y + 7} 5 ~0 {y + 7} 9 stone",
          f"fill ~0 {y} 3 ~0 {y + 5} 3 vine[east=true]", f"fill ~0 {y + 4} 4 ~0 {y + 7} 4 vine[east=true]")
    arena.sign(0, y + 8, 8, "waypoint", BASE)
    show(arena, bot, 0, y + 8, 8)
    go(arena, commander, 0, y + 8, 8)
    assert "stuck" not in bot.log


def test_does_not_go_to_a_vine_that_hangs_higher(bot, arena, commander):
    """The second one begins where the first one ends. The stairs are farther, but there it does not fall down."""
    y = FLOOR
    arena(f"fill ~1 {y} 3 ~1 {y + 7} 4 stone", f"fill ~-9 {y + 7} 5 ~0 {y + 7} 9 stone",
          f"fill ~0 {y} 3 ~0 {y + 3} 3 vine[east=true]", f"fill ~0 {y + 4} 4 ~0 {y + 7} 4 vine[east=true]",
          *(f"fill ~-9 {y} {n - 3} ~-8 {y + n} {n - 3} stone" for n in range(8)))
    arena.sign(0, y + 8, 8, "waypoint", BASE)
    show(arena, bot, 0, y + 8, 8)
    go(arena, commander, 0, y + 8, 8)
    assert "stuck" not in bot.log


def test_go_over_a_lantern(bot, arena, commander):
    y = FLOOR
    arena(f"fill ~-1 {y} 1 ~1 {y + 4} 10 stone", f"fill ~0 {y} 1 ~0 {y + 4} 9 air", f"setblock ~0 {y} 5 lantern")
    arena.sign(0, y, 8, "waypoint", BASE)
    go(arena, commander, 0, y, 8)


def test_go_up_from_farmland(bot, arena, commander):
    y = FLOOR
    arena(f"fill ~-20 {y} 6 ~20 {y} 12 stone", f"fill ~-20 {y - 1} 2 ~20 {y - 1} 5 farmland[moisture=7]")
    arena.sign(0, y + 1, 9, "waypoint", BASE)
    go(arena, commander, 0, y + 1, 9)


def test_does_not_spoil_a_field(bot, arena, commander):
    """The straight way is two blocks down onto it, where every jump would leave dirt. There is a way around."""
    y = FLOOR
    bot.teleports += 2
    arena(f"tp {BOT} ~0.5 {y} -5.5")  # so that nothing is built where it stands
    time.sleep(0.5)
    arena(f"fill ~-8 {y} -3 ~8 {y + 1} 2 stone",
          f"fill ~-8 {y - 1} 3 ~7 {y - 1} 9 farmland[moisture=7]", f"fill ~8 {y - 1} 3 ~8 {y - 1} 9 stone",
          f"fill ~-9 {y} -3 ~-9 {y + 4} 10 stone", f"fill ~9 {y} -3 ~9 {y + 4} 10 stone")
    time.sleep(0.5)  # until the bot has the blocks that it is to stand on
    arena(f"tp {BOT} ~0.5 {y + 2} 0.5")
    arena.sign(0, y, 10, "waypoint", BASE)
    go(arena, commander, 0, y, 10)
    assert is_whole(arena, "farmland", (-8, y - 1, 3), (7, y - 1, 9))


def test_go_through_water(bot, arena, commander):
    """A pool two blocks deep across the whole way."""
    y = FLOOR
    arena(f"fill ~-20 {y} 4 ~-20 {y + 2} 8 stone", f"fill ~20 {y} 4 ~20 {y + 2} 8 stone",
          f"fill ~-19 {y - 2} 4 ~19 {y - 1} 8 water")
    arena.sign(0, y, 11, "waypoint", BASE)
    go(arena, commander, 0, y, 11)


def test_new_command_interrupts_a_search(bot, arena, commander):
    y = FLOOR
    arena(f"fill ~5 {y} 5 ~9 {y + 3} 9 stone hollow", f"fill ~6 {y} 6 ~8 {y + 5} 8 air")
    arena.sign(7, y, 7, "waypoint", "closed")
    arena.sign(-3, y, 0, "waypoint", BASE)
    answer(commander, commander.say("go closed"), "new goal behavior is go to closed")
    time.sleep(0.3)
    answer(commander, commander.say(f"go {BASE}"), f"new goal behavior is go to {BASE}", 1.5)
    arrives(arena, -3, y, 0)


def test_go_nowhere(bot, arena, commander):
    """Behind a wall that is too high the bot gives up and stays able to listen. It sees the sign through the glass."""
    y = FLOOR
    arena(f"fill ~5 {y} 5 ~9 {y + 3} 9 glass hollow", f"fill ~6 {y} 6 ~8 {y + 5} 8 air")
    arena.sign(7, y, 7, "waypoint", BASE)
    before = commander.say(f"go {BASE}")
    answer(commander, before, f"cannot get to {BASE}", 60)
    answer(commander, commander.say("go somewhere"), "cannot identify sign with name somewhere")
    answer(commander, commander.say("help go"), "go to specific sign")


def test_floats_in_water(bot, arena):
    """Standing idle in deep water, the bot must not drown."""
    y = FLOOR
    arena(f"fill ~-3 {y} -3 ~3 {y + 6} 3 glass hollow", f"fill ~-2 {y + 1} -2 ~2 {y + 5} 2 water",
          f"fill ~-2 {y + 6} -2 ~2 {y + 6} 2 air")
    time.sleep(10)
    assert arena.position()[1] > y + 4
    assert arena.health() == 20


def test_pushed_by_explosion_and_current(bot, arena):
    """The server agrees with where the bot ends (checked by the fixture)."""
    y = FLOOR
    arena(f"setblock ~3 {y} 0 water")
    start = arena.position()
    wait_until(lambda: arena.position() != start, what="the current moves the bot")
    time.sleep(3)
    arena(f"setblock ~3 {y} 0 air")
    x, _, z = arena.position()
    arena("gamerule tnt_explodes true", f"summon tnt ~{x + 2} {y + 0.5} {z} {{fuse:1}}",
          f"effect give {BOT} resistance 10 4")
    before = arena.position()
    wait_until(lambda: abs(arena.position()[0] - before[0]) > 0.3, what="the explosion throws the bot")
    time.sleep(2)


@pytest.mark.parametrize("x", [-2.3, -1.7])
def test_does_not_slide_over_an_edge_after_a_landing(bot, arena, commander, x):
    """Something throws it, it lands just before the edge, and nobody steers. Its speed carried it over, 10 blocks deep."""
    y = FLOOR + 10
    arena("gamerule tnt_explodes true", f"fill ~-4 {y - 1} -2 ~4 {y - 1} 2 bedrock", f"effect give {BOT} resistance 10 4",
          f"tp {BOT} ~{x} {y} 0.5")
    bot.teleports += 1
    time.sleep(0.8)
    arena(f"summon tnt ~{x + 2} {y + 0.5} 0.5 {{fuse:1}}")
    wait_until(lambda: arena.position()[0] < x - 1, what="the explosion throws the bot")
    time.sleep(2)
    assert arena.position()[1] == y


# ---- groups of signs

def visits(server, cells, count, timeout=60):
    """Order in which the bot comes to the places."""
    seen = []

    def look():
        cell = server.cell()
        if cell in cells and (not seen or seen[-1] != cells[cell]):
            seen.append(cells[cell])
        return len(seen) >= count
    wait_until(look, timeout, f"{count} visits, there were {seen}")
    return seen


@pytest.mark.parametrize("verb,order", [("rotate", [1, 2, 10, 1, 2]), ("circulate", [1, 2, 10, 2, 1, 2])])
def test_walk_signs(bot, arena, commander, verb, order):
    y = FLOOR
    places = {(5, y, 0): 1, (5, y, 5): 2, (0, y, 5): 10}
    for (x, _, z), n in places.items():
        arena.sign(x, y, z, "waypoint", str(n), TOUR, f"stop {n}")
    arena.sign(-5, y, -5, "waypoint", "3", "other")
    commander.say(f"{verb} {TOUR}")
    assert visits(arena, places, len(order)) == order


def test_sign_is_forgotten_when_broken(bot, arena, commander):
    y = FLOOR
    arena.sign(5, y, 5, "waypoint", BASE)
    assert "base" in answer(commander, commander.say(f"show sign {BASE}"), f"coords:<{MIDDLE + 5} -60 5>")
    arena(f"setblock ~5 {y} 5 air")
    time.sleep(0.2)  # the chat can overtake the change of the block
    answer(commander, commander.say(f"go {BASE}"), f"cannot identify sign with name {BASE}")


def test_moved_sign(bot, arena, commander):
    y = FLOOR
    arena.sign(5, y, 5, "waypoint", BASE)
    arena(f"setblock ~5 {y} 5 air")
    arena.sign(-5, y, 5, "waypoint", BASE)
    go(arena, commander, -5, y, 5)


def test_emoji(bot, arena, commander):
    """In a name of a waypoint, and so many that the answer is longer than one message can be."""
    arena.sign(4, FLOOR, 4, "waypoint", "\U0001f3e0")
    commander.say("go \U0001f3e0")
    arrives(arena, 4, FLOOR, 4)
    answer(commander, commander.say("\U0001f3e0" * 128), "Unknown command")
    time.sleep(1)
    assert "Connection lost" not in bot.log


# ---- the commander

def test_follow(bot, arena, commander):
    commander.say("follow")
    for x, z in ((12, 0), (12, 12), (-10, 5)):
        arena(f"tp {COMMANDER} ~{x + 0.5} {FLOOR} {z + 0.5}")
        wait_until(lambda x=x, z=z: arena.distance(x + 0.5, z + 0.5) < 3.5, 30,
                   f"the bot next to {x} {z}, the commander is at {arena.position(COMMANDER)}")
    commander.say("stop")
    time.sleep(1.5)
    stopped = arena.position()
    arena(f"tp {COMMANDER} ~12.5 {FLOOR} 0.5")
    time.sleep(3)
    assert arena.position() == stopped


def test_gets_out_of_a_vine_with_cocoa_above(bot, arena, commander):
    """There is no room in the middle of the cell, and all ways begin there."""
    y = FLOOR
    arena(f"fill ~1 {y} 0 ~1 {y + 5} 0 jungle_log", f"setblock ~0 {y} 0 vine[east=true]",
          f"setblock ~0 {y + 1} 0 cocoa[facing=east,age=1]")
    time.sleep(0.5)
    bot.teleports += 1
    arena(f"tp {BOT} ~0.2625 {y + 0.92} 0.5012", f"tp {COMMANDER} ~-8.5 {y} 0.5")
    commander.say("follow")
    wait_until(lambda: arena.distance(-8.5, 0.5) < 3.5, what="the bot is there")


def test_does_not_fall_from_a_vine_with_cocoa_above(bot, arena, commander):
    """Beside it is only another vine, six blocks above the ground."""
    y = FLOOR + 6
    arena(f"fill ~1 {y} 0 ~1 {y + 5} 0 jungle_log", f"setblock ~0 {y} 0 vine[east=true]",
          f"setblock ~0 {y + 1} 0 cocoa[facing=east,age=1]", f"setblock ~-1 {y} -1 stone",
          f"setblock ~-1 {y} 0 vine[north=true]", f"effect give {BOT} instant_health 1 5")
    time.sleep(0.5)
    bot.teleports += 1
    arena(f"tp {BOT} ~0.26249 {y + 0.921} 0.5012", f"tp {COMMANDER} ~-8.5 {FLOOR} 8.5")
    time.sleep(0.5)  # until the bot hangs there
    commander.say("follow")
    time.sleep(6)
    assert arena.position()[1] > y - 1 and arena.health() == 20


@pytest.mark.parametrize("persistent", ["false", "true"])
def test_gets_out_of_the_leaves(bot, arena, commander, persistent):
    """As after cutting the trunk in the middle of a tree. It does not cut what somebody has placed."""
    y, leaves = FLOOR, f"oak_leaves[persistent={persistent},distance=1]"
    arena(f"fill ~-2 {y + 1} -2 ~2 {y + 2} 2 {leaves}", f"fill ~-1 {y + 3} -1 ~1 {y + 3} 1 {leaves}",
          f"setblock ~0 {y} 0 oak_log", f"fill ~0 {y + 1} 0 ~0 {y + 2} 0 air",
          f"fill ~-3 {y + 1} -3 ~-3 {y + 3} 3 oak_log")  # beside a log the leaves do not go away on their own
    time.sleep(0.5)
    bot.teleports += 1
    arena(f"tp {BOT} ~0.5 {y + 1} 0.5", f"tp {COMMANDER} ~8.5 {y} 0.5")
    commander.say("follow")
    if persistent == "false":
        wait_until(lambda: arena.distance(8.5, 0.5) < 3.5, 30, "the bot is there")
        assert "through oak_leaves" in bot.log
    else:
        time.sleep(8)
        assert arena.distance(0.5, 0.5) < 1


@pytest.mark.alone
@pytest.mark.parametrize("ground", ["dirt", "mud"])
def test_gets_out_of_a_hill(arena, commander, morning, ground):
    """From a closed cave with plants on all walls. In mud the feet are lower than on other ground."""
    y = FLOOR
    arena(f"tp {COMMANDER} ~0.5 {y} -12.5", f"fill ~-7 {y} -7 ~7 {y + 5} 7 {ground}",
          f"fill ~-1 {y + 1} 0 ~1 {y + 2} 0 air", f"fill ~0 {y + 1} -1 ~0 {y + 2} 1 air",
          *(f"fill ~{x} {y + 1} {z} ~{x} {y + 2} {z} glow_lichen[{side}=true]"
            for x, z, side in ((-1, 0, "west"), (1, 0, "east"), (0, -1, "north"), (0, 1, "south"))))
    bot = join(arena, y=y + 1, options=())  # not before: it would remember the air that was there
    try:
        wait_until(lambda: arena.position()[1] >= y + 4.8 or max(map(abs, arena.position()[::2])) > 8, 90,
                   "the bot is out")
        assert "get out from" in bot.log and arena.health() == 20 and "goroutine " not in bot.log
    finally:
        print(bot.log)
        bot.stop()


def test_goes_around_a_lake(bot, arena, commander):
    """It is shorter through the water."""
    arena(f"fill ~3 {FLOOR - 2} -7 ~9 {FLOOR - 1} 7 water")
    arena(f"tp {COMMANDER} ~13.5 {FLOOR} 0.5")
    commander.say("follow")
    end = time.monotonic() + 20
    while arena.position()[0] < 10:
        assert time.monotonic() < end, "the bot is there"
        assert arena.position()[1] >= FLOOR
        time.sleep(0.05)


def test_follows_commander_in_a_minecart(bot, arena, commander):
    y = FLOOR
    arena(f"fill ~-12 {y} -8 ~12 {y} -8 rail[shape=east_west]",
          f'summon minecart ~0.5 {y} -7.5 {{Tags:["cart{MIDDLE}"]}}')
    commander.say("follow")
    wait_until(lambda: arena.distance(0.5, -7.5) < 3.5)
    arena(f"ride {COMMANDER} mount @e[tag=cart{MIDDLE},limit=1]",
          f"data merge entity @e[tag=cart{MIDDLE},limit=1] {{Motion:[0.4d,0.0d,0.0d]}}")
    wait_until(lambda: arena.position(COMMANDER)[0] > 5, what="the minecart moves")
    time.sleep(3)
    place = arena.position(COMMANDER)
    wait_until(lambda: arena.distance(place[0], place[2]) < 3.5, what=f"the bot at {place}, it is {arena.position()}")
    arena(f"ride {COMMANDER} dismount", f"tp {COMMANDER} ~-8.5 {y} 3.5")
    wait_until(lambda: arena.distance(-8.5, 3.5) < 3.5, what="the bot follows also after that")


def test_follows_commander_on_a_horse_over_a_hole(bot, arena, commander):
    """The middle of the horse is over the hole, its legs stand beside it."""
    y = FLOOR
    arena(f"fill ~10 {y - 3} 0 ~10 {y - 1} 0 air",
          f'summon horse ~10.5 {y} 0.5 {{NoAI:1b,Tame:1b,Tags:["horse{MIDDLE}"]}}')
    commander.say("follow")
    wait_until(lambda: arena.distance(0.5, -8.5) < 3.5)  # from there the last steps are diagonal
    time.sleep(1)
    arena(f"ride {COMMANDER} mount @e[tag=horse{MIDDLE},limit=1]")
    wait_until(lambda: arena.distance(10.5, 0.5) < 4, 8, what=f"the bot near the horse, it is {arena.position()}")
    assert "no path" not in bot.log
    arena(f"ride {COMMANDER} dismount")


def test_does_not_follow_a_jump_into_a_trench(bot, arena, commander):
    """The bot could not get out of it."""
    y = FLOOR
    arena(f"fill ~-20 {y - 3} 4 ~20 {y - 1} 9 air",
          f'summon horse ~0.5 {y} 2.5 {{NoAI:1b,Tame:1b,Tags:["horse{MIDDLE}"]}}')
    arena(f"ride {COMMANDER} mount @e[tag=horse{MIDDLE},limit=1]")
    commander.say("follow")
    time.sleep(2)
    for height in (0.5, 1.2):
        arena(f"tp @e[tag=horse{MIDDLE},limit=1] ~0.5 {y + height} 6.5")
        time.sleep(1.5)
    arena(f"tp @e[tag=horse{MIDDLE},limit=1] ~8.5 {y} 0.5")
    wait_until(lambda: arena.distance(8.5, 0.5) < 4, 10, what=f"the bot near the horse, it is {arena.position()}")
    assert arena.cell()[1] == y
    arena(f"ride {COMMANDER} dismount")


def test_looks_at_commander(bot, arena, commander):
    for x, z, yaw in ((10, 0, -90), (0, 10, 0), (-10, 0, 90)):
        arena(f"tp {COMMANDER} ~{x + 0.5} {FLOOR} {z + 0.5}")
        wait_until(lambda yaw=yaw: abs(float(re.findall(r"-?[\d.]+", arena.data(BOT, "Rotation"))[0]) - yaw) < 1,
                   what=f"yaw {yaw}, it is {arena.data(BOT, 'Rotation')}")


def test_show_cursor(bot, arena, commander):
    """The commander looks at the middle of two blocks and then up."""
    y = FLOOR
    arena(f"setblock ~3 {y + 1} -5 diamond_block", f"setblock ~-4 {y} -4 gold_block",
          f"tp {COMMANDER} ~0.5 {y} -8.5 -36.87 1.37")
    before = commander.say("show cursor")
    answer(commander, before, f"cursor at diamond block at <{MIDDLE + 3} -59 -5>")
    arena(f"tp {COMMANDER} ~0.5 {y} -8.5 38.66 9.93")
    answer(commander, before, f"cursor at gold block at <{MIDDLE - 4} -60 -4>")
    arena(f"tp {COMMANDER} ~0.5 {y} -8.5 0 -90")
    answer(commander, before, "cursor too far")


def test_show_cursor_of_a_player_who_turns_and_sneaks(bot, arena, commander):
    """As a player does it, without a command. A slab hides the block from the eyes until they get lower."""
    y = FLOOR
    arena(f"setblock ~3 {y + 1} -5 diamond_block", f"setblock ~0 {y + 1} -6 oak_slab[type=top]",
          f"setblock ~0 {y + 1} -4 gold_block")
    show(arena, bot, -3, y, -6)  # from the middle the gold block hides the slab
    before = commander.say("show cursor")
    commander.turn(-36.87, 1.37)
    answer(commander, before, f"cursor at diamond block at <{MIDDLE + 3} -59 -5>")
    commander.turn(0, 0)
    answer(commander, before, f"cursor at oak slab at <{MIDDLE} -59 -6>")
    commander.sneak(True)
    answer(commander, before, f"cursor at gold block at <{MIDDLE} -59 -4>")


# ---- what the bot knows

def test_status(bot, arena, commander):
    arena(f"effect give {BOT} haste 100 1", f"effect give {BOT} speed 100", f"effect clear {BOT} speed",
          f"xp set {BOT} 7 levels", f"damage {BOT} 3 generic")
    time.sleep(0.5)
    health = arena.health()
    food = re.search(r"(\d+)$", arena.data(BOT, "foodLevel").strip())[1]  # not full after another test
    assert health < 20
    before = commander.say("show status")
    text = answer(commander, before, f"survival, health {health:g}, food {food}, air 300, level 7, haste 2, day ")
    assert "speed" not in text
    arena(f"gamemode creative {BOT}")
    time.sleep(0.5)
    answer(commander, commander.say("show status"), "creative, health")


def look(server):
    return [float(n) for n in re.findall(r"(-?[\d.E-]+)f", server.data(BOT, "Rotation"))]


def commander_goes_away(server):
    """Otherwise the bot turns to them."""
    server.rcon(f"tp {COMMANDER} {MIDDLE} 100 3000")
    time.sleep(1)


def test_looks_where_the_server_says(bot, arena):
    commander_goes_away(arena)
    arena.rcon(f"execute as {BOT} at @s run tp @s ~ ~ ~ facing {MIDDLE - 8.5} {FLOOR + 9} 0.5")
    bot.teleports += 1
    time.sleep(1)
    yaw, pitch = look(arena)
    assert (round(yaw), round(pitch)) == (90, -45)  # from the feet


def test_portal_keeps_the_direction(bot, arena):
    """The server sends the place on the other side relative to how the bot looks."""
    commander_goes_away(arena)
    arena.rcon(f"tp {BOT} {MIDDLE}.5 {FLOOR} 0.5 135 20")
    bot.teleports += 1
    time.sleep(0.5)
    before = bot.count("dimension the_end")
    arena(f"setblock ~ {FLOOR} 0 end_portal")
    wait_until(lambda: bot.count("dimension the_end") > before)
    bot.teleports += 1
    time.sleep(1)
    assert round(look(arena)[1]) == 20


def test_transfer(server):
    """The bot does not follow, and coming back would end the same way."""
    bot = Bot(name="transferred")
    try:
        wait_until(lambda: "transferred" in server.players(), what=f"the bot joined:\n{bot.log}")
        server.rcon("transfer example.org 25565 transferred")
        assert bot.process.wait(10) == 1
        assert "to another server, example.org:25565" in bot.log
        assert "cannot process" not in bot.log
    finally:
        bot.stop()


@pytest.mark.alone  # hunger does not grow when the server is peaceful
@pytest.mark.parametrize("is_going", [False, True])
def test_eats_when_it_is_hungry(bot, arena, commander, is_going):
    """It does so on its way, and gets there. Nothing is eaten before."""
    y = FLOOR
    arena(f"clear {BOT}", *(f"give {BOT} {what}" for what in ("oak_log", "golden_apple", "rotten_flesh", "bread 2")))
    arena.sign(0, y, 10, "waypoint", BASE)
    arena.sign(0, y, -3, "waypoint", "near")
    time.sleep(3)
    arena("difficulty easy", f"effect give {BOT} hunger 60 100 true")
    try:
        if is_going:
            wait_until(lambda: food_of(arena) < 18)
            before = commander.say(f"go {BASE}")
        wait_until(lambda: logs_of(arena, BOT, "bread") < 2, 20, "the bot has eaten")
        arena(f"effect clear {BOT} hunger")
        if is_going:
            answer(commander, before, f"go to {BASE} finished", 20)
            arrives(arena, 0, y, 10)
        wait_until(lambda: food_of(arena) >= 15, 10, "the bot is not hungry")
    finally:
        arena("difficulty peaceful")
    assert logs_of(arena, BOT, "golden_apple") == logs_of(arena, BOT, "rotten_flesh") == 1


def food_of(arena):
    return int(arena(f"data get entity {BOT} foodLevel").rsplit(" ", 1)[1])


# ---- sleep

def is_asleep(arena):
    return "Found no elements" not in arena(f"data get entity {BOT} sleeping_pos")


def wait_for_sleep(bot, arena, timeout=20):
    """When a step is still on its way as the bot lies down, the server says once more where the bed is. That is no
    disagreement about the physics, and it is allowed only here and for the same place."""
    wait_until(lambda: is_asleep(arena), timeout, "the bot sleeps")
    time.sleep(0.5)
    *_, before, last = re.findall(r"received location (<.*?>)", bot.log)
    bot.teleports += before == last


@pytest.mark.alone
@pytest.mark.parametrize("is_own", [False, True])
def test_sleeps_at_night_until_an_order_comes(bot, arena, commander, is_own):
    """The commander is awake, so the night goes on."""
    y = FLOOR
    bot.teleports += 2  # to bed and out of it
    arena(f"clear {BOT}")
    if is_own:
        arena(f"give {BOT} red_bed")
    else:
        arena(f"setblock ~-6 {y} 6 blue_bed[facing=east,part=foot]",
              f"setblock ~-5 {y} 6 blue_bed[facing=east,part=head]")
    arena.sign(0, y, 9, "waypoint", BASE)
    time.sleep(2)
    assert not is_asleep(arena)
    arena("time set midnight")
    try:
        wait_for_sleep(bot, arena)
        time.sleep(3)
        assert is_asleep(arena)
        go(arena, commander, 0, y, 9)
        arena("time set noon")  # otherwise it goes to bed again
        assert not is_asleep(arena)
        assert "pos: [I;" in arena(f"data get entity {BOT} respawn")
    finally:
        arena("time set noon")


@pytest.mark.alone
def test_sleeping_skips_the_night(bot, arena, commander):
    bot.teleports += 2
    arena(f"clear {BOT}", f"give {BOT} red_bed", "gamerule players_sleeping_percentage 50",
          "gamerule advance_time true", "time set midnight")
    try:
        wait_for_sleep(bot, arena)
        wait_until(lambda: not is_asleep(arena), 10, "the bot has got up")
        assert int(re.search(r"at (\d+) tick", arena("time query day"))[1]) % 24000 < 1000
    finally:
        arena("gamerule advance_time false", "gamerule players_sleeping_percentage 100", "time set noon")


@pytest.mark.alone
def test_own_bed_when_another_one_is_walled_in(bot, arena, commander):
    """The program ends while the bot sleeps, without an error."""
    y = FLOOR
    bot.teleports += 1
    arena(f"clear {BOT}", f"give {BOT} red_bed", f"fill ~-7 {y} 5 ~-4 {y + 2} 7 stone",
          f"setblock ~-6 {y} 6 blue_bed[facing=east,part=foot]", f"setblock ~-5 {y} 6 blue_bed[facing=east,part=head]")
    time.sleep(1)
    arena("time set midnight")
    try:
        wait_for_sleep(bot, arena, 40)
        bot.stop()
    finally:
        arena("time set noon")


# ---- danger

@pytest.fixture
def night(arena):
    """Mobs live only when the server is not peaceful, and the sun burns some of them."""
    arena("difficulty normal", "time set midnight")
    yield
    arena("difficulty peaceful", "time set noon")
    arena.rcon("kill @e[tag=mob]")  # those that are not hostile; there may be none


def summon(arena, name, x, z):
    arena(f"summon {name} ~{x} {FLOOR} {z} {{PersistenceRequired:1b,Tags:[mob]}}")


def mobs_of(arena):
    answer = arena("execute if entity @e[tag=mob]")
    return int(answer.rsplit(" ", 1)[1]) if "Count" in answer else 0


@pytest.mark.alone
@pytest.mark.parametrize("name", ["zombie", "skeleton", "creeper"])
def test_kills_a_mob_with_a_sword(bot, arena, commander, night, name):
    arena(f"clear {BOT}", f"give {BOT} oak_log", f"give {BOT} iron_sword")
    summon(arena, name, 6.5, 0.5)
    wait_until(lambda: mobs_of(arena) == 0, 25, "the mob is dead")
    assert arena.health() >= 10


def tunnel_with_a_shield(arena, *more):
    """One wide, with two blocks behind the bot."""
    arena(*[f"fill ~-4 {FLOOR} {z} ~18 {FLOOR + 3} {z} stone" for z in (-1, 1)],
          f"fill ~-4 {FLOOR + 2} 0 ~18 {FLOOR + 3} 0 stone", f"fill ~-4 {FLOOR} 0 ~-3 {FLOOR + 1} 0 stone",
          f"fill ~17 {FLOOR} 0 ~18 {FLOOR + 1} 0 stone", f"clear {BOT}",
          *(f"give {BOT} {item}" for item in ("iron_sword", "shield", *more)))
    wait_until(lambda: "shield" in arena.data(BOT, "equipment.offhand"), 5, "it holds its shield")


@pytest.mark.alone
def test_blocks_arrows_with_its_shield(bot, arena, commander, night):
    """There is no way aside. It takes the shield into the other hand, and that wears out instead of the bot."""
    tunnel_with_a_shield(arena)
    for _ in range(3):  # the first arrow may be late, and the archer is dead by then
        # without these data it would have no bow
        arena(f"summon skeleton ~11.5 {FLOOR} 0.5 {{PersistenceRequired:1b,Tags:[mob],"
              'equipment:{mainhand:{id:"bow",count:1}}}')
        wait_until(lambda: mobs_of(arena) == 0, 25, "the mob is dead")
    assert "damage" in arena.data(BOT, "equipment.offhand")
    assert arena.health() >= 10


@pytest.mark.alone
@pytest.mark.parametrize("count,least", [(2, 12), (4, 6)])
def test_blocks_the_bolts_of_pillagers(bot, arena, commander, night, count, least):
    """They hold a loaded crossbow for 1 to 2 seconds before they shoot. Once the shield was up while they loaded it, and
    down when the bolt came."""
    arena(f"clear {BOT}", *(f"give {BOT} {item}" for item in
                            ("iron_sword", "shield", "iron_helmet", "iron_chestplate", "iron_leggings", "iron_boots")))
    wait_until(lambda: "shield" in arena.data(BOT, "equipment.offhand"), 5, "it holds its shield")
    for i in range(count):  # without these data they would have no crossbow
        arena(f"summon pillager ~{8.5 + i % 2} {FLOOR} {3 * i - 4.5} {{PersistenceRequired:1b,Tags:[mob],"
              'equipment:{mainhand:{id:"crossbow",count:1}}}')
    wait_until(lambda: mobs_of(arena) == 0, 25 * count, "they are dead")
    print(f"{count} pillagers: health {arena.health()}, hit {bot.count('hit by pillager')} times")
    assert "damage" in arena.data(BOT, "equipment.offhand")
    assert arena.health() >= least and not bot.count("I am dead")


@pytest.mark.alone
def test_hits_a_pillager_that_does_not_shoot(bot, arena, commander, night):
    """Once it stood before that with its shield up, just too far away to hit, and waited for a bolt that never came."""
    arena(f"clear {BOT}", f"give {BOT} iron_sword", f"give {BOT} shield")
    wait_until(lambda: "shield" in arena.data(BOT, "equipment.offhand"), 5, "it holds its shield")
    arena(f"summon pillager ~8.5 {FLOOR} 0.5 " '{NoAI:1b,PersistenceRequired:1b,Tags:[mob],equipment:{mainhand:{id:"crossbow",count:1,'
          'components:{"minecraft:charged_projectiles":[{id:"arrow"}]}}}}')
    wait_until(lambda: mobs_of(arena) == 0, 20, "it is dead")


def give_a_bow(arena, *more):
    arena(f"clear {BOT}", *(f"give {BOT} {item}" for item in ("iron_sword", "bow", "arrow 16", *more)))


@pytest.mark.alone
@pytest.mark.parametrize("name", ["creeper", "zombie", "skeleton"])
def test_shoots_who_comes(bot, arena, commander, night, name):
    """From 11 blocks away it has time for an arrow or two. What has hit nobody it picks up again."""
    give_a_bow(arena)
    summon(arena, name, 11.5, 0.5)
    wait_until(lambda: mobs_of(arena) == 0, 30, "the mob is dead")
    arrows = held(arena, "arrow")
    print(f"{name}: health {arena.health()}, {arrows} arrows left")
    assert arrows < 16 and arena.health() >= 10 and not bot.count("I am dead")


@pytest.mark.alone
def test_shoots_an_archer_that_it_cannot_reach(bot, arena, commander, night):
    """It stands on a pillar. Without a bow the bot can only run from it."""
    give_a_bow(arena, "shield")
    arena(f"fill ~9 {FLOOR} 0 ~9 {FLOOR + 4} 0 stone", f"summon skeleton ~9.5 {FLOOR + 5} 0.5 {{PersistenceRequired:1b,"
          'NoAI:1b,Tags:[mob],equipment:{mainhand:{id:"bow",count:1}}}')
    wait_until(lambda: mobs_of(arena) == 0, 40, "the archer is dead")
    assert held(arena, "arrow") < 16 and not bot.count("I am dead")


@pytest.mark.alone
@pytest.mark.parametrize("has_shield", [False, True], ids=["sword", "shield"])
def test_hits_a_witch_right_before_it(bot, arena, commander, night, has_shield):
    """At the end of a tunnel. Once it took the sword and its bow in turns, and did nothing with either of them."""
    give_a_bow(arena, *["shield"] * has_shield)
    arena(f"fill ~-1 {FLOOR} -1 ~16 {FLOOR + 2} 1 stone", f"fill ~ {FLOOR} 0 ~7 {FLOOR + 1} 0 air",
          f"summon witch ~3 {FLOOR} 0.5 {{PersistenceRequired:1b,NoAI:1b,Tags:[mob]}}")
    wait_until(lambda: mobs_of(arena) == 0, 10, "the witch is dead")
    assert not bot.count("I am dead")


@pytest.mark.alone
def test_takes_cover_from_an_archer_that_it_cannot_reach(bot, arena, commander, night):
    """It has only a sword. Once it took one step to the archer and one back in turns, and the fight had no end."""
    arena(f"clear {BOT}", f"give {BOT} iron_sword", f"fill ~9 {FLOOR} 0 ~9 {FLOOR + 3} 0 stone",
          f"fill ~-5 {FLOOR} -4 ~-5 {FLOOR + 3} 4 stone",
          f"summon skeleton ~9.5 {FLOOR + 4} 0.5 {{PersistenceRequired:1b,Tags:[mob],"
          'equipment:{mainhand:{id:"bow",count:1}},attributes:[{id:"movement_speed",base:0.0}]}')
    least = lowest_health(arena, 20)
    print(f"lowest health {least}, now at {arena.position()}")
    assert least >= 12 and bot.count("done: defend myself") and not bot.count("I am dead")


@pytest.mark.alone
def test_goes_on_when_a_mob_does_not_come(bot, arena, commander, night):
    """It stands 5.5 blocks away, behind fences. Once the bot waited for it with its sword in the hand, for ever."""
    arena(f"clear {BOT}", f"give {BOT} iron_sword", f"fill ~2 {FLOOR} -3 ~2 {FLOOR} 3 oak_fence",
          f"summon zombie ~6 {FLOOR} 0.5 {{PersistenceRequired:1b,NoAI:1b,Tags:[mob]}}")
    wait_until(lambda: bot.count("else: defend myself"), 5, "it has seen the mob")
    wait_until(lambda: bot.count("done: defend myself"), 8, "it does something else")
    time.sleep(10)
    assert bot.count("else: defend myself") == 1 and mobs_of(arena) == 1


@pytest.mark.alone
def test_hits_a_spider_under_a_roof_first(bot, arena, commander):
    """It is noon, but dark there. Once a spider was harmless for the bot until it had bitten."""
    arena(f"clear {BOT}", f"give {BOT} iron_sword", f"fill ~-12 {FLOOR + 3} -12 ~18 {FLOOR + 3} 12 stone")
    summon(arena, "spider", 9.5, 0.5)
    wait_until(lambda: mobs_of(arena) == 0, 25, "the spider is dead")
    print(f"health {arena.health()}")
    assert arena.health() >= 18 and not bot.count("I am dead")


@pytest.mark.alone
def test_does_not_shoot_through_the_commander(bot, arena, commander, night):
    """They stand in the line to a mob, in a tunnel with a step in the way. When they are gone it shoots."""
    give_a_bow(arena)
    arena(f"fill ~-3 {FLOOR} -1 ~12 {FLOOR + 2} 1 stone", f"fill ~-2 {FLOOR} 0 ~11 {FLOOR + 1} 0 air",
          f"setblock ~2 {FLOOR} 0 stone",
          f"tp {COMMANDER} ~4.5 {FLOOR} 0.5", f"gamemode survival {COMMANDER}")
    arena(f"summon skeleton ~9.5 {FLOOR} 0.5 {{PersistenceRequired:1b,NoAI:1b,Tags:[mob]}}")
    time.sleep(6)
    assert held(arena, "arrow") == 16
    arena(f"tp {COMMANDER} ~-20 {FLOOR} 0.5")
    wait_until(lambda: held(arena, "arrow") < 16, 10, "it shoots")


@pytest.mark.alone
def test_picks_up_its_arrows(bot, arena, commander, night):
    """The mob is gone before the arrows are there, so they lie on the ground. One of a skeleton cannot be taken."""
    give_a_bow(arena)
    arena(f"summon zombie ~10.5 {FLOOR} 0.5 {{PersistenceRequired:1b,NoAI:1b,Invulnerable:1b,Tags:[mob]}}")
    wait_until(lambda: held(arena, "arrow") <= 14, 20, "it shoots")
    arena("kill @e[tag=mob]")
    left = held(arena, "arrow")
    wait_until(lambda: held(arena, "arrow") > left, 30, "it has picked one up")


@pytest.mark.alone
def test_does_not_wait_behind_its_shield(bot, arena, commander, night):
    """One of the zombies can always hit it. Once it only blocked them, and needed more than 45 seconds."""
    tunnel_with_a_shield(arena, "iron_chestplate", "iron_leggings")
    for x in (9.5, 10.7, 11.9):
        arena(f"summon zombie ~{x} {FLOOR} 0.5 {{PersistenceRequired:1b,IsBaby:0b,Tags:[mob]}}")
    wait_until(lambda: mobs_of(arena) == 0, 25, "they are dead")
    assert not bot.count("I am dead")


@pytest.mark.alone
@pytest.mark.parametrize("behind,mobs,least", [
    (10, "creeper", 14), (1, "creeper", 14), (10, "creeper creeper", 10), (1, "creeper creeper", 6),
    (10, "zombie creeper", 8)])
def test_kills_creepers_in_a_tunnel(bot, arena, commander, night, behind, mobs, least):
    """One wide, with so many blocks behind the bot. To run from them was the worst: they explode when they are near,
    and the bot stood at the end of the tunnel then. Each blow throws one back."""
    arena(f"clear {BOT}", f"give {BOT} iron_sword", f"fill ~{-behind - 1} {FLOOR} -1 ~16 {FLOOR + 2} 1 stone",
          f"fill ~{-behind} {FLOOR} 0 ~15 {FLOOR + 1} 0 air")
    for i, name in enumerate(mobs.split()):
        summon(arena, name, 7.5 + 2 * i, 0.5)
    wait_until(lambda: mobs_of(arena) == 0, 60, "they are dead")
    print(f"{mobs}, {behind} behind: health {arena.health()}, {bot.count('hit by creeper')} explosions")
    assert arena.health() >= least and not bot.count("I am dead")


@pytest.mark.alone
@pytest.mark.parametrize("name,count", [("zombie", 3), ("skeleton", 2), ("creeper", 1), ("creeper", 2)])
def test_kills_them_before_they_hurt_the_commander(bot, arena, commander, night, name, count):
    """They come for the commander, who does nothing. It draws them away with a blow for each."""
    arena(f"clear {BOT}", f"give {BOT} stone_sword", f"tp {COMMANDER} ~3.5 {FLOOR} 0.5",
          f"gamemode survival {COMMANDER}", f"effect give {COMMANDER} instant_health")
    time.sleep(1)
    before = arena.health(COMMANDER)
    try:
        for i in range(count):
            summon(arena, name, 9.5, 2 * i - 2.5)
        wait_until(lambda: mobs_of(arena) == 0, 40, "they are dead")
        after = arena.health(COMMANDER)
        print(f"{count} {name}: the commander has lost {before - after} bot {arena.health()}")
        assert after >= before and arena.health() >= 8  # it can have got well in the meantime
    finally:
        arena(f"gamemode creative {COMMANDER}")


@pytest.mark.alone
@pytest.mark.parametrize("name", ["zombie", "creeper"])
def test_gets_away_without_a_weapon(bot, arena, commander, night, name):
    """The mob follows it for all that time."""
    arena(f"clear {BOT}")
    summon(arena, name, 6.5, 0.5)
    end = time.monotonic() + 15
    while time.monotonic() < end:
        assert arena.health() == 20
        time.sleep(0.5)
    assert mobs_of(arena) == 1
    assert math.dist(arena.position(), (0.5, FLOOR, 0.5)) > 5


@pytest.mark.alone
def test_runs_until_a_creeper_forgets_it(bot, arena, commander, night):
    """On one side is a lake, where the bot is slower. It ran there, and only some blocks each time."""
    arena(f"clear {BOT}", f"fill ~-16 {FLOOR - 2} -9 ~-6 {FLOOR - 1} 9 water")
    summon(arena, "creeper", 6.5, 0.5)
    end = time.monotonic() + 20
    while time.monotonic() < end:
        assert arena.health() == 20 and arena.position()[1] >= FLOOR
        time.sleep(0.2)
    assert bot.count("start: defend myself") + bot.count("else: defend myself") <= 2


@pytest.mark.alone
def test_gets_far_from_zombies(bot, arena, commander, night):
    """They follow from 35 blocks. It stopped 8 blocks away, and each time they were there again soon."""
    arena(f"clear {BOT}")
    for z in (-2.5, 0.5, 3.5):
        summon(arena, "zombie", 7.5, z)
    end = time.monotonic() + 45
    while time.monotonic() < end:
        assert arena.health() == 20
        time.sleep(0.5)
    assert mobs_of(arena) == 3
    assert 1 <= bot.count("start: defend myself") + bot.count("else: defend myself") <= 2


@pytest.mark.alone
def test_sprints_away_from_a_creeper(bot, arena, commander, night):
    """The server lets it, and does not send it back."""
    arena(f"clear {BOT}")
    arena(f"effect give {BOT} saturation 1 255")
    summon(arena, "creeper", 5.5, 0.5)
    fastest, corrections, end = 0, bot.count("received location"), time.monotonic() + 8
    while time.monotonic() < end:
        now, place = time.monotonic(), arena.position()
        time.sleep(0.8)
        fastest = max(fastest, math.dist(arena.position(), place) / (time.monotonic() - now))
    assert fastest > 4.8 and arena.health() == 20
    assert bot.count("received location") == corrections


@pytest.mark.alone
def test_does_not_run_through_a_creeper_in_a_corridor(bot, arena, commander, night):
    """The second one comes right in front of it. Both stand still and do not explode."""
    arena(f"clear {BOT}", *[f"fill ~-16 {FLOOR} {z} ~9 {FLOOR + 2} {z} stone" for z in (-1, 1)])
    still = "NoAI:1b,PersistenceRequired:1b"
    arena(f"summon creeper ~5.5 {FLOOR} 0.5 {{{still},Tags:[mob]}}")
    wait_until(lambda: arena.position()[0] < -0.5, 10, "the bot runs away")
    arena(f"execute at {BOT} run summon creeper ~-1.6 ~ ~ {{{still},Tags:[mob,second]}}")
    end = time.monotonic() + 5
    while time.monotonic() < end:
        assert arena.position()[0] > arena.position("@e[tag=second,limit=1]")[0]
        time.sleep(0.1)


@pytest.fixture
def tunnel(bot, arena, night):
    """1 wide and 2 high, longer than the place of the test. The bot is near the middle and the sign at the closed end.
    The function summons the creeper between them, which moves on its own."""
    y = FLOOR
    arena(f"clear {BOT}", *[f"fill ~-52 {y - 3} {z} ~20 {y + 3} {z} stone" for z in (-1, 1)],
          f"fill ~-52 {y + 2} 0 ~20 {y + 3} 0 stone", f"fill ~-52 {y - 3} 0 ~20 {y - 1} 0 stone",
          f"fill ~19 {y} 0 ~20 {y + 1} 0 stone")
    arena.sign(17, y, 0, "waypoint", BASE)
    for x in (17, 4, -9):  # it remembers the blocks that were there before
        show(arena, bot, x, y, 0)
    bot.teleports += 1
    arena(f"tp {BOT} ~-8.5 {y} 0.5")
    time.sleep(0.5)
    yield lambda: summon(arena, "creeper", 4.5, 0.5)
    arena.rcon("kill @e[tag=mob]")  # it may be dead
    arena(f"fill ~-52 {y} -6 ~-20 {y + 3} 6 air", f"fill ~-52 {y - 1} -6 ~-20 {y - 1} 6 grass_block",
          f"fill ~-52 {y - 3} -6 ~-20 {y - 2} 6 dirt")


@pytest.mark.alone
def test_gets_past_a_creeper_in_a_tunnel(bot, arena, commander, tunnel):
    """It saw the creeper, ran, came back the same way and saw it again, for minutes."""
    arena(f"give {BOT} iron_sword")
    tunnel()
    commander.say(f"go {BASE}")
    lowest, end = 20, time.monotonic() + 90
    while arena.cell() != (17, FLOOR, 0):
        lowest = min(lowest, arena.health())
        assert time.monotonic() < end, (arena.position(), lowest, bot.count("else: defend myself"))
        time.sleep(0.1)
    print(f"lowest health {lowest}, {bot.count('else: defend myself')} times in danger")
    assert lowest >= 10 and not bot.count("I am dead")


@pytest.mark.alone
def test_gives_up_a_way_with_a_creeper_without_a_weapon(bot, arena, commander, tunnel):
    """It does not run there and back for ever, and says so. This one stays where it is."""
    tunnel()
    arena("data merge entity @e[tag=mob,limit=1] {NoAI:1b}")
    before = commander.say(f"go {BASE}")
    answer(commander, before, "has driven me off", 120)
    flights = bot.count("else: defend myself")
    time.sleep(8)
    assert bot.count("else: defend myself") == flights <= 10
    assert arena.health() == 20 and mobs_of(arena) == 1


def put_in_a_room(bot, arena):
    """Of 5 by 5 blocks, with an open door to the north. It returns whether the door is closed now."""
    y = FLOOR
    arena(f"clear {BOT}", f"fill ~-3 {y} -3 ~3 {y + 2} 3 stone hollow", f"fill ~-2 {y} -2 ~2 {y + 1} 2 air",
          f"tp {BOT} ~0.5 {y} -1.5")
    bot.teleports += 1
    for half, dy in (("lower", 0), ("upper", 1)):
        arena(f"setblock ~0 {y + dy} -3 oak_door[facing=north,half={half},open=true] strict")
    return lambda: "Test passed" in arena(f"execute if block ~0 {y} -3 oak_door[open=false]")


@pytest.mark.alone
def test_shuts_its_door_on_a_creeper(bot, arena, commander, night):
    """It had opened it to throw something out, and ran to the back of the room. The creeper came in and exploded."""
    arena.sign(6, FLOOR, -9, "waypoint", BASE)
    time.sleep(0.5)
    is_closed = put_in_a_room(bot, arena)
    time.sleep(1)
    summon(arena, "creeper", 0.5, -5.9)
    wait_until(is_closed, 3, "it shuts the door")
    commander.say(f"go {BASE}")
    end = time.monotonic() + 8
    while time.monotonic() < end:  # with the creeper outside, or gone out of its mind, it waits
        assert is_closed() and arena.health() == 20 and mobs_of(arena) == 1
        time.sleep(0.2)
    arena("kill @e[tag=mob]")
    wait_until(lambda: arena.distance(6.5, -8.5) < 1.5, 30, "it comes out")
    assert is_closed() and arena.health() == 20


@pytest.mark.alone
def test_does_not_let_a_creeper_in_to_help_the_commander(bot, arena, commander, night):
    """It had opened the door to them with the creeper right behind it. Both mobs stand still, and so it stays
    like that. Through the windows it sees the zombie."""
    still = "PersistenceRequired:1b,NoAI:1b"
    is_closed = put_in_a_room(bot, arena)
    for x in (-2, 1):
        arena(f"fill ~{x} {FLOOR + 1} -3 ~{x + 1} {FLOOR + 1} -3 glass")
    arena(f"give {BOT} iron_sword", f"summon creeper ~0.5 {FLOOR} -5.5 {{{still},Tags:[mob,creeper]}}")
    wait_until(is_closed, 3, "it shuts the door")
    arena(f"tp {COMMANDER} ~-9.5 {FLOOR} -8.5", f"gamemode survival {COMMANDER}",
          f"tp @e[tag=creeper] ~0.5 {FLOOR} -3.7", f"summon zombie ~-7.5 {FLOOR} -8.5 {{{still},Tags:[mob]}}")
    try:
        end = time.monotonic() + 8
        while time.monotonic() < end:
            assert is_closed() and arena.health() == 20 and mobs_of(arena) == 2
            time.sleep(0.2)
        arena("kill @e[tag=creeper]")
        wait_until(lambda: mobs_of(arena) == 0, 30, "it has come out and killed the zombie")
    finally:
        arena(f"gamemode creative {COMMANDER}")


@pytest.mark.alone
@pytest.mark.parametrize("name", ["zombie", "creeper"])
def test_sees_a_mob_in_tall_grass(bot, arena, commander, night, name):
    y = FLOOR
    arena(f"clear {BOT}", f"fill ~-20 {y - 1} -20 ~20 {y - 1} 20 grass_block",
          f"fill ~-20 {y} -20 ~20 {y} 20 tall_grass[half=lower] strict",
          f"fill ~-20 {y + 1} -20 ~20 {y + 1} 20 tall_grass[half=upper] strict")
    summon(arena, name, 7.5, 0.5)
    end = time.monotonic() + 12
    while time.monotonic() < end:
        assert arena.health() == 20
        time.sleep(0.5)


@pytest.mark.alone
@pytest.mark.parametrize("item", ["iron_sword", "oak_log"])
def test_brings_logs_although_a_mob_waits_behind_a_fence(bot, arena, commander, night, item):
    y = FLOOR
    arena(f"clear {COMMANDER}", f"clear {BOT}", f"give {BOT} iron_axe", f"give {BOT} {item}",
          f"fill ~-1 {y} 5 ~1 {y} 7 oak_fence", f"setblock ~0 {y} 6 air")
    summon(arena, "zombie", 0.5, 6.5)
    grow(arena, (6, 6), kind="birch")
    answer(commander, commander.say("bring 2 birch logs"), "bring 2 birch log finished", 60)


@pytest.mark.alone
def test_order_survives_many_flights(bot, arena, commander, night):
    """A zombie is after the bot, which has no weapon, for a while."""
    arena(f"clear {COMMANDER}", f"clear {BOT}")
    grow(arena, (6, 6), kind="birch")
    before = commander.say("bring 2 birch logs")
    summon(arena, "zombie", 5.5, 9.5)
    time.sleep(25)
    assert arena.health() == 20
    arena("kill @e[tag=mob]")
    answer(commander, before, "bring 2 birch log finished", 60)


@pytest.mark.alone
def test_goes_on_with_the_order_after_a_fight(bot, arena, commander, night):
    """A zombie comes while it chops the first tree, another while it carries the logs."""
    arena(f"clear {COMMANDER}", f"clear {BOT}", f"give {BOT} iron_axe", f"give {BOT} iron_sword")
    grow(arena, (6, 5), (-7, 7), kind="birch")
    before = commander.say("bring 6 birch logs")
    wait_until(lambda: logs_of(arena, BOT) >= 1, 20, "the bot has a log")
    summon(arena, "zombie", 0.5, 9.5)
    wait_until(lambda: mobs_of(arena) == 0, 25, "the first zombie is dead")
    wait_until(lambda: logs_of(arena, BOT) >= 5, 40, "the bot has more logs")
    summon(arena, "zombie", 3.5, -4.5)
    answer(commander, before, "bring 6 birch log finished", 60)
    wait_until(lambda: logs_of(arena, COMMANDER) == 6, 10, lambda: logs_of(arena, COMMANDER))
    answer(commander, before, "first I defend myself", 1)


@pytest.mark.alone
def test_time_of_the_day(bot, server, commander):
    """The server sends the clock when it changes and then only the game time."""
    def times():
        text = answer(commander, commander.say("show status"), ", time ")
        day, time_of_day = re.search(r"day (\d+), time (\d+)", text).groups()
        return int(day) * 24000 + int(time_of_day), int(
            re.search(r"at (\d+)", server.rcon("time of minecraft:overworld query time"))[1])
    try:
        server("time set 47900", "gamerule advance_time true", "time rate 4")
        time.sleep(4)
        bots, servers = times()
        assert servers > 48100
        assert abs(bots - servers) < 4 * 40  # the bot hears it once in 20 ticks, and the question takes a while
        server("gamerule advance_time false")
        time.sleep(3)
        bots, servers = times()
        assert bots == servers
    finally:
        server("time rate 1", "gamerule advance_time false", "time set noon")


@pytest.mark.parametrize("particle", ["block", "dust_pillar", "block_crumble", "dust", "entity_effect"])
def test_particles_of_a_cloud(bot, arena, commander, particle):
    """What the server says about it must not end the connection."""
    options = {"dust": ",color:[1.0,0.0,0.0],scale:1.0", "entity_effect": ",color:255"}.get(
        particle, ',block_state:"minecraft:stone"')
    arena(f"summon area_effect_cloud ~5.5 {FLOOR} 0.5 {{Duration:100,custom_particle:{{type:{particle}{options}}}}}")
    time.sleep(1)
    assert "area_effect_cloud" in answer(commander, commander.say("show nearby"), "area_effect_cloud")
    assert "cannot process" not in bot.log


def test_status_in_another_dimension(bot, arena, commander):
    """The server sends the effects again."""
    arena(f"effect give {BOT} haste 100 1")
    before = bot.count("dimension the_end")
    arena.rcon(f"execute in the_end run tp {BOT} 100.5 49 0.5")
    wait_until(lambda: bot.count("dimension the_end") > before)
    time.sleep(1)
    bot.teleports += 1
    bot.write("show status")
    bot.wait_for("haste 2")


def test_air_under_water(bot, arena, commander):
    """There is a lid, because the bot swims up."""
    arena(f"fill ~-1 {FLOOR} -1 ~1 {FLOOR + 3} 1 glass", f"fill ~ {FLOOR} 0 ~ {FLOOR + 2} 0 water")
    wait_until(lambda: int(arena.data(BOT, "Air").rstrip("s")) < 200)
    text = answer(commander, commander.say("show status"), "air ")
    assert abs(int(re.search(r"air (\d+)", text)[1]) - int(arena.data(BOT, "Air").rstrip("s"))) < 60


def test_nearby(bot, arena, commander):
    arena(f"summon item ~3.5 {FLOOR} 0.5 {{Item:{{id:diamond,count:5}},PickupDelay:32767}}",
          f"summon pig ~5.5 {FLOOR} 0.5 {{NoAI:1b,Age:-24000,Health:7f,"
          f"equipment:{{mainhand:{{id:iron_sword}},head:{{id:iron_helmet}}}}}}",
          f"summon cow ~30.5 {FLOOR} 0.5 {{NoAI:1b}}")
    time.sleep(1)
    text = answer(commander, commander.say("show nearby"), "item 5x diamond")
    assert f"item 5x diamond at <{MIDDLE + 3} {FLOOR} 0>" in text
    assert f"pig health 7 baby holding 1x iron_sword at <{MIDDLE + 5} {FLOOR} 0>" in text
    assert "cow" not in text


# ---- inventory

ITEMS = [
    'diamond_sword[enchantments={sharpness:5,unbreaking:3},custom_name={text:"Žihadlo",color:"red"},lore=["a","b"]]',
    'potion[potion_contents={potion:"swiftness",custom_color:123,custom_effects:[{id:"speed",duration:20}]}]',
    'written_book[written_book_content={title:"t",author:"a",pages:["one",{text:"two"}]}]',
    'shulker_box[container=[{slot:3,item:{id:"apple",count:5}},{slot:7,item:{id:"stick"}}]]',
    'firework_rocket[fireworks={flight_duration:2,explosions:[{shape:"star",colors:[I;1,2]}]}]',
    'player_head[profile={name:"someone"}]',
    "leather_boots[dyed_color=255,trim={pattern:sentry,material:gold}]",
    "bundle[bundle_contents=[{id:stick,count:3}]]",
    "iron_pickaxe[damage=10,unbreakable={}]",
    "stone 64", "dirt 64", "bread 3",
]


def test_drop_inventory(bot, arena, commander):
    arena(*(f"give {BOT} {item}" for item in ITEMS), f"item replace entity {BOT} armor.head with iron_helmet",
          f"item replace entity {BOT} weapon.offhand with shield")
    assert arena.data(BOT, "Inventory").count("id:") >= len(ITEMS)
    before = commander.say("show inventory")
    for item in ("diamond_sword", "potion", "written_book", "shulker_box", "64x stone", "3x bread", "iron_helmet",
                 "shield", "bundle", "player_head", "firework_rocket", "leather_boots"):
        answer(commander, before, item, 40)
    before = commander.say("drop inventory")
    answer(commander, before, "drop inventory finished", 60)
    assert arena.data(BOT, "Inventory") == "[]"
    assert arena.data(BOT, "equipment") in ("", "{}")


def test_drop_inventory_with_cursed_armour(bot, arena, commander):
    """What cannot be dropped must not keep the bot busy for ever."""
    arena(f"give {BOT} stone",
          f"item replace entity {BOT} armor.head with iron_helmet[enchantments={{binding_curse:1}}]")
    answer(commander, commander.say("drop inventory"), "failed", 30)
    assert arena.data(BOT, "Inventory") == "[]"
    assert "iron_helmet" in arena.data(BOT, "equipment")


def test_hold_item(bot, arena, commander):
    arena(f"item replace entity {BOT} hotbar.4 with iron_pickaxe",
          f"item replace entity {BOT} inventory.20 with diamond_axe",
          *(f"item replace entity {BOT} hotbar.{i} with stone" for i in (0, 1, 2, 3, 5, 6, 7, 8)))
    for item in ("iron pickaxe", "diamond_axe"):
        before = commander.say(f"debug inventoryselect {item}")
        answer(commander, before, "finished")
        assert f'"minecraft:{item.replace(" ", "_")}"' in arena.data(BOT, "SelectedItem")
    answer(commander, commander.say("debug inventoryselect bow"), "don't have bow")


def test_hold_item_on_a_slow_connection(arena, commander):
    connection = SlowConnection(HOST, PORT, 0.2)
    bot = join(arena, port=connection.port)
    try:
        time.sleep(1)
        arena(f"item replace entity {BOT} inventory.11 with bread")
        time.sleep(1)
        answer(commander, commander.say("debug inventoryselect bread"), "finished")
        time.sleep(1)
        assert '"minecraft:bread"' in arena.data(BOT, "SelectedItem")
    finally:
        bot.stop()
        connection.close()
        wait_until(lambda: BOT not in arena.players())


# ---- using the world

def ask(commander, command, end="finished", timeout=40):
    time.sleep(0.3)  # until the bot gets the blocks; a message in the chat can come sooner
    before = len(commander.chat)
    commander.say(command)
    ends = [end, "do not have", "cannot", "did not", "does not", "there is no", "don't have", "error"]
    wait_until(lambda: any(name == BOT and any(e in m for e in ends) for name, m in commander.chat[before:]), timeout)
    said = [m for name, m in commander.chat[before:] if name == BOT]
    assert any(end in m for m in said), said


@pytest.mark.parametrize(("item", "block"), [
    ("cobblestone", "cobblestone"), ("oak_log", "oak_log[axis=y]"), ("chest", "chest"), ("furnace", "furnace"),
    ("crafting_table", "crafting_table"), ("torch", "torch"), ("oak_door", "oak_door[half=lower]"),
    ("white_bed", "white_bed[part=foot]"), ("oak_slab", "oak_slab[type=bottom]"), ("oak_stairs", "oak_stairs"),
    ("oak_fence", "oak_fence"), ("ladder", None)])
def test_places(bot, arena, commander, item, block):
    y = FLOOR
    arena(f"give {BOT} {item} 2")
    end = "finished" if block else "did not let me"  # a ladder needs a wall
    ask(commander, f"debug place {item} {MIDDLE + 6} {y} 5", end)
    if block:
        assert "Test passed" in arena(f"execute if block ~6 {y} 5 {block}")
        assert arena.data(BOT, "Inventory").count("count: 1") == 1


def test_places_in_grass_and_on_a_wall(bot, arena, commander):
    y = FLOOR
    arena(f"setblock ~4 {y} 4 short_grass", f"fill ~8 {y} 4 ~8 {y + 2} 4 stone",
          f"give {BOT} cobblestone", f"give {BOT} torch")
    ask(commander, f"debug place cobblestone {MIDDLE + 4} {y} 4")
    assert "Test passed" in arena(f"execute if block ~4 {y} 4 cobblestone")
    ask(commander, f"debug place torch {MIDDLE + 7} {y + 1} 4")
    assert "Test passed" in arena(f"execute if block ~7 {y + 1} 4 wall_torch[facing=west]")


def test_places_beside_a_chest_without_opening_it(bot, arena, commander):
    y = FLOOR
    arena(f"setblock ~5 {y} 5 chest", f"give {BOT} cobblestone")
    ask(commander, f"debug place cobblestone {MIDDLE + 5} {y + 1} 5")
    assert "Test passed" in arena(f"execute if block ~5 {y + 1} 5 cobblestone")


def content(server, x, y, z):
    """Of a block: the number of the slot, the item and how many."""
    answer = server.rcon(f"data get block {MIDDLE + x} {y} {z} Items")
    found = {}
    for part in re.findall(r"\{[^{}]*\}", answer):
        slot, name, count = (re.search(p, part) for p in (r"Slot: (\d+)b", r'id: "minecraft:(\w+)"', r"count: (\d+)"))
        found[int(slot[1])] = name[1], int(count[1]) if count else 1
    return found


def held(server, name):
    found = re.search(r"Found (\d+)", server(f"clear {BOT} {name} 0"))
    return int(found[1]) if found else 0


def takes_away(arena, block):
    """How many of them the bot has placed near the middle. They are gone then, with what is in them."""
    low, high = (f"~{x} {y} {x}" for x, y in ((-15, FLOOR - 4), (15, FLOOR + 12)))
    found = re.search(r"filled (\d+)", arena(f"fill {low} {high} air replace {block}"))
    return int(found[1]) if found else 0


def test_puts_to_a_chest_and_takes(bot, arena, commander):
    """The exact number, from more stacks, and what is there already stays."""
    y = FLOOR
    arena(f"setblock ~5 {y} 5 chest", f"item replace block ~5 {y} 5 container.3 with cobblestone 60",
          f"item replace block ~5 {y} 5 container.0 with stick 5", f"give {BOT} cobblestone 100", f"give {BOT} stick 3")
    place = f"{MIDDLE + 5} {y} 5"
    ask(commander, f"debug put 77 cobblestone {place}")
    assert held(arena, "cobblestone") == 23 and held(arena, "stick") == 3
    inside = content(arena, 5, y, 5)
    assert sum(n for name, n in inside.values() if name == "cobblestone") == 137 and inside[0] == ("stick", 5)
    ask(commander, f"debug take 70 cobblestone {place}")
    assert held(arena, "cobblestone") == 93
    ask(commander, f"debug take 6 stick {place}", "I got only 5 stick")
    ask(commander, f"debug put 200 cobblestone {place}", "I have only 93 cobblestone")
    assert held(arena, "stick") == 8 and held(arena, "cobblestone") == 93


def test_chest_with_a_full_inventory(bot, arena, commander):
    """It has no free hand, and no room for what it holds."""
    y = FLOOR
    arena(f"setblock ~5 {y} 5 chest", f"give {BOT} cobblestone {36 * 64}")
    ask(commander, f"debug put 70 cobblestone {MIDDLE + 5} {y} 5")
    assert held(arena, "cobblestone") == 36 * 64 - 70


def test_copper_chest_with_a_full_inventory(bot, arena, commander):
    y = FLOOR
    arena(f"setblock ~5 {y} 5 exposed_copper_chest", f"give {BOT} cobblestone {36 * 64}")
    ask(commander, f"debug put 70 cobblestone {MIDDLE + 5} {y} 5")
    assert held(arena, "cobblestone") == 36 * 64 - 70


def test_puts_what_it_has_picked_up(bot, arena, commander):
    y = FLOOR
    x, _, z = arena.cell()
    arena(f"setblock ~5 {y} 5 chest", f"summon item ~{x} {y} {z} {{Item:{{id:cobblestone,count:5}},PickupDelay:0}}")
    wait_until(lambda: held(arena, "cobblestone") == 5)
    ask(commander, f"debug put 5 cobblestone {MIDDLE + 5} {y} 5")
    assert held(arena, "cobblestone") == 0


def on_the_ground(arena):
    return "Test passed" in arena("execute if entity @e[type=item,distance=..32]")


@pytest.mark.parametrize(("free", "got"), [(4, 4), (None, 9)])
def test_takes_a_result_with_little_room(bot, arena, commander, free, got):
    """The server does not take it back. What has no room stays in the furnace."""
    y = FLOOR
    arena(f"setblock ~5 {y} 5 furnace", f"item replace block ~5 {y} 5 container.2 with iron_ingot 9")
    if free:
        arena(f"give {BOT} dirt {35 * 64}", f"give {BOT} iron_ingot {64 - free}")
    ask(commander, f"debug take 9 iron ingot {MIDDLE + 5} {y} 5", end=f"I got only {got}" if free else "finished")
    time.sleep(0.5)
    assert held(arena, "iron_ingot") == got + (64 - free if free else 0) and not on_the_ground(arena)
    assert content(arena, 5, y, 5) == ({2: ("iron_ingot", 9 - got)} if free else {})


def test_puts_what_also_is_a_result(bot, arena, commander):
    y = FLOOR
    arena(f"setblock ~5 {y} 5 furnace", f"item replace block ~5 {y} 5 container.2 with iron_ingot 3",
          f"give {BOT} iron_ingot 20")
    ask(commander, f"debug put 5 iron ingot {MIDDLE + 5} {y} 5")
    assert content(arena, 5, y, 5) == {0: ("iron_ingot", 5), 2: ("iron_ingot", 3)} and held(arena, "iron_ingot") == 15


def test_smelts_with_lava(bot, arena, commander):
    y = FLOOR
    arena(f"setblock ~5 {y} 5 blast_furnace", f"give {BOT} raw_iron 2", f"give {BOT} lava_bucket")
    ask(commander, f"debug smelt 2 raw iron with lava bucket {MIDDLE + 5} {y} 5", timeout=60)
    assert (held(arena, "iron_ingot"), held(arena, "bucket")) == (2, 1) and content(arena, 5, y, 5) == {}


def test_does_not_touch_the_fuel_of_somebody_else(bot, arena, commander):
    y = FLOOR
    arena(f"setblock ~5 {y} 5 furnace", f"item replace block ~5 {y} 5 container.1 with coal 10",
          f"give {BOT} dirt 2", f"give {BOT} stick 2")
    ask(commander, f"debug smelt 2 dirt with stick {MIDDLE + 5} {y} 5", "is not empty")
    assert content(arena, 5, y, 5) == {1: ("coal", 10)} and held(arena, "coal") == 0


def test_large_chest(bot, arena, commander):
    """The first half is full, so everything goes to the other one."""
    y = FLOOR
    arena(f"setblock ~5 {y} 5 chest[facing=north,type=left]", f"setblock ~6 {y} 5 chest[facing=north,type=right]",
          *(f"item replace block ~6 {y} 5 container.{i} with dirt 64" for i in range(27)), f"give {BOT} cobblestone 70")
    ask(commander, f"debug put 66 cobblestone {MIDDLE + 5} {y} 5")
    assert sum(n for _, n in content(arena, 5, y, 5).values()) == 66 and held(arena, "cobblestone") == 4
    ask(commander, f"debug take 65 cobblestone {MIDDLE + 6} {y} 5")
    assert held(arena, "cobblestone") == 69


def test_chest_that_does_not_open_or_is_full(bot, arena, commander):
    y = FLOOR
    arena(f"setblock ~5 {y} 5 chest", f"setblock ~5 {y + 1} 5 stone", f"give {BOT} cobblestone 10")
    place = f"{MIDDLE + 5} {y} 5"
    ask(commander, f"debug put 1 cobblestone {place}", "does not open")
    arena(f"setblock ~5 {y + 1} 5 air", *(f"item replace block ~5 {y} 5 container.{i} with dirt 64" for i in range(26)),
          f"item replace block ~5 {y} 5 container.26 with cobblestone 60")
    ask(commander, f"debug put 9 cobblestone {place}", "only 4 cobblestone could get")
    assert held(arena, "cobblestone") == 6


def test_chest_that_is_broken_meanwhile(bot, arena, commander):
    """Nothing is lost, and the bot goes on."""
    y = FLOOR
    arena(f"setblock ~3 {y} 3 chest",
          *(f"item replace entity {BOT} inventory.{i} with cobblestone 64" for i in range(9)))
    time.sleep(0.3)  # until the bot gets the chest
    before = commander.say(f"debug put 500 cobblestone {MIDDLE + 3} {y} 3")
    wait_until(lambda: content(arena, 3, y, 3), 20)
    arena(f"setblock ~3 {y} 3 air")
    ends = "finished", "closed", "there is no"
    wait_until(lambda: any(name == BOT and any(e in m for e in ends) for name, m in commander.chat[before:]), 30)
    ask(commander, f"debug break {MIDDLE + 3} {y - 1} 3")


def test_smelts(bot, arena, commander):
    y = FLOOR
    arena(f"setblock ~5 {y} 5 furnace", f"give {BOT} raw_iron 9", f"give {BOT} coal 3")
    place = f"{MIDDLE + 5} {y} 5"
    ask(commander, f"debug smelt 9 raw iron with coal {place}", timeout=120)
    assert (held(arena, "iron_ingot"), held(arena, "raw_iron"), held(arena, "coal")) == (9, 0, 1)
    ask(commander, f"debug smelt 1 coal with coal {place}", "nothing comes", timeout=60)


def test_smelts_without_enough_fuel(bot, arena, commander):
    y = FLOOR
    arena(f"setblock ~5 {y} 5 smoker", f"give {BOT} beef 5", f"give {BOT} stick 3")
    ask(commander, f"debug smelt 5 beef with stick {MIDDLE + 5} {y} 5", "I have no stick to burn", timeout=60)
    assert held(arena, "beef") + held(arena, "cooked_beef") == 5 and held(arena, "cooked_beef") >= 1
    assert content(arena, 5, y, 5) == {}


def test_fire_does_not_go_out_between_two_pieces_of_fuel(bot, arena, commander):
    """A stick burns 50 ticks in a smoker, and a piece of beef needs 100."""
    y = FLOOR
    arena(f"setblock ~5 {y} 5 smoker", f"give {BOT} beef 4", f"give {BOT} stick 8")
    ask(commander, f"debug smelt 4 beef with stick {MIDDLE + 5} {y} 5", timeout=60)
    assert (held(arena, "cooked_beef"), held(arena, "stick")) == (4, 0) and content(arena, 5, y, 5) == {}


def test_fire_does_not_go_out_on_a_slow_connection(arena, commander):
    """Bamboo burns 25 ticks in a smoker, and an answer needs 4."""
    y, connection = FLOOR, SlowConnection(HOST, PORT, 0.1)
    bot = join(arena, port=connection.port)
    try:
        time.sleep(1)
        arena(f"setblock ~5 {y} 5 smoker", f"give {BOT} beef 4", f"give {BOT} bamboo 16")
        time.sleep(1)
        ask(commander, f"debug smelt 4 beef with bamboo {MIDDLE + 5} {y} 5", timeout=60)
        assert (held(arena, "cooked_beef"), held(arena, "bamboo")) == (4, 0) and content(arena, 5, y, 5) == {}
    finally:
        bot.stop()
        connection.close()
        wait_until(lambda: BOT not in arena.players())


def test_burns_what_it_has_picked_up(bot, arena, commander):
    y = FLOOR
    x, _, z = arena.cell()
    arena(f"setblock ~5 {y} 5 smoker", f"give {BOT} beef",
          f"summon item ~{x} {y} {z} {{Item:{{id:coal,count:2}},PickupDelay:0}}")
    wait_until(lambda: held(arena, "coal") == 2)
    ask(commander, f"debug smelt 1 beef with coal {MIDDLE + 5} {y} 5", timeout=60)
    assert (held(arena, "cooked_beef"), held(arena, "coal")) == (1, 1) and content(arena, 5, y, 5) == {}


def test_fuel_comes_back_to_a_full_inventory(bot, arena, commander):
    """Its place is free only while it is in the furnace. The result does not get it."""
    y = FLOOR
    arena(f"setblock ~5 {y} 5 smoker", f"give {BOT} dirt {34 * 64}", f"give {BOT} beef 2", f"give {BOT} coal 3")
    ask(commander, f"debug smelt 1 beef with coal {MIDDLE + 5} {y} 5", "no room for cooked_beef", timeout=60)
    assert (held(arena, "beef"), held(arena, "coal")) == (1, 2)
    assert content(arena, 5, y, 5) == {2: ("cooked_beef", 1)}


def test_places_where_it_stands(bot, arena, commander):
    """It has to go away first."""
    arena(f"give {BOT} cobblestone")
    x, y, z = arena.cell()
    ask(commander, f"debug place cobblestone {MIDDLE + x} {y} {z}")
    assert "Test passed" in arena(f"execute if block ~{x} {y} {z} cobblestone")


def test_does_not_place_over_another_block(bot, arena, commander):
    y = FLOOR
    arena(f"setblock ~4 {y} 4 stone", f"give {BOT} cobblestone")
    ask(commander, f"debug place cobblestone {MIDDLE + 4} {y} 4", "there is stone")
    ask(commander, f"debug place cobblestone {MIDDLE + 4} {y + 5} 4", "no place from which")
    assert "count: 1" in arena.data(BOT, "Inventory")


@pytest.mark.parametrize("kind", ["door[half=lower]", "fence_gate", "trapdoor[half=bottom]"])
def test_opens_and_closes(bot, arena, commander, kind):
    y = FLOOR
    arena(f"setblock ~5 {y} 5 oak_{kind}")
    if "door[half=lower]" in kind and "trap" not in kind:
        arena(f"setblock ~5 {y + 1} 5 oak_door[half=upper]")
    name = kind.split("[")[0]
    for verb, state in (("open", "true"), ("open", "true"), ("close", "false")):
        ask(commander, f"debug {verb} {MIDDLE + 5} {y} 5")
        assert "Test passed" in arena(f"execute if block ~5 {y} 5 oak_{name}[open={state}]")


def test_does_not_change_another_block(bot, arena, commander):
    """Snow of more layers is not replaced, and a slab on a slab makes one block of them."""
    y = FLOOR
    arena(f"setblock ~4 {y} 4 snow[layers=3]", f"setblock ~4 {y} -4 oak_slab[type=bottom]",
          f"give {BOT} cobblestone", f"give {BOT} oak_slab")
    ask(commander, f"debug place cobblestone {MIDDLE + 4} {y} 4", "there is snow")
    ask(commander, f"debug place oak_slab {MIDDLE + 4} {y + 1} -4", "no place from which")
    for block in (f"~4 {y} 4 snow[layers=3]", f"~4 {y + 1} 4 air", f"~4 {y} -4 oak_slab[type=bottom]"):
        assert "Test passed" in arena(f"execute if block {block}")
    assert arena.data(BOT, "Inventory").count("count: 1") == 2


def test_does_not_place_what_it_holds_when_it_uses_a_block(bot, arena, commander):
    y = FLOOR
    arena(f"setblock ~5 {y} 5 iron_door[half=lower]", f"setblock ~5 {y + 1} 5 iron_door[half=upper]",
          f"setblock ~5 {y} -5 stone", *[f"item replace entity {BOT} hotbar.{i} with cobblestone" for i in range(9)])
    ask(commander, f"debug open {MIDDLE + 5} {y} 5", "does not open")
    ask(commander, f"debug use {MIDDLE + 5} {y} -5")
    assert arena.data(BOT, "Inventory").count("cobblestone") == 9
    ask(commander, f"debug break {MIDDLE + 5} {y} -5")


def test_iron_door_does_not_open(bot, arena, commander):
    y = FLOOR
    arena(f"setblock ~5 {y} 5 iron_door[half=lower]", f"setblock ~5 {y + 1} 5 iron_door[half=upper]")
    ask(commander, f"debug open {MIDDLE + 5} {y} 5", "does not open")


@pytest.mark.parametrize(("block", "tool", "drops"), [
    ("stone", "wooden_pickaxe", "cobblestone"), ("dirt", "wooden_shovel", "dirt"), ("torch", None, "torch"),
    ("oak_leaves[persistent=true]", None, "by chance"), ("glass", None, None), ("stone", None, None),
    ("chest", "wooden_axe", "chest")])
def test_breaks(bot, arena, commander, block, tool, drops):
    y = FLOOR
    arena(f"setblock ~5 {y} 5 {block}", *([f"give {BOT} {tool}"] if tool else []))
    ask(commander, f"debug break {MIDDLE + 5} {y} 5")
    assert "Test passed" in arena(f"execute if block ~5 {y} 5 air")
    fallen = arena.rcon(f"execute positioned {MIDDLE + 5}.5 {y} 5.5 run "
                        "data get entity @e[type=item,distance=..3,limit=1] Item.id")
    if drops != "by chance":  # leaves: a stick or a sapling now and then
        assert f'"minecraft:{drops}"' in fallen if drops else "No entity" in fallen
# ---- fire, lava and water

@pytest.fixture
def healthy(bot, arena):
    """The one before can have left it half dead."""
    arena(f"effect give {BOT} instant_health 1 9")
    wait_until(lambda: arena.health() == 20)
    return bot


def lowest_health(arena, seconds):
    end, least = time.monotonic() + seconds, 20
    while time.monotonic() < end:
        least = min(least, arena.health())
        time.sleep(0.1)
    return least


def is_burning(arena):
    return int(re.search(r"(-?\d+)s", arena.data(BOT, "Fire"))[1]) > 0


@pytest.mark.alone
def test_runs_from_a_bear_that_has_hit_it(bot, arena, commander, night):
    """It defends its cub and is too near. The bot has more health, so that a second hit does not decide."""
    arena(f"clear {BOT}", f"effect give {BOT} saturation 1 255", f"effect give {BOT} health_boost 60 4")
    arena(f"effect give {BOT} instant_health 1 5")
    wait_until(lambda: arena.health() == 40, 10, "it is healthy")
    for z, extra in (0.5, ""), (2.5, "Age:-20000,"):
        arena(f"summon polar_bear ~4.5 {FLOOR} {z} {{{extra}PersistenceRequired:1b,Tags:[mob]}}")
    bot.wait_for("defend myself", 20)
    end = time.monotonic() + 15
    while time.monotonic() < end:
        assert arena.health() > 0
        time.sleep(0.2)
    assert not bot.count("I am dead")
    arena(f"effect clear {BOT}")


@pytest.mark.alone
def test_keeps_away_from_a_bear_with_a_cub(bot, arena, commander, night):
    """It would come for a player within 10 blocks. The bot goes before the first blow, but not from a lone bear."""
    arena(f"clear {BOT}", f"effect give {BOT} saturation 1 255", f"effect give {BOT} instant_health 1 5",
          f"summon polar_bear ~5.5 {FLOOR} 0.5 {{NoAI:1b,PersistenceRequired:1b,Tags:[mob]}}")
    time.sleep(3)
    assert not bot.count("defend myself")
    arena("kill @e[tag=mob]")
    for x, extra in (11.5, ""), (13.5, "Age:-20000,"):
        arena(f"summon polar_bear ~{x} {FLOOR} 0.5 {{{extra}PersistenceRequired:1b,Tags:[mob]}}")
    bot.wait_for("defend myself", 20)
    time.sleep(8)
    assert arena.health() == 20


@pytest.mark.alone
@pytest.mark.parametrize("name", ["blaze", "polar_bear"])
def test_runs_from_who_hits_it_from_afar(bot, arena, commander, night, name):
    """Also when the server has not sent its health, because it is 1."""
    arena(f"clear {BOT}", f"summon {name} ~19.5 {FLOOR} 0.5 {{NoAI:1b,Health:1f,Tags:[mob]}}")
    time.sleep(1)
    assert not bot.count("defend myself")
    arena(f"damage {BOT} 1 mob_attack by @e[tag=mob,limit=1]")
    bot.wait_for("defend myself", 5)
    wait_until(lambda: arena.distance(19.5, 0.5) > 21, 10, "it is far from there")


def test_steps_out_of_fire(healthy, arena):
    x, y, z = arena.cell()
    arena(f"setblock ~{x} {y - 1} {z} netherrack", f"setblock ~{x} {y} {z} fire")
    assert lowest_health(arena, 4) >= 14
    assert arena.cell() != (x, y, z)


def test_hits_out_the_fire_on_a_pillar(healthy, arena):
    """There is no way down, and the next place is too far to jump there."""
    x, y, z = arena.cell()
    healthy.teleports += 1
    arena(f"fill ~{x} {y} {z} ~{x} {y + 9} {z} netherrack",
          f"fill ~{x + 5} {y + 9} {z - 1} ~{x + 7} {y + 9} {z + 1} stone",
          f"tp {BOT} ~{x}.5 {y + 10} {z}.5")
    time.sleep(1)
    arena(f"setblock ~{x} {y + 10} {z} fire")
    assert lowest_health(arena, 5) >= 14
    assert arena.cell() == (x, y + 10, z)


def test_puts_out_the_flames(healthy, arena):
    x, y, z = arena.cell()
    arena(f"setblock ~{x + 5} {y - 1} {z} water", f"setblock ~{x} {y - 1} {z} netherrack",
          f"setblock ~{x} {y} {z} fire")
    time.sleep(4)
    assert not is_burning(arena) and arena.health() >= 13


def test_climbs_out_of_lava(healthy, arena):
    """With water near. It would be dead after two and a half seconds."""
    x, y, z = arena.cell()
    arena(f"setblock ~{x + 5} {y - 1} {z} water", f"fill ~{x - 1} {y - 1} {z - 1} ~{x + 1} {y - 1} {z + 1} lava")
    assert lowest_health(arena, 6) > 0
    assert not is_burning(arena) and arena.cell()[1] >= y - 1


def test_leaves_before_lava_comes(healthy, arena):
    x, y, z = arena.cell()
    arena(f"setblock ~{x + 4} {y} {z} lava")
    assert lowest_health(arena, 12) == 20
    assert arena.cell() != (x, y, z)


@pytest.mark.parametrize("name", ["cobblestone", "oak_planks"])
def test_shuts_out_the_lava_that_comes(healthy, arena, name):
    """In a dead end, where it cannot run. Planks would burn, so with those it only tries to get out."""
    x, y, z = arena.cell()
    arena(f"clear {BOT}", f"give {BOT} {name} 3", f"fill ~{x - 1} {y} {z - 1} ~{x + 5} {y + 2} {z + 1} bedrock",
          f"fill ~{x} {y} {z} ~{x + 4} {y + 1} {z} air", f"tp {BOT} ~{x}.5 {y} {z}.5")
    healthy.teleports += 1
    time.sleep(1)
    arena(f"setblock ~{x + 4} {y} {z} lava")
    if name == "cobblestone":
        assert lowest_health(arena, 14) == 20
        assert "Test passed" in arena(f"execute if block ~{x + 1} {y} {z} cobblestone")
    else:
        healthy.wait_for("lava comes and I have nowhere to go")


@pytest.mark.parametrize("place", ["in the open", "in a shaft"])
def test_lava_from_above_does_not_reach_it(healthy, arena, place):
    """It steps aside, and in a shaft it shuts it out over its head."""
    x, y, z = arena.cell()
    if place == "in a shaft":
        healthy.teleports += 1
        arena(f"clear {BOT}", f"give {BOT} cobblestone 3",
              f"fill ~{x - 1} {y} {z - 1} ~{x + 1} {y + 11} {z + 1} bedrock",
              f"fill ~{x} {y} {z} ~{x} {y + 11} {z} air", f"tp {BOT} ~{x}.5 {y} {z}.5")
        time.sleep(1)
    arena(f"setblock ~{x} {y + 6} {z} lava")
    assert lowest_health(arena, 18) == 20
    is_open = place == "in the open"
    assert (arena.cell() != (x, y, z)) == is_open
    assert ("Test passed" in arena(f"execute if block ~{x} {y + 1} {z} lava")) == is_open


@pytest.mark.parametrize("place, blocks", [("in the open", 2), ("in a shaft", 2), ("in a shaft", 5)])
def test_gets_out_of_sand_that_falls_on_it(healthy, arena, place, blocks):
    """It takes 1 of health at once and then every 10 ticks. In the open it steps out, without digging."""
    x, y, z = arena.cell()
    if place == "in a shaft":
        healthy.teleports += 1
        arena(f"fill ~{x - 1} {y} {z - 1} ~{x + 1} {y + 11} {z + 1} bedrock",
              f"fill ~{x} {y} {z} ~{x} {y + 11} {z} air",
              f"tp {BOT} ~{x}.5 {y} {z}.5")
        time.sleep(1)
    arena(f"effect give {BOT} hunger 3 200")  # or it would get well as fast as it is hurt
    time.sleep(3)
    arena(f"fill ~{x} {y + 5} {z} ~{x} {y + 4 + blocks} {z} sand")
    time.sleep(8)
    health = arena.health()
    time.sleep(2)
    assert arena.health() == health > 10, "it still suffocates"
    is_open = place == "in the open"
    assert (arena.cell() != (x, y, z)) == is_open
    for height in (y, y + 1):  # also at its feet, or no way begins there
        assert ("Test passed" in arena(f"execute if block ~{x} {height} {z} sand")) == is_open


def test_finds_the_way_out_of_a_flooded_cave(healthy, arena):
    """There is no air above it, only at the end of a passage."""
    x, y, z = arena.cell()
    healthy.teleports += 1
    arena(f"fill ~{x - 1} {y} {z - 1} ~{x + 7} {y + 6} {z + 1} glass",
          f"fill ~{x} {y + 1} {z} ~{x + 6} {y + 2} {z} water",
          f"fill ~{x + 6} {y + 3} {z} ~{x + 6} {y + 4} {z} water",
          f"fill ~{x + 6} {y + 5} {z} ~{x + 6} {y + 6} {z} air",
          f"tp {BOT} ~{x}.5 {y + 1} {z}.5")
    assert lowest_health(arena, 22) == 20
    air = int(re.search(r"(-?\d+)s", arena.data(BOT, "Air"))[1])
    assert air > 200 and arena.cell()[0] == x + 6


# ---- in the ground

@pytest.mark.alone
def test_gets_stone_out_of_a_hill(bot, arena, commander, hill):
    """Over stairs, on which it comes back to the commander."""
    arena(f"tp {COMMANDER} ~0.5 {hill} -4.5 0 0", f"clear {COMMANDER}")
    before = commander.say("bring 12 cobblestone")
    answer(commander, before, "bring 12 cobblestone finished", 150)
    wait_until(lambda: "Found 12 " in arena(f"clear {COMMANDER} cobblestone 0"), 10)
    assert arena.health() == 20


@pytest.mark.alone
@pytest.mark.parametrize("fluid", ["lava", "water"])
def test_mines_beside_what_flows(bot, arena, commander, hill, fluid):
    """It is all around, some blocks away. Nothing flows out."""
    y = hill
    arena(*(f"fill ~{x} {y - 7} {z} ~{to_x} {y - 6} {to_z} {fluid}" for x, z, to_x, to_z in (
        (-4, -4, 4, -4), (4, -4, 4, 4), (-4, 4, 4, 4), (-4, -4, -4, 4))))
    before = commander.say("debug get 25 cobblestone")
    ends = "finished", "I have"
    wait_until(lambda: any(name == BOT and any(e in m for e in ends) for name, m in commander.chat[before:]), 180)
    time.sleep(1)
    assert arena.health() == 20 and held(arena, "cobblestone") > 5
    everything = f"~-9 {FLOOR} -9 ~9 {y - 1} 9"
    count = int(re.search(r"(\d+)", arena(f"fill {everything} glass replace {fluid}").replace("Successfully", ""))[1])
    assert count == 64  # 32 in each layer, all of them sources


@pytest.mark.alone
def test_leaves_a_sign_and_diamonds(bot, arena, commander, hill):
    """The sign is where the first step to the east would go, the diamonds are in the one to the west, and a wooden
    pickaxe does not get them."""
    y = hill
    arena(f"setblock ~2 {y + 1} 0 oak_planks", f"setblock ~1 {y + 1} 0 oak_wall_sign[facing=west]",
          f"setblock ~-1 {y - 1} 0 diamond_ore")
    ask(commander, "debug get 5 cobblestone", timeout=90)
    assert held(arena, "cobblestone") >= 5
    for x, place, name in ((1, y + 1, "oak_wall_sign"), (2, y + 1, "oak_planks"), (-1, y - 1, "diamond_ore")):
        assert "Test passed" in arena(f"execute if block ~{x} {place} 0 {name}"), name


@pytest.mark.alone
def test_does_not_climb_after_ore_into_a_shaft(bot, arena, commander, hill):
    y = hill
    arena(f"fill ~1 {y - 3} 0 ~1 {y - 2} 0 air", f"setblock ~1 {y - 1} 0 coal_ore",
          f"tp {COMMANDER} ~0.5 {y} -4.5 0 0")
    before = commander.say("debug get 1 coal")
    ends = "finished", "I have"
    wait_until(lambda: any(name == BOT and any(e in m for e in ends) for name, m in commander.chat[before:]), 180)
    commander.say("follow")
    wait_until(lambda: arena.cell()[1] == y, 60, "the bot has come up again")


def ends_and_comes_up(arena, commander, line, y):
    before = commander.say(line)
    ends = "finished", "I have"
    wait_until(lambda: any(name == BOT and any(e in m for e in ends) for name, m in commander.chat[before:]), 180)
    commander.say("follow")
    wait_until(lambda: arena.cell()[1] >= y, 60, "the bot has come up again")


@pytest.mark.alone
def test_comes_up_after_it_starts_on_mud(bot, arena, commander, hill):
    """Mud is lower than a block, so the first step must not be as deep as the others."""
    y = hill
    arena(f"setblock ~0 {y - 1} 0 mud", f"setblock ~1 {y - 2} 0 stone", f"tp {COMMANDER} ~0.5 {y} -4.5 0 0")
    ends_and_comes_up(arena, commander, "debug get 1 cobblestone", y)
    assert held(arena, "cobblestone") >= 1


@pytest.mark.alone
def test_comes_up_after_two_orders(bot, arena, commander, hill):
    """The first one ends under the ground, where only its own stairs are left to dig."""
    y = hill
    arena(*(f"setblock ~{x} {y - 3} {z} bedrock" for x, z in ((4, 0), (3, 1), (3, -1))),
          f"tp {COMMANDER} ~0.5 {y} -4.5 0 0")
    before = commander.say("debug get 1 coal")
    answer(commander, before, "I have", 180)
    assert arena.cell()[1] < y
    ends_and_comes_up(arena, commander, "debug get 1 coal", y)


@pytest.mark.alone
def test_comes_up_out_of_a_pit(bot, arena, commander, hill):
    """One step leads out of it, and the bot has not come there by mining."""
    y = hill
    arena(f"fill ~0 {y - 2} 0 ~0 {y - 1} 0 air", f"setblock ~1 {y - 1} 0 air", f"tp {BOT} ~0.5 {y - 2} 0.5",
          f"tp {COMMANDER} ~0.5 {y} -4.5 0 0")
    bot.teleports += 1
    time.sleep(0.5)
    ends_and_comes_up(arena, commander, "debug get 1 cobblestone", y)
    assert held(arena, "cobblestone") >= 1


@pytest.mark.alone
def test_leaves_the_leaves_that_hold_water(bot, arena, commander):
    """They are between the bot and the ore. Water would run down from them."""
    y = FLOOR
    arena(f"setblock ~3 {y} 0 coal_ore", f"setblock ~1 {y + 1} 1 oak_log",
          f"setblock ~1 {y + 1} 0 oak_leaves[persistent=false,distance=1,waterlogged=true]",
          f"give {BOT} wooden_pickaxe")
    ask(commander, "debug get 1 coal", timeout=60)
    assert "Test passed" in arena(f"execute if block ~1 {y + 1} 0 oak_leaves[waterlogged=true]")
    assert "Test passed" in arena(f"execute if block ~1 {y} 0 air")


@pytest.mark.alone
def test_leaves_the_stone_under_a_stripped_log(bot, arena, commander):
    y = FLOOR
    arena(f"setblock ~3 {y} 0 stone", f"setblock ~3 {y + 1} 0 stripped_oak_log", f"setblock ~0 {y} 6 stone",
          f"give {BOT} wooden_pickaxe")
    ask(commander, "debug get 1 cobblestone", timeout=60)
    assert "Test passed" in arena(f"execute if block ~3 {y} 0 stone")
    assert "Test passed" in arena(f"execute if block ~0 {y} 6 air")


@pytest.mark.alone
def test_gets_coal_from_a_wall(bot, arena, commander):
    y = FLOOR
    arena(f"fill ~5 {y} 3 ~8 {y + 3} 6 stone", f"fill ~5 {y + 1} 4 ~5 {y + 2} 5 coal_ore",
          f"give {BOT} wooden_pickaxe")
    ask(commander, "debug get 3 coal", timeout=60)
    assert held(arena, "coal") in (3, 4) and held(arena, "cobblestone") == 0


# ---- a hut for the night

@pytest.mark.alone
@pytest.mark.parametrize("place", ["open", "tree"])
def test_takes_shelter_for_the_night(bot, arena, commander, night, place):
    """Without a weapon among monsters. In the morning it takes its blocks with it."""
    y = FLOOR
    arena(f"clear {BOT}", f"give {BOT} oak_planks 12")
    if place == "tree":
        arena(f"fill ~4 {y} 0 ~4 {y + 4} 0 oak_log")
    ask(commander, "debug shelter", timeout=60)
    assert held(arena, "oak_planks") == (2 if place == "open" else 5)
    cell, health = arena.cell(), arena.health()
    for name, x, z in (("zombie", 7.5, 0.5), ("skeleton", -6.5, 6.5), ("spider", 0.5, 7.5), ("creeper", 5.5, -6.5)):
        arena(f"summon {name} ~{x} {y} {z} {{PersistenceRequired:1b,Tags:[mob]}}")
    time.sleep(20)
    assert arena.health() >= health and mobs_of(arena) == 4 and arena.cell() == cell
    arena("kill @e[tag=mob]", "time set noon")
    wait_until(lambda: held(arena, "oak_planks") == 12, 60, "the bot has its blocks back")


@pytest.mark.alone
def test_leaves_its_hut_for_an_order(bot, arena, commander, night):
    """The order does not need a step. What somebody else has placed there stays."""
    arena(f"clear {BOT}", f"give {BOT} oak_planks 12", f"give {BOT} stick")
    ask(commander, "debug shelter", timeout=60)
    x, y, z = arena.cell()
    arena(f"setblock ~{x + 1} {y} {z} air", f"setblock ~{x + 1} {y} {z} dirt")
    ask(commander, "debug inventoryselect stick", timeout=60)
    assert held(arena, "oak_planks") == 11
    assert "Test passed" in arena(f"execute if block ~{x + 1} {y} {z} dirt")


@pytest.mark.alone
def test_comes_out_of_its_hut_after_a_new_connection(bot, arena, commander, night):
    """It still knows which blocks are its own. Until the morning it stays in."""
    arena(f"clear {BOT}", f"give {BOT} oak_planks 12")
    ask(commander, "debug shelter", timeout=60)
    cell = arena.cell()
    arena(f"kick {BOT} restart")
    wait_until(lambda: BOT not in arena.players())
    wait_until(lambda: BOT in arena.players())
    time.sleep(5)
    bot.teleports = bot.count("received location")
    assert arena.cell() == cell and held(arena, "oak_planks") == 2
    arena("time set noon")
    wait_until(lambda: held(arena, "oak_planks") == 12, 60, "the bot has its blocks back")


@pytest.mark.alone
def test_takes_the_rest_of_an_open_hut_at_night(bot, arena, commander, night):
    """The order ends while the bot opens the hut for it."""
    arena(f"clear {BOT}", f"give {BOT} oak_planks 12", f"give {BOT} stick")
    ask(commander, "debug shelter", timeout=60)
    x, y, z = arena.cell()
    commander.say("debug inventoryselect stick")
    wait_until(lambda: "Test passed" in arena(f"execute if block ~{x} {y + 2} {z} air"), 60, "the roof is open")
    commander.say("stop")
    wait_until(lambda: held(arena, "oak_planks") == 12, 90, "the bot has its blocks back")


def test_gets_out_of_a_hut_that_it_does_not_remember(bot, arena, commander):
    """The program was started again. It knows neither that it has built this nor when."""
    y = FLOOR
    arena.sign(0, y, 9, "waypoint", BASE)
    time.sleep(1)  # it sees the sign, because it does not go to one that it has never seen
    arena(f"clear {BOT}", f"fill ~-1 {y} -1 ~1 {y + 2} 1 oak_planks", f"fill ~ {y} 0 ~ {y + 1} 0 air")
    time.sleep(1)
    go(arena, commander, 0, y, 9)


@pytest.mark.alone
def test_takes_shelter_on_an_island_in_a_swamp(bot, arena, commander, night):
    """The walls stand in the water, and nothing comes in under them."""
    y = FLOOR
    arena(f"clear {BOT}", f"give {BOT} oak_planks 20", f"setblock ~ {y - 1} 0 clay",
          f"fill ~-6 {y - 1} -6 ~6 {y - 1} 6 water replace grass_block", f"setblock ~1 {y} 0 lily_pad")
    ask(commander, "debug shelter", timeout=60)
    assert is_closed_in(arena)
    arena("time set noon")
    wait_until(lambda: held(arena, "oak_planks") == 20, 90, "the bot has its blocks back")


# ---- alone

@pytest.fixture
def morning(arena):
    arena("time set 0")
    yield
    arena("time set noon")


@pytest.mark.alone
def test_lives_alone(bot, arena, commander, morning):
    """It has nothing, and nobody tells it what to do next. At night it is in its hut or its bed."""
    arena(f"clear {BOT}")
    grow(arena, (8, 6), (-7, 7), (2, 13), kind="birch")
    commander.say("live")
    wait_until(lambda: held(arena, "wooden_sword") and held(arena, "wooden_axe"), 150, "the bot has its tools")
    wait_until(lambda: held(arena, "birch_planks") + 4 * held(arena, "birch_log") >= 10, 90, "and wood for a hut")
    assert bot.count("next: craft crafting_table") == 1, "it has used the same one again"
    arena("time set 13500")
    wait_until(lambda: "closed in at" in bot.log, 90, "it is in its hut")  # in a treetop leaves can be the walls
    assert is_closed_in(arena)


@pytest.mark.alone
def test_works_under_the_ground_at_night(bot, arena, commander, hill):
    """It has all for a night in bed. But the night changes nothing in its mine, so it digs on there, day and night."""
    arena(f"clear {BOT}", *(f"give {BOT} {item}" for item in (
        "white_bed", "cooked_beef 20", "oak_planks 32", "dirt 24", "stone_pickaxe 2", "stone_sword", "stone_axe",
        "torch 32")))
    arena(f"fill ~-1 {FLOOR + 1} -1 ~1 {FLOOR + 2} 1 air", f"tp {COMMANDER} ~0.5 {hill} -4.5 0 0",
          f"tp {BOT} ~0.5 {FLOOR + 1} 0.5", "time set midnight")
    bot.teleports += 1
    commander.say("live")
    for count in (8, 30):  # more than an answer to the first look
        wait_until(lambda count=count: held(arena, "cobblestone") >= count, 90, f"it has {count} cobblestone")
        assert not is_closed_in(arena) and not bot.count("sleep in the bed")
        assert arena.cell()[1] < hill - 2, "it is still under the ground"
    assert arena.health() == 20 and "goroutine " not in bot.log


@pytest.mark.alone
def test_looks_for_iron_under_the_ground_at_night(arena, commander, morning, tmp_path):
    """It is in a hole in the rock, at a height where there is much iron, and sees no ore. On each side there is
    iron some blocks away, which shows itself only to who digs a level tunnel there. A torch gives light for 13 blocks,
    and the tunnel is longer."""
    y = 16
    arena(f"fill ~-20 {y - 8} -20 ~20 {y + 8} 20 stone", f"fill ~-1 {y} -1 ~1 {y + 1} 1 air",
          *(f"fill ~{x} {y} {z} ~{to_x} {y + 1} {to_z} iron_ore" for x, z, to_x, to_z in (
              (17, 1, 17, 2), (17, -2, 17, -1), (-17, 1, -17, 2), (-17, -2, -17, -1),
              (1, 17, 2, 17), (-2, 17, -1, 17), (1, -17, 2, -17), (-2, -17, -1, -17))), "time set midnight")
    options = "--idle", "--memory", str(tmp_path)
    bot = join(arena, y=y, options=options)  # not before, or it would remember air where the stone is
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 32", "oak_log 32", "dirt 24", "iron_pickaxe", "iron_sword",
            "iron_axe", "torch 16", "cobblestone 64", "furnace", "crafting_table", "coal 32")))
        commander.say("live")
        wait_until(lambda: held(arena, "raw_iron") + held(arena, "iron_ingot") >= 4, 150, "it has found the iron")
        assert "next: look under the ground for raw_iron" in bot.log
        assert arena.cell()[1] in (y - 1, y, y + 1), "the tunnel is level"
        assert held(arena, "torch") < 16, "there is light in it"
        assert not is_closed_in(arena) and arena.health() == 20
        assert bot.count("received location") == bot.teleports, "the server corrected the position"
    finally:
        print(bot.log)
        bot.stop()
        arena(f"fill ~-20 {y - 8} -20 ~20 {y + 8} 20 air strict")  # the next test clears only the ground
    file, = tmp_path.glob("*.json")
    levels = json.loads(file.read_text())["levels"]["overworld"]
    assert sum(level["ore"] for level in levels) >= 4, levels


@pytest.mark.alone
def test_digs_for_diamonds_at_night(arena, commander, morning, tmp_path):
    """It has all of iron and is in its mine, where it once waited for the whole night. It goes down to the height right
    above the lava lakes, finds the diamonds that are hidden there, and makes its pickaxe and its sword of them."""
    y, deep = -45, -53
    arena(f"fill ~-20 {FLOOR} -20 ~20 {FLOOR + 18} 20 stone", f"fill ~-1 {y} -1 ~1 {y + 1} 1 air",
          *(f"fill ~{x} {deep} {z} ~{to_x} {deep + 1} {to_z} deepslate_diamond_ore" for x, z, to_x, to_z in (
              (15, -15, 15, 15), (-15, -15, -15, 15), (-15, 15, 15, 15), (-15, -15, 15, -15))), "time set midnight")
    bot = join(arena, y=y, options=("--idle", "--memory", str(tmp_path)))
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 32", "oak_log 32", "dirt 24", "iron_pickaxe", "iron_sword",
            "iron_axe", "iron_helmet", "iron_chestplate", "iron_leggings", "iron_boots", "shield", "iron_ingot 3",
            "stick 8", "torch 16", "cobblestone 64", "furnace", "crafting_table", "coal 32")))
        commander.say("live")
        wait_until(lambda: held(arena, "diamond_pickaxe"), 240, lambda: f"it is at {arena.cell()}")
        assert "next: look under the ground for diamond 3" in bot.log
        assert abs(arena.cell()[1] - deep) <= 1, "it has found them where it was to dig"
        wait_until(lambda: held(arena, "diamond_sword"), 120, "the sword comes next")
        assert not is_closed_in(arena) and arena.health() == 20 and not bot.count("I am dead")
        assert bot.count("received location") == bot.teleports, "the server corrected the position"
    finally:
        print(bot.log)
        bot.stop()
        arena(f"fill ~-20 {FLOOR} -20 ~20 {FLOOR + 18} 20 air strict")  # the next test clears only the ground
    file, = tmp_path.glob("*.json")
    heights = {level["from"][1] for level in json.loads(file.read_text())["levels"]["overworld"]}
    assert heights == {deep}, "one aim, no going up and down"


@pytest.mark.alone
def test_takes_the_ore_out_of_the_floor(arena, commander, morning, tmp_path):
    """A vein of two by three blocks goes down from the floor of a narrow tunnel, and lava is under it. A player digs it
    from the edge, jumps in, and comes up with stones under his feet. Before, the bot left it there."""
    y = 16
    arena(f"fill ~-20 {y - 8} -20 ~20 {y + 8} 20 stone", f"fill ~0 {y} -1 ~0 {y + 1} 6 air",
          f"fill ~0 {y - 3} 2 ~0 {y - 1} 3 iron_ore", f"setblock ~0 {y - 5} 2 lava", "time set midnight")
    bot = join(arena, y=y, options=("--idle", "--memory", str(tmp_path)))
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 32", "oak_log 32", "dirt 24", "iron_pickaxe", "iron_sword",
            "iron_axe", "torch 16", "cobblestone 64", "furnace", "crafting_table", "coal 32")))
        commander.say("live")
        wait_until(lambda: held(arena, "raw_iron") + held(arena, "iron_ingot") >= 6, 90, "it has the iron")
        def has_floor(z):  # one block lower is a step that it gets down and up
            return any("Test passed" in arena(f"execute unless block ~0 {floor} {z} air") for floor in (y - 1, y - 2))
        wait_until(lambda: has_floor(2) and has_floor(3), 15, "there is a floor again")
        assert arena.health() == 20 and "I am dead" not in bot.log
        assert bot.count("received location") == bot.teleports, "the server corrected the position"
    finally:
        print(bot.log)
        bot.stop()
        arena(f"fill ~-20 {y - 8} -20 ~20 {y + 8} 20 air strict")
    file, = tmp_path.glob("*.json")
    assert len(json.loads(file.read_text())["laid"]["overworld"]) >= 3, "it has placed them under its feet"


@pytest.mark.alone
def test_makes_armor_of_its_iron_before_it_goes_for_more(arena, commander, morning):
    """It is in the rock at night, without armor and without food, and sees iron at the end of a dark tunnel. What it
    carries is enough for a chestplate, and to wait for that costs less than to go there as it is."""
    y = 16
    arena(f"fill ~-20 {y - 8} -20 ~20 {y + 8} 20 stone", f"fill ~-2 {y} -2 ~2 {y + 2} 2 air",
          f"fill ~3 {y} 0 ~14 {y + 1} 0 air", f"fill ~15 {y} 0 ~15 {y + 1} 1 iron_ore", "time set midnight")
    bot = join(arena, y=y)
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "oak_planks 32", "oak_log 32", "dirt 24", "iron_pickaxe", "iron_sword", "iron_axe", "shield", "torch 16",
            "cobblestone 64", "furnace", "crafting_table", "coal 32", "raw_iron 8")))
        commander.say("live")
        bot.wait_for("next: smelt at my furnace iron_ingot 8", 30)
        wait_until(lambda: "chestplate" in arena.data(BOT, "equipment.chest"), 150, "it wears its chestplate")
        bot.wait_for("next: get more raw_iron", 200)  # with nothing better to do it goes, or after the night
        before = bot.log[:bot.log.index("I wear iron_chestplate")]  # it can go in the same moment
        assert not re.search("next: (get more|take) raw_iron|next: look under", before)
        assert arena.health() == 20
    finally:
        print(bot.log)
        bot.stop()
        arena(f"fill ~-20 {y - 8} -20 ~20 {y + 8} 20 air strict")


@pytest.mark.alone
def test_leaves_its_way_to_the_ore_when_it_is_hurt(arena, commander, morning):
    """Hungry and with nothing to eat it does not get well again. It went on and dug for minutes with 9 health."""
    y = 16
    arena(f"fill ~-20 {y - 8} -20 ~20 {y + 8} 20 stone", f"fill ~-2 {y} -2 ~2 {y + 2} 2 air",
          f"fill ~3 {y} 0 ~18 {y + 1} 0 air", f"fill ~19 {y} 0 ~19 {y + 1} 1 iron_ore", "time set midnight")
    bot = join(arena, y=y)
    try:
        arena("difficulty easy", f"effect give {BOT} instant_health 1 5", f"effect give {BOT} hunger 60 100 true")
        wait_until(lambda: food_of(arena) < 17, 30, "it is hungry")
        arena(f"effect clear {BOT}", *(f"give {BOT} {item}" for item in (
            "oak_planks 32", "oak_log 32", "dirt 24", "stone_pickaxe", "stone_sword", "stone_axe", "torch 16",
            "cobblestone 64", "furnace", "crafting_table", "coal 32")))
        commander.say("live")
        bot.wait_for("next: get more raw_iron 8", 30)
        time.sleep(1)  # it is in the middle of its way
        arena(f"damage {BOT} 11 generic")
        bot.wait_for("left: get more raw_iron 8", 10)
        time.sleep(5)
        assert bot.count("next: get more raw_iron") == 1, "only food counts now"
        assert held(arena, "raw_iron") == 0
    finally:
        print(bot.log)
        arena("difficulty peaceful", f"effect clear {BOT}", f"effect give {BOT} saturation 1 20",
              f"effect give {BOT} instant_health 1 5")  # the next test begins with that
        bot.stop()
        arena(f"fill ~-20 {y - 8} -20 ~20 {y + 8} 20 air strict")


@pytest.mark.alone
def test_lays_a_floor_over_a_hole_in_its_tunnel(arena, commander, morning, tmp_path):
    """Like the one before, but on each side there is a deep gap of two blocks before the iron. A player lays a block
    and goes on."""
    y = 16
    bottom = y - 8
    arena(f"fill ~-20 {bottom} -20 ~20 {y + 8} 20 stone", f"fill ~-1 {y} -1 ~1 {y + 1} 1 air",
          *(f"fill ~{x} {bottom + 1} {z} ~{to_x} {y + 1} {to_z} air" for x, z, to_x, to_z in (
              (5, -6, 6, 6), (-6, -6, -5, 6), (-6, 5, 6, 6), (-6, -6, 6, -5))),
          *(f"fill ~{x} {y} {z} ~{to_x} {y + 1} {to_z} iron_ore" for x, z, to_x, to_z in (
              (12, 1, 12, 2), (12, -2, 12, -1), (-12, 1, -12, 2), (-12, -2, -12, -1),
              (1, 12, 2, 12), (-2, 12, -1, 12), (1, -12, 2, -12), (-2, -12, -1, -12))), "time set midnight")
    bot = join(arena, y=y, options=("--idle", "--memory", str(tmp_path)))
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 32", "oak_log 32", "dirt 24", "iron_pickaxe", "iron_sword",
            "iron_axe", "torch 16", "cobblestone 64", "furnace", "crafting_table", "coal 32")))
        commander.say("live")
        wait_until(lambda: held(arena, "raw_iron") + held(arena, "iron_ingot") >= 2, 150, "it has found the iron")
        assert arena.cell()[1] in (y - 1, y, y + 1), "the tunnel is level"
        assert arena.health() == 20 and "I am dead" not in bot.log
        assert bot.count("received location") == bot.teleports, "the server corrected the position"
    finally:
        print(bot.log)
        bot.stop()
        arena(f"fill ~-20 {bottom} -20 ~20 {y + 8} 20 air strict")
    file, = tmp_path.glob("*.json")
    assert len(json.loads(file.read_text())["laid"]["overworld"]) >= 2, "it has laid the floor"


@pytest.mark.alone
@pytest.mark.parametrize("room", [3, 4])
def test_runs_down_steps(arena, commander, morning, tmp_path, room):
    """16 steps in the rock, with so many blocks of room over each. With 4 the head of a
    player who runs does not hit the ceiling, and he flies over some of the steps. The server must agree with each tick.
    The upper end is a big room, otherwise the bot would be shut in there."""
    low, high, steps = 6, 22, 16
    try:
        for y in range(4, 32, 9):
            arena(f"fill ~-12 {y} -8 ~25 {y + 8} 8 stone")
        arena(f"fill ~-10 {high} -5 ~0 {high + 2} 5 air", f"fill ~{steps} {low} -1 ~{steps + 2} {low + 2} 1 air",
              *(f"fill ~{n} {high - n} 0 ~{n} {high - n + room - 1} 0 air" for n in range(1, steps + 1)))
        bot = join(arena, y=high, options=("--idle", "--memory", str(tmp_path)))
        try:
            def walk(name):
                done = f"done: go to {name} after "
                before = bot.count(done)
                commander.say(f"go {name}")
                wait_until(lambda: bot.count(done) > before, 40, lambda: f"{arena.position()}")
                return int(re.findall(done + r"(\d+) ticks", bot.log)[-1])

            commander.say("remember attic")
            bot.wait_for("this is attic now", 10)
            arena(f"tp {BOT} ~{steps + 1}.5 {low} 0.5")
            bot.teleports += 1
            time.sleep(1)
            commander.say("remember cellar")
            bot.wait_for("this is cellar now", 10)
            walk("attic")
            ways = [(walk("cellar"), walk("attic")) for _ in range(3)]
            print(f"room {room}: down and up {ways}")
            assert min(down for down, _ in ways) < {3: 170, 4: 115}[room]
            # A door at the head of the steps. It shuts that behind itself each time, and does not run away from it.
            arena(f"tp {BOT} ~-3.5 {high} 0.5")
            bot.teleports += 1
            time.sleep(1)
            commander.say("remember loft")
            bot.wait_for("this is loft now", 10)
            arena(f"fill ~0 {high} -5 ~0 {high + 2} 5 stone", f"setblock ~0 {high} 0 oak_door[facing=east,half=lower]",
                  f"setblock ~0 {high + 1} 0 oak_door[facing=east,half=upper]")
            time.sleep(1)
            for name in ("cellar", "loft"):
                walk(name)
                assert "passed" in arena(f"execute if block ~0 {high} 0 oak_door[open=false]"), name
            assert arena.health() == 20 and "I am dead" not in bot.log
            assert bot.count("received location") == bot.teleports, "the server corrected the position"
        finally:
            print(bot.log)
            bot.stop()
    finally:
        for y in range(4, 32, 9):
            arena(f"fill ~-12 {y} -8 ~25 {y + 8} 8 air strict")


@pytest.mark.alone
def test_lays_stairs_where_it_goes_again(arena, commander, morning, tmp_path):
    """It digs stairs in the rock for iron in an order, so they are bare. Then it lives alone, with its home near there,
    and fetches iron from a furnace at the lower end. It lays stairs as it walks over the steps, without having counted
    how often. Recorded for 12 steps with both level ends: up 66 ticks instead of 132, down 122 instead of 147. The
    upper end is a big room, otherwise the bot would be shut in there."""
    low, high = 6, 20
    try:
        for y in range(4, 32, 9):
            arena(f"fill ~-20 {y} -20 ~20 {y + 8} 20 stone")
        arena(f"fill ~-20 {low} -20 ~20 {low} 20 iron_ore", f"fill ~-5 {high} -5 ~5 {high + 2} 5 air")
        bot = join(arena, y=high, options=("--idle", "--memory", str(tmp_path)))
        try:
            def walk(name):
                done = f"done: go to {name} after "
                before = bot.count(done)
                time.sleep(1)  # it still slides from the last walk
                commander.say(f"go {name}")
                wait_until(lambda: bot.count(done) > before, 40, lambda: f"{arena.position()}")
                return int(re.findall(done + r"(\d+) ticks", bot.log)[-1])

            commander.say("remember attic")
            bot.wait_for("this is attic now", 10)
            arena(f"give {BOT} iron_pickaxe")
            commander.say("debug get 1 raw_iron")
            bot.wait_for("get 1 raw iron finished", 120)
            commander.say("remember cellar")
            bot.wait_for("this is cellar now", 10)
            x, y, z = (int(number // 1) for number in arena.position())
            walk("attic")
            down, up = walk("cellar"), walk("attic")
            arena(f"setblock ~{x} {y} {z + 1} furnace[facing=north]",
                  f"item replace block ~{x} {y} {z + 1} container.2 with iron_ingot 32")
            bot.stop()
            file, = tmp_path.glob("*.json")
            memory = json.loads(file.read_text())
            dimension = memory["named"]["attic"][0]
            memory["home"] = [dimension, [MIDDLE + 30, high, 0], [0, 1]]
            memory["burning"] = {"last": 0, "furnaces": [{
                "what": "iron_ingot", "count": 32, "dimension": dimension, "cell": [MIDDLE + x, y, z + 1], "ready": 0,
                "own": True}]}
            memory.setdefault("things", []).append(
                {"kind": "furnace", "at": [dimension, [MIDDLE + x, y, z + 1]], "own": True})
            file.write_text(json.dumps(memory))
            bot = Bot(options=("--idle", "--memory", str(tmp_path)))
            wait_until(lambda: BOT in arena.players(), 20, "it is there again")
            bot.teleports = 1
            arena("time set midnight", *(f"give {BOT} {item}" for item in (
                "white_bed", "cooked_beef 20", "oak_planks 32", "oak_log 32", "dirt 24", "iron_sword",
                "iron_axe", "torch 16", "cobblestone_stairs 16", "cobblestone 64",
                "furnace", "crafting_table", "coal 32",  # and what it would go down for, away from these steps
                "diamond_pickaxe", "diamond_sword", "diamond_helmet", "diamond_chestplate", "diamond_leggings",
                "diamond_boots")))
            commander.say("live")
            wait_until(lambda: bot.count("a stair at ") >= 5, 150, "it lays stairs")
            laid = 0
            while laid < bot.count("a stair at "):  # until it has done what it does on one walk
                laid = bot.count("a stair at ")
                time.sleep(4)
            commander.say("stop")
            walk("attic")
            then_down, then_up = walk("cellar"), walk("attic")
            print(f"down {down} ticks, then {then_down}; up {up}, then {then_up}")
            # A step up takes about 7 ticks with a jump and 4 over a stair. How many it lays at once differs.
            assert then_down < down and then_up <= up - 2 * laid
            assert arena.health() == 20 and "I am dead" not in bot.log
            assert bot.count("received location") == bot.teleports, "the server corrected the position"
        finally:
            print(bot.log)
            bot.stop()
        steps = re.findall(r"a stair at <(-?\d+) (-?\d+) (-?\d+)>", bot.log)
        laid = ["passed" in arena(f"execute if block {x} {y} {z} cobblestone_stairs") for x, y, z in steps]
        assert all(laid), steps
    finally:
        for y in range(4, 32, 9):
            arena(f"fill ~-20 {y} -20 ~20 {y + 8} 20 air strict")


@pytest.mark.alone
def test_lays_a_path_over_a_pond(arena, commander, morning, tmp_path):
    """There is water between it and a furnace near its home, and the way around is long. It lays a few blocks over the
    water on the first walk. The pond is two deep."""
    options = "--idle", "--memory", str(tmp_path)
    pond = f"~-3 {FLOOR - 2} -19 ~3 {FLOOR - 1} 19"
    try:
        arena(f"fill {pond} water", f"setblock ~14 {FLOOR} 0 furnace[facing=west]",
              f"item replace block ~14 {FLOOR} 0 container.2 with iron_ingot 1")
        bot = join(arena, x=-12, options=options)
        try:
            commander.say("remember attic")
            bot.wait_for("this is attic now", 10)
            bot.stop()
            file, = tmp_path.glob("*.json")
            memory = json.loads(file.read_text())
            dimension, cell = memory["named"]["attic"][0], [MIDDLE + 14, FLOOR, 0]
            memory["home"] = [dimension, [MIDDLE + 14, FLOOR, 12], [0, 1]]
            memory["things"] = [{"kind": "furnace", "at": [dimension, cell], "own": True}]
            memory["burning"] = {"last": 0, "furnaces": [{
                "what": "iron_ingot", "count": 1, "dimension": dimension, "cell": cell, "ready": 0, "own": True}]}
            file.write_text(json.dumps(memory))
            bot = Bot(options=options)
            wait_until(lambda: BOT in arena.players(), 20, "it is there again")
            arena(*(f"give {BOT} {item}" for item in (
                "iron_pickaxe", "white_bed", "cooked_beef 20", "oak_planks 32", "oak_log 32", "dirt 24", "iron_sword",
                "iron_axe", "torch 16", "cobblestone 64", "crafting_table", "coal 32")))
            commander.say("live")
            bot.wait_for("done: fetch iron_ingot", 60)
            commander.say("stop")
            assert arena.health() == 20
        finally:
            print(bot.log)
            bot.stop()
        dry = [x for x in range(-3, 4) if any(
            "passed" not in arena(f"execute if block ~{x} {FLOOR - 1} {z} water") for z in range(-9, 10))]
        assert len(dry) == 7, dry
    finally:
        arena(f"fill ~-3 {FLOOR - 2} -19 ~3 {FLOOR - 2} 19 dirt strict",
              f"fill ~-3 {FLOOR - 1} -19 ~3 {FLOOR - 1} 19 grass_block strict")


@pytest.mark.alone
@pytest.mark.parametrize("away", [12, 76])
def test_makes_stairs_at_the_table_in_its_home(arena, commander, morning, tmp_path, away):
    """It carries no table, because that stays in the house. It finds bare steps on the way to a furnace, makes stairs
    when it is at home, and lays them the next time that it goes there. So it does also as far away as the mine of
    the user is from his house."""
    options = "--memory", str(tmp_path)
    hill = [f"fill ~{away} -60 -4 ~{away + 16} -44 4 {block}" for block in ("stone", "air strict")]
    try:
        arena(hill[0], *(f"fill ~{away + n} {n - 60} 0 ~{away + n} {n - 58} 0 air" for n in range(11)),
              f"fill ~{away + 10} -50 -2 ~{away + 14} -48 2 air", f"setblock ~{away + 13} -50 0 furnace[facing=west]")
        bot = join(arena, options=options)
        try:
            def has_iron_there():
                """It is started again, and knows that iron for one piece of armor is ready in the furnace."""
                bot.stop()
                file, = tmp_path.glob("*.json")
                memory = json.loads(file.read_text())
                place = [memory["home"][0], [MIDDLE + away + 13, -50, 0]]
                memory["burning"] = {"last": 0, "furnaces": [{
                    "what": "iron_ingot", "count": 8, "dimension": place[0], "cell": place[1], "ready": 0,
                    "own": True}]}
                memory["things"] = [t for t in memory.get("things", []) if t["at"] != place]
                memory["things"].append({"kind": "furnace", "at": place, "own": True})
                file.write_text(json.dumps(memory))
                arena(f"item replace block ~{away + 13} -50 0 container.2 with iron_ingot 8")
                again = Bot(options=options)
                wait_until(lambda: BOT in arena.players(), 20, "it is there again")
                return again

            arena(*(f"give {BOT} {item}" for item in (  # the table before the planks, or it makes one of its own
                "crafting_table", "white_bed", "cooked_beef 20", "oak_planks 64", "dirt 24", "iron_pickaxe",
                "iron_sword", "iron_axe", "torch 20", "oak_log 64", "cobblestone 64", "furnace", "oak_door", "shield")))
            bot.wait_for("my home is at", 100)
            wait_until(lambda: held(arena, "crafting_table") == 0, 30, "the table is in the house")
            assert held(arena, "cobblestone_stairs") == 0
            x, y, z = arena.position()
            for at in (f"~{away - 1}.5 -60", f"~{away + 11}.5 -50"):  # it has to have seen the steps and the furnace
                arena(f"tp {BOT} {at} 0.5 -90 20")
                time.sleep(1)
            arena(f"tp {BOT} ~{x} {y} {z}")
            time.sleep(1)
            bot = has_iron_there()
            bot.wait_for("next: craft at my table cobblestone_stairs", 70)
            wait_until(lambda: held(arena, "cobblestone_stairs") >= 4, 30, "it has made stairs")
            arena(f"tp {BOT} ~{x} {y} {z}")  # far from home it has made them at a new table, and has other work there
            time.sleep(1)
            bot = has_iron_there()
            wait_until(lambda: bot.count("a stair at ") >= 4, 70, "it lays them")
            assert arena.health() == 20
        finally:
            print(bot.log)
            bot.stop()
    finally:
        arena(hill[1])


@pytest.mark.alone
def test_digs_good_stairs_at_once(arena, commander, morning, tmp_path):
    """Near its home it digs down for iron, with stone and a table. It makes stair blocks where it is, lays one on each
    step behind itself, and has its table again after that."""
    high = 30
    options = "--idle", "--memory", str(tmp_path)
    try:
        for y in range(4, 40, 9):
            arena(f"fill ~-20 {y} -20 ~20 {y + 8} 20 stone")
        arena(f"fill ~-5 {high} -5 ~5 {high + 2} 5 air")
        bot = join(arena, y=high, options=options)
        try:
            commander.say("remember attic")
            bot.wait_for("this is attic now", 10)
            bot.stop()
            file, = tmp_path.glob("*.json")
            memory = json.loads(file.read_text())
            memory["home"] = [memory["named"]["attic"][0], [MIDDLE + 30, high, 0], [0, 1]]
            file.write_text(json.dumps(memory))
            bot = Bot(options=options)
            wait_until(lambda: BOT in arena.players(), 20, "it is there again")
            arena("time set midnight", *(f"give {BOT} {item}" for item in (
                "iron_pickaxe", "white_bed", "cooked_beef 20", "oak_planks 32", "oak_log 32", "dirt 24", "iron_sword",
                "iron_axe", "torch 16", "cobblestone 64", "furnace", "crafting_table", "coal 32")))
            commander.say("live")
            wait_until(lambda: bot.count("a stair at ") >= 4, 120, "it lays stairs")
            commander.say("stop")
            time.sleep(1)
            assert held(arena, "crafting_table") == 1 and arena.health() == 20
        finally:
            print(bot.log)
            bot.stop()
        steps = re.findall(r"a stair at <(-?\d+) (-?\d+) (-?\d+)>", bot.log)
        assert all("passed" in arena(f"execute if block {x} {y} {z} cobblestone_stairs") for x, y, z in steps), steps
    finally:
        for y in range(4, 40, 9):
            arena(f"fill ~-20 {y} -20 ~20 {y + 8} 20 air strict")


@pytest.mark.alone
def test_digs_down_from_its_hut_to_work_at_night(bot, arena, commander, hill):
    """It has no pickaxe, and in its hut only its hands. Below the earth it makes one and goes on to stone. By day it is
    in the open again, with the planks of its hut."""
    arena(f"clear {BOT}", *(f"give {BOT} {item}" for item in (
        "cooked_beef 20", "oak_planks 16", "stick 8", "crafting_table", "wooden_sword", "wooden_axe")),
          "time set 13000")
    commander.say("live")
    bot.wait_for("closed in at", 60)
    wait_until(lambda: held(arena, "stone_pickaxe"), 240, "it has a pickaxe of stone")
    assert int(re.search(r"at (\d+) tick", arena("time query day"))[1]) % 24000 < 23000, "before the morning"
    assert arena.cell()[1] < hill - 1, "it is under the ground"
    wait_until(lambda: held(arena, "cobblestone") >= 8, 120, "it digs on")
    arena("time set 0")
    wait_until(lambda: arena.cell()[1] >= hill, 90, lambda: f"it comes up, it is at {arena.cell()}")
    wait_until(lambda: held(arena, "oak_planks") >= 10, 60, lambda: f"it has {held(arena, 'oak_planks')} planks")
    assert "Test passed" in arena(f"execute if entity {BOT}") and not bot.count("I am dead") and arena.health() == 20


@pytest.mark.alone
@pytest.mark.parametrize("ground", ["sand", "cave", "lava"])
def test_gets_well_through_a_night_on_bad_ground(bot, arena, commander, hill, ground):
    """Sand on the earth would keep it from digging its way out again. A high cave or lava under two or three blocks
    it does not see before it digs. It is well in the morning, in the open, and has the planks of its hut."""
    arena({"sand": f"fill ~-9 {hill - 1} -9 ~9 {hill - 1} 9 sand",
           "cave": f"fill ~-8 {hill - 13} -8 ~8 {hill - 4} 8 air",
           "lava": f"fill ~-8 {hill - 4} -8 ~8 {hill - 3} 8 lava"}[ground],
          f"clear {BOT}", *(f"give {BOT} {item}" for item in (
              "cooked_beef 20", "oak_planks 16", "stick 8", "crafting_table", "wooden_sword", "wooden_axe")),
          "time set 13000")
    commander.say("live")
    bot.wait_for("closed in at", 60)
    time.sleep(45)
    assert arena.health() == 20 and not bot.count("I am dead")
    arena("time set 0")
    wait_until(lambda: arena.cell()[1] >= hill, 90, lambda: f"it comes up, it is at {arena.cell()}")
    wait_until(lambda: held(arena, "oak_planks") >= 10, 60, lambda: f"it has {held(arena, 'oak_planks')} planks")
    assert arena.health() == 20 and not bot.count("I am dead")


@pytest.mark.alone
def test_comes_up_from_under_its_hut_for_an_order(bot, arena, commander, hill):
    arena(f"clear {BOT}", *(f"give {BOT} {item}" for item in (
        "cooked_beef 20", "oak_planks 16", "stick 8", "crafting_table", "wooden_sword", "wooden_axe")),
          f"tp {COMMANDER} ~0.5 {hill} -7.5 0 0", "time set 13000")
    commander.say("live")
    bot.wait_for("closed in at", 60)
    bot.wait_for("my hut is the lid", 60)
    time.sleep(20)
    commander.say("follow")
    wait_until(lambda: arena.cell()[1] >= hill and arena.distance(0.5, -7.5) < 3.5, 20,
               lambda: f"it is with the commander, it is at {arena.cell()}")
    assert arena.health() == 20 and not bot.count("I am dead") and bot.count("my hut stays")


def test_remembers_a_place_when_it_is_started_again(arena, commander, tmp_path):
    options = "--idle", "--memory", str(tmp_path)
    bot = join(arena, options=options)
    try:
        commander.say("remember camp")
        bot.wait_for("camp is at", 10)
        arena(f"tp {COMMANDER} ~14 {FLOOR} 0")
        commander.say("follow")
        wait_until(lambda: arena.position()[0] > 10, 20, "it comes")
    finally:
        bot.stop()
    assert "goroutine " not in bot.log
    bot = Bot(options=options)
    try:
        bot.wait_for("I remember 1 places", 10)
        wait_until(lambda: BOT in arena.players(), 20, "it is there again")
        wait_until(lambda: arena.position()[0] > 10, 10, "where it was")
        commander.say("go camp")
        wait_until(lambda: math.dist(arena.position()[::2], (0, 0)) < 3, 20, "it goes back")
        assert "goroutine " not in bot.log
    finally:
        print(bot.log)
        bot.stop()


def test_remembers_what_it_has_seen_when_it_is_started_again(arena, commander, tmp_path):
    """While it is away somebody puts a wall before one sign. The other one it has never seen."""
    options = "--idle", "--memory", str(tmp_path)
    arena.sign(9, FLOOR, 0, "waypoint", "den")
    arena(f"fill ~8 {FLOOR} 5 ~10 {FLOOR + 2} 7 stone")
    arena.sign(9, FLOOR, 6, "waypoint", "secret")
    bot = join(arena, options=options)
    try:
        time.sleep(3)  # it looks around
    finally:
        bot.stop()
    arena(f"fill ~4 {FLOOR} -5 ~4 {FLOOR + 2} 5 stone")
    bot = Bot(options=options)
    try:
        bot.wait_for("I remember what I have seen", 10)
        wait_until(lambda: BOT in arena.players(), 20, "it is there again")
        time.sleep(2)
        answer(commander, commander.say("go secret"), "cannot identify sign with name secret")
        commander.say("go den")
        wait_until(lambda: math.dist(arena.position()[::2], (9, 0)) < 2, 20, "it goes round the wall")
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_builds_a_home_and_stays_there(arena, commander, morning):
    """In the morning it leaves the house as it is, comes back to it in the evening and makes things there."""
    bot = join(arena)  # idle until it has all, or it would go away and build among the houses of earlier tests
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 64", "dirt 24", "stone_pickaxe", "stone_sword", "stone_axe",
            "torch 20", "oak_log 64", "cobblestone 64", "furnace", "crafting_table", "oak_door")))
        commander.say("live")
        bot.wait_for("my home is at", 100)
        x, y, z = map(int, re.search(r"my home is at <(-?\d+) (-?\d+) (-?\d+)>", bot.log).groups())

        def there():
            """How many of each are in the house, by what the server shows around it."""
            places = [(x + dx, y + dy, z + dz) for dx in range(-4, 5) for dz in range(-4, 5) for dy in (0, 1)]
            return {name: sum("Test passed" in arena(f"execute if block ~{a - MIDDLE} {b} {c} {name}")
                              for a, b, c in places) for name in ("white_bed", "crafting_table", "furnace", "oak_door")}
        whole = {"white_bed": 2, "crafting_table": 1, "furnace": 1, "oak_door": 2}
        assert there() == whole
        wait_until(lambda: math.dist(arena.position(), (x, y, z)) > 12, 30, "it goes on with other things")
        arena("time set 12600")
        bot.wait_for("sleep in the bed", 50)
        time.sleep(1)
        arena("time set 0")
        wait_until(lambda: math.dist(arena.position(), (x, y, z)) > 8, 30, "it leaves the house")
        assert there() == whole and held(arena, "white_bed") == 0
        arena(f"give {BOT} raw_iron 3", f"give {BOT} coal 3")
        wait_until(lambda: held(arena, "iron_ingot") == 3, 60, "it has smelted it")
        assert there() == whole and "goroutine " not in bot.log
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_builds_its_home_before_it_has_a_bed(arena, commander, morning, tmp_path):
    """There are no sheep. It builds its house all the same, lives in it at night and still knows it after a restart.
    Then sheep come, and the bed gets into the place that is free for it."""
    options = "--memory", str(tmp_path)
    bot = join(arena, options=options)
    bots = [bot]
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "cooked_beef 20", "oak_planks 64", "dirt 24", "iron_pickaxe", "iron_sword", "iron_axe", "torch 20",
            "oak_log 64", "cobblestone 64", "furnace", "crafting_table", "oak_door", "iron_chestplate",
            "iron_leggings", "iron_helmet", "iron_boots", "shield")))
        bot.wait_for("my home is at", 100)
        x, y, z = map(int, re.search(r"my home is at <(-?\d+) (-?\d+) (-?\d+)>", bot.log).groups())

        def beds():
            """How many halves of a white bed are in the house."""
            return sum("Test passed" in arena(f"execute if block ~{x + dx - MIDDLE} {y} {z + dz} white_bed")
                       for dx in range(-4, 5) for dz in range(-4, 5))
        assert beds() == held(arena, "white_bed") == 0 and "I look for" not in bot.log
        bot.stop()
        bot = Bot(options=options)
        bots.append(bot)
        bot.wait_for("LIVING] next:", 30)
        arena(f"clear {BOT} iron_pickaxe", "time set 12600")  # without one it has no work under the ground
        wait_until(lambda: math.dist(arena.position(), (x, y, z)) < 4, 60, "it is in its house for the night")
        time.sleep(20)
        assert math.dist(arena.position(), (x, y, z)) < 4 and "closed in at" not in bot.log
        arena(f"give {BOT} iron_pickaxe", "time set 0")
        arena(*(f"summon sheep ~{x - MIDDLE + dx} {y} {z + dz} {{Color:0b}}"
                for dx, dz in ((7, 0), (-7, 0), (0, 8), (8, 8))))
        bot.wait_for("my bed is in my home", 120)
        assert beds() == 2
        for one in bots:
            assert "next: build my home" not in bot.log and one.count("goroutine ") == 0 and not one.count("I am dead")
    finally:
        for one in bots:
            print(one.log)
        bot.stop()


@pytest.mark.alone
@pytest.mark.parametrize("far", [-3, 1], ids=["before its door", "in its house"])
def test_works_at_night_beside_its_home_without_a_bed(bot, arena, commander, morning, hill, far):
    """It may not dig beside its house. So it goes a few steps away for that, and comes up again in the morning."""
    arena(*(f"give {BOT} {item}" for item in (
        "cooked_beef 20", "oak_planks 64", "dirt 24", "iron_pickaxe", "iron_sword", "iron_axe", "torch 20",
        "oak_log 32", "furnace", "crafting_table", "oak_door", "iron_chestplate", "iron_leggings", "iron_helmet",
        "iron_boots", "shield")))
    commander.say("live")
    bot.wait_for("my home is at", 100)
    x, y, z = map(int, re.search(r"my home is at <(-?\d+) (-?\d+) (-?\d+)>", bot.log).groups())
    door = next((dx, dz) for dx, dz in ((1, 0), (-1, 0), (0, 1), (0, -1))
                if "Test passed" in arena(f"execute if block ~{x + dx - MIDDLE} {y} {z + dz} oak_door"))
    arena(f"tp {BOT} ~{x - MIDDLE - door[0] * far + 0.5} {y} {z - door[1] * far + 0.5}", "time set 12600")
    bot.teleports += 1
    bot.wait_for("my hut is the lid", 90)
    before = held(arena, "cobblestone")
    wait_until(lambda: held(arena, "cobblestone") >= before + 8, 90, "it digs for stone")
    assert arena.cell()[1] < hill - 1
    arena("time set 0")
    wait_until(lambda: arena.cell()[1] >= hill, 90, lambda: f"it comes up, it is at {arena.cell()}")
    assert arena.health() == 20 and not bot.count("I am dead") and not bot.count("my home needs")
    assert "Test passed" in arena(f"execute if block ~{x + door[0] - MIDDLE} {y} {z + door[1]} oak_door")


@pytest.mark.alone
def test_puts_its_old_tools_and_armor_away(arena, commander, morning):
    """It has better ones. With no slot free it needed all that it had, and stood still for a whole night."""
    bot = join(arena)
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 48", "dirt 24", "diamond_pickaxe", "diamond_sword", "iron_axe",
            "torch 20", "oak_log 32", "cobblestone 64", "furnace", "crafting_table", "oak_door", "chest",
            "diamond_helmet", "diamond_chestplate", "diamond_leggings", "diamond_boots", "shield")))
        commander.say("live")
        bot.wait_for("done: place my chest", 120)
        old = ("iron_sword", "iron_pickaxe", "stone_pickaxe", "stone_sword", "stone_axe", "iron_helmet",
               "iron_chestplate", "iron_leggings", "iron_boots")
        fill = "string 3", "wheat 12", "wheat_seeds 60", "rotten_flesh 8", "flint 2", "feather 2", "bucket", "red_bed"
        arena(*(f"give {BOT} {item}" for item in (*old, *fill)))
        bot.wait_for("done: put away", 60)
        left = {name for name in old if held(arena, name)}
        assert left == {"iron_pickaxe"}, "one pickaxe more can break"
        assert held(arena, "diamond_pickaxe") == held(arena, "diamond_sword") == 1 and "thrown away {iron" not in bot.log
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_goes_back_to_its_home_from_far_away(arena, commander, morning, tmp_path):
    """It has a house, and is farther away than it ever goes by itself. It had begun to build another one there."""
    options = "--memory", str(tmp_path)
    bot = join(arena, options=options)
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 64", "dirt 24", "iron_pickaxe", "iron_sword", "iron_axe",
            "torch 20", "oak_log 64", "cobblestone 64", "furnace", "crafting_table", "oak_door", "iron_chestplate",
            "iron_leggings", "iron_helmet", "iron_boots", "shield")))
        bot.wait_for("my home is at", 100)
        x, _, z = map(int, re.search(r"my home is at <(-?\d+) (-?\d+) (-?\d+)>", bot.log).groups())
        time.sleep(3)
        arena(f"give {BOT} white_bed", f"give {BOT} oak_door", f"give {BOT} furnace", f"give {BOT} crafting_table",
              f"give {BOT} oak_planks 64", f"tp {BOT} ~ -60 460")
        time.sleep(0.5)
        arena("fill ~-14 -60 446 ~14 -50 474 air")  # the house of a bot that did not go back
        bot.stop()
        file, = tmp_path.glob("*.json")
        memory = json.loads(file.read_text())  # as if it had walked there
        points = [[x, -60, far] for far in range(z + 4, 462, 8)]
        links = [[n, n + 1] for n in range(len(points) - 1)]
        memory["trails"] = {memory["home"][0]: {"points": points, "links": links}}
        file.write_text(json.dumps(memory))
        bot = Bot(options=options)
        bot.wait_for("next: go home", 30)
        wait_until(lambda: math.dist(arena.position()[::2], (x - MIDDLE, z)) < 300, 60, "it is on its way")
        assert "next: build my home" not in bot.log
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_uses_a_chest_at_home(arena, commander, morning):
    """It puts away what it does not need to carry, and gets it from there when it needs it."""
    bot = join(arena, options=())
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 64", "dirt 24", "iron_pickaxe", "iron_sword", "iron_axe",
            "torch 20", "oak_log 64", "cobblestone 64", "furnace", "crafting_table", "oak_door", "iron_chestplate",
            "iron_leggings", "iron_helmet", "iron_boots")))
        bot.wait_for("my home is at", 100)
        arena(f"give {BOT} cobblestone 576", f"give {BOT} granite 5")
        bot.wait_for("thrown away {", 60)  # what is more than it ever takes for its stock
        assert held(arena, "chest") == held(arena, "granite") == 0 and 60 <= held(arena, "cobblestone") <= 64
        x, y, z = map(int, re.search(r"put away .* in the chest at <(-?\d+) (-?\d+) (-?\d+)>", bot.log).groups())
        there = arena(f"data get block ~{x - MIDDLE} {y} {z} Items")
        assert "granite" in there and there.count("cobblestone") == 4, there
        arena(f"clear {BOT} cobblestone")
        wait_until(lambda: held(arena, "cobblestone") == 64, 60, "it takes them out again")
        assert bot.count("next: take out cobblestone 64") == 1 and "goroutine " not in bot.log
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_counts_both_kinds_of_stone_together(bot, arena, commander, morning):
    """More than half of its stone is gone, and it wants only what is missing. It cannot dig here, so near to the
    bottom of the world."""
    arena(*(f"give {BOT} {item}" for item in (
        "white_bed", "cooked_beef 20", "oak_planks 64", "dirt 24", "iron_pickaxe", "iron_sword", "iron_axe",
        "torch 20", "oak_log 64", "cobblestone 40", "cobbled_deepslate 24", "furnace", "crafting_table", "oak_door",
        "iron_chestplate", "iron_leggings", "iron_helmet", "iron_boots")))
    commander.say("live")
    bot.wait_for("my home is at", 100)
    arena(f"clear {BOT} cobbled_deepslate 12", f"clear {BOT} cobblestone 24")
    bot.wait_for("next: get more cobblestone", 60)
    assert "next: get more cobblestone 36," in bot.log
    assert held(arena, "cobblestone") == 16 and held(arena, "cobbled_deepslate") == 12


@pytest.mark.alone
def test_makes_room_in_its_bag_without_a_home(arena, commander, morning):
    """No slot is free for the table that it needs to build one. What it needs the least goes, and nothing precious."""
    bot = join(arena, options=())
    try:
        bag = ["oak_planks 64", "white_bed 1", "furnace 1", "oak_log 32", "torch 20", "cobblestone 64",
               "cooked_beef 20", "iron_pickaxe 1", "iron_sword 1", "iron_axe 1", "dirt 24", "oak_door 1",
               "stick 4", "diamond 1", "granite 7", "andesite 8", "diorite 19", "tuff 3", "gunpowder 2",
               "redstone 5", "wheat_seeds 1", "string 2", "feather 1", "bone 3", "arrow 4", "egg 1",
               "leather 1", "flint 2", "raw_copper 9", "lapis_lazuli 3", "white_banner 1", "sand 5", "gravel 6",
               "clay_ball 4", "ink_sac 1", "sugar 2"]
        slots = [f"hotbar.{n}" for n in range(9)] + [f"inventory.{n}" for n in range(27)]
        assert len(bag) == len(slots)
        arena(*(f"item replace entity {BOT} {slot} with {item}" for slot, item in zip(slots, bag, strict=True)))
        bot.wait_for("to have room", 60)
        bot.wait_for("my home is at", 150)
        assert held(arena, "diamond") == 1
        thrown = re.search(r"thrown away \{(.*)\} to have room", bot.log)[1]
        assert "diamond" not in thrown and thrown.count(":") == 3, thrown
        for name in re.findall(r"(\w+):", thrown):  # it has not walked over them
            assert held(arena, name) == 0, (name, thrown)
        assert "I have no room for crafting_table" not in bot.log.split("to have room", 1)[1]
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_goes_back_and_repairs_its_home(arena, commander, morning):
    """It is some way off when parts of its home are gone. It builds no second one there."""
    bot = join(arena, options=())
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 64", "dirt 24", "iron_pickaxe", "iron_sword", "iron_axe",
            "torch 20", "oak_log 64", "cobblestone 64", "furnace 2", "crafting_table 2", "oak_door 2",
            "iron_chestplate", "iron_leggings", "iron_helmet", "iron_boots")))
        bot.wait_for("my home is at", 100)
        home = r"my home is at <(-?\d+) (-?\d+) (-?\d+)>"
        x, y, z = map(int, re.search(home, bot.log).groups())
        arena(f"tp {BOT} ~{x - MIDDLE + 40} {y} {z}")
        for block in ("crafting_table", "furnace", "oak_door"):
            arena(f"fill ~{x - MIDDLE - 5} {y} {z - 5} ~{x - MIDDLE + 5} {y + 3} {z + 5} air replace {block}")
        wait_until(lambda: bot.count("my home is at") == 2, 120, "it has a whole home again")
        assert {tuple(map(int, at)) for at in re.findall(home, bot.log)} == {(x, y, z)}
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
@pytest.mark.parametrize("thing", ["crafting_table", "white_bed[part=foot]"])
def test_repairs_its_home_behind_the_furniture(arena, commander, morning, thing):
    """The walls and the roof around the table or the bed are gone. Some it can place only from outside, and it builds
    no second home. On its bed its head is in the cell of the roof, where the server places nothing."""
    bot = join(arena, options=())
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 64", "dirt 24", "iron_pickaxe", "iron_sword", "iron_axe",
            "torch 20", "oak_log 64", "cobblestone 64", "furnace", "crafting_table", "oak_door", "iron_chestplate",
            "iron_leggings", "iron_helmet", "iron_boots")))
        bot.wait_for("my home is at", 100)
        home = r"my home is at <(-?\d+) (-?\d+) (-?\d+)>"
        x, y, z = map(int, re.search(home, bot.log).groups())
        a, c = next((a, c) for a in range(x - 4, x + 5) for c in range(z - 4, z + 5)
                    if "Test passed" in arena(f"execute if block ~{a - MIDDLE} {y} {c} {thing}"))
        gone = arena(f"fill ~{a - MIDDLE - 1} {y} {c - 1} ~{a - MIDDLE + 1} {y + 2} {c + 1} air replace oak_planks")
        assert int(re.search(r"(\d+) block", gone)[1]) >= 6, gone
        if "bed" in thing:
            arena(f"tp {BOT} ~{a - MIDDLE + 0.5} {y + 0.5625} {c + 0.5}")
        wait_until(lambda: bot.count("my home is at") == 2, 120, "it has a whole home again")
        assert {tuple(map(int, at)) for at in re.findall(home, bot.log)} == {(x, y, z)}
        assert "no home at" not in bot.log
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_comes_back_to_its_home_after_a_death(arena, commander, morning):
    """It has never slept in its new home. It clicks on the bed there by day, so a death does not take it far away."""
    bot = join(arena, options=())
    try:
        arena(f"spawnpoint {BOT} ~-14 {FLOOR} ~14", *(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 64", "dirt 24", "iron_pickaxe", "iron_sword", "iron_axe",
            "torch 20", "oak_log 64", "cobblestone 64", "furnace", "crafting_table", "oak_door", "iron_chestplate",
            "iron_leggings", "iron_helmet", "iron_boots")))
        home = r"my home is at <(-?\d+) (-?\d+) (-?\d+)>"
        bot.wait_for("my home is at", 100)
        bot.wait_for("after a death I come back to", 60)
        assert "server: block.minecraft.set_spawn" in bot.log
        x, y, z = map(int, re.search(home, bot.log).groups())
        count = bot.count("received location")
        arena(f"kill {BOT}")
        wait_until(lambda: bot.count("received location") > count, 30, "it comes back")
        at = [float(n) for n in re.findall(r"received location <(\S+) (\S+) (\S+)>", bot.log)[-1]]
        assert max(abs(at[0] - x), abs(at[2] - z)) < 6 and abs(at[1] - y) < 3, (at, x, y, z)
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_makes_room_in_a_full_chest(arena, commander, morning):
    """The chest is full of stone. What is worth more goes in, and the stone that is too much ends outside."""
    bot = join(arena, options=())
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 64", "dirt 24", "iron_pickaxe", "iron_sword", "iron_axe",
            "torch 20", "oak_log 64", "cobblestone 64", "furnace", "crafting_table", "oak_door", "iron_chestplate",
            "iron_leggings", "iron_helmet", "iron_boots")))
        bot.wait_for("my home is at", 100)
        arena(f"give {BOT} granite 576", f"give {BOT} leather 5")
        bot.wait_for("put away {", 60)
        bot.wait_for("thrown away {", 20)
        x, y, z = map(int, re.search(r"put away .* in the chest at <(-?\d+) (-?\d+) (-?\d+)>", bot.log).groups())
        chest = f"~{x - MIDDLE} {y} {z}"
        arena(*(f"item replace block {chest} container.{slot} with cobblestone 64" for slot in range(27)))
        count = bot.count("put away {")
        arena(f"give {BOT} diorite 384", f"give {BOT} raw_copper 7")
        wait_until(lambda: bot.count("put away {") > count, 60, "it puts them away")
        wait_until(lambda: bot.count("thrown away {") == 2, 20, "it throws the rest away")
        there = arena(f"data get block {chest} Items")
        assert "raw_copper" in there and there.count("cobblestone") < 20, there  # as much as it can carry at once
        time.sleep(4)  # it may walk over some of them again, but not over most
        assert held(arena, "raw_copper") == 0 and held(arena, "cobblestone") + held(arena, "diorite") <= 640
        assert "my chest is full" not in bot.log
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_walks_around_what_it_has_thrown_into_a_pond(arena, commander, morning):
    """It floats to the bank. The bot took all of it up again on its next way."""
    bot = join(arena, options=())
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 64", "dirt 24", "iron_pickaxe", "iron_sword", "iron_axe",
            "torch 20", "oak_log 64", "cobblestone 64", "furnace", "crafting_table", "oak_door", "iron_chestplate",
            "iron_leggings", "iron_helmet", "iron_boots")))
        bot.wait_for("my home is at", 100)
        arena(f"give {BOT} granite 576", f"give {BOT} leather 5")
        bot.wait_for("thrown away {", 60)
        x, _, _ = arena.position()
        arena("kill @e[type=item]")
        x = math.floor(x)
        for z in -5, 3:  # to both sides of where it throws, and its way goes along them
            arena(f"fill ~{x} {FLOOR - 1} {z} ~{x} {FLOOR - 1} {z + 2} water")
        arena(f"give {BOT} diorite 448")
        wait_until(lambda: bot.count("thrown away {") == 2, 60, "it throws the other stone away")
        time.sleep(4)
        for z in -14, 14:
            arena(f"tp {COMMANDER} ~{x}.5 {FLOOR} {z}.5")
            commander.say("follow")
            wait_until(lambda z=z: arena.distance(x + 0.5, z + 0.5) < 4, 40, "it comes")
        assert held(arena, "diorite") == 0
    finally:
        print(bot.log)
        bot.stop()
        arena(f"fill ~-12 {FLOOR - 1} -12 ~12 {FLOOR - 1} 12 grass_block replace water")


@pytest.mark.alone
def test_makes_room_in_a_chest_with_all_kinds_of_stone(arena, commander, morning):
    """There is not too much of any of them, but together they leave no room for what is worth more."""
    bot = join(arena, options=())
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 64", "dirt 24", "iron_pickaxe", "iron_sword", "iron_axe",
            "torch 20", "oak_log 64", "cobblestone 64", "furnace", "crafting_table", "oak_door", "iron_chestplate",
            "iron_leggings", "iron_helmet", "iron_boots")))
        bot.wait_for("my home is at", 100)
        arena(f"give {BOT} granite 576", f"give {BOT} leather 5")
        bot.wait_for("thrown away {", 60)
        x, y, z = map(int, re.search(r"put away .* in the chest at <(-?\d+) (-?\d+) (-?\d+)>", bot.log).groups())
        chest = f"~{x - MIDDLE} {y} {z}"
        stones = ["cobblestone"] * 4 + ["andesite", "cobbled_deepslate", "diorite", "granite"] * 2 + ["dirt"]
        trifles = ["arrow", "feather", "leather", "bone", "bow", "egg", "acacia_door", "black_wool", "white_wool",
                   "oak_sapling", "acacia_sapling", "white_banner", "string", "gunpowder"]
        arena(*(f"item replace block {chest} container.{slot} with {name} {64 if slot < len(stones) else 1}"
                for slot, name in enumerate(stones + trifles)))
        count = bot.count("put away {")
        arena(f"give {BOT} diorite 384", f"give {BOT} raw_copper 7")
        wait_until(lambda: bot.count("put away {") > count, 60, "it puts them away")
        wait_until(lambda: bot.count("thrown away {") == 2, 20, "it throws the rest away")
        there = arena(f"data get block {chest} Items")
        assert "raw_copper" in there and there.count("cobblestone") == 4 and "minecraft:dirt" in there, there
        assert sum(there.count(f"minecraft:{name}") for name in trifles) == len(trifles), there
        assert sum(there.count(name) for name in ("andesite", "cobbled_deepslate", "diorite", "granite")) == 1, there
        assert "my chest is full" not in bot.log
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_uses_another_chest_when_that_at_home_is_full(arena, commander, morning, tmp_path):
    """It remembers a second, larger one. What has no room at home goes there, and it gets things from there."""
    options = "--memory", str(tmp_path)
    bot = join(arena, options=options)
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 64", "dirt 24", "iron_pickaxe", "iron_sword", "iron_axe",
            "torch 20", "oak_log 64", "cobblestone 64", "furnace", "crafting_table", "oak_door", "iron_chestplate",
            "iron_leggings", "iron_helmet", "iron_boots")))
        bot.wait_for("my home is at", 100)
        arena(f"give {BOT} granite 576", f"give {BOT} leather 5")
        bot.wait_for("thrown away {", 60)
        x, y, z = map(int, re.search(r"put away .* in the chest at <(-?\d+) (-?\d+) (-?\d+)>", bot.log).groups())
    finally:
        print(bot.log)
        bot.stop()
    file, = tmp_path.glob("*.json")
    memory = json.loads(file.read_text())
    dimension = memory["home"][0]
    own = {thing["kind"]: thing for thing in memory["things"] if thing["own"]}
    assert own.keys() == {"chest", "furnace", "crafting_table", "bed"}, own
    assert own["chest"]["at"] == [dimension, [x, y, z]], own
    assert own["chest"]["chest"]["slots"] == 27 and own["chest"]["chest"]["content"] == memory["chest"], own
    arena(*(f"item replace block ~{x - MIDDLE} {y} {z} container.{slot} with leather 64" for slot in range(27)))
    far = -16 if x - MIDDLE > 0 else 16
    arena(f"setblock ~{far} {FLOOR} -16 chest[facing=north,type=left]",
          f"setblock ~{far + 1} {FLOOR} -16 chest[facing=north,type=right]",
          f"item replace block ~{far} {FLOOR} -16 container.0 with cobblestone 64")
    own["chest"]["chest"] |= {"content": {"leather": 27 * 64}, "free": 0}
    memory["things"].append({"kind": "chest", "at": [dimension, [MIDDLE + far, FLOOR, -16]], "own": True,
                             "chest": {"content": {}}})
    file.write_text(json.dumps(memory))
    bot = Bot(options=options)
    try:
        wait_until(lambda: BOT in arena.players(), 20, "it is there again")
        arena(f"give {BOT} diorite 384", f"give {BOT} raw_copper 7")
        bot.wait_for("raw_copper: 7", 90)
        assert held(arena, "raw_copper") == 0 and "my chest is full" not in bot.log
        there = [*content(arena, far, FLOOR, -16).values(), *content(arena, far + 1, FLOOR, -16).values()]
        assert ("raw_copper", 7) in there, there
        arena(f"clear {BOT} cobblestone")
        bot.wait_for("next: take out cobblestone 64", 90)
        wait_until(lambda: held(arena, "cobblestone") == 64, 60, "it gets them from there")
    finally:
        print(bot.log)
        bot.stop()
    chests = [thing["chest"] for thing in json.loads(file.read_text())["things"] if thing["kind"] == "chest"]
    assert len(chests) == 2 and {27, 54} == {chest["slots"] for chest in chests}, chests


def start_with_stocks(arena, tmp_path, options, **more):
    """A bot of iron at home, and 8 times each stock in its chest. A tree, coal and iron are near. It starts again."""
    bot = join(arena, options=options)
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 64", "dirt 24", "iron_pickaxe", "iron_sword", "iron_axe",
            "torch 20", "oak_log 64", "cobblestone 64", "furnace", "crafting_table", "oak_door", "iron_chestplate",
            "iron_leggings", "iron_helmet", "iron_boots", "shield")))
        bot.wait_for("my home is at", 100)
        arena(f"give {BOT} granite 576", f"give {BOT} leather 5")
        bot.wait_for("thrown away {", 60)
        x, y, z = map(int, re.search(r"put away .* in the chest at <(-?\d+) (-?\d+) (-?\d+)>", bot.log).groups())
    finally:
        print(bot.log)
        bot.stop()
    chest, file = f"~{x - MIDDLE} {y} {z}", next(tmp_path.glob("*.json"))
    there = {"oak_log": 128, "cobblestone": 256, "coal": 64, "raw_iron": 64, "iron_ingot": 32} | more
    stacks = [(name, min(64, count - n)) for name, count in there.items() for n in range(0, count, 64)]
    arena(f"data merge block {chest} {{Items:[]}}",
          *(f"item replace block {chest} container.{slot} with {name} {n}" for slot, (name, n) in enumerate(stacks)))
    memory = json.loads(file.read_text())
    own, = (thing for thing in memory["things"] if thing["kind"] == "chest")
    own["chest"] |= {"content": there, "free": own["chest"]["slots"] - len(stacks)}
    file.write_text(json.dumps(memory))
    side = -1 if x > MIDDLE else 1
    grow(arena, (side * 12, side * 15), (-9, -5))
    arena(f"fill ~{side * 12} {FLOOR} 4 ~{side * 15} {FLOOR + 2} 9 stone",
          f"fill ~{side * 12} {FLOOR} 5 ~{side * 14} {FLOOR + 1} 6 coal_ore",
          f"fill ~{side * 12} {FLOOR} 7 ~{side * 14} {FLOOR + 1} 8 iron_ore")
    return Bot(options=options)


@pytest.mark.alone
def test_never_has_enough(arena, commander, morning, tmp_path):
    """It has all of iron, and 8 times each stock in its chest: with that it once had nothing to do, day and night. It
    makes spare things, gets more, and puts it away. At night it goes on with that in its house. Meat is there too, or
    it would go to look for some while its furnace burns."""
    options = "--memory", str(tmp_path)
    bot = start_with_stocks(arena, tmp_path, options, cooked_beef=64)
    try:
        wait_until(lambda: BOT in arena.players(), 20, "it is there again")
        wait_until(lambda: len(set(re.findall(r"done: craft at my table (iron_\w+|shield)", bot.log))) >= 3, 200,
                   "it has spare things of iron")  # of which it has none, the order does not matter
        wait_until(lambda: re.search("done: get more (logs|coal|raw_iron)", bot.log), 200, "it gets more")
        assert not bot.count("next: explore") and not bot.count("rest, there is nothing"), "it has enough"
        assert held(arena, "furnace") + bot.count("is under way for") < 4, "one furnace is enough"
        begin = len(bot.log)
        arena("time set 12600")
        wait_until(lambda: len(re.findall("LIVING.*done: (smelt|craft|take out|fetch)", bot.log[begin:])) >= 5, 300,
                   "it works at night")
        assert not bot.count("I am dead") and "goroutine " not in bot.log
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_gets_the_rest_without_animals(arena, commander, morning, tmp_path):
    """There are no animals, and of meat it has the least. It once went 400 blocks away to look for some, past the tree
    and the ore beside its home, and had no home any more then."""
    bot = start_with_stocks(arena, tmp_path, ("--memory", str(tmp_path)))
    try:
        wait_until(lambda: BOT in arena.players(), 20, "it is there again")
        # It takes the iron on its way to the coal when it has seen it from there.
        wait_until(lambda: all(bot.count(f"done: get more {what}") or bot.count(f"done: take {what}")
                               for what in ("logs", "coal", "raw_iron")), 300, "it gets the rest")
        wait_until(lambda: bot.count("I look for"), 200, "it looks for what is not here")
        wait_until(lambda: arena.distance(0, 0) > 100, 200, "it is far away")
        wait_until(lambda: arena.distance(0, 0) < 40, 300, "it comes back")
        assert not bot.count("I am dead") and not bot.count("next: build my home") and "goroutine " not in bot.log
        assert not bot.count("rest, there is nothing")
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_leaves_out_a_chest_to_which_there_is_no_way(arena, commander, morning, tmp_path):
    """Stone and logs are in a walled-in chest. It tries once, not for each, and gets stone elsewhere."""
    options = "--memory", str(tmp_path)
    bot = join(arena, options=options)
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 64", "dirt 24", "iron_pickaxe", "iron_sword", "iron_axe",
            "torch 20", "oak_log 64", "cobblestone 64", "furnace", "crafting_table", "oak_door", "iron_chestplate",
            "iron_leggings", "iron_helmet", "iron_boots")))
        bot.wait_for("my home is at", 100)
    finally:
        print(bot.log)
        bot.stop()
    file, = tmp_path.glob("*.json")
    memory = json.loads(file.read_text())
    dimension, (x, _, _), _ = memory["home"]
    far = -16 if x > MIDDLE else 16
    arena(f"fill ~{far - 1} {FLOOR} -17 ~{far + 1} {FLOOR + 1} -15 bricks", f"setblock ~{far} {FLOOR} -16 chest")
    memory["things"].append({"kind": "chest", "at": [dimension, [MIDDLE + far, FLOOR, -16]], "own": True,
                             "chest": {"content": {"cobblestone": 64, "oak_log": 64}}})
    file.write_text(json.dumps(memory))
    bot = Bot(options=options)
    try:
        wait_until(lambda: BOT in arena.players(), 20, "it is there again")
        arena(f"clear {BOT} cobblestone", f"clear {BOT} oak_log")
        bot.wait_for("I leave it out for a day", 90)
        bot.wait_for("next: get more cobblestone", 60)
        time.sleep(45)  # without the mark it was there again after 24 s
        assert bot.count("next: take out") == 1, "it went there again"
    finally:
        print(bot.log)
        bot.stop()
    left_out = [thing["at"][1] for thing in json.loads(file.read_text())["things"] if "no_way_until" in thing]
    assert left_out == [[MIDDLE + far, FLOOR, -16]], left_out


@pytest.mark.alone
@pytest.mark.parametrize("place", ["meadow", "mine"])
def test_makes_a_chest_where_it_works(arena, commander, morning, tmp_path, place):
    """Far from home. In a mine there is only a hole in the wall for the chest, and stone above it."""
    trifles = ["leather", "bone", "egg", "gunpowder", "clay_ball", "ink_sac", "paper", "slime_ball"]  # nothing for its bow
    far = 110
    if place == "mine":  # before the bot comes: it sees as far as this, and would remember that nothing is there
        arena(f"forceload add ~{far - 10} ~-6 ~{far + 10} ~6")
        time.sleep(1)
        arena(f"fill ~{far - 5} {FLOOR} ~-5 ~{far + 5} {FLOOR + 6} ~5 stone",
              f"fill ~{far} {FLOOR} ~ ~{far + 5} {FLOOR + 1} ~ air")
    bot = join(arena, options=("--memory", str(tmp_path)))
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 64", "dirt 24", "iron_pickaxe", "iron_sword", "iron_axe",
            "torch 20", "oak_log 64", "cobblestone 64", "furnace", "crafting_table", "oak_door", "iron_chestplate",
            "iron_leggings", "iron_helmet", "iron_boots")))
        bot.wait_for("my home is at", 100)
        arena(f"give {BOT} granite 576", f"give {BOT} leather 5")
        bot.wait_for("thrown away {", 60)
        time.sleep(4)
        count = bot.count("thrown away {")
        arena(f"give {BOT} chest", *(f"give {BOT} {name}" for name in trifles), f"tp {BOT} ~{far}.5 {FLOOR} ~.5")
        bot.wait_for("I have a new chest at", 60)
        x, y, z = map(int, re.search(r"I have a new chest at <(-?\d+) (-?\d+) (-?\d+)>", bot.log).groups())
        assert abs(x - MIDDLE - far) < 12, (x, y, z)
        wait_until(lambda: not any(held(arena, name) for name in trifles), 30, "it puts them away")
        there = {name for name, _ in content(arena, x - MIDDLE, y, z).values()}
        assert set(trifles) <= there, there
        arena(f"give {BOT} diorite 512")
        wait_until(lambda: bot.count("thrown away {") > count, 60, "it leaves the stone there")
        assert abs(arena.position()[0] - MIDDLE - far) < 40, arena.position()
        assert bot.count("I have a new chest at") == 1
    finally:
        print(bot.log)
        arena(f"tp {BOT} ~.5 {FLOOR} ~.5")  # the next one begins there
        time.sleep(1)
        bot.stop()
        arena(f"fill ~100 {FLOOR} ~-6 ~120 {FLOOR + 9} ~6 air",  # and what it has dug and left under the floor
              f"fill ~100 {FLOOR - 3} ~-6 ~120 {FLOOR - 2} ~6 dirt",
              f"fill ~100 {FLOOR - 1} ~-6 ~120 {FLOOR - 1} ~6 grass_block", "forceload remove ~100 ~-6 ~120 ~6")


@pytest.mark.alone
def test_makes_a_double_chest_when_its_chest_is_full(arena, commander, morning, tmp_path):
    """Nothing in it is rubble. Until there is room the bot does not go home for nothing, and it remembers the room."""
    options = "--memory", str(tmp_path)
    bot = join(arena, options=options)
    trifles = ["arrow", "feather", "leather", "bone", "bow", "egg", "acacia_door", "black_wool", "white_wool",
               "oak_sapling", "acacia_sapling", "white_banner", "string", "gunpowder", "clay_ball", "flint", "ink_sac",
               "glowstone_dust", "redstone", "lapis_lazuli", "quartz", "paper", "book", "slime_ball", "blaze_rod",
               "ghast_tear", "gold_nugget"]
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 64", "dirt 24", "iron_pickaxe", "iron_sword", "iron_axe",
            "torch 20", "oak_log 64", "cobblestone 64", "furnace", "crafting_table", "oak_door", "iron_chestplate",
            "iron_leggings", "iron_helmet", "iron_boots")))
        bot.wait_for("my home is at", 100)
        arena(f"give {BOT} granite 576", f"give {BOT} leather 5")
        bot.wait_for("thrown away {", 60)
        x, y, z = map(int, re.search(r"put away .* in the chest at <(-?\d+) (-?\d+) (-?\d+)>", bot.log).groups())
        chest = f"~{x - MIDDLE} {y} {z}"
        arena(*(f"item replace block {chest} container.{slot} with {name}" for slot, name in enumerate(trifles)))
        arena(f"give {BOT} diorite 384", f"give {BOT} raw_copper 7")
        bot.wait_for("made a double chest at", 90)
        arena(*(f"give {BOT} {name}" for name in trifles[-6:]))  # that is worth the way
        wait_until(lambda: held(arena, "raw_copper") == 0, 60, "it puts away what had no room")
        assert any("passed" in arena(f"execute if block {chest} chest[type={side}]") for side in ("left", "right"))
        assert bot.count("made a double chest at") == 1
        assert bot.count("my chest is full") <= 1, "it goes home for nothing"
        assert held(arena, "chest") == 0 and bot.count("my home is at") == 1
    finally:
        print(bot.log)
        bot.stop()
    file, = tmp_path.glob("*.json")
    things = json.loads(file.read_text())["things"]
    assert [thing["chest"]["slots"] for thing in things if thing["kind"] == "chest"] == [54]


@pytest.mark.alone
def test_fetches_its_iron_after_it_was_started_again(arena, commander, morning, tmp_path):
    """The furnace burns while the bot is not there. It has to know of it, and that the iron in it is its own."""
    options = "--memory", str(tmp_path)
    bot = join(arena, options=options)
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 60", "dirt 24", "stone_pickaxe", "stone_sword", "stone_axe",
            "torch 16", "oak_log 32", "cobblestone 64", "furnace", "crafting_table", "raw_iron 3", "coal 3")))
        bot.wait_for("is under way for", 60)
    finally:
        print(bot.log)
        bot.stop()
    bot = Bot(options=options)
    try:
        bot.wait_for("done: fetch iron_ingot", 90)
        assert "is gone" not in bot.log
        wait_until(lambda: held(arena, "iron_pickaxe") == 1 or held(arena, "iron_ingot") == 3, 60, "it has its iron")
    finally:
        print(bot.log)
        bot.stop()


# ---- a field

ON_A_FARM = ("white_bed", "cooked_beef 20", "oak_planks 64", "dirt 24", "stone_pickaxe", "stone_sword", "stone_axe",
             "torch 24", "oak_log 64", "cobblestone 64", "furnace", "crafting_table", "oak_door", "chest")


@pytest.fixture
def farm(arena, commander, morning):
    """Water in the ground and high grass around. Plants grow 100 times faster when the test says so."""
    arena(f"fill ~-16 {FLOOR} 6 ~16 {FLOOR} 16 short_grass", f"setblock ~12 {FLOOR - 1} 0 water")
    yield arena
    arena("gamerule random_tick_speed 3")


def farmer(server, *more, options=()):
    """The bot lives on its own, with all that it needs for a home. It has that before it begins."""
    bot = join(server)
    server(*(f"give {BOT} {item}" for item in (*ON_A_FARM, *more)))
    bot.stop()
    return Bot(options=options)


def blocks_around(server, name, x, z, y=FLOOR, most=4):
    return sum("Test passed" in server(f"execute if block ~{x + dx} {y} {z + dz} {name}")
               for dx in range(-most, most + 1) for dz in range(-most, most + 1))


def ripe_around(server, x, z):
    return blocks_around(server, "wheat[age=7]", x, z)


def field_of(bot):
    bot.wait_for("my field is at", 150)
    x, _, z = map(int, re.search(r"my field is at <(-?\d+) (-?\d+) (-?\d+)>", bot.log).groups())
    return x - MIDDLE, z


@pytest.mark.alone
def test_grows_wheat_from_the_grass_to_the_bread(farm, commander):
    """It makes the field by itself, goes on with other things, and takes the wheat when that is ripe."""
    bot = farmer(farm)
    try:
        x, z = field_of(bot)
        bot.wait_for("places are planted", 60)
        planted = blocks_around(farm, "wheat", x, z)
        assert planted >= 4 and blocks_around(farm, "farmland", x, z, FLOOR - 1) > planted
        assert (x, z) == (12, 0)
        farm(f"setblock ~{x} {FLOOR - 1} {z + 9} farmland", f"setblock ~{x} {FLOOR} {z + 9} wheat[age=7]")
        # That was the plant of a player.
        bot.wait_for("next: explore", 60)
        farm("gamerule random_tick_speed 300", "time set 11500")  # it comes home for the night
        bot.wait_for("nothing to do in here", 90)
        wait_until(lambda: ripe_around(farm, x, z) >= planted or bot.count("harvested"), 90, "it is ripe")
        farm("time set 0")
        bot.wait_for("harvested", 60)
        wait_until(lambda: held(farm, "bread") > 0, 60, "it has baked")
        wait_until(lambda: blocks_around(farm, "wheat", x, z) > planted, 60, "the field gets bigger from its own seeds")
        assert "Test passed" in farm(f"execute if block ~{x} {FLOOR} {z + 9} wheat[age=7]")
        assert "next: wait for my field" not in bot.log and "goroutine " not in bot.log
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
@pytest.mark.parametrize("is_killed", [False, True], ids=["ended", "killed"])
def test_remembers_its_field_when_it_is_started_again(farm, commander, tmp_path, is_killed):
    options = "--memory", str(tmp_path)
    bot = farmer(farm, "wheat_seeds 50", options=options)
    try:
        x, z = field_of(bot)
        bot.wait_for("44 of 44 places are planted", 90)
        if is_killed:
            bot.wait_for("done: plant my field", 30)
            time.sleep(1)
            bot.process.kill()
            wait_until(lambda: BOT not in farm.players(), 60, "the server has noticed it")
    finally:
        print(bot.log)
        bot.stop()
    planted = blocks_around(farm, "wheat", x, z)
    farm(f"fill ~{x - 4} {FLOOR} {z - 4} ~{x + 4} {FLOOR} {z + 4} wheat[age=7] replace wheat")
    farm(f"setblock ~{x + 1} {FLOOR} {z + 1} carrots[age=7]")  # of a player, on the earth between
    bot = Bot(options=options)
    try:
        bot.wait_for("harvested", 90)
        bot.wait_for("done: harvest my field", 60)
        assert f"harvested {planted} of {planted} plants" in bot.log and "my field is at" not in bot.log
        wait_until(lambda: held(farm, "bread") + held(farm, "wheat") // 3 >= planted // 3 - 2, 60, "it has its wheat")
        wait_until(lambda: blocks_around(farm, "wheat", x, z) >= planted - 2, 60, "it is planted again")
        assert "Test passed" in farm(f"execute if block ~{x + 1} {FLOOR} {z + 1} carrots[age=7]")
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_brings_the_water_for_its_field(farm, commander):
    farm(f"setblock ~12 {FLOOR - 1} 0 grass_block")
    bot = farmer(farm, "wheat_seeds 12", "water_bucket")
    try:
        x, z = field_of(bot)
        bot.wait_for("places are planted", 90)
        assert "Test passed" in farm(f"execute if block ~{x} {FLOOR - 1} {z} water[level=0]")
        assert blocks_around(farm, "wheat", x, z) >= 10
        assert held(farm, "water_bucket") == 0 and held(farm, "bucket") == 1
        wait_until(lambda: blocks_around(farm, "farmland[moisture=7]", x, z, FLOOR - 1) > 0, 90, "it is wet")
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_makes_a_bucket_for_its_field(farm, commander):
    """There is water only where no field can be. It has all of iron that it needs, and three more."""
    farm(f"fill ~10 {FLOOR - 1} -4 ~20 {FLOOR - 1} 4 stone", f"setblock ~16 {FLOOR - 1} 0 water")
    bot = farmer(farm, "wheat_seeds 12", "stick 8", "iron_ingot 3", "shield", "iron_pickaxe", "iron_sword", "iron_axe",
                 "iron_helmet", "iron_chestplate", "iron_leggings", "iron_boots")
    try:
        bot.wait_for("I make no field: there is no water beside level earth", 150)
        bot.wait_for("done: craft at my table bucket 1", 120)
        x, z = field_of(bot)
        bot.wait_for("places are planted", 90)
        assert "Test passed" in farm(f"execute if block ~{x} {FLOOR - 1} {z} water[level=0]")
        assert blocks_around(farm, "wheat", x, z) >= 10 and held(farm, "bucket") == 1
        assert bot.count("I make no field: there is no water beside") == 1
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_works_elsewhere_while_its_field_grows(farm, commander):
    """Trees are 40 blocks away. It goes there as ever, and the field waits for it. Nor does it come back for its bread
    at home or to plant the places that are free, with 21 food in the bag and not hungry."""
    bot = farmer(farm, "wheat_seeds 24", "bread 40")
    try:
        x, z = field_of(bot)
        bot.wait_for("places are planted", 60)
        wait_until(lambda: held(farm, "bread") <= 16, 90, "its bread is in the chest")
        farm(f"clear {BOT} #minecraft:logs")
        wait_until(lambda: farm.distance(x, z) > 30, 120, "it goes away for its work")
        farm(f"fill ~{x - 4} {FLOOR} {z - 4} ~{x + 4} {FLOOR} {z + 4} wheat[age=7] replace wheat",
             f"clear {BOT} bread", f"clear {BOT} cooked_beef", f"give {BOT} beef 7", f"give {BOT} wheat_seeds 8",
             f"effect give {BOT} saturation 1 20")
        begun = len(bot.lines)
        for _ in range(120):
            if farm.distance(x, z) <= 30:
                break  # it has come for something else
            since = "".join(bot.lines[begun:])
            for step in ("harvest my field", "plant my field", "take out bread"):
                assert f"next: {step}" not in since, "it turned back for its field"
            time.sleep(0.5)
        assert "next: wait for my field" not in bot.log
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_plants_trees_from_those_that_it_cuts(arena, commander, morning):
    """It takes the saplings that fall from the leaves, plants them near its home, and cuts what has grown there."""
    trees = [(x, z) for x in (-15, 15) for z in (-8, 0, 8)]
    arena(*(f"place feature minecraft:birch ~{x} {FLOOR} {z}" for x, z in trees))
    bot = farmer(arena)
    wait_until(lambda: BOT in arena.players(), 20, "it is there again")
    arena(f"clear {BOT} oak_log")
    def is_at(cell, block):
        return "Test passed" in arena(f"execute if block ~{cell[0] - MIDDLE} {cell[1]} {cell[2]} {block}")
    try:
        bot.wait_for("my home is at", 120)
        arena("gamerule random_tick_speed 60")  # leaves and trees take a twentieth of the time
        bot.wait_for("trees near my home: ", 180)
        line = next(line for line in bot.lines if "trees near my home: " in line)
        planted = [tuple(map(int, c)) for c in re.findall(r"birch_sapling at <(-?\d+) (-?\d+) (-?\d+)>", line)]
        x, _, z = map(int, re.search(r"my home is at <(-?\d+) (-?\d+) (-?\d+)>", bot.log).groups())
        assert planted and all(max(abs(c[0] - x), abs(c[2] - z)) > 4 for c in planted)
        assert all(is_at(c, "birch_sapling") or is_at(c, "birch_log") for c in planted)
        arena("gamerule random_tick_speed 1000")
        wait_until(lambda: any(is_at(c, "birch_log") for c in planted), 60, "one has grown")
        grown = [c for c in planted if is_at(c, "birch_log")]
        arena("gamerule random_tick_speed 60", f"clear {BOT} #minecraft:logs")
        arena(*(f"fill ~{x - 3} {FLOOR} {z - 3} ~{x + 3} {FLOOR + 9} {z + 3} air" for x, z in trees))
        wait_until(lambda: any(not is_at(c, "birch_log") for c in grown), 120, "it cuts one that it has planted")
        wait_until(lambda: held(arena, "birch_log") > 0, 30, "it has the logs")
        wait_until(lambda: bot.count("trees near my home: ") > 1, 120, "it plants again")
        assert "goroutine " not in bot.log and "panic" not in bot.log
    finally:
        arena("gamerule random_tick_speed 3")
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_makes_a_shield_by_itself(arena, commander, morning):
    """As soon as it has an iron pickaxe and one more ingot. And another one when that is gone."""
    bot = join(arena, options=())
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 60", "dirt 24", "stone_pickaxe", "stone_sword", "stone_axe",
            "torch 16", "oak_log 32", "cobblestone 64", "furnace", "crafting_table", "iron_pickaxe", "iron_ingot 2")))
        for left in (1, 0):
            wait_until(lambda: "shield" in arena.data(BOT, "equipment.offhand"), 60, "it holds its shield")
            assert held(arena, "iron_ingot") == left
            arena(f"item replace entity {BOT} weapon.offhand with air")
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_makes_a_bow_and_arrows_by_itself(arena, commander, morning):
    """It has the string, and a chicken and gravel are near."""
    bot = join(arena, options=())
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 60", "dirt 24", "stone_pickaxe", "stone_sword", "stone_axe",
            "torch 16", "oak_log 40", "cobblestone 64", "furnace", "crafting_table", "iron_pickaxe", "iron_sword",
            "iron_axe", "shield", "iron_helmet", "iron_chestplate", "iron_leggings", "iron_boots", "string 3",
            "stick 9", "flint 3", "feather 2")))
        arena(f"fill ~6 {FLOOR} 4 ~9 {FLOOR} 7 gravel", *(f"summon chicken ~{x}.5 {FLOOR} -5.5" for x in range(4, 10)))
        wait_until(lambda: held(arena, "bow") == 1, 60, "it has a bow")
        wait_until(lambda: held(arena, "arrow") >= 8, 150, "it has arrows")
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_makes_an_iron_pickaxe_by_itself(arena, commander, morning):
    """It has all that comes before that, and what the pickaxe needs, but nothing is smelted yet."""
    bot = join(arena, options=())
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 60", "dirt 24", "stone_pickaxe", "stone_sword", "stone_axe",
            "torch 16", "oak_log 32", "cobblestone 64", "furnace", "crafting_table", "raw_iron 3", "coal 3")))
        wait_until(lambda: held(arena, "iron_pickaxe") == 1, 90, "it has made it")
        assert held(arena, "raw_iron") == 0 and "goroutine " not in bot.log
        if not bot.count("my home is at"):  # which it has built with them
            assert takes_away(arena, "furnace") == takes_away(arena, "crafting_table") == 1, "they stay where they are"
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_fills_its_furnaces_and_leaves_them(arena, commander, morning):
    """It put 3 of its 40 pieces of iron into one furnace, went away, and came back for three ingots and the furnace."""
    bot = join(arena)
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 30", "dirt 24", "stone_sword", "stone_axe", "stick 8",
            "torch 16", "oak_log 32", "cobblestone 64", "raw_iron 40", "coal 12")),
              "time set 10000")
        commander.say("live")  # it is too late for a house
        wait_until(lambda: held(arena, "iron_pickaxe") == 1, 120, "it has its pickaxe")
        begun = bot.count("is under way for")
        assert begun >= 2, "it uses more than one furnace"
        assert held(arena, "raw_iron") == 0 and bot.count("next: craft crafting_table") == 1
        if not bot.count("my home is at"):
            assert (takes_away(arena, "crafting_table"), takes_away(arena, "furnace")) == (1, begun)
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_takes_its_furnace_along_only_when_it_is_empty(arena, commander, morning):
    """It has no stone for another one, so it takes it with it. It broke it once with the ingots still in it."""
    bot = join(arena)
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 30", "dirt 24", "stone_sword", "stone_axe", "stone_pickaxe",
            "stick 8", "torch 16", "oak_log 32", "furnace", "crafting_table", "raw_iron 9", "coal 12")),
              "time set 10000")
        commander.say("live")
        wait_until(lambda: held(arena, "furnace") == 0, 30, "its furnace stands there")
        wait_until(lambda: held(arena, "furnace") == 1, 150, "it has taken it along")
        lying = arena('execute as @e[type=item,nbt={Item:{id:"minecraft:iron_ingot"}}] run data get entity @s Pos')
        made = {"iron_pickaxe": 3, "iron_sword": 2, "iron_axe": 3, "iron_helmet": 5, "iron_boots": 4,
                "bucket": 3, "shield": 1}
        iron = held(arena, "iron_ingot") + sum(each * held(arena, item) for item, each in made.items())
        assert iron == 9, f"it has lost some, {lying}"
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_takes_all_the_ore_that_is_right_beside(arena, commander, morning):
    """It needs four for its torches, and sees twelve in one wall."""
    ore = f"~6 {FLOOR + 1} -3 ~6 {FLOOR + 2} 2"
    arena(f"fill ~6 {FLOOR} -4 ~8 {FLOOR + 3} 3 stone", f"fill {ore} coal_ore")
    bot = join(arena)
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 60", "dirt 24", "stone_pickaxe", "stone_sword", "stone_axe",
            "crafting_table")))
        commander.say("live")
        bot.wait_for("next: take coal", 30)
        bot.wait_for("done: take coal", 60)
        left = arena.rcon(f"execute positioned {MIDDLE} 0 0 run fill {ore} stone replace coal_ore")
        assert "No blocks" in left, f"it has left some: {left}"
        assert held(arena, "coal") == 12
        assert bot.count("received location") == bot.teleports, "the server corrected the position"
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_plans_anew_after_a_fight(arena, commander, morning):
    """A monster comes on the way to the coal, and the bot has coal after the fight. It went on with the old step."""
    arena(f"fill ~17 {FLOOR} -4 ~19 {FLOOR + 3} 3 stone", f"fill ~17 {FLOOR + 1} -3 ~17 {FLOOR + 2} 2 coal_ore",
          "difficulty easy")
    bot = join(arena)
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 60", "dirt 24", "stone_pickaxe", "iron_sword", "stone_axe",
            "crafting_table")))
        commander.say("live")
        bot.wait_for("next: take coal", 30)
        wait_until(lambda: arena.position()[0] > 2, 20, "it is on its way")
        summon(arena, "husk", 9, 0.5)
        bot.wait_for("before everything else: defend myself", 20)
        arena(f"give {BOT} coal 64")
        bot.wait_for("left: take coal", 30)
        bot.wait_for("next: ", 10)
        assert "done: take coal" not in bot.log
        time.sleep(1)
        after = bot.log.partition("left: take coal")[2]
        assert "next: " in after and "next: take coal" not in after
        assert bot.count("received location") == bot.teleports, "the server corrected the position"
    finally:
        print(bot.log)
        bot.stop()
        arena("difficulty peaceful")


@pytest.mark.alone
def test_takes_diamonds_beside_its_way(arena, commander, morning):
    """It goes for coal, and the diamonds are behind a wall until it has come past that. It walked on and left them."""
    arena(f"fill ~17 {FLOOR} -4 ~19 {FLOOR + 3} 3 stone", f"fill ~17 {FLOOR + 1} -3 ~17 {FLOOR + 2} 2 coal_ore",
          f"fill ~6 {FLOOR} 3 ~6 {FLOOR + 3} 12 bricks")
    bot = join(arena)
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 60", "dirt 24", "iron_pickaxe", "iron_sword", "stone_axe",
            "crafting_table", "coal 1")))
        commander.say("live")
        bot.wait_for("next: take coal", 30)
        arena(f"fill ~8 {FLOOR} 9 ~10 {FLOOR} 9 stone", f"fill ~8 {FLOOR + 1} 9 ~10 {FLOOR + 1} 9 diamond_ore")
        bot.wait_for("left: take coal", 30)
        assert "diamond" not in bot.log.partition("left: take coal")[0], "it knew of them before it has seen them"
        wait_until(lambda: held(arena, "diamond") == 3, 30, "it has the diamonds")
        wait_until(lambda: held(arena, "coal") > 8, 60, "and then the coal")
        assert bot.log.count("next: take diamond") == 1
        assert bot.count("received location") == bot.teleports, "the server corrected the position"
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
@pytest.mark.parametrize("iron", [1, 13])
def test_waits_for_the_iron_of_its_shield(arena, commander, morning, iron):
    """That is ready in 10 s, also when the furnace is full. It went for more iron, and made the shield when it
    came back."""
    arena(f"fill ~17 {FLOOR} -4 ~19 {FLOOR + 3} 3 stone", f"fill ~17 {FLOOR + 1} -3 ~17 {FLOOR + 2} 2 iron_ore",
          f"fill ~12 {FLOOR} -4 ~12 {FLOOR + 3} 3 bricks", "time set 10200")
    bot = join(arena)
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "cooked_beef 20", "oak_planks 20", "oak_log 32", "cobblestone 64", "dirt 24", "iron_pickaxe",
            "iron_sword", "stone_axe", "crafting_table", "furnace", "torch 16", f"raw_iron {iron}", "coal 4")))
        commander.say("live")
        bot.wait_for("is under way for", 40)
        bot.wait_for("next: craft at my table shield", 40)
        between = bot.log.partition("is under way for")[2].partition("next: craft at my table shield")[0]
        assert "next: fetch iron_ingot" in between and "next: get more" not in between, between
        bot.wait_for("done: craft at my table shield", 20)
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_digs_room_for_its_table_on_narrow_stairs(arena, commander, morning):
    """At the bottom of the stairs that it digs to ore no cell is free, and its pickaxe gets no iron any more. The
    table and the furnace go into the walls, where they can stay."""
    steps = [(0, 0), (1, 0), (1, 1), (0, 1)] * 2
    arena(f"fill ~-4 {FLOOR} -4 ~5 {FLOOR + len(steps) - 1} 5 stone")
    for up, (x, z) in enumerate(steps):
        arena(f"fill ~{x} {FLOOR + up} {z} ~{x} {FLOOR + up + 2} {z} air")
    bot = join(arena)  # not before, or it would remember air where the stone is
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "cooked_beef 20", "white_bed", "dirt 24", "stone_sword", "stone_axe", "wooden_pickaxe",
            "cobblestone 64", "oak_planks 60", "oak_log 32", "torch 16", "crafting_table", "furnace", "raw_iron 3",
            "coal 3")), "time set 10000")  # too late for a house, for which it would make another table
        commander.say("live")
        wait_until(lambda: held(arena, "stone_pickaxe") == 1, 30, "it has made a pickaxe")
        assert math.dist(arena.position(), (0.5, FLOOR, 0.5)) < 2, "it has made it down there"
        wait_until(lambda: held(arena, "iron_pickaxe") == 1, 90, "it has smelted the iron")
        for up, (x, z) in enumerate(steps):
            for y in range(3):
                assert "passed" in arena(f"execute if block ~{x} {FLOOR + up + y} {z} air"), "the stairs are free"
        assert "there is no room for my" not in bot.log
        for new in "craft crafting_table", "craft at my table furnace":
            assert new not in bot.log, "it has lost its own"
        assert bot.count("received location") == bot.teleports, "the server corrected the position"
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_makes_a_pickaxe_down_there_without_one(arena, commander, morning):
    """Its only pickaxe broke at the bottom of the stairs. It digs the hole for its table by hand."""
    steps = [(0, 0), (1, 0), (1, 1), (0, 1)] * 2
    arena(f"fill ~-4 {FLOOR} -4 ~5 {FLOOR + len(steps) - 1} 5 andesite")
    for up, (x, z) in enumerate(steps):
        arena(f"fill ~{x} {FLOOR + up} {z} ~{x} {FLOOR + up + 2} {z} air")
    bot = join(arena)  # not before, or it would remember air where the stone is
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "cooked_beef 20", "white_bed", "dirt 24", "stone_sword", "stone_axe", "cobblestone 64", "oak_planks 60",
            "oak_log 32", "torch 16", "crafting_table", "furnace")))
        commander.say("live")
        wait_until(lambda: held(arena, "stone_pickaxe") == 1, 40, "it has made a pickaxe")
        assert math.dist(arena.position(), (0.5, FLOOR, 0.5)) < 2, "it has made it down there"
        assert "there is no room for my" not in bot.log
        assert held(arena, "andesite") == 0, "what it digs by hand is lost"
        assert bot.count("received location") == bot.teleports, "the server corrected the position"
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
@pytest.mark.parametrize("has_zombies", [False, True])
def test_sleeps_in_a_closed_room(arena, commander, morning, has_zombies):
    """It builds it in the evening, places its bed inside, and takes all with it in the morning."""
    bot = join(arena, options=())
    try:
        arena(f"give {BOT} white_bed", f"give {BOT} dirt 24", "time set 11600")
        bot.wait_for("closed in at", 60)
        assert not bot.count("sleep in the bed")
        if has_zombies:
            arena("difficulty normal")
            for x in (-6.5, 6.5):
                arena(f"summon zombie ~{x} {FLOOR} 0.5 {{PersistenceRequired:1b,Tags:[mob]}}")
            arena("time set 13000")
            time.sleep(15)
            assert arena.health() == 20 and held(arena, "white_bed") == 0
            arena("kill @e[tag=mob]")
        else:
            arena("time set 12600")
        bot.wait_for("sleep in the bed", 40)
        assert is_closed_in(arena)
        time.sleep(1)
        arena("time set 0")  # the commander is awake, so the night would go on
        wait_until(lambda: held(arena, "white_bed") == 1, 30, "it has taken its bed")
        wait_until(lambda: held(arena, "dirt") >= 22, 90, lambda: held(arena, "dirt"))
        assert "goroutine " not in bot.log
    finally:
        print(bot.log)
        bot.stop()
        arena("difficulty peaceful")
def test_lives_without_an_order(arena, commander, morning):
    grow(arena, (8, 6), (-7, 7), (2, 13), kind="birch")
    bot = join(arena, options=())
    try:
        bot.wait_for("start: live on my own")
        wait_until(lambda: held(arena, "birch_log"), 60, "it cuts a tree")
        commander.say("stop")
        bot.wait_for("cancelled: live on my own")
        time.sleep(3)
        assert bot.count("start: live on my own") == 1
    finally:
        bot.stop()


@pytest.mark.alone
def test_plans_only_what_is_missing(bot, arena, commander, morning):
    """It has a better sword than one of wood, and some sticks. So it makes an axe, and no second sword."""
    arena(f"clear {BOT}", f"item replace entity {BOT} inventory.5 with stone_sword",
          f"item replace entity {BOT} inventory.6 with stick 2")
    grow(arena, (8, 6), (-7, 7), (2, 13), kind="birch")
    commander.say("live")
    wait_until(lambda: held(arena, "wooden_axe"), 200, "the bot has its axe")
    wait_until(lambda: held(arena, "birch_planks") + 4 * held(arena, "birch_log") >= 10, 90, "and wood for a hut")
    assert (held(arena, "wooden_sword"), held(arena, "stone_sword"), held(arena, "wooden_axe")) == (0, 1, 1)


@pytest.mark.alone
def test_gets_food_and_a_bed_of_one_colour(bot, arena, commander, morning):
    """It has the tools and the wood for its hut, so none of that may go into the bed. Of the white sheep there are too
    few."""
    arena(f"clear {BOT}", f"item replace entity {BOT} inventory.5 with stone_sword",
          f"item replace entity {BOT} inventory.4 with stone_pickaxe",
          f"item replace entity {BOT} inventory.6 with stone_axe",
          f"item replace entity {BOT} inventory.7 with oak_planks 13",
          f"item replace entity {BOT} inventory.8 with crafting_table")
    for i, colour in enumerate((0, 14, 0, 14, 14)):
        arena(f"summon sheep ~{4 + 2 * i} {FLOOR} {6 - 3 * i} {{Color:{colour}b}}")
    commander.say("live")
    wait_until(lambda: held(arena, "red_bed"), 200, "the bot has its bed")
    assert held(arena, "oak_planks") == 10 and held(arena, "mutton") >= 3


@pytest.mark.alone
def test_gets_well_before_it_goes_on(bot, arena, commander, morning):
    """Something has hurt it. It closes itself in, heals as the server does it, and opens the hut again."""
    arena(f"clear {BOT}", f"item replace entity {BOT} inventory.5 with dirt 20", f"effect clear {BOT}",
          "gamerule natural_health_regeneration true")
    commander.say("live")
    bot.wait_for("start: live on my own")
    arena(f"damage {BOT} 14 minecraft:generic")
    wait_until(lambda: "I hide until I am well" in bot.log, 20, "it hides")
    assert arena.health() < 12  # it can be at 12 again before it is closed in
    wait_until(lambda: is_closed_in(arena), 40, "it is closed in")
    bot.wait_for("I go on, health", 90)
    assert arena.health() >= 15
    wait_until(lambda: not is_closed_in(arena), 40, "it comes out again")


@pytest.mark.alone
def test_heals_fast_with_steaks(bot, arena, commander, morning):
    """The server heals one point in half a second when nothing more fits into the stomach and saturation is left,
    otherwise one in four seconds. A steak is eaten in 1.6 seconds and gives the saturation for 8 points: that is
    6 seconds from 8 to 16. Who eats only with less than 18 food waits at least 8 seconds before that."""
    arena(f"clear {BOT}", f"effect clear {BOT}", "gamerule natural_health_regeneration true",
          "difficulty easy", f"effect give {BOT} hunger 60 100 true")  # in peace it is never hungry
    try:
        wait_until(lambda: food_of(arena) <= 19, 40, "it has used up its saturation")
        arena(f"effect clear {BOT} hunger", f"give {BOT} cooked_beef 5", f"damage {BOT} 12 minecraft:generic")
        start, food = time.monotonic(), food_of(arena)
        assert food >= 18, "it is not hungry"
        wait_until(lambda: arena.health() >= 16, 90, "it is well")
        took = time.monotonic() - start
        wait_until(lambda: arena.health() >= 19, 90, "it is quite well")
        print("TOOK", round(took, 1), round(time.monotonic() - start, 1), "STEAKS", 5 - held(arena, "cooked_beef"),
              "FOOD", food)
        assert took < 11 and held(arena, "cooked_beef") >= 2
        arena(f"effect give {BOT} instant_health 1 4")
        time.sleep(2)  # until it knows that, and a meal that it has begun is over
        left = held(arena, "cooked_beef")
        time.sleep(5)
        assert held(arena, "cooked_beef") == left, "it wastes none when it is well"
    finally:
        arena("difficulty peaceful")


@pytest.mark.alone
def test_cooks_the_chicken_that_it_does_not_eat_raw(arena, commander, morning):
    """It went hungry and looked for new land with 30 raw chickens, coal and a furnace: they can make ill when raw."""
    bot = join(arena)
    try:
        arena("difficulty easy", f"effect give {BOT} hunger 60 100 true")
        wait_until(lambda: food_of(arena) <= 13, 60, "it is hungry")
        arena(f"effect clear {BOT} hunger", *(f"give {BOT} {item}" for item in (
            "white_bed", "chicken 30", "oak_planks 10", "dirt 24", "stone_pickaxe", "stone_sword", "stone_axe",
            "torch 16", "furnace", "crafting_table", "coal 5")))
        grow(arena, (8, 6), (-7, 7), (2, 13))
        commander.say("live")
        bot.wait_for("next: smelt at my furnace cooked_chicken 8", 20)
        wait_until(lambda: food_of(arena) >= 18, 150, lambda: f"it has eaten, its food is {food_of(arena)}")
        assert "eat cooked_chicken" in bot.log and "eat chicken," not in bot.log
    finally:
        arena("difficulty peaceful")
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_cooks_its_meat_beside_other_work(arena, commander, morning):
    """It has raw meat, coal and a furnace. The server cooks a piece in 10 seconds, and the bot works meanwhile.
    Five of seven, as it keeps two to eat meanwhile."""
    bot = join(arena, options=())
    try:
        arena(*(f"give {BOT} {item}" for item in (
            "white_bed", "beef 7", "oak_planks 10", "dirt 24", "stone_pickaxe", "stone_sword", "stone_axe",
            "torch 16", "furnace", "crafting_table", "coal 3")))
        grow(arena, (8, 6), (-7, 7), (2, 13))
        bot.wait_for("is under way for", 90)
        # "done: fetch" is in the log also when it was there too early
        wait_until(lambda: held(arena, "cooked_beef") >= 4, 120, "it has its meat")
        meanwhile = bot.log.partition("is under way for")[2].partition("next: fetch cooked_beef")[0]
        assert re.search(r"done: (?!smelt)", meanwhile), "it has done something else before it goes there"
        assert held(arena, "beef") <= 2
        if not bot.count("my home is at"):
            assert takes_away(arena, "furnace") == 1, "its furnace stays"
    finally:
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_gets_well_while_its_meat_cooks(arena, commander, morning):
    """It is hit when its meat is in the furnace. With 18 food the server heals, and each point of health costs 1.5
    food: so after a few it needs something to eat, and does not get well before that."""
    bot = join(arena, options=())
    arena("gamerule natural_health_regeneration true", "difficulty easy")
    try:
        arena(f"effect give {BOT} hunger 60 100 true")
        wait_until(lambda: food_of(arena) <= 18, 40, "it is a little hungry")
        arena(f"effect clear {BOT} hunger", *(f"give {BOT} {item}" for item in (
            "white_bed", "oak_planks 10", "dirt 24", "stone_pickaxe", "stone_sword", "stone_axe", "torch 16",
            "crafting_table", "coal 3", "furnace", "beef 5")))
        bot.wait_for("is under way for", 60)
        raw = held(arena, "beef")
        arena(f"damage {BOT} 13 minecraft:generic")
        start = time.monotonic()
        wait_until(lambda: arena.health() >= 12, 90, "it gets well")
        half = time.monotonic() - start
        wait_until(lambda: arena.health() >= 16, 90, "it is well")
        print("TOOK", round(half, 1), round(time.monotonic() - start, 1), "RAW", raw, "FOOD", food_of(arena))
        assert raw >= 2, "it keeps something to eat"
        assert half < 40, "it does not wait for its meat"
    finally:
        arena("difficulty peaceful")
        print(bot.log)
        bot.stop()


@pytest.mark.alone
def test_gets_well_with_rotten_flesh(bot, arena, commander, night):
    """It has nothing else to eat. The flesh makes it hungrier for a while, and fills more than that costs."""
    arena(f"clear {BOT}", f"item replace entity {BOT} inventory.5 with dirt 20", f"effect clear {BOT}",
          "gamerule natural_health_regeneration true", f"effect give {BOT} hunger 60 100 true")
    wait_until(lambda: food_of(arena) <= 12, 40, "it is hungry")
    arena(f"effect clear {BOT} hunger", f"give {BOT} rotten_flesh 10", f"damage {BOT} 12 minecraft:generic")
    commander.say("live")
    wait_until(lambda: is_closed_in(arena), 40, "it is closed in")
    assert arena.health() < 14
    wait_until(lambda: arena.health() >= 16, 120, "it is well")
    print("FLESH", 10 - held(arena, "rotten_flesh"), "FOOD", food_of(arena), "HEALTH", arena.health())
    assert is_closed_in(arena) and held(arena, "rotten_flesh") > 0


@pytest.mark.alone
def test_eats_and_gets_well_in_cover(healthy, arena, commander, night):
    """A skeleton in a pen sees it only when it steps out of its niche. It did that again and again, hurt and hungry,
    and the flight never ended."""
    y = FLOOR
    healthy.teleports += 1
    arena("time set noon", f"clear {BOT}", f"effect clear {BOT}", "gamerule natural_health_regeneration true",
          f"tp {BOT} ~-2.5 {y} 0.5", f"fill ~-2 {y} -6 ~4 {y + 3} 9 stone", f"fill ~-2 {y} 0 ~-2 {y + 1} 0 air",
          f"fill ~-6 {y} 7 ~-4 {y} 9 oak_fence", f"setblock ~-5 {y} 8 air", f"effect give {BOT} hunger 60 100 true")
    wait_until(lambda: food_of(arena) <= 11, 40, "it is hungry")
    arena(f"effect clear {BOT} hunger", f"damage {BOT} 12 minecraft:generic",
          f"summon skeleton ~-4.5 {y} 8.5 {{PersistenceRequired:1b,Tags:[mob],"
          'equipment:{mainhand:{id:"bow"},head:{id:"netherite_helmet"}}}',
          f"item replace entity {BOT} inventory.5 with dirt 20", f"give {BOT} porkchop 8")
    commander.say("live")
    wait_until(lambda: held(arena, "porkchop") < 8, 30, "it eats")
    wait_until(lambda: is_closed_in(arena), 30, "it is closed in")
    assert arena.distance(-1.5, 0.5) < 1, "where it is"
    wait_until(lambda: arena.health() >= 16, 90, "it is well")
    assert is_closed_in(arena) and mobs_of(arena) == 1 and "I am dead" not in healthy.log


@pytest.mark.alone
def test_looks_only_for_food_when_it_cannot_heal(bot, arena, commander, morning):
    """It is hurt and has only spider eyes, which are poison. The tree beside it has to wait until it has a meal."""
    grow(arena, (6, 5))
    arena("difficulty easy", f"clear {BOT}", f"effect clear {BOT}",
          f"effect give {BOT} instant_health 1 4", f"effect give {BOT} hunger 60 100 true")
    try:
        wait_until(lambda: food_of(arena) <= 12, 40, "it is hungry")
        arena(f"effect clear {BOT} hunger", f"give {BOT} spider_eye 5", f"damage {BOT} 12 minecraft:generic")
        wait_until(lambda: arena.health() == 8, 10, "it is hurt")
        time.sleep(0.5)  # until it knows that
        commander.say("live")
        bot.wait_for("I look for get more meat", 20)
        time.sleep(8)
        assert "next: get more logs" not in bot.log
        arena(f"give {BOT} cooked_beef 5")
        bot.wait_for("next: get more logs", 120)
    finally:
        arena("difficulty peaceful", f"effect give {BOT} instant_health 1 4")


@pytest.mark.alone
def test_leaves_a_hut_of_stone_without_a_pickaxe(bot, arena, commander, morning):
    """A block takes 10 seconds by hand and gives nothing. It digs two, and leaves the others."""
    arena(f"clear {BOT}", f"item replace entity {BOT} inventory.5 with cobblestone 20", f"effect clear {BOT}",
          "gamerule natural_health_regeneration true")
    commander.say("live")
    bot.wait_for("start: live on my own")
    arena(f"damage {BOT} 14 minecraft:generic")
    bot.wait_for("I go on, health", 90)
    bot.wait_for("done: open my hut after", 130)
    assert int(re.search(r"done: open my hut after (\d+) ticks", bot.log)[1]) < 600
    assert not is_closed_in(arena)


@pytest.mark.alone
@pytest.mark.parametrize("armor", [None, "iron"])
def test_hides_sooner_in_a_dark_cave(bot, arena, commander, morning, armor):
    """With 12 health it goes on by day or in iron, but not where monsters appear. Hungry it eats first."""
    arena(f"fill ~-8 {FLOOR} ~-8 ~8 {FLOOR + 6} ~8 stone", f"fill ~-4 {FLOOR} ~-4 ~4 {FLOOR + 2} ~4 air",
          f"fill ~5 {FLOOR} ~ ~8 {FLOOR + 1} ~ air",  # the way out, or it would dig one
          f"clear {BOT}", f"item replace entity {BOT} inventory.5 with dirt 20",
          f"item replace entity {BOT} inventory.6 with cooked_beef 5", f"effect clear {BOT}",
          "gamerule natural_health_regeneration true")
    try:
        if armor:
            for slot, piece in (("head", "helmet"), ("chest", "chestplate"), ("legs", "leggings"), ("feet", "boots")):
                arena(f"item replace entity {BOT} armor.{slot} with {armor}_{piece}")
        else:
            arena("difficulty easy", f"effect give {BOT} hunger 60 100 true")
            wait_until(lambda: food_of(arena) < 18, what="it is hungry")
            arena(f"effect clear {BOT} hunger")
        arena(f"damage {BOT} 8 minecraft:generic")
        commander.say("live")
        bot.wait_for("start: live on my own")
        if armor:
            time.sleep(8)
            assert "I hide until I am well" not in bot.log
            return
        wait_until(lambda: "I hide until I am well" in bot.log, 10, "it hides")
        bot.wait_for("I go on, health", 90)
        assert arena.health() >= 15 and bot.log.count("I hide until I am well") == 1
        assert "eat cooked_beef" in bot.log
    finally:
        arena("difficulty peaceful", f"fill ~-8 {FLOOR} ~-8 ~8 {FLOOR + 6} ~8 air")


def is_closed_in(arena):
    """On all sides and above."""
    x, y, z = arena.cell()
    return not any("Test passed" in arena(f"execute if block ~{x + dx} {y + dy} {z + dz} air")
                   for dx, dy, dz in ((1, 0, 0), (-1, 0, 0), (0, 0, 1), (0, 0, -1), (0, 2, 0)))


@pytest.mark.alone
def test_builds_its_way_out_of_a_well(bot, arena, commander, morning):
    """Three deep in water, and the rim is five above that. It places earth under its feet until it is out."""
    y = FLOOR
    arena(f"clear {BOT}", f"give {BOT} dirt 20", f"fill ~-4 {y} -4 ~5 {y + 7} 5 obsidian",
          f"fill ~0 {y} 0 ~1 {y + 7} 1 air", f"fill ~0 {y} 0 ~1 {y + 2} 1 water", f"tp {BOT} ~0.5 {y + 2} 0.5")
    bot.teleports += 1
    commander.say("live")
    wait_until(lambda: arena.cell()[1] == y + 8, 60, "the bot is out")
    assert arena.health() == 20 and 14 <= held(arena, "dirt") <= 16
    # In water its feet are hardly over the new block. When the answer comes late, it has sunk and the server lifts it.
    moved = bot.count("received location") - bot.teleports
    assert moved <= 1
    bot.teleports += moved
    assert is_whole(arena, "obsidian", (-4, y, -4), (5, y + 7, -1))


def test_goes_home_over_the_way_it_knows(bot, arena, commander):
    """Farther than one search, and round a wall."""
    commander.say("remember home")
    bot.wait_for("home is at", 10)
    x, _, z = arena.cell()
    arena(f"tp {COMMANDER} ~20 {FLOOR} ~")
    commander.say("follow")
    wait_until(lambda: arena.cell()[0] > x + 14, 30, "it comes")
    commander.say("go home")
    wait_until(lambda: abs(arena.cell()[0] - x) < 4 and abs(arena.cell()[2] - z) < 4, 40, lambda: arena.cell())


def test_fetches_its_things_after_it_has_died(arena, commander, morning):
    bot = join(arena, options=())
    try:
        arena(f"give {BOT} iron_sword", f"give {BOT} diamond 3", f"spawnpoint {BOT} ~ {FLOOR} ~")
        bot.wait_for("start: live on my own")
        time.sleep(2)
        arena(f"tp {BOT} ~9 {FLOOR} ~9")
        time.sleep(1)
        arena(f"kill {BOT}")
        bot.wait_for("I have been at", 60)
        wait_until(lambda: held(arena, "diamond") == 3 and held(arena, "iron_sword") == 1, 10, "it has its things")
    finally:
        print(bot.log)
        bot.stop()


def test_fetches_the_things_of_two_deaths(arena, commander, morning):
    """It dies again before it has fetched what it lost first. Both places are worth the way. They are far apart.
    For the first one it needs a weapon and food by then."""
    bot = join(arena, options=())
    try:
        arena(f"give {BOT} iron_sword", f"spawnpoint {BOT} ~ {FLOOR} ~")
        bot.wait_for("start: live on my own")
        for item, x in (("iron_sword", 18), ("diamond", -18)):
            arena(f"give {BOT} {item}", f"tp {BOT} ~{x} {FLOOR} ~9")
            time.sleep(1)
            lives = bot.count("start: live on my own")
            arena(f"kill {BOT}")
            wait_until(lambda n=lives: bot.count("start: live on my own") > n, 10, "it is back")
        arena(f"give {BOT} stone_sword", f"give {BOT} cooked_beef 3")
        wait_until(lambda: held(arena, "diamond") == 1 and held(arena, "iron_sword") == 2, 90, "it has its things")
    finally:
        print(bot.log)
        bot.stop()


def test_fetches_its_sword_and_not_a_string(arena, commander, morning):
    """It dies once more far from there, with nothing that it needs. That does not make it forget the sword. With empty
    hands it does not go again."""
    bot = join(arena, options=())
    try:
        arena(f"spawnpoint {BOT} ~ {FLOOR} ~")
        bot.wait_for("start: live on my own")
        for item, x in (("iron_sword", 18), ("string", -18)):
            arena(f"give {BOT} {item}", f"tp {BOT} ~{x} {FLOOR} ~9")
            time.sleep(1)
            lives = bot.count("start: live on my own")
            arena(f"kill {BOT}")
            wait_until(lambda n=lives: bot.count("start: live on my own") > n, 20, "it is alive again")
        time.sleep(6)
        assert "I have been at" not in bot.log and held(arena, "iron_sword") == 0
        arena(f"give {BOT} stone_sword", f"give {BOT} cooked_beef 3")
        wait_until(lambda: held(arena, "iron_sword") == 1, 60, "it has its sword")
        assert held(arena, "string") == 0
    finally:
        print(bot.log)
        bot.stop()


def test_does_not_run_back_with_empty_hands_to_where_it_died_twice(arena, commander, morning):
    """Something there kills it. With a sword and food it goes."""
    bot = join(arena, options=())
    try:
        arena(f"spawnpoint {BOT} ~ {FLOOR} ~")
        bot.wait_for("start: live on my own")
        for z in (9, -9):  # not where the first diamond lies
            arena(f"give {BOT} diamond", f"tp {BOT} ~9 {FLOOR} ~{z}")
            time.sleep(1)
            lives = bot.count("start: live on my own")
            arena(f"kill {BOT}")
            wait_until(lambda n=lives: bot.count("start: live on my own") > n, 20, "it is alive again")
        time.sleep(15)  # it needs about 6 to get there
        # It may explore past a diamond and pick it up, that is no way back.
        assert "I have been at" not in bot.log and "my things are not there any more" not in bot.log
        arena(f"give {BOT} stone_sword", f"give {BOT} cooked_beef 3")
        wait_until(lambda: held(arena, "diamond") == 2, 60, "it has its things")
    finally:
        print(bot.log)
        bot.stop()


def test_leaves_out_where_it_has_died_under_the_ground(arena, commander, morning, tmp_path):
    """It fetches its things once. After the second death it does not go there, also not with a sword and food and when
    it is started again, but the player can send it."""
    y, options = FLOOR, ("--memory", str(tmp_path))
    arena(f"fill ~-20 {y + 4} -20 ~20 {y + 5} 20 stone",  # and a chamber, so that no way leads past there
          f"fill ~5 {y} 5 ~13 {y + 3} 13 stone", f"fill ~6 {y} 6 ~12 {y + 3} 12 air", f"fill ~5 {y} 9 ~5 {y + 1} 9 air")
    bot = join(arena, options=options)
    log = ""
    try:
        arena(f"spawnpoint {BOT} ~ {y} ~")
        bot.wait_for("start: live on my own")
        arena(f"tp {BOT} ~9 {y} ~9")
        time.sleep(1)
        commander.say("remember trap")
        for is_first in (True, False):
            arena(f"clear {BOT}", f"give {BOT} diamond 3")
            time.sleep(1)
            lives = bot.count("start: live on my own")
            arena(f"tp {BOT} ~9 {y} ~9")
            time.sleep(0.2)  # until it knows that, but it walks on
            arena(f"kill {BOT}")
            wait_until(lambda n=lives: bot.count("start: live on my own") > n, 20, "it is alive again")
            if is_first:
                wait_until(lambda: held(arena, "diamond") == 3, 60, "it has its things")
        arena(f"give {BOT} stone_sword", f"give {BOT} cooked_beef 3")
        bot.wait_for("I leave out my things at", 20)
        time.sleep(10)  # it needs about 6 to get there
        assert held(arena, "diamond") == 0
        log = bot.log
        bot.stop()
        wait_until(lambda: BOT not in arena.players(), what="the bot left")
        bot = join(arena, options=options)
        bot.wait_for("I leave out my things at", 20)
        assert "I have died around" in bot.log and held(arena, "diamond") == 0
        commander.say("go trap")
        bot.wait_for("go to trap finished", 30)
    finally:
        print(log, bot.log)
        bot.stop()
        arena(f"fill ~-20 {y + 4} -20 ~20 {y + 5} 20 air strict")


def test_gets_food_before_its_things_when_it_cannot_heal(bot, arena, commander, morning):
    """It is hurt and hungry and has nothing to eat. It fetches them once it has had a meal."""
    arena("difficulty easy", f"clear {BOT}", f"effect clear {BOT}", f"spawnpoint {BOT} ~ {FLOOR} ~",
          f"give {BOT} diamond", f"tp {BOT} ~14 {FLOOR} ~9")
    try:
        time.sleep(2)
        arena(f"kill {BOT}")
        bot.wait_for("where I died is at", 10)
        wait_until(lambda: arena.health() == 20, 10, "it is alive again")
        bot.teleports += 2  # to there, and back to life
        arena(f"effect give {BOT} hunger 60 100 true")
        wait_until(lambda: food_of(arena) <= 12, 40, "it is hungry")
        arena(f"effect clear {BOT} hunger", f"damage {BOT} 12 minecraft:generic")
        wait_until(lambda: arena.health() == 8, 10, "it is hurt")
        time.sleep(0.5)  # until it knows that
        commander.say("live")
        bot.wait_for("I look for get more meat", 20)
        assert "I have been at" not in bot.log and held(arena, "diamond") == 0
        arena(f"give {BOT} cooked_beef 5")
        wait_until(lambda: held(arena, "diamond") == 1, 120, "it has its things")  # or picks them up in passing
    finally:
        arena("difficulty peaceful", f"effect give {BOT} instant_health 1 4")


def test_opens_a_door_from_a_vine(bot, arena, commander):
    """It comes down to the door on a vine and holds on to it, and who sneaks with something in the hand opens none."""
    y = FLOOR
    arena(f"fill ~-4 {y} 3 ~4 {y + 3} 3 stone", f"fill ~-4 {y} 1 ~-4 {y + 3} 9 stone",
          f"fill ~4 {y} 1 ~4 {y + 3} 9 stone", f"setblock ~0 {y} 3 oak_door[facing=south,half=lower]",
          f"setblock ~0 {y + 1} 3 oak_door[facing=south,half=upper]",
          f"fill ~-3 {y} 2 ~-1 {y} 2 stone", f"fill ~0 {y} 1 ~0 {y + 3} 1 stone", f"fill ~1 {y} 2 ~1 {y + 3} 2 stone",
          f"fill ~0 {y} 2 ~0 {y + 2} 2 vine[east=true]", f"give {BOT} iron_pickaxe")
    arena.sign(0, y, 7, "waypoint", BASE)
    show(arena, bot, 0, y, 7)
    go(arena, commander, 0, y, 7)
    assert "does not get open" not in bot.log


@pytest.mark.parametrize("facing", ["north", "west"])
def test_follows_through_a_door_and_closes_it(bot, arena, commander, facing):
    """There and back, in a wall round the bot."""
    x, z = (0, -3) if facing == "north" else (-3, 0)
    y = FLOOR
    arena(f"fill ~-3 {y} -3 ~3 {y + 2} 3 stone hollow", f"fill ~-2 {y} -2 ~2 {y + 2} 2 air",
          f"setblock ~{x} {y} {z} oak_door[facing={facing},half=lower]",
          f"setblock ~{x} {y + 1} {z} oak_door[facing={facing},half=upper]")

    def is_closed():
        return "Test passed" in arena(f"execute if block ~{x} {y} {z} oak_door[open=false]")
    for far in (3, 0):
        arena(f"tp {COMMANDER} ~{x * far} {y} {z * far}")
        commander.say("follow")
        wait_until(lambda far=far: math.dist(arena.position()[::2], arena.position(COMMANDER)[::2]) < 3.5, 20,
                   "it comes")
        wait_until(is_closed, 5, "it closes the door")
def test_wears_the_best_armor(bot, arena):
    """Also instead of a worse one, with a full inventory."""
    def wears(slot, name):
        return f"minecraft:{name}" in arena(f"data get entity {BOT} equipment.{slot}.id")
    arena(f"give {BOT} iron_chestplate", f"give {BOT} leather_boots", f"give {BOT} golden_helmet")
    wait_until(lambda: wears("chest", "iron_chestplate") and wears("feet", "leather_boots"), 10, "it wears them")
    arena(f"give {BOT} diamond_boots", f"give {BOT} iron_sword 36")
    wait_until(lambda: wears("feet", "diamond_boots") and wears("head", "golden_helmet"), 10, "it wears the better one")
    assert held(arena, "leather_boots") == held(arena, "iron_chestplate") == 1


def test_torch_beside_the_commander_in_the_evening(bot, arena, commander, morning):
    arena(f"give {BOT} torch 4", f"gamemode survival {COMMANDER}", "time set 13000")
    try:
        bot.wait_for("a torch for the commander at", 20)
        assert held(arena, "torch") == 3
        time.sleep(5)
        assert held(arena, "torch") == 3
    finally:
        arena(f"gamemode creative {COMMANDER}")


# ---- animals

def animal(arena, name, x, z, data=""):
    arena(f"summon {name} ~{x} {FLOOR} {z} {{Tags:[\"mob\"]{data}}}")


def two_more(arena, name, x=0.5, z=-6.5):
    """Somebody keeps them. The bot leaves the last two of a kind, so it only hunts when there are others."""
    for i in range(2):
        arena(f"summon {name} ~{x + 2 * i} {FLOOR} {z} {{NoAI:1b,CustomName:\"Berta\"}}")


@pytest.mark.alone
@pytest.mark.parametrize("name,item,sword", [
    ("cow", "beef", True), ("cow", "beef", False), ("pig", "porkchop", False), ("sheep", "mutton", True),
    ("chicken", "chicken", False)])
def test_hunts(bot, arena, commander, name, item, sword):
    """They run away from it. It takes the food to the commander."""
    if sword:
        arena(f"give {BOT} stone_sword")
    for x, z in ((6.5, 6.5), (-7.5, 7.5)):
        animal(arena, name, x, z)
    two_more(arena, name)
    arena(f"clear {COMMANDER}")
    before = commander.say(f"bring 2 {item}")
    answer(commander, before, f"bring 2 {item} finished", 120)
    count = int(re.search(r"Found (\d+)", arena(f"clear {COMMANDER} {item} 0"))[1])
    assert count == 2


@pytest.mark.alone
def test_leaves_the_last_two(bot, arena, commander):
    """So that there can be more. The calf is none of them, and the pig neither."""
    for x, z in ((4.5, 4.5), (-5.5, 6.5), (6.5, -5.5)):
        animal(arena, "cow", x, z)
    animal(arena, "cow", 3.5, 6.5, ",Age:-20000")
    animal(arena, "pig", 7.5, 2.5)
    time.sleep(1)
    before = commander.say("debug get 30 beef")
    answer(commander, before, "I leave the last two with beef", 90)
    time.sleep(1.5)  # who was killed stays there for a second
    assert len(healths(arena)) == 4 and held(arena, "beef") > 0


@pytest.mark.alone
def test_goes_on_after_an_animal_behind_a_wall(bot, arena, commander):
    """It goes round the end of the wall after the bot has seen it, and the way there takes longer than the five seconds
    for which the bot remembers it."""
    y = FLOOR
    arena(f"fill ~-20 {y} 4 ~14 {y + 4} 4 stone", f"tp {BOT} ~-17.5 {y} 0.5")
    bot.teleports += 1
    animal(arena, "cow", 17.5, 2.5, ",NoAI:1b")
    two_more(arena, "cow", x=-17.5)
    time.sleep(1)
    before = commander.say("debug get 1 beef")
    wait_until(lambda: arena.position()[0] > -15, 10, "it goes to the cow")
    arena(f"tp @e[tag=mob] ~13.5 {y} 8.5")
    answer(commander, before, "get 1 beef finished", 40)


@pytest.mark.alone
def test_leaves_animals_that_somebody_keeps(bot, arena, commander):
    y = FLOOR
    arena(f"fill ~4 {y} 4 ~9 {y} 9 oak_fence", f"fill ~5 {y} 5 ~8 {y} 8 air", f"setblock ~-6 {y} 6 oak_fence")
    animal(arena, "cow", 6.5, 6.5)
    animal(arena, "cow", -3.5, 7.5, ',CustomName:"Berta"')
    animal(arena, "cow", 2.5, 8.5, ",Age:-20000")
    animal(arena, "cow", -5.5, 5.5, f",leash:[I;{MIDDLE - 6},{y},6]")
    time.sleep(1)
    before = commander.say("debug get 1 beef")
    answer(commander, before, "cannot get to the other beef", 60)
    assert mobs_of(arena) == 4


@pytest.mark.alone
def test_opens_no_barn_to_hunt(arena, commander):
    """It sees the cow through a window and not all of the barn, and on the way round to the door it does not see it."""
    y = FLOOR
    arena(f"fill ~10 {y} -4 ~18 {y + 3} 4 stone", f"fill ~11 {y} -3 ~17 {y + 2} 3 air",
          f"fill ~11 {y} 0 ~13 {y + 2} 0 stone",
          f"setblock ~10 {y + 1} -2 glass", f"fill ~13 {y} 4 ~15 {y + 1} 4 glass",
          f"setblock ~14 {y} 4 oak_door[facing=south,half=lower]",
          f"setblock ~14 {y + 1} 4 oak_door[facing=south,half=upper]")
    animal(arena, "cow", 12.5, -1.8, ",NoAI:1b")
    two_more(arena, "cow", x=-7.5)
    bot = join(arena, x=-7)  # now: it would remember an open field there
    try:
        before = commander.say("debug get 1 beef")
        answer(commander, before, "I have 0 and ", 60)
        assert healths(arena) == ["10.0"]
        door = arena.rcon(f"execute if block {MIDDLE + 14} {y} 4 oak_door[open=false]")
        assert "passed" in door, f"it has opened the barn: {door}"
    finally:
        print(bot.log)
        bot.stop()


def healths(arena):
    """Of the living. Who was killed stays there for a second."""
    found = re.findall(r"([\d.]+)f", arena("execute as @e[tag=mob] run data get entity @s Health"))
    return [health for health in found if float(health) > 0]


@pytest.mark.alone
@pytest.mark.parametrize("has_name", [True, False])
def test_does_not_hit_who_stands_beside(bot, arena, commander, has_name):
    """A blow with a sword would hit both, also over the fence of a pen. So it takes the hand."""
    y = FLOOR
    arena(f"give {BOT} diamond_sword")
    if has_name:
        animal(arena, "cow", 5.5, 6.5, ',NoAI:1b,CustomName:"Berta"')
    else:
        arena(f"fill ~2 {y} 6 ~9 {y} 9 oak_fence", f"fill ~3 {y} 7 ~8 {y} 8 air")
        animal(arena, "cow", 5.5, 7.15, ",NoAI:1b")
    animal(arena, "cow", 5.5, 5.5 if has_name else 5.85, ",NoAI:1b")
    two_more(arena, "cow")
    time.sleep(1)
    before = commander.say("debug get 1 beef")
    answer(commander, before, "get 1 beef finished", 60)
    assert healths(arena) == ["10.0"]


@pytest.mark.alone
def test_leaves_animals_whose_meat_has_no_room(bot, arena, commander):
    """There is room for beef, but not for porkchops."""
    arena(f"give {BOT} beef", f"give {BOT} stone {35 * 64}")
    for x in (4.5, 6.5, 8.5):
        animal(arena, "pig", x, 5.5)
    time.sleep(1)
    before = commander.say("debug get 2 meat")
    answer(commander, before, "no room for the other meat", 60)
    assert healths(arena) == ["10.0"] * 3
    animal(arena, "cow", -7.5, 7.5)
    two_more(arena, "cow")
    time.sleep(1)
    before = commander.say("debug get 2 meat")
    answer(commander, before, "get 2 meat finished", 60)
    assert healths(arena) == ["10.0"] * 3


# ---- where it has not been

@pytest.mark.alone
def test_explores(bot, arena, commander):
    """Each time to another place. A pit two blocks deep, from which it could not come back, is on the way."""
    y = FLOOR
    arena(f"fill ~-9 {y - 2} 3 ~9 {y - 1} 6 air", f"fill ~-9 {y - 3} 3 ~9 {y - 3} 6 stone")
    places = [arena.cell()]
    for _ in range(3):
        ask(commander, "debug explore", timeout=60)
        here = arena.cell()
        assert here[1] == y and min(math.dist(here, place) for place in places) > 20
        places.append(here)
        arena(f"tp {COMMANDER} ~{here[0]} {y} {here[2]}")


def test_explores_elsewhere_when_the_place_is_flooded(bot, arena, commander):
    """In a corridor. The water comes to its longer end while the bot goes there."""
    y = FLOOR
    arena(f"fill ~-11 {y} -1 ~14 {y + 2} 1 glass", f"fill ~-10 {y} 0 ~13 {y + 1} 0 air")
    time.sleep(0.3)
    before = commander.say("debug explore")
    wait_until(lambda: arena.position()[0] > 4)
    arena(f"setblock ~13 {y} 0 water")
    answer(commander, before, "explore finished", timeout=60)
    assert arena.cell() == (-10, y, 0)


# ---- life and death

def test_respawns_and_continues(bot, arena, commander):
    y = FLOOR
    arena(f"spawnpoint {BOT} ~0 {y} 0")
    for x, n in ((6, 1), (-6, 2)):
        arena.sign(x, y, 6, "waypoint", str(n), TOUR)
    commander.say(f"rotate {TOUR}")
    arrives(arena, 6, y, 6)
    arena(f"kill {BOT}")
    bot.teleports += 1
    bot.wait_for("I am dead")
    wait_until(lambda: arena.health() == 20)
    seen = visits(arena, {(6, y, 6): 1, (-6, y, 6): 2}, 3)
    assert len(seen) == 3


def test_changes_dimension(bot, arena, commander):
    nether = f"execute in the_nether positioned {MIDDLE}.0 0.0 0.0 run "
    arena(nether + "forceload add ~0 0",
          nether + "fill ~-3 99 -3 ~3 99 12 stone", nether + "fill ~-3 100 -3 ~3 104 12 air",
          nether + f"tp {COMMANDER} ~0.5 100 -1.5", nether + f"tp {BOT} ~0.5 100 0.5")
    bot.teleports += 1
    bot.wait_for("dimension the_nether")
    arena.sign(0, 100, 9, "waypoint", BASE, before=nether)
    time.sleep(1)
    commander.say(f"go {BASE}")
    arrives(arena, 0, 100, 9)
    arena(f"tp {BOT} ~0.5 {FLOOR} 0.5", f"tp {COMMANDER} ~0.5 {FLOOR} -4.5")
    bot.teleports += 1
    time.sleep(2)
    answer(commander, commander.say(f"go {BASE}"), "cannot identify sign")


@pytest.mark.alone  # because of the rule
def test_holds_the_same_slot_after_death(bot, arena, commander):
    """The server keeps it when the inventory is kept, and does not say it."""
    arena(f"spawnpoint {BOT} ~0 {FLOOR} 0", f"item replace entity {BOT} hotbar.2 with bread",
          "gamerule keep_inventory true")
    try:
        answer(commander, commander.say("debug inventoryselect bread"), "finished")
        arena(f"kill {BOT}")
        bot.teleports += 1
        bot.wait_for("I am dead")
        wait_until(lambda: arena.health() == 20)
        assert arena.data(BOT, "SelectedItemSlot") == "2"
        time.sleep(0.5)
        # the click goes to the slot that the bot believes to hold
        arena(f"clear {BOT}", f"item replace entity {BOT} inventory.11 with apple",
              *(f"item replace entity {BOT} hotbar.{i} with stone" for i in range(9)))
        time.sleep(0.5)
        answer(commander, commander.say("debug inventoryselect apple"), "finished")
        assert arena.data(BOT, "SelectedItemSlot") == "2"
        assert '"minecraft:apple"' in arena.data(BOT, "SelectedItem")
    finally:
        arena("gamerule keep_inventory false")


def test_killed_again_before_the_command_goes_on(bot, arena, commander):
    arena(f"spawnpoint {BOT} ~0 {FLOOR} 0")
    before = commander.say("follow")
    answer(commander, before, "new goal behavior is following")
    for deaths in (1, 2, 3):
        arena(f"kill {BOT}")
        bot.teleports += 1
        wait_until(lambda deaths=deaths: bot.count("I am dead") == deaths)
        wait_until(lambda: arena.health() == 20)
        time.sleep(0.25)
    answer(commander, before, "I have died 3 times, no more following")
    time.sleep(2)
    assert bot.count("start: following") == 1


def test_keeps_the_speed_in_another_dimension(bot, arena, commander):
    """The server does not send again that the bot is slow."""
    nether = f"execute in the_nether positioned {MIDDLE}.0 0.0 0.0 run "
    arena(nether + "forceload add ~0 0", nether + "fill ~-3 99 -3 ~3 99 12 stone",
          nether + "fill ~-3 100 -3 ~3 104 12 air", f"attribute {BOT} movement_speed base set 0.03")
    try:
        time.sleep(0.5)
        arena(nether + f"tp {COMMANDER} ~0.5 100 -1.5", nether + f"tp {BOT} ~0.5 100 0.5")
        bot.teleports += 1
        bot.wait_for("dimension the_nether")
        arena.sign(0, 100, 9, "waypoint", BASE, before=nether)
        time.sleep(1)
        start = time.monotonic()
        commander.say(f"go {BASE}")
        arrives(arena, 0, 100, 9)
        assert time.monotonic() - start > 5  # it is 8 blocks at 1.3 blocks per second, usually 4.3
    finally:
        arena(f"attribute {BOT} movement_speed base reset")


def test_leaves_the_end(arena):
    """The first time, the server waits until the player has seen the credits."""
    name = f"end{WORKER}_{time.time_ns() // 10**6 % 10**10}"
    end = "execute in the_end positioned 1000.0 0.0 0.0 run "
    arena(end + "forceload add ~0 0", end + "fill ~-2 99 -2 ~2 99 2 stone", end + "fill ~-2 100 -2 ~2 103 2 air")
    bot = Bot(name=name)
    try:
        wait_until(lambda: name in arena.players())
        time.sleep(0.5)
        arena(f"gamemode survival {name}", end + f"tp {name} ~0.5 100 0.5")
        bot.wait_for("dimension the_end")
        time.sleep(1)
        arena(end + "setblock ~0 100 0 end_portal")
        wait_until(lambda: "overworld" in arena.data(name, "Dimension"), 10, "the bot is back")
        arena(f"tp {name} ~3.5 {FLOOR} 3.5")
        wait_until(lambda: arena.distance(3.5, 3.5, name) < 0.1, 5, "the bot moves")
        time.sleep(1)
        assert arena.distance(3.5, 3.5, name) < 0.1
        assert bot.log.count("dimension overworld") == 2
    finally:
        print(bot.log)
        bot.stop()


# ---- connection

def test_follows_again_when_commander_returns_later(bot, arena, commander):
    """As after a restart of the server."""
    commander.say("follow")
    wait_until(lambda: arena.distance(0.5, -8.5) < 3.5)
    arena(f"kick {BOT} restart")
    commander.close()
    wait_until(lambda: BOT not in arena.players())
    wait_until(lambda: BOT in arena.players() and COMMANDER not in arena.players())
    time.sleep(2.5)
    bot.teleports = bot.count("received location")
    returned = Player(HOST, PORT, COMMANDER)
    try:
        arena(f"tp {COMMANDER} ~10.5 {FLOOR} 8.5")
        wait_until(lambda: arena.distance(10.5, 8.5) < 3.5, what=f"the bot follows, it is {arena.position()}")
    finally:
        returned.close()


@pytest.mark.parametrize("event", ["kick", "death"])
@pytest.mark.parametrize("command", [
    f"go {BASE}", f"rotate {TOUR}", f"circulate {TOUR}", "follow", "look at me", "show cursor", "drop inventory",
], ids=lambda command: command.split()[0])  # the names of signs are not the same in all the workers of xdist
def test_every_command_goes_on(bot, arena, commander, command, event):
    y = FLOOR
    arena(f"spawnpoint {BOT} ~0 {y} 0")
    arena.sign(15, y, 6, "waypoint", BASE)
    for x, n in ((9, 1), (-9, 2)):
        arena.sign(x, y, 6, "waypoint", str(n), TOUR)
    if command == "drop inventory":  # one that takes long enough to be interrupted
        arena(f"item replace entity {BOT} armor.head with iron_helmet[enchantments={{binding_curse:1}}]")
    before = commander.say(command)
    answer(commander, before, "new goal behavior is " if command != "show cursor" else "cursor")
    time.sleep(1)
    before = len(commander.chat)
    arena(f"kick {BOT} restart" if event == "kick" else f"kill {BOT}")
    if event == "kick":
        wait_until(lambda: BOT not in arena.players())
        wait_until(lambda: BOT in arena.players())
        time.sleep(0.5)
        bot.teleports = bot.count("received location")
        arena(f"gamemode survival {BOT}")
    else:
        bot.teleports += 1
        bot.wait_for("I am dead")
        wait_until(lambda: arena.health() == 20)
    if command.startswith("go"):
        arrives(arena, 15, y, 6)
    elif TOUR in command:
        assert len(visits(arena, {(9, y, 6): 1, (-9, y, 6): 2}, 3)) == 3
    elif command == "drop inventory":
        answer(commander, before, "drop inventory f")  # finished or failed
    elif command == "show cursor":
        answer(commander, before, "cursor")
    else:
        arena(f"tp {COMMANDER} ~-10.5 {y} 8.5")
        if command == "follow":
            wait_until(lambda: arena.distance(-10.5, 8.5) < 3.5, what=f"the bot follows, it is {arena.position()}")
        else:
            answer(commander, before, f"new goal behavior is look at player {COMMANDER}")
    assert bot.process.poll() is None


def test_looks_up_at_commander(bot, arena, commander):
    arena(f"setblock ~0 {FLOOR + 5} 0 stone", f"tp {COMMANDER} ~0.5 {FLOOR + 6} 0.5")
    wait_until(lambda: re.findall(r"-?[\d.]+", arena.data(BOT, "Rotation"))[1] == "-90.0",
               what=f"it is {arena.data(BOT, 'Rotation')}")


def test_does_not_return_after_kick(arena):
    bot = join(arena)
    arena(f"kick {BOT} go away")
    try:
        bot.process.wait(5)
        raise AssertionError("a kick with an unknown reason should lead to a new connection")
    except Exception as e:
        assert "timed out" in str(e)
    assert "message: go away" in bot.log
    wait_until(lambda: BOT in arena.players(), what="the bot connected again")
    arena(f"kick {BOT}")
    assert bot.process.wait(10) == 1
    assert "Kicked by an operator" in bot.log or "disconnect.kicked" in bot.log


def test_banned(arena):
    arena(f"ban {BOT}")
    try:
        bot = Bot()
        assert bot.process.wait(20) == 1
        assert "disconnect.banned" in bot.log
    finally:
        arena(f"pardon {BOT}")


# ---- trees

def logs_of(server, name, kind="#minecraft:logs"):
    """How many the player has. The command only counts them when it is to remove none."""
    answer = server(f"clear {name} {kind} 0")
    return int(re.search(r"Found (\d+)", answer)[1]) if "Found" in answer else 0


def is_whole(server, block, first, last):
    """Whether every block of the box is there."""
    places = itertools.product(*(range(a, b + 1) for a, b in zip(first, last, strict=True)))
    return all("Test passed" in server(f"execute if block ~{x} {y} {z} {block}") for x, y, z in places)


def grow(server, *places, kind="oak"):
    for x, z in places:
        command = f"place feature minecraft:{kind} ~{x} {FLOOR} {z}"
        wait_until(lambda command=command: "Placed" in server(command), 5, "a tree has grown")
    time.sleep(0.3)  # until the players get it; a message in the chat can come sooner


@pytest.mark.alone
def test_gets_down_from_the_trunk_that_it_has_cut(bot, arena, commander):
    """The leaves go away meanwhile, and it stands on the rest of the trunk."""
    y = FLOOR
    arena(f"clear {BOT}", f"give {BOT} iron_axe")
    grow(arena, (8, 6), kind="birch")
    ask(commander, "debug get 1 birch_log", timeout=60)
    arena(f"fill ~4 {y} 2 ~12 {y + 10} 10 air replace #leaves")
    top = next(top for top in range(y + 9, y, -1) if "Test passed" in arena(f"execute if block ~8 {top} 6 birch_log"))
    assert top >= y + 4
    bot.teleports += 1
    arena(f"tp {BOT} ~8.5 {top + 1} 6.5", f"tp {COMMANDER} ~0.5 {y} 0.5")
    commander.say("follow")
    wait_until(lambda: arena.distance(0.5, 0.5) < 3.5, 40, "the bot is there")
    assert re.search("get out from .*through .*birch_log", bot.log) and arena.health() == 20


@pytest.mark.alone  # the bots of the others would take them
def test_brings_logs(bot, arena, commander):
    """From trees that have grown, and not from the wall of a house."""
    y = FLOOR
    arena(f"clear {COMMANDER}", f"fill ~3 {y} -3 ~3 {y + 2} 0 oak_log")
    grow(arena, (8, 6), (-7, 7), (2, 13))
    before = commander.say("bring 10 logs")
    answer(commander, before, "bring 10 logs finished", 150)
    wait_until(lambda: logs_of(arena, COMMANDER) == 10, 10, lambda: logs_of(arena, COMMANDER))
    assert is_whole(arena, "oak_log", (3, y, -3), (3, y + 2, 0))
    assert arena.health() == 20


def test_leaves_a_beam_at_a_tree_alone(bot, arena, commander):
    """Its posts stand alone, as trunks do. The other tree is far enough."""
    y = FLOOR
    arena(f"clear {COMMANDER}", f"item replace entity {BOT} inventory.5 with iron_axe",
          f"fill ~2 {y + 2} 5 ~8 {y + 2} 5 birch_log[axis=x]",
          *(f"fill ~{x} {y} 5 ~{x} {y + 1} 5 birch_log" for x in (2, 7)))
    grow(arena, (9, 5), (-7, 7), kind="birch")
    answer(commander, commander.say("bring 3 birch logs"), "bring 3 birch log finished", 60)
    assert is_whole(arena, "birch_log[axis=x]", (2, y + 2, 5), (8, y + 2, 5))
    assert all(is_whole(arena, "birch_log[axis=y]", (x, y, 5), (x, y + 1, 5)) for x in (2, 7))
    arena(f"setblock ~3 {y + 2} 5 air")
    assert not is_whole(arena, "birch_log[axis=x]", (2, y + 2, 5), (8, y + 2, 5))  # the check itself works
    wait_until(lambda: logs_of(arena, COMMANDER, "birch_log") == 3, 10)


def test_leaves_a_wall_at_a_tree_alone(bot, arena, commander):
    """Of wood with bark on all sides, which is in the tag of the logs too."""
    y = FLOOR
    arena(f"clear {COMMANDER}", f"item replace entity {BOT} inventory.5 with iron_axe",
          f"fill ~7 {y} 3 ~7 {y + 2} 7 birch_wood")
    grow(arena, (6, 5), (-7, 7), kind="birch")
    answer(commander, commander.say("bring 3 birch logs"), "bring 3 birch log finished", 60)
    assert is_whole(arena, "birch_wood", (7, y, 3), (7, y + 2, 7))
    assert "Test passed" in arena(f"execute if block ~6 {y} 5 birch_log")


@pytest.mark.parametrize("kind,axis", [("birch", "x"), ("jungle", "y")])
def test_leaves_a_wall_under_another_tree_alone(bot, arena, commander, kind, axis):
    """The lowest leaves of a grown oak are right above it. A bush in the jungle has such leaves, but only one log."""
    y, log = FLOOR, f"{kind}_log[axis={axis}]"
    arena(f"clear {COMMANDER}", f"item replace entity {BOT} inventory.5 with iron_axe",
          f"fill ~7 {y} 0 ~7 {y + 3} 0 dirt")
    wait_until(lambda: "Placed" in arena(f"place feature minecraft:oak ~7 {y + 4} 0"), 5, "a tree has grown")
    low = next(h for h in range(y + 4, y + 12) if "Test passed" in arena(f"execute if block ~5 {h} 0 oak_leaves"))
    arena(f"fill ~4 {y} 0 ~5 {low - 1} 0 {log}")
    grow(arena, (-7, 7), kind="birch" if kind == "birch" else "jungle_tree_no_vine")
    answer(commander, commander.say(f"bring 3 {kind} logs"), f"bring 3 {kind} log finished", 60)
    assert is_whole(arena, log, (4, y, 0), (5, low - 1, 0))


@pytest.mark.parametrize("distance", [0, 0.5, 1])
def test_does_not_pick_up_what_it_has_thrown(bot, arena, commander, distance):
    """When the commander stands so near that it would get it sooner than they do."""
    arena(f"clear {COMMANDER}", f"item replace entity {BOT} inventory.7 with oak_log 30",
          f"tp {COMMANDER} ~0.5 {FLOOR} {0.5 - distance}")
    time.sleep(0.5)
    answer(commander, commander.say("bring 20 logs"), "bring 20 logs finished", 60)
    wait_until(lambda: logs_of(arena, COMMANDER) == 20, 10, lambda: logs_of(arena, COMMANDER))
    assert logs_of(arena, BOT) == 10


def test_never_gives_more_than_was_asked_for(bot, arena, commander):
    """Also when somebody gives the bot another one in the middle of throwing."""
    arena(f"clear {COMMANDER}", f"item replace entity {BOT} inventory.7 with oak_log 32")
    time.sleep(0.5)
    before = commander.say("bring 20 logs")
    wait_until(lambda: logs_of(arena, BOT) < 32)
    arena(f"give {BOT} oak_log")
    answer(commander, before, "bring 20 logs finished", 60)
    wait_until(lambda: logs_of(arena, COMMANDER) == 20, 10, lambda: logs_of(arena, COMMANDER))
    assert logs_of(arena, BOT) == 13


def test_ends_the_walk_for_a_log_that_is_gone(bot, arena, commander):
    """Somebody else has it, or the bot has it already. It walked on to where the log had been."""
    arena(f"summon item ~14.5 {FLOOR} 0.5 {{Item:{{id:oak_log}},PickupDelay:10}}")
    commander.say("bring 1 logs")
    wait_until(lambda: arena.position()[0] > 3, 20, "the bot goes for the log")
    arena("kill @e[type=item]")
    time.sleep(2)
    assert arena.position()[0] < 10


@pytest.mark.parametrize("tunnel", [False, True], ids=["around", "through the leaves"])
def test_goes_on_when_a_tree_grows_over_the_way(bot, arena, commander, tunnel):
    """An order tries again on its own, the way home did not: that is in TestGoesOnWhenATreeGrowsOverTheWay."""
    y = FLOOR
    if tunnel:
        arena(f"fill ~-2 {y} -2 ~16 {y + 3} 2 bedrock", f"fill ~-1 {y} 0 ~15 {y + 1} 0 air")
    arena(f"clear {COMMANDER}", f"summon item ~14.5 {y} 0.5 {{Item:{{id:oak_log}},PickupDelay:10}}")
    time.sleep(0.5)
    commander.say("bring 1 logs")
    wait_until(lambda: arena.position()[0] > 4, 20, "the bot is on its way")
    wide = 0 if tunnel else 2
    arena(f"fill ~9 {y + 1} -{wide} ~9 {y + 1} {wide} oak_leaves[distance=1]")
    assert arena.position()[0] < 9
    wait_until(lambda: logs_of(arena, BOT) == 1, 15, lambda: arena.position())


@pytest.mark.parametrize("speed", [0.3, 0.45])
def test_picks_up_a_log_that_still_flies(bot, arena, commander, speed):
    """The server says where it is only when it appears and when it lands, up to four blocks away."""
    arena(f"clear {COMMANDER}")
    arena(f"summon item ~5 {FLOOR + 0.5} 2 {{Item:{{id:oak_log}},PickupDelay:10,Motion:[{speed}d,0.35d,0.1d]}}")
    answer(commander, commander.say("bring 1 logs"), "bring 1 logs finished", 30)
    wait_until(lambda: logs_of(arena, COMMANDER) == 1, 10)


def test_picks_up_a_log_that_ends_just_out_of_reach(bot, arena, commander):
    """It slides less than a fifth of a block, away from where the bot could have picked it up."""
    bot.teleports += 1
    arena(f"clear {COMMANDER}", f"tp {BOT} ~0.31 {FLOOR} 0.5")
    time.sleep(0.5)
    arena(f"summon item ~1.68 {FLOOR} 0.5 {{Item:{{id:oak_log}},PickupDelay:10,Motion:[0.015d,0.18d,0d]}}")
    answer(commander, commander.say("bring 1 logs"), "bring 1 logs finished", 30)
    wait_until(lambda: logs_of(arena, COMMANDER) == 1, 10)


@pytest.mark.parametrize("depth,stairs", [(1, False), (2, False), (2, True)])
def test_goes_for_logs_only_where_it_can_get_back(bot, arena, commander, depth, stairs):
    """The tree stands lower. A player jumps one block high, not two. The bot also sees the trees of the other tests."""
    y, kind = FLOOR, "acacia" if depth == 2 and not stairs else "oak"
    arena(f"clear {COMMANDER}", f"fill ~3 {y - depth} -20 ~20 {y - 1} 20 air", f"fill ~3 {y - depth - 1} -20 ~20 "
          f"{y - depth - 1} 20 stone")
    if stairs:
        arena(f"setblock ~3 {y - 2} 6 stone")
    grow_at = f"place feature minecraft:{kind} ~9 {y - depth} 0"
    arena(f"setblock ~9 {y - depth - 1} 0 grass_block")
    wait_until(lambda: "Placed" in arena(grow_at), 5, "a tree has grown")
    time.sleep(0.3)
    before = commander.say(f"bring 2 {kind}_log")
    if depth == 1 or stairs:
        answer(commander, before, "bring 2 oak log finished", 60)
        wait_until(lambda: logs_of(arena, COMMANDER) == 2, 10)
    else:
        # It goes around the hole first, to see whether a way leads down somewhere.
        answer(commander, before, "I have 0 and cannot get to the other acacia_log that I see, or not back", 120)
        assert arena.position(BOT)[1] == y
        arena(f"tp {COMMANDER} ~9 {y - depth} 4")
        commander.say("follow")
        wait_until(lambda: arena.distance(9, 4) < 4, 30, "the bot follows down")


def test_comes_down_from_a_ledge_for_a_log_on_the_ground(bot, arena, commander):
    """It cannot get back up, but from the ground it can get to the log and to the commander."""
    y = FLOOR
    bot.teleports += 2
    arena(f"clear {COMMANDER}", f"tp {BOT} ~0.5 {y} -5.5")  # so that nothing is built where it stands
    time.sleep(0.5)
    arena(f"fill ~-1 {y} -1 ~1 {y + 2} 1 stone")
    time.sleep(0.5)  # until the bot has the blocks that it is to stand on
    arena(f"tp {BOT} ~0.5 {y + 3} 0.5")
    arena(f"summon item ~6.5 {y} 0.5 {{Item:{{id:oak_log}},PickupDelay:10}}")
    time.sleep(0.5)
    answer(commander, commander.say("bring 1 logs"), "bring 1 logs finished", 40)
    wait_until(lambda: logs_of(arena, COMMANDER) == 1, 10)


def test_log_that_was_replaced_on_the_way(bot, arena, commander):
    """Of a wood that no other test has at the same time: the bot sees the trees of the other tests too."""
    y = FLOOR
    arena(f"clear {COMMANDER}", f"fill ~11 {y + 3} 4 ~13 {y + 5} 6 acacia_leaves[distance=1]",
          f"fill ~12 {y} 5 ~12 {y + 4} 5 acacia_log")
    time.sleep(0.3)
    before = commander.say("bring 1 acacia logs")
    wait_until(lambda: arena.position(BOT)[0] > 3)
    arena(f"fill ~12 {y} 5 ~12 {y + 4} 5 stripped_birch_log")
    answer(commander, before, "I have 0", 90)
    assert is_whole(arena, "stripped_birch_log", (12, y, 5), (12, y + 4, 5))


def test_wall_that_comes_before_the_log_while_it_digs(bot, arena, commander):
    """Without an axe a log takes three seconds."""
    y = FLOOR
    arena(f"clear {COMMANDER}", f"fill ~3 {y + 3} -1 ~5 {y + 5} 1 oak_leaves[distance=1]",
          f"fill ~4 {y} 0 ~4 {y + 4} 0 oak_log")
    time.sleep(0.3)
    logs = [f"execute if block ~4 {y + h} 0 oak_log" for h in range(5)]
    commander.say("bring 1 logs")
    time.sleep(1.3)
    left = sum("Test passed" in arena(log) for log in logs)
    arena(f"fill ~2 {y} -3 ~2 {y + 6} 3 stone")
    time.sleep(3)
    assert left == 5 and sum("Test passed" in arena(log) for log in logs) == 5
    assert is_whole(arena, "stone", (2, y, -3), (2, y + 6, 3))


def test_wall_of_the_same_logs_instead_of_the_tree(bot, arena, commander):
    y = FLOOR
    arena(f"clear {COMMANDER}", f"fill ~11 {y + 3} 4 ~13 {y + 5} 6 oak_leaves[distance=1]",
          f"fill ~12 {y} 5 ~12 {y + 4} 5 oak_log")
    time.sleep(0.3)
    before = commander.say("bring 1 oak logs")
    wait_until(lambda: arena.position(BOT)[0] > 3)
    arena(f"fill ~12 {y} 5 ~12 {y + 4} 5 air", f"fill ~12 {y} 1 ~12 {y + 4} 9 oak_log[axis=z]")
    answer(commander, before, "I have 0", 90)
    assert is_whole(arena, "oak_log[axis=z]", (12, y, 1), (12, y + 4, 9))


@pytest.mark.parametrize("delay", [0, 0.05, 0.1, 0.15, 0.2, 0.3])
@pytest.mark.parametrize("command", ["item replace entity {} player.cursor with oak_log 12", "give {} oak_log"])
def test_gets_logs_in_the_moment_of_throwing(bot, arena, commander, command, delay):
    arena(f"clear {COMMANDER}", f"item replace entity {BOT} inventory.7 with oak_log 20")
    time.sleep(0.5)
    before = commander.say("bring 1 logs")
    time.sleep(delay)
    arena(command.format(BOT))
    answer(commander, before, "bring 1 logs finished", 60)
    wait_until(lambda: logs_of(arena, COMMANDER) > 0, 5, "the commander has picked up something")
    time.sleep(0.5)
    assert logs_of(arena, COMMANDER) == 1


@pytest.mark.parametrize("delay", [0, 0.05, 0.1, 0.15, 0.2])
def test_is_moved_in_the_moment_of_throwing(bot, arena, commander, delay):
    """To the other side of the commander, looking away from them. When the bot throws in the same moment, before it
    can know that it was moved, the log lies behind it."""
    y = FLOOR
    arena(f"clear {COMMANDER}", f"item replace entity {BOT} inventory.7 with oak_log 20",
          f"tp {COMMANDER} ~3.5 {y} 0.5")
    time.sleep(0.5)
    before = commander.say("bring 1 logs")
    time.sleep(delay)
    arena(f"tp {BOT} ~6.5 {y} 0.5 -90 0")
    bot.teleports += 1
    text = wait_until(lambda: next((m for name, m in commander.chat[before:] if name == BOT and (
        "finished" in m or "did not get to you, they lie at" in m or "I have picked up" in m)), None), 60, "the end")
    time.sleep(0.5)
    has_it = "finished" in text
    assert has_it or delay >= 0.15, f"the bot was moved after {delay} s"
    assert logs_of(arena, COMMANDER) == has_it and logs_of(arena, BOT) == 19 + ("picked up" in text), text
    assert logs_on_the_ground(arena) == ("lie at" in text), text


@pytest.mark.alone
def test_says_what_it_picks_up_on_the_way(bot, arena, commander):
    """The commander walks away over what the bot has thrown to them, faster than they can pick it up."""
    y = FLOOR
    arena(f"clear {COMMANDER}", f"item replace entity {BOT} inventory.7 with oak_log 64",
          f"tp {COMMANDER} ~-3.5 {y} 0.5")
    time.sleep(0.5)
    before = commander.say("bring 32 logs")
    wait_until(lambda: logs_of(arena, BOT) < 64)
    taken_back, held = 0, logs_of(arena, BOT)
    for x in (-13, 12, -13):
        arena(f"tp {COMMANDER} ~{x}.5 {y} 0.5")
        end = time.monotonic() + 10
        while abs(arena.position(BOT)[0] - x) > 6 and time.monotonic() < end:
            time.sleep(0.02)
            now = logs_of(arena, BOT)
            taken_back, held = taken_back + max(0, now - held), now
    text = answer(commander, before, "I have picked up", 90)
    time.sleep(2.5)
    back = int(re.search(r"picked up (\d+) logs again", text)[1])
    lying = sum(int(count) for count in re.findall(r"(\d+) logs did not get to you, they lie at", text))
    assert taken_back and back == logs_of(arena, BOT) - 32, (taken_back, text)
    assert lying == logs_on_the_ground(arena) and logs_of(arena, COMMANDER) == 32 - back - lying, text


def logs_on_the_ground(arena):
    lying = arena.rcon(f"execute positioned {MIDDLE} {FLOOR} 0 as @e[type=item,distance=..30] "
                       "run data get entity @s Item.count")
    return sum(int(count) for count in re.findall(r"entity data: (\d+)", lying))


def test_throws_up_steps_with_a_hole_before_them(bot, arena, commander):
    """What hits the steps falls into the hole, two blocks below the commander."""
    y = FLOOR
    arena(f"clear {COMMANDER}", f"fill ~-9 {y} -6 ~-3 {y} 6 stone", f"fill ~-9 {y + 1} -6 ~-4 {y + 1} 6 stone",
          f"fill ~-2 {y - 1} -6 ~-2 {y - 1} -1 air", f"fill ~-2 {y - 1} 1 ~-2 {y - 1} 6 air",
          f"tp {COMMANDER} ~-3.6 {y + 2} 2.5", f"item replace entity {BOT} inventory.7 with oak_log 20",
          f"tp {BOT} ~-0.5 {y} 2.5")
    bot.teleports += 1
    time.sleep(0.5)
    before = commander.say("bring 12 logs")
    answer(commander, before, "bring 12 logs finished", 60)
    wait_until(lambda: logs_of(arena, COMMANDER) == 12, 8, lambda: logs_of(arena, COMMANDER))


@pytest.mark.parametrize("others", [0, 1, 3])
@pytest.mark.parametrize("is_near", [False, True])
def test_says_where_a_log_lies_that_the_commander_did_not_get(bot, arena, commander, others, is_near):
    """Two of the thrown ones come to lie somewhere else, perhaps on logs that were there before."""
    y = FLOOR
    x, z = MIDDLE + 5, 4
    arena(f"clear {COMMANDER}", f"tp {COMMANDER} ~-2.5 {y} 0.5",
          f"item replace entity {BOT} inventory.7 with oak_log 9")
    if others:
        arena.rcon(f'summon item {x} {y} {z} {{Item:{{id:"oak_log",count:{others}}},Tags:["moved"]}}')
    time.sleep(0.5)
    before = commander.say("bring 5 logs")
    moved = 0
    end = time.monotonic() + 20
    while moved < 2 and time.monotonic() < end:
        if "Teleported" in arena.rcon(f"execute positioned {MIDDLE} {y} 0 as @e[type=item,distance=..5,limit=1,"
                                      f"tag=!moved] run tp @s {x} {y} {z}"):
            moved += 1
            arena.rcon(f"execute positioned {x} {y} {z} run tag @e[type=item,distance=..1] add moved")
    assert moved == 2
    wait_until(lambda: logs_of(arena, COMMANDER) == 3, 8, lambda: logs_of(arena, COMMANDER))
    if is_near:  # the commander goes there and gets all
        arena(f"tp {COMMANDER} {x} {y} {z}")
        answer(commander, before, "bring 5 logs finished", 30)
        wait_until(lambda: logs_of(arena, COMMANDER) == 5 + others, 8, lambda: logs_of(arena, COMMANDER))
    else:
        text = answer(commander, before, "did not get to you", 30)
        assert f"2 logs did not get to you, they lie at <{x} {y} {z}>" in text
        assert logs_of(arena, COMMANDER) == 3 and logs_on_the_ground(arena) == 2 + others
    assert logs_of(arena, BOT) == 4


def test_crafts_without_a_table(bot, arena, commander):
    """From logs to a crafting table. The places for crafting are empty at the end."""
    arena(f"give {BOT} oak_log 2", f"give {BOT} birch_log 1")
    ask(commander, "debug craft 9 oak planks", end="do not have")  # not from birch
    assert (held(arena, "oak_planks"), held(arena, "oak_log"), held(arena, "birch_log")) == (8, 0, 1)
    ask(commander, "debug craft 1 birch planks")
    ask(commander, "debug craft 1 crafting table")
    ask(commander, "debug craft 5 stick")
    planks = held(arena, "oak_planks") + held(arena, "birch_planks")
    assert (planks, held(arena, "crafting_table"), held(arena, "stick")) == (4, 1, 8)
    ask(commander, "debug craft 1 furnace", end="I need a crafting table")


def test_crafts_at_a_table(bot, arena, commander):
    """More than a stack at once, from two kinds of stone, and what is left of the milk."""
    y = FLOOR
    arena(f"setblock ~3 {y} 3 crafting_table", f"give {BOT} cobblestone 13", f"give {BOT} blackstone 6",
          f"give {BOT} stick 40", f"give {BOT} coal 30", *[f"give {BOT} milk_bucket"] * 3, f"give {BOT} sugar 2",
          f"give {BOT} wheat 3", f"give {BOT} egg")
    at = f"at {MIDDLE + 3} {y} 3"
    ask(commander, f"debug craft 1 stone pickaxe {at}")
    ask(commander, f"debug craft 2 furnace {at}")
    ask(commander, f"debug craft 70 torch {at}")
    ask(commander, f"debug craft 1 cake {at}")
    assert held(arena, "cobblestone") + held(arena, "blackstone") == 0
    assert [held(arena, name) for name in ("stone_pickaxe", "furnace", "torch", "coal", "stick", "cake", "bucket")] == [
        1, 2, 72, 12, 20, 1, 3]
    ask(commander, f"debug craft 1 furnace {at}", end="do not have")


def test_crafts_nothing_that_would_fall_to_the_ground(bot, arena, commander):
    arena(*(f"item replace entity {BOT} inventory.{i} with dirt 64" for i in range(27)),
          *(f"item replace entity {BOT} hotbar.{i} with dirt 64" for i in range(8)),
          f"item replace entity {BOT} hotbar.8 with oak_log 2")
    time.sleep(0.5)
    ask(commander, "debug craft 4 oak planks", end="no room")
    time.sleep(0.5)
    assert (held(arena, "oak_log"), held(arena, "oak_planks")) == (2, 0)
    arena(f"item replace entity {BOT} hotbar.8 with honey_bottle 4")  # the empty bottles come back
    ask(commander, "debug craft 1 honey block", end="no room")
    time.sleep(0.5)
    assert (held(arena, "honey_bottle"), held(arena, "honey_block")) == (4, 0)
    assert "Test failed" in arena.rcon(f"execute positioned {MIDDLE} {FLOOR} 0 if entity @e[type=item,distance=..9]")


@pytest.mark.alone
def test_leaves_what_players_have_put_on_a_tree(bot, arena, commander):
    y = FLOOR
    grow(arena, (6, 5))
    arena(f"clear {COMMANDER}", f"setblock ~7 {y + 1} 5 oak_wall_sign[facing=east]",
          f"setblock ~5 {y} 5 wall_torch[facing=west]",
          f"setblock ~6 {y + 2} 4 stone",  # there is not always a leaf, and the command fails when nothing changes
          f"setblock ~6 {y + 2} 4 air",  # a frame falls down when there is a leaf in its place
          f"summon item_frame ~6 {y + 2} 4 {{Facing:2,Item:{{id:oak_log}}}}")
    time.sleep(0.5)
    before = commander.say("bring 5 logs")
    answer(commander, before, "bring 5 logs", 90)
    answer(commander, before, "I have", 90)
    assert is_whole(arena, "oak_wall_sign[facing=east]", (7, y + 1, 5), (7, y + 1, 5))
    assert is_whole(arena, "wall_torch[facing=west]", (5, y, 5), (5, y, 5))
    assert is_whole(arena, "oak_log", (6, y, 5), (6, y + 2, 5))
    frame = f"@e[type=item_frame,x={MIDDLE + 6},y={y + 2},z=4,distance=..2]"
    assert "Test passed" in arena.rcon(f"execute if entity {frame}")


@pytest.mark.alone
def test_does_not_cut_all_trees_when_it_gets_nothing(bot, arena, commander):
    grow(arena, (8, 6), (-7, 7), (2, 13), (-8, -8))
    arena(f"clear {COMMANDER}")
    before = commander.say("bring 1 logs")
    end = time.monotonic() + 100
    while not any(name == BOT and "are gone" in m for name, m in commander.chat[before:]):
        assert time.monotonic() < end, commander.chat[before:]
        arena.rcon(f"execute positioned {MIDDLE} {FLOOR} 0 run kill @e[type=item,distance=..40]")
        time.sleep(0.02)
    assert logs_of(arena, COMMANDER) == 0


def test_picks_up_while_it_hands_over(bot, arena, commander):
    """What lies there comes to the bot in the middle of throwing. The commander still gets as many as they wanted."""
    arena(f"clear {COMMANDER}", f"item replace entity {BOT} inventory.7 with oak_log 30",
          f"item replace entity {BOT} hotbar.3 with oak_log 20")
    before = commander.say("bring 40 logs")
    wait_until(lambda: logs_of(arena, BOT) < 50)
    x, _, z = arena.position(BOT)
    for _ in range(4):
        arena(f"summon item ~{x} {FLOOR} {z} {{Item:{{id:oak_log,count:3}},PickupDelay:2,Motion:[0.0,0.0,0.0]}}")
    answer(commander, before, "bring 40 logs finished", 60)
    wait_until(lambda: logs_of(arena, COMMANDER) == 40, 10, lambda: logs_of(arena, COMMANDER))
    wait_until(lambda: logs_of(arena, BOT) == 22, 10, lambda: logs_of(arena, BOT))


def test_commander_who_leaves_while_it_throws(bot, arena, commander):
    arena(f"clear {COMMANDER}", f"item replace entity {BOT} inventory.7 with oak_log 64")
    time.sleep(0.5)
    before = commander.say("bring 50 logs")
    wait_until(lambda: logs_of(arena, BOT) < 64)
    arena.rcon(f"tp {COMMANDER} {MIDDLE} 100 3000")
    time.sleep(3)
    held = logs_of(arena, BOT)
    assert held > 14
    arena(f"tp {COMMANDER} ~0.5 {FLOOR} -4.5")
    # What it threw just before they left stays on the ground or comes back to it, and is not thrown again. How much
    # that is depends on how fast they left.
    text = wait_until(lambda: next((m for name, m in commander.chat[before:] if name == BOT and (
        "finished" in m or "did not get" in m or "I have picked up" in m)), None), 60, "the end of the job")
    back = sum(int(count) for count in re.findall(r"picked up (\d+) logs again", text))
    lying = sum(int(count) for count in re.findall(r"(\d+) logs did not get to you", text))
    wait_until(lambda: logs_of(arena, COMMANDER) == 50 - back - lying, 5, lambda: (logs_of(arena, COMMANDER), text))
    assert logs_of(arena, BOT) == 14 + back and logs_on_the_ground(arena) == lying, text


def test_hands_over_many(bot, arena, commander):
    """The commander gets all of them without a step."""
    arena(f"clear {COMMANDER}", f"item replace entity {BOT} inventory.7 with oak_log 64",
          f"item replace entity {BOT} inventory.9 with birch_log 64")
    time.sleep(0.5)
    answer(commander, commander.say("bring 100 logs"), "bring 100 logs finished", 60)
    wait_until(lambda: logs_of(arena, COMMANDER) == 100, 10, lambda: logs_of(arena, COMMANDER))
    assert logs_of(arena, BOT) == 28


def test_brings_logs_with_an_axe(bot, arena, commander):
    """The one kind that was asked for, a part of a stack, and faster than with a hand."""
    arena(f"clear {COMMANDER}", f"item replace entity {BOT} inventory.5 with iron_axe",
          f"item replace entity {BOT} inventory.7 with birch_log 5")
    grow(arena, (6, 5), kind="birch")
    grow(arena, (-5, 5))
    time.sleep(0.5)
    before = commander.say("bring 7 birch logs")
    answer(commander, before, "bring 7 birch log finished", 60)
    wait_until(lambda: logs_of(arena, COMMANDER, "birch_log") == 7, 10, lambda: logs_of(arena, COMMANDER))
    assert logs_of(arena, COMMANDER, "oak_log") == 0
    assert "iron_axe" in arena.data(BOT, "SelectedItem")


@pytest.mark.parametrize("kind,height,text,result", [
    ("spruce", 4, "I have 4 and see no more trees with spruce_log", "not found"),
    ("jungle", 14, "and cannot get to the other jungle_log that I see", "no path"),
])
def test_says_when_there_are_not_enough_trees(bot, arena, commander, kind, height, text, result):
    """Of a tall tree the bot gets only the lower part. Each has its kind, the bot sees also the next places."""
    top = FLOOR + height
    arena(f"fill ~5 {top - 1} 4 ~7 {top} 6 {kind}_leaves[distance=1]",
          f"fill ~6 {FLOOR} 5 ~6 {top - 1} 5 {kind}_log")
    time.sleep(0.3)  # until the players get it
    answer(commander, commander.say(f"bring 60 {kind} logs"), text, 75)
    with open(ATTEMPTS, encoding="utf-8") as attempts:
        last = json.loads(attempts.readlines()[-1])
    assert (last["skill"], last["args"], last["result"]) == ("bring", {"what": f"{kind}_log", "count": 60}, result)
    assert last["ticks"] > 100
    answer(commander, commander.say("bring 5 saddles"), "I can only bring logs so far")

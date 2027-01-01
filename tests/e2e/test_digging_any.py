"""Breaking blocks for what falls out of them, against a real server."""

import re
import time

import pytest
from conftest import BOT, FLOOR
from test_using import ask, at, has, is_block

Y = FLOOR
SILK = "[enchantments={silk_touch:1}]"


def count_of(arena, kind):
    found = arena(f"execute positioned ~ {Y} ~ if entity @e[type={kind},distance=..30]")
    return int(re.findall(r"count: (\d+)", found)[0]) if "count" in found else int("passed" in found)


@pytest.mark.parametrize(("block", "gives", "remains"), [
    ("ice", ["iron_pickaxe"], "water"), ("ice", ["iron_pickaxe", f"wooden_shovel{SILK}"], "air")])
def test_ice_leaves_water_without_silk_touch(bot, arena, commander, block, gives, remains):
    """The bot takes the slower tool that prevents it."""
    arena(f"setblock ~4 {Y} 3 {block}", *(f"give {BOT} {tool}" for tool in gives))
    ask(commander, f"debug break {at(4, Y, 3)}")
    assert is_block(arena, 4, Y, 3, remains)


@pytest.mark.parametrize(("gives", "come"), [(["iron_pickaxe"], 1), (["iron_pickaxe", f"wooden_pickaxe{SILK}"], 0)])
@pytest.mark.alone
def test_silverfish_out_of_infested_stone(bot, arena, commander, gives, come):
    arena("difficulty easy")  # else it goes at once
    arena(f"setblock ~4 {Y} 3 infested_stone", *(f"give {BOT} {tool}" for tool in gives))
    try:
        ask(commander, f"debug break {at(4, Y, 3)}")
        assert count_of(arena, "silverfish") + ("defend myself" in bot.log) == come  # it can be dead already
    finally:
        arena("difficulty peaceful")
    assert bot.count("there comes a silverfish") == come


def test_breaks_for_the_drop_or_says_that_it_cannot(bot, arena, commander):
    arena(f"setblock ~4 {Y} 3 glass", f"give {BOT} iron_pickaxe")
    ask(commander, f"debug break drop {at(4, Y, 3)}", "nothing falls out")
    assert is_block(arena, 4, Y, 3, "glass")
    arena(f"give {BOT} wooden_axe{SILK}")
    ask(commander, f"debug break drop {at(4, Y, 3)}")
    assert is_block(arena, 4, Y, 3, "air")
    time.sleep(1)
    assert has(arena, "glass") or count_of(arena, "item") == 1


@pytest.mark.parametrize(("block", "wrong", "right", "item"), [
    ("cobweb", "iron_shovel", "iron_sword", "string"), ("snow_block", "iron_pickaxe", "iron_shovel", "snowball"),
    ("copper_block", "wooden_pickaxe", "stone_pickaxe", "copper_block"),
    ("packed_ice", "iron_pickaxe", f"iron_pickaxe{SILK}", "packed_ice"),
    ("deepslate_diamond_ore", "stone_pickaxe", "iron_pickaxe", "diamond"),
    ("obsidian", "iron_pickaxe", "diamond_pickaxe", "obsidian")])
def test_takes_the_tool_that_the_block_asks_for(bot, arena, commander, block, wrong, right, item):
    """The order is for one block, and it does not matter who has put it there."""
    arena(f"setblock ~4 {Y} 3 {block}", f"give {BOT} {wrong}")
    ask(commander, f"debug break drop {at(4, Y, 3)}", "nothing falls out")
    assert is_block(arena, 4, Y, 3, block)
    arena(f"give {BOT} {right}")
    ask(commander, f"debug break drop {at(4, Y, 3)}")
    assert is_block(arena, 4, Y, 3, "air")
    nbt = f'nbt={{Item:{{id:"minecraft:{item}"}}}}'
    lies = arena(f"execute positioned ~4.5 {Y} 3.5 if entity @e[type=item,distance=..5,{nbt}]")
    assert "passed" in lies or not has(arena, item, 0)

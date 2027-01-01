"""Using a thing on a block and along the look, against a real server."""

import re
import time

import pytest
from conftest import BOT, FLOOR, MIDDLE, wait_until

Y = FLOOR


def ask(commander, command, end="finished", timeout=40):
    """Say it, and wait until the bot has done it or says why not."""
    time.sleep(0.3)  # until the bot gets the blocks
    before = len(commander.chat)
    commander.say(command)

    def said():
        return [text for name, text in commander.chat[before:] if name == BOT]
    ends = f"{end}|finished|did not|don't have|does not|I do not|has not|there is|cannot"
    wait_until(lambda: any(re.search(ends, text) for text in said()), timeout, lambda: f"{command}: {said()}")
    assert any(re.search(end, text) for text in said()), said()


def at(x, y, z):
    return f"{MIDDLE + x} {y} {z}"


def is_block(arena, x, y, z, block):
    return "Test passed" in arena(f"execute if block ~{x} {y} {z} {block}")


def has(arena, item, count=1, rest=""):
    """Exactly so many, with all their data."""
    found = arena(f"clear {BOT} {item}{rest} 0")
    return (int(number[0]) if (number := re.findall(r"\d+", found)) and "No items" not in found else 0) == count


@pytest.mark.parametrize("liquid", ["water", "lava", "powder_snow"])
def test_pours_and_fills_a_bucket(bot, arena, commander, liquid):
    """Out into a hole, where it does not flow away, and in again."""
    arena(f"setblock ~4 {Y - 1} 0 air", f"give {BOT} {liquid}_bucket")
    ask(commander, f"debug pour {liquid} bucket {at(4, Y - 1, 0)}")
    source = f"{liquid}[level=0]" if liquid != "powder_snow" else liquid
    assert is_block(arena, 4, Y - 1, 0, source)
    assert has(arena, "bucket") and has(arena, f"{liquid}_bucket", 0)
    ask(commander, f"debug fill bucket {at(4, Y - 1, 0)}")
    assert is_block(arena, 4, Y - 1, 0, "air")
    assert has(arena, "bucket", 0) and has(arena, f"{liquid}_bucket")


def test_fills_a_bottle(bot, arena, commander):
    """The source stays, and the bottle has water in it and nothing else."""
    arena(f"setblock ~4 {Y - 1} 0 water", f"give {BOT} glass_bottle 2")
    ask(commander, f"debug fill glass bottle {at(4, Y - 1, 0)}")
    assert is_block(arena, 4, Y - 1, 0, "water[level=0]")
    assert has(arena, "glass_bottle") and has(arena, "potion", 1, '[potion_contents={potion:"minecraft:water"}]')


def test_pours_into_a_slab_and_a_cauldron(bot, arena, commander):
    arena(f"setblock ~4 {Y} 2 oak_slab[type=bottom]", f"setblock ~4 {Y} -2 cauldron", f"give {BOT} water_bucket",
          f"give {BOT} lava_bucket")
    ask(commander, f"debug pour water bucket {at(4, Y, 2)}")
    assert is_block(arena, 4, Y, 2, "oak_slab[waterlogged=true]")
    ask(commander, f"debug pour lava bucket {at(4, Y, -2)}")
    assert is_block(arena, 4, Y, -2, "lava_cauldron")
    assert has(arena, "bucket", 2)
    ask(commander, f"debug fill bucket {at(4, Y, -2)}")
    assert is_block(arena, 4, Y, -2, "cauldron") and has(arena, "lava_bucket")


@pytest.mark.parametrize(("item", "before", "after"), [
    ("iron_hoe", "dirt", "farmland"), ("iron_hoe", "coarse_dirt", "dirt"), ("iron_shovel", "grass_block", "dirt_path"),
    ("iron_axe", "oak_log[axis=x]", "stripped_oak_log[axis=x]"), ("iron_axe", "oxidized_copper", "weathered_copper"),
    ("iron_axe", "waxed_copper_block", "copper_block"), ("honeycomb", "copper_block", "waxed_copper_block"),
    ("flint_and_steel", "candle[lit=false]", "candle[lit=true]")])
def test_uses_a_tool_on_a_block(bot, arena, commander, item, before, after):
    arena(f"setblock ~4 {Y} 3 {before}", f"give {BOT} {item} {2 if item == 'honeycomb' else 1}")
    ask(commander, f"debug useon {item} {at(4, Y, 3)}")
    assert is_block(arena, 4, Y, 3, after)
    assert has(arena, item, 1, "" if item == "honeycomb" else "[damage=1]")


@pytest.mark.parametrize(("item", "block", "above"), [
    ("iron_hoe", "stone", "air"), ("iron_hoe", "dirt", "glass"), ("iron_axe", "stripped_oak_log", "air"),
    ("bone_meal", "stone", "air")])
def test_says_that_it_is_refused(bot, arena, commander, item, block, above):
    """The server answers also when it does nothing. The next use works."""
    arena(f"setblock ~4 {Y} 3 {block}", f"give {BOT} {item}")
    if above != "air":
        arena(f"setblock ~4 {Y + 1} 3 {above}")
    ask(commander, f"debug useon {item} {at(4, Y, 3)}", "did not let me")
    assert is_block(arena, 4, Y, 3, block) and is_block(arena, 4, Y + 1, 3, above)
    assert has(arena, item, 1, "" if item == "bone_meal" else "[damage=0]")
    if item == "iron_hoe":
        arena(f"setblock ~4 {Y} -3 dirt")
        ask(commander, f"debug useon {item} {at(4, Y, -3)}")
        assert is_block(arena, 4, Y, -3, "farmland")


def test_fire_beside_a_campfire_that_burns(bot, arena, commander):
    """Something else than lighting it, but the server lets the bot do it. Above it is no place for a fire."""
    arena(f"setblock ~4 {Y} 3 campfire[lit=true]", f"give {BOT} flint_and_steel")
    ask(commander, f"debug useon flint_and_steel {at(4, Y, 3)}")
    assert has(arena, "flint_and_steel", 1, "[damage=1]")
    assert "filled 1 block" in arena(f"fill ~3 {Y} 2 ~5 {Y} 4 air replace fire")


def test_bone_meal_until_it_is_ripe(bot, arena, commander):
    """It looks for the wheat itself, and uses no more when it is ripe."""
    arena(f"setblock ~6 {Y - 1} 3 farmland[moisture=7]", f"setblock ~6 {Y} 3 wheat[age=0]", f"give {BOT} bone_meal 12")
    ask(commander, "debug make 1 block:wheat{age=7}")
    assert is_block(arena, 6, Y, 3, "wheat[age=7]")
    assert not has(arena, "bone_meal", 12) and not has(arena, "bone_meal", 0)
    ask(commander, f"debug useon bone meal {at(6, Y, 3)}", "did not let me")


def test_tills_the_ground_it_finds(bot, arena, commander):
    arena(f"give {BOT} iron_hoe")
    ask(commander, "debug make 3 block:farmland")
    assert has(arena, "iron_hoe", 1, "[damage=3]")
    assert "filled 3 block" in arena(f"fill ~-20 {Y - 1} -20 ~20 {Y - 1} 20 dirt replace farmland")


def test_lights_a_campfire_and_cooks(bot, arena, commander):
    """One that is out takes the food too and never cooks it, so the bot does not put it there."""
    arena(f"setblock ~4 {Y} 3 campfire[lit=false]", f"give {BOT} flint_and_steel", f"give {BOT} beef 6")
    ask(commander, "debug cook 1 cooked beef", "I do not see")
    assert has(arena, "beef", 6)
    ask(commander, f"debug set lit true {at(4, Y, 3)}", "does not get")  # a free hand does not light it
    ask(commander, f"debug useon flint and steel {at(4, Y, 3)}")
    assert is_block(arena, 4, Y, 3, "campfire[lit=true]")
    ask(commander, "debug cook 5 cooked beef", timeout=100)  # four, and then one
    assert has(arena, "cooked_beef", 5) and has(arena, "beef")


def test_lights_a_portal(bot, arena, commander):
    arena(f"fill ~4 {Y - 1} 5 ~7 {Y + 3} 5 obsidian", f"fill ~5 {Y} 5 ~6 {Y + 2} 5 air", f"give {BOT} flint_and_steel")
    ask(commander, f"debug useon flint and steel {at(5, Y - 1, 5)}")
    for x in (5, 6):
        for y in range(Y, Y + 3):
            assert is_block(arena, x, y, 5, "nether_portal[axis=x]")


def test_makes_obsidian_of_lava(bot, arena, commander):
    """Two pools in the ground. The water is in the bucket again, and not on the ground."""
    arena(f"setblock ~5 {Y - 1} 3 lava", f"setblock ~5 {Y - 1} -4 lava", f"give {BOT} water_bucket")
    ask(commander, "debug make 2 block:obsidian", timeout=60)
    assert is_block(arena, 5, Y - 1, 3, "obsidian") and is_block(arena, 5, Y - 1, -4, "obsidian")
    assert has(arena, "water_bucket")
    time.sleep(3)
    assert "No blocks" in arena(f"fill ~-20 {Y} -20 ~20 {Y} 20 air replace water")


def test_makes_bone_meal_in_a_composter(bot, arena, commander):
    """Some seeds are used up without luck, and it is ready a second after the last."""
    arena(f"setblock ~4 {Y} 3 composter", f"give {BOT} wheat_seeds 64")
    ask(commander, "debug make 1 block:composter{level=8}", timeout=90)
    assert is_block(arena, 4, Y, 3, "composter[level=8]")
    ask(commander, "debug make 1 bone meal")
    assert is_block(arena, 4, Y, 3, "composter[level=0]") and has(arena, "bone_meal")


def test_picks_berries(bot, arena, commander):
    arena(f"setblock ~4 {Y} 3 sweet_berry_bush[age=3]")
    ask(commander, "debug make 1 sweet berries")
    assert is_block(arena, 4, Y, 3, "sweet_berry_bush[age=1]")
    assert has(arena, "sweet_berries", 2) or has(arena, "sweet_berries", 3)


def test_sets_a_state(bot, arena, commander):
    arena(f"setblock ~4 {Y} 3 repeater[delay=1]", f"setblock ~4 {Y} -3 lever[face=floor,powered=false]")
    ask(commander, f"debug set delay 4 {at(4, Y, 3)}")
    assert is_block(arena, 4, Y, 3, "repeater[delay=4]")
    for value in ("true", "true", "false"):
        ask(commander, f"debug set powered {value} {at(4, Y, -3)}")
        assert is_block(arena, 4, Y, -3, f"lever[powered={value}]")


def test_takes_the_better_of_two(bot, arena, commander):
    """They have the same name, and one is in the hand."""
    arena(f"item replace entity {BOT} hotbar.0 with iron_pickaxe[damage=200]",
          f"item replace entity {BOT} inventory.5 with iron_pickaxe[damage=3]",
          f"item replace entity {BOT} hotbar.3 with iron_pickaxe[damage=90]")
    ask(commander, "debug inventoryselect iron pickaxe")
    assert '"minecraft:damage": 200' in arena.data(BOT, "SelectedItem")
    ask(commander, "debug inventoryselect best iron pickaxe")
    assert '"minecraft:damage": 3' in arena.data(BOT, "SelectedItem")

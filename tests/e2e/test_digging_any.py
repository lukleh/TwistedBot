"""Getting what falls out of blocks, and what the bot leaves alone, against a real server."""

import re
import time

import pytest
from conftest import BOT, FLOOR
from test_using import ask, at, has, is_block

Y = FLOOR
SILK = "[enchantments={silk_touch:1}]"


def left(arena, block, xs, y, zs):
    """How many of these cells have the block."""
    return sum(is_block(arena, x, y, z, block) for x in xs for z in zs)


def held(arena, item):
    found = arena(f"clear {BOT} {item} 0")  # there is a number in the name of the bot too
    return 0 if "No items" in found else int(re.findall(r"\d+", found)[0])


def count_of(arena, kind):
    found = arena(f"execute positioned ~ {Y} ~ if entity @e[type={kind},distance=..30]")
    return int(re.findall(r"count: (\d+)", found)[0]) if "count" in found else int("passed" in found)


# What is there, with which tool of those that it has, from the loot tables of the blocks.
@pytest.mark.parametrize(("item", "count", "block", "gives"), [
    ("poppy", 3, "poppy", []),
    ("peony", 2, "peony", []),
    ("wheat_seeds", 2, "short_grass", ["shears"]),  # with the shears the grass itself would fall
    ("short_grass", 3, "short_grass", ["iron_hoe", "shears"]),
    ("flint", 1, "gravel", ["iron_shovel"]),
    ("oak_sapling", 1, "oak_leaves[persistent=false,distance=1]", ["shears", "iron_hoe"]),
    ("oak_leaves", 3, "oak_leaves[persistent=false,distance=1]", ["iron_hoe", "shears"]),
    ("glowstone_dust", 5, "glowstone", []),
    ("glowstone", 2, "glowstone", ["iron_pickaxe", f"wooden_axe{SILK}"]),
    ("melon_slice", 4, "melon", ["iron_axe"]),
    ("pumpkin", 2, "pumpkin", []),
    ("ice", 3, "ice", ["iron_pickaxe", f"wooden_shovel{SILK}"]),
    ("packed_ice", 2, "packed_ice", [f"iron_pickaxe{SILK}"]),
    ("stone", 2, "stone", ["diamond_pickaxe", f"iron_pickaxe{SILK}"]),
    ("snowball", 3, "snow", ["iron_shovel"]),
    ("sweet_berries", 4, "sweet_berry_bush[age=3]", []),
    ("brown_mushroom", 2, "brown_mushroom", []),
    ("moss_carpet", 2, "moss_carpet", []),
    ("cactus", 1, "cactus", []),
    ("vine", 1, "vine[south=true]", ["shears"]),
])
def test_gets_what_falls_out(bot, arena, commander, item, count, block, gives):
    wide = 4 if item in ("flint", "oak_sapling", "wheat_seeds") else 2
    if item in ("brown_mushroom",):  # it stands only in the dark or on this
        arena(f"fill ~-20 {Y - 1} -20 ~20 {Y - 1} 20 mycelium")
    if item == "cactus":
        arena(f"fill ~5 {Y - 1} 3 ~9 {Y - 1} 9 sand", *(f"fill ~{x} {Y} 3 ~{x} {Y + 2} 3 cactus" for x in (5, 7, 9)))
    elif item == "vine":
        arena(f"fill ~5 {Y} 4 ~7 {Y + 2} 4 stone", f"fill ~5 {Y} 3 ~7 {Y + 2} 3 {block}")
    elif item == "peony":
        for x in (4, 6, 8):
            arena(f"setblock ~{x} {Y} 3 peony[half=lower] strict", f"setblock ~{x} {Y + 1} 3 peony[half=upper] strict")
    else:
        arena(f"fill ~{5 - wide // 2} {Y} 3 ~{5 + 2 * wide} {Y} {3 + 2 * wide} {block}")
    for tool in gives:
        arena(f"give {BOT} {tool}")
    ask(commander, f"debug get {count} {item}", timeout=170)
    assert held(arena, item) >= count
    if item == "ice":
        assert left(arena, "water", range(4, 10), Y, range(3, 8)) == 0
    assert arena.health() > 12


@pytest.mark.parametrize(("item", "block", "gives", "why"), [
    ("ice", "ice", ["diamond_pickaxe"], "no tool"), ("glowstone", "glowstone", ["diamond_pickaxe"], "no tool"),
    ("obsidian", "obsidian", ["iron_pickaxe"], "no tool"), ("bricks", "bricks", ["iron_pickaxe"], "somebody has built"),
    ("glass", "glass", [f"iron_pickaxe{SILK}"], "somebody has built"),
    ("wheat", "wheat[age=7]", [], "somebody has built"),
    ("oak_leaves", "oak_leaves[persistent=true]", ["shears"], "somebody has built"),
    ("poppy", "dandelion", [], "see no more")])
def test_says_why_it_gets_nothing(bot, arena, commander, item, block, gives, why):
    if item == "wheat":
        arena(f"fill ~4 {Y - 1} 3 ~6 {Y - 1} 5 farmland[moisture=7]")
    arena(f"fill ~4 {Y} 3 ~6 {Y} 5 {block}", *(f"give {BOT} {tool}" for tool in gives))
    ask(commander, f"debug get 1 {item}", why)
    assert left(arena, block, range(4, 7), Y, range(3, 6)) == 9


def test_goes_on_until_there_are_no_more(bot, arena, commander):
    arena(f"fill ~4 {Y} 3 ~6 {Y} 3 poppy")
    ask(commander, "debug get 5 poppy", "I have 3 and see no more")
    assert has(arena, "poppy", 3)


def test_spares_the_garden_and_the_house(bot, arena, commander):
    """The nearest flowers are beside a house, and the nearest log is a post of it."""
    arena(f"fill ~3 {Y} 3 ~6 {Y + 2} 3 oak_planks", f"fill ~3 {Y} 3 ~3 {Y + 2} 3 oak_log",
          f"fill ~3 {Y} 2 ~6 {Y} 2 poppy",
          f"setblock ~-9 {Y} 5 poppy", f"setblock ~-9 {Y} -5 oak_log", f"give {BOT} iron_axe", f"give {BOT} iron_hoe")
    ask(commander, "debug get 1 poppy")
    assert left(arena, "poppy", range(3, 7), Y, [2]) == 4 and is_block(arena, -9, Y, 5, "air")
    ask(commander, "debug make 1 block:stripped_oak_log")
    assert is_block(arena, -9, Y, -5, "stripped_oak_log")
    assert all(is_block(arena, 3, y, 3, "oak_log") for y in range(Y, Y + 3))
    ask(commander, "debug make 2 block:farmland")
    assert all(is_block(arena, x, Y - 1, z, "grass_block") for x in range(2, 8) for z in (2, 4))
    ask(commander, f"debug break drop {at(4, Y, 2)}")  # an order for one block
    assert left(arena, "poppy", range(3, 7), Y, [2]) == 3


@pytest.mark.parametrize(("crop", "item", "count"), [
    ("wheat", "wheat", 2), ("wheat", "wheat_seeds", 2), ("carrots", "carrot", 3), ("potatoes", "potato", 3)])
def test_harvests_only_what_is_ripe(bot, arena, commander, crop, item, count):
    """On its own field, and what is not ripe is nearer. Young carrots and seeds of young wheat would fall too."""
    arena(f"fill ~-20 {Y - 1} -20 ~20 {Y - 1} 20 stone", f"fill ~4 {Y - 1} 3 ~7 {Y - 1} 3 dirt", f"give {BOT} iron_hoe",
          f"setblock ~5 {Y - 1} 7 water")  # dry soil can be dirt again before it has made all four
    ask(commander, "debug make 4 block:farmland", timeout=60)
    arena(f"fill ~4 {Y - 1} 3 ~7 {Y - 1} 3 farmland[moisture=7]", f"fill ~4 {Y} 3 ~5 {Y} 3 {crop}[age=2]",
          f"fill ~6 {Y} 3 ~7 {Y} 3 {crop}[age=7]")
    ask(commander, f"debug get {count} {item}")
    assert held(arena, item) >= count
    ask(commander, f"debug get 30 {item}", "see no more" if item == "wheat" else "not ripe yet")
    assert left(arena, crop, [4, 5], Y, [3]) == 2 and left(arena, crop, [6, 7], Y, [3]) == 0


@pytest.mark.parametrize("plant", ["sugar_cane", "cactus", "bamboo"])
def test_leaves_the_root(bot, arena, commander, plant):
    """Also when nothing but the root is left."""
    arena(f"setblock ~5 {Y - 1} 4 sand", f"setblock ~6 {Y - 1} 4 water", f"fill ~5 {Y} 4 ~5 {Y + 2} 4 {plant}")
    ask(commander, f"debug get 5 {plant}", "the lowest part stays")
    time.sleep(1)
    assert is_block(arena, 5, Y, 4, plant) and is_block(arena, 5, Y + 1, 4, "air")
    assert held(arena, plant) > 0 or plant == "cactus"  # what falls on the rest of a cactus is gone


def test_gets_a_pad_from_the_shore(bot, arena, commander):
    arena(f"fill ~4 {Y - 1} 3 ~9 {Y - 1} 8 water", f"setblock ~4 {Y} 4 lily_pad", f"setblock ~7 {Y} 6 lily_pad")
    ask(commander, "debug get 2 lily pad", "would be lost")
    assert has(arena, "lily_pad") and is_block(arena, 7, Y, 6, "lily_pad")


def test_spares_what_stands_where_its_own_block_was(bot, arena, commander):
    arena(f"give {BOT} composter")
    ask(commander, "debug make 1 block:composter")
    x, z = next((x, z) for x in range(-6, 7) for z in range(-6, 7) if is_block(arena, x, Y, z, "composter"))
    arena(f"setblock ~{x} {Y} {z} bookshelf")
    ask(commander, "debug get 3 book", "somebody has built")
    assert is_block(arena, x, Y, z, "bookshelf")


def test_loses_only_one_in_a_cave_that_it_does_not_see(bot, arena, commander):
    arena(f"fill ~3 {Y - 4} 3 ~5 {Y - 2} 5 air", f"fill ~3 {Y - 1} 3 ~5 {Y - 1} 5 glowstone")
    ask(commander, "debug get 12 glowstone dust", "would be lost|hole")
    assert left(arena, "glowstone", range(3, 6), Y - 1, range(3, 6)) >= 7


def test_digs_the_obsidian_that_it_has_made(bot, arena, commander):
    arena(f"setblock ~5 {Y - 1} 3 lava", f"give {BOT} water_bucket", f"give {BOT} diamond_pickaxe")
    ask(commander, "debug make 1 block:obsidian", timeout=60)
    time.sleep(4)  # until the rest of the water is gone
    ask(commander, "debug get 1 obsidian", timeout=60)
    assert has(arena, "obsidian") and arena.health() == 20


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


def test_takes_a_nest_with_the_bees_in_it(bot, arena, commander):
    bee = '{entity_data:{id:"minecraft:bee"},ticks_in_hive:0,min_ticks_in_hive:6000}'
    arena(f"setblock ~4 {Y} 3 bee_nest{{bees:[{bee},{bee}]}}", f"give {BOT} iron_axe")
    ask(commander, "debug get 1 bee nest", "no tool")
    arena(f"give {BOT} wooden_axe{SILK}")
    ask(commander, "debug get 1 bee nest")
    assert has(arena, "bee_nest") and count_of(arena, "bee") == 0 and arena.health() == 20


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

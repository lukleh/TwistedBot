"""Using a thing on an animal, against a real server. The animals walk around as they like."""

import re

import pytest
from conftest import BOT, COMMANDER, FLOOR, MIDDLE, wait_until
from test_using import ask, has

NEAR = f"x={MIDDLE},y={FLOOR},z=0,distance=..30,sort=nearest"


def one(kind, more=""):
    return f"@e[type={kind},{NEAR},limit=1{more}]"


def summon(arena, kind, x, z, **data):
    """Without data the server makes it as in nature. With any, a goat does not get the time until its first big jump,
    and can stand still to prepare for that instead of going to its mate."""
    what = ",".join(f"{k}:{v}" for k, v in data.items())
    arena(f"summon {kind} ~{x} {FLOOR} {z}" + (f" {{{what}}}" if what else ""))


def count(arena, kind, more=""):
    """How many there are."""
    answer = arena(f"execute if entity @e[type={kind},{NEAR}{more}]")
    return int(number[0]) if (number := re.findall(r"Count: (\d+)", answer)) else 0


def nbt(data):
    return f",nbt={{{data}}}"


def held(arena, item, rest=""):
    """How many of it the bot has."""
    found = arena(f"clear {BOT} {item}{rest} 0")
    return int(re.findall(r"\d+", found)[0]) if "No items" not in found else 0


def test_shears_a_sheep(bot, arena, commander):
    """It takes the wool, and the sheep is alive. A sheared one and a lamb get no click. On stone: a sheep that eats
    grass has its wool again at once."""
    arena(f"fill ~-20 {FLOOR - 1} -20 ~20 {FLOOR - 1} 20 stone")
    summon(arena, "sheep", 6.5, 3.5, Color="14b")
    arena(f"give {BOT} shears")
    ask(commander, "debug animal shear sheep")
    assert count(arena, "sheep", nbt("Sheared:1b")) == 1
    assert 1 <= held(arena, "red_wool") <= 3
    assert has(arena, "shears", 1, "[damage=1]")
    ask(commander, "debug animal shear sheep", "is not what I wanted")
    arena(f"kill @e[type=sheep,{NEAR}]")
    summon(arena, "sheep", 5.5, 1.5, Age="-9000")
    ask(commander, "debug animal shear sheep", "is not what I wanted")
    assert has(arena, "shears", 1, "[damage=1]")


def test_gets_wool_of_one_colour(bot, arena, commander):
    """From those that have it, and from no other."""
    for i, colour in enumerate([0, 14, 0, 0]):
        summon(arena, "sheep", 4 + 2 * i, 5 - 3 * i, Color=f"{colour}b")
    arena(f"give {BOT} shears")
    ask(commander, "debug make 3 white wool", timeout=90)
    assert held(arena, "white_wool") >= 3 and held(arena, "red_wool") == 0
    assert count(arena, "sheep") == 4 and count(arena, "sheep", nbt("Color:14b,Sheared:0b")) == 1


@pytest.mark.parametrize(("kind", "data", "gets", "becomes"), [
    ("mooshroom", {"Type": '"red"'}, "red_mushroom", "cow"),
    ("mooshroom", {"Type": '"brown"'}, "brown_mushroom", "cow"),
    ("snow_golem", {}, "carved_pumpkin", "snow_golem")])
def test_shears_others(bot, arena, commander, kind, data, gets, becomes):
    summon(arena, kind, 5.5, 2.5, **data)
    arena(f"give {BOT} shears")
    ask(commander, f"debug make 1 {gets.replace('_', ' ')}", timeout=60)
    assert held(arena, gets) >= 1
    assert count(arena, becomes) == 1 and has(arena, "shears", 1, "[damage=1]")


def test_milks(bot, arena, commander):
    """Three buckets, one after the other. Two are filled and one is left. A calf gives nothing."""
    summon(arena, "cow", 6.5, 3.5)
    arena(f"give {BOT} bucket 3")
    ask(commander, "debug make 2 milk bucket")
    assert has(arena, "milk_bucket", 2) and has(arena, "bucket", 1)
    arena(f"kill @e[type=cow,{NEAR}]")
    summon(arena, "cow", 5.5, 1.5, Age="-9000")
    ask(commander, "debug animal milk cow", "is not what I wanted")
    assert has(arena, "bucket", 1)


def test_stew_from_a_mooshroom(bot, arena, commander):
    summon(arena, "mooshroom", 6.5, 3.5)
    arena(f"give {BOT} bowl 2")
    ask(commander, "debug make 2 mushroom stew")
    assert has(arena, "mushroom_stew", 2) and has(arena, "bowl", 0) and count(arena, "mooshroom") == 1


def test_scute_of_an_armadillo(bot, arena, commander):
    summon(arena, "armadillo", 6.5, 3.5)
    arena(f"give {BOT} brush")
    ask(commander, "debug make 1 armadillo scute")
    assert held(arena, "armadillo_scute") >= 1 and has(arena, "brush", 1, "[damage=16]")


@pytest.mark.parametrize("fish", ["cod", "salmon", "pufferfish", "tropical_fish", "axolotl", "tadpole"])
def test_takes_a_fish_out_of_the_water(bot, arena, commander, fish):
    arena(f"fill ~5 {FLOOR - 1} 2 ~7 {FLOOR - 1} 4 water", f"give {BOT} water_bucket")
    arena(f"summon {fish} ~6.5 {FLOOR - 1} 3.5")
    ask(commander, f"debug make 1 {fish.replace('_', ' ')} bucket", timeout=60)
    assert has(arena, f"{fish}_bucket") and has(arena, "water_bucket", 0) and count(arena, fish) == 0


def test_takes_a_sulfur_cube_into_a_bucket(bot, arena, commander):
    """An empty one. It hops around."""
    summon(arena, "sulfur_cube", 6.5, 3.5)
    arena(f"give {BOT} bucket")
    ask(commander, "debug make 1 sulfur cube bucket", timeout=60)
    assert has(arena, "sulfur_cube_bucket") and has(arena, "bucket", 0) and count(arena, "sulfur_cube") == 0


KINDS = {"cow": "wheat", "sheep": "wheat", "pig": "carrot", "chicken": "wheat_seeds", "rabbit": "carrot",
         "mooshroom": "wheat", "goat": "wheat", "armadillo": "spider_eye", "bee": "poppy", "camel": "cactus",
         "fox": "sweet_berries", "ocelot": "cod"}
TAME = {"wolf": "beef", "cat": "cod", "horse": "golden_carrot", "donkey": "golden_carrot", "llama": "hay_block"}


@pytest.mark.parametrize("kind", [*KINDS, *TAME])
def test_breeds_two(bot, arena, commander, kind):
    """A third one beside them gets nothing, and after that two of them rest."""
    food = (KINDS | TAME)[kind]
    for x, z in [(5.5, 2.5), (7.5, 0.5)]:
        tame = {}
        if kind in TAME:
            tame = {"Owner": owner(arena)} | ({"Tame": "1b"} if kind not in ("wolf", "cat") else {})
        if kind == "fox":  # the others run from a player who does not sneak, sometimes too far from each other
            tame = {"Trusted": f"[{owner(arena)}]"}
        summon(arena, kind, x, z, **tame)
    arena(f"give {BOT} {food} 5")
    ask(commander, f"debug animal breed {kind.replace('_', ' ')}", "breed 1 of .* finished", timeout=90)
    assert count(arena, kind) == 3
    assert has(arena, food, 3)
    ask(commander, f"debug animal breed {kind.replace('_', ' ')}", "I see no two")
    assert has(arena, food, 3) and count(arena, kind) == 3


def owner(arena):
    return re.search(r"\[I;[^\]]*\]", arena(f"data get entity {BOT} UUID"))[0]


def test_breeds_those_that_can(bot, arena, commander):
    """The nearest one has had a calf not long ago, which nobody says. It takes the others, and only its own kind."""
    summon(arena, "cow", 3.5, 2.5, Age=6000)
    summon(arena, "cow", 7.5, 3.5)
    summon(arena, "cow", 7.5, 0.5)
    summon(arena, "pig", 4.5, 0.5)
    arena(f"give {BOT} wheat 3")
    ask(commander, "debug animal breed cow", "breed 1 of .* finished", timeout=90)
    assert count(arena, "cow") == 4 and has(arena, "wheat", 1) and count(arena, "pig") == 1


def test_has_nothing_that_it_eats(bot, arena, commander):
    summon(arena, "cow", 5.5, 2.5)
    summon(arena, "cow", 5.5, 0.5)
    arena(f"give {BOT} carrot 5")
    ask(commander, "debug animal breed cow", "don't have")
    assert has(arena, "carrot", 5) and count(arena, "cow") == 2


def test_feeds_a_calf(bot, arena, commander):
    """It grows up sooner."""
    summon(arena, "cow", 5.5, 2.5, Age=-24000)
    arena(f"give {BOT} wheat 2")
    ask(commander, "debug animal feed cow")
    age = int(re.findall(r"-?\d+", arena(f"data get entity {one('cow')} Age"))[-1])
    assert -22000 < age < 0 and has(arena, "wheat", 1)


@pytest.mark.parametrize(("kind", "treat"), [("wolf", "bone"), ("cat", "salmon"), ("parrot", "melon_seeds")])
def test_tames(bot, arena, commander, kind, treat):
    """As often as it takes, and then it stops."""
    summon(arena, kind, 6.5, 2.5)
    arena(f"give {BOT} {treat} 64", f"give {BOT} {treat} 64")
    ask(commander, f"debug animal tame {kind}", "tame .* finished", timeout=120)
    left = held(arena, treat)
    assert owner(arena) in arena(f"data get entity {one(kind)} Owner")
    assert 128 - 60 <= left < 128
    ask(commander, f"debug animal tame {kind}")
    assert held(arena, treat) == left


def test_leads_and_lets_go(bot, arena, commander):
    summon(arena, "cow", 6.5, 3.5)
    arena(f"give {BOT} lead")
    ask(commander, "debug animal lead cow")
    assert "leash" in arena(f"data get entity {one('cow')}") and has(arena, "lead", 0)
    ask(commander, "debug animal lead cow", "on a lead already|don't have")
    ask(commander, "debug animal let go cow")
    wait_until(lambda: has(arena, "lead"), 5)
    assert "leash" not in arena(f"data get entity {one('cow')}")
    ask(commander, "debug animal let go cow", "on no lead")


@pytest.mark.parametrize("what", ["feed cow", "milk cow", "use wheat on cow", "dye sheep blue", "shear sheep"])
def test_leaves_one_on_its_lead(bot, arena, commander, what):
    """The server would take each of these clicks for the lead. Only a name goes before it."""
    kind = what.split()[-1] if "sheep" not in what else "sheep"
    summon(arena, kind, 4.5, 2.5)
    things = ["wheat", "bucket", "blue_dye", "shears", "name_tag[custom_name=Berta]"]
    arena(f"give {BOT} lead", *[f"give {BOT} {thing}" for thing in things])
    ask(commander, f"debug animal lead {kind}")
    ask(commander, f"debug animal {what}", "is on a lead")
    assert "leash" in arena(f"data get entity {one(kind)}")
    assert all(has(arena, thing) for thing in ["wheat", "bucket", "blue_dye"]) and has(arena, "shears", 1, "[damage=0]")
    ask(commander, f"debug animal name {kind} Berta")
    assert "leash" in arena(f"data get entity {one(kind)}") and has(arena, "name_tag", 0)


@pytest.mark.parametrize("kind", ["cow", "horse", "wolf"])
def test_lets_go_from_a_fence(bot, arena, commander, kind):
    """By the knot. A click on the animal would make the wolf sit, and the bot ride the horse."""
    arena(f"setblock ~6 {FLOOR} 3 oak_fence")
    more = {"wolf": {"Owner": owner(arena)}, "horse": {"Tame": "1b"}}.get(kind, {})
    summon(arena, kind, 5.5, 1.5, leash=f"[I;{MIDDLE + 6},{FLOOR},3]", **more)
    wait_until(lambda: count(arena, "leash_knot") == 1, 5)
    ask(commander, f"debug animal let go {kind}")
    wait_until(lambda: has(arena, "lead"), 5)
    assert "leash" not in arena(f"data get entity {one(kind)}") and count(arena, "leash_knot") == 0
    assert count(arena, kind, nbt("Sitting:1b")) == 0


def test_lets_go_of_no_other(bot, arena, commander):
    """Two on one knot would both come along."""
    arena(f"setblock ~6 {FLOOR} 3 oak_fence")
    for x in (4.5, 7.5):
        summon(arena, "cow", x, 1.5, leash=f"[I;{MIDDLE + 6},{FLOOR},3]")
    ask(commander, "debug animal let go cow", "cannot untie")
    assert count(arena, "leash_knot") == 1 and has(arena, "lead", 0)


def test_refused_food_leaves_the_wolf_standing(bot, arena, commander):
    """Both have had a pup not long ago. An own wolf sits down for what it does not take. The bot gets it up."""
    for z in (1.5, 3.5):
        summon(arena, "wolf", 4.5, z, Owner=owner(arena), Age=6000)
    arena(f"give {BOT} beef 5")
    ask(commander, "debug animal breed wolf", "did not take|I see no two", timeout=60)
    wait_until(lambda: count(arena, "wolf", nbt("Sitting:1b")) == 0, 3)
    assert has(arena, "beef", 5)


def test_breeds_no_wolves_that_sit(bot, arena, commander):
    for z in (0.5, 6.5):
        summon(arena, "wolf", 4.5, z, Owner=owner(arena), Sitting="1b")
    arena(f"give {BOT} beef 5")
    ask(commander, "debug animal breed wolf", "I see no two")
    assert has(arena, "beef", 5) and count(arena, "wolf", nbt("Sitting:1b")) == 2


def test_breeds_two_that_can_meet(bot, arena, commander):
    """A fence is between the nearest ones. They get no wheat."""
    arena(f"fill ~6 {FLOOR} -20 ~6 {FLOOR} 20 oak_fence", f"fill ~3 {FLOOR} -2 ~3 {FLOOR} 2 oak_fence",
          f"fill ~3 {FLOOR} -2 ~6 {FLOOR} -2 oak_fence", f"fill ~3 {FLOOR} 2 ~6 {FLOOR} 2 oak_fence")
    for x in (4.5, 8.5, -7.5, -9.5):
        summon(arena, "cow", x, 0.5)
    arena(f"give {BOT} wheat 8")
    ask(commander, "debug animal breed cow", "breed 1 of .* finished", timeout=90)
    assert count(arena, "cow") == 5 and has(arena, "wheat", 6)


def test_tames_no_wolf_of_somebody_else(bot, arena, commander):
    other = re.search(r"\[I;[^\]]*\]", arena(f"data get entity {COMMANDER} UUID"))[0]
    summon(arena, "wolf", 4.5, 2.5, Owner=other)
    arena(f"give {BOT} bone 5")
    ask(commander, "debug animal tame wolf", "belongs to somebody else")
    assert has(arena, "bone", 5)


def test_spoils_none_with_a_name(bot, arena, commander):
    """A shorn mooshroom is a cow for good. The one without a name is farther away."""
    summon(arena, "mooshroom", 3.5, 0.5, CustomName='"Rosie"')
    summon(arena, "mooshroom", 8.5, 4.5)
    arena(f"give {BOT} shears")
    ask(commander, "debug make 1 red mushroom")
    assert count(arena, "mooshroom", nbt('CustomName:"Rosie"')) == 1 and count(arena, "cow") == 1


def test_names_and_dyes(bot, arena, commander):
    summon(arena, "sheep", 5.5, 3.5)
    arena(f"give {BOT} name_tag", f"give {BOT} name_tag[custom_name=Berta] 2", f"give {BOT} blue_dye 2")
    ask(commander, "debug animal name sheep Berta")
    ask(commander, "debug animal dye sheep blue")
    assert "Berta" in arena(f"data get entity {one('sheep')} CustomName")
    assert count(arena, "sheep", nbt("Color:11b")) == 1
    assert has(arena, "name_tag", 2) and has(arena, "blue_dye")
    ask(commander, "debug animal dye sheep blue", "is not what I wanted")
    assert has(arena, "blue_dye")


def test_heals_a_golem(bot, arena, commander):
    """50 of 100: two ingots of 25 each are enough."""
    summon(arena, "iron_golem", 5.5, 3.5, Health="50f")
    arena(f"give {BOT} iron_ingot 5")
    ask(commander, "debug animal heal iron golem")
    assert "100.0f" in arena(f"data get entity {one('iron_golem')} Health") and has(arena, "iron_ingot", 3)
    ask(commander, "debug animal heal iron golem", "no golem that is hurt")


def test_goes_to_it_and_says_why_not(bot, arena, commander):
    """It walks around a wall to it. In a room without a door nobody gets to it."""
    summon(arena, "cow", 10.5, 0.5, NoAI="1b")
    arena(f"fill ~6 {FLOOR} -6 ~6 {FLOOR + 3} 6 stone", f"give {BOT} bucket")
    ask(commander, "debug animal milk cow")
    assert has(arena, "milk_bucket")
    arena(f"fill ~8 {FLOOR} -2 ~13 {FLOOR + 3} 3 stone hollow", f"give {BOT} bucket", f"tp {BOT} ~0.5 {FLOOR} 0.5")
    bot.teleports += 1
    ask(commander, "debug animal milk cow", "cannot get|no place|do not see|I see no", timeout=60)
    assert has(arena, "bucket")


def test_trade_window_is_shut_again(bot, arena, commander):
    """Nobody trades yet: the window opens, the bot shuts it and can do the next thing."""
    summon(arena, "villager", 5.5, 2.5, Xp=10,
           VillagerData='{profession:"minecraft:farmer",level:1,type:"minecraft:plains"}')
    ask(commander, "debug animal use my hand on villager")
    summon(arena, "cow", 5.5, 0.5)
    arena(f"give {BOT} bucket")
    ask(commander, "debug animal milk cow")
    assert has(arena, "milk_bucket")


@pytest.fixture
def easy(arena):
    """Some of them live only where it is not peaceful."""
    arena("difficulty easy")
    yield
    arena("difficulty peaceful")


def test_cures_one_behind_a_fence(bot, arena, commander, easy):
    """It cannot get to the bot there. One that is not weak takes no apple."""
    arena(f"fill ~4 {FLOOR} 1 ~6 {FLOOR} 3 oak_fence", f"setblock ~5 {FLOOR} 2 air", f"give {BOT} golden_apple 2")
    summon(arena, "zombie_villager", 5.5, 2.5, IsBaby="0b")
    ask(commander, "debug animal cure zombie villager", "did not take")
    assert has(arena, "golden_apple", 2)
    arena(f"effect give {one('zombie_villager')} weakness 100")
    ask(commander, "debug animal cure zombie villager")
    assert has(arena, "golden_apple")
    assert int(re.findall(r"-?\d+", arena(f"data get entity {one('zombie_villager')} ConversionTime"))[-1]) > 3000


def test_barters(bot, arena, commander, easy):
    """One ingot for each, and the bot takes what the piglin throws."""
    summon(arena, "piglin", 5.5, -3.5, IsImmuneToZombification="1b")
    arena(f"item replace entity {BOT} armor.head with golden_helmet", f"give {BOT} gold_ingot 2")
    ask(commander, "debug animal barter piglin", timeout=60)
    assert has(arena, "gold_ingot")
    items = re.findall(r'id: "minecraft:(\w+)"', arena(f"data get entity {BOT} Inventory"))
    assert set(items) - {"gold_ingot", "golden_helmet"}

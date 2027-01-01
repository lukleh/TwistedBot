"""The generator of know.json.gz: a method of the game that changes must not go unseen."""

import json
import sys
from pathlib import Path

ROOT = Path(__file__).parents[2]
sys.path.insert(0, str(ROOT / "tools" / "minecraft_data"))

from knowledge import guard, places, world  # noqa: E402

HERE = ROOT / "tools" / "minecraft_data" / "knowledge"
FILE = json.loads((HERE / "rules.json").read_text())
RULES = [*FILE["rules"], *FILE["spawns"], *FILE["wears"]]
METHODS = json.loads((HERE / "methods.json").read_text())


def everything():
    """All that was read, as if the game had it like that."""
    return {**METHODS["in rules"], **METHODS["gives nothing"], **dict.fromkeys(METHODS["not read yet"], "0")}


def test_all_rules_were_read():
    assert guard.check(METHODS, everything(), RULES) == []


def test_changed_method():
    sums = everything() | {"EnderEyeItem.useOn": "other"}
    assert guard.check(METHODS, sums, RULES) == ["EnderEyeItem.useOn has changed since it was read"]


def test_new_method():
    sums = everything() | {"NewBlock.useItemOn": "1", "NewBlock.tick": "1"}
    assert [line.split(" is new")[0] for line in guard.check(METHODS, sums, RULES)] == ["NewBlock.useItemOn"]


def test_method_that_is_gone():
    sums = everything()
    del sums["EnderEyeItem.useOn"]
    assert len(guard.check(METHODS, sums, RULES)) == 2


def test_rule_that_nobody_read():
    rule = {"class": "SomeBlock.tick"}
    assert guard.check(METHODS, everything() | {"SomeBlock.tick": "1"}, [*RULES, rule]) == [
        "SomeBlock.tick is in a rule, and nobody has said that it was read"]


def test_all_methods_were_read():
    assert METHODS["not read yet"] == []


def test_all_that_mobs_wear_is_said():
    wears = [["Vindicator.populateDefaultEquipmentSlots", "item:iron_axe"], ["Witch.aiStep", "item:potion"]]
    assert guard.worn(wears, RULES) == []


def test_mob_that_wears_something_new():
    wears = [["Vindicator.populateDefaultEquipmentSlots", "item:mace"], ["NewMob.finalizeSpawn", "item:iron_axe"]]
    assert [line.split(" gives")[0] for line in guard.worn(wears, RULES)] == [method for method, _ in wears]


def map_to(structure):
    return {"name": "minecraft:camp_map",
            "modifier": {"type": "minecraft:exploration_map", "destination": f"minecraft:{structure}"}}


class FakeGame:
    """Two biomes of cold land, and a chest with maps of one name for two kinds of places."""

    loot = {"chests/camp": {"pools": [{"entries": [map_to("hut"), map_to("igloo")]}]}}

    @staticmethod
    def any_of(value, kind):
        return ["grove", "peaks"] if value == "#minecraft:cold" else [value.removeprefix("minecraft:")]

    @staticmethod
    def files(kind):
        return []


def ground_of(rule):
    found, fake = {}, type("FakeWorld", (), {"game": FakeGame, "by_rule": world.World.by_rule})()
    fake.by_rule(found, rule, {}, None)
    return found


def put(block):
    return {"type": "minecraft:block", "result_state": f"minecraft:{block}"}


def both(*rules):
    return {"type": "minecraft:sequence", "sequence": list(rules)}


def in_biome(name, rule):
    return {"type": "minecraft:condition", "if_true": {"type": "minecraft:biome", "biome_is": name}, "then_run": rule}


def test_ground_of_some_biomes():
    hole = {"type": "minecraft:condition", "if_true": {"type": "minecraft:hole"}, "then_run": put("ice")}
    rule = both(in_biome("#minecraft:cold", both(hole, in_biome("minecraft:peaks", put("snow")))),
                in_biome("minecraft:desert", put("sand")), in_biome("minecraft:beach", put("sand")),
                put("dirt"), in_biome("minecraft:plains", put("dirt")))
    assert ground_of(rule) == {"ice": {"grove", "peaks"}, "snow": {"peaks"}, "sand": {"desert", "beach"}, "dirt": None}


def test_bands_of_the_badlands():
    found = ground_of(in_biome("minecraft:badlands", {"type": "minecraft:bandlands"}))
    assert found["orange_terracotta"] == {"badlands"} and len(found) == 7


def test_maps_of_one_name():
    assert places.maps(FakeGame) == {"camp_map": [["hut"], ["igloo"]]}

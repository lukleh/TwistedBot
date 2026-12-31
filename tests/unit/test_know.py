"""The generator of know.json.gz: a method of the game that changes must not go unseen."""

import json
import sys
from pathlib import Path

ROOT = Path(__file__).parents[2]
sys.path.insert(0, str(ROOT / "tools" / "minecraft_data"))

from knowledge import guard  # noqa: E402

HERE = ROOT / "tools" / "minecraft_data" / "knowledge"
RULES = json.loads((HERE / "rules.json").read_text())["rules"]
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

"""CHECKLIST.md must not promise what is not tested, nor forget anything of the game."""

import json
import re
import sys
from pathlib import Path

import pytest

from twistedbot import gamedata

ROOT = Path(__file__).parents[2]
sys.path.insert(0, str(ROOT / "tools" / "minecraft_data"))

import checklist  # noqa: E402

MECHANICS = json.loads(checklist.MECHANICS.read_text())
STATUS = json.loads(checklist.STATUS.read_text())


def test_text_is_up_to_date():
    """Otherwise run: uv run tools/minecraft_data/checklist.py --only-text"""
    assert checklist.TEXT.read_text() == checklist.text(MECHANICS, STATUS)


def test_status_is_about_lines_that_exist():
    assert STATUS.keys() <= MECHANICS.keys()
    assert all(entry and entry.keys() <= {"tests", "left_out", "first"} for entry in STATUS.values())
    assert not [line for line, entry in STATUS.items() if "left_out" in entry and entry.keys() != {"left_out"}]


def test_what_is_done_has_a_live_test():
    source = "".join(path.read_text() for path in (ROOT / "tests" / "e2e").glob("test_*.py"))
    live = set(re.findall(r"^def (test_\w+)", source, re.MULTILINE))
    assert not {test for entry in STATUS.values() for test in entry.get("tests", ())} - live


@pytest.mark.parametrize(("section", "names"), [
    ("break", {block["name"] for block in gamedata.BLOCKS}),
    ("entity", set(gamedata.ENTITIES)),
])
def test_nothing_is_missing(section, names):
    assert names == {name for line, members in MECHANICS.items() if line.split(": ")[0] == section for name in members}


def test_every_block_that_is_an_item_can_be_placed():
    placed = {name for line, members in MECHANICS.items() if line.startswith("place: ") for name in members}
    assert placed <= set(gamedata.ITEMS)
    blocks = {b["name"] for b in gamedata.BLOCKS if b["name"] in gamedata.ITEM_IDS}
    assert blocks - placed == {"air", "wheat"}  # wheat grows from seeds, the item is what it gives


@pytest.mark.parametrize(("line", "name"), [
    ("break: pickaxe, drops nothing without it", "stone"), ("break: at once", "torch"), ("break: any tool", "glass"),
    ("break: cannot be broken", "bedrock"), ("use block: door", "oak_door"), ("window: brewing_stand", None),
    ("place: stair", "oak_stairs"), ("recipe: smelting", "iron_ingot_from_smelting_raw_iron"),
    ("item with: food", "bread"), ("item with: cooking_fuel", "coal"), ("touch: powder snow", "powder_snow"),
])
def test_known_things_are_where_they_belong(line, name):
    assert line in MECHANICS and (name is None or name in MECHANICS[line])


def test_states_of_a_line():
    text = checklist.text({"use block: door": ["iron_door", "oak_door"], "use block: lever": ["lever"],
                           "use block: test": ["test_block"]},
                          {"use block: door": {"tests": ["test_x"]}, "use block: lever": {"first": True},
                           "use block: test": {"left_out": "only tests"}})
    assert "- [x] door: iron_door, oak_door\n- [ ] lever *first*\n- [ ] test: test_block (left out: only tests)" in text
    assert "| Using a block | 1 | 1 | 1 |" in text

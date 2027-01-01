"""CHECKLIST.md must not promise what is not tested, nor lose lines."""

import json
import re
import sys
from pathlib import Path

import pytest

ROOT = Path(__file__).parents[2]
sys.path.insert(0, str(ROOT / "tools" / "minecraft_data"))

import checklist  # noqa: E402

DATA = checklist.DATA
MECHANICS = json.loads(checklist.MECHANICS.read_text())
LINES = MECHANICS["lines"]
STATUS = json.loads(checklist.STATUS.read_text())


def test_text_is_up_to_date():
    """Otherwise run: uv run tools/minecraft_data/checklist.py --only-text"""
    assert checklist.TEXT.read_text() == checklist.text(MECHANICS, STATUS)


def test_status_is_about_lines_that_exist():
    by_hand = {line for line in STATUS if line.split(": ")[0] in checklist.BY_HAND}
    assert STATUS.keys() - by_hand <= LINES.keys()
    assert {line.split(": ")[0] for line in by_hand} == checklist.BY_HAND.keys()
    assert all(entry or line in by_hand for line, entry in STATUS.items())
    assert all(entry.keys() <= {"tests", "partly", "left_out", "first"} for entry in STATUS.values())
    assert not [line for line, entry in STATUS.items() if "left_out" in entry and entry.keys() != {"left_out"}]
    assert not [line for line, entry in STATUS.items() if {"tests", "partly"} <= entry.keys()]


def test_list_is_of_the_version_of_the_bot():
    """Otherwise run the whole checklist.py, which makes the list from the server again."""
    assert MECHANICS["version"] == DATA["version"]


def test_what_is_done_has_a_live_test():
    source = "".join(path.read_text() for path in (ROOT / "tests" / "e2e").glob("test_*.py"))
    live = set(re.findall(r"^def (test_\w+)", source, re.MULTILINE))
    assert not {test for entry in STATUS.values() for kind in ("tests", "partly")
                for test in entry.get(kind, ())} - live


@pytest.mark.parametrize(("section", "names"), [
    ("break", {block["name"] for block in DATA["blocks"]}),
    ("entity", set(DATA["entities"])),
])
def test_nothing_is_missing(section, names):
    assert names == {name for line, members in LINES.items() if line.split(": ")[0] == section for name in members}


@pytest.mark.parametrize(("section", "names"), [
    ("window", DATA["menus"]),
    ("effect", DATA["effects"]),
    ("send", DATA["packets"]["play"]["serverbound"]),
])
def test_no_line_is_missing(section, names):
    assert {f"{section}: {name}" for name in names} == {k for k in LINES if k.split(": ")[0] == section}


def test_no_line_of_items_is_missing():
    lines = {line: set(names) for line, names in LINES.items() if line.startswith("item with: ")}
    assert lines == checklist.item_lines()


def test_every_block_that_is_an_item_can_be_placed():
    placed = {name for line, members in LINES.items() if line.startswith("place: ") for name in members}
    assert placed <= set(DATA["items"])
    blocks = {b["name"] for b in DATA["blocks"] if b["name"] in DATA["items"]}
    assert blocks - placed == {"air", "wheat"}  # wheat grows from seeds, the item is what it gives


@pytest.mark.parametrize(("line", "name"), [
    ("break: pickaxe, drops nothing without it", "stone"),
    ("break: pickaxe of stone or better, drops nothing without it", "iron_ore"),
    ("break: pickaxe of iron or better, drops nothing without it", "diamond_ore"),
    ("break: pickaxe of diamond or better, drops nothing without it", "obsidian"),
    ("break: at once", "torch"), ("break: any tool", "glass"),
    ("break: cannot be broken", "bedrock"), ("use block: door", "oak_door"), ("window: brewing_stand", None),
    ("place: stair", "oak_stairs"), ("recipe: smelting", "iron_ingot_from_smelting_raw_iron"),
    ("item with: food", "bread"), ("item with: cooking_fuel", "coal"), ("touch: powder snow", "powder_snow"),
])
def test_known_things_are_where_they_belong(line, name):
    assert line in LINES and (name is None or name in LINES[line])


def test_states_of_a_line():
    lines = {"use block: door": ["iron_door", "oak_door"], "use block: end_rod": ["end_rod"],
             "use block: test": ["test_block"], "use block: bed": ["red_bed"]}
    text = checklist.text({"version": "1.2.3", "lines": lines},
                          {"use block: door": {"tests": ["test_x"]}, "use block: end_rod": {"first": True},
                           "use block: test": {"left_out": "only tests"}, "world: sand falls": {},
                           "use block: bed": {"partly": ["test_y"]}})
    assert "Minecraft 1.2.3" in text
    assert ("- [x] door: iron_door, oak_door\n- [ ] end rod *first*\n"
            "- [ ] test: test_block (left out: only tests)\n- [~] bed: red_bed\n") in text
    assert "| Using a block | 1 | 2 | 1 |" in text
    assert "## What happens by itself\n\n- [ ] sand falls\n" in text

"""The chest at home. What the server does with the clicks is in test_windows.py, and all of it in the e2e tests."""

from collections import Counter

import pytest
from builder import find_state
from fakes import stack
from test_danger import field  # noqa: F401, a fixture
from test_planning import make, texts

from twistedbot import home, living, storing


@pytest.fixture
def mine(field, monkeypatch):  # noqa: F811
    """A home beside the bot, of which only the place counts here."""
    field.dimension.name = "overworld"
    monkeypatch.setattr(home.Home, "is_whole", lambda self, world: True)
    here = field.grid.standing_on(field.bot.bot_object.aabb)
    field.bot.places.home = home.Home("overworld", here.offset(dz=4), (0, 1))
    return field.bot.places.home


def carry(world, **items):
    slot = 9
    for name, count in items.items():
        while count > 0:
            world.inventory.set_slot(0, slot, stack(name, min(count, 64)))
            slot, count = slot + 1, count - 64


def with_chest(world, mine, **content):
    world.grid.change_block(*mine.chest.tuple, find_state("chest"))
    world.bot.places.chest = Counter(content)


def test_keeps_what_it_needs(field):  # noqa: F811
    carry(field, oak_log=40, birch_log=10, cobblestone=100, rotten_flesh=3, beef=5, stone_axe=1, wheat_seeds=2)
    assert storing.surplus(field) == {"birch_log": 10, "oak_log": 8, "cobblestone": 36, "wheat_seeds": 2}


def test_keeps_what_its_goals_want():
    """Otherwise it would put away and take out the same thing for ever."""
    kept = {name: most for names, most in storing.KEPT for name in names}
    assert kept["oak_log"] >= living.STOCK_OF_LOGS and kept["cobblestone"] >= living.STOCK_OF_STONE
    assert kept["torch"] >= living.TORCHES and kept["dirt"] >= living.BLOCKS_FOR_ROOM


@pytest.mark.parametrize("stones,expected", [(100, []), (64 * 7 + 1, ["put away"])])
def test_goes_there_when_it_is_worth_it(field, mine, stones, expected):  # noqa: F811
    with_chest(field, mine)
    carry(field, cobblestone=stones)
    assert texts(make(field, ["order"])) == expected


def test_places_a_chest_when_it_has_a_home(field, mine):  # noqa: F811
    carry(field, oak_planks=8)
    assert texts(make(field, ["chest"]))[-1] == "place my chest"
    with_chest(field, mine)
    assert not texts(make(field, ["chest"]))
    field.grid.change_block(*mine.chest.tuple, find_state("air"))
    assert texts(make(field, ["chest"]))[-1] == "place my chest"


@pytest.mark.parametrize("there,is_enough", [(64, True), (63, False)])
def test_takes_it_out_rather_than_to_dig(field, mine, there, is_enough):  # noqa: F811
    with_chest(field, mine, cobblestone=there, oak_log=64, beef=9)
    carry(field, beef=64, wooden_pickaxe=1)
    found = texts(make(field, ["stock"]))
    assert "take out oak_log 32" in found and ("take out cobblestone 64" in found) is is_enough


@pytest.mark.parametrize("name", ["crafting_table", "furnace"])
def test_makes_no_table_beside_that_of_its_home(field, mine, name):  # noqa: F811
    carry(field, oak_planks=20, cobblestone=20, raw_iron=3, coal=3, stick=4, wooden_pickaxe=1)
    assert not makes(field, name)
    field.bot.places.home = home.Home("overworld", mine.entrance.offset(dx=living.NEAR_HOME + 10), (0, 1))
    assert makes(field, name)


def makes(world, name):
    return [text for text in texts(make(world, ["iron tools"])) if f"craft {name}" in text or f"table {name}" in text]

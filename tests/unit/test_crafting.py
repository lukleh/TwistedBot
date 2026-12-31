"""Crafting, with a server that does what CraftingMenu and InventoryMenu do."""

from collections import Counter

import pytest
from fakes import said, stack
from test_using import do, server  # noqa: F401
from test_windows import PLACE, WindowServer, give

from twistedbot import crafting, gamedata, wire
from twistedbot.jobs import Reason


class CraftingServer(WindowServer):
    """Slot 0 is the result, then the places for crafting. In the inventory (window 0) the armour follows."""

    def __init__(self, world, block="crafting_table", latency=0):
        super().__init__(world, block, size=10 if block == "crafting_table" else 9, latency=latency)
        self.is_table = block == "crafting_table"
        self.size = 3 if self.is_table else 2
        self.on_ground = Counter()
        self.dirty = False

    @property
    def places(self):
        return range(1, self.size ** 2 + 1)

    def tick(self):
        self.is_open = self.is_open or not self.is_table
        super().tick()
        if self.dirty:
            self.dirty = False
            self.send_content()

    def send_content(self):
        if self.is_table and self.is_open:
            super().send_content()
        else:  # after a table is closed, the changes come for the inventory
            self.send("container_set_content", window_id=0, state_id=1, carried=self.cursor,
                      slots=[*(self.own if not self.is_table else [None] * 9), *self.shared, None])

    def close(self, tell=False):
        for slot in self.places:
            if self.own[slot] is not None:
                self.put_back(self.own[slot])
        self.own = [None] * len(self.own)
        super().close(tell)
        self.dirty = True

    def put_back(self, item):
        """Returns how many had no room."""
        left, most = item.count, item.get("max_stack_size")
        for is_empty in (False, True):
            for i, other in enumerate(self.shared):
                fits = other is None if is_empty else (
                    other is not None and other.name == item.name and other.changes == item.changes)
                if left and fits:
                    n = min(left, most - (other.count if other else 0))
                    if n > 0:
                        self.shared[i], left = stack(item.name, n + (other.count if other else 0)), left - n
        return left

    def made(self):
        """ShapedRecipePattern.matches and ShapelessRecipe.matches, for the smallest rectangle with everything."""
        grid = {((slot - 1) // self.size, (slot - 1) % self.size): self.own[slot].name for slot in self.places
                if self.own[slot] is not None}
        if not grid:
            return None
        top, left = min(row for row, _ in grid), min(column for _, column in grid)
        grid = {(row - top, column - left): name for (row, column), name in grid.items()}
        for name, count, width, places in gamedata.RECIPES:
            sets = [None if p is None else gamedata.INGREDIENTS[p] for p in places]
            if width:
                shape = {divmod(i, width): names for i, names in enumerate(sets) if names}
                if shape.keys() == grid.keys() and all(grid[at] in names for at, names in shape.items()):
                    return stack(name, count)
            elif len(sets) == len(grid) and self.is_matched(sets, list(grid.values())):
                return stack(name, count)
        return None

    def is_matched(self, sets, names):
        return not names or any(names[0] in s and self.is_matched(sets[:i] + sets[i + 1:], names[1:])
                                for i, s in enumerate(sets))

    def window_click(self, r):
        number, _, slot, button, mode = r.varint(), r.varint(), r.i16(), r.i8(), r.varint()
        if number != (self.number if self.is_table else 0):
            return
        if slot == -999 or mode == 3:
            self.send_content()
            return
        assert mode in (0, 1)
        if mode == 1:
            assert self.cursor is None
            if slot == 0:
                while self.own[0] is not None:
                    made = self.own[0]
                    self.on_ground[made.name] += self.put_back(made)
                    for place in self.places:
                        self.use_one(place)
                    after = self.made()
                    self.own[0] = after if after and after.name == made.name else None
            elif (item := self.own[slot]) is not None:
                left = self.put_back(item)
                self.own[slot] = stack(item.name, left) if left else None
            self.own[0] = self.made()
            self.send_content()
            return
        self.click_slot(number, slot, button)
        self.own[0] = self.made()
        self.send_content()

    def use_one(self, place):
        item = self.own[place]
        if item is None:
            return
        left = "bucket" if item.name.endswith("_bucket") else "glass_bottle" if item.name == "honey_bottle" else None
        if item.count > 1:
            self.own[place] = stack(item.name, item.count - 1)
            if left:
                self.on_ground[left] += self.put_back(stack(left))
        else:
            self.own[place] = left and stack(left)

    def click_slot(self, number, slot, button):
        send, self.send_content = self.send_content, lambda: None
        body = wire.varint(self.number) + wire.varint(0) + slot.to_bytes(2, "big") + bytes([button]) + wire.varint(0)
        try:
            super().window_click(wire.Reader(body))
        finally:
            del self.send_content
        assert self.send_content == send


def craft(world, server, item_name, count, table=True, ticks=3000):  # noqa: F811
    do(world, server, "craft", ticks=ticks, item_name=item_name, count=count, coords=PLACE if table else None)
    for _ in range(12):
        server.tick()
    assert not +server.on_ground and server.cursor is None and server.own == [None] * len(server.own)
    held = Counter()
    for item in server.shared:
        if item is not None:
            held[item.name] += item.count
    assert +world.inventory.count_items() == held
    return next(o for o in reversed(world.bot.jobs.history) if o.skill == "craft"), held


@pytest.mark.parametrize("latency", [0, 3])
@pytest.mark.parametrize("item,count,has,left", [
    ("oak_planks", 1, {"oak_log": 3}, {"oak_log": 2, "oak_planks": 4}),
    ("oak_planks", 12, {"oak_log": 3}, {"oak_planks": 12}),
    ("stick", 4, {"birch_planks": 5}, {"birch_planks": 3, "stick": 4}),
    ("stick", 8, {"birch_planks": 2, "oak_planks": 2}, {"stick": 8}),
    ("stick", 4, {"birch_planks": 1, "oak_planks": 1}, {"stick": 4}),
    ("crafting_table", 1, {"birch_planks": 1, "oak_planks": 1, "spruce_planks": 2}, {"crafting_table": 1}),
])
def test_in_the_inventory(world, server, item, count, has, left, latency):  # noqa: F811
    give(world, *((20 + i, stack(*pair)) for i, pair in enumerate(has.items())))
    outcome, held = craft(world, CraftingServer(world, "stone", latency), item, count, table=False)
    assert outcome.reason is None and held == left


@pytest.mark.parametrize("latency", [0, 3])
@pytest.mark.parametrize("item,count,has,left", [
    ("furnace", 1, {"cobblestone": 9}, {"cobblestone": 1, "furnace": 1}),
    ("furnace", 2, {"cobblestone": 9, "blackstone": 7}, {"furnace": 2}),
    ("stone_pickaxe", 1, {"cobblestone": 4, "stick": 5}, {"cobblestone": 1, "stick": 3, "stone_pickaxe": 1}),
    ("chest", 3, {"oak_planks": 24}, {"chest": 3}),
    ("torch", 70, {"coal": 40, "stick": 40}, {"coal": 22, "stick": 22, "torch": 72}),
    ("white_bed", 1, {"white_wool": 3, "oak_planks": 3}, {"white_bed": 1}),
    ("oak_planks", 300, {"oak_log": 80}, {"oak_log": 5, "oak_planks": 300}),
    ("cake", 1, {"milk_bucket": 1, "sugar": 2, "wheat": 3, "egg": 1}, None),
])
def test_at_a_table(world, server, item, count, has, left, latency):  # noqa: F811
    slots = iter(range(9, 45))
    give(world, *((next(slots), stack(name, min(64, n - i))) for name, n in has.items() for i in range(0, n, 64)))
    outcome, held = craft(world, CraftingServer(world, latency=latency), item, count)
    if left is None:
        assert outcome.reason is Reason.MISSING and held == has
    else:
        assert outcome.reason is None and held == left


def test_what_stays_in_the_places_comes_back(world, server):  # noqa: F811
    give(world, *((10 + i, stack("milk_bucket")) for i in range(6)), (20, stack("sugar", 4)), (21, stack("wheat", 6)),
         (22, stack("egg", 2)))
    outcome, held = craft(world, CraftingServer(world), "cake", 2)
    assert outcome.reason is None and held == {"cake": 2, "bucket": 6}


@pytest.mark.parametrize("bottles,free,count,made", [
    (4, 0, 1, False), (4, 1, 1, True), (9, 0, 2, False), (9, 1, 2, False), (8, 1, 2, True), (8, 0, 2, False)])
def test_empty_bottles_need_room_too(world, server, bottles, free, count, made):  # noqa: F811
    give(world, *((slot, stack("dirt", 64)) for slot in range(9, 44 - free)), (44, stack("honey_bottle", bottles)))
    outcome, held = craft(world, CraftingServer(world, "stone"), "honey_block", count, table=False)
    assert (outcome.reason is None) == made and held["honey_block"] == count * made
    assert held["glass_bottle"] == 4 * count * made and held["honey_bottle"] == bottles - 4 * count * made


def test_says_how_many_it_made_when_there_is_no_more_room(world, server):  # noqa: F811
    give(world, *((slot, stack("dirt", 64)) for slot in range(9, 43)), (44, stack("oak_log", 20)))
    outcome, held = craft(world, CraftingServer(world, "stone"), "oak_planks", 100, table=False)
    assert outcome.reason is Reason.REFUSED and "no room for oak_planks, I made only 64" in outcome.detail
    assert held["oak_planks"] == 64 and held["oak_log"] == 4


def test_only_a_part(world, server):  # noqa: F811
    give(world, (20, stack("cobblestone", 20)))
    outcome, held = craft(world, CraftingServer(world), "furnace", 3)
    assert outcome.reason is Reason.MISSING and "I made only 2" in outcome.detail
    assert held == {"cobblestone": 4, "furnace": 2}


@pytest.mark.parametrize("table", [True, False])
def test_what_is_not_there(world, server, table):  # noqa: F811
    give(world, (20, stack("stick", 1)))
    server = CraftingServer(world, "crafting_table" if table else "stone")
    outcome, _ = craft(world, server, "bedrock", 1, table)
    assert outcome.reason is Reason.NOT_FOUND and "no recipe" in outcome.detail
    outcome, held = craft(world, server, "crafting_table", 1, table)
    assert outcome.reason is Reason.MISSING and held == {"stick": 1}


def test_needs_a_table(world, server):  # noqa: F811
    give(world, (20, stack("cobblestone", 20)))
    outcome, _ = craft(world, CraftingServer(world, "stone"), "furnace", 1, table=False)
    assert outcome.reason is Reason.NOT_FOUND and "I need a crafting table" in outcome.detail
    outcome, _ = craft(world, CraftingServer(world, "stone"), "furnace", 1)
    assert outcome.reason is Reason.NOT_FOUND and "but stone" in outcome.detail


@pytest.mark.parametrize("free,logs,made", [(1, 2, True), (0, 2, False), (0, 1, True)])
def test_nothing_falls_to_the_ground(world, server, free, logs, made):  # noqa: F811
    """The planks need a place. When the last log is used, its place is enough."""
    give(world, *((slot, stack("dirt", 64)) for slot in range(9, 44 - free)), (44, stack("oak_log", logs)))
    outcome, held = craft(world, CraftingServer(world, "stone"), "oak_planks", 4, table=False)
    assert (outcome.reason is None) == made and held["oak_planks"] == 4 * made and held["oak_log"] == logs - made


def test_keeps_what_has_a_name_or_an_enchantment(world, server):  # noqa: F811
    named = stack("oak_planks", 10)
    named.changes = {"custom_name": "mine"}
    give(world, (20, named), (30, stack("oak_planks", 1)))
    outcome, held = craft(world, CraftingServer(world, "stone"), "stick", 4, table=False)
    assert outcome.reason is Reason.MISSING and held == {"oak_planks": 11}


@pytest.mark.parametrize("latency", [0, 1, 3])
@pytest.mark.parametrize("tick", range(1, 90))
def test_table_that_is_closed_meanwhile(world, server, tick, latency):  # noqa: F811
    give(world, (20, stack("cobblestone", 64)))
    server = CraftingServer(world, latency=latency)
    server.at[tick] = lambda: server.close(tell=True)
    outcome, held = craft(world, server, "furnace", 5)
    assert held["cobblestone"] + 8 * held["furnace"] == 64
    assert outcome.reason is None and held["furnace"] == 5 or outcome.reason is not None and (
        not held["furnace"] or f"I made only {held['furnace']}" in outcome.detail)
    assert world.inventory.opened_window is None


def test_every_recipe(world, server):  # noqa: F811
    """With exactly what it needs."""
    for name, count, width, places in gamedata.RECIPES:
        needs = Counter(gamedata.INGREDIENTS[p][0] for p in places if p is not None)
        stacks = {item: 64 for item in needs}
        size = 2 if len(places) <= 4 and width <= 2 and (not width or len(places) / width <= 2) else 3
        found = crafting.recipes_for(name, size)
        assert found, name
        best = crafting.plan(found, count, needs, stacks, 1000)
        assert best is not None and Counter(best[2].values()) <= needs, name
        server = CraftingServer(world, "crafting_table" if size == 3 else "stone")
        for slot, item in best[2].items():
            server.own[slot] = stack(item)
        assert server.made() is not None, (name, width, places, best)
        assert server.made().name == name or any(  # some have the same places as another one
            r[0] == server.made().name and r[2:] == [width, places] for r in gamedata.RECIPES), name


@pytest.mark.parametrize("line,args", [
    ("craft 5 stick", {"item_name": "stick", "count": 5, "coords": None}),
    ("craft 1 stone pickaxe at 3 1 0", {"item_name": "stone_pickaxe", "count": 1, "coords": PLACE}),
    ("craft stick", "craft how many of what?"), ("craft 0 stick", "craft how many of what?"),
    ("craft", "craft how many of what?"), ("craft 1 nonsense", "unknown item nonsense"),
    ("craft 1 stick at 3 1", "where?"), ("craft 9999 stick", "craft how many of what?"),
])
def test_command(world, line, args):
    world.chat.process_command_line("debug " + line)
    order = world.bot.jobs.command
    if isinstance(args, str):
        assert order is None and args in said(world)[-1]
    else:
        assert (order.skill.name, order.args) == ("craft", args)

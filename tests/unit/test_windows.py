"""Chests and furnaces, with a server that does with the clicks what AbstractContainerMenu.doClick does."""

import random

import pytest
from builder import fill
from fakes import came, said, stack
from test_using import UsingServer, do, server  # noqa: F401

from twistedbot import gamedata, wire
from twistedbot.jobs import Reason
from twistedbot.utils import Vector

PLACE = Vector(3, 1, 0)


class WindowServer(UsingServer):
    """Opens the block at PLACE. The clicks are done in order and answered some ticks later."""

    def __init__(self, world, block="chest", own=None, size=27, latency=0, seed=0):
        super().__init__(world)
        fill(world.grid, PLACE.tuple, PLACE.tuple, block)
        self.block = block
        self.own = [None] * size
        for slot, item in (own or {}).items():
            self.own[slot] = item
        self.shared = list(world.inventory.slots[9:45])
        self.cursor, self.number, self.is_open = None, 0, False
        self.on_ground = []
        self.latency, self.random = latency, random.Random(seed)
        self.now, self.queue = 0, []
        self.opens = True
        self.lit = self.cooked = self.cooled = 0
        self.burns = {"coal": 1600, "stick": 100, "bamboo": 25, "lava_bucket": 20000}
        self.smelts = {"raw_iron": "iron_ingot"}
        self.at = {}  # tick after the opening: what happens then
        self.opened_at = None

    def tick(self):
        seen = self.seen
        packets = self.protocol.sent[seen:]
        clicks = [(name, body) for name, body in packets if name in ("container_click", "container_close")]
        super().tick()
        self.now += 1
        for name, body in clicks:
            if name == "container_close":
                self.close()
            elif self.is_open:
                self.window_click(wire.Reader(body))
        if self.block == "furnace":
            self.smelt()
        if self.opened_at is not None and self.now - self.opened_at in self.at:
            self.at.pop(self.now - self.opened_at)()
        while self.queue and self.queue[0][0] <= self.now:
            _, name, fields = self.queue.pop(0)
            came(self.world, name, **fields)

    def click(self, r):
        before = len(self.used)
        super().click(r)
        if self.clicks[-1][0] == PLACE and self.opens and len(self.used) == before:
            self.number, self.is_open, self.opened_at = self.number + 1, True, self.now
            menu = "furnace" if self.block == "furnace" else "generic_9x3"
            self.send("open_screen", window_id=self.number, menu=gamedata.MENUS.index(menu), title="")
            self.send_content()

    def send(self, name, **fields):
        when = self.now + self.latency + (self.random.random() < 0.1)
        self.queue.append((max(when, self.queue[-1][0] if self.queue else 0), name, fields))

    def send_content(self):
        self.send("container_set_content", window_id=self.number, state_id=1, slots=[*self.own, *self.shared],
                  carried=self.cursor)

    def close(self, tell=False):
        self.is_open = False
        if self.cursor is not None:
            if None in self.shared:
                i = self.shared.index(None)
                self.shared[i] = self.cursor
                self.send("set_player_inventory", index=i + 9 if i < 27 else i - 27, itemstack=self.cursor)
            else:
                self.on_ground.append(self.cursor)
            self.cursor = None
        if tell:
            self.send("container_close", window_id=self.number)

    def window_click(self, r):
        number, _, slot, button, mode = r.varint(), r.varint(), r.i16(), r.i8(), r.varint()
        if number != self.number:
            return
        assert mode in (0, 1)
        place, at = (self.own, slot) if slot < len(self.own) else (self.shared, slot - len(self.own))
        item, held = place[at], self.cursor
        is_result = self.block == "furnace" and slot == 2
        if mode == 1:
            assert is_result and held is None
            for i in sorted(range(36), key=lambda i: self.shared[i] is None):
                other = self.shared[i]
                if item is not None and (other is None or other.name == item.name):
                    n = min(item.count, 64 - (other.count if other else 0))
                    if n:
                        self.shared[i] = stack(item.name, n + (other.count if other else 0))
                        item = stack(item.name, item.count - n) if item.count > n else None
            place[at] = item
            self.send_content()
            return
        if held is None:
            place[at], self.cursor = None, item
        elif is_result:  # Slot.tryRemove: all of it, to the same that is held
            if item is not None and item.name == held.name and item.count + held.count <= 64:
                place[at], self.cursor = None, stack(held.name, item.count + held.count)
        elif item is None or item.name == held.name:
            room = 64 - (item.count if item else 0)
            n = min(room, 1 if button else held.count)
            if n:
                place[at] = stack(held.name, n + (item.count if item else 0))
            self.cursor = stack(held.name, held.count - n) if held.count > n else None
        else:
            place[at], self.cursor = held, item
        self.send_content()

    def smelt(self):
        before = list(self.own), self.lit, self.cooked
        self.lit = max(0, self.lit - 1)
        raw, fuel, result = self.own
        if raw is not None and raw.name in self.smelts:
            if not self.lit and fuel is not None and fuel.name in self.burns:
                self.lit = self.burns[fuel.name]
                rest = stack("bucket") if fuel.name == "lava_bucket" else None
                self.own[1] = stack(fuel.name, fuel.count - 1) if fuel.count > 1 else rest
            if self.lit:
                self.cooked += 1
                if self.cooked == 200:
                    self.cooked = 0
                    self.own[0] = stack(raw.name, raw.count - 1) if raw.count > 1 else None
                    self.own[2] = stack(self.smelts[raw.name], 1 + (result.count if result else 0))
            else:  # it cools down, and what was cooked is lost
                self.cooled += min(2, self.cooked)
                self.cooked = max(0, self.cooked - 2)
        if self.is_open:
            for slot, item in enumerate(self.own):
                if item is not before[0][slot]:
                    self.send("container_set_slot", window_id=self.number, state_id=1, slot=slot, itemstack=item)
            if self.lit != before[1]:
                self.send("container_set_data", window_id=self.number, index=0, value=self.lit)
            if self.cooked != before[2]:
                self.send("container_set_data", window_id=self.number, index=2, value=self.cooked)
                self.send("container_set_data", window_id=self.number, index=3, value=200)

    def count(self, name, where=None):
        return sum(item.count for item in (self.shared if where is None else where) if item and item.name == name)


def give(world, *items):
    for slot in range(9, 45):
        world.inventory.slots[slot] = None
    for slot, item in items:
        world.inventory.slots[slot] = item


def result(world):
    return world.bot.jobs.history[-1] if world.bot.jobs.history[-1].skill in ("put", "take", "smelt") else [
        o for o in world.bot.jobs.history if o.skill in ("put", "take", "smelt")][-1]


@pytest.mark.parametrize("latency", [0, 1, 4])
@pytest.mark.parametrize("count", [1, 23, 64, 77, 100])
def test_puts_the_exact_number(world, server, count, latency):  # noqa: F811
    give(world, (20, stack("cobblestone", 40)), (36, stack("cobblestone", 60)), (21, stack("stick", 3)))
    server = WindowServer(world, own={3: stack("cobblestone", 50), 0: stack("stick", 5)}, latency=latency)
    do(world, server, "put", item_name="cobblestone", count=count, coords=PLACE)
    assert result(world).reason is None
    assert server.count("cobblestone", server.own) == 50 + count and server.count("cobblestone") == 100 - count
    assert server.count("stick") == 3 and server.own[0].count == 5
    assert not server.is_open and world.inventory.opened_window is None and world.inventory.cursor_item is None


@pytest.mark.parametrize("latency", [0, 1, 4])
@pytest.mark.parametrize("count", [1, 40, 64, 70])
def test_takes_the_exact_number(world, server, count, latency):  # noqa: F811
    give(world, (20, stack("cobblestone", 40)))
    server = WindowServer(world, own={3: stack("cobblestone", 30), 26: stack("cobblestone", 64)}, latency=latency)
    do(world, server, "take", item_name="cobblestone", count=count, coords=PLACE)
    assert result(world).reason is None
    assert server.count("cobblestone", server.own) == 94 - count and server.count("cobblestone") == 40 + count


@pytest.mark.parametrize("order,held,own,reason,text", [
    (("put", 9), 5, {}, Reason.MISSING, "I have only 5"),
    (("put", 5), 5, {i: stack("dirt", 64) for i in range(27)}, Reason.REFUSED, "only 0 cobblestone could get"),
    (("put", 5), 5, {i: stack("dirt", 64) for i in range(26)} | {26: stack("cobblestone", 62)}, Reason.REFUSED,
     "only 2 cobblestone could get"),
    (("take", 5), 0, {4: stack("cobblestone", 3)}, Reason.MISSING, "I got only 3"),
    (("take", 5), 0, {}, Reason.MISSING, "I got only 0"),
])
def test_when_there_is_not_enough(world, server, order, held, own, reason, text):  # noqa: F811
    give(world, *[(20, stack("cobblestone", held))] * bool(held))
    server = WindowServer(world, own=own)
    do(world, server, order[0], item_name="cobblestone", count=order[1], coords=PLACE)
    assert result(world).reason is reason and text in result(world).detail
    assert server.count("cobblestone") + server.count("cobblestone", server.own) == held + sum(
        i.count for i in own.values() if i.name == "cobblestone")


def test_takes_with_a_full_inventory(world, server):  # noqa: F811
    give(world, *((slot, stack("dirt", 64)) for slot in range(9, 44)), (44, stack("cobblestone", 60)))
    server = WindowServer(world, own={0: stack("cobblestone", 9)})
    do(world, server, "take", item_name="cobblestone", count=9, coords=PLACE)
    assert result(world).reason is Reason.REFUSED and "I got only 4" in result(world).detail
    assert server.own[0].count == 5 and server.shared[35].count == 64


def test_chest_that_does_not_open(world, server):  # noqa: F811
    give(world, (20, stack("cobblestone", 40)))
    server = WindowServer(world)
    server.opens = False
    do(world, server, "put", item_name="cobblestone", count=1, coords=PLACE)
    assert result(world).reason is Reason.REFUSED and "does not open" in result(world).detail


@pytest.mark.parametrize("latency", [0, 3])
@pytest.mark.parametrize("tick", range(1, 14))
def test_chest_that_is_closed_meanwhile(world, server, tick, latency):  # noqa: F811
    """It ends, nothing is lost, and the inventory can be used again."""
    give(world, *((slot, stack("cobblestone", 64)) for slot in range(9, 19)))
    server = WindowServer(world, latency=latency)
    server.at[tick] = lambda: server.close(tell=True)
    do(world, server, "put", item_name="cobblestone", count=630, coords=PLACE)
    outcome = result(world)  # it cannot tell a chest that is closed at once from one that does not open
    assert outcome.reason in (Reason.MOVED, None) or "does not open" in outcome.detail
    assert server.count("cobblestone") + server.count("cobblestone", server.own) == 640
    assert world.inventory.opened_window is None and world.inventory.unanswered == 0


@pytest.mark.parametrize("tick", range(1, 10))
def test_somebody_else_uses_the_chest(world, server, tick):  # noqa: F811
    """What is taken from the chest or put there meanwhile does not count as moved by the bot."""
    give(world, (20, stack("cobblestone", 40)))
    server = WindowServer(world, own={0: stack("cobblestone", 20)}, latency=1)

    def change():
        server.own[0] = None
        server.send("container_set_slot", window_id=server.number, state_id=1, slot=0, itemstack=None)
    server.at[tick] = change
    do(world, server, "put", item_name="cobblestone", count=30, coords=PLACE)
    assert result(world).reason is None and server.count("cobblestone") == 10


@pytest.mark.parametrize("latency", [0, 3])
@pytest.mark.parametrize("fuel,given,left", [("coal", 3, 1), ("stick", 40, 22)])
def test_smelts(world, server, fuel, given, left, latency):  # noqa: F811
    give(world, (20, stack("raw_iron", 11)), (21, stack(fuel, given)))
    server = WindowServer(world, "furnace", size=3, latency=latency)
    do(world, server, "smelt", ticks=4000, item_name="raw_iron", count=9, fuel=fuel, coords=PLACE)
    assert result(world).reason is None, result(world)
    assert (server.count("iron_ingot"), server.count("raw_iron"), server.count(fuel)) == (9, 2, left)
    assert server.own == [None] * 3


@pytest.mark.parametrize("latency", [0, 4, 7, 10, 13])
@pytest.mark.parametrize("fuel,needed", [("stick", 18), ("bamboo", 72)])
def test_fire_does_not_go_out_between_two_pieces_of_fuel(world, server, fuel, needed, latency):  # noqa: F811
    """It went out until the bot saw it, and the furnace cooled down: 18 sticks were too few for 9. The bamboo burns as
    in a smoker."""
    give(world, (20, stack("raw_iron", 9)), (21, stack(fuel, needed - 8)), (22, stack(fuel, 8)))
    server = WindowServer(world, "furnace", size=3, latency=latency)
    do(world, server, "smelt", ticks=4000, item_name="raw_iron", count=9, fuel=fuel, coords=PLACE)
    assert result(world).reason is None, result(world)
    assert (server.count("iron_ingot"), server.count(fuel)) == (9, 0) and server.own == [None] * 3


@pytest.mark.parametrize("lit", [195, 198, 200, 202, 203, 204, 205, 206, 207, 208, 209, 210, 215, 230, 299, 301])
def test_uses_the_fire_that_burns_already(world, server, lit):  # noqa: F811
    """Whatever is left of it, the furnace does not cool down, and no stick is lost."""
    give(world, (20, stack("raw_iron")), (21, stack("stick", 30)))
    server = WindowServer(world, "furnace", size=3)
    server.lit = lit
    do(world, server, "smelt", ticks=1000, item_name="raw_iron", count=1, fuel="stick", coords=PLACE)
    assert result(world).reason is None and server.count("iron_ingot") == 1 and server.own == [None] * 3
    assert server.cooled == 0 and server.count("stick") >= 29


def test_smelts_with_what_it_burns(world, server):  # noqa: F811
    """The reserve in the furnace is not from what is still to be smelted."""
    give(world, (20, stack("coal", 64)), (21, stack("coal", 26)))
    server = WindowServer(world, "furnace", size=3)
    server.smelts = {"coal": "diamond"}
    do(world, server, "smelt", ticks=20000, item_name="coal", count=80, fuel="coal", coords=PLACE)
    assert result(world).reason is None, result(world)
    assert server.count("diamond") == 80 and server.own == [None] * 3


def test_burns_what_was_picked_up(world, server):  # noqa: F811
    give(world, (20, stack("raw_iron")), (21, stack("coal", 2)))
    world.inventory.picked_up["coal"] = 2
    server = WindowServer(world, "furnace", size=3)
    do(world, server, "smelt", ticks=1000, item_name="raw_iron", count=1, fuel="coal", coords=PLACE)
    assert result(world).reason is None, result(world)
    assert (server.count("iron_ingot"), server.count("coal")) == (1, 1) and server.own == [None] * 3


def test_does_not_burn_what_is_still_to_be_smelted(world, server):  # noqa: F811
    """What is in the other hand cannot replace it."""
    give(world, (20, stack("coal", 64)), (21, stack("coal", 6)), (45, stack("coal", 20)))
    server = WindowServer(world, "furnace", size=3)
    server.smelts = {"coal": "diamond"}
    do(world, server, "smelt", ticks=20000, item_name="coal", count=70, fuel="coal", coords=PLACE)
    assert result(world).reason is Reason.MISSING and "I have no coal to burn" in result(world).detail
    assert server.count("coal") == 70 and server.own == [None] * 3


FULL = [(slot, stack("dirt", 64)) for slot in range(9, 43)]


@pytest.mark.parametrize("latency", [0, 4])
@pytest.mark.parametrize("fuel,given,lit,left,back", [
    ("coal", 3, 0, "coal", 2), ("coal", 3, 300, "coal", 3), ("coal", 12, 0, "coal", 11),
    ("lava_bucket", 1, 0, "bucket", 1), ("lava_bucket", 1, 195, "bucket", 1),
    ("lava_bucket", 1, 300, "lava_bucket", 1)])
def test_fuel_comes_back_before_the_result(world, server, fuel, given, lit, left, back, latency):  # noqa: F811
    """The place of the fuel is free while it is in the furnace, but not for the result. The rest of the fire is so
    long that the bucket is there only when the result is."""
    give(world, *FULL, (43, stack("raw_iron", 2)), (44, stack(fuel, given)))
    server = WindowServer(world, "furnace", size=3, latency=latency)
    server.lit = lit
    do(world, server, "smelt", ticks=1000, item_name="raw_iron", count=1, fuel=fuel, coords=PLACE)
    assert result(world).reason is Reason.REFUSED and "no room for iron_ingot" in result(world).detail
    assert (server.count(left), server.count("raw_iron")) == (back, 1) and not server.on_ground
    assert server.own[:2] == [None] * 2 and server.count("iron_ingot", server.own) == 1


@pytest.mark.parametrize("count,given", [(2, 3), (70, 12)])
def test_smelts_all_with_a_full_inventory(world, server, count, given):  # noqa: F811
    """The result gets the place of what was smelted, and the fuel its own."""
    iron = [(43, stack("raw_iron", min(count, 64))), (42, stack("raw_iron", 6) if count > 64 else stack("dirt", 64))]
    give(world, *FULL[:-1], *iron, (44, stack("coal", given)))
    server = WindowServer(world, "furnace", size=3)
    do(world, server, "smelt", ticks=20000, item_name="raw_iron", count=count, fuel="coal", coords=PLACE)
    assert result(world).reason is None, result(world)
    assert (server.count("iron_ingot"), server.count("coal")) == (count, given - (count + 7) // 8)
    assert server.own == [None] * 3


@pytest.mark.parametrize("fuel,given,left", [("coal", 3, "coal"), ("lava_bucket", 1, "bucket")])
def test_says_when_the_fuel_cannot_come_back(world, server, fuel, given, left):  # noqa: F811
    """The bot has picked up something else meanwhile."""
    give(world, *FULL, (43, stack("raw_iron", 2)), (44, stack(fuel, given)))
    server = WindowServer(world, "furnace", size=3)

    def pick_up():
        i = server.shared.index(None)
        server.shared[i] = stack("cobblestone")
        server.send("container_set_slot", window_id=server.number, state_id=1, slot=3 + i, itemstack=server.shared[i])

    def step():
        if server.own[1] is not None and None in server.shared and server.cursor is None:
            pick_up()
    do(world, server, "smelt", ticks=1000, during=step, item_name="raw_iron", count=1, fuel=fuel, coords=PLACE)
    assert result(world).reason is Reason.REFUSED and f"no room for {left}" in result(world).detail
    assert server.count(left, server.own) == given - (fuel == "coal") and server.count("iron_ingot", server.own) == 1


def test_fuel_comes_back_first_after_a_failure(world, server):  # noqa: F811
    """Somebody has changed what is to be smelted, after the first ingot."""
    give(world, *FULL, (43, stack("raw_iron", 3)), (44, stack("coal", 3)))
    server = WindowServer(world, "furnace", size=3)

    def change():
        server.own[0] = stack("gravel")
        server.send("container_set_slot", window_id=server.number, state_id=1, slot=0, itemstack=server.own[0])
    server.at[300] = change
    do(world, server, "smelt", ticks=2000, item_name="raw_iron", count=2, fuel="coal", coords=PLACE)
    assert "nothing comes from raw_iron" in result(world).detail
    assert server.count("coal") == 2 and server.own[1] is None


def test_smelts_more_than_a_stack(world, server):  # noqa: F811
    give(world, (20, stack("raw_iron", 64)), (22, stack("raw_iron", 10)), (21, stack("coal", 20)))
    server = WindowServer(world, "furnace", size=3)
    do(world, server, "smelt", ticks=20000, item_name="raw_iron", count=70, fuel="coal", coords=PLACE)
    assert result(world).reason is None, result(world)
    assert (server.count("iron_ingot"), server.count("raw_iron"), server.count("coal")) == (70, 4, 11)


@pytest.mark.parametrize("item,fuel,given,text", [
    ("raw_iron", "stick", 3, "I have no stick to burn"), ("dirt", "coal", 3, "nothing comes from dirt"),
    ("raw_iron", "dirt", 0, "I have no dirt to burn"), ("raw_iron", "cobblestone", 3, "nothing comes from raw_iron")])
def test_does_not_smelt(world, server, item, fuel, given, text):  # noqa: F811
    """Everything that is left comes back."""
    give(world, (20, stack(item, 5)), *[(21, stack(fuel, given))] * bool(given))
    server = WindowServer(world, "furnace", size=3)
    do(world, server, "smelt", ticks=4000, item_name=item, count=5, fuel=fuel, coords=PLACE)
    assert text in result(world).detail
    assert server.count(item) + server.count("iron_ingot") == 5 and server.own == [None] * 3


def test_what_was_picked_up_counts(world, server):  # noqa: F811
    """count_items leaves it out, for the search for what falls."""
    give(world, (20, stack("cobblestone", 5)))
    world.inventory.picked_up["cobblestone"] = 5
    server = WindowServer(world)
    do(world, server, "put", item_name="cobblestone", count=5, coords=PLACE)
    assert result(world).reason is None and server.count("cobblestone", server.own) == 5


def test_other_hand_does_not_count(world, server):  # noqa: F811
    give(world)
    world.inventory.slots[45] = stack("cobblestone", 5)
    do(world, WindowServer(world), "put", item_name="cobblestone", count=5, coords=PLACE)
    assert result(world).reason is Reason.MISSING and "I have only 0" in result(world).detail


@pytest.mark.parametrize("room,got", [(4, 4), (0, 0), (64, 9)])
def test_takes_a_result(world, server, room, got):  # noqa: F811
    """What has no room stays in the furnace. It cannot be put back there."""
    give(world, *((slot, stack("dirt", 64)) for slot in range(9, 44)),
         (44, stack("iron_ingot", 64 - room) if room < 64 else None))
    server = WindowServer(world, "furnace", own={2: stack("iron_ingot", 9)}, size=3)
    do(world, server, "take", item_name="iron_ingot", count=9, coords=PLACE)
    assert (result(world).reason is None) == (got == 9) and (got == 9 or f"I got only {got}" in result(world).detail)
    assert server.count("iron_ingot") == 64 * (room < 64) - room * (room < 64) + got and not server.on_ground
    assert server.count("iron_ingot", server.own) == 9 - got


def test_takes_a_part_of_a_result(world, server):  # noqa: F811
    """The server gives only all of it."""
    give(world, (20, stack("iron_ingot", 60)))
    server = WindowServer(world, "furnace", own={2: stack("iron_ingot", 9)}, size=3)
    do(world, server, "take", item_name="iron_ingot", count=5, coords=PLACE)
    assert result(world).reason is None and server.count("iron_ingot") == 69 and server.own[2] is None


@pytest.mark.parametrize("held", [5, 20])
def test_puts_what_also_is_a_result(world, server, held):  # noqa: F811
    """A click on the result with the same in hand takes it out."""
    give(world, (20, stack("iron_ingot", held)))
    server = WindowServer(world, "furnace", own={2: stack("iron_ingot", 3)}, size=3)
    do(world, server, "put", item_name="iron_ingot", count=5, coords=PLACE)
    assert result(world).reason is None and server.count("iron_ingot") == held - 5
    assert server.own[2].count == 3 and server.own[0].count == 5


def test_takes_more_than_there_was(world, server):  # noqa: F811
    """A hopper fills the slot again after each stack."""
    give(world)
    server = WindowServer(world, own={0: stack("cobblestone", 64)})
    old = server.window_click

    def window_click(r):
        old(r)
        if server.own[0] is None and server.cursor is None:
            server.own[0] = stack("cobblestone", 64)
            server.send_content()
    server.window_click = window_click
    do(world, server, "take", item_name="cobblestone", count=100, coords=PLACE)
    assert result(world).reason is None and server.count("cobblestone") == 100


def test_smelts_beside_a_stack_that_is_nearly_full(world, server):  # noqa: F811
    give(world, (20, stack("raw_iron", 9)), (21, stack("coal", 3)), (22, stack("iron_ingot", 60)))
    server = WindowServer(world, "furnace", size=3)
    do(world, server, "smelt", ticks=4000, item_name="raw_iron", count=9, fuel="coal", coords=PLACE)
    assert result(world).reason is None and server.count("iron_ingot") == 69


@pytest.mark.parametrize("room", [0, 4])
def test_smelts_without_room(world, server, room):  # noqa: F811
    give(world, *((slot, stack("dirt", 64)) for slot in range(9, 42)), (42, stack("iron_ingot", 64 - room)),
         (43, stack("raw_iron", 15)), (44, stack("coal", 10)))
    server = WindowServer(world, "furnace", size=3)
    do(world, server, "smelt", ticks=4000, item_name="raw_iron", count=9, fuel="coal", coords=PLACE)
    assert result(world).reason is Reason.REFUSED and "no room for iron_ingot" in result(world).detail
    assert not server.on_ground and server.count("iron_ingot") == 64
    assert server.own[2].count == 9 - room


def test_bucket_of_the_lava_comes_back(world, server):  # noqa: F811
    give(world, (20, stack("raw_iron", 64)), (22, stack("raw_iron", 46)), (30, stack("lava_bucket")),
         (31, stack("lava_bucket")))
    server = WindowServer(world, "furnace", size=3)
    do(world, server, "smelt", ticks=26000, item_name="raw_iron", count=110, fuel="lava_bucket", coords=PLACE)
    assert result(world).reason is None, result(world)
    assert server.count("iron_ingot") == 110 and server.count("bucket") == 2 and server.own == [None] * 3


def test_leaves_the_fuel_of_somebody_else(world, server):  # noqa: F811
    give(world, (20, stack("dirt", 2)), (21, stack("stick", 2)))
    server = WindowServer(world, "furnace", own={1: stack("coal", 10)}, size=3)
    do(world, server, "smelt", item_name="dirt", count=2, fuel="stick", coords=PLACE)
    assert result(world).reason is Reason.BLOCKED and server.own[1].count == 10 and server.count("coal") == 0


@pytest.mark.parametrize("latency", [0, 5, 12])
@pytest.mark.parametrize("tick", range(1, 16))
def test_stopped_in_the_middle(world, server, tick, latency):  # noqa: F811
    """The server does not send the inventory again after the window is closed. What it has sent before still counts."""
    give(world, (20, stack("bread", 10)))
    server = WindowServer(world, own={0: stack("bread", 64)}, latency=latency)

    def stop():
        if server.opened_at is not None and server.now - server.opened_at == tick:
            world.bot.jobs.stop()
            world.bot.jobs.step()
    do(world, server, "take", ticks=100, during=stop, item_name="bread", count=64, coords=PLACE)
    for _ in range(20):
        server.tick()
    inventory = world.inventory
    assert [i and (i.name, i.count) for i in inventory.slots[9:45]] == [i and (i.name, i.count) for i in server.shared]
    assert not server.is_open and inventory.opened_window is None and inventory.cursor_item is None


def test_window_without_the_inventory_is_closed(world, server):  # noqa: F811
    """A lectern has only its book."""
    give(world)
    server = WindowServer(world)
    server.send_content = lambda: server.send("container_set_content", window_id=server.number, state_id=1,
                                              slots=[None], carried=None)
    do(world, server, "take", item_name="book", count=1, coords=PLACE)
    assert "does not open" in result(world).detail and not server.is_open and world.inventory.opened_window is None


def test_furnace_of_somebody_else(world, server):  # noqa: F811
    give(world, (20, stack("raw_iron", 5)), (21, stack("coal", 5)))
    server = WindowServer(world, "furnace", own={0: stack("beef", 4)}, size=3)
    do(world, server, "smelt", item_name="raw_iron", count=5, fuel="coal", coords=PLACE)
    assert result(world).reason is Reason.BLOCKED and server.own[0].name == "beef"
    fill(world.grid, PLACE.tuple, PLACE.tuple, "stone")
    do(world, server, "smelt", item_name="raw_iron", count=5, fuel="coal", coords=PLACE)
    assert result(world).reason is Reason.NOT_FOUND


@pytest.mark.parametrize("line,skill,args", [
    ("put 5 cobblestone 3 1 0", "put", {"item_name": "cobblestone", "count": 5, "coords": PLACE}),
    ("take 12 raw iron 3 1 0", "take", {"item_name": "raw_iron", "count": 12, "coords": PLACE}),
    ("smelt 5 raw iron with oak planks 3 1 0", "smelt",
     {"item_name": "raw_iron", "count": 5, "fuel": "oak_planks", "coords": PLACE}),
    ("put cobblestone 3 1 0", None, "put how many of what?"), ("put 0 stick 3 1 0", None, "put how many of what?"),
    ("put 5 3 1 0", None, "put how many of what?"), ("smelt 5 raw iron 3 1 0", None, "smelt how many of what?"),
    ("take 5 nonsense 3 1 0", None, "unknown item nonsense"), ("take 3 1 0", None, "take how many of what?"),
    ("smelt 5 beef with 3 1 0", None, "unknown item "), ("put 5 stick 3 1", None, "where?"),
])
def test_command(world, line, skill, args):
    world.chat.process_command_line("debug " + line)
    order = world.bot.jobs.command
    if skill is None:
        assert order is None and args in said(world)[-1]
    else:
        assert (order.skill.name, order.args) == (skill, args)


def test_window_after_another_one(world):
    """The server can open one without closing the other. Its content is not that of the first."""
    inventory = world.inventory
    came(world, "open_screen", window_id=1, menu=gamedata.MENUS.index("generic_9x3"), title="")
    came(world, "container_set_content", window_id=1, state_id=1, carried=None, slots=[stack("dirt")] + [None] * 62)
    came(world, "container_set_data", window_id=1, index=0, value=5)
    assert inventory.window_slots[0].name == "dirt" and inventory.window_data == {0: 5}
    came(world, "open_screen", window_id=2, menu=gamedata.MENUS.index("furnace"), title="")
    assert inventory.window_slots is None and inventory.window_data == {}
    came(world, "container_set_data", window_id=1, index=0, value=5)
    assert inventory.window_data == {}

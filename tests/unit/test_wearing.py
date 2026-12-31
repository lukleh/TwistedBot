"""Armor. The server moves things as AbstractContainerMenu.doClick does for SWAP."""

import pytest
from fakes import stack
from test_danger import field  # noqa: F401, a fixture

from twistedbot import wearing, wire
from twistedbot.inventory import FIRST_ACTIVE_SLOT, MAIN_SLOT, OFFHAND_SLOT, SWAP


def play(world, refuses=False, ticks=60):
    seen, slots = len(world.protocol.sent), world.inventory.slots
    for _ in range(ticks):
        world.bot.jobs.step()
        sent, seen = world.protocol.sent[seen:], len(world.protocol.sent)
        for name, body in sent:
            if name == "container_click":
                r = wire.Reader(body)
                r.varint(), r.varint()
                slot, button, mode = r.i16(), r.i8(), r.varint()
                assert mode == SWAP
                now, there = slots.copy(), FIRST_ACTIVE_SLOT + button
                fits = slot >= MAIN_SLOT or wearing.SLOTS.get(now[there].name.rpartition("_")[2]) == slot
                if fits and not (refuses and slot < MAIN_SLOT):
                    now[slot], now[there] = now[there], now[slot]
                world.inventory.set_slots(0, now, None)
                slots = now
        world.game_ticks += 1


def worn(world):
    return [item and item.name for item in world.inventory.slots[5:9]]


def test_puts_on_the_best(field):  # noqa: F811
    names = "iron_boots", "leather_boots", "golden_helmet", "iron_sword", "chainmail_leggings"
    for slot, name in enumerate(names, 10):
        field.inventory.set_slot(0, slot, stack(name))
    play(field)
    assert worn(field) == ["golden_helmet", None, "chainmail_leggings", "iron_boots"]


@pytest.mark.parametrize("before,given,after", [
    ("iron_boots", "leather_boots", "iron_boots"), ("iron_boots", "diamond_boots", "diamond_boots"),
    ("iron_boots", "iron_boots", "iron_boots")])
def test_changes_only_for_something_better(field, before, given, after):  # noqa: F811
    field.inventory.set_slot(0, 8, stack(before))
    field.inventory.set_slot(0, 20, stack(given))
    play(field)
    assert worn(field)[3] == after
    clicks = [name for name, _ in field.protocol.sent if name == "container_click"]
    assert bool(clicks) == (before != after)


def test_needs_no_room(field):  # noqa: F811
    for slot in range(MAIN_SLOT, OFFHAND_SLOT):
        field.inventory.set_slot(0, slot, stack("iron_sword"))
    field.inventory.set_slot(0, 8, stack("leather_boots"))
    field.inventory.set_slot(0, 20, stack("iron_boots"))
    play(field)
    names = [item.name for item in field.inventory.slots[MAIN_SLOT:OFFHAND_SLOT]]
    assert worn(field)[3] == "iron_boots" and names.count("leather_boots") == 1 and names.count("iron_sword") == 35


def test_does_not_try_all_the_time_when_the_server_refuses(field):  # noqa: F811
    field.inventory.set_slot(0, 20, stack("iron_boots"))
    play(field, refuses=True, ticks=100)
    assert len([name for name, _ in field.protocol.sent if name == "container_click"]) <= 2


def test_not_in_creative_mode(field):  # noqa: F811
    field.bot.status.game_mode = "creative"
    field.inventory.set_slot(0, 20, stack("iron_boots"))
    play(field)
    assert worn(field)[3] is None

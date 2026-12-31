"""What the bot carries. The server decides about the content; the bot only sends clicks and waits for the answer."""

import struct
from collections import Counter

from . import logbot, packets, wire

log = logbot.getlogger("INVENTORY")

PLAYER_WINDOW = 0
SLOTS = 46
CRAFTED_SLOT = 0
MAIN_SLOT = 9
FIRST_ACTIVE_SLOT = 36
OFFHAND_SLOT = 45
SHARED_SLOTS = OFFHAND_SLOT - MAIN_SLOT  # in every other window too; changes come only for that one
SLOTS_AFTER_SHARED = {"crafter_3x3": 1}  # in the others the shared ones are the last
OUTSIDE = -999

CLICK, QUICK_MOVE, SWAP, CLONE, THROW = 0, 1, 2, 3, 4
CLICK_ONE, CLICK_STACK = 0, 1  # how much is thrown
NO_STATE = 1 << 15  # the server counts only up to this


class Inventory:
    """Slots of the window with the inventory: 0 crafted item, 1-4 crafting, 5-8 armour, 9-35 the main part,
    36-44 the row at the bottom of the screen, 45 the other hand."""

    def __init__(self, world):
        self.world = world
        self.clear()

    def clear(self):
        self.slots = [None] * SLOTS
        self.picked_up = Counter()  # how many of each item, since the connection was made; never less than it was
        self.unanswered = 0  # clicks
        self.answer = None
        self.active_slot = 0
        self.cursor_item = None
        self.opened_window = None
        self.unwanted_until = 0  # tick; who has clicked on the block is gone before the window is open
        self.closed_window = None  # the last one; answers for it can still come
        self.first_shared = None  # number of the first shared slot in the opened window
        self.slots_after = 0
        self.window_slots = None  # what is in the opened window without the shared ones, when the server has sent it
        self.window_data = {}  # numbers that it shows, see WINDOW_DATA

    # ---- from the server

    def window_opened(self, window_id, menu=None):
        self.opened_window = window_id
        self.first_shared = self.window_slots = None
        self.window_data = {}
        self.unanswered = 0  # the server ignores clicks to another window
        self.slots_after = SLOTS_AFTER_SHARED.get(menu, 0)
        if self.world.game_ticks < self.unwanted_until:
            self.close_window()

    def window_closed(self):
        """What was on the cursor goes back to the inventory or falls to the ground."""
        if self.opened_window is not None:
            self.closed_window = self.opened_window
        self.opened_window = self.window_slots = None
        self.cursor_item = None
        self.unanswered = 0  # the server says nothing to clicks in a window that is not there

    def set_slots(self, window_id, slots, carried):
        """The server does not send the shared slots again after a window is closed. So they count from that one too."""
        first = len(slots) - self.slots_after - SHARED_SLOTS
        if window_id == PLAYER_WINDOW:
            self.cursor_item = carried
            self.slots = slots
            self.unanswered = max(0, self.unanswered - 1)
            if self.unanswered == 0:
                self.answer = self.count_items()
        elif window_id == self.opened_window and first >= 0:
            self.cursor_item = carried
            self.first_shared = first
            self.slots[MAIN_SLOT:OFFHAND_SLOT] = slots[first:first + SHARED_SLOTS]
            self.window_slots = slots[:first] + slots[first + SHARED_SLOTS:]
            self.unanswered = max(0, self.unanswered - 1)
        elif self.is_just_closed(window_id) and first >= 0:
            self.first_shared = first
            self.slots[MAIN_SLOT:OFFHAND_SLOT] = slots[first:first + SHARED_SLOTS]

    def is_just_closed(self, window_id):
        return self.opened_window is None and window_id == self.closed_window

    def set_slot(self, window_id, slot, itemstack):
        if window_id == PLAYER_WINDOW:
            self.slots[slot] = itemstack
        elif (window_id == self.opened_window or self.is_just_closed(window_id)) and self.first_shared is not None:
            place = slot - self.first_shared
            if 0 <= place < SHARED_SLOTS:
                self.slots[MAIN_SLOT + place] = itemstack
            elif self.window_slots is not None:
                self.window_slots[slot if place < 0 else slot - SHARED_SLOTS] = itemstack

    def set_window_data(self, window_id, index, value):
        if window_id == self.opened_window:
            self.window_data[index] = value

    def set_by_index(self, index, itemstack):
        """The numbers that the server uses for the inventory of the player differ from those of the window."""
        if index < 9:
            slot = FIRST_ACTIVE_SLOT + index
        elif index < 36:
            slot = index
        elif index < 40:
            slot = 44 - index
        elif index == 40:
            slot = OFFHAND_SLOT
        else:
            return
        self.slots[slot] = itemstack

    # ---- questions

    @property
    def held_item(self):
        return self.slots[FIRST_ACTIVE_SLOT + self.active_slot]

    def occupied_slots(self):
        return [(i, item) for i, item in enumerate(self.slots) if item is not None and i != CRAFTED_SLOT]

    def count_items(self):
        """How many of each item there are, less those picked up."""
        counts = Counter()
        for item in [*self.slots[CRAFTED_SLOT + 1:], self.cursor_item]:
            if item is not None:
                counts[item.name] += item.count
        counts.subtract(self.picked_up)
        return counts

    def count_shared(self, name):
        """How many of them the bot can put somewhere, without armour and the other hand."""
        return sum(item.count for item in self.slots[MAIN_SLOT:OFFHAND_SLOT] if item is not None and item.name == name)

    @staticmethod
    def is_active(slot):
        """Whether it is in the bottom row, where the bot can hold it."""
        return FIRST_ACTIVE_SLOT <= slot < OFFHAND_SLOT

    def find_item(self, name):
        """Slot with the item, one in the bottom row if possible."""
        slots = [i for i, item in self.occupied_slots() if item.name == name and i >= 9]
        return max(slots, key=self.is_active, default=None)

    # ---- clicks

    def _click(self, slot, button, mode):
        """The server sends the whole content after every click made with another state than it has. So there is one
        answer to each, and when all have come, the server has done them all."""
        self.close_window()
        self.unanswered += 1
        self.answer = None
        self.world.protocol.send("container_click", packets.container_click(
            PLAYER_WINDOW, NO_STATE, slot, button, mode))

    def click_window(self, slot, button, mode=CLICK):
        """In the opened window, with its numbers of the slots. The left button (0) takes the stack, puts it down or
        changes it for what is there; the right one (1) puts down one item. QUICK_MOVE sends a stack to the other part
        of the window."""
        self.unanswered += 1
        self.world.protocol.send("container_click", packets.container_click(
            self.opened_window, NO_STATE, slot, button, mode))

    def ask_for_content(self):
        """With a click that does nothing else."""
        self._click(OUTSIDE, 0, CLONE)

    def put_away_cursor(self):
        if None in self.slots[MAIN_SLOT:OFFHAND_SLOT]:
            self._click(self.slots.index(None, MAIN_SLOT), 0, CLICK)

    def close_window(self):
        """The server ignores clicks to the inventory while another window is open."""
        if self.opened_window is not None:
            self.world.protocol.send("container_close", wire.varint(self.opened_window))
            self.window_closed()

    def throw_one(self, slot):
        """The server does nothing when there is something on the cursor."""
        self._click(slot, CLICK_ONE, THROW)

    def drop_slot(self, slot):
        if self.cursor_item is not None:
            self._click(OUTSIDE, 0, CLICK)
            self.cursor_item = None
        self._click(slot, CLICK_STACK, THROW)

    def hold_slot(self, slot):
        if self.is_active(slot):
            self.active_slot = slot - FIRST_ACTIVE_SLOT
        else:
            row = self.slots[FIRST_ACTIVE_SLOT:OFFHAND_SLOT]
            if None in row:
                self.active_slot = row.index(None)
            self._click(slot, self.active_slot, SWAP)
        self.send_active_slot()

    def send_active_slot(self):
        self.world.protocol.send("set_carried_item", struct.pack(">h", self.active_slot))

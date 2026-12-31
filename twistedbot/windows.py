"""Chests, furnaces and other blocks with a window: what the bot puts there and what it takes.

Only the content that the server sends says what has really moved, because hoppers and other players use them too.
"""

import contextlib

from . import logbot
from .inventory import CLICK, MAIN_SLOT, OFFHAND_SLOT, QUICK_MOVE
from .jobs import Failed, Reason, skill
from .using import use_block

log = logbot.getlogger("WINDOWS")

MAX_ANSWER_TICKS = 100
LEFT, RIGHT = 0, 1
MAX_ROUNDS = 100  # stacks for one order

FURNACES = "furnace", "blast_furnace", "smoker"
INPUT, FUEL, RESULT = range(3)
BURNING = 0  # number of the window: ticks until the fuel is burnt
RESERVE = 8  # pieces of fuel in the furnace; the worst, bamboo in a smoker, burns 25 ticks
SMELTING_TICKS = 200
CHECK_TICKS = 20


@contextlib.asynccontextmanager
async def window_of(job, coords):
    """Opens the block and closes it at the end, whatever happens."""
    inventory = job.world.inventory
    inventory.close_window()
    inventory.unwanted_until = 0
    name = job.world.grid.get_state(*coords.tuple).name
    try:
        await use_block(job, coords)
        await job.until(lambda: inventory.window_slots is not None, MAX_ANSWER_TICKS, Reason.REFUSED,
                        f"{name} at {coords} does not open")
        yield Window(job, inventory.opened_window, f"{name} at {coords}", [RESULT] if name in FURNACES else [])
    finally:
        if inventory.world is job.world and job.world.protocol is not None:
            if inventory.opened_window is None:
                inventory.unwanted_until = job.world.game_ticks + MAX_ANSWER_TICKS
            inventory.close_window()


class Window:
    def __init__(self, job, number, title, results=()):
        """Nothing can be put into the slots with results."""
        self.job, self.number, self.title, self.results = job, number, title, results
        self.inventory = job.world.inventory

    def check(self):
        """The server closes it when the block is broken, or when somebody pushes the bot away."""
        if self.inventory.opened_window != self.number:
            raise Failed(Reason.MOVED, f"{self.title} was closed")

    def click(self, slot, button, mode):
        self.inventory.click_window(slot, button, mode)

    async def answers(self):
        def is_answered():
            self.check()
            return self.inventory.unanswered == 0
        await self.job.until(is_answered, MAX_ANSWER_TICKS, Reason.REFUSED, "the server does not answer my clicks")

    def content(self):
        """All slots by the number that the clicks need."""
        inventory = self.inventory
        first = inventory.first_shared
        shared = inventory.slots[MAIN_SLOT:OFFHAND_SLOT]
        return dict(enumerate(inventory.window_slots[:first] + shared + inventory.window_slots[first:]))

    def own_slots(self):
        first, size = self.inventory.first_shared, OFFHAND_SLOT - MAIN_SLOT
        return [slot for slot in self.content() if not first <= slot < first + size]

    def shared_slots(self):
        first = self.inventory.first_shared
        return list(range(first, first + OFFHAND_SLOT - MAIN_SLOT))

    async def move(self, name, count, sources, targets):
        """Moves so many from the ones to the others. Returns how many it could, by what the bot has then. A result
        comes as a whole, because it cannot be put back."""
        gives = sources[0] in self.shared_slots()
        start = self.held(name)
        targets = [slot for slot in targets if slot not in self.results]  # with the same in hand, a click takes it

        def moved():
            return (start - self.held(name)) * (1 if gives else -1)
        for _ in range(MAX_ROUNDS):
            before = moved()
            left = count - before
            if left <= 0:
                break
            content = self.content()
            source = next((slot for slot in sources if content[slot] is not None and content[slot].name == name), None)
            if source is None:
                break
            item = content[source]
            target = self.place_for(item, content, targets)
            if target is None:
                break
            if source in self.results:  # what has no room stays there
                self.click(source, LEFT, QUICK_MOVE)
                await self.answers()
            else:
                await self.carry(source, target, min(left, item.count), item.count)
            if moved() <= before:
                break  # the server does not want it there
        return max(0, moved())

    def held(self, name):
        """What the bot picks up meanwhile does not count."""
        return self.inventory.count_items()[name]

    @staticmethod
    def place_for(item, content, targets):
        """First where the same is. What does not fit there goes back."""
        most = item.get("max_stack_size", 64)
        for slot in targets:
            other = content[slot]
            if other is not None and (other.name, other.changes) == (item.name, item.changes) and other.count < most:
                return slot
        return next((slot for slot in targets if content[slot] is None), None)

    async def carry(self, source, target, count, available):
        """What is not to be moved goes back. At the end the cursor is empty, or the window is closed, which does the
        same."""
        if self.inventory.cursor_item is not None:
            raise Failed(Reason.REFUSED, f"I hold {self.inventory.cursor_item}")
        self.click(source, LEFT, CLICK)
        if count == available:
            self.click(target, LEFT, CLICK)
        else:
            for _ in range(count):
                self.click(target, RIGHT, CLICK)
        await self.answers()
        if self.inventory.cursor_item is not None:  # with an empty hand it would take what has come there meanwhile
            self.click(source, LEFT, CLICK)
            await self.answers()
        while (item := self.inventory.cursor_item) is not None:  # somebody else has put something there
            place = self.place_for(item, self.content(), self.shared_slots())
            if place is None:
                raise Failed(Reason.REFUSED, f"{item} does not go to {self.title}")
            self.click(place, LEFT, CLICK)
            await self.answers()


# ---- skills

@skill("put", title=lambda world, item_name, count, coords: f"put {count} {item_name} to {coords}")
async def put(job, item_name, count, coords):
    held = job.world.inventory.count_shared(item_name)
    if held < count:
        raise Failed(Reason.MISSING, f"I have only {held} {item_name}")
    async with window_of(job, coords) as window:
        moved = await window.move(item_name, count, window.shared_slots(), window.own_slots())
        if moved < count:
            raise Failed(Reason.REFUSED, f"only {moved} {item_name} could get to {window.title}")


@skill("take", title=lambda world, item_name, count, coords: f"take {count} {item_name} from {coords}")
async def take(job, item_name, count, coords):
    async with window_of(job, coords) as window:
        moved = await window.move(item_name, count, window.own_slots(), window.shared_slots())
        if moved < count:
            is_there = any(item is not None and item.name == item_name for item in job.world.inventory.window_slots)
            raise Failed(Reason.REFUSED if is_there else Reason.MISSING,
                         f"I got only {moved} {item_name} from {window.title}")


@skill("smelt", title=lambda world, item_name, count, fuel, coords: f"smelt {count} {item_name} at {coords}")
async def smelt(job, item_name, count, fuel, coords):
    """Puts it in with some fuel, waits and takes what comes out. The furnace has to be empty."""
    name = job.world.grid.get_state(*coords.tuple).name
    if name not in FURNACES:
        raise Failed(Reason.NOT_FOUND, f"there is no furnace at {coords}, but {name}")
    inventory = job.world.inventory
    held = inventory.count_shared(item_name)
    if held < count:
        raise Failed(Reason.MISSING, f"I have only {held} {item_name}")
    async with window_of(job, coords) as window:
        if any(inventory.window_slots[slot] is not None for slot in (INPUT, FUEL, RESULT)):
            raise Failed(Reason.BLOCKED, f"{window.title} is not empty")
        try:
            done, waited, seen = 0, 0, 0  # seen: results in the furnace
            to_do = count
            while done < count:
                window.check()
                slots = inventory.window_slots
                if slots[RESULT] is not None and slots[INPUT] is None:
                    if not to_do:  # before the result gets the place that the fuel had
                        await take_back(window, FUEL)
                        if (left := inventory.window_slots[FUEL]) is not None:
                            raise Failed(Reason.REFUSED, f"I have no room for {left.name}")
                    result = slots[RESULT].name
                    got = await window.move(result, slots[RESULT].count, [RESULT], window.shared_slots())
                    if got == 0:
                        raise Failed(Reason.REFUSED, f"I have no room for {result}")
                    done, waited, seen = done + got, 0, 0
                    continue
                if slots[INPUT] is None and to_do:
                    put_in = await window.move(item_name, min(to_do, 64), window.shared_slots(), [INPUT])
                    if put_in == 0:
                        raise Failed(Reason.REFUSED, f"{item_name} does not go to {window.title}")
                    to_do -= put_in
                    continue
                if slots[FUEL] is not None and slots[FUEL].name != fuel:
                    await take_back(window, FUEL)  # the bucket of the lava
                await add_fuel(window, fuel, inventory.count_shared(fuel) - to_do * (fuel == item_name))
                await job.wait(CHECK_TICKS)
                window.check()
                result = inventory.window_slots[RESULT]
                before, seen = seen, result.count if result else 0
                waited = 0 if seen > before else waited + CHECK_TICKS
                if waited > 2 * SMELTING_TICKS:
                    raise Failed(Reason.REFUSED, f"nothing comes from {item_name} in {window.title}")
        except Failed:
            if inventory.opened_window == window.number:
                await take_back(window, FUEL, RESULT, INPUT)
            raise


async def add_fuel(window, fuel, spare):
    """Keeps a reserve in the furnace, so that the fire does not go out before the bot sees it: then what is half cooked
    cools down. The furnace takes a piece only when it needs one, and at the end the bot takes back what is left."""
    inventory = window.inventory
    item = inventory.window_slots[FUEL]
    there = item.count if item else 0
    if there > RESERVE // 2:
        return
    added = await window.move(fuel, min(spare, RESERVE - there), window.shared_slots(), [FUEL])
    if not there and not added and not inventory.window_data.get(BURNING):
        raise Failed(Reason.MISSING, f"I have no {fuel} to burn")


async def take_back(window, *slots):
    for slot in slots:
        item = window.inventory.window_slots[slot]
        if item is not None:
            await window.move(item.name, item.count, [slot], window.shared_slots())

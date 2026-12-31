"""Making items from others, in the four places of the inventory or at a crafting table."""

import contextlib
from collections import Counter

from . import gamedata, logbot, wire
from .components import ItemStack
from .inventory import CRAFTED_SLOT, MAIN_SLOT, OFFHAND_SLOT, PLAYER_WINDOW, QUICK_MOVE, SLOTS
from .jobs import Failed, Reason, skill
from .windows import LEFT, Window, window_of

log = logbot.getlogger("CRAFTING")

TABLE = "crafting_table"
SMALL, LARGE = 2, 3  # places in a row
MAX_STACK = 64
LEFT_BEHIND = {"milk_bucket": "bucket", "water_bucket": "bucket", "lava_bucket": "bucket",
               "honey_bottle": "glass_bottle", "dragon_breath": "glass_bottle"}  # by craftRemainder in Items


class InventoryWindow(Window):
    """The one with what the bot wears. It is always open while no other is."""

    def __init__(self, job):
        super().__init__(job, PLAYER_WINDOW, "my inventory")

    def check(self):
        pass

    def click(self, slot, button, mode):
        self.inventory.click(slot, button, mode)

    def content(self):
        return dict(enumerate(self.inventory.slots))

    def own_slots(self):
        return [slot for slot in range(SLOTS) if not MAIN_SLOT <= slot < OFFHAND_SLOT]

    def shared_slots(self):
        return list(range(MAIN_SLOT, OFFHAND_SLOT))


@contextlib.asynccontextmanager
async def inventory_window(job):
    """At the end the server puts back what is left in the places for crafting, as for a player who closes it."""
    inventory = job.world.inventory
    window = InventoryWindow(job)
    inventory.put_away_cursor() if inventory.cursor_item is not None else inventory.ask_for_content()
    try:
        await window.answers()
        yield window
    finally:
        if inventory.world is job.world and job.world.protocol is not None:
            job.world.protocol.send("container_close", wire.varint(PLAYER_WINDOW))


def is_plain(item):
    """Without a name, an enchantment or damage. The bot does not use up the others."""
    return item is not None and not item.changes


def stock_of(window):
    """How many plain items of each kind can be used, and how many of them fit in one place."""
    content, stock, stacks = window.content(), Counter(), {}
    for slot in window.shared_slots():
        if is_plain(item := content[slot]):
            stock[item.name] += item.count
            stacks[item.name] = item.get("max_stack_size", 1)
    return stock, stacks


def recipes_for(item_name, size):
    """Those that fit: [items for one time, {number of the slot: names of what can be there}]."""
    found = []
    for name, count, width, places in gamedata.RECIPES:
        if name != item_name:
            continue
        columns = width or size  # without an order they fill one row after another
        rows = -(-len(places) // columns)
        if columns <= size and rows <= size:
            found.append((count, {1 + i // columns * size + i % columns: gamedata.INGREDIENTS[place]
                                  for i, place in enumerate(places) if place is not None}))
    return found


def choose(places, times, stock, stacks):
    """What to put to each place to make it so many times, or None. One place has one kind of item."""
    left, chosen = stock.copy(), {}
    for slot, names in sorted(places.items(), key=lambda p: len(p[1])):
        name = max((n for n in names if left[n] >= times and stacks[n] >= times), key=left.__getitem__, default=None)
        if name is None:
            return None
        left[name] -= times
        chosen[slot] = name
    return chosen


def plan(recipes, count, stock, stacks, room):
    """The recipe that makes the most of the wanted items at once: (items for one time, times, what goes where)."""
    best = None
    for each, places in recipes:
        most = min(-(-count // each), MAX_STACK, max(1, room // each))
        for times in range(most, 0, -1):
            if best is not None and times * each <= best[0] * best[1]:
                break
            if chosen := choose(places, times, stock, stacks):
                best = each, times, chosen
                break
    return best


def stack_size(item_name):
    return ItemStack(gamedata.ITEM_IDS[item_name], 1).get("max_stack_size", 1)


def room_for(item_name, window):
    content = window.content()
    return room_beside(item_name, window) + stack_size(item_name) * sum(
        content[slot] is None for slot in window.shared_slots())


def room_beside(item_name, window):
    """In the stacks that are there already."""
    items = [window.content()[slot] for slot in window.shared_slots()]
    return sum(stack_size(item_name) - item.count for item in items if is_plain(item) and item.name == item_name)


def have_room(items, window):
    """Whether all of them fit, {name: count}."""
    content = window.content()
    needed = sum(-(-max(0, count - room_beside(name, window)) // stack_size(name)) for name, count in items.items())
    return needed <= sum(content[slot] is None for slot in window.shared_slots())


async def fill(window, slot, name, count):
    """Puts so many to one place, from more stacks when needed."""
    while True:
        content = window.content()
        if content[slot] is not None and content[slot].name != name:
            raise Failed(Reason.REFUSED, f"there is still {content[slot]} in {window.title}")
        there = content[slot].count if content[slot] is not None else 0
        if there >= count:
            return
        source = next((s for s in window.shared_slots() if is_plain(content[s]) and content[s].name == name), None)
        if source is None:
            raise Failed(Reason.MISSING, f"I have no more {name}")
        available = content[source].count
        await window.carry(source, slot, min(count - there, available), available)
        now = window.content()[slot]
        if now is None or now.name != name or now.count <= there:
            raise Failed(Reason.REFUSED, f"{name} does not go to {window.title}")


async def craft_once(window, size, item_name, each, times, chosen):
    for slot, name in chosen.items():
        await fill(window, slot, name, times)
    made = window.content()[CRAFTED_SLOT]
    if made is None or (made.name, made.count) != (item_name, each):
        raise Failed(Reason.REFUSED, f"the server makes {made or 'nothing'} of it")
    comes = Counter({item_name: each * times})
    for name in chosen.values():
        if name in LEFT_BEHIND:
            comes[LEFT_BEHIND[name]] += times
    if not have_room(comes, window):  # the rest would fall to the ground
        raise Failed(Reason.REFUSED, f"I have no room for {item_name}")
    before = window.held(item_name)
    window.click(CRAFTED_SLOT, LEFT, QUICK_MOVE)  # makes it until something is used up
    await window.answers()
    content = window.content()
    for slot in range(1, size * size + 1):
        if content[slot] is not None:  # an empty bucket
            window.click(slot, LEFT, QUICK_MOVE)
    await window.answers()
    got = window.held(item_name) - before
    if got <= 0:
        raise Failed(Reason.REFUSED, f"I did not get {item_name}")
    return got


@skill("craft", title=lambda world, item_name, count, coords=None: f"craft {count} {item_name}")
async def craft(job, item_name, count, coords=None):
    """At least so many, because some recipes make more at once. Without a crafting table only what is small."""
    size = LARGE if coords is not None else SMALL
    recipes = recipes_for(item_name, size)
    if not recipes:
        can_table = bool(recipes_for(item_name, LARGE))
        raise Failed(Reason.NOT_FOUND, f"I need a crafting table for {item_name}" if can_table
                     else f"there is no recipe for {item_name}")
    if coords is not None and (name := job.world.grid.get_state(*coords.tuple).name) != TABLE:
        raise Failed(Reason.NOT_FOUND, f"there is no crafting table at {coords}, but {name}")
    async with window_of(job, coords) if coords is not None else inventory_window(job) as window:
        before, made = window.held(item_name), 0
        while made < count:
            try:
                best = plan(recipes, count - made, *stock_of(window), room_for(item_name, window))
                if best is None:
                    raise Failed(Reason.MISSING, f"I do not have what {item_name} is made of")
                made += await craft_once(window, size, item_name, *best)
            except Failed as e:
                made = window.held(item_name) - before  # the table can be gone right after the last ones came
                raise Failed(e.reason, f"{e.detail}, I made only {made}" if made else e.detail) from e

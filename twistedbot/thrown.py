"""What becomes of the things that the bot has thrown to the commander.

The server says who has picked up each thing. When a player has room for a part of a stack only, it says nothing, not
even that the stack is smaller. Things that lie together become one stack: one of them goes away, nobody has taken it,
and in the same tick of the server the other one grows. The server seldom says where something flies, so the other one
is not always the nearest to the last known place, but it is not far from there.

What goes away without that is lost, or was never thrown: when a command gives the bot something, the server shows it at
the hand for one tick.
"""

from collections import Counter

NEAR_HAND = 0.5  # blocks, where something thrown appears
MAX_WAY = 8  # blocks that it can be away from its last known place
MAX_GAP = 3  # ticks of the bot in which the packets of one tick of the server come


class Thrown:
    def __init__(self):
        self.hands = None  # gives the places from where the bot throws, only while it does
        self.lying = {}  # entity: how many of it the bot has thrown; there can be others in the stack
        self.takers = {}  # entity: who has just taken it
        self.taken = Counter()  # by "commander", "bot" or "somebody"
        self.gone = []  # what has just gone away and nobody has taken: entity, how many, and for how many ticks

    def on_tick(self):
        self.gone = [(entity, count, ticks + 1) for entity, count, ticks in self.gone if ticks < MAX_GAP]

    def on_added(self, entity):
        if (self.hands is not None and entity.name == "item"
                and any(entity.position.distance(hand) < NEAR_HAND for hand in self.hands())):
            self.lying[entity] = 1

    def on_taken(self, entity, taker):
        if entity in self.lying:
            self.takers[entity] = taker

    def on_removed(self, entity):
        count = self.lying.pop(entity, 0)
        taker = self.takers.pop(entity, None)
        if count and taker is not None:
            self.taken[taker] += count
        elif count:
            self.gone.append((entity, count, 0))

    def on_grown(self, entity, by):
        """Which one became a part of which does not matter, only how many. More stacks can come together at once."""
        gone, self.gone, whole = self.gone, [], by
        for other, count, ticks in sorted(gone, key=lambda lost: -lost[1]):  # small ones fit in the next one too
            if by and count <= whole and is_same(entity, other) and entity.position.distance(other.position) < MAX_WAY:
                joined = min(count, by)
                self.lying[entity] = self.lying.get(entity, 0) + joined
                by, count = by - joined, count - joined
            if count:
                self.gone.append((other, count, ticks))

    def still_lying(self, entities):
        """The position and how many, for each stack that the bot sees. After its death it sees other entities."""
        return [(entity.position, left) for entity, count in self.lying.items()
                if entities.get_entity(entity.eid) is entity and (left := min(count, size(entity)))]

    def delivered(self):
        """How many the commander has, by what the server says."""
        return self.taken["commander"]


def size(entity):
    item = entity.data.get("item")
    return item.count if item is not None else 1


def is_same(entity, other):
    a, b = entity.data.get("item"), other.data.get("item")
    return a is not None and b is not None and (a.name, a.changes) == (b.name, b.changes)

"""What becomes of the things that the bot has thrown to the commander.

The server says who has picked up each thing. Those that lie together become one stack: one of them goes away, nobody
has taken it, and right after that the other one grows. The server seldom says where something flies, so the other one
is not always the nearest to the last known place, but it is not far from there.
"""

from collections import Counter

NEAR_HAND = 0.5  # blocks, where something thrown appears
MAX_WAY = 8  # blocks that it can be away from its last known place


class Thrown:
    def __init__(self):
        self.hands = None  # gives the places from where the bot throws, only while it does
        self.lying = {}  # entity: how many of it the bot has thrown; there can be others in the stack
        self.takers = {}  # entity: who has taken something of it last
        self.taken = Counter()  # by "commander", "bot" or "somebody"
        self.gone = []  # what has gone away and nobody has taken: entity, how many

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
            self.gone.append((entity, count))

    def on_grown(self, entity, by):
        for other, count in list(self.gone):
            if count <= by and is_same(entity, other) and entity.position.distance(other.position) < MAX_WAY:
                self.gone.remove((other, count))
                self.lying[entity] = self.lying.get(entity, 0) + count
                by -= count

    def still_lying(self, entities):
        """The position and how many, for each stack that the bot sees. After its death it sees other entities."""
        return [(entity.position, left) for entity, count in self.lying.items()
                if entities.get_entity(entity.eid) is entity and (left := min(count, size(entity)))]

    def delivered(self):
        """How many the commander has. They can take a part of a stack when they have no room for all."""
        return self.taken["commander"] + sum(count - min(count, size(entity)) for entity, count in self.lying.items()
                                             if self.takers.get(entity) == "commander")


def size(entity):
    item = entity.data.get("item")
    return item.count if item is not None else 1


def is_same(entity, other):
    a, b = entity.data.get("item"), other.data.get("item")
    return a is not None and b is not None and (a.name, a.changes) == (b.name, b.changes)

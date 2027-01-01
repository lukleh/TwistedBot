"""The book of ways, as `internal/know` reads it.

A thing is a name, "kind:id" or "kind:id{property}". A way does something: it gives things and needs others. Each number
and each name of a file or a method in it has to be right by itself: nobody looks at them again later.
"""

import collections
import typing

KINDS = ("item", "block", "mob", "effect", "enchantment", "place", "loot", "other")

# All that a player does to get something. "none" is for "is one of", which nobody has to do.
ACTIONS = (
    "none", "find", "mine", "dig", "place", "craft", "cut stone", "smelt", "cook on fire", "brew", "smith", "anvil",
    "grind", "enchant", "kill", "shear", "use on block", "use on mob", "use item", "throw", "open", "brush", "fish",
    "barter", "trade", "hit back", "plant", "breed", "tame", "build mob", "enter portal", "follow eyes", "eat", "drink",
    "sleep", "lure", "wait",
)


class Need(typing.NamedTuple):
    of: tuple  # any of these
    count: float = 1
    stays: bool = False  # it is there afterwards: a tool, a station, a place
    work: tuple = ()  # ticks for one run, for each of `of`; it wears out by one use then
    share: bool = False  # it stays, but each run takes this part of it: a structure has only so many chests


def things(names):
    return tuple(dict.fromkeys([names] if isinstance(names, str) else names))


def used(names, count=1):
    return Need(things(names), count)


def there(names, count=1):
    return Need(things(names), count, True)


def part(names, of):
    """Each run takes one of so many that are in it. Others can take their part of the same one."""
    return Need(things(names), 1 / of, True, (), True)


def tool(work):
    """One of these, by the ticks that it takes with each."""
    return Need(tuple(work), 1, True, tuple(work.values()))


def item(name, what=""):
    return f"item:{name}{{{what}}}" if what else f"item:{name}"


def items(names):
    return [item(n) for n in names]


class Book:
    def __init__(self, version):
        self.version = version
        self.ways = []
        self.facts = collections.defaultdict(dict)
        self.none = {}  # thing -> why it cannot be had in survival
        self.known = ()  # all names, also of what nobody can have

    def way(self, action, gives, *needs, source, once=0, ticks=0, wait=0, grows=0, danger=0, itself=0, when=()):
        """`gives` is a name, or name -> how many are expected, or name -> (how many, the chance of any)."""
        if action not in ACTIONS:
            raise SystemExit(f"{source}: there is no action {action}")
        gifts = []
        for name, amount in ({gives: 1} if isinstance(gives, str) else gives).items():
            mean, chance = amount if isinstance(amount, tuple) else (amount, min(1, amount))
            if mean > 0:
                gifts.append((name, mean, chance))
        if not gifts or any(not need.of for need in needs):
            raise SystemExit(f"{source}: gives {gives} and needs {needs}, one of them is empty")
        for name in [g[0] for g in gifts] + [n for need in needs for n in need.of]:
            if name.partition(":")[0] not in KINDS:
                raise SystemExit(f"{source}: {name} has no kind")
        if itself and len(gifts) > 1:  # the others need it too, and not themselves
            self.way(action, {name: (mean, chance) for name, mean, chance in gifts[1:]}, *needs,
                     there(gifts[0][0], itself), source=source, once=once, ticks=ticks, wait=wait, grows=grows,
                     danger=danger, when=when)
            del gifts[1:]
        self.ways.append({"action": action, "gives": gifts, "needs": needs, "once": once, "ticks": ticks, "wait": wait,
                          "grows": grows, "danger": danger, "itself": itself, "when": tuple(when), "source": source})

    def one_of(self, name, members, source):
        """Who has a member of it has it."""
        for member in members:
            self.way("none", name, used(member), source=source)

    def pack(self):
        """The content of the file. Names, sets of alternatives and sources are written once, then only their number."""
        names, sets, sources, actions = Numbers(), Numbers(), Numbers(), Numbers(ACTIONS)
        ways = []
        for w in self.ways:
            needs = []
            for n in w["needs"]:
                order = sorted(range(len(n.of)), key=n.of.__getitem__)  # the same set in another order is the same
                need = [sets.of(tuple(names.of(n.of[i]) for i in order)), short(n.count), int(n.stays) + int(n.share)]
                needs.append([*need, [short(n.work[i]) for i in order]] if n.work else need)
            gives = [[names.of(g[0]), short(g[1]), short(g[2])] for g in w["gives"]]
            ways.append([actions.of(w["action"]), gives, needs,
                         short(w["once"]), short(w["ticks"]), short(w["wait"]), short(w["grows"]), short(w["danger"]),
                         short(w["itself"]),
                         [list(c) for c in w["when"]], sources.of(w["source"])])
        for name in [*self.facts, *self.none, *sorted(self.known)]:
            names.of(name)
        return {"version": self.version, "things": names, "actions": actions, "sources": sources, "sets": sets,
                "ways": ways, "facts": self.facts, "none": self.none}


class Numbers(list):
    """A list without duplicates; `of` returns the index of the value."""

    def __init__(self, values=()):
        super().__init__(values)
        self.index = {v: i for i, v in enumerate(self)}

    def of(self, value):
        if value not in self.index:
            self.index[value] = len(self)
            self.append(value)
        return self.index[value]


def short(number):
    """Four digits are enough for all that is guessed, and what is counted is a whole number."""
    if float(number).is_integer():
        return int(number)
    return float(f"{number:.4g}")

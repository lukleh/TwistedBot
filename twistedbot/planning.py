"""What to do next to reach goals: a goal is taken apart by methods into other tasks, items to have, and steps, as in a
hierarchical task network. The recipes of the game are one method, so nobody has to write down what a tool needs.

Only the first step of a plan is ever done, then the bot plans again with what it has by then. So a plan may guess, and
nothing has to be repaired when something goes wrong. A goal gets only what the goals before it do not need.

Nothing here knows about trees or huts. A plugin adds a goal or another way to something with a method of its own.
"""

import functools
import itertools
import math
from collections import Counter
from dataclasses import dataclass

from . import gamedata, logbot
from .crafting import LARGE, SMALL, TABLE, is_plain, recipes_for

log = logbot.getlogger("PLANNING")

HAVE = "have"  # its methods get an item and how many are missing
CRAFT, CRAFT_AT_TABLE = "craft", "craft at my table"  # the skills
TICKS_TO_CRAFT, TICKS_AT_TABLE = 20, 60  # guesses
DEPTHS = 2, 4, 6, 9, 12  # how many items are made for each other, an axe from a stick from planks. Short ways first
MAX_TRIALS = 1000  # for a goal and a depth: wool can be dyed in endless ways
METHODS = {}
GATHERED = set()  # what a method gets from the world


@dataclass(frozen=True)
class Task:
    name: str
    args: tuple = ()


@dataclass(frozen=True)
class Have:
    """So many of any of these. They are used up then, except for those that only have to be there, such as a tool."""

    names: frozenset
    count: int = 1
    stays: bool = False


@dataclass(frozen=True)
class Step:
    """One run of a skill, what the bot has more of after it, and how long it takes."""

    skill: str
    args: tuple = ()
    gives: tuple = ()  # pairs of a name and a count
    ticks: float = 0

    def __str__(self):
        return " ".join(map(str, (self.skill, *self.args)))

    @property
    def key(self):
        """Without how many: when 3 did not work, 2 are not a new idea."""
        return self.skill, *self.args[:1]


def method(task, gathers=()):
    """Registers a function that gets the plan and the arguments of the task. It yields lists of Task, Have and Step,
    each of them one way to do it, or nothing when it does not know any now."""
    def register(ways):
        METHODS.setdefault(task, []).append(ways)
        GATHERED.update(gathers)
        obtainable.cache_clear()
        return ways
    return register


def have(names, count=1, stays=False):
    return Have(frozenset([names] if isinstance(names, str) else names), count, stays)


class Plan:
    def __init__(self, job, later):
        self.job, self.later = job, later  # steps that did not work: until which tick they are not tried again
        self.free, self.special = Counter(), Counter()  # what no goal needs yet; damaged ones are not used up
        self.steps, self.ticks = [], 0
        self.depth, self.trials = 0, None  # of the search now, the same ones for all copies
        for _, item in job.world.inventory.occupied_slots():
            (self.free if is_plain(item) else self.special)[item.name] += item.count

    def copy(self):
        other = object.__new__(Plan)
        other.__dict__.update(self.__dict__, free=self.free.copy(), steps=self.steps.copy())
        return other

    def do(self, step):
        if self.later.get(step.key, 0) > self.job.world.game_ticks:
            return False
        self.steps.append(step)
        self.ticks += step.ticks
        self.free.update(dict(step.gives))
        return True

    def take(self, names, count):
        taken = Counter()
        for name in sorted((name for name in names if self.free[name] > 0), key=lambda name: (-self.free[name], name)):
            taken[name] = min(count - taken.total(), self.free[name])
        self.free -= taken
        return +taken

    def first(self):
        """With what later steps get of the same, when it can be done more at once."""
        first = self.steps[0]
        if first.skill in (CRAFT, CRAFT_AT_TABLE):
            return first
        same = [step for step in self.steps if step.key == first.key and len(step.args) == 2]
        if not same:
            return first
        gives = sum((Counter(dict(step.gives)) for step in same), Counter())
        return Step(first.skill, (first.args[0], sum(step.args[1] for step in same)), tuple(gives.items()), first.ticks)


async def make(job, goals, later, together=math.inf):
    """A plan for all goals for which there is a way, the most important one first. The first ones are planned together,
    so that the bot gets the wood for all of them at once. Of the others it takes only the first that is not reached:
    otherwise it would get the wood for a stock before it has a sword."""
    plan = Plan(job, later)
    for number, goal in enumerate(goals):
        if number >= together and plan.steps:
            break
        for plan.depth in DEPTHS:
            plan.trials = itertools.count(1)
            if done := await decompose(plan.copy(), [Task(goal)]):
                plan = done
                break
        else:
            log.msg(f"no way to {goal} now")
    return plan


async def decompose(plan, parts, making=frozenset(), limit=math.inf):
    """The plan with these parts, or None. Making are the items for which this is done, so that nothing is made from
    itself, such as a block of iron from ingots and those from the block."""
    for part in parts:
        if isinstance(part, Step):
            plan = plan if plan.do(part) else None
        elif isinstance(part, Have):
            plan = await supply(plan, part, making, limit)
        else:
            plan = await cheapest(plan, part.name, part.args, making, limit)
        if plan is None or plan.ticks >= limit:
            return None
    return plan


async def cheapest(plan, task, args, making, limit):
    best = None
    for ways in METHODS.get(task, ()):
        try:
            found = list(ways(plan, *args))
        except Exception as e:  # of a plugin
            log.err(e, f"error in the method {ways.__name__} for {task}")
            continue
        for parts in found:
            if next(plan.trials) > MAX_TRIALS:
                return best
            await plan.job.pause()
            trial = await decompose(plan.copy(), parts, making, limit)
            if trial is not None:
                best, limit = trial, trial.ticks
    return best


async def supply(plan, wanted, making, limit):
    """Takes what is there, and gets the rest of the one kind that is the easiest to get."""
    count = wanted.count - (sum(plan.special[name] for name in wanted.names) if wanted.stays else 0)
    if count <= 0:
        return plan
    taken = plan.take(wanted.names, count)
    missing = count - taken.total()
    if missing and len(making) >= plan.depth:
        return None
    if missing:
        best = None
        for name in sorted((wanted.names & obtainable()) - making):
            trial = await cheapest(plan, HAVE, (name, missing), making | {name}, limit)
            if trial is not None:
                best, limit = (trial, name), trial.ticks
        if best is None:
            return None
        plan, name = best
        plan.free[name] -= missing
        taken[name] += missing
    if wanted.stays:
        plan.free += taken
    return plan


@functools.cache
def obtainable():
    """All that can be made from what the methods get from the world. The search leaves out the rest."""
    known, size = set(GATHERED), 0
    while size < len(known):
        size = len(known)
        known |= {name for name, _, _, places in gamedata.RECIPES
                  if all(place is None or not known.isdisjoint(gamedata.INGREDIENTS[place]) for place in places)}
    return known


@functools.cache
def parts_of(name):
    """How many come from one time, the items for it, and whether it needs a table. The smaller of two equal ones."""
    found = {}
    for size in (SMALL, LARGE):
        for each, places in recipes_for(name, size):
            parts = Counter(map(frozenset, places.values()))
            found.setdefault((each, frozenset(parts.items())), size == LARGE)
    return [(each, parts, needs_table) for (each, parts), needs_table in found.items()]


@method(HAVE)
def craft_it(plan, name, count):
    for each, parts, needs_table in parts_of(name):
        times = math.ceil(count / each)
        if any(names.isdisjoint(obtainable()) and sum(plan.free[name] for name in names) < number * times
               for names, number in parts):
            continue  # before the search for the other parts
        yield [*[have(TABLE, stays=True)] * needs_table,
               *(Have(names, number * times) for names, number in sorted(parts, key=lambda part: sorted(part[0]))),
               Step(CRAFT_AT_TABLE if needs_table else CRAFT, (name, count), ((name, each * times),),
                    TICKS_AT_TABLE if needs_table else TICKS_TO_CRAFT)]

"""What the bot does: one job at a time, and only the job that runs may move the bot, look around or use its hands.

A job runs a skill, an async function that gets the job first and then what it was asked for:

    @skill("wave", title=lambda world, name: f"wave at {name}")
    async def wave(job, name): ...

It runs inside the tick of the game and waits only through the job: tick(), wait() and until(). It is not a task of
asyncio, so nothing happens between the ticks, and a job that was replaced has really ended. A skill that cannot do what
it was asked for raises Failed, any other exception is an error of the bot.
"""

import asyncio
import enum
import functools
import inspect
import json
import time
import types
from collections import deque
from dataclasses import dataclass, field

from . import logbot
from .standing import Standing
from .thrown import Thrown

log = logbot.getlogger("JOBS")

ARRIVAL_TICKS = 20  # until the bot has also received the players and signs around it
MAX_DEATHS, DEATHS_TICKS = 3, 6000  # who dies so many times in five minutes does not try it again
HISTORY = 50
SEARCH_TIME = 0.03  # seconds in every tick, the rest is for the connection
TICK = object()


class Reason(enum.Enum):
    """Why something has not been done. What decides about the next step reads this and not the text."""

    NOT_FOUND = "not found"  # the player, sign, block... is not there or not known
    MISSING = "missing"  # the bot does not have an item that it needs
    NO_PATH = "no path"
    BLOCKED = "blocked"  # the way has changed
    STUCK = "stuck"  # the way looks free, but the bot does not get there
    MOVED = "moved"  # the bot is not where it was when it has decided
    REFUSED = "refused"  # the server has not done it, or has not answered
    DIED = "died"
    CANCELLED = "cancelled"  # by another command, or because the bot is somewhere else


class Failed(Exception):
    def __init__(self, reason, detail):
        super().__init__(detail)
        self.reason = reason
        self.detail = detail


@dataclass(frozen=True)
class Skill:
    name: str
    run: object
    title: object
    needs_commander: bool  # nothing to do when they are not around
    patience: int | None  # ticks to wait for them when it starts again, None for ever
    goes_on: bool = False  # after any number of deaths


LIVE_ALONE = "live alone"  # the skill without a commander, in which the bot may also change the ground
SKILLS = {}
NEEDS = []
STAYS = set()  # the needs for which the bot does not walk
ALARMS = []
QUIET = 600  # ticks
PATIENCE = 200  # ticks after a need that could not be met


def is_alone(world):
    command = world.bot.jobs.command
    return command is not None and command.skill.name == LIVE_ALONE


def skill(name, title, needs_commander=False, patience=None, goes_on=False):
    """Registers a skill. Title gets the world and the arguments, and says what the bot is doing."""
    def register(run):
        if name in SKILLS:
            raise ValueError(f"there already is a skill {name}")
        SKILLS[name] = Skill(name, run, title, needs_commander, patience, goes_on)
        return run
    return register


def need(check=None, *, stays=False):
    """Registers what the bot looks after itself for, whatever it is doing: before every way and while it has nothing to
    do. The function gets the world and returns what to do now, an async function that gets the job, or None. One that
    stays does not move the bot, so it is also done in the middle of another need, such as a night in a hut."""
    if check is None:
        return functools.partial(need, stays=stays)
    NEEDS.append(check)
    if stays:
        STAYS.add(check)
    return check


def alarm(check=None, *, urgency=0):
    """Registers what goes before everything else. The function is called in every tick, so it has to be quick. It gets
    the world and returns the name of a skill without arguments, or None. The job that runs waits until it ends, and
    then goes on from another place, as after a push. One with a greater urgency goes before the others, also when the
    skill of another one runs already."""
    if check is None:
        return functools.partial(alarm, urgency=urgency)
    ALARMS.append((urgency, check))
    ALARMS.sort(key=lambda entry: -entry[0])
    return check


@dataclass(eq=False)
class Order:
    skill: Skill
    args: dict
    title: str
    is_command: bool
    is_resuming: bool = False  # it was given before the bot has died, reconnected...
    has_started: bool = False
    waited: int = 0  # ticks for the commander
    deaths: list = field(default_factory=list)
    given: int = 0  # so many has the bot thrown to the commander, for when it starts again
    unconfirmed: int = 0  # of them, not yet by the server
    thrown: Thrown = field(default_factory=Thrown)  # what has become of them
    walked: set = field(default_factory=set)  # cells, for the way back


@dataclass(frozen=True)
class Outcome:
    title: str
    skill: str
    args: dict
    reason: Reason | None  # None when it was done
    detail: str
    ticks: int


@types.coroutine
def next_tick():
    yield TICK


class Job:
    def __init__(self, world, order):
        self.world = world
        self.order = order
        self.title = order.title
        self.interruptions = 0  # by what goes before everything else; the bot is somewhere else after each
        self.is_busy_with_itself = False
        self.ticks = 0
        self.place = None  # dimension and position in the last tick
        self.start_tick()
        self.running = order.skill.run(self, **order.args)

    @property
    def bot(self):
        return self.world.bot

    @property
    def body(self):
        return self.world.bot.bot_object

    def start_tick(self):
        self.place = self.world.dimension.name, self.body.position
        self.pause_at = time.perf_counter() + SEARCH_TIME

    def say(self, text, **kwargs):
        self.world.chat.send_chat_message(text, **kwargs)

    async def tick(self):
        """Until the next tick. The keys pressed before it have moved the bot."""
        await next_tick()

    async def look_after_itself(self):
        """What cannot be done now is tried again later. It does not end the job."""
        is_busy = self.is_busy_with_itself  # because of another need, and that can make the bot walk somewhere
        for check in NEEDS:
            if is_busy and check not in STAYS:
                continue
            if self.bot.unmet.get(check, 0) <= self.world.game_ticks and (act := check(self.world)) is not None:
                self.is_busy_with_itself = True
                try:
                    await act(self)
                except Failed as e:
                    log.msg(e.detail)
                    self.bot.unmet[check] = self.world.game_ticks + PATIENCE
                finally:
                    self.is_busy_with_itself = is_busy

    async def wait(self, ticks):
        for _ in range(ticks):
            await next_tick()

    async def pause(self):
        """Divides a long computation among ticks, when it is called often enough."""
        if time.perf_counter() > self.pause_at:
            await next_tick()

    async def until(self, condition, limit, reason, detail):
        """The first true value of the condition. Fails when there is none in so many ticks."""
        for _ in range(limit):
            if value := condition():
                return value
            await next_tick()
        if value := condition():
            return value
        raise Failed(reason, detail)


class Jobs:
    """Decides which job runs. A command goes before what the bot does on its own."""

    def __init__(self, world, attempts=None):
        """Attempts is a file for the result of every command, one JSON object on a line."""
        self.world = world
        self.attempts = attempts
        self.command = None  # the order that has not ended yet
        self.lives_by_default = False  # on its own, while there is no order
        self.is_told_to_wait = False  # until the next order
        self.job = None
        self.urgent = None  # the job that runs before it
        self.urgency = 0  # of its alarm
        self.quiet_until = 0  # it does not say each time that something goes before the order
        self.cancel_reason = None
        self.sleep_until = 0
        self.is_death_counted = False  # the server says again after every connection that the bot is dead
        self.history = deque(maxlen=HISTORY)
        self.standing = Standing()

    # ---- from outside, at any time; it takes effect in the next tick

    def order(self, name, /, **args):
        order = self.make_order(name, args, is_command=True)
        self.forget_command()
        self.command, self.is_told_to_wait = order, False

    def make_order(self, name, args, is_command):
        """An error here is of the one who asks, not of the skill."""
        skill = SKILLS[name]
        inspect.signature(skill.run).bind(None, **args)
        return Order(skill, args, skill.title(self.world, **args), is_command)

    def forget_command(self):
        """A job that runs is recorded when it ends. A command that has not started has no job."""
        if self.command is not None and not self.command.has_started:
            self.record(self.command, Reason.CANCELLED)
        self.command = None

    def stop(self):
        self.forget_command()
        self.is_told_to_wait = True
        self.cancel_reason = self.cancel_reason or Reason.CANCELLED

    def close(self, detail):
        """The program ends."""
        self.forget_command()
        self.cancel(self.cancel_reason or Reason.CANCELLED, detail)

    def restart(self):
        """The bot is somewhere else, so paths are not valid any more. Whatever it was told to do starts again."""
        if self.command is not None:
            self.command.is_resuming = True
        self.cancel_reason = self.cancel_reason or Reason.CANCELLED
        self.sleep_until = self.world.game_ticks + ARRIVAL_TICKS

    def on_death(self):
        """Also when the command waits for its next start: the bot can be killed where it comes back to life."""
        order = self.command
        if self.is_death_counted:
            return
        self.is_death_counted = True
        if order is None:
            return
        now = self.world.game_ticks
        order.deaths = [tick for tick in order.deaths if now - tick < DEATHS_TICKS] + [now]
        if len(order.deaths) >= MAX_DEATHS and not order.skill.goes_on:
            if self.job is None or self.job.order is not order:
                self.record(order, Reason.DIED)
            self.command = None
            self.cancel_reason = Reason.DIED
            self.world.chat.send_chat_message(f"I have died {MAX_DEATHS} times, no more {order.title}")

    def on_alive(self):
        self.is_death_counted = False

    # ---- in every tick

    def step(self):
        try:
            self.run_job()
        except asyncio.CancelledError as e:  # of a skill; it would end the clock of the game as if it was asked to end
            raise RuntimeError(f"a skill was cancelled from outside: {e!r}") from e

    def run_job(self):
        if self.cancel_reason is not None:
            self.cancel(self.cancel_reason)
            self.cancel_reason = None
        if self.sleep_until > self.world.game_ticks:
            return
        if self.run_urgent():
            return
        self.choose()
        self.job.start_tick()
        try:
            waits_for = self.job.running.send(None)
        except StopIteration:
            self.end()
        except Failed as e:
            self.end(e.reason, e.detail)
        else:
            if waits_for is not TICK:
                raise TypeError(f"{self.job.title} waits for {waits_for!r} and not for a tick")
            self.job.ticks += 1
            if self.job.order.is_command:
                self.standing.look(self.world, self.job)

    def find_alarm(self):
        """The skill for the greatest danger, when it is greater than the one because of which something runs now."""
        for urgency, check in ALARMS:
            if self.urgent is not None and urgency <= self.urgency:
                break
            if name := check(self.world):
                return name, urgency
        return None, None

    def run_urgent(self):
        """Returns whether it took this tick."""
        name, urgency = self.find_alarm()
        if name is None and self.urgent is None:
            return False
        if name is not None:
            if self.urgent is not None:
                self.urgent.running.close()
            self.urgent, self.urgency = Job(self.world, self.make_order(name, {}, is_command=False)), urgency
            log.msg(f"before everything else: {self.urgent.title}")
            if self.job is not None and self.job.order.is_command and self.world.game_ticks >= self.quiet_until:
                self.urgent.say(f"first I {self.urgent.title}")
                self.quiet_until = self.world.game_ticks + QUIET
        job = self.urgent
        job.start_tick()
        try:
            job.running.send(None)
        except (StopIteration, Failed) as e:
            self.urgent = None
            if self.job is not None:
                self.job.interruptions += 1
            self.record(job.order, getattr(e, "reason", None), str(e), job.ticks, job.place)
        else:
            job.ticks += 1
            self.standing.look(self.world, job)
        return True

    def choose(self):
        if (self.command is None and self.lives_by_default and not self.is_told_to_wait
                and self.world.bot.status.game_mode == "survival"):
            self.order(LIVE_ALONE)
        order = self.command
        if order is not None and (self.job is None or self.job.order is not order):
            if not (order.is_resuming and order.skill.needs_commander and not self.world.commander.in_game):
                self.start(order)
                return
            order.waited += 1
            if order.skill.patience is not None and order.waited > order.skill.patience:
                self.command = None
                self.record(order, Reason.NOT_FOUND, f"{order.title}: cannot see {self.world.commander.name}")
        if self.job is None or not self.job.order.is_command:
            name = "look at player" if self.world.commander.in_game else "nothing"
            if self.job is None or self.job.order.skill.name != name:
                self.start(self.make_order(name, {}, is_command=False))

    def start(self, order):
        self.cancel(Reason.CANCELLED)
        order.has_started, order.waited = True, 0
        self.job = Job(self.world, order)
        log.msg(f"start: {self.job.title}")
        self.job.say(f"new goal behavior is {self.job.title}")

    def cancel(self, reason, detail=""):
        if self.urgent is not None:
            self.urgent.running.close()
            self.urgent = None
        if self.job is not None:
            self.job.running.close()
            self.end(reason, detail)

    def end(self, reason=None, detail=""):
        job, self.job = self.job, None
        self.record(job.order, reason, detail, job.ticks, job.place)
        if job.order is self.command and reason not in (Reason.CANCELLED, Reason.DIED):
            self.command = None
            job.say(detail or f"{job.title} finished")

    def record(self, order, reason=None, detail="", ticks=0, place=None):
        """What the bot can learn from later: what it has tried, where, how long it took and how it ended."""
        outcome = Outcome(order.title, order.skill.name, order.args, reason, detail, ticks)
        self.history.append(outcome)
        log.msg(f"{'done' if reason is None else reason.value}: {order.title} after {ticks} ticks. {detail}")
        if self.attempts is None or not order.is_command:
            return
        dimension, position = place or (self.world.dimension.name, self.world.bot.bot_object.position)
        self.attempts.write(json.dumps({
            "time": round(time.time()), "skill": outcome.skill, "args": outcome.args,
            "result": "done" if outcome.reason is None else outcome.reason.value, "detail": outcome.detail,
            "ticks": outcome.ticks, "dimension": dimension,
            "position": [round(c, 1) for c in position.tuple],
        }, default=lambda value: value.tuple) + "\n")  # coordinates
        self.attempts.flush()

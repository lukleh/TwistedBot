"""Says in the log why the bot stands still: the way from its goal down to what it waits for."""

from . import logbot
from .utils import Vector

log = logbot.getlogger("STANDING")

STILL = 0.5  # blocks; it is at the same place
FIRST = 40  # ticks until it says so
AGAIN = 100  # when it is something else then
STILL_THERE = 400  # also when it is the same
LONGEST = 40  # letters of an argument
TICKS_PER_SECOND = 20


class Standing:
    def __init__(self):
        self.place = None  # dimension and position where it has begun to stand
        self.since = self.said_at = 0  # ticks
        self.said = None

    def look(self, world, job):
        """In every tick, with the job that runs."""
        now, place = world.game_ticks, world.bot.bot_object.position
        dimension = world.dimension.name
        if self.place is None or self.place[0] != dimension or self.place[1].distance(place) > STILL:
            if self.said is not None:
                log.msg(f"goes on after {seconds(now - self.since)} s")
            self.place, self.since, self.said = (dimension, place), now, None
            return
        if now - self.since < FIRST or self.said is not None and now - self.said_at < AGAIN:
            return
        functions, waits_for = doing(job.running)
        if self.said == functions and now - self.said_at < STILL_THERE:
            return
        self.said, self.said_at = functions, now
        log.msg(f"for {seconds(now - self.since)} s at {place.grid_shift()}: {job.title}: {waits_for}")


def seconds(ticks):
    return round(ticks / TICKS_PER_SECOND)


def doing(coroutine):
    """The functions that wait for each other, the innermost last, and the same as text with what they were called
    with."""
    names, texts = [], []
    while (frame := getattr(coroutine, "cr_frame", None)) is not None:
        code, values = coroutine.cr_code, frame.f_locals
        names.append(code.co_name)
        given = [text for name in code.co_varnames[:code.co_argcount + code.co_kwonlyargcount]
                 if (text := as_text(values.get(name)))]
        texts.append(f"{code.co_name.replace('_', ' ')}{f' ({', '.join(given)})' if given else ''}")
        coroutine = coroutine.cr_await
    return tuple(names), " > ".join(texts)


def as_text(value):
    """Of what is short and says something, such as a place, a name or a number. Not of a job."""
    if isinstance(value, bool) or not isinstance(value, (str, int, Vector)):
        return ""
    text = str(value)
    return text if len(text) <= LONGEST else text[:LONGEST] + "..."

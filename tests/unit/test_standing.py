"""The log says why the bot stands still."""

import pytest
from test_jobs import skill_named, step  # noqa: F401, a fixture

from twistedbot import standing
from twistedbot.jobs import Reason
from twistedbot.utils import Vector


@pytest.fixture
def lines(monkeypatch):
    lines = []
    monkeypatch.setattr(standing.log, "msg", lines.append)
    return lines


@pytest.fixture
def waiting(world, skill_named):  # noqa: F811
    async def look_for(job, name, coords, places=()):
        await job.wait(150)
        await job.until(lambda: False, 1000, Reason.REFUSED, "the server does not answer")

    @skill_named("fetch")
    async def fetch(job):
        await look_for(job, "oak_log", Vector(1, 2, 3), places=[4])
    world.bot.jobs.order("fetch")
    return world


def test_says_what_it_waits_for(waiting, lines):
    step(waiting, 40)
    assert not lines
    step(waiting, 1)
    assert len(lines) == 1
    assert "for 2 s" in lines[0] and "fetch > look for (oak_log, <1 2 3>) > wait (150)" in lines[0]


def test_says_it_again_when_it_is_something_else(waiting, lines):
    step(waiting, 200)
    assert len(lines) == 2 and "the server does not answer" in lines[1]
    step(waiting, 200)
    assert len(lines) == 2
    step(waiting, 300)
    assert len(lines) == 3


def test_says_when_it_goes_on(waiting, lines):
    body = waiting.bot.bot_object
    step(waiting, 100)
    body.set_xyz(body.position.x + 2, body.position.y, body.position.z)
    step(waiting, 1)
    assert lines[1:] == ["goes on after 5 s"]


def test_says_nothing_while_it_walks_or_has_no_order(waiting, lines):
    body = waiting.bot.bot_object
    for _ in range(100):
        body.set_xyz(body.position.x + 0.1, body.position.y, body.position.z)
        step(waiting, 1)
    waiting.bot.jobs.stop()
    step(waiting, 200)
    assert not lines

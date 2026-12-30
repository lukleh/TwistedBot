"""The clock runs with the game time: ticks + part + passed * rate, like the one of the official client."""

import pytest

from twistedbot.dayclock import DayClock


def test_unknown_until_the_server_says_it():
    clock = DayClock()
    clock.advance(1000)
    assert clock.ticks is None
    clock.set(5, 0.0, 1.0)  # what has passed before does not count
    assert clock.ticks == 5


def test_a_real_recording():
    """Two messages of the official server: the first with the clock, the second only with the game time."""
    clock = DayClock()
    clock.advance(531)
    clock.set(531, 0.0, 1.0)
    clock.advance(539)
    assert clock.ticks == 539


@pytest.mark.parametrize("rate,part,ticks", [(0.0, 0.0, 100), (0.0, 0.9, 100), (0.5, 0.0, 130), (0.5, 0.75, 130),
                                             (2.0, 0.5, 220), (0.25, 0.5, 115)])
def test_other_speeds(rate, part, ticks):
    """In many small steps the parts must not be lost."""
    clock = DayClock()
    clock.advance(1000)
    clock.set(100, part, rate)
    for game_time in range(1001, 1061):
        clock.advance(game_time)
    assert clock.ticks == ticks


def test_somebody_has_slept():
    clock = DayClock()
    clock.advance(10)
    clock.set(13000, 0.0, 1.0)
    clock.advance(30)
    clock.set(24000, 0.0, 1.0)
    clock.advance(50)
    assert clock.ticks == 24020

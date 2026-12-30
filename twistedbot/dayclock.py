"""The time of the day."""

import math


class DayClock:
    """The server sends the clock only when it changes, for example after somebody has slept.

    In between it runs with the game time, which comes every second.
    """

    def __init__(self):
        self.ticks = None  # since the first morning, a day has 24000; None until the server has said it
        self.part = 0.0  # of the next tick
        self.rate = 1.0  # 0 when it stands
        self.game_time = 0

    def advance(self, game_time):
        passed, self.game_time = game_time - self.game_time, game_time
        if self.ticks is not None:
            moved = self.part + passed * self.rate
            self.ticks += math.floor(moved)
            self.part = moved - math.floor(moved)

    def set(self, ticks, part, rate):
        self.ticks, self.part, self.rate = ticks, part, rate

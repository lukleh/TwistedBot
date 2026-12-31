"""What the bot remembers when it is started again: its places, the ways between them and its home. One file for each
server and bot."""

import json
import os
import re
from collections import Counter

from . import logbot
from .home import Home
from .places import Trails
from .utils import Vector

log = logbot.getlogger("MEMORY")

VERSION = 1
EVERY_TICKS = 1200


class Memory:
    def __init__(self, path):
        self.path = path
        self.written = None
        self.save_at = EVERY_TICKS

    @classmethod
    def of(cls, folder, host, port, name):
        """Different ones for names that differ only in what a file name cannot have."""
        safe = re.sub(r"[^A-Za-z0-9._-]", lambda char: f"%{ord(char[0]):x}", f"{host}_{port}_{name}")
        return cls(folder / f"{safe}.json")

    def load(self, places):
        """A file that cannot be read is kept for somebody to look at, and the bot starts without it."""
        try:
            text = self.path.read_text(encoding="utf-8")
        except FileNotFoundError:
            return
        except OSError as e:
            log.err(e, f"cannot read {self.path}")
            return
        except UnicodeDecodeError:
            text = ""
        try:
            data = json.loads(text)
            named, trails, home, mines = from_json(data)
            chest = None if data.get("chest") is None else Counter(data["chest"])
        except (ValueError, KeyError, TypeError, IndexError, AttributeError) as e:
            log.err(e, f"{self.path} is damaged")
            os.replace(self.path, self.path.with_suffix(".damaged"))
            return
        places.named, places.trails, places.home, places.mines = named, trails, home, mines
        places.chest = chest
        self.written = text
        log.msg(f"I remember {len(named)} places, {sum(len(t.links) for t in trails.values())} points of ways"
                f"{f' and my home at {home.entrance}' if home else ''}")

    def look(self, ticks, places):
        """In every tick."""
        if ticks >= self.save_at:
            self.save_at = ticks + EVERY_TICKS
            self.save(places)

    def save(self, places):
        text = json.dumps(to_json(places), separators=(",", ":"))
        if text == self.written or self.written is None and not (places.named or places.trails or places.home):
            return
        new = self.path.with_suffix(".new")
        try:
            self.path.parent.mkdir(parents=True, exist_ok=True)
            new.write_text(text, encoding="utf-8")
            os.replace(new, self.path)  # so that there is always a whole one
        except OSError as e:
            log.err(e, f"cannot write {self.path}")
            return
        self.written = text


def to_json(places):
    trails = {}
    for dimension, ways in places.trails.items():
        numbers = {point: number for number, point in enumerate(ways.links)}
        trails[dimension] = {
            "points": [point.tuple for point in numbers],
            "links": [[numbers[a], numbers[b]] for a, others in ways.links.items() for b in others
                      if numbers[a] < numbers[b]]}
    home = places.home
    return {"version": VERSION, "trails": trails,
            "named": {name: [dimension, coords.tuple] for name, (dimension, coords) in places.named.items()},
            "mines": {dimension: [mine.tuple for mine in mines] for dimension, mines in places.mines.items()},
            "chest": places.chest, "home": home and [home.dimension, home.entrance.tuple, home.inwards]}


def from_json(data):
    if data["version"] != VERSION:
        raise ValueError(f"version {data['version']}")
    trails = {}
    for dimension, ways in data["trails"].items():
        points = [cell_of(point) for point in ways["points"]]
        trails[dimension] = Trails.of(points, [(points[a], points[b]) for a, b in ways["links"]])
    named = {name: (dimension, cell_of(coords)) for name, (dimension, coords) in data["named"].items()}
    mines = {dimension: [cell_of(mine) for mine in ends] for dimension, ends in data.get("mines", {}).items()}
    home = data["home"]
    return named, trails, home and Home(home[0], cell_of(home[1]), tuple(home[2])), mines


def cell_of(numbers):
    x, y, z = numbers
    if not all(isinstance(number, int) for number in (x, y, z)):
        raise ValueError(f"not a cell: {numbers}")
    return Vector(x, y, z)

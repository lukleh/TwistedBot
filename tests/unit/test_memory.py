"""What the bot remembers when it is started again."""

import json
from collections import Counter

import pytest

from twistedbot import cli
from twistedbot.home import Home
from twistedbot.memory import EVERY_TICKS, Memory
from twistedbot.places import Places
from twistedbot.utils import Vector


def walked():
    places = Places()
    places.named["mine"] = "overworld", Vector(3, -12, 40)
    trails = places.trails.setdefault("overworld", type(places.trails_of(FakeWorld))())
    for x in range(0, 50, 2):
        trails.step(Vector(x, 64, x // 4))
    places.trails["the_nether"] = type(trails)()
    places.chest = Counter(dirt=70)
    places.mines["overworld"] = [Vector(5, 40, 5), Vector(9, 12, -3)]
    places.home = Home("overworld", Vector(1, 64, 2), (0, 1))
    return places


class FakeWorld:
    class dimension:
        name = "overworld"


@pytest.fixture
def memory(tmp_path):
    return Memory.of(tmp_path / "new", "127.0.0.1", 25570, "twistedbot")


def test_remembers_everything(memory):
    before = walked()
    memory.save(before)
    after = Places()
    Memory(memory.path).load(after)
    assert (after.named, after.home, after.mines, after.chest) == (
        before.named, before.home, before.mines, before.chest)
    a, b = before.trails["overworld"], after.trails["overworld"]
    assert len(b.links) > 4 and a.links == b.links and a.squares == b.squares
    assert b.route(Vector(1, 64, 1), Vector(46, 64, 11)) == a.route(Vector(1, 64, 1), Vector(46, 64, 11)) is not None
    assert after.trails["the_nether"].links == {}


def test_writes_only_when_there_is_something_new(memory):
    memory.look(EVERY_TICKS, Places())
    assert not memory.path.exists()
    places = walked()
    memory.look(EVERY_TICKS + 1, places)
    assert not memory.path.exists()
    memory.look(2 * EVERY_TICKS, places)
    written = memory.path.stat().st_mtime_ns
    memory.look(3 * EVERY_TICKS, places)
    assert memory.path.stat().st_mtime_ns == written
    places.home = None
    memory.look(4 * EVERY_TICKS, places)
    assert json.loads(memory.path.read_text())["home"] is None
    assert [path.name for path in memory.path.parent.iterdir()] == [memory.path.name]


@pytest.mark.parametrize("content", [b"", b"{", b"\xff\xfe", b"[]", b"3", b'{"version": 2}', b'{"version": 1}'] + [
    json.dumps({"version": 1, "named": {}, "home": None, "trails": {}} | part).encode() for part in (
        {"named": {"a": ["overworld", [1, 2]]}}, {"named": {"a": ["overworld", [1, 2, "x"]]}}, {"home": [1]},
        {"trails": {"o": {"points": [[0, 0, 0]], "links": [[0, 5]]}}})])
def test_a_damaged_file_is_kept_and_does_not_stop_it(memory, content):
    memory.path.parent.mkdir()
    memory.path.write_bytes(content)
    places = Places()
    memory.load(places)
    assert (places.named, places.trails, places.home) == ({}, {}, None)
    assert memory.path.with_suffix(".damaged").read_bytes() == content
    memory.save(walked())
    assert json.loads(memory.path.read_text())["version"] == 1


def test_a_file_from_before_there_were_mines(memory):
    memory.save(walked())
    data = json.loads(memory.path.read_text())
    del data["mines"], data["chest"]
    memory.path.write_text(json.dumps(data))
    places = Places()
    memory.load(places)
    assert places.home and places.mines == {} and places.chest is None


def test_one_file_for_each_server_and_bot(tmp_path):
    names = [("localhost", 1, "bot"), ("localhost", 2, "bot"), ("localhost", 1, "bot2"), ("::1", 1, "bot"),
             ("../../etc", 1, "bot"), ("%3a%3a1", 1, "bot")]
    paths = {Memory.of(tmp_path, *name).path for name in names}
    assert len(paths) == len(names) and all(path.parent == tmp_path for path in paths)


def test_a_folder_that_it_cannot_write_to(tmp_path):
    (tmp_path / "file").write_text("")
    Memory.of(tmp_path / "file", "h", 1, "b").save(walked())


def test_options():
    assert cli.parse_args([]).memory.name == "memory" and not cli.parse_args([]).forgets
    assert cli.parse_args(["--forgets"]).forgets

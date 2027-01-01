"""The numbers out of a log. The lines are from real ones."""

import sys
from pathlib import Path

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "tools" / "evaluate"))
import logs  # noqa: E402

LOG = """\
23:59:00.000000 [-] Start logging
23:59:10.000000 [LIVING] next: craft at my table wooden_sword 1, the first of 4 steps
23:59:30.000000 [LIVING] next: get more meat 3, the first of 1 steps
23:59:31.000000 [STANDING] for 2 s at <1 2 3>: live on my own: live > pause
23:59:41.000000 [STANDING] goes on after 12 s
23:59:42.000000 [LIVING] get more meat 3: I have 0 and see no more animals with meat
23:59:43.000000 [LIVING] next: get more meat 2, the first of 1 steps
23:59:50.000000 [LIVING] get more meat 2: I have 0 and see no more animals with meat
23:59:55.000000 [ASTAR] no path from <1 2 3> to one of 31 cells, 39.64 sec, 8000 nodes
23:59:56.000000 [ASTAR] path 3 steps long from <1 2 3> to <1 2 5>, 0.02 sec, 9 nodes
00:00:30.000000 [HOME] my home is at <5 64 5>
00:00:40.000000 [UPDATES] hit by zombie at <1.0 2.0 3.0>, I am at <1.0 2.0 3.0>, my health was 3.0
00:00:41.000000 [BOT_ENTITY] I am dead
00:00:42.000000 [MAIN] Exception in callback
\tTraceback (most recent call last):
\t  File "living.py", line 125, in at_table
00:00:50.000000 [SLEEPING] sleep in the bed at <1 2 3>
00:00:55.000000 [STANDING] goes on after 300 s
00:01:00.000000 [LIVING] next: craft at my table stone_axe 1, the first of 1 steps
"""


@pytest.fixture
def run(tmp_path):
    path = tmp_path / "bot.log"
    path.write_text(LOG)
    return logs.read(path)


def test_numbers_of_a_run(run):
    """Also over midnight. In the night the bot stands because it should."""
    scores = run.scores()
    assert scores["min"] == 2 and scores["deaths"] == scores["hits"] == scores["slow"] == scores["errors"] == 1
    assert scores["longest"] == 12 and scores["stood%"] == 10
    assert scores["failed%"] == 50 and scores["same"] == 2
    assert scores["house"] == 1.5 and scores["stone"] == 2 and scores["iron"] is None


def test_all_runs_for_an_hour(run, tmp_path):
    empty = tmp_path / "empty.log"
    empty.write_text("")
    found = logs.all_of([run, logs.read(empty)])
    assert found["deaths"] == 30 and found["longest"] == 12 and found["house"] is None
    assert "get more meat" in logs.reasons([run])
    assert logs.table([run], [run]).count("\n") == 3


def test_counts_that_it_still_stands(tmp_path):
    """The longest one of all was not in the table, because the bot had not gone on yet."""
    path = tmp_path / "bot.log"
    path.write_text(LOG + "00:03:00.000000 [STANDING] for 90 s at <1 2 3>: live on my own: live > find path\n")
    assert logs.read(path).scores()["longest"] == 90


def test_where_the_time_goes(tmp_path):
    """The bot looks for meat in the steps for it, and explores for wool. Older logs show that only by the plan."""
    path = tmp_path / "bot.log"
    path.write_text("""\
10:00:00.000000 [PLANNING] plan: get more meat 3, explore, craft at my table white_bed 1; 9 ticks; 1 ways in 0.1 ms
10:00:00.000000 [LIVING] next: get more meat 3, the first of 3 steps
10:00:10.000000 [LIVING] get more meat 3: I have 0 and no animals with meat around
10:00:40.000000 [PLANNING] plan: explore, craft at my table white_bed 1; 9 ticks; 1 ways in 0.1 ms
10:00:40.000000 [LIVING] next: explore, the first of 2 steps
10:01:00.000000 [LIVING] next: explore, the first of 9 steps
10:01:00.000000 [LIVING] I look for get more meat, get more white_wool
10:01:20.000000 [LIVING] next: craft at my table wooden_pickaxe 1, the first of 9 steps
10:01:30.000000 [SHELTER] closed in at <1 2 3>
10:11:30.000000 [STANDING] goes on after 600 s
10:11:40.000000 [LIVING] next: explore, the first of 1 steps
""")
    scores = logs.read(path).scores()
    assert [round(scores[name]) for name in ("meat%", "wool%", "look%")] == [60, 20, 70]
    assert round(scores["pick"], 1) == 1.3

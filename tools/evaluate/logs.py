"""What happened in runs of the bot, out of its logs: one line for each, and a sum to compare with other runs.

    uv run tools/evaluate/logs.py bot_log.*.txt
    uv run tools/evaluate/logs.py now/*.log --compare before/*.log
    uv run tools/evaluate/logs.py bot_log.*.txt --why

    min         how long the log is, in minutes
    deaths      how often it died
    hits        how often something has hit it
    stood%      part of the time in which it stood for two seconds and more, without the nights;
                the Go bot leaves out the time in which its hands get on with something
    longest     the longest time that it stood, in seconds
    slow        searches for a way that took more than five seconds
    failed%     part of the steps of its plans that did not work
    same        how often in a row the same step has failed at most; many mean that it goes in circles
    meat%       part of the time, without the nights, in which it went for meat
    wool%       the same for the wool of its bed
    look%       the same for all the ways that it went because it did not see what it wanted
    house       after how many minutes it had a house
    pick, wood, stone, iron    after how many minutes it began to make the first pickaxe, and the first tool of that
    errors      errors in the code

With --why it also lists what it did when it stood the longest, and the steps that failed most often.

Several logs of the same bot in one place, each after a new start, are several lines. Only the bot has written the logs,
so they show what it knows. What the server has counted is in tools/scenarios.
"""

import argparse
import re
import statistics
from collections import Counter
from dataclasses import dataclass, field
from pathlib import Path

LINE = re.compile(r"(\d\d):(\d\d):(\d\d\.\d+) \[([^\]]*)\] (.*)")
DAY = 24 * 60 * 60
SLOW = 5  # seconds
NIGHT = "sleep in the bed", "closed in at"  # after these it stands because it should
SCORES = ["min", "deaths", "hits", "stood%", "longest", "slow", "failed%", "same", "meat%", "wool%", "look%",
          "house", "pick", "wood", "stone", "iron", "errors"]
TOOLS = {"wooden": "wood", "stone": "stone", "iron": "iron"}
# Why it goes elsewhere.
PLACE = re.compile("no animals with|cannot get to|see no more|there is no room|lie where I cannot")


@dataclass
class Run:
    name: str
    seconds: float = 0
    counts: Counter = field(default_factory=Counter)
    first: dict = field(default_factory=dict)  # minutes until it had something
    stood: list = field(default_factory=list)  # (seconds, what it did)
    failed: Counter = field(default_factory=Counter)
    same: int = 0
    night: float = 0  # seconds that it stood then
    spent: Counter = field(default_factory=Counter)  # seconds, by what for

    def scores(self):
        steps = self.counts["steps"]
        total = sum(seconds for seconds, _ in self.stood)
        awake = max(1, self.seconds - self.night)
        return {"min": self.seconds / 60, "deaths": self.counts["deaths"], "hits": self.counts["hits"],
                "stood%": 100 * total / self.seconds if self.seconds else 0,
                "longest": max((seconds for seconds, _ in self.stood), default=0), "slow": self.counts["slow"],
                "failed%": 100 * sum(self.failed.values()) / steps if steps else 0, "same": self.same,
                **{f"{what}%": 100 * self.spent[what] / awake for what in ("meat", "wool", "look")},
                **{name: self.first.get(name) for name in ("house", "pick", "wood", "stone", "iron")},
                "errors": self.counts["errors"]}


@dataclass
class Step:
    """One that the bot does, to know where the time goes."""

    name: str
    goal: str  # what it explores for
    begin: float
    looks_from: float | None = None  # when it did not find here what it wants
    night: float = 0  # seconds that it stood in a night meanwhile
    before: float = 0  # how much of that was before it began to look

    def count(self, run, now):
        seconds = max(0, now - self.begin - self.night)
        name = self.goal if self.name == "explore" else self.name
        run.spent["meat" if "more meat" in name else "wool" if "_wool" in name else "rest"] += seconds
        if self.name == "explore":
            run.spent["look"] += seconds
        elif self.looks_from is not None:
            run.spent["look"] += max(0, min(seconds, now - self.looks_from - self.night + self.before))


def goal_of(plan):
    """Older logs do not say what the bot explores for. It is the wool when the plan makes a bed of what it finds."""
    return "white_wool" if re.match(r"explore, .*_bed", plan) else ""


def read(path):
    run, begin, before = Run(path.name), None, 0
    is_night, doing, stands_for, step, in_row = False, None, 0, None, (None, 0)
    plan, doing_now = "", None
    for line in path.read_text(errors="replace").splitlines():
        if line.lstrip().startswith(("Traceback", "goroutine ")):  # of Python and of Go, in the log they are indented
            run.counts["errors"] += 1
        if (found := LINE.match(line)) is None:
            continue
        hours, minutes, seconds, source, text = found.groups()
        now = int(hours) * 3600 + int(minutes) * 60 + float(seconds)
        begin = now if begin is None else begin
        now = (now - begin) % DAY
        run.seconds = before = max(before, now)
        if source == "PLANNING" and text.startswith("plan: "):
            plan = text.removeprefix("plan: ")
        if text.startswith(NIGHT):
            is_night = True
        elif source == "LIVING" and text.startswith("next: "):
            is_night, step = False, re.match(r"next: (.*?)(?: \d+)?, the first of", text)
            step = step and step[1]
            if doing_now:
                doing_now.count(run, now)
            doing_now = Step(step or "", goal_of(plan), now)
            run.counts["steps"] += 1
            if re.search(r"\b[a-z]+_pickaxe", text):
                run.first.setdefault("pick", now / 60)
            for kind, name in TOOLS.items():
                if re.search(rf"\b{kind}_(sword|axe|pickaxe)", text):
                    run.first.setdefault(name, now / 60)
        elif source == "LIVING" and doing_now and text.startswith("I look for "):
            doing_now.goal = text
        elif source == "LIVING" and step and re.match(re.escape(step) + r"(?: \d+)?: ", text):
            run.failed[step] += 1
            if PLACE.search(text):
                doing_now.looks_from, doing_now.before = now, doing_now.night
            in_row = step, in_row[1] + 1 if in_row[0] == step else 1
            run.same = max(run.same, in_row[1])
        elif source == "STANDING" and (stands := re.match(r"for (\d+) s at <[^>]*>: (.*)", text)):
            stands_for, doing = int(stands[1]), stands[2]
        elif source == "STANDING" and (goes_on := re.match(r"goes on after (\d+) s", text)):
            stands_for = 0
            if is_night:
                run.night += int(goes_on[1])
                if doing_now:
                    doing_now.night += int(goes_on[1])
            else:
                run.stood.append((int(goes_on[1]), doing))
        elif source == "ASTAR" and (took := re.search(r"([\d.]+) sec", text)) and float(took[1]) > SLOW:
            run.counts["slow"] += 1
        elif source == "HOME" and text.startswith("my home is at") or source == "MEMORY" and "my home at" in text:
            run.first.setdefault("house", now / 60)
        elif text == "I am dead":
            run.counts["deaths"] += 1
        elif text.startswith("hit by"):
            run.counts["hits"] += 1
    if stands_for and not is_night:  # it still does at the end of the log
        run.stood.append((stands_for, doing))
    elif stands_for:
        run.night += stands_for
    if doing_now and not is_night:
        doing_now.count(run, run.seconds)
    return run


def text_of(value):
    return "-" if value is None else f"{value:.0f}" if isinstance(value, int) or value >= 10 else f"{value:.1f}"


def all_of(runs):
    """Counts for an hour, the rest in the middle of all runs. What less than half of them had is not there."""
    hours = sum(run.seconds for run in runs) / 3600 or 1
    scores = [run.scores() for run in runs]
    found = {}
    for score in SCORES:
        values = [each[score] for each in scores]
        if score == "min":
            found[score] = 60 * hours
        elif score in ("deaths", "hits", "slow", "errors"):
            found[score] = sum(values) / hours
        elif score in ("longest", "same"):
            found[score] = max(values)
        else:
            middle = statistics.median_high([float("inf") if value is None else value for value in values])
            found[score] = None if middle == float("inf") else middle
    return found


def table(runs, before=()):
    rows = [["run", *SCORES]] + [[run.name, *(text_of(run.scores()[score]) for score in SCORES)] for run in runs]
    for name, some in ("before, per hour", before), ("all, per hour", runs):
        if some:
            found = all_of(some)
            rows.append([name, *(text_of(found[score]) for score in SCORES)])
    widths = [max(map(len, column)) for column in zip(*rows, strict=True)]
    return "\n".join("  ".join(cell.ljust(width) for cell, width in zip(row, widths, strict=True)).rstrip()
                     for row in rows)


def reasons(runs):
    stood = sorted(((seconds, run.name, doing) for run in runs for seconds, doing in run.stood), reverse=True,
                   key=lambda each: each[0])
    failed = sum((run.failed for run in runs), Counter())
    return "\n".join([
        "", "stood the longest:", *(f"  {seconds} s in {name}: {doing}" for seconds, name, doing in stood[:8]),
        "", "did not work:", *(f"  {count} x {step}" for step, count in failed.most_common(8))])


def main():
    parser = argparse.ArgumentParser(description=__doc__.partition("\n")[0])
    parser.add_argument("logs", type=Path, nargs="+")
    parser.add_argument("--compare", type=Path, nargs="+", default=[], help="logs of earlier runs")
    parser.add_argument("--why", action="store_true", help="also what it did when it stood, and what did not work")
    args = parser.parse_args()
    runs = [read(path) for path in args.logs]
    print(table(runs, [read(path) for path in args.compare]))
    if args.why:
        print(reasons(runs))


if __name__ == "__main__":
    main()

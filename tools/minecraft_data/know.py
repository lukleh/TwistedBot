"""Write twistedbot/data/know.json.gz: all ways to get the things of the game, for internal/know.

    uv run tools/minecraft_data/know.py WORK

WORK is a directory that `update.py --work` has filled. update.py does this too. The ways come from the data of the
official server. What the data do not say stands in the tables that Know.java prints. Guesses are in knowledge/costs.py.
"""

import argparse
import gzip
import json
from pathlib import Path

from knowledge import (
    enchanting,
    facts,
    ground,
    guard,
    items,
    loot,
    nothing,
    places,
    placing,
    potions,
    rules,
    trades,
    world,
)
from knowledge.book import Book
from knowledge.game import Game

OUTPUT = Path(__file__).resolve().parent.parent.parent / "twistedbot" / "data" / "know.json.gz"


def make(work):
    game = Game(work)
    guard.guard(game, rules.read_in(game))
    book = Book(game.version)
    items.add(book, game)
    loot.add(book, game)
    placing.add(book, game)
    potions.add(book, game)
    enchanting.add(book, game)
    trades.add(book, game)
    made = world.World(game)
    where = places.Places(game, made)
    rules.add(book, game, where)
    places.add(book, where)
    ground.add(book, game, where, made)
    facts.special_ones(book)
    facts.add(book, game)
    nothing.add(book, game)
    return book


def write(work):
    data = make(work).pack()
    OUTPUT.write_bytes(gzip.compress(json.dumps(data, separators=(",", ":")).encode(), compresslevel=9, mtime=0))
    print(f"{OUTPUT}: {len(data['things'])} things, {len(data['ways'])} ways, {OUTPUT.stat().st_size} bytes")


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("work", type=Path)
    parser.add_argument("--read", action="store_true", help="somebody has read all methods that have changed")
    args = parser.parse_args()
    if args.read:
        game = Game(args.work)
        guard.accept(game, rules.read_in(game))
    write(args.work)


if __name__ == "__main__":
    main()

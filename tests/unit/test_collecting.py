"""Digging, trees, picking up and handing over, with a server that does what the official one does with the clicks."""

import gzip
import itertools
import json
import math
import struct
from collections import Counter
from pathlib import Path
from types import SimpleNamespace

import pytest
from builder import fill, find_state, make_grid
from fakes import LEAVES, LOGS, said, stack, tags, tree

from twistedbot import blocks, collecting, config, digging, gamedata, jobs, moving, packets, utils, wire
from twistedbot.attached import holds_something
from twistedbot.axisbox import AABB
from twistedbot.collecting import Blocks, Wanted, cells_to_pick_up_from, find_trees
from twistedbot.digging import best_tool, cells_to_dig_from, progress_per_tick
from twistedbot.entities import Entity
from twistedbot.grid import Block
from twistedbot.inventory import NO_STATE
from twistedbot.jobs import Failed, Reason
from twistedbot.moving import Area, travel
from twistedbot.pathfinding import AStar
from twistedbot.physics import Physics
from twistedbot.utils import Vector


class DiggingServer:
    """Breaks blocks, drops logs, lets the bot pick them up. By ServerPlayerGameMode of the official server."""

    def __init__(self, world):
        self.world = world
        self.protocol = world.protocol
        self.protocol.tags = tags()
        self.started = None
        self.tick_number = 0
        self.allows = True
        self.broken, self.aborted, self.wrong = [], [], []
        self.eid = 1000
        self.seen = 0
        self.accepts = math.inf  # throws
        self.changed = {}  # slots that the bot does not know about yet

    def tick(self):
        self.tick_number += 1
        self.send_slots()
        packets_, self.seen = self.protocol.sent[self.seen:], len(self.protocol.sent)
        for name, body in packets_:
            if name == "player_action":
                self.action(wire.Reader(body))
            elif name == "container_click":
                self.click(wire.Reader(body))
        self.pick_up()

    def action(self, r):
        kind, coords = r.varint(), r.position()
        state = self.world.grid.get_state(*coords)
        if kind == packets.DIG_START:
            assert self.started is None
            body = self.world.bot.bot_object
            look = utils.yaw_pitch_to_vector(body.yaw, body.pitch)
            hit = self.world.grid.raycast_to_block(body.position_eyelevel, look, max_distance=digging.REACH + 0.001)
            assert hit is not None and hit.coords.tuple == coords, (hit, coords, body.position, body.velocities)
            if progress_per_tick(self.world, state, self.world.inventory.held_item) >= 1:
                self.break_block(coords, state)
            else:
                self.started = coords, self.tick_number
        elif kind == packets.DIG_ABORT:
            self.aborted.append(coords)
            self.started = None
        elif kind == packets.DIG_STOP:
            assert self.started[0] == coords
            progress = progress_per_tick(self.world, state, self.world.inventory.held_item)
            ticks = self.tick_number - self.started[1] + 1
            self.started = None
            if ticks * progress < 0.7:
                self.wrong.append(coords)
            elif self.allows:
                self.break_block(coords, state)

    def break_block(self, coords, state):
        self.broken.append((state.name, coords))
        self.world.updates.packet("block_update", {"changes": [(*coords, 0)]})
        if state.name in LOGS:
            self.drop(state.name, Vector(coords[0] + 0.5, 1.0, coords[2] + 0.5))

    def drop(self, name, position):
        self.eid += 1
        item = Entity(self.eid, gamedata.ENTITIES.index("item"), position)
        item.data["item"] = stack(name)
        item.lands = self.tick_number + 10
        self.world.entities.add(item)

    def pick_up(self):
        body = self.world.bot.bot_object
        for entity in self.world.entities.near(body.position, 3):
            near = max(abs(entity.position.x - body.x), abs(entity.position.z - body.z)) < 1.425
            is_ready = self.tick_number > entity.lands if "item" in entity.data else False
            if is_ready and near and self.allows and self.has_room(entity):
                item = entity.data["item"]
                self.world.updates.packet("take_item_entity", {
                    "eid": entity.eid, "taker": self.world.bot.eid, "count": item.count})
                self.world.entities.remove([entity.eid])
                self.give(item)

    def throw(self, name):
        """The commander picks it up at once, wherever they are."""
        self.eid += 1
        hand = self.world.bot.bot_object.position_eyelevel.offset(dy=-0.3)
        self.world.entities.add(Entity(self.eid, gamedata.ENTITIES.index("item"), hand))
        self.world.updates.packet("take_item_entity", {
            "eid": self.eid, "taker": self.world.commander.entity.eid, "count": 1})
        self.world.updates.packet("remove_entities", {"eids": [self.eid]})

    def has_room(self, entity):
        name = entity.data["item"].name
        return any(item is None or item.name == name and item.count < 64
                   for item in self.slots()[9:45])

    def slots(self):
        return [self.changed.get(i, item) for i, item in enumerate(self.world.inventory.slots)]

    def give(self, item):
        slots = self.slots()
        same = [i for i in range(9, 45) if slots[i] and slots[i].name == item.name and slots[i].count < 64]
        slot = same[0] if same else slots.index(None, 9)
        count = slots[slot].count if same else 0
        self.changed[slot] = stack(item.name, count + item.count)  # it is sent in the next tick

    def send_slots(self):
        for slot, item in self.changed.items():
            self.world.inventory.set_slot(0, slot, item)
        self.changed.clear()

    def click(self, r):
        _, state = r.varint(), r.varint()
        slot, button, mode = r.i16(), r.i8(), r.varint()
        assert state == NO_STATE
        inventory = self.world.inventory
        self.send_slots()
        item = inventory.slots[slot] if slot >= 0 else None
        if mode == 4 and item is not None and self.accepts > 0:
            self.accepts -= 1
            left = 0 if button == 1 else item.count - 1
            inventory.set_slot(0, slot, stack(item.name, left) if left else None)
            self.throw(item.name)
        elif mode == 2:
            hotbar = 36 + button
            inventory.slots[slot], inventory.slots[hotbar] = inventory.slots[hotbar], inventory.slots[slot]
        inventory.set_slots(0, list(inventory.slots), inventory.cursor_item)


@pytest.fixture
def server(world):
    world.dimension.grid = world.sign_waypoints.grid = make_grid(radius=2)
    world.bot.bot_object.set_xyz(0.5, 1, 0.5)
    world.bot.bot_object.on_ground = True
    world.commander.entity.position = Vector(-3.5, 1, 0.5)
    return DiggingServer(world)


def play(world, server, ticks, until=lambda: False):
    """The same order as in BotEntity.tick."""
    body = world.bot.bot_object
    for _ in range(ticks):
        world.bot.is_holding_position = True
        world.bot.jobs.step()
        if world.bot.is_holding_position:
            world.bot.hold_position(body)
        Physics(world.grid).tick(body)
        body.direction, body.is_jumping, body.is_sneaking = utils.Vector2D(0, 0), False, False
        server.tick()
        world.game_ticks += 1
        if world.bot.jobs.command is None or until():
            return


def count(world, name):
    grid = world.grid
    return sum(grid.get_state(x, y, z).name == name for x in range(-32, 32) for y in range(12) for z in range(-32, 32))


# ---- how long it takes. The numbers are from the wiki page Breaking, in seconds for the right tool and the others.

@pytest.mark.parametrize("block,item,seconds", [
    ("oak_log", None, 3), ("oak_log", "wooden_axe", 1.5), ("oak_log", "iron_axe", 0.5), ("oak_log", "iron_pickaxe", 3),
    ("stone", None, 7.5), ("stone", "wooden_pickaxe", 1.15), ("stone", "iron_pickaxe", 0.4),
    ("iron_ore", "wooden_pickaxe", 7.5), ("iron_ore", "iron_pickaxe", 0.75), ("obsidian", None, 250),
    ("oak_leaves", None, 0.3),
])
def test_time(world, server, block, item, seconds):
    state = blocks.state(find_state(block))
    progress = progress_per_tick(world, state, item and stack(item))
    assert math.ceil(1 / progress - 1e-9) == round(seconds * 20)


def test_what_changes_the_time(world, server):
    log, axe, body = blocks.state(find_state("oak_log")), stack("iron_axe"), world.bot.bot_object
    usual = progress_per_tick(world, log, axe)
    assert usual == pytest.approx(6 / 2 / 30)
    body.attributes["mining_efficiency"] = 26
    assert progress_per_tick(world, log, axe) == pytest.approx(32 / 2 / 30)
    assert progress_per_tick(world, log, None) == pytest.approx(1 / 2 / 30)  # not with a hand
    body.attributes["mining_efficiency"] = 0
    world.bot.status.effects = {"haste": 1}
    assert progress_per_tick(world, log, axe) == pytest.approx(usual * 1.4)
    world.bot.status.effects = {"mining_fatigue": 0}
    assert progress_per_tick(world, log, axe) == pytest.approx(usual * 0.3)
    world.bot.status.effects = {}
    body.attributes["block_break_speed"] = 2
    assert progress_per_tick(world, log, axe) == pytest.approx(usual * 2)
    body.attributes["block_break_speed"] = 1
    body.on_ground = False
    assert progress_per_tick(world, log, axe) == pytest.approx(usual / 5)
    body.on_ground = True
    fill(world.grid, (0, 2, 0), (0, 2, 0), "water")
    assert progress_per_tick(world, log, axe) == pytest.approx(usual / 5)


def test_what_cannot_be_broken(world, server):
    assert progress_per_tick(world, blocks.state(find_state("bedrock")), stack("iron_pickaxe")) == 0
    assert progress_per_tick(world, blocks.state(find_state("short_grass")), None) >= 1


def test_best_tool(world, server):
    log = blocks.state(find_state("oak_log"))
    assert best_tool(world, log) is None
    for slot, name in ((9, "bread"), (12, "wooden_axe"), (20, "iron_axe"), (40, "iron_pickaxe")):
        world.inventory.set_slot(0, slot, stack(name))
    assert best_tool(world, log) == "iron_axe"
    assert best_tool(world, blocks.state(find_state("stone"))) == "iron_pickaxe"
    assert best_tool(world, blocks.state(find_state("short_grass"))) is None


# ---- where from

def cells_from(grid, y=1):
    return [c for c in cells_to_dig_from(grid, Vector(5, y, 0), lambda hit: False) if c is not None]


def test_cells_to_dig_from(server):
    def heights(y):
        grid = make_grid([((5, y, 0), (5, y, 0), "oak_log")])
        cells = cells_from(grid, y)
        assert all(cell.y == 1 for cell in cells)
        return len(cells)
    assert heights(1) > 40
    assert heights(6) > 0  # its lower side is 3.4 above the eyes
    assert heights(8) == 0


def test_does_not_dig_through_walls(server):
    grid = make_grid([((5, 1, 0), (5, 1, 0), "oak_log"), ((4, 1, -9), (4, 4, 9), "stone")])
    cells = cells_from(grid)
    assert cells and all(cell.x > 4 for cell in cells)


def test_aims_at_the_part_that_can_be_seen(server):
    """The middle is hidden, the upper half is not."""
    grid = make_grid([((5, 1, 0), (5, 1, 0), "oak_log"), ((4, 1, 0), (4, 1, 0), "oak_slab", {"type": "bottom"})])
    eyes = Vector(2.5, 1.2, 0.5)
    hit, point = digging.aim_at(grid, eyes, Vector(5, 1, 0), lambda hit: False)
    assert hit.coords == Vector(5, 1, 0) and point.y > 1.9
    fill(grid, (4, 1, -9), (4, 3, 9), "oak_leaves")
    assert digging.aim_at(grid, eyes, Vector(5, 1, 0), lambda hit: False) is None
    assert digging.aim_at(grid, eyes, Vector(5, 1, 0), lambda hit: "leaves" in hit.state.name)[0].coords.x == 4


def test_does_not_stand_on_what_it_digs(server):
    grid = make_grid([((5, 1, 0), (5, 1, 0), "oak_log")])
    assert not [c for c in cells_from(grid) if (c.x, c.z) == (5, 0)]


# ---- trees

def finds(world):
    jobs = world.bot.jobs
    jobs.order("bring", what="logs", count=1)
    jobs.choose()
    search = find_trees(jobs.job, Wanted(world, "logs"))
    jobs.job.running.close()
    while True:
        try:
            search.send(None)
        except StopIteration as e:
            return sorted(len(tree) for tree in e.value)


def test_finds_only_trees_that_have_grown(world, server):
    grid = world.grid
    tree(grid, 5, 5)
    tree(grid, -9, 7, height=7, kind="birch")
    fill(grid, (-20, 1, -20), (-15, 3, -20), "oak_log", axis="y")  # a wall
    fill(grid, (10, 1, -10), (10, 4, -10), "oak_log", axis="y")  # with leaves that somebody has placed
    fill(grid, (10, 5, -10), (10, 5, -10), "oak_leaves", distance="1", persistent="true")
    assert finds(world) == [5, 7]


# ---- the whole way

def test_brings_logs(world, server):
    tree(world.grid, 5, 5)
    tree(world.grid, -9, 7)
    tree(world.grid, 9, -7, kind="birch")
    world.chat.process_command_line("bring 7 logs")
    play(world, server, 4000)
    assert "bring 7 logs finished" in said(world)
    assert not server.wrong and not server.aborted
    assert Wanted(world, "logs").held() == 0 or sum(n in LOGS for n, _ in server.broken) > 7
    assert sum(name in LOGS for name, _ in server.broken) == 7


def test_one_kind_and_a_part_of_a_stack(world, server):
    tree(world.grid, 5, 5)
    tree(world.grid, -9, 7, kind="birch")
    world.inventory.set_slot(0, 20, stack("birch_log", 6))
    world.inventory.set_slot(0, 21, stack("oak_log", 9))
    world.chat.process_command_line("bring 4 birch logs")
    play(world, server, 2000)
    assert server.broken == [] and Wanted(world, "birch_log").held() == 2 and Wanted(world, "oak_log").held() == 9
    world.chat.process_command_line("bring 4 birch logs")
    play(world, server, 2000)
    assert {name for name, _ in server.broken} <= {"birch_log", "birch_leaves"}
    assert Wanted(world, "birch_log").held() == 0 and Wanted(world, "oak_log").held() == 9


def test_not_enough_trees(world, server):
    tree(world.grid, 5, 5)
    fill(world.grid, (-9, 1, -9), (-9, 4, -9), "oak_log", axis="y")
    world.chat.process_command_line("bring 30 logs")
    play(world, server, 4000)
    assert world.bot.jobs.history[-1].reason is Reason.NOT_FOUND
    assert "I have 5 and see no more trees with logs" in said(world)
    assert count(world, "oak_log") == 4


def test_server_that_does_not_allow_it(world, server):
    """As in the protected area around the spawn."""
    tree(world.grid, 5, 5)
    server.allows = False
    world.chat.process_command_line("bring 3 logs")
    play(world, server, 4000)
    assert world.bot.jobs.history[-1].reason is Reason.REFUSED
    assert count(world, "oak_log") == 5


def test_stop_in_the_middle_of_digging(world, server):
    tree(world.grid, 2, 2)
    world.chat.process_command_line("bring 3 logs")
    play(world, server, 500, until=lambda: server.started is not None)
    world.chat.process_command_line("stop")
    play(world, server, 1)
    assert len(server.aborted) == 1 and server.started is None


def test_abort_is_not_sent_to_another_connection(world, server):
    tree(world.grid, 2, 2)
    world.chat.process_command_line("bring 3 logs")
    play(world, server, 500, until=lambda: server.started is not None)
    old, new = world.protocol, type(world.protocol)()
    world.protocol = new
    world.bot.jobs.restart()
    world.bot.jobs.step()
    assert new.sent == [] and packets.DIG_ABORT not in [body[0] for name, body in old.sent if name == "player_action"]


def test_searches_the_whole_area_only_once(world, server, monkeypatch):
    """The trees near the bot stand on high columns, and it cannot get there. One further away is whole."""
    for x, z in ((4, 4), (4, -4), (-4, 4), (-4, -4), (8, 0)):
        fill(world.grid, (x - 1, 8, z - 1), (x + 1, 12, z + 1), "oak_leaves", **LEAVES)
        fill(world.grid, (x, 1, z), (x, 8, z), "stone")
        fill(world.grid, (x, 9, z), (x, 11, z), "oak_log", axis="y")
    tree(world.grid, -20, 20)
    searches = []
    search = AStar.__iter__

    def count_search(self):
        yield from search(self)
        if self.both_ways:  # the others are for ways that go only there
            searches.append(self.path is not None)
    monkeypatch.setattr(AStar, "__iter__", count_search)
    world.chat.process_command_line("bring 6 logs")
    play(world, server, 6000)
    assert "I have 5 and cannot get to the other logs that I see, or not back" in said(world)
    assert searches.count(False) == 1


def test_looks_around_again_before_it_gives_up(world, server, monkeypatch):
    """A tree has grown, or has come into sight, while the bot was looking for a way to another one."""
    fill(world.grid, (3, 8, 3), (5, 12, 5), "oak_leaves", **LEAVES)
    fill(world.grid, (4, 1, 4), (4, 8, 4), "stone")
    fill(world.grid, (4, 9, 4), (4, 11, 4), "oak_log", axis="y")
    search = AStar.__iter__

    def search_and_grow(self):
        yield from search(self)
        if self.path is None:
            tree(world.grid, -6, 6)
    monkeypatch.setattr(AStar, "__iter__", search_and_grow)
    world.chat.process_command_line("bring 3 logs")
    play(world, server, 4000)
    assert "bring 3 logs finished" in said(world)


def test_uses_an_axe(world, server):
    tree(world.grid, 5, 5)
    world.inventory.set_slot(0, 20, stack("iron_axe"))
    world.chat.process_command_line("bring 1 logs")
    play(world, server, 1000)
    assert "bring 1 logs finished" in said(world) and world.inventory.held_item.name == "iron_axe"


def test_throw_that_is_not_accepted(world, server):
    world.inventory.set_slot(0, 20, stack("oak_log", 3))
    server.click = lambda r: None
    world.chat.process_command_line("bring 3 logs")
    play(world, server, 1000)
    assert world.bot.jobs.history[-1].reason is Reason.REFUSED


def test_drop_that_cannot_be_reached(world, server):
    """It lies on a high column, so the bot takes another one."""
    fill(world.grid, (4, 1, 4), (4, 6, 4), "stone")
    server.drop("oak_log", Vector(4.5, 7, 4.5))
    tree(world.grid, -6, 5)
    world.chat.process_command_line("bring 2 logs")
    play(world, server, 3000)
    assert "bring 2 logs finished" in said(world) and len([n for n, _ in server.broken if n in LOGS]) == 2


def test_commander_who_has_left(world, server):
    commander = world.commander.entity
    tree(world.grid, 12, 12)
    world.chat.process_command_line("bring 2 logs")
    play(world, server, 3000, until=lambda: len(server.broken) == 1)
    world.entities.remove([commander.eid])
    play(world, server, 1500, until=lambda: world.bot.bot_object.x < 0)
    play(world, server, 100)
    assert world.bot.jobs.command is not None and Wanted(world, "logs").held() == 2  # it waits where they were
    world.entities.add(commander)
    play(world, server, 200)
    assert Wanted(world, "logs").held() == 0 and world.bot.jobs.history[-1].reason is None


@pytest.mark.parametrize("position,near", [
    ((5.5, 1.0, 5.5), True), ((5.9, 2.9, 5.5), True), ((5.5, 3.9, 5.5), False)])
def test_cells_to_pick_up_from(position, near):
    cells = cells_to_pick_up_from(make_grid(), Vector(*position))
    assert (Vector(5, 1, 5) in cells) == near and Vector(8, 1, 5) not in cells


def test_drop_at_the_far_side_of_a_block():
    cells = cells_to_pick_up_from(make_grid(), Vector(5.1, 1, 5.5))
    assert Vector(4, 1, 5) in cells and Vector(6, 1, 5) not in cells


@pytest.mark.parametrize("command,answer", [
    ("bring", "how many"), ("bring logs", "how many"), ("bring 0 logs", "how many"), ("bring 641 logs", "how many"),
    ("bring -3 logs", "how many"), ("bring ² logs", "how many"), ("bring 3 saddles", "only bring logs"),
    ("bring 3 nice logs", "only bring logs"),
])
def test_wrong_orders(world, command, answer):
    world.chat.process_command_line(command)
    assert world.bot.jobs.command is None and answer in " ".join(said(world))


def test_attempts_are_recorded(world, server, tmp_path):
    path = tmp_path / "attempts.jsonl"
    with path.open("a") as file:
        world.bot.jobs.attempts = file
        world.chat.process_command_line("bring 3 birch logs")
        play(world, server, 200)
        for _ in range(5):  # what the bot does on its own is not there
            world.bot.jobs.step()
        world.chat.process_command_line("drop inventory")
        play(world, server, 10)
        lines = [json.loads(line) for line in path.read_text().splitlines()]  # at once, not at the end
    assert [(r["skill"], r["result"]) for r in lines] == [("bring", "not found"), ("drop inventory", "done")]
    assert lines[0]["args"] == {"what": "birch_log", "count": 3} and lines[0]["dimension"] == "overworld"
    assert lines[0]["position"] == [0.5, 1, 0.5] and lines[0]["ticks"] >= 0


def test_command_that_has_not_started_is_recorded(world, server, tmp_path):
    path = tmp_path / "attempts.jsonl"
    with path.open("a") as file:
        world.bot.jobs.attempts = file
        tree(world.grid, 9, 9)
        for count in (1, 2):
            world.chat.process_command_line(f"bring {count} logs")
        world.bot.jobs.stop()
        world.chat.process_command_line("bring 3 logs")
        play(world, server, 3)
        world.chat.process_command_line("bring 4 logs")
        play(world, server, 3000)
        lines = [json.loads(line) for line in path.read_text().splitlines()]
    assert [(r["args"]["count"], r["result"]) for r in lines] == [
        (1, "cancelled"), (2, "cancelled"), (3, "cancelled"), (4, "done")]
    assert lines[0]["ticks"] == 0 and lines[0]["position"] == [0.5, 1, 0.5]


def test_player_action():
    """Layout of ServerboundPlayerActionPacket: action, position, side, sequence."""
    body = packets.player_action(packets.DIG_STOP, Vector(3, -60, -7), digging.UP, 300)
    r = wire.Reader(body)
    assert (r.varint(), r.position(), r.i8(), r.varint(), r.remaining) == (3, (3, -60, -7), 1, 300, 0)
    assert struct.unpack(">b", body[9:10]) == (1,)


def test_block_that_only_changes_is_not_broken(world, server):
    """The leaves beside a broken log get another state."""
    tree(world.grid, 2, 2)
    server.allows = False
    collecting_ids = Wanted(world, "logs").state_ids()
    assert find_state("oak_log", axis="x") in collecting_ids and find_state("oak_leaves") not in collecting_ids
    world.chat.process_command_line("bring 1 logs")
    play(world, server, 500, until=lambda: server.started is not None)
    coords = server.started[0]
    x = find_state("oak_log", axis="x")
    world.updates.packet("block_update", {"changes": [(*coords, x)]})
    play(world, server, collecting.MAX_ANSWER_TICKS + 100, until=lambda: server.started is None)
    assert server.broken == [] and world.bot.jobs.command is not None


# ---- what must not happen

def logs_broken(server):
    return [coords for name, coords in server.broken if name in LOGS]


def bring(world, server, count, ticks=4000, what="logs"):
    world.chat.process_command_line(f"bring {count} {what}")
    play(world, server, ticks)
    assert world.bot.jobs.command is None, "it has not ended"
    return world.bot.jobs.history[-1]


def test_does_not_cut_when_it_has_no_room(world, server):
    tree(world.grid, 5, 5)
    for slot in range(9, 45):
        world.inventory.set_slot(0, slot, stack("dirt", 64))
    outcome = bring(world, server, 3)
    assert outcome.reason is Reason.REFUSED and "no room" in outcome.detail and server.broken == []
    world.inventory.set_slot(0, 20, stack("oak_log", 62))
    world.inventory.set_slot(0, 21, stack("birch_log", 64))
    assert Wanted(world, "logs").has_room() and Wanted(world, "oak_log").has_room()
    assert not Wanted(world, "birch_log").has_room()


def fill_inventory(world, *items):
    for slot in range(9, 45):
        world.inventory.set_slot(0, slot, stack("dirt", 64))
    for slot, item in enumerate(items, 20):
        world.inventory.set_slot(0, slot, item)


@pytest.mark.parametrize("kind,has_space", [("birch", False), ("oak", True)])
def test_cuts_only_what_it_has_room_for(world, server, kind, has_space):
    tree(world.grid, 5, 5, kind=kind)
    fill_inventory(world, stack("oak_log", 62))
    outcome = bring(world, server, 64)
    assert (outcome.reason is None) == has_space
    assert len(logs_broken(server)) == (2 if has_space else 0)
    if not has_space:
        assert outcome.reason is Reason.REFUSED and "no room" in outcome.detail


def test_counts_what_lies_on_the_ground_as_room(world, server):
    """There is room for two. What it has cut and not picked up yet needs it."""
    tree(world.grid, 5, 5, height=7)
    fill_inventory(world, stack("oak_log", 62), stack("birch_log", 60))
    outcome = bring(world, server, 200)
    assert outcome.reason is Reason.REFUSED and len(logs_broken(server)) == 2


def test_things_it_has_no_room_for_do_not_stop_it(world, server):
    tree(world.grid, 5, 5)
    fill_inventory(world, stack("oak_log", 62))
    for x in range(-4, 3):
        server.drop("birch_log", Vector(x + 0.5, 1, 3.5))
    assert bring(world, server, 64).reason is None


def test_room_is_for_one_kind_only(world, server):
    """The birch log that lies there needs the last empty slot. Of a new stack the bot cuts only the first log."""
    fill_inventory(world, None, stack("spruce_log", 60))
    logs = Wanted(world, "logs")
    assert logs.has_room_for("oak_log", Counter()) and not logs.has_room_for("oak_log", Counter(birch_log=1))
    assert logs.has_room_for("oak_log", Counter(spruce_log=4))
    assert not logs.has_room_for("oak_log", Counter(spruce_log=5))
    assert not logs.has_room_for("oak_log", Counter(oak_log=1))
    fill_inventory(world, None, None)
    assert not logs.has_room_for("oak_log", Counter(birch_log=70))
    assert logs.has_room_for("oak_log", Counter(birch_log=64))


def test_lava_before_it_starts_to_dig(world, server, chosen):
    fill(world.grid, (2, 1, 0), (2, 1, 0), "oak_log", axis="y")
    dig = digging.dig(chosen.job, Vector(2, 1, 0), Vector(2.5, 1.5, 0.5), lambda: False)
    with pytest.raises(Failed) as failure:
        finish(world, server, dig)
    assert failure.value.reason is Reason.BLOCKED and server.started is None and server.aborted == []


def test_lava_that_comes_while_it_digs(world, server):
    tree(world.grid, 5, 0)
    world.chat.process_command_line("bring 1 logs")
    play(world, server, 1000, until=lambda: server.started)
    x, y, z = server.started[0]
    fill(world.grid, (x + 1, y, z), (x + 1, y, z), "lava")
    play(world, server, 2000)
    assert (x, y, z) in server.aborted and (x, y, z) not in logs_broken(server)


def test_stack_that_grows_while_it_throws(world, server):
    """The click comes to the server when the bot has just picked up one more."""
    for slot in range(20, 24):
        world.inventory.set_slot(0, slot, stack("oak_log"))
    old = server.click

    def click(r):
        if not server.has_grown:
            server.has_grown = True
            for slot in range(20, 24):
                world.inventory.set_slot(0, slot, stack("oak_log", 2))
        old(r)
    server.has_grown, server.click = False, click
    bring(world, server, 4)
    assert Wanted(world, "logs").held() >= 4


@pytest.mark.parametrize("accepted", [1, 9])
def test_server_that_accepts_only_some_of_the_clicks(world, server, accepted):
    world.inventory.set_slot(0, 20, stack("oak_log", 20))
    server.accepts = accepted
    outcome = bring(world, server, 10)
    assert outcome.reason is Reason.REFUSED and Wanted(world, "logs").held() == 20 - accepted


@pytest.mark.parametrize("ready", range(6))
def test_same_log_is_picked_up_while_it_throws(world, server, ready):
    world.inventory.set_slot(0, 20, stack("oak_log", 64))
    server.drop("oak_log", Vector(0.5, 1, 0.5))
    world.entities.get_entity(server.eid).lands = ready
    assert bring(world, server, 30).reason is None
    assert Wanted(world, "oak_log").held() == 35


def test_commander_who_leaves_while_it_throws(world, server):
    commander = world.commander.entity
    world.inventory.set_slot(0, 20, stack("oak_log", 64))
    world.chat.process_command_line("bring 50 logs")
    play(world, server, 200, until=lambda: Wanted(world, "logs").held() < 64)
    world.entities.remove([commander.eid])
    play(world, server, 300)
    held = Wanted(world, "logs").held()
    assert held > 40 and world.bot.jobs.command is not None
    world.entities.add(commander)
    play(world, server, 500)
    assert Wanted(world, "logs").held() == 14 and world.bot.jobs.history[-1].reason is None


def test_commander_who_does_not_come_back(world, server):
    """Also after a new connection the bot does not wait for ever, as it does with follow."""
    tree(world.grid, 5, 5)
    world.chat.process_command_line("bring 10 logs")
    play(world, server, 1)
    world.bot.jobs.restart()
    world.entities.remove([world.commander.entity.eid])
    play(world, server, collecting.WAIT_FOR_COMMANDER - 10)
    assert world.bot.jobs.command is not None
    play(world, server, 100)
    assert world.bot.jobs.command is None
    assert [o.reason for o in world.bot.jobs.history if o.skill == "bring"] == [Reason.CANCELLED, Reason.NOT_FOUND]


def test_waits_anew_for_a_commander_who_was_back(world, server):
    commander = world.commander.entity
    tree(world.grid, 5, 5)
    world.chat.process_command_line("bring 10 logs")
    for _ in range(3):
        play(world, server, 2)
        world.bot.jobs.restart()
        world.entities.remove([commander.eid])
        play(world, server, collecting.WAIT_FOR_COMMANDER - 100)
        assert world.bot.jobs.command is not None
        world.entities.add(commander)


def test_does_not_aim_beyond_its_reach():
    """The nearest point of the block is near enough, but not its middle."""
    grid, eyes = make_grid(), Vector(0.5, 2.62, 0.5)
    fill(grid, (2, 5, 4), (2, 5, 4), "oak_log", axis="y")
    aim = digging.aim_at(grid, eyes, Vector(2, 5, 4), lambda block: False)
    if aim is not None:
        way = aim[1] - eyes
        assert grid.raycast_to_block(eyes, way, max_distance=digging.REACH / way.size) is not None
    assert digging.aim_at(grid, eyes, Vector(2, 5, 3), lambda block: False) is None  # there is nothing
    fill(grid, (2, 5, 3), (2, 5, 3), "oak_log", axis="y")
    assert digging.aim_at(grid, eyes, Vector(2, 5, 3), lambda block: False) is not None


def test_gives_up_when_it_can_dig_but_not_pick_up(world, server):
    for x in range(-24, 25, 8):
        tree(world.grid, x, 8)
    server.has_room = lambda entity: False
    outcome = bring(world, server, 3)
    assert outcome.reason is Reason.REFUSED and len(logs_broken(server)) < 15


@pytest.mark.parametrize("count", [7, 8, 10])
def test_picks_up_before_it_goes_to_a_distant_tree(world, server, count):
    tree(world.grid, -14, 0)
    tree(world.grid, 14, 0)
    assert bring(world, server, count).reason is None
    assert len(logs_broken(server)) == count


def test_does_not_dig_through_a_house(world, server):
    fill(world.grid, (3, 1, -8), (3, 5, 8), "oak_log", axis="y")
    tree(world.grid, 6, 0)
    bring(world, server, 2)
    assert not [c for c in logs_broken(server) if c[0] == 3]


@pytest.mark.parametrize("x,height", [(8, 4), (7, 4), (7, 2), (8, 2)])
def test_house_at_a_tree(world, server, x, height):
    """Only its leaves touch the wall, or are above it, or the trunk touches it."""
    tree(world.grid, x, 0, height=height)
    fill(world.grid, (6, 1, -3), (6, 3, 3), "oak_log", axis="y")
    tree(world.grid, -8, 8)
    assert bring(world, server, 4).reason is None
    assert all(c[0] != 6 for c in logs_broken(server))


@pytest.mark.parametrize("start,posts", [(2, (2, 7)), (2, (2,)), (2, (4,)), (2, ()), (5, (5,)), (5, ())])
def test_beam_that_touches_a_tree(world, server, start, posts):
    """Each post stands alone, as a trunk does, but it has no leaves of its own. Without posts the beam only hangs."""
    fill(world.grid, (start, 3, 0), (8, 3, 0), "oak_log", axis="x")
    for x in posts:
        fill(world.grid, (x, 1, 0), (x, 2, 0), "oak_log", axis="y")
    tree(world.grid, 9, 0)
    tree(world.grid, -8, 8)
    assert finds(world) == [5]
    assert bring(world, server, 3).reason is None
    assert all(c[0] == -8 for c in logs_broken(server))


def test_trunks_of_two_by_two_that_touch(world, server):
    for x, z in ((5, 5), (8, 7)):
        fill(world.grid, (x - 1, 6, z - 1), (x + 2, 7, z + 2), "dark_oak_leaves", **LEAVES)
        fill(world.grid, (x, 1, z), (x + 1, 5, z + 1), "dark_oak_log", axis="y")
    fill(world.grid, (7, 5, 6), (7, 5, 6), "dark_oak_log", axis="x")
    assert finds(world) == []
    fill(world.grid, (7, 5, 6), (7, 5, 6), "air")
    assert finds(world) == [20, 20]


def test_does_not_dig_what_it_stands_on(world, server, chosen):
    """On logs above a hole, from which it can also reach the others."""
    fill(world.grid, (-3, -9, -3), (3, 0, 3), "air")
    fill(world.grid, (-1, 0, 0), (3, 0, 0), "oak_log", axis="x")
    chosen.trees.update({Vector(x, 0, 0): blocks.state(find_state("oak_log")) for x in range(-1, 4)})
    finish(world, server, chosen.dig_next([Vector(0, 0, 0), Vector(1, 0, 0), Vector(-1, 0, 0)]))
    assert server.broken and server.broken[0][1] != (0, 0, 0)
    assert world.bot.bot_object.y >= 1


def test_does_not_dig_what_holds_lava(world, server):
    tree(world.grid, 5, 0)
    fill(world.grid, (6, 2, 0), (6, 2, 0), "lava")
    bring(world, server, 5)
    assert server.broken and (5, 2, 0) not in logs_broken(server)


def test_tree_in_water_does_not_stop_it(world, server):
    fill(world.grid, (0, 1, 2), (12, 1, 14), "water")
    tree(world.grid, 6, 8)
    tree(world.grid, -10, 8)
    assert bring(world, server, 3).reason is None
    assert all(c[0] == -10 for c in logs_broken(server))


@pytest.mark.parametrize("x", [-1, 1])
def test_block_just_out_of_reach_does_not_end_it(world, server, x):
    tree(world.grid, x, 6, height=6)
    assert bring(world, server, 6).reason is not Reason.MOVED


def test_says_that_it_cannot_get_to_the_trees(world, server, monkeypatch):
    fill(world.grid, (4, 1, 4), (4, 9, 4), "stone")
    fill(world.grid, (4, 10, 4), (4, 15, 4), "oak_log", axis="y")
    fill(world.grid, (3, 16, 3), (5, 16, 5), "oak_leaves", **LEAVES)
    searches = []
    monkeypatch.setattr(moving, "AStar", lambda *args: searches.append(AStar(*args)) or searches[-1])
    outcome = bring(world, server, 1)
    assert outcome.reason is Reason.NO_PATH and "cannot get to the other logs that I see" in outcome.detail
    assert [search.was_cut_off for search in searches
            if search.path is None and search.both_ways] == [False]  # the others are for ways that go only there


def test_restart_while_it_hands_over(world, server):
    world.inventory.set_slot(0, 20, stack("oak_log", 20))
    world.chat.process_command_line("bring 10 logs")
    play(world, server, 200, until=lambda: Wanted(world, "logs").held() < 20)
    assert Wanted(world, "logs").held() > 10
    for _ in range(3):
        world.bot.jobs.restart()
        play(world, server, jobs.ARRIVAL_TICKS + 2)
    play(world, server, 500)
    assert Wanted(world, "logs").held() == 10 and world.bot.jobs.command is None
    assert bring(world, server, 10).reason is None and Wanted(world, "logs").held() == 0  # another order starts from 0


def test_commander_who_rides(world, server):
    world.inventory.set_slot(0, 20, stack("oak_log", 3))
    boat = Entity(500, gamedata.ENTITIES.index("oak_boat"), Vector(10.5, 1, 0.5))
    world.entities.add(boat)
    world.commander.entity.vehicle = boat
    world.commander.entity.position = Vector(10.5, 1.4, 0.5)
    assert bring(world, server, 3).reason is None and world.bot.bot_object.x > 5


def test_commander_who_leaves_when_the_bot_is_coming(world, server):
    commander = world.commander.entity
    commander.position = Vector(12.5, 5, 0.5)  # they fly
    world.inventory.set_slot(0, 20, stack("oak_log", 3))
    world.chat.process_command_line("bring 3 logs")
    play(world, server, 30)
    world.entities.remove([commander.eid])
    play(world, server, 400)
    assert world.bot.jobs.command is not None and world.bot.bot_object.x > 11  # it waits under the place
    commander.position = Vector(8.5, 1, 0.5)
    world.entities.add(commander)
    play(world, server, 100)
    assert Wanted(world, "logs").held() == 0


def test_does_not_throw_against_a_wall(world, server):
    fill(world.grid, (-2, 1, -4), (-2, 6, 4), "stone")
    world.inventory.set_slot(0, 20, stack("oak_log", 3))
    assert bring(world, server, 3).reason is None
    assert world.bot.bot_object.x < -2


def test_picks_up_another_log_while_it_throws(world, server):
    world.inventory.set_slot(0, 20, stack("oak_log", 64))
    server.drop("spruce_log", Vector(0.5, 1, 0.5))
    world.entities.get_entity(server.eid).lands = 2
    assert bring(world, server, 30, what="oak logs").reason is None
    assert Wanted(world, "oak_log").held() == 34 and Wanted(world, "spruce_log").held() == 1


@pytest.mark.parametrize("x", [0.5, 0.8, 0.95])
def test_drop_beside_the_cell_where_it_stands(world, server, x):
    world.bot.bot_object.set_xyz(x, 1, 0.5)
    server.drop("oak_log", Vector(-0.65, 1, 0.5))
    assert bring(world, server, 1).reason is None


def test_digging_that_gets_too_slow(world, server):
    tree(world.grid, 2, 2)
    world.chat.process_command_line("bring 1 logs")
    play(world, server, 500, until=lambda: server.started is not None)
    world.bot.status.effects = {"mining_fatigue": 9}
    play(world, server, digging.MAX_DIG_TICKS + 100, until=lambda: server.started is None)
    assert server.aborted


# ---- choosing what to dig and from where

@pytest.fixture
def chosen(world, server):
    """Blocks of a job that has just started."""
    world.bot.jobs.order("bring", what="logs", count=1)
    world.bot.jobs.choose()
    world.bot.jobs.job.running.close()  # the tests run only parts of it
    blocks_ = Blocks(world.bot.jobs.job, Wanted(world, "logs"))
    with world.grid.watching() as watched:
        watched.append(blocks_.trees)
        yield blocks_


def finish(world, server, action):
    """Runs the action alone and returns its result and the number of ticks."""
    for ticks in range(1000):
        try:
            action.send(None)
        except StopIteration as e:
            return e.value, ticks
        server.tick()
        world.game_ticks += 1
    raise AssertionError("it has not ended")


# 57 logs that fell on the official server: when it said where the log is, and the true place in each tick.
FALLING = json.loads(gzip.decompress((Path(__file__).parent / "falling_logs.json.gz").read_bytes()))


def ground_of(scene, grid):
    """What the logs fell on."""
    if scene == "slope":
        for x in range(-16, 10):
            fill(grid, (x, 1, -16), (x, min(8, 10 - x), 16), "stone")
    if scene == "leaves":
        fill(grid, (0, 3, -2), (4, 3, 2), "oak_leaves", persistent="true")
        fill(grid, (1, 4, -1), (3, 4, 1), "oak_leaves", persistent="true")


def pick_up_falling(world, chosen, log, delay):
    """Starts so many ticks after the log has appeared. The true place decides when the bot gets it."""
    ground_of(log["scene"], world.grid)
    body = world.bot.bot_object
    body.set_xyz(-1.5, 9 if log["scene"] == "slope" else 1, 0.5)
    reports = {tick: Vector(*place) for tick, *place in log["reports"]}
    item = Entity(1, gamedata.ENTITIES.index("item"), reports[0])
    item.data["item"] = stack("oak_log")
    world.entities.add(item)
    chosen.job.running = collecting.pick_up(chosen.job, item)
    for tick in range(300):
        item.position = reports.get(tick, item.position)
        world.bot.is_holding_position = True
        if tick >= delay:
            chosen.job.start_tick()
            try:
                chosen.job.running.send(None)
            except StopIteration:
                return True
            except Failed as e:
                assert e.reason is Reason.NO_PATH
                return False
        if world.bot.is_holding_position:
            world.bot.hold_position(body)
        Physics(world.grid).tick(body)
        body.direction, body.is_jumping, body.is_sneaking = utils.Vector2D(0, 0), False, False
        place = Vector(*log["places"][min(tick, 60)])
        reach = body.aabb.expand(1, 0.5, 1)
        if tick >= 10 and reach.collides(AABB(place.x - 0.125, place.y, place.z - 0.125,
                                              place.x + 0.125, place.y + 0.25, place.z + 0.125)):
            world.entities.remove([1])
        world.game_ticks += 1
    raise AssertionError("it has not ended")


@pytest.mark.parametrize("delay", [0, 8, 25])
@pytest.mark.parametrize("number", range(len(FALLING)))
def test_goes_to_where_a_log_falls(world, server, chosen, number, delay):
    """Those that stay on leaves are too high."""
    log = FALLING[number]
    assert pick_up_falling(world, chosen, log, delay) == (log["scene"] != "leaves")


def item_at(world, *place):
    item = Entity(1, gamedata.ENTITIES.index("item"), Vector(*place))
    item.data["item"] = stack("oak_log")
    world.entities.add(item)
    return item


def follow(world, chosen, item, place_in):
    """The place in each tick; nobody picks it up. Returns how it ended and after how many ticks."""
    body, job = world.bot.bot_object, chosen.job
    job.running = collecting.pick_up(job, item)
    for tick in range(2000):
        item.position = place_in(tick)
        world.bot.is_holding_position = True
        job.start_tick()
        try:
            job.running.send(None)
        except Failed as e:
            return e, tick
        if world.bot.is_holding_position:
            world.bot.hold_position(body)
        Physics(world.grid).tick(body)
        body.direction, body.is_jumping, body.is_sneaking = utils.Vector2D(0, 0), False, False
        world.game_ticks += 1
    raise AssertionError("it has not ended")


@pytest.mark.parametrize("height", [1, 6])
def test_does_not_follow_for_ever_what_moves(world, server, chosen, height):
    """Such as in a stream that goes around, where the bot can get to and where it cannot."""
    def place_in(tick):
        turn = tick // 20 * 20 * 0.03
        return Vector(10 * math.cos(turn), height, 10 * math.sin(turn))
    failure, ticks = follow(world, chosen, item_at(world, *place_in(0).tuple), place_in)
    assert failure.reason in (Reason.REFUSED, Reason.NO_PATH) and ticks < collecting.MAX_CHASE_TICKS + 100


def test_log_that_ends_just_out_of_reach_from_the_cell(world, server, chosen):
    """It moves by less than a fifth of a block, but the bot has to go one cell further."""
    world.bot.bot_object.set_xyz(0.31, 1, 0.5)
    follow(world, chosen, item_at(world, 1.68, 1, 0.5), lambda tick: Vector(1.68 if tick < 12 else 1.86, 1, 0.5))
    assert world.bot.bot_object.x > 0.6


def test_place_that_was_no_good_is_not_tried_again(world, server, chosen):
    far, cell = Vector(9, 1, 0), Vector(0, 1, 0)
    fill(world.grid, far.tuple, far.tuple, "oak_log")
    chosen.trees.update({far: blocks.state(find_state("oak_log"))})
    with pytest.raises(Failed) as failure:
        finish(world, server, chosen.dig_one_of({far: {cell}}))
    assert failure.value.reason is Reason.MOVED and chosen.useless == {(cell, far)}
    log_block = Vector(3, 1, 0)
    fill(world.grid, log_block.tuple, log_block.tuple, "oak_log")
    chosen.trees.update({log_block: blocks.state(find_state("oak_log"))})
    assert cell in finish(world, server, chosen.cells_near([log_block]))[0][log_block]
    chosen.useless.add((cell, log_block))
    assert cell not in finish(world, server, chosen.cells_near([log_block]))[0][log_block]


def test_digs_only_what_the_place_was_chosen_for(world, server, chosen):
    first, second, cell = Vector(3, 1, 0), Vector(0, 1, 3), Vector(0, 1, 0)
    for coords in (first, second):
        fill(world.grid, coords.tuple, coords.tuple, "oak_log")
    chosen.trees.update({first: blocks.state(find_state("oak_log")), second: blocks.state(find_state("oak_log"))})
    finish(world, server, chosen.dig_one_of({first: {Vector(1, 1, 0)}, second: {cell}}))
    assert logs_broken(server) == [second.tuple]


def test_floor_of_leaves_is_not_in_the_way(world, server, chosen):
    """From there the bot sees the log only through the leaves it stands on."""
    grid, cell, target = world.grid, Vector(0, 5, 0), Vector(0, 2, 1)
    fill(grid, (-1, 4, -1), (1, 4, 1), "oak_leaves", **LEAVES)
    fill(grid, target.tuple, target.tuple, "oak_log")
    chosen.trees.update({target: blocks.state(find_state("oak_log"))})
    world.bot.bot_object.set_xyz(0.5, 5, 0.5)
    assert digging.aim_at(grid, world.bot.bot_object.position_eyelevel, target, chosen.may_break)[0].coords.y == 4
    assert chosen.aim_at(target) is None
    assert cell not in cells_to_dig_from(grid, target, chosen.may_break)


def test_what_may_be_broken(world, chosen):
    grid = world.grid
    fill(grid, (5, 1, 0), (7, 1, 0), "oak_log")
    fill(grid, (5, 1, 5), (7, 1, 5), "oak_leaves", **LEAVES)
    fill(grid, (9, 1, 5), (9, 1, 5), "oak_leaves", distance="1", persistent="true")
    chosen.trees.update(dict.fromkeys([Vector(5, 1, 0), Vector(7, 1, 0)], blocks.state(find_state("oak_log"))))
    fill(grid, (7, 2, 0), (7, 2, 0), "lava")
    fill(grid, (7, 1, 6), (7, 1, 6), "lava")

    def may_break(*coords):
        return chosen.may_break(Block(*coords, grid.get_state(*coords)))
    assert [may_break(x, 1, 0) for x in (5, 6, 7)] == [True, False, False]
    assert [may_break(x, 1, 5) for x in (5, 6, 7, 9)] == [True, True, False, False]
    fill_inventory(world)
    assert not may_break(5, 1, 0) and may_break(5, 1, 5)  # leaves do not need room


def test_only_among_the_places_it_can_get_to(world, server):
    grid = make_grid([((5, 1, 0), (5, 1, 0), "oak_log")])
    one = Vector(3, 1, 0)
    found = cells_to_dig_from(grid, Vector(5, 1, 0), lambda hit: False, among={one, Vector(20, 1, 0)})
    assert [c for c in found if c is not None] == [one]


def test_places_it_can_get_to_are_those_of_the_last_search(world, server, chosen, monkeypatch):
    fill(world.grid, (4, 1, -9), (4, 4, 9), "stone")
    fill(world.grid, (-4, 1, -9), (-4, 4, 9), "stone")
    fill(world.grid, (-4, 1, -9), (4, 4, -9), "stone")
    fill(world.grid, (-4, 1, 9), (4, 4, 9), "stone")
    area = Area({Vector(20, 1, 20)})
    with pytest.raises(Failed):
        finish(world, server, travel(chosen.job, Vector(8, 1, 0), area=area))
    assert len(area.cells) == 7 * 17 and Vector(0, 1, 0) in area.cells and area.is_whole
    monkeypatch.setattr(config, "PATHFIND_MAX_NODES", 50)
    with pytest.raises(Failed):
        finish(world, server, travel(chosen.job, Vector(8, 1, 0), area=area))
    assert len(area.cells) == 50 and not area.is_whole


def test_choosing_is_divided_among_ticks(world, server, chosen, monkeypatch):
    monkeypatch.setattr(jobs, "SEARCH_TIME", 0)
    chosen.job.start_tick()
    sections = sum(len(chunk.sections) for chunk in world.grid.chunks.values())
    _, without = finish(world, server, find_trees(chosen.job, chosen.wanted))
    tree(world.grid, 5, 5)
    found, ticks = finish(world, server, find_trees(chosen.job, chosen.wanted))
    assert without == sections and ticks == sections + 5
    chosen.trees.update(found[0])
    nearest, _ = finish(world, server, chosen.remaining())
    assert finish(world, server, chosen.cells_near(nearest[:1]))[1] > 5


def test_hands_over_in_tall_grass(world, server):
    """Where the two cannot see each other from anywhere."""
    fill(world.grid, (4, 1, -4), (12, 1, 4), "tall_grass", half="lower")
    fill(world.grid, (4, 2, -4), (12, 2, 4), "tall_grass", half="upper")
    world.commander.entity.position = Vector(8.5, 1, 0.5)
    world.inventory.set_slot(0, 20, stack("oak_log", 3))
    assert bring(world, server, 3).reason is None


def test_hands_over_around_a_corner(world, server):
    fill(world.grid, (-7, 1, -2), (-4, 4, 2), "stone")
    fill(world.grid, (-5, 1, 0), (-5, 3, 1), "air")
    fill(world.grid, (-4, 1, 1), (-4, 3, 1), "air")
    world.commander.entity.position = Vector(-4.5, 1, 0.3)
    world.inventory.set_slot(0, 20, stack("oak_log", 3))
    start = world.bot.bot_object.position_eyelevel
    assert not collecting.comes_to(world.grid, start, world.commander.entity.position)
    assert bring(world, server, 3).reason is None
    assert collecting.comes_to(world.grid, world.bot.bot_object.position_eyelevel, world.commander.entity.position)


@pytest.mark.parametrize("distance", [0, 0.8, 1.9, 3, 3.9])
@pytest.mark.parametrize("height", [-1, 0, 1])
def test_throws_to_the_feet(world, server, distance, height):
    """A player picks up what is about 1.4 blocks from their middle. Each throw differs by about half a block."""
    body = world.bot.bot_object
    job = SimpleNamespace(body=body)
    collecting.aim_throw(job, Vector(0.5 - distance, 1 + height, 0.5))
    look = utils.yaw_pitch_to_vector(body.yaw, body.pitch)
    way, y = 0.0, body.position_eyelevel.y - 0.3
    speed, rise = 0.3 * math.hypot(look.x, look.z), 0.3 * look.y + 0.1
    while y > 1 + height or rise > 0:
        rise -= 0.04
        way, y, speed, rise = way + speed, y + rise, speed * 0.98, rise * 0.98
    assert abs(way + 1.43 * speed - distance) < 0.7
    assert distance == 0 or look.x < 0 and abs(look.z) < 0.01


# ---- buildings that touch trees

def tall_tree(grid):
    fill(grid, (4, 7, -2), (8, 10, 2), "spruce_leaves", **LEAVES)
    fill(grid, (6, 1, 0), (6, 10, 0), "spruce_log", axis="y")


def house_in_the_crown(grid):
    tall_tree(grid)
    fill(grid, (7, 6, -2), (10, 6, 2), "oak_log", axis="x")
    fill(grid, (9, 7, -2), (10, 9, 2), "oak_log", axis="y")


def rafter(grid):
    tree(grid, 4, 5, height=6)
    for i in range(7):
        fill(grid, (5 + i, 2 + i, 5), (5 + i, 2 + i, 5), "oak_log", axis="x")


def stairs(grid):
    tall_tree(grid)
    for i, (x, z) in enumerate([(7, 0), (7, 1), (6, 1), (5, 1), (5, 0), (5, -1)]):
        fill(grid, (x, i + 1, z), (x, i + 1, z), "stripped_oak_log", axis="x")


def bridge(grid):
    tree(grid, 4, 5)
    tree(grid, 10, 5)
    fill(grid, (5, 3, 5), (9, 3, 5), "oak_log", axis="x")


def wall_of_wood(grid):
    tree(grid, 6, 0)
    fill(grid, (7, 1, -4), (7, 3, 4), "oak_wood", axis="y")


def bench(grid):
    tall_tree(grid)
    fill(grid, (7, 1, 0), (7, 1, 0), "stripped_spruce_log", axis="z")


@pytest.mark.parametrize("build", [house_in_the_crown, rafter, stairs, bridge, wall_of_wood, bench])
def test_building_that_touches_a_tree(world, server, build):
    build(world.grid)
    tree(world.grid, -8, 8)
    assert finds(world) == [5]
    outcome = bring(world, server, 60)
    assert outcome.detail == "I have 5 and see no more trees with logs"
    assert {(x, z) for x, _, z in logs_broken(server)} == {(-8, 8)}


@pytest.mark.parametrize("log,axis", [("birch_log", "x"), ("birch_log", "y"), ("oak_log", "x"), ("oak_log", "z"),
                                      ("jungle_log", "x"), ("jungle_log", "y")])
@pytest.mark.parametrize("height", [2, 7])
def test_wall_under_the_leaves_of_another_tree(world, server, log, axis, height):
    """All trees of the official server have upright trunks and leaves of their own."""
    fill(world.grid, (4, 1, 0), (5, height, 0), log, axis=axis)
    fill(world.grid, (5, height + 1, 0), (9, height + 2, 2), "oak_leaves", **LEAVES)
    assert finds(world) == []


@pytest.mark.parametrize("log,leaves,height", [("jungle_log", "oak_leaves", 1), ("oak_log", "azalea_leaves", 3),
                                               ("oak_log", "flowering_azalea_leaves", 3)])
def test_trees_with_leaves_of_another_name(world, server, log, leaves, height):
    """A bush in the jungle, which has only one log, and an azalea."""
    fill(world.grid, (4, 2, 4), (6, 4, 6), leaves, **LEAVES)
    fill(world.grid, (5, 1, 5), (5, height, 5), log, axis="y")
    assert finds(world) == [height]


@pytest.mark.parametrize("ticks", range(1, 12))
def test_log_that_goes_while_the_next_one_is_looked_at(world, server, chosen, monkeypatch, ticks):
    """The leaves above it stay."""
    fill(world.grid, (5, 3, 0), (5, 3, 0), "oak_leaves", **LEAVES)
    fill(world.grid, (5, 1, 0), (5, 2, 0), "oak_log", axis="y")
    tree_, start = {}, Vector(5, 1, 0)
    with world.grid.watching() as watched:
        watched.append(tree_)
        monkeypatch.setattr(jobs, "SEARCH_TIME", 0)
        chosen.job.start_tick()
        search = collecting.is_tree(chosen.job, start, Wanted(world, "logs").state_ids(), tree_)
        try:
            for _ in range(ticks):
                search.send(None)
        except StopIteration as e:
            assert e.value  # it was sooner
            return
        fill(world.grid, (5, 2, 0), (5, 2, 0), "air")
        assert finish(world, server, search)[0] is False


def test_wall_that_goes_on_where_the_bot_does_not_see(world, server):
    """Only two blocks of it are in the chunks that the bot has. When the others come, it is a wall."""
    tree(world.grid, 14, 8)
    fill(world.grid, (15, 1, 8), (25, 3, 8), "oak_log", axis="y")
    hidden = {k: world.grid.chunks.pop(k) for k in list(world.grid.chunks) if k[0] >= 1}
    assert finds(world) == []
    world.grid.chunks.update(hidden)
    assert finds(world) == []


def test_stripped_trunk_under_a_tree(world, server):
    """Nobody but a player can have made it, even when the leaves have grown."""
    fill(world.grid, (4, 4, 4), (6, 4, 6), "oak_leaves", **LEAVES)
    fill(world.grid, (5, 5, 5), (5, 5, 5), "oak_leaves", **LEAVES)
    fill(world.grid, (5, 1, 5), (5, 4, 5), "stripped_oak_log", axis="y")
    assert finds(world) == []


def test_tree_with_a_bent_trunk(world, server):
    """As acacias have. The part that is not above the ground is near its leaves."""
    fill(world.grid, (5, 1, 5), (5, 4, 5), "acacia_log", axis="y")
    fill(world.grid, (6, 5, 5), (6, 6, 5), "acacia_log", axis="y")
    fill(world.grid, (4, 7, 3), (8, 7, 7), "acacia_leaves", **LEAVES)
    assert finds(world) == [6]


def step_down(world, x, depth):
    """The ground is lower from the x on."""
    fill(world.grid, (-32, 1, -32), (x - 1, depth, 31), "stone")


@pytest.mark.parametrize("depth,stairs,is_possible", [(1, False, True), (2, False, False), (3, False, False),
                                                      (2, True, True)])
def test_goes_for_logs_only_where_it_can_get_back(world, server, depth, stairs, is_possible):
    step_down(world, 4, depth)
    if stairs:
        fill(world.grid, (4, 1, 9), (4, 1, 9), "stone")
    tree(world.grid, 10, 0)
    world.bot.bot_object.set_xyz(0.5, 1 + depth, 0.5)
    world.commander.entity.position = Vector(-3.5, 1 + depth, 0.5)
    outcome = bring(world, server, 2)
    if is_possible:
        assert outcome.reason is None
    else:
        assert outcome.detail == "I have 0 and cannot get to the other logs that I see, or not back"
        assert server.broken == [] and world.bot.bot_object.y == 1 + depth


def test_comes_down_from_a_ledge_to_the_commander(world, server):
    """There it can get back to them from the trees."""
    fill(world.grid, (-1, 1, -1), (1, 3, 1), "stone")
    tree(world.grid, 10, 0)
    world.bot.bot_object.set_xyz(0.5, 4, 0.5)
    assert bring(world, server, 2).reason is None


@pytest.mark.parametrize("nearer", [None, "walled in", "in a pit"])
def test_goes_to_a_terrace_that_it_leaves_on_another_way(world, server, nearer):
    """Two blocks down to the tree, two more to the ground, and from there steps up to the commander."""
    step_down(world, 4, 2)
    fill(world.grid, (15, -2, -32), (31, -2, 31), "stone")
    fill(world.grid, (4, -2, 20), (14, -2, 31), "stone")
    fill(world.grid, (15, -1, -32), (31, 0, 31), "air")
    fill(world.grid, (4, -1, 20), (14, 0, 31), "air")
    fill(world.grid, (4, 1, 19), (14, 5, 19), "stone")
    for i in range(4):
        fill(world.grid, (4 + i, -1, 20), (4 + i, 1 - i, 31), "stone")
    tree(world.grid, 9, 0)
    if nearer == "walled in":
        fill(world.grid, (-2, 3, -10), (2, 12, -6), "stone")
        fill(world.grid, (-1, 3, -9), (1, 11, -7), "air")
        fill(world.grid, (0, 3, -8), (0, 6, -8), "oak_log", axis="y")
        fill(world.grid, (-1, 7, -9), (1, 7, -7), "oak_leaves", **LEAVES)
    elif nearer == "in a pit":
        fill(world.grid, (-3, 1, -11), (3, 2, -5), "air")
        tree(world.grid, 0, -8)
    world.bot.bot_object.set_xyz(0.5, 3, 0.5)
    world.commander.entity.position = Vector(-3.5, 3, 0.5)
    assert bring(world, server, 2).reason is None


def test_says_that_the_logs_have_fallen_where_it_does_not_go(world, server):
    """The tree stands below an edge, and the bot cuts it from above."""
    step_down(world, 6, 2)
    tree(world.grid, 7, 0, height=7)
    world.bot.bot_object.set_xyz(0.5, 3, 0.5)
    world.commander.entity.position = Vector(-3.5, 3, 0.5)
    outcome = bring(world, server, 3)
    lying = sum(e.data["item"].count for e in world.entities.entities.values() if e.name == "item")
    assert lying > 0 and f"{lying} logs lie where I cannot get to, or not back" in outcome.detail
    assert world.bot.bot_object.position.y == 3


def lying_logs(world):
    return sum(e.data["item"].count for e in world.entities.entities.values() if e.name == "item" and "item" in e.data)


def tall_trees_below_an_edge(world, commander, places=(0, 5)):
    step_down(world, 6, 2)
    for z in places:
        tree(world.grid, 7, z, height=7)
    world.bot.bot_object.set_xyz(0.5, 3, 0.5)
    world.commander.entity.position = Vector(*commander)


@pytest.mark.parametrize("commander", [-3.5, -12.5])
def test_comes_down_from_a_ledge_for_logs_on_the_ground(world, server, commander):
    """There are no trees. From the farther commander it does not see the log any more."""
    fill(world.grid, (-1, 1, -1), (1, 3, 1), "stone")
    server.drop("oak_log", Vector(6.5, 1, 0.5))
    world.bot.bot_object.set_xyz(0.5, 4, 0.5)
    world.commander.entity.position = Vector(commander, 1, 0.5)
    assert bring(world, server, 1).reason is None


def test_many_logs_that_have_fallen_where_it_does_not_go_are_not_gone(world, server):
    tall_trees_below_an_edge(world, (-3.5, 3, 0.5))
    outcome = bring(world, server, 3)
    lying = lying_logs(world)
    assert lying == len(logs_broken(server)) == collecting.MAX_MISSING + 1  # it does not cut more and more of them
    assert f"{lying} logs lie where I cannot get to, or not back" in outcome.detail and "gone" not in outcome.detail
    assert world.bot.bot_object.position.y == 3


def test_says_how_many_are_gone_and_how_many_lie_there(world, server):
    drop, number = server.drop, itertools.count()
    server.drop = lambda *args: next(number) % 3 and drop(*args)
    tall_trees_below_an_edge(world, (-3.5, 3, 0.5))
    outcome = bring(world, server, 3)
    assert lying_logs(world) == 6 and "of the 9 logs that I have cut 3 are gone" in outcome.detail
    assert "6 logs lie where I cannot get to, or not back" in outcome.detail


@pytest.mark.parametrize("commander,held", [(12.5, 0), (28.5, 0), (28.5, 1)])
def test_comes_down_for_many_logs_that_it_has_cut_from_a_ledge(world, server, commander, held):
    """With a stack to put them on it cuts many before it tries to pick them up. It goes back for all of them."""
    if held:
        world.inventory.set_slot(0, 20, stack("oak_log", held))
    tall_trees_below_an_edge(world, (commander, 1, 0.5), (0, 17, 20))
    assert bring(world, server, 21 + held, ticks=12000).reason is None


def test_goes_a_long_way_back(world, server):
    """Longer than what the search looks at. The bot has come so far from one tree to the next."""
    for x, start, end in ((4, -32, 25), (10, -25, 31), (16, -32, 25)):
        fill(world.grid, (x, 1, start), (x, 3, end), "stone")
    for x in (7, 13, 20):
        tree(world.grid, x, 0)
    assert bring(world, server, 12, ticks=8000).reason is None


def test_goes_back_the_way_it_came_when_the_search_is_cut_off(world, server, monkeypatch):
    """The commander is behind a long wall with one gap at its end."""
    fill(world.grid, (4, 1, -32), (4, 3, 18), "stone")
    tree(world.grid, 12, 0)
    monkeypatch.setattr(config, "PATHFIND_MAX_NODES", 5000)
    searches = []

    def cut_off_on_the_way_back(astar):
        searches.append(astar.among)
        if world.commander.entity.position.x < 4 < astar.start.x and astar.among is None and not astar.both_ways:
            monkeypatch.setattr(config, "PATHFIND_MAX_NODES", 100)
        yield from search(astar)
        monkeypatch.setattr(config, "PATHFIND_MAX_NODES", 5000)
    search = AStar.__iter__
    monkeypatch.setattr(AStar, "__iter__", cut_off_on_the_way_back)
    assert bring(world, server, 2).reason is None
    assert any(searches)


# ---- and what else can go wrong

def test_logs_that_hide_each_other_when_there_is_no_room(world, server, chosen):
    fill(world.grid, (2, 1, 0), (4, 3, 0), "oak_log", axis="y")
    fill_inventory(world, stack("oak_log", 63))
    chosen.trees.update({Vector(x, y, 0): blocks.state(find_state("oak_log")) for x in (2, 3, 4) for y in (1, 2, 3)})
    finish(world, server, chosen.dig_one_of({Vector(4, 2, 0): {Vector(0, 1, 0)}}))
    assert len(server.broken) == 1


def test_one_slot_left_and_saplings_on_the_ground(world, server):
    """They can take the slot, so the bot cuts only one log before it has a stack of them."""
    tree(world.grid, 5, 5)
    fill_inventory(world, None)
    held = []
    old = server.break_block

    def break_block(coords, state):
        old(coords, state)
        if state.name in LOGS:
            held.append(Wanted(world, "logs").held())
    server.break_block = break_block
    assert bring(world, server, 4).reason is None
    assert held[:2] == [0, 1]


def test_pushed_away_while_it_digs(world, server):
    tree(world.grid, 6, 0)
    world.chat.process_command_line("bring 1 logs")
    play(world, server, 1000, until=lambda: server.started)
    play(world, server, 5)
    coords = server.started[0]
    world.bot.bot_object.set_xyz(-4.5, 1, 0.5)
    play(world, server, 2)
    assert server.aborted == [coords] and server.started is None
    play(world, server, 1000)
    assert world.bot.jobs.history[-1].reason is None


def test_waits_for_the_commander_also_when_it_cannot_get_to_their_place(world, server):
    fill(world.grid, (-10, 1, 0), (-10, 6, 0), "stone")
    commander = world.commander.entity
    commander.position = Vector(-9.5, 7, 0.5)
    world.inventory.set_slot(0, 20, stack("oak_log", 3))
    world.chat.process_command_line("bring 3 logs")
    play(world, server, 1)
    world.entities.remove([commander.eid])
    play(world, server, 1000)
    assert world.bot.jobs.command is not None
    commander.position = Vector(-3.5, 1, 0.5)
    world.entities.add(commander)
    play(world, server, 300)
    assert world.bot.jobs.history[-1].reason is None and Wanted(world, "logs").held() == 0


def test_finds_a_far_tree_behind_those_it_cannot_get_to(world, server, monkeypatch):
    """The search for the near ones ends sooner than it gets to the far one."""
    monkeypatch.setattr(config, "PATHFIND_MAX_NODES", 600)
    for x, z in ((4, 4), (-6, 5), (5, -6), (-5, -5)):
        fill(world.grid, (x, 1, z), (x, 8, z), "stone")
        fill(world.grid, (x - 1, 9, z - 1), (x + 1, 12, z + 1), "oak_leaves", **LEAVES)
        fill(world.grid, (x, 9, z), (x, 11, z), "oak_log", axis="y")
    tree(world.grid, 28, 0)
    assert bring(world, server, 3).reason is None
    assert {x for x, _, _ in logs_broken(server)} == {28}


@pytest.mark.parametrize("x", [0.5, 0.2, -0.5])
def test_steps_back_from_who_is_too_near(world, server, x):
    world.commander.entity.position = Vector(x, 1, 0.5)
    world.inventory.set_slot(0, 20, stack("oak_log", 9))
    places = []
    old = server.click

    def click(r):
        places.append(world.bot.bot_object.position.distance(world.commander.entity.position))
        old(r)
    server.click = click
    assert bring(world, server, 9).reason is None
    assert all(2 <= distance <= 4 for distance in places[1:])


def test_throws_also_where_it_cannot_step_back(world, server):
    fill(world.grid, (-1, 1, -1), (1, 3, 1), "stone")
    fill(world.grid, (0, 1, 0), (0, 2, 0), "air")
    world.commander.entity.position = Vector(0.5, 1, 0.5)
    world.inventory.set_slot(0, 20, stack("oak_log", 9))
    assert bring(world, server, 9).reason is None


def test_throws_beside_the_commander_when_no_place_is_as_good_as_it_seemed(world, server, monkeypatch):
    """The bot stops a little beside the middle of a block, for which it has counted. It tries each place once."""
    fill(world.grid, (-1, 1, -4), (1, 3, 4), "stone")
    fill(world.grid, (0, 1, -3), (0, 2, 3), "air")
    world.commander.entity.position = Vector(0.5, 1, 0.5)
    world.inventory.set_slot(0, 20, stack("oak_log", 5))
    body, commander = world.bot.bot_object, world.commander.entity
    old, places = collecting.comes_to, []

    def comes_to(grid, eyes, target):
        if eyes == body.position_eyelevel and eyes.distance(commander.position) > 2:
            places.append(grid.standing_on(body.aabb))
            return False
        return old(grid, eyes, target)
    monkeypatch.setattr(collecting, "comes_to", comes_to)
    assert bring(world, server, 5).reason is None
    assert len(set(places)) == 2 and body.position.distance(commander.position) < 1


# ---- the world changes between the decision and the act

def test_log_that_was_replaced_on_the_way(world, server):
    tree(world.grid, 12, 0)
    world.chat.process_command_line("bring 1 oak logs")
    play(world, server, 1000, until=lambda: world.bot.bot_object.x > 3)
    fill(world.grid, (12, 1, 0), (12, 5, 0), "stripped_birch_log", axis="y")
    play(world, server, 3000)
    assert logs_broken(server) == [] and world.bot.jobs.history[-1].reason is Reason.NOT_FOUND


def test_wall_of_the_same_kind_instead_of_the_tree(world, server):
    """Also when it is built so fast that the bot sees no gap between two decisions."""
    tree(world.grid, 12, 0)
    world.chat.process_command_line("bring 1 oak logs")
    play(world, server, 1000, until=lambda: world.bot.bot_object.x > 3)
    fill(world.grid, (12, 1, 0), (12, 5, 0), "air")
    fill(world.grid, (12, 1, -4), (12, 5, 4), "oak_log", axis="z")
    play(world, server, 3000)
    assert logs_broken(server) == [] and world.bot.jobs.history[-1].reason is Reason.NOT_FOUND


@pytest.mark.parametrize("ticks", range(0, 60, 3))
def test_trunk_that_becomes_a_post(world, server, ticks):
    """Somebody takes the tree away and builds the same logs again, without leaves."""
    tree(world.grid, 4, 0)
    world.chat.process_command_line("bring 3 oak logs")
    play(world, server, 1000, until=lambda: server.started)
    play(world, server, ticks)
    before = list(server.broken)
    fill(world.grid, (3, 1, -1), (5, 6, 1), "air")
    fill(world.grid, (4, 1, 0), (4, 5, 0), "oak_log", axis="y")
    play(world, server, 3000)
    assert server.broken == before


def test_goes_to_another_tree_when_one_was_replaced(world, server):
    tree(world.grid, 12, 0)
    tree(world.grid, -14, 0)
    world.chat.process_command_line("bring 1 logs")
    play(world, server, 1000, until=lambda: world.bot.bot_object.x > 3)
    fill(world.grid, (12, 1, 0), (12, 5, 0), "stripped_birch_log", axis="y")
    play(world, server, 3000)
    assert {x for x, _, _ in logs_broken(server)} == {-14} and world.bot.jobs.history[-1].reason is None


def test_block_that_is_replaced_before_it_starts_to_dig(world, server, chosen):
    fill(world.grid, (2, 1, 0), (2, 1, 0), "oak_log", axis="y")
    dig = digging.dig(chosen.job, Vector(2, 1, 0), Vector(2.5, 1.5, 0.5))
    dig.send(None)  # it looks at it
    fill(world.grid, (2, 1, 0), (2, 1, 0), "chest")
    with pytest.raises(Failed) as failure:
        finish(world, server, dig)
    assert failure.value.reason is Reason.MOVED and server.started is None


@pytest.mark.parametrize("block", ["stripped_birch_log", "oak_planks"])
def test_log_that_is_replaced_while_it_digs(world, server, block):
    tree(world.grid, 4, 0)
    world.chat.process_command_line("bring 1 oak logs")
    play(world, server, 1000, until=lambda: server.started)
    coords = server.started[0]
    play(world, server, 5)
    fill(world.grid, (4, 1, 0), (4, 5, 0), block)
    play(world, server, 3)
    assert server.aborted == [coords]
    play(world, server, 3000)
    assert server.broken == []


@pytest.mark.parametrize("change", ["air", "unloaded", "same again"])
def test_tree_that_changes_while_it_is_looked_at(world, server, chosen, monkeypatch, change):
    tree(world.grid, 5, 0)
    fill(world.grid, (6, 4, 0), (7, 4, 0), "oak_log", axis="x")
    monkeypatch.setattr(jobs, "SEARCH_TIME", 0)
    chosen.job.start_tick()
    search = find_trees(chosen.job, chosen.wanted)
    old = collecting.is_near_leaves

    def is_near_leaves(*args):
        result = old(*args)
        if change == "air":
            fill(world.grid, (6, 4, 0), (7, 4, 0), "air")
        elif change == "unloaded":
            world.grid.unload_chunk(0, 0)
        else:
            fill(world.grid, (6, 4, 0), (7, 4, 0), "air")
            fill(world.grid, (6, 4, 0), (7, 4, 0), "oak_log", axis="x")
        return result
    monkeypatch.setattr(collecting, "is_near_leaves", is_near_leaves)
    assert finish(world, server, search)[0] == [] and len(world.grid.watches) == 1


def test_tree_that_goes_while_it_is_looked_at(world, server, chosen, monkeypatch):
    tree(world.grid, 5, 0)
    monkeypatch.setattr(jobs, "SEARCH_TIME", 0)
    chosen.job.start_tick()
    sections = sum(len(chunk.sections) for chunk in world.grid.chunks.values())
    search = find_trees(chosen.job, chosen.wanted)
    for _ in range(sections + 3):
        search.send(None)
    fill(world.grid, (5, 1, 0), (5, 5, 0), "air")
    assert finish(world, server, search)[0] == []


def test_wall_that_comes_before_the_log_while_it_digs(world, server):
    """The official client digs only what it looks at."""
    tree(world.grid, 4, 0)
    world.chat.process_command_line("bring 1 logs")
    play(world, server, 1000, until=lambda: server.started)
    coords = server.started[0]
    x = math.floor(world.bot.bot_object.x) + 1
    assert x < 4
    fill(world.grid, (x, 1, -20), (x, 8, 20), "stone")
    play(world, server, 3)
    assert server.aborted == [coords]
    play(world, server, 200)
    assert server.broken == []


def test_turned_away_before_it_starts_to_dig(world, server, chosen):
    """By the server, in the tick between the look and the first click."""
    fill(world.grid, (2, 1, 0), (2, 1, 0), "oak_log", axis="y")
    dig = digging.dig(chosen.job, Vector(2, 1, 0), Vector(2.5, 1.5, 0.5))
    dig.send(None)  # it looks at it
    world.bot.bot_object.yaw += 180
    with pytest.raises(Failed) as failure:
        finish(world, server, dig)
    assert failure.value.reason is Reason.MOVED and server.started is None


def test_slot_that_fills_while_it_digs(world, server):
    tree(world.grid, 4, 0)
    fill_inventory(world, None)
    world.chat.process_command_line("bring 1 logs")
    play(world, server, 1000, until=lambda: server.started)
    play(world, server, 20)
    world.inventory.set_slot(0, 20, stack("dirt"))
    play(world, server, 1000)
    assert server.broken == [] and server.aborted and world.bot.jobs.history[-1].reason is Reason.REFUSED


def test_moved_onto_the_log_that_it_digs(world, server):
    fill(world.grid, (4, 1, 0), (4, 2, 0), "oak_log", axis="y")
    fill(world.grid, (4, 3, 0), (4, 3, 0), "oak_leaves", **LEAVES)
    world.chat.process_command_line("bring 1 logs")
    play(world, server, 1000, until=lambda: server.started)
    coords = Vector(*server.started[0])
    fill(world.grid, (4, coords.y + 1, 0), (4, 5, 0), "air")
    world.bot.bot_object.set_xyz(4.5, coords.y + 1, 0.5)
    play(world, server, 3)
    assert server.aborted == [coords.tuple] and server.broken == []


@pytest.mark.parametrize("others", [(), ("birch_log",)])
def test_logs_with_a_name_are_another_stack(world, server, others):
    """What falls from a tree does not go to them."""
    tree(world.grid, 5, 5)
    named = stack("oak_log", 62)
    named.changes = {"custom_name": "Beam"}
    fill_inventory(world, named, *map(stack, others))
    outcome = bring(world, server, 65)
    assert outcome.reason is Reason.REFUSED and "no room" in outcome.detail and server.broken == []


# ---- what the grid remembers for others

def test_grid_forgets_what_has_changed(world):
    grid = make_grid()
    x, y, z = (Vector(c, 1, 0) for c in (1, 2, 20))
    with grid.watching() as watched:
        places = {x: 1, y: 2, z: 3}
        watched.append(places)
        grid.change_block(1, 1, 0, find_state("air"))  # it was
        assert set(places) == {x, y, z}
        grid.change_block(1, 1, 0, find_state("stone"))
        assert set(places) == {y, z}
        grid.change_block(1, 1, 0, find_state("air"))
        assert set(places) == {y, z}
        grid.load_chunk(grid.chunks[0, 0])
        assert set(places) == {z}
        grid.unload_chunk(1, 0)
        assert not places
    assert grid.watches == []


def test_nothing_is_watched_after_the_job(world, server):
    tree(world.grid, 5, 5)
    bring(world, server, 2)
    assert world.grid.watches == []
    tree(world.grid, -12, 5)
    world.chat.process_command_line("bring 2 logs")
    play(world, server, 30)
    assert world.grid.watches
    world.chat.process_command_line("stop")
    play(world, server, 3)
    world.bot.jobs.step()
    assert world.grid.watches == []


# ---- what others have, and what does not come

def test_item_frames_are_no_drops(world, server):
    for i in range(6):
        frame = Entity(900 + i, gamedata.ENTITIES.index("item_frame"), Vector(-3.5 + i, 2.5, -3.97))
        frame.data["item"] = stack("oak_log")
        world.entities.add(frame)
    tree(world.grid, 5, 5)
    assert bring(world, server, 3).reason is None


@pytest.mark.parametrize("block,where", [
    ("oak_wall_sign", (6, 2, 0)), ("ladder", (6, 2, 0)), ("wall_torch", (6, 2, 0)), ("redstone_wall_torch", (6, 2, 0)),
    ("stone_button", (6, 2, 0)), ("lever", (6, 2, 0)), ("tripwire_hook", (6, 2, 0)), ("lantern", (6, 2, 0)),
    ("cocoa", (6, 2, 0)), ("vine", (6, 2, 0)), ("torch", (6, 2, 0))])
def test_what_a_player_has_put_on_a_log(world, server, block, where):
    """A lantern or a torch beside it stands on something else. Cocoa and vines grow there."""
    tree(world.grid, 5, 0)
    fill(world.grid, where, where, block)
    bring(world, server, 5)
    is_held = block not in ("lantern", "cocoa", "vine", "torch")
    assert server.broken and ((5, 2, 0) not in logs_broken(server)) == is_held


@pytest.mark.parametrize("block,dy,is_held", [
    ("torch", 1, True), ("oak_sign", 1, True), ("rail", 1, True), ("snow", 1, False), ("moss_carpet", 1, False),
    ("lantern", -1, True), ("oak_hanging_sign", -1, True), ("torch", -1, False), ("iron_chain", -1, True)])
def test_what_stands_on_a_log_or_hangs_below(world, chosen, block, dy, is_held):
    fill(world.grid, (5, 3, 0), (5, 3, 0), "oak_log", axis="x")
    fill(world.grid, (5, 3 + dy, 0), (5, 3 + dy, 0), block)
    assert holds_something(world, Vector(5, 3, 0)) == is_held


@pytest.mark.parametrize("name,position,side,is_held", [
    ("item_frame", (6, 2, 0), 5, True), ("item_frame", (6, 2, 0), 3, False), ("item_frame", (4, 2, 0), 4, True),
    ("glow_item_frame", (5, 2, -1), 2, True), ("glow_item_frame", (5, 2, 1), 3, True),
    ("item_frame", (5, 3, 0), 1, True), ("item_frame", (5, 1, 0), 0, True),
    ("item_frame", (6, 3, 0), 5, False), ("painting", (6, 4, 2), 5, True),
    ("painting", (6, 5, 0), 5, False), ("painting", (6, 2, 0), 3, False), ("cow", (6, 2, 0), 5, False)])
def test_frames_and_paintings_on_a_log(world, chosen, name, position, side, is_held):
    """In a real message the position is that of the block with the frame, and the side is a number."""
    tree(world.grid, 5, 0)
    world.updates.packet("add_entity", {
        "eid": 900, "uuid": 0, "etype": gamedata.ENTITIES.index(name), "position": Vector(*map(float, position)),
        "velocity": Vector(0, 0, 0), "pitch": 0.0, "yaw": 0.0, "head_yaw": 0.0, "extra": side})
    assert holds_something(world, Vector(5, 2, 0)) == is_held


def forest(world):
    for x, z in itertools.product(range(-24, 25, 8), repeat=2):
        if (x, z) != (0, 0):
            tree(world.grid, x, z)


@pytest.mark.parametrize("held", [0, 20])
def test_stops_when_logs_give_nothing(world, server, held):
    server.drop = lambda *args: None
    if held:
        world.inventory.set_slot(0, 20, stack("oak_log", held))
    forest(world)
    outcome = bring(world, server, held + 1, ticks=20000)
    assert outcome.reason is Reason.REFUSED and f"I have {held}," in outcome.detail and "9 are gone" in outcome.detail
    assert len(logs_broken(server)) == 9


def test_goes_on_when_only_some_logs_are_gone(world, server):
    drop, number = server.drop, itertools.count()
    server.drop = lambda *args: next(number) % 3 and drop(*args)
    forest(world)
    assert bring(world, server, 40, ticks=40000).reason is None


@pytest.mark.parametrize("n", [4, 5, 8])
def test_logs_where_it_cannot_get(world, server, n):
    fill(world.grid, (3, 1, 3), (9, 4, 12), "stone")
    for x, z in list(itertools.product((4, 6, 8), (4, 7, 10)))[:n]:
        server.drop("oak_log", Vector(x + .5, 5, z + .5))
    tree(world.grid, -6, -5)
    assert bring(world, server, 3).reason is None


# ---- the way back and the end

@pytest.mark.parametrize("ticks", [3, 25])
def test_way_back_that_is_closed_for_a_moment(world, server, ticks):
    commander, body = world.commander.entity, world.bot.bot_object
    tree(world.grid, 14, 0)
    world.chat.process_command_line("bring 2 logs")
    play(world, server, 3000, until=lambda: Wanted(world, "logs").held() == 1)
    world.entities.remove([commander.eid])
    play(world, server, 3000, until=lambda: Wanted(world, "logs").held() == 2)
    start = body.x
    play(world, server, 300, until=lambda: body.x < start - 3)
    x = math.floor(body.x) - 1
    fill(world.grid, (x, 1, -40), (x, 4, 40), "stone")
    play(world, server, ticks)
    fill(world.grid, (x, 1, -40), (x, 4, 40), "air")
    play(world, server, 1000, until=lambda: body.x < 4)
    assert body.x < 4
    world.entities.add(commander)
    play(world, server, 1500)
    assert world.bot.jobs.history[-1].reason is None


@pytest.mark.parametrize("view", [2, 3])
def test_way_back_to_where_it_does_not_see(world, server, view):
    """The server sends only what is near the bot, the commander too."""
    whole, grid, commander, body = make_grid(radius=8), world.grid, world.commander.entity, world.bot.bot_object
    for x in (30, 60, 90):
        tree(whole, x, 0)
    grid.chunks.clear()

    def send():
        cx, cz = int(body.x // 16), int(body.z // 16)
        for (x, z), chunk in whole.chunks.items():
            is_near = max(abs(x - cx), abs(z - cz)) <= view
            if is_near and (x, z) not in grid.chunks:
                grid.load_chunk(chunk)
            elif not is_near:
                grid.unload_chunk(x, z)
        if (commander.position - body.position).size > view * 16:
            world.entities.remove([commander.eid])
        elif not world.commander.in_game:
            world.entities.add(commander)
    tick = server.tick
    server.tick = lambda: (tick(), send())
    send()
    world.chat.process_command_line("bring 12 logs")
    play(world, server, 12000)
    assert body.x < 10 and world.bot.jobs.history[-1].reason is None


def test_way_back_that_stays_closed(world, server):
    """It waits where it is, not longer than the commander is worth it."""
    tree(world.grid, 14, 0)
    world.chat.process_command_line("bring 1 logs")
    play(world, server, 3000, until=lambda: Wanted(world, "logs").held() == 1)
    world.entities.remove([world.commander.entity.eid])
    fill(world.grid, (6, 1, -40), (6, 4, 40), "stone")
    play(world, server, 4000)
    outcome = world.bot.jobs.history[-1]
    assert outcome.reason is Reason.NOT_FOUND and "I have 1 logs but cannot see" in outcome.detail


def test_says_what_it_has_and_what_it_has_thrown(world, server):
    world.inventory.set_slot(0, 20, stack("oak_log", 40))
    world.chat.process_command_line("bring 16 logs")
    play(world, server, 200, until=lambda: world.bot.jobs.command.given and not world.bot.jobs.command.unconfirmed)
    world.commander.entity.position = Vector(-3.5, 9, 0.5)
    play(world, server, 1000)
    detail = world.bot.jobs.history[-1].detail
    assert "may be missing" not in detail
    assert "I have 32 logs but cannot get to" in detail and "I have thrown 8 logs" in detail


def test_says_what_may_be_missing_also_after_another_failure(world, server):
    world.inventory.set_slot(0, 20, stack("oak_log", 20))
    server.accepts = 0
    world.chat.process_command_line("bring 16 logs")
    play(world, server, 200, until=lambda: world.bot.jobs.command.given)
    play(world, server, 1)
    world.commander.entity.position = Vector(-3.5, 9, 0.5)
    play(world, server, 1000)
    detail = world.bot.jobs.history[-1].detail
    assert "I have 20 logs but cannot get to" in detail and "8 logs may be missing" in detail
    assert "I have thrown 0" not in detail and "I have thrown 8" not in detail

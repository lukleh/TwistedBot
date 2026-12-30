"""Throwing exactly as many as was asked for, with a server that has its own inventory and answers later.

The order inside a tick is that of ServerPlayer: first it sends the slots that have changed, then it lets the player
pick up, then it does what the client has sent. What is picked up goes first where the same item is in the bottom row.
"""

import itertools
import random
from collections import Counter
from types import SimpleNamespace

import pytest
from builder import fill, make_grid
from fakes import stack, tags

from twistedbot import gamedata, packets, utils, wire
from twistedbot.collecting import comes_to, thrown_distance
from twistedbot.entities import Entity
from twistedbot.jobs import Reason
from twistedbot.utils import Vector

ORDER = [*range(36, 45), *range(9, 36)]
ITEM_FIELD = gamedata.ENTITY_FIELDS[gamedata.ENTITIES.index("item")].index("item")


class LateServer:
    def __init__(self, world, slots, latency=0, seed=0):
        self.world = world
        world.dimension.grid = world.sign_waypoints.grid = make_grid(radius=1)
        world.protocol.tags = tags()
        world.bot.eid = 7
        world.bot.bot_object.set_xyz(0.5, 1, 0.5)
        world.bot.bot_object.on_ground = True
        world.commander.entity.position = Vector(-1.5, 1, 0.5)
        self.latency = latency
        self.random = random.Random(seed)
        self.slots = [None] * 46
        for slot, item in slots.items():
            self.slots[slot] = item
        self.cursor = None
        self.known = list(self.slots)
        world.inventory.set_slots(0, list(self.slots), None)
        self.state = 5  # grows with everything that the server sends about the window
        self.now, self.seen = 0, 0
        self.to_server, self.to_bot = [], []
        self.lying = {}  # tick when it can be picked up: name and count
        self.gifts = {}  # tick: slot and name of one that comes there
        self.thrown = Counter()
        self.allows = lambda: True
        self.on_cursor = {}  # tick: what somebody puts there
        self.flying = []  # what was thrown: entity, tick when it can be picked up
        self.got = self.taken_back = 0  # by the commander, by the bot
        self.strays = {}  # which of the thrown ones do not get to the commander, and where they lie
        self.pick_up_delay = 5

    def tick(self):
        self.now += 1
        self.world.bot.jobs.step()
        self.world.entities.thrown.on_tick()
        self.world.game_ticks += 1
        sent, self.seen = self.world.protocol.sent[self.seen:], len(self.world.protocol.sent)
        self.to_server += [(self.arrival(self.to_server), body) for name, body in sent if name == "container_click"]
        self.send_changes()
        if self.now in self.lying:
            self.pick_up(*self.lying.pop(self.now))
        if self.now in self.gifts:
            slot, name = self.gifts.pop(self.now)
            self.slots[slot] = stack(name, self.slots[slot].count + 1 if self.slots[slot] else 1)
        if self.now in self.on_cursor:
            self.cursor = self.on_cursor.pop(self.now)
            self.send("set_cursor_item", itemstack=self.cursor)
        while self.to_server and self.to_server[0][0] <= self.now:
            self.click(wire.Reader(self.to_server.pop(0)[1]))
        self.pick_up_thrown()
        while self.to_bot and self.to_bot[0][0] <= self.now:
            _, name, fields = self.to_bot.pop(0)
            self.world.updates.packet(name, fields)

    def arrival(self, queue):
        """What is sent together does not have to come in the same tick, but it keeps the order."""
        return max([self.now + self.latency + (self.random.random() < 0.1), *(when for when, *_ in queue[-1:])])

    def send(self, name, **fields):
        self.to_bot.append((self.arrival(self.to_bot), name, fields))

    def send_changes(self):
        for slot, item in enumerate(self.slots):
            if item is not self.known[slot]:
                self.state += 1
                self.send("container_set_slot", window_id=0, state_id=self.state, slot=slot, itemstack=item)
        self.known = list(self.slots)

    def pick_up(self, name, count):
        eid = 1000 + self.now
        entity = Entity(eid, gamedata.ENTITIES.index("item"), Vector(0.5, 1, 0.5))
        entity.data["item"] = stack(name, count)
        self.world.entities.add(entity)
        self.send("take_item_entity", eid=eid, taker=7, count=count)
        for slot in ORDER:
            item = self.slots[slot]
            if count and item and item.name == name and item.count < 64:
                added = min(count, 64 - item.count)
                self.slots[slot], count = stack(name, item.count + added), count - added
        if count:
            self.slots[next(slot for slot in ORDER if self.slots[slot] is None)] = stack(name, count)

    def pick_up_thrown(self):
        for flying in list(self.flying):
            entity, ready = flying
            for player in (self.world.commander.entity, self.world.bot.bot_object) if self.now >= ready else ():
                way = player.position - entity.position if player is not None else Vector(9, 9, 9)
                if max(abs(way.x), abs(way.z)) < 1.425 and abs(way.y) < 2:
                    self.flying.remove(flying)
                    self.take(entity, player is self.world.commander.entity)
                    break

    def take(self, entity, is_commander):
        self.got += is_commander
        self.taken_back += not is_commander
        if not is_commander:
            slot = next(slot for slot in ORDER if self.slots[slot] is None or self.slots[slot].name == entity.kind
                        and self.slots[slot].count < 64)
            self.slots[slot] = stack(entity.kind, self.slots[slot].count + 1 if self.slots[slot] else 1)
        self.send("take_item_entity", eid=entity.eid, taker=5 if is_commander else 7, count=1)
        self.send("remove_entities", eids=[entity.eid])

    def fly(self, name):
        """From the hand of the bot to the feet of the commander."""
        body, number = self.world.bot.bot_object, self.thrown.total()
        look = utils.yaw_pitch_to_vector(body.yaw, 0)
        way = thrown_distance(round(body.pitch), round(body.position_eyelevel.y - 1.3, 1))
        hand = body.position_eyelevel.offset(dy=-0.3)
        entity = Entity(5000 + number, gamedata.ENTITIES.index("item"), body.position + Vector(look.x * way, 0,
                                                                                              look.z * way))
        entity.kind = name
        if number in self.strays:
            entity.position = self.strays[number]
        elif (commander := self.world.commander.entity) is not None:
            entity.position = Vector(entity.position.x, commander.position.y, entity.position.z)
        self.flying.append((entity, self.now + self.pick_up_delay))
        self.send("add_entity", eid=entity.eid, uuid=number, etype=entity.etype, position=hand,
                  velocity=Vector(0, 0, 0), yaw=0, pitch=0, head_yaw=0, extra=0)
        self.send("set_entity_data", eid=entity.eid, data={ITEM_FIELD: stack(name)})
        self.send("entity_position_sync", eid=entity.eid, position=entity.position, yaw=0, pitch=0, head_yaw=0)

    def click(self, r):
        _, state, slot, button, mode = r.varint(), r.varint(), r.i16(), r.i8(), r.varint()
        if (slot, mode) == (-999, 0):
            if self.cursor:
                self.thrown[self.cursor.name] += self.cursor.count
            self.cursor = None
        elif mode == 0:
            self.slots[slot], self.cursor = self.cursor, self.slots[slot]
        elif mode == 2:
            other = 36 + button
            self.slots[slot], self.slots[other] = self.slots[other], self.slots[slot]
        elif mode == 4 and self.slots[slot] and not self.cursor and self.allows():
            item = self.slots[slot]
            self.thrown[item.name] += 1
            self.fly(item.name)
            self.slots[slot] = stack(item.name, item.count - 1) if item.count > 1 else None
        if state == self.state:
            self.send_changes()
        else:
            self.known = list(self.slots)
            self.state += 1
            self.send("container_set_content", window_id=0, state_id=self.state, slots=list(self.slots),
                      carried=self.cursor)

    def count(self, name):
        return sum(item.count for item in self.slots if item and item.name == name)

    def clicks(self):
        """That throw something."""
        bodies = [wire.Reader(body) for name, body in self.world.protocol.sent if name == "container_click"]
        return sum((r.varint(), r.varint(), r.i16(), r.i8(), r.varint())[-1] == 4 for r in bodies)

    def run(self, ticks=3000):
        for _ in range(ticks):
            self.tick()
            if self.world.bot.jobs.command is None:
                return [o for o in self.world.bot.jobs.history if o.skill == "bring"][-1]
        raise AssertionError("it has not ended")

    def bring(self, count, what="logs"):
        self.world.bot.jobs.order("bring", what=what, count=count)
        return self.run()


@pytest.mark.parametrize("latency", range(5))
@pytest.mark.parametrize("ready", range(1, 14))
@pytest.mark.parametrize("slots,picked,count", [
    ({20: 8, 40: 20}, 8, 16),  # it goes to another slot than that from which the bot throws
    ({20: 30}, 1, 20),
    ({20: 5}, 64, 5),
])
def test_picks_up_while_it_throws(world, latency, ready, slots, picked, count):
    server = LateServer(world, {slot: stack("oak_log", n) for slot, n in slots.items()}, latency, seed=ready)
    server.lying[ready] = "oak_log", picked
    outcome = server.bring(count)
    assert (outcome.reason, server.thrown) == (None, {"oak_log": count})


@pytest.mark.parametrize("seed", range(150))
def test_random(world, seed):
    """What it says is true: done means that it has thrown all, and never more."""
    r = random.Random(seed)
    slots = {slot: stack(r.choice(["oak_log", "birch_log", "dirt"]), r.randint(1, 64)) for slot in r.sample(ORDER, 12)}
    server = LateServer(world, slots, r.randint(0, 6), seed)
    for _ in range(r.randint(0, 6)):
        server.lying[r.randint(1, 60)] = r.choice(["oak_log", "birch_log", "dirt"]), r.randint(1, 20)
    for _ in range(r.randint(0, 2)):
        free = [slot for slot in ORDER if slot not in slots]
        server.gifts[r.randint(1, 40)] = r.choice(free), r.choice(["oak_log", "birch_log"])
    if r.random() < 0.3:
        server.allows = lambda: r.random() < 0.7
    have = sum(item.count for item in slots.values() if item.name != "dirt")
    if not have:
        return
    count = r.randint(1, have)
    restart_at = r.randint(1, 40) if r.random() < 0.4 else None
    world.bot.jobs.order("bring", what="logs", count=count)
    for _ in range(40):
        server.tick()
        if server.now == restart_at:
            world.bot.jobs.restart()
        if world.bot.jobs.command is None:
            break
    outcome = server.run() if world.bot.jobs.command else world.bot.jobs.history[-1 - (
        world.bot.jobs.history[-1].skill != "bring")]
    for _ in range(20):
        server.tick()
    assert server.thrown["dirt"] == 0 and server.thrown.total() <= count
    if outcome.reason is None:
        assert server.thrown.total() == count
    else:
        assert outcome.reason is Reason.REFUSED


@pytest.mark.parametrize("latency", range(5))
@pytest.mark.parametrize("ready", range(1, 25))
@pytest.mark.parametrize("slot", [20, 21])
def test_somebody_gives_it_more_while_it_throws(world, latency, ready, slot):
    """The server does not say where that has come from, so it looks as if a throw was refused. None is repeated. Then
    it says that the commander has got them all."""
    server = LateServer(world, {20: stack("oak_log", 32)}, latency, seed=ready)
    server.gifts[ready] = slot, "oak_log"
    outcome = server.bring(20)
    assert server.thrown == {"oak_log": 20} and server.got == 20
    assert outcome.reason is None, outcome


@pytest.mark.parametrize("latency", range(4))
@pytest.mark.parametrize("ready", range(1, 25))
def test_something_comes_on_the_cursor(world, latency, ready):
    server = LateServer(world, {20: stack("oak_log", 20)}, latency, seed=ready)
    server.on_cursor[ready] = stack("oak_log", 12)
    outcome = server.bring(9)
    assert server.thrown["oak_log"] <= 9
    assert server.thrown["oak_log"] == 9 or outcome.reason is Reason.REFUSED and "may be missing" in outcome.detail


@pytest.mark.parametrize("ticks", range(1, 12))
@pytest.mark.parametrize("what", ["on the cursor", "in the slot"])
def test_what_the_bot_knows_before_it_throws_does_not_confuse_it(world, ticks, what):
    server = LateServer(world, {20: stack("oak_log", 20)})
    server.random = SimpleNamespace(random=lambda: 1)  # everything comes in time
    world.bot.jobs.order("bring", what="logs", count=1)
    for _ in range(ticks):
        server.tick()
    if what == "on the cursor":
        server.cursor = world.inventory.cursor_item = stack("oak_log", 12)
    else:
        server.slots[20] = world.inventory.slots[20] = stack("oak_log", server.slots[20].count + 1)
        server.known = list(server.slots)
    if world.bot.jobs.command is not None:
        assert server.run().reason is None
    assert server.thrown == {"oak_log": 1}


@pytest.mark.parametrize("latency", range(4))
@pytest.mark.parametrize("ready", range(1, 16))
@pytest.mark.parametrize("count", [1, 2])
def test_as_many_come_as_it_throws(world, latency, ready, count):
    """It looks as if nothing was thrown. The bot does not know better, so it must not say that the server refused."""
    server = LateServer(world, {20: stack("oak_log", 20)}, latency, seed=ready)
    for i in range(count):
        server.gifts[ready + i] = 20, "oak_log"
    outcome = server.bring(count)
    assert server.thrown == {"oak_log": count}
    assert outcome.reason is None, outcome


@pytest.mark.parametrize("ticks", range(1, 12))
@pytest.mark.parametrize("change", ["place", "look"])
def test_bot_is_moved_while_it_aims(world, ticks, change):
    """It looks the other way then, and has to aim again before it throws."""
    server = LateServer(world, {20: stack("oak_log", 8)})
    body = world.bot.bot_object
    aimed = []

    def throw_one(slot):
        aimed.append((body.position.x < -1.5, round(body.yaw) % 360))
        throw(slot)
    throw, world.inventory.throw_one = world.inventory.throw_one, throw_one
    world.bot.jobs.order("bring", what="logs", count=8)
    for _ in range(ticks):
        server.tick()
    if not aimed:
        if change == "place":
            body.set_xyz(-4.5, 1, 0.5)
        body.yaw = 90.0 if change == "place" else -90.0
    assert server.run().reason is None
    assert set(aimed) <= {(False, 90), (True, 270)}  # towards the commander at x -1.5


@pytest.mark.parametrize("latency", [0, 2])
@pytest.mark.parametrize("ticks", range(1, 12))
@pytest.mark.parametrize("change", ["leaves", "moves"])
def test_commander_who_goes_before_it_throws(world, latency, ticks, change):
    server = LateServer(world, {20: stack("oak_log", 8)}, latency)
    commander = world.commander.entity
    world.bot.jobs.order("bring", what="logs", count=8)
    for _ in range(ticks):
        server.tick()
    sent = server.clicks()
    if change == "leaves":
        world.entities.remove([commander.eid])
    else:
        commander.position = Vector(-12.5, 1, 0.5)
    for _ in range(10):
        server.tick()
    assert server.clicks() == sent


def test_commander_who_never_stands_still(world):
    server = LateServer(world, {20: stack("oak_log", 8)}, latency=2)
    commander = world.commander.entity
    old = server.tick

    def tick():
        commander.position = Vector(2.5 if commander.position.x < 0 else -1.5, 1, 0.5)
        old()
    server.tick = tick
    outcome = server.bring(8)
    assert outcome.reason is Reason.NO_PATH and not server.thrown


def test_restart_with_clicks_on_the_way(world):
    """Nobody knows whether the server has done them. The bot says so, and does not throw them again."""
    server = LateServer(world, {20: stack("oak_log", 8)}, latency=3)
    world.bot.jobs.order("bring", what="logs", count=8)
    while world.bot.jobs.command.given == 0:
        server.tick()
    server.to_server.clear()
    world.bot.jobs.restart()
    outcome = server.run()
    assert outcome.reason is Reason.REFUSED and outcome.detail.startswith("8 logs may be missing")
    assert not server.thrown


def test_what_is_on_the_cursor_stays(world):
    server = LateServer(world, {20: stack("oak_log", 10)}, latency=1)
    server.cursor = stack("oak_log", 20)
    assert server.bring(3).reason is None
    assert server.thrown == {"oak_log": 3} and server.cursor is None


def test_no_room_for_what_is_on_the_cursor(world):
    server = LateServer(world, {slot: stack("oak_log", 64) for slot in range(9, 45)})
    server.cursor = stack("oak_log", 20)
    outcome = server.bring(3)
    assert outcome.reason is Reason.REFUSED and not server.thrown


def test_click_of_the_job_before_is_on_the_way(world):
    """The axe comes to the slot with the logs, but the bot does not know it yet."""
    row = {slot: stack("dirt", 64) for slot in range(37, 45)}
    server = LateServer(world, {**row, 36: stack("oak_log", 5), 20: stack("iron_axe")}, latency=3)
    world.bot.jobs.order("hold item", item_name="iron_axe")
    server.tick()
    assert server.bring(3).reason is None
    assert server.thrown == {"oak_log": 3}


def test_answer_to_the_job_before(world):
    """It tells what the bot had before the axe came to the slot with the logs."""
    row = {slot: stack("dirt", 64) for slot in range(37, 45)}
    server = LateServer(world, {**row, 36: stack("oak_log", 5), 20: stack("iron_axe")}, latency=3)
    world.bot.jobs.order("bring", what="logs", count=3)
    server.tick()
    world.bot.jobs.order("hold item", item_name="iron_axe")
    server.tick()
    assert server.bring(3).reason is None
    assert server.thrown == {"oak_log": 3}


def test_clicks_of_the_dead_have_no_answer(world):
    server = LateServer(world, {20: stack("oak_log", 5)})
    world.inventory.drop_slot(21)
    server.seen = len(world.protocol.sent)
    world.updates.new_dimension = lambda *args: None
    world.updates.on_respawn(0, "minecraft:overworld", 0, True, True)
    assert server.bring(3).reason is None and server.thrown == {"oak_log": 3}


def test_server_that_does_not_answer(world):
    server = LateServer(world, {20: stack("oak_log", 5)})
    server.click = lambda r: None
    outcome = server.bring(3)
    assert outcome.reason is Reason.REFUSED and world.inventory.unanswered == 0


def test_question_does_nothing_else():
    """Mode 3 copies an item for those in creative, but outside of the window there is none."""
    r = wire.Reader(packets.container_click(0, 1 << 15, -999, 0, 3))
    assert [r.varint(), r.varint(), r.i16(), r.i8(), r.varint()] == [0, 32768, -999, 0, 3]


class Ground(LateServer):
    """Where the commander walks away. The bot really moves, and things can be picked up after 40 ticks."""
    def __init__(self, world, slots, latency, walks_at=10 ** 6, speed=0):
        super().__init__(world, slots, latency)
        self.walks_at, self.speed = walks_at, speed
        self.pick_up_delay = 40
        world.bot.location_received = True
        self.step, world.bot.jobs.step = world.bot.jobs.step, lambda: None

    def tick(self):
        bot, commander = self.world.bot, self.world.commander.entity
        bot.jobs.step = self.step  # the job moves the bot, so it belongs into its tick
        bot.tick()
        bot.jobs.step = lambda: None
        if self.now >= self.walks_at and commander.position.x > -10:
            commander.position = commander.position.offset(dx=-self.speed)
        super().tick()


@pytest.mark.parametrize("speed", [0, .1, .2])
@pytest.mark.parametrize("walks_at", [10, 20, 30, 45])
@pytest.mark.parametrize("latency", [1, 2, 3, 4])
def test_commander_who_walks_away(world, latency, walks_at, speed):
    """It never throws more than they wanted, and what it says is true, also when it picks up its own ones."""
    server = Ground(world, {20: stack("oak_log", 40)}, latency, walks_at, speed)
    world.bot.jobs.order("bring", what="logs", count=32)
    order = world.bot.jobs.command
    outcome = server.run()
    assert server.thrown["oak_log"] == order.given <= 32
    assert order.thrown.delivered() == server.got
    if outcome.reason is None:
        assert server.got == 32 and server.count("oak_log") == 8
    else:
        assert speed and server.got < 32
        if server.taken_back:
            assert f"picked up {server.taken_back} logs again" in outcome.detail
        if server.flying:
            assert "they lie at" in outcome.detail


def test_does_not_throw_again_what_others_have_given(world):
    """A log that the bot picks up while it throws was not thrown by it."""
    server = LateServer(world, {20: stack("oak_log", 40)})
    server.lying = {tick: ("oak_log", 1) for tick in range(5, 40, 5)}
    assert server.bring(32).reason is None and server.thrown == {"oak_log": 32}


# ---- where it lands

EYES = Vector(0.5, 2.62, 0.5)


@pytest.mark.parametrize("boxes,target,lands", [
    ([], (3.5, 1, 0.5), True),
    ([], (2.6, 1, 3.1), True),
    ([((2, 1, -3), (9, 1, 3))], (3.5, 2, 0.5), True),  # one step up
    ([((2, 1, -3), (9, 1, 3)), ((3, 2, -3), (9, 2, 3))], (3.9, 3, 0.5), False),  # it falls down before the steps
    ([((2, 1, -3), (2, 3, 3))], (3.5, 1, 0.5), False),  # a wall
    ([((2, 1, -3), (2, 1, 3))], (3.5, 1, 0.5), False),  # some fly over a low one, others hit it
])
def test_where_a_thrown_log_comes(boxes, target, lands):
    grid = make_grid([(*box, "stone") for box in boxes], radius=1)
    assert comes_to(grid, EYES, Vector(*target)) == lands


@pytest.mark.parametrize("depth", [1, 2, 5])
def test_thrown_log_that_falls_from_an_edge(depth):
    """The commander stands on a small platform, everything around it is lower. On a single post not all would stay."""
    grid = make_grid(radius=1)
    fill(grid, (2, -8, -4), (6, 0, 5), "air")
    fill(grid, (2, -8, -4), (6, -depth, 5), "stone")
    commander = Vector(3.5, 1, 0.5)
    assert not comes_to(grid, EYES, commander)
    fill(grid, (3, 0, 0), (3, 0, 0), "stone")
    assert not comes_to(grid, EYES, commander)
    fill(grid, (2, 0, -1), (4, 0, 1), "stone")
    assert comes_to(grid, EYES, commander)


def test_goes_up_to_the_commander_when_the_logs_would_fall_down(world):
    """As in a real forest: the commander stands two steps higher, with a hole before the steps."""
    server = LateServer(world, {20: stack("oak_log", 20)})
    grid, body = world.grid, world.bot.bot_object
    fill(grid, (-9, 1, -6), (-2, 1, 6), "stone")
    fill(grid, (-9, 2, -6), (-3, 2, 6), "stone")
    fill(grid, (-1, 0, -6), (-1, 0, -1), "air")
    fill(grid, (-1, 0, 1), (-1, 0, 6), "air")
    commander = world.commander.entity
    commander.position = Vector(-2.9, 3, 0.5)
    world.bot.location_received = True
    step, world.bot.jobs.step = world.bot.jobs.step, lambda: None
    places, throw = [], world.inventory.throw_one

    def throw_one(slot):
        places.append(comes_to(grid, body.position_eyelevel, commander.position))
        throw(slot)
    world.inventory.throw_one = throw_one
    old = server.tick

    def tick():
        world.bot.jobs.step = step
        world.bot.tick()
        world.bot.jobs.step = lambda: None
        old()
    server.tick = tick
    assert not comes_to(grid, body.position_eyelevel, commander.position)
    assert server.bring(9).reason is None
    assert server.thrown == {"oak_log": 9} and all(places) and body.y > 1.5


@pytest.mark.parametrize("latency", [0, 2])
@pytest.mark.parametrize("strays", [[1], [5], [2, 3, 9]])
def test_says_where_the_others_lie(world, strays, latency):
    server = LateServer(world, {20: stack("oak_log", 20)}, latency)
    server.strays = {n: Vector(3.5, 1, 4.5) for n in strays}
    outcome = server.bring(9)
    assert outcome.reason is Reason.REFUSED
    assert outcome.detail == f"{len(strays)} logs did not get to you, they lie at <3 1 4>"
    assert (server.thrown["oak_log"], server.got) == (9, 9 - len(strays))


def test_says_when_a_log_has_gone(world):
    """In lava, for example."""
    server = LateServer(world, {20: stack("oak_log", 9)}, 1)
    server.strays = {3: Vector(9.5, 1, 5.5)}
    old = server.tick

    def tick():
        old()
        for flying in server.flying:
            if flying[0].eid == 5003:
                server.flying.remove(flying)
                server.send("remove_entities", eids=[5003])
                break
    server.tick = tick
    outcome = server.bring(9)
    assert outcome.detail == "1 logs may not have got to you, I do not know where they are" and server.got == 8


def lie(world, eid, count, is_thrown, name="oak_log"):
    entity = Entity(eid, gamedata.ENTITIES.index("item"), Vector(5 + eid / 10, 1, 5))
    entity.data["item"] = stack(name, count)
    world.entities.thrown.hands = (lambda: [entity.position]) if is_thrown else None
    world.entities.add(entity)
    world.entities.thrown.hands = None
    return entity


def grow(world, eid, count, name="oak_log"):
    world.updates.packet("set_entity_data", {"eid": eid, "data": {ITEM_FIELD: stack(name, count)}})


@pytest.mark.parametrize("who", ["commander", "bot", "nobody"])
@pytest.mark.parametrize("others", [0, 1, 3])
def test_thrown_logs_that_become_one_stack(world, others, who):
    """Three come together, perhaps with others that were there before. Only the three count."""
    LateServer(world, {})
    entities, thrown = world.entities, world.entities.thrown
    last = lie(world, 1, others or 1, is_thrown=not others)
    for number in range(3 if others else 2):
        lie(world, 2 + number, 1, is_thrown=True)
        world.updates.packet("remove_entities", {"eids": [2 + number]})
        assert thrown.gone
        grow(world, 1, (others or 1) + number + 1)
        assert not thrown.gone
    assert thrown.still_lying(entities) == [(last.position, 3)] and thrown.delivered() == 0
    if who != "nobody":
        taker = world.commander.entity.eid if who == "commander" else world.bot.eid
        world.updates.packet("take_item_entity", {"eid": 1, "taker": taker, "count": 3 + others})
        world.updates.packet("remove_entities", {"eids": [1]})
        assert thrown.still_lying(entities) == [] and thrown.delivered() == 3 * (who == "commander")
        assert thrown.taken == {who: 3}


def test_stack_that_grows_by_less_is_not_the_one(world):
    LateServer(world, {})
    lie(world, 1, 4, is_thrown=False)
    thrown = world.entities.thrown
    thrown.lying[lie(world, 2, 3, is_thrown=True)] = 3
    world.updates.packet("remove_entities", {"eids": [2]})
    grow(world, 1, 5)
    assert thrown.gone and not thrown.still_lying(world.entities)


@pytest.mark.parametrize("latency", [0, 2])
def test_is_moved_before_the_server_throws(world, latency):
    """The log appears where the bot is then. It gets to know the new place first."""
    server = LateServer(world, {20: stack("oak_log", 3)}, latency)
    server.strays = {1: Vector(9.5, 1, 9.5)}
    old = server.fly

    def fly(name):
        world.bot.bot_object.set_xyz(8.5, 1, 7.5)
        old(name)
    server.fly = fly
    assert server.bring(1).detail == "1 logs did not get to you, they lie at <9 1 9>"


def test_does_not_say_that_logs_of_another_world_lie_there(world):
    """After it has died or come back the server sends everything again, with other numbers."""
    LateServer(world, {})
    thrown = world.entities.thrown
    lie(world, 1, 1, is_thrown=True)
    assert thrown.still_lying(world.entities)
    world.entities.entities.clear()
    lie(world, 1, 1, is_thrown=False)
    assert not thrown.still_lying(world.entities)


def test_waits_for_what_has_just_become_a_part_of_a_stack(world):
    """The last log goes away in one packet, the stack grows in one of the next, then the commander takes it."""
    server = LateServer(world, {20: stack("oak_log", 1)})
    server.pick_up_delay = 10 ** 6
    old, gone_at = server.tick, []

    def tick():
        old()
        if server.flying and not gone_at:
            thrown = server.flying.pop()[0]
            lie(world, 1, 4, is_thrown=False).position = thrown.position
            world.updates.packet("remove_entities", {"eids": [thrown.eid]})
            gone_at.append(server.now)
        elif gone_at and server.now == gone_at[0] + 3:
            grow(world, 1, 5)
        elif gone_at and server.now == gone_at[0] + 9:
            world.updates.packet("take_item_entity", {"eid": 1, "taker": world.commander.entity.eid, "count": 5})
            world.updates.packet("remove_entities", {"eids": [1]})
    server.tick = tick
    outcome = server.bring(1)
    assert outcome.reason is None, outcome


def test_stack_that_grows_far_away_at_the_same_time(world):
    """Another bot throws there."""
    LateServer(world, {})
    near, far = lie(world, 1, 1, is_thrown=False), lie(world, 200, 1, is_thrown=False)
    lie(world, 2, 1, is_thrown=True)
    world.updates.packet("remove_entities", {"eids": [2]})
    grow(world, far.eid, 2)
    grow(world, near.eid, 2)
    assert world.entities.thrown.still_lying(world.entities) == [(near.position, 1)]


def test_what_goes_away_while_something_else_grows(world):
    LateServer(world, {})
    lie(world, 1, 4, is_thrown=False, name="birch_log")
    lie(world, 2, 1, is_thrown=True)
    world.updates.packet("remove_entities", {"eids": [2]})
    grow(world, 1, 5, "birch_log")
    thrown = world.entities.thrown
    assert thrown.gone and not thrown.still_lying(world.entities) and not thrown.delivered()


def test_commander_with_room_for_a_part(world):
    """Recorded on the official server: nothing comes when a player takes 4 of 10, and later one packet for the 6."""
    LateServer(world, {})
    entity = lie(world, 70, 10, is_thrown=True)
    thrown = world.entities.thrown
    thrown.lying[entity] = 10
    assert thrown.still_lying(world.entities) == [(entity.position, 10)]
    world.updates.packet("take_item_entity", {"eid": 70, "taker": world.commander.entity.eid, "count": 6})
    world.updates.packet("remove_entities", {"eids": [70]})
    assert thrown.delivered() == 10 and not thrown.still_lying(world.entities)


@pytest.mark.parametrize("order", list(itertools.permutations((13, 14, 15))))
def test_more_stacks_that_grow_in_the_same_tick(world, order):
    """Of 2, 2 and 3 the first two go to one stack and the last one to another."""
    LateServer(world, {})
    thrown, sizes = world.entities.thrown, {11: 4, 12: 4, 13: 2, 14: 2, 15: 3}
    for eid, size in sizes.items():
        thrown.lying[lie(world, eid, size, is_thrown=True)] = size
    world.updates.packet("remove_entities", {"eids": list(order)})
    grow(world, 11, 8)
    grow(world, 12, 7)
    assert [count for _, count in thrown.still_lying(world.entities)] == [8, 7] and not thrown.gone
    for eid, count in ((11, 8), (12, 7)):
        world.updates.packet("take_item_entity", {"eid": eid, "taker": world.commander.entity.eid, "count": count})
        world.updates.packet("remove_entities", {"eids": [eid]})
    assert thrown.delivered() == 15


@pytest.mark.parametrize("seed", range(300))
def test_any_stacks_that_come_together_in_one_tick(world, seed):
    LateServer(world, {})
    random_, thrown = random.Random(seed), world.entities.thrown
    groups = [[random_.randint(1, 8) for _ in range(random_.randint(1, 4))] for _ in range(random_.randint(1, 4))]
    joined = []
    for number, group in enumerate(groups, 1):
        for i, size in enumerate(group):
            thrown.lying[lie(world, 10 * number + i, size, is_thrown=True)] = size
        joined += [10 * number + i for i in range(1, len(group))]
    random_.shuffle(joined)
    world.updates.packet("remove_entities", {"eids": joined})
    grown = [(number, sum(group)) for number, group in enumerate(groups, 1) if len(group) > 1]
    random_.shuffle(grown)
    for number, size in grown:
        grow(world, 10 * number, size)
    assert [count for _, count in thrown.still_lying(world.entities)] == [sum(group) for group in groups]
    assert not thrown.gone


@pytest.mark.parametrize("ticks", [0, 1, 20])
def test_log_that_is_only_shown_for_a_tick(world, ticks):
    """Recorded on the official server: `give` shows it at the hand of the bot, where the thrown ones appear."""
    LateServer(world, {})
    thrown = world.entities.thrown
    first, second = lie(world, 1, 1, is_thrown=True), lie(world, 2, 4, is_thrown=True)
    thrown.lying[second] = 4
    lie(world, 3, 1, is_thrown=True)
    world.updates.packet("remove_entities", {"eids": [3]})
    for _ in range(ticks):
        thrown.on_tick()
    world.updates.packet("remove_entities", {"eids": [2]})
    grow(world, 1, 5)
    assert thrown.still_lying(world.entities) == [(first.position, 5)]
    for _ in range(4):
        thrown.on_tick()
    assert not thrown.gone


# From a slope in a normal world, x 57-66, z 2172-2179; heights of the ground, where the feet are.
SLOPE = [[65, 65, 69, 71, 73, 74, 74, 74, 74, 74], [65, 65, 67, 69, 70, 72, 73, 73, 74, 74],
         [65, 65, 66, 68, 69, 70, 71, 72, 73, 73], [65, 65, 66, 67, 68, 69, 69, 70, 71, 72],
         [65, 65, 65, 66, 67, 68, 68, 69, 69, 70], [65, 65, 66, 67, 67, 68, 68, 69, 70, 70],
         [65, 66, 66, 67, 68, 68, 69, 69, 70, 70], [65, 66, 67, 67, 74, 74, 74, 69, 70, 70]]


def slope(grid, x0=-4, z0=-4):
    for z, row in enumerate(SLOPE):
        for x, height in enumerate(row):
            fill(grid, (x0 + x, 1, z0 + z), (x0 + x, height - 60, z0 + z), "stone")
    return Vector(x0 - 57, -59, z0 - 2172)


def test_corner_beside_the_commander_turns_a_log_away():
    """Measured on the official server: all logs thrown from here hit the corner, slide past and fall two blocks."""
    grid = make_grid(radius=1)
    shift = slope(grid)
    eyes, commander = Vector(62.82, 69.62, 2176.38) + shift, Vector(61.5, 69, 2174.5) + shift
    assert not comes_to(grid, eyes, commander)

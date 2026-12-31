"""Hunting. The server lets an animal lose health with each blow, and drops what the loot tables say."""

import pytest
from builder import fill
from fakes import came, stack
from test_collecting import DiggingServer, play
from test_danger import field  # noqa: F401, a fixture

from twistedbot import gamedata, hunting, wire
from twistedbot.entities import Entity
from twistedbot.jobs import Reason
from twistedbot.utils import Vector

DROPS = {"cow": "beef", "pig": "porkchop", "sheep": "white_wool", "chicken": "chicken", "rabbit": "rabbit"}


class HuntingServer(DiggingServer):
    """An animal that was hit runs away, if there is a place."""

    def __init__(self, world, flees=0.0):
        super().__init__(world)
        self.flees = flees
        self.health, self.killed, self.swept = {}, [], []

    def tick(self):
        blows = [wire.Reader(body).varint() for name, body in self.protocol.sent[self.seen:] if name == "attack"]
        super().tick()
        for eid in blows:
            self.blow(self.world.entities.get_entity(eid))
        for eid in self.health:
            animal = self.world.entities.get_entity(eid)
            if animal is not None and self.world.grid.get_state(*animal.position.offset(self.flees).grid_shift().tuple
                                                                ).name == "air":
                animal.position = animal.position.offset(self.flees)

    def blow(self, animal):
        assert animal.position.distance(self.world.bot.bot_object.position) < 4
        held = self.world.inventory.held_item
        if held is not None and held.name.endswith("_sword"):
            self.swept += [e for e in self.world.entities.near(animal.position, 1.9) if e is not animal]
        self.health[animal.eid] = self.health.get(animal.eid, 10) - 4
        if self.health[animal.eid] <= 0:
            self.world.entities.remove([animal.eid])
            self.killed.append(animal)
            self.drop(DROPS[animal.name], animal.position)


@pytest.fixture
def server(field):  # noqa: F811
    field.commander.entity.position = Vector(-3.5, 1, 0.5)
    return HuntingServer(field)


def animal(world, name, x, z=0.5, y=1.0, eid=30, **data):
    entity = Entity(eid, gamedata.ENTITIES.index(name), Vector(x, y, z))
    entity.data.update(data)
    world.entities.add(entity)
    return entity


def get(world, server, what, count, ticks=4000):
    world.bot.jobs.order("get", what=what, count=count)
    play(world, server, ticks)
    assert world.bot.jobs.command is None, "it has not ended"
    return world.bot.jobs.history[-1]


def held(world, name):
    return sum(item.count for _, item in world.inventory.occupied_slots() if item.name == name)


def test_gets_meat_from_the_right_animals(field, server):  # noqa: F811
    animal(field, "pig", 4.5)
    cows = [animal(field, "cow", 9.5, eid=31), animal(field, "cow", 14.5, eid=32)]
    assert get(field, server, "beef", 2).reason is None
    assert held(field, "beef") == 2 and server.killed == cows


def test_any_meat(field, server):  # noqa: F811
    animal(field, "pig", 4.5)
    animal(field, "cow", 9.5, eid=31)
    animal(field, "sheep", 12.5, eid=32)
    assert get(field, server, "meat", 2).reason is None
    assert held(field, "beef") == held(field, "porkchop") == 1


def test_catches_one_that_runs(field):  # noqa: F811
    """Slower than the bot, and not without end."""
    server = HuntingServer(field, flees=0.15)
    animal(field, "cow", 5.5)
    assert get(field, server, "beef", 1).reason is None


def test_gives_up_one_that_is_too_fast(field, monkeypatch):  # noqa: F811
    monkeypatch.setattr(hunting, "MAX_HUNT", 60)  # before the animal is at the end of the test world
    server = HuntingServer(field, flees=0.4)
    cow = animal(field, "cow", 5.5)
    outcome = get(field, server, "beef", 1)
    assert outcome.reason is not None and cow not in server.killed


@pytest.mark.parametrize("data", [{"baby": True}, {"custom_name": "Berta"}])
def test_leaves_the_young_and_those_with_a_name(field, server, data):  # noqa: F811
    animal(field, "cow", 5.5, **data)
    assert get(field, server, "beef", 1).reason is Reason.NOT_FOUND and not server.killed


def test_leaves_one_on_a_lead(field, server):  # noqa: F811
    animal(field, "cow", 5.5)
    came(field, "set_entity_link", eid=30, holder=5)
    assert get(field, server, "beef", 1).reason is Reason.NOT_FOUND and not server.killed
    came(field, "set_entity_link", eid=30, holder=0)
    assert get(field, server, "beef", 1).reason is None


def test_leaves_one_in_a_pen(field, server):  # noqa: F811
    """Also when the bot stands in it."""
    fill(field.grid, (-4, 1, -4), (8, 1, 4), "oak_fence")
    fill(field.grid, (-3, 1, -3), (7, 1, 3), "air")
    animal(field, "cow", 5.5)
    outcome = get(field, server, "beef", 1)
    assert outcome.reason is Reason.NO_PATH and not server.killed


def test_does_not_search_long_for_one_that_it_cannot_reach(field, server, monkeypatch):  # noqa: F811
    """It stands on a rock, and there is much open ground around it. The next order does not search again at once."""
    searched = []
    search = hunting.search

    async def count(job, astar, max_cells):
        await search(job, astar, max_cells)
        searched.append(len(astar.closed))
        return astar
    monkeypatch.setattr(hunting, "search", count)
    monkeypatch.setattr(hunting, "MAX_CELLS", 100)
    fill(field.grid, (9, 1, 0), (10, 4, 1), "stone")
    cow = animal(field, "cow", 10.0, z=1.0, y=5.0)
    monkeypatch.setattr(hunting, "PEN", 2)
    assert get(field, server, "beef", 1).reason is Reason.NO_PATH
    assert searched == [100]
    assert get(field, server, "beef", 1).reason is Reason.NO_PATH
    assert searched == [100]
    field.game_ticks += hunting.UNREACHABLE_TICKS
    fill(field.grid, (9, 1, 0), (10, 4, 1), "air")
    cow.position = Vector(10.0, 1.0, 1.0)
    assert get(field, server, "beef", 1).reason is None


def test_wool_of_one_colour(field, server):  # noqa: F811
    animal(field, "sheep", 3.5, wool=14)  # red
    animal(field, "sheep", 5.5, eid=31, wool=16)  # white, but sheared
    white = animal(field, "sheep", 9.5, eid=32)
    assert get(field, server, "white_wool", 1).reason is None and server.killed == [white]


def test_does_not_follow_over_an_edge(field, server):  # noqa: F811
    fill(field.grid, (4, -8, -48), (47, 0, 47), "air")
    fill(field.grid, (4, -8, -48), (47, -5, 47), "stone")
    animal(field, "cow", 6.5, y=-4.0)
    assert get(field, server, "beef", 1).reason is Reason.NO_PATH and field.bot.bot_object.y == 1


@pytest.mark.parametrize("line,what", [("bring 5 beef", "beef"), ("bring 3 feathers", "feather"),
                                       ("bring 4 meat", "meat"), ("debug get 4 meat", "meat"),
                                       ("debug get 3 white wool", "white_wool")])
def test_command(field, line, what):  # noqa: F811
    field.chat.process_command_line(line)
    assert field.bot.jobs.command.args["what"] == what


def test_brings_it(field, server):  # noqa: F811
    animal(field, "cow", 5.5)
    field.chat.process_command_line("bring 1 beef")
    play(field, server, 3000)
    assert field.bot.jobs.history[-1].reason is None and held(field, "beef") == 0


def test_uses_its_sword(field, server):  # noqa: F811
    field.inventory.set_slot(0, 37, stack("iron_sword"))
    animal(field, "cow", 5.5)
    get(field, server, "beef", 1)
    assert field.inventory.held_item.name == "iron_sword"


@pytest.mark.parametrize("name,data", [("cow", {"custom_name": "Berta"}), ("cow", {"baby": True}), ("wolf", {}),
                                       ("villager", {}), ("player", {})])
def test_no_sword_when_somebody_is_beside(field, server, name, data):  # noqa: F811
    """The blow of a sword would hit both, one with the hand does not. Alone it uses the sword again."""
    field.inventory.set_slot(0, 37, stack("iron_sword"))
    animal(field, name, 5.5, z=1.5, eid=31, **data)
    first = animal(field, "cow", 5.5)
    assert get(field, server, "beef", 1).reason is None
    assert server.killed == [first] and not server.swept and field.inventory.held_item is None
    second = animal(field, "cow", 14.5, eid=32)
    assert get(field, server, "beef", 2).reason is None
    assert server.killed == [first, second] and not server.swept and field.inventory.held_item.name == "iron_sword"


def test_hunts_one_of_a_herd(field, server):  # noqa: F811
    field.inventory.set_slot(0, 37, stack("iron_sword"))
    animal(field, "cow", 5.5)
    animal(field, "cow", 5.5, z=1.5, eid=31)
    assert get(field, server, "beef", 1).reason is None


def test_hand_when_somebody_is_beside(field, server):  # noqa: F811
    animal(field, "cow", 5.5)
    animal(field, "wolf", 5.5, z=1.5, eid=31)
    assert get(field, server, "beef", 1).reason is None


@pytest.mark.parametrize("lands", [True, False])
def test_pen_of_one_that_jumps(field, server, lands):  # noqa: F811
    fill(field.grid, (-4, 1, -4), (8, 1, 4), "oak_fence")
    fill(field.grid, (-3, 1, -3), (7, 1, 3), "air")
    cow = animal(field, "cow", 2.5, y=1.42)
    field.bot.jobs.order("get", what="beef", count=1)
    play(field, server, 7)
    if lands:
        cow.position = cow.position.offset(dy=-0.42)
    play(field, server, 1000)
    assert field.bot.jobs.history[-1].reason is Reason.NO_PATH and not server.killed


@pytest.mark.parametrize("change", ["lead", "name"])
def test_stops_when_somebody_takes_it(field, server, change):  # noqa: F811
    cow = animal(field, "cow", 3.5)
    field.bot.jobs.order("get", what="beef", count=1)
    play(field, server, 200, until=lambda: server.health)
    if change == "lead":
        came(field, "set_entity_link", eid=30, holder=5)
    else:
        cow.data["custom_name"] = "Berta"
    play(field, server, 1000)
    assert not server.killed and server.health == {30: 6}


def test_looks_again_right_before_the_blow(field, server, monkeypatch):  # noqa: F811
    cow, turn = animal(field, "cow", 2.5), field.bot.turn_to_point

    def turn_and_name(body, point):
        turn(body, point)
        cow.data["custom_name"] = "Berta"
    monkeypatch.setattr(field.bot, "turn_to_point", turn_and_name)
    get(field, server, "beef", 1)
    assert not server.health


def test_sword_beside_a_thing(field, server):  # noqa: F811
    field.inventory.set_slot(0, 37, stack("iron_sword"))
    animal(field, "cow", 5.5)
    animal(field, "armor_stand", 9.5, eid=32)
    server.drop("stick", Vector(5.5, 1, 1.5))
    assert get(field, server, "beef", 1).reason is None


def test_does_not_go_down_from_half_a_block(field, server):  # noqa: F811
    """It could not jump back up by a block and a half."""
    fill(field.grid, (4, 0, -48), (47, 0, 47), "air")
    fill(field.grid, (4, -1, -48), (47, -1, 47), "stone")
    fill(field.grid, (-48, 1, -48), (3, 1, 47), "smooth_stone_slab", type="bottom")
    field.bot.bot_object.set_xyz(0.5, 1.5, 0.5)
    animal(field, "cow", 9.5, y=0.0)
    assert get(field, server, "beef", 1).reason is Reason.NO_PATH and field.bot.bot_object.y == 1.5


def test_leaves_what_falls_down(field, server):  # noqa: F811
    fill(field.grid, (2, -1, -48), (47, 0, 47), "air")
    fill(field.grid, (2, -2, -48), (47, -2, 47), "stone")
    cow = animal(field, "cow", 1.9)
    server.drop = lambda name, position, drop=server.drop: drop(name, Vector(3.8, -1, 0.5))
    outcome = get(field, server, "beef", 1)
    assert outcome.reason is not None and server.killed == [cow] and field.bot.bot_object.y == 1


def test_goes_down_where_it_can_come_back(field, server):  # noqa: F811
    """There are stairs some blocks away."""
    fill(field.grid, (4, -1, -48), (47, 0, 47), "air")
    fill(field.grid, (4, -2, -48), (47, -2, 47), "stone")
    fill(field.grid, (4, -1, 6), (4, -1, 6), "stone")
    animal(field, "cow", 9.5, y=-1.0)
    assert get(field, server, "beef", 1).reason is None


def test_no_foot_from_the_rabbits(field, server):  # noqa: F811
    """They seldom drop one."""
    rabbit = animal(field, "rabbit", 4.5)
    field.chat.process_command_line("bring 1 rabbit foot")
    play(field, server, 2000)
    assert field.bot.jobs.history[-1].reason is Reason.NOT_FOUND and server.killed == [rabbit]


def fill_inventory(world, *items):
    """The others are full of stone."""
    for slot in range(9, 45):
        world.inventory.set_slot(0, slot, items[slot - 9] if slot - 9 < len(items) else stack("stone", 64))


def test_no_sword_when_one_is_behind_the_fence(field, server):  # noqa: F811
    """Nothing tells that it is kept but the pen, and a blow with a sword goes over the fence."""
    fill(field.grid, (3, 1, 1), (9, 1, 6), "oak_fence")
    fill(field.grid, (4, 1, 2), (8, 1, 5), "air")
    field.inventory.set_slot(0, 37, stack("diamond_sword"))
    wild = animal(field, "cow", 6.5, z=0.65)
    animal(field, "cow", 6.5, z=2.45, eid=31)
    assert get(field, server, "beef", 1).reason is None
    assert server.killed == [wild] and not server.swept


@pytest.mark.parametrize("name", ["cow", "zombified_piglin", "enderman"])
def test_no_sword_when_anybody_is_beside(field, server, name):  # noqa: F811
    field.inventory.set_slot(0, 37, stack("iron_sword"))
    first = animal(field, "cow", 5.5)
    animal(field, name, 5.5, z=1.5, eid=31)
    get(field, server, "beef", 1)
    assert server.killed[0] is first and not server.swept


@pytest.mark.parametrize("away,expected", [(1.89, True), (2.2, True), (3, False)])
def test_who_is_beside(field, away, expected):  # noqa: F811
    """A blow goes 1.9 blocks from the middle of a cow to that of another. They walk, so a little farther counts."""
    field.bot.bot_object.set_xyz(4, 1, 0.5)
    cow = animal(field, "cow", 5.5)
    animal(field, "cow", 5.5, z=0.5 + away, eid=31)
    assert hunting.is_anybody_beside(field, cow, hunting.COW) is expected


@pytest.mark.parametrize("is_full", [False, True])
def test_frees_its_hand_of_the_sword(field, server, is_full):  # noqa: F811
    """The row where it can hold something has only swords. It says so when it cannot put one away."""
    if is_full:
        fill_inventory(field, stack("beef"))
    for slot in range(36, 45):
        field.inventory.set_slot(0, slot, stack("iron_sword"))
    animal(field, "cow", 5.5)
    animal(field, "wolf", 5.5, z=1.5, eid=31)
    outcome = get(field, server, "beef", 2 if is_full else 1)
    assert not server.swept and len(server.killed) == (not is_full)
    assert "no free hand" in outcome.detail if is_full else outcome.reason is None


def test_no_animal_whose_meat_has_no_room(field, server):  # noqa: F811
    """There is room for beef, but not for porkchops."""
    fill_inventory(field, stack("beef"))
    for i in range(3):
        animal(field, "pig", 4.5 + 2 * i, eid=30 + i)
    outcome = get(field, server, "meat", 2)
    assert outcome.reason is Reason.REFUSED and "no room" in outcome.detail
    assert not server.killed


def test_goes_to_the_one_whose_meat_has_room(field, server):  # noqa: F811
    fill_inventory(field, stack("beef"))
    animal(field, "pig", 4.5)
    cow = animal(field, "cow", 12.5, eid=31)
    assert get(field, server, "meat", 2).reason is None
    assert server.killed == [cow] and held(field, "beef") == 2


def test_room_that_what_lies_there_will_take(field, server):  # noqa: F811
    """The last place is for the beef on the ground, so there is none for a porkchop."""
    fill_inventory(field, None)
    server.drop("beef", Vector(0.5, 1, 6.5))
    animal(field, "pig", 3.5)
    cow = animal(field, "cow", 14.5, eid=31)
    assert get(field, server, "meat", 2).reason is None
    assert server.killed == [cow] and held(field, "beef") == 2


def test_stops_when_the_room_is_gone(field, server):  # noqa: F811
    """Something else was picked up on the way."""
    fill_inventory(field, stack("beef"), None)
    pig = animal(field, "pig", 9.5)
    field.bot.jobs.order("get", what="meat", count=2)
    play(field, server, 8)
    field.inventory.set_slot(0, 10, stack("dirt"))
    play(field, server, 2000)
    outcome = field.bot.jobs.history[-1]
    assert outcome.reason is Reason.REFUSED and "no room" in outcome.detail and pig not in server.killed

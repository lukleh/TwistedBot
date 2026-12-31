"""Placing, opening and using, with a server that places blocks as the official one does."""

import io
import itertools
import json

import pytest
from builder import fill, find_state, make_grid
from fakes import came, stack, tags

from twistedbot import blocks, digging, using, utils, wire
from twistedbot.jobs import Reason
from twistedbot.physics import Physics
from twistedbot.utils import Vector

NORMALS = [(0, -1, 0), (0, 1, 0), (0, 0, -1), (0, 0, 1), (-1, 0, 0), (1, 0, 0)]


class UsingServer:
    """ServerPlayerGameMode.useItemOn and BlockItem.place, for blocks without a direction."""

    def __init__(self, world):
        self.world, self.protocol = world, world.protocol
        self.protocol.tags = tags()
        self.protocol.tags["minecraft:block"]["minecraft:replaceable"] = {
            blocks.state(find_state(name)).block_id for name in ("air", "water", "short_grass", "snow")}
        self.seen, self.is_sneaking = 0, False
        self.clicks, self.used, self.changed = [], [], []
        self.answers = self.allows = True
        self.is_late = False  # when a block has changed while the click was on the way

    def tick(self):
        packets, self.seen = self.protocol.sent[self.seen:], len(self.protocol.sent)
        for name, body in packets:
            if name == "player_input":
                self.is_sneaking = bool(body[0] & 32)
            elif name == "use_item_on":
                self.click(wire.Reader(body))

    def click(self, r):
        grid, body = self.world.grid, self.world.bot.bot_object
        assert r.varint() == 0
        coords, face = Vector(*r.position()), r.varint()
        point = Vector(r.f32(), r.f32(), r.f32())
        assert (r.i8(), r.i8()) == (0, 0)
        sequence = r.varint()
        look = utils.yaw_pitch_to_vector(body.yaw, body.pitch)
        hit = grid.raycast_to_block(body.position_eyelevel, look, max_distance=digging.REACH + 0.01)
        assert self.is_late or hit is not None and hit.coords == coords, (hit, coords)
        assert all(-1e-6 <= c <= 1 + 1e-6 for c in point.tuple)
        self.clicks.append((coords, face))
        state = grid.get_state(*coords.tuple)
        held = self.world.inventory.held_item
        if "open" in state.properties and not self.is_sneaking and state.name != "iron_door":
            self.used.append(coords)
            is_open = "false" if state.properties["open"] == "true" else "true"
            self.put(coords, state.name, **state.properties | {"open": is_open})
            if state.name.endswith("_door"):  # its other half too
                dy, half = (1, "upper") if state.properties["half"] == "lower" else (-1, "lower")
                self.put(coords.offset(dy=dy), state.name, **state.properties | {"open": is_open, "half": half})
        elif held is not None and held.name in using.BLOCK_NAMES and self.allows:
            is_instead = state.name == "short_grass" or state.properties.get("layers") == "1"
            cell = coords if is_instead else coords + Vector(*NORMALS[face])
            if state.name == held.name == "oak_slab" and (state.properties["type"], face) == ("bottom", 1):
                self.put(coords, "oak_slab", type="double")
            elif state.name == held.name == "snow" and face == 1:
                self.put(coords, "snow", layers=str(int(state.properties["layers"]) + 1))
            elif (self.world.is_in_tag("block", grid.get_state(*cell.tuple).block_id, "replaceable")
                  and not self.is_in_the_way(cell, held.name)):
                self.put_whole(cell, held.name)
        if self.answers:
            came(self.world, "block_changed_ack", sequence=sequence)

    def is_in_the_way(self, cell, name):
        """The server places nothing solid into a player."""
        return blocks.state(find_state(name)).is_full and using.is_in_cell(self.world.bot.bot_object.aabb, cell)

    def put_whole(self, cell, name):
        """DoorBlock and BedBlock have two parts, and look where the player looks."""
        look = utils.yaw_pitch_to_vector(self.world.bot.bot_object.yaw, 0)
        ways = {"south": (0, 1), "north": (0, -1), "east": (1, 0), "west": (-1, 0)}
        facing = max(ways, key=lambda way: ways[way][0] * look.x + ways[way][1] * look.z)
        if name.endswith("_door"):
            self.put(cell, name, facing=facing, half="lower")
            self.put(cell.offset(dy=1), name, facing=facing, half="upper")
        elif name.endswith("_bed"):
            self.put(cell, name, facing=facing, part="foot")
            self.put(cell.offset(ways[facing][0], 0, ways[facing][1]), name, facing=facing, part="head")
        else:
            self.put(cell, name)

    def put(self, coords, name, **properties):
        self.changed.append(coords)
        self.world.grid.change_block(*coords.tuple, find_state(name, **properties))


@pytest.fixture
def server(world):
    world.dimension.grid = world.sign_waypoints.grid = make_grid(radius=2)
    world.bot.bot_object.set_xyz(0.5, 1, 0.5)
    world.bot.bot_object.on_ground = True
    world.inventory.slots[36] = stack("cobblestone", 5)
    return UsingServer(world)


def do(world, server, name, ticks=1500, during=lambda: None, **args):
    world.bot.jobs.order(name, **args)
    for _ in range(ticks):
        body = world.bot.bot_object
        world.bot.is_holding_position = True
        world.bot.jobs.step()
        if world.bot.is_holding_position:
            world.bot.hold_position(body)
        Physics(world.grid).tick(body)
        world.bot.send_input(body)
        body.direction, body.is_jumping, body.is_sneaking = utils.Vector2D(0, 0), False, False
        world.game_ticks += 1
        during()
        server.tick()
        if world.bot.jobs.command is None:
            break
    return world.bot.jobs.history[-1]


def name_at(world, *coords):
    return world.grid.get_state(*coords).name


@pytest.mark.parametrize("coords", [(3, 1, 0), (12, 1, 9), (0, 1, 0), (1, 1, 0), (-4, 1, -4)])
def test_places_on_the_ground(world, server, coords):
    outcome = do(world, server, "place", item_name="cobblestone", coords=Vector(*coords))
    assert outcome.reason is None and name_at(world, *coords) == "cobblestone" and len(server.clicks) == 1
    assert world.grid.is_free(world.bot.bot_object.aabb)


def test_places_on_the_side_of_a_wall(world, server):
    fill(world.grid, (5, 1, 0), (5, 3, 0), "stone")
    assert do(world, server, "place", item_name="cobblestone", coords=Vector(4, 2, 0)).reason is None
    assert name_at(world, 4, 2, 0) == "cobblestone" and server.clicks[0][0] == Vector(5, 2, 0)


def test_places_under_a_ceiling(world, server):
    fill(world.grid, (4, 4, 0), (4, 4, 0), "stone")
    assert do(world, server, "place", item_name="cobblestone", coords=Vector(4, 3, 0)).reason is None
    assert name_at(world, 4, 3, 0) == "cobblestone" and server.clicks == [(Vector(4, 4, 0), using.DOWN)]


def test_places_instead_of_grass(world, server):
    fill(world.grid, (4, 1, 0), (4, 1, 0), "short_grass")
    assert do(world, server, "place", item_name="cobblestone", coords=Vector(4, 1, 0)).reason is None
    assert name_at(world, 4, 1, 0) == "cobblestone" and server.clicks[0][0] == Vector(4, 1, 0)


def everything(world):
    cells = itertools.product(range(-1, 8), range(6), range(-3, 4))
    return {cell: (world.grid.get_state(*cell).name, dict(world.grid.get_state(*cell).properties)) for cell in cells}


@pytest.mark.parametrize(("layers", "item", "reason"), [
    ("1", "cobblestone", None), ("3", "cobblestone", Reason.BLOCKED), ("1", "snow", Reason.BLOCKED),
    ("3", "snow", Reason.BLOCKED)])
def test_places_only_instead_of_the_thinnest_snow(world, server, layers, item, reason):
    """On more of it the server places above it, and snow on snow makes it higher."""
    world.inventory.slots[36] = stack(item, 5)
    fill(world.grid, (4, 1, 0), (4, 1, 0), "snow", layers=layers)
    before = everything(world)
    assert do(world, server, "place", item_name=item, coords=Vector(4, 1, 0)).reason is reason
    if reason is None:
        assert name_at(world, 4, 1, 0) == item
    else:
        assert everything(world) == before and server.clicks == []


@pytest.mark.parametrize(("item", "properties"), [("oak_slab", {"type": "bottom"}), ("snow", {"layers": "3"})])
@pytest.mark.parametrize("has_wall", [True, False])
def test_does_not_make_the_block_below_bigger(world, server, item, properties, has_wall):
    """It clicks on a wall beside it, or says that there is nothing to place it on."""
    world.inventory.slots[36] = stack(item, 5)
    fill(world.grid, (4, 1, 0), (4, 1, 0), item, **properties)
    if has_wall:
        fill(world.grid, (5, 1, 0), (5, 3, 0), "stone")
    before = everything(world)
    outcome = do(world, server, "place", item_name=item, coords=Vector(4, 2, 0))
    if has_wall:
        assert outcome.reason is None and name_at(world, 4, 2, 0) == item
        assert world.grid.get_state(4, 1, 0).properties.items() >= properties.items()
    else:
        assert outcome.reason is Reason.NO_PATH and everything(world) == before


@pytest.mark.parametrize("fills,reason", [((), None), (range(36, 45), None), (range(9, 45), Reason.REFUSED)])
def test_uses_a_block_with_a_free_hand(world, server, fills, reason):
    """Otherwise it would place what it holds there, when the block does nothing with the click."""
    for slot in fills:
        world.inventory.slots[slot] = stack("cobblestone", 64)

    def during():
        """The server moves what it holds into the free slot."""
        for name, _ in world.protocol.sent:
            if name == "container_click" and world.inventory.held_item is not None:
                world.inventory.slots[9] = world.inventory.held_item
                world.inventory.slots[36 + world.inventory.active_slot] = None
    fill(world.grid, (4, 1, 0), (4, 1, 0), "stone")
    before = everything(world)
    assert do(world, server, "use block", coords=Vector(4, 1, 0), during=during).reason is reason
    assert everything(world) == before and len(server.clicks) == (reason is None)


def test_iron_door_is_not_clicked(world, server):
    """The click would place what the bot holds."""
    fill(world.grid, (4, 1, 0), (4, 1, 0), "iron_door", open="false")
    before = everything(world)
    outcome = do(world, server, "open", coords=Vector(4, 1, 0))
    assert outcome.reason is Reason.REFUSED and server.clicks == [] and everything(world) == before


def test_opens_with_a_full_inventory(world, server):
    for slot in range(9, 45):
        world.inventory.slots[slot] = stack("cobblestone", 64)
    fill(world.grid, (4, 1, 0), (4, 1, 0), "oak_door", open="false")
    assert do(world, server, "open", coords=Vector(4, 1, 0)).reason is None
    assert world.grid.get_state(4, 1, 0).properties["open"] == "true"


@pytest.mark.parametrize("ticks", range(1, 8))
def test_somebody_else_opens_it_first(world, server, ticks):
    """A click would close it again."""
    fill(world.grid, (4, 1, 0), (4, 1, 0), "oak_door", open="false")
    now = []

    def during():
        now.append(1)
        if len(now) == ticks and not server.clicks:
            fill(world.grid, (4, 1, 0), (4, 1, 0), "oak_door", open="true")
    outcome = do(world, server, "open", coords=Vector(4, 1, 0), during=during)
    is_open = world.grid.get_state(4, 1, 0).properties["open"] == "true"
    assert is_open == (outcome.reason is None)
    assert is_open or ticks == 2  # the bot had just clicked


def test_does_not_open_what_it_places_on(world, server):
    fill(world.grid, (4, 1, 0), (4, 1, 0), "oak_trapdoor", half="top", open="false")
    assert do(world, server, "place", item_name="cobblestone", coords=Vector(4, 2, 0)).reason is None
    assert server.used == [] and name_at(world, 4, 2, 0) == "cobblestone"


@pytest.mark.parametrize(("coords", "item", "reason"), [
    ((4, 5, 0), "cobblestone", Reason.NO_PATH), ((4, 0, 0), "cobblestone", Reason.BLOCKED),
    ((4, 1, 0), "dirt", Reason.MISSING), ((400, 1, 0), "cobblestone", Reason.BLOCKED)])
def test_what_cannot_be_placed(world, server, coords, item, reason):
    assert do(world, server, "place", item_name=item, coords=Vector(*coords)).reason is reason
    assert server.clicks == []


@pytest.mark.parametrize("setting", ["allows", "answers"])
def test_server_that_does_not_do_it(world, server, setting):
    setattr(server, setting, False)
    outcome = do(world, server, "place", item_name="cobblestone", coords=Vector(3, 1, 0))
    assert (outcome.reason is Reason.REFUSED) and len(server.clicks) == 1


@pytest.mark.parametrize("ticks", range(1, 12))
def test_somebody_else_places_there_first(world, server, ticks):
    """The bot must not click any more, it would place its block somewhere else."""
    now = []

    def during():
        now.append(1)
        if len(now) == ticks and not server.clicks:
            fill(world.grid, (2, 1, 0), (2, 1, 0), "glass")
    server.is_late = True
    outcome = do(world, server, "place", item_name="cobblestone", coords=Vector(2, 1, 0), during=during)
    assert name_at(world, 2, 1, 0) == ("cobblestone" if outcome.reason is None else "glass")
    assert outcome.reason in (None, Reason.BLOCKED, Reason.REFUSED) and len(server.clicks) <= 1
    assert name_at(world, 2, 2, 0) == name_at(world, 1, 1, 0) == "air"


@pytest.mark.parametrize("is_open", [True, False])
@pytest.mark.parametrize("before", ["true", "false"])
def test_opens_and_closes(world, server, before, is_open):
    fill(world.grid, (6, 1, 0), (6, 1, 0), "oak_fence_gate", open=before)
    outcome = do(world, server, "open", coords=Vector(6, 1, 0), is_open=is_open)
    state = world.grid.get_state(6, 1, 0)
    assert outcome.reason is None and state.properties["open"] == ("true" if is_open else "false")
    assert len(server.used) == ((before == "true") != is_open)


@pytest.mark.parametrize(("block", "reason"), [("iron_door", Reason.REFUSED), ("stone", Reason.NOT_FOUND),
                                               ("barrel", Reason.NOT_FOUND)])
def test_what_does_not_open(world, server, block, reason):
    fill(world.grid, (4, 1, 0), (4, 1, 0), block, **({} if block == "stone" else {"open": "false"}))
    assert do(world, server, "open", coords=Vector(4, 1, 0)).reason is reason


@pytest.mark.parametrize(("line", "skill", "args"), [
    ("place torch 1 2 -3", "place", {"item_name": "torch", "coords": Vector(1, 2, -3)}),
    ("place oak planks 1 2 3", "place", {"item_name": "oak_planks", "coords": Vector(1, 2, 3)}),
    ("use 1 2 3", "use block", {"coords": Vector(1, 2, 3)}), ("break 1 2 3", "break", {"coords": Vector(1, 2, 3)}),
    ("close 1 2 3", "open", {"coords": Vector(1, 2, 3), "is_open": False})])
def test_commands(world, line, skill, args):
    world.chat.process_command_line(f"debug {line}")
    order = world.bot.jobs.command
    assert (order.skill.name, order.args) == (skill, args)


@pytest.mark.parametrize("line", ["place torch 1 2", "place 1 2 3", "use 1 2 x", "use 1.5 2 3", "place nothing 1 2 3",
                                  "use 99999999999 2 3", "use", "dance 1 2 3"])
def test_commands_that_make_no_sense(world, line):
    world.chat.process_command_line(f"debug {line}")
    assert world.bot.jobs.command is None and "code error" not in str(world.chat.outgoing)


@pytest.mark.parametrize(("item", "block", "is_it"), [
    ("torch", "torch", True), ("torch", "wall_torch", True), ("soul_torch", "soul_wall_torch", True),
    ("oak_hanging_sign", "oak_wall_hanging_sign", True), ("skeleton_skull", "skeleton_wall_skull", True),
    ("redstone", "redstone_wire", True), ("redstone", "air", False), ("torch", "stone", False),
    ("cobblestone", "cobblestone_wall", False)])
def test_block_of_an_item(world, server, item, block, is_it):
    assert using.is_from_item(world, blocks.state(find_state(block)), item) == is_it


def test_attempt_with_coordinates_is_recorded(world, server):
    world.bot.jobs.attempts = io.StringIO()
    do(world, server, "place", item_name="cobblestone", coords=Vector(3, 1, 0))
    written = json.loads(world.bot.jobs.attempts.getvalue())
    assert written["args"] == {"item_name": "cobblestone", "coords": [3, 1, 0]} and written["result"] == "done"

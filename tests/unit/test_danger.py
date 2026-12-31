"""Mobs that attack the bot. The numbers and the order of the packets are those of the official server."""

import math

import pytest
from builder import fill, make_grid
from fakes import came, said, stack
from test_moving import rough_terrain

from twistedbot import danger, gamedata, jobs, packets
from twistedbot.entities import Entity
from twistedbot.utils import Vector


@pytest.fixture
def field(world, monkeypatch):
    """A big floor in survival, the bot in the middle. A search ends in the tick in which it began, however busy the
    computer is."""
    monkeypatch.setattr(jobs, "SEARCH_TIME", 60)
    world.dimension.grid = world.sign_waypoints.grid = make_grid(radius=3)
    world.bot.bot_object.set_xyz(0.5, 1, 0.5)
    world.bot.bot_object.on_ground = world.bot.location_received = True
    world.bot.eid = 9
    world.bot.status.game_mode, world.bot.status.health, world.bot.status.food = "survival", 20, 20
    return world


def mob(world, name, x, z=0.5, y=1.0, eid=20):
    entity = Entity(eid=eid, etype=gamedata.ENTITIES.index(name), position=Vector(x, y, z))
    world.entities.add(entity)
    return entity


def names(world):
    return [entity.name for entity, _ in danger.threats(world)]


@pytest.mark.parametrize("name,near,far", [("zombie", 5, 7), ("creeper", 6, 8), ("skeleton", 14, 16)])
def test_what_is_near_enough_to_be_a_danger(field, name, near, far):
    entity = mob(field, name, 0.5 + near)
    assert names(field) == [name]
    entity.position = Vector(0.5 + far, 1, 0.5)
    assert names(field) == []


def test_no_danger_from_the_others(field):
    for eid, name in enumerate(("cow", "villager", "item", "enderman", "spider", "zombified_piglin"), 20):
        mob(field, name, 3.5, eid=eid)
    assert names(field) == []


def test_dead_mob_is_no_danger(field):
    mob(field, "zombie", 3.5).data["health"] = 0
    assert names(field) == []


def test_mob_behind_a_wall_is_no_danger(field):
    mob(field, "zombie", 4.5)
    fill(field.grid, (2, 1, -3), (2, 4, 3), "stone")
    assert names(field) == []


@pytest.mark.parametrize("name", ["short_grass", "torch", "cobweb", "tall_grass"])
def test_plants_do_not_hide_a_mob(field, name):
    """Neither those between them, nor those where the bot stands."""
    mob(field, "zombie", 4.5)
    fill(field.grid, (0, 1, 0), (3, 2, 0), name, **({"half": "upper"} if name == "tall_grass" else {}))
    assert names(field) == ["zombie"]


def test_mob_can_come_through_the_water(field):
    """The bot does not like to swim, but a drowned does."""
    fill(field.grid, (1, -8, -25), (25, 0, 25), "water")
    mob(field, "drowned", 5.5, y=0)
    run(field, 15)
    assert field.bot.bot_object.position.x < 0


@pytest.mark.parametrize("item", ["iron_sword", "oak_log"])
@pytest.mark.parametrize("ground", ["fence", "cliff"])
def test_goes_on_when_the_mob_cannot_come(field, item, ground):
    """The bot does not wait for it, and does not run away from it all the time."""
    if ground == "fence":
        fill(field.grid, (4, 1, -1), (6, 1, 1), "oak_fence")
        fill(field.grid, (5, 1, 0), (5, 1, 0), "air")
        mob(field, "zombie", 5.5)
    else:
        fill(field.grid, (-48, 0, -48), (47, 0, 47), "air")
        fill(field.grid, (-3, 0, -3), (3, 0, 3), "stone")
        fill(field.grid, (-48, -4, -48), (47, -4, 47), "stone")
        mob(field, "zombie", 5.5, y=-3.0)
    field.inventory.set_slot(0, 36, stack(item))
    run(field, 3)
    assert field.bot.jobs.urgent is None
    busy = 0
    for _ in range(300):
        run(field, 1)
        busy += field.bot.jobs.urgent is not None
    assert busy < 15


def test_a_way_goes_on_after_every_flight(field):
    """The order takes only the time, it does not fail because the bot is somewhere else."""
    fill(field.grid, (12, 1, 0), (12, 1, 0), "oak_sign")
    field.sign_waypoints.update_sign(Vector(12, 1, 0), ["waypoint", "base", "", ""])
    field.bot.jobs.order("go to sign", sign_name="base")
    for _ in range(8):
        run(field, 15)
        zombie = mob(field, "zombie", field.bot.bot_object.position.x + 3)
        run(field, 60)
        field.entities.remove([zombie.eid])
    run(field, 400)
    assert field.bot.jobs.history[-1].skill == "go to sign" and field.bot.jobs.history[-1].reason is None
    assert field.bot.bot_object.position.x == pytest.approx(12.5, abs=0.5)
    assert sum("first I" in line for line in said(field)) == 1


def test_who_hit_the_bot_is_a_danger_for_a_while(field):
    spider = mob(field, "spider", 3.5)
    came(field, "damage_event", eid=field.bot.eid, kind=1, attacker=spider.eid, direct=spider.eid, position=None)
    assert names(field) == ["spider"]
    field.game_ticks += danger.SEEN_TICKS
    assert names(field) == []


@pytest.mark.parametrize("items,best,damage,ticks", [
    ([], None, 1, 5),
    (["oak_log", "bread"], None, 1, 5),
    (["wooden_sword", "iron_sword", "stone_sword"], "iron_sword", 6, 13),
    (["wooden_pickaxe", "stone_axe"], "stone_axe", 9, 25),
])
def test_best_weapon(items, best, damage, ticks):
    assert danger.weapon([stack(name) for name in items]) == (best, damage, ticks)


@pytest.mark.parametrize("item,mobs,health,wins", [
    ("iron_sword", ["zombie"], 20, True),
    ("iron_sword", ["zombie"], 7, False),
    ("iron_sword", ["zombie", "zombie", "zombie"], 20, True),  # they hit it once on a real server, and 5 three times
    ("iron_sword", ["zombie"] * 5, 20, False),
    ("oak_log", ["zombie"], 20, False),
    ("oak_log", ["silverfish"], 20, True),
    ("iron_sword", ["creeper"], 20, False),
    ("iron_sword", ["silverfish", "creeper"], 20, False),
])
def test_when_it_fights(field, item, mobs, health, wins):
    field.entities.entities.pop(field.commander.entity.eid)  # for the commander it dares more
    field.inventory.set_slot(0, 36, stack(item))
    field.bot.status.health = health
    for eid, name in enumerate(mobs, 20):
        mob(field, name, 3.5, eid=eid)
    assert danger.can_win(field, danger.threats(field)) == wins


def run(world, ticks):
    for _ in range(ticks):
        world.bot.tick()
        world.game_ticks += 1


def blows(world):
    return [name for name, _ in world.protocol.sent if name in ("attack", "punch")]


def test_hits_before_it_swings_and_waits_between_two_blows(field):
    field.inventory.set_slot(0, 36, stack("iron_sword"))
    mob(field, "zombie", 2.5)
    run(field, 10)
    assert blows(field) == ["attack", "punch"]
    run(field, 10)
    assert blows(field) == ["attack", "punch"] * 2


def test_does_not_hit_what_is_too_far(field):
    """Alone it waits until the mob comes. With the commander near it goes there, see test_guarding.py."""
    field.entities.entities.pop(field.commander.entity.eid)
    field.inventory.set_slot(0, 36, stack("iron_sword"))
    mob(field, "zombie", 5.5)
    run(field, 40)
    assert blows(field) == [] and field.bot.bot_object.position.x == pytest.approx(0.5)


def test_runs_from_a_creeper_and_stops(field):
    creeper = mob(field, "creeper", 4.5)
    run(field, 200)
    away = field.bot.bot_object.position.distance(creeper.position)
    assert away > 9 and field.bot.jobs.urgent is None
    place = field.bot.bot_object.position
    run(field, 40)
    assert field.bot.bot_object.position.distance(place) < 0.1


def test_does_not_run_over_the_edge(field):
    """There is only a strip behind it, and air at both sides of that."""
    fill(field.grid, (-48, 0, -48), (47, 0, 47), "air")
    fill(field.grid, (-4, 0, 0), (6, 0, 0), "stone")
    mob(field, "creeper", 4.5)
    run(field, 200)
    assert field.bot.bot_object.position.y == 1 and field.bot.bot_object.position.x < -2


def test_hits_a_creeper_when_there_is_no_way_out(field):
    fill(field.grid, (-1, 1, -1), (3, 3, 1), "stone")
    fill(field.grid, (0, 1, 0), (3, 2, 0), "air")
    mob(field, "creeper", 2.5)
    run(field, 15)
    assert "attack" in blows(field)


def test_peaceful_player_is_left_alone_in_creative(field):
    field.bot.status.game_mode = "creative"
    mob(field, "zombie", 2.5)
    run(field, 20)
    assert blows(field) == []


def follow(world, entity, ticks, speed=0.12):
    """The mob comes after the bot. Returns the greatest distance."""
    greatest = 0
    for _ in range(ticks):
        run(world, 1)
        way = world.bot.bot_object.position - entity.position
        greatest = max(greatest, way.size)
        entity.position = entity.position + way * (speed / max(way.size, speed))
    return greatest


def test_runs_until_a_creeper_forgets_it(field):
    """At 16 blocks. It ran only some blocks each time, and the creeper followed it until it had the bot."""
    assert follow(field, mob(field, "creeper", 6), 400) > 16


def test_runs_on_when_it_does_not_see_the_creeper_any_more(field):
    """The creeper comes after it around the wall."""
    entity = mob(field, "creeper", 5.5)
    run(field, 20)
    fill(field.grid, (2, 1, -8), (2, 4, 8), "stone")
    run(field, 300)
    assert field.bot.bot_object.position.distance(entity.position) > 15


@pytest.mark.parametrize("name", ["creeper", "zombie"])
def test_does_not_run_into_the_water(field, name):
    fill(field.grid, (-14, 0, -6), (-3, 0, 6), "water")
    entity = mob(field, name, 5.5)
    for _ in range(300):
        follow(field, entity, 1)
        assert field.bot.bot_object.position.y > 0.9


def test_runs_through_the_water_when_there_is_nothing_else(field):
    fill(field.grid, (-32, 0, -32), (-2, 0, 32), "water")
    fill(field.grid, (-2, 0, -32), (32, 6, -3), "stone")
    fill(field.grid, (-2, 0, 3), (32, 6, 32), "stone")
    mob(field, "creeper", 5.5)
    run(field, 100)
    assert field.bot.bot_object.position.x < -3


def test_does_not_wait_for_a_zombie_that_was_fenced_in_after_the_flight(field):
    mob(field, "zombie", 5.5)
    run(field, 5)
    assert field.bot.jobs.urgent is not None
    fill(field.grid, (4, 1, -1), (6, 2, 1), "oak_fence")
    fill(field.grid, (5, 1, 0), (5, 2, 0), "air")
    field.inventory.set_slot(0, 36, stack("iron_sword"))
    busy = 0
    for _ in range(300):
        run(field, 1)
        busy += field.bot.jobs.urgent is not None
    assert busy < 60


def commands(world):
    return [body[-2] for name, body in world.protocol.sent if name == "player_command"]


@pytest.mark.parametrize("food,fastest,sent", [
    (20, 0.28, [packets.START_SPRINTING, packets.STOP_SPRINTING]), (6, 0.215, [])])
def test_sprints_away_unless_it_is_hungry(field, food, fastest, sent):
    """[LocalPlayer.hasEnoughFoodToSprint] The speeds are those of the official code in a second: 5.6 and 4.3."""
    field.bot.status.food = food
    mob(field, "creeper", 5.5)
    body, speeds = field.bot.bot_object, []
    for _ in range(100):
        before = body.position
        run(field, 1)
        speeds.append(body.position.distance(before))
    assert max(speeds) == pytest.approx(fastest, abs=0.003)
    assert field.bot.jobs.urgent is None and commands(field)[:1] + commands(field)[-1:] == sent


def test_does_not_stop_on_its_way(field):
    """It did, to look for the next part of the way, and who was right behind it had it then."""
    creeper = mob(field, "creeper", 4)
    body, slow = field.bot.bot_object, []
    run(field, 15)
    for tick in range(100):  # more than one part of the way
        before = body.position
        run(field, 1)
        creeper.position = creeper.position.offset(-0.27, 0, 0)
        if body.position.distance(before) < 0.2:
            slow.append(tick)
    assert slow == [] and body.position.distance(creeper.position) > 4


def test_first_step_away_does_not_wait_for_the_plan(field, monkeypatch):
    """On a busy computer the plan takes many ticks, and a mob that is near hits again meanwhile."""
    async def slow_way_out(job, *args):
        for _ in range(15):
            await job.tick()
        return await way_out(job, *args)
    way_out = danger.way_out
    monkeypatch.setattr(danger, "way_out", slow_way_out)
    mob(field, "creeper", 2.5)
    run(field, 8)
    assert field.bot.bot_object.x < -0.5


def test_first_step_away_does_not_lead_into_a_dead_end(field):
    fill(field.grid, (-4, 1, -1), (0, 3, 1), "stone")
    fill(field.grid, (-3, 1, 0), (0, 3, 0), "air")
    enemies = [(mob(field, "creeper", 2.5), danger.MOBS["creeper"])]
    assert danger.first_step(field.grid, Vector(0, 1, 0), enemies) is None
    fill(field.grid, (-4, 1, -1), (0, 3, 1), "air")
    assert danger.first_step(field.grid, Vector(0, 1, 0), enemies)[1].x == -1


@pytest.fixture
def west(monkeypatch):
    """The first way it finds leads straight to the west. The function in the list is called before that."""
    before, way_out, is_first = [], danger.way_out, [True]

    async def way(job, start, enemies):
        if is_first.pop() if is_first else False:
            for action in before:
                action()
                await job.tick()
            return [Vector(x, 1, 0) for x in range(0, -10, -1)]
        return await way_out(job, start, enemies)
    monkeypatch.setattr(danger, "way_out", way)
    return before


def test_first_step_away_does_not_lead_to_another_mob(field):
    """The bot chose it, saw that it leads to the second one, and stood there for ever."""
    mobs = [mob(field, "creeper", 2.5), mob(field, "creeper", -2.5, -0.5, eid=21)]
    run(field, 40)
    assert min(field.bot.bot_object.position.distance(entity.position) for entity in mobs) > 6


@pytest.mark.parametrize("x,is_past", [(6.5, False), (3.5, True), (-0.5, False)])
def test_way_may_lead_towards_a_mob_that_is_far(field, x, is_past):
    enemies = [(mob(field, "creeper", x), danger.MOBS["creeper"])]
    assert danger.leads_past(enemies, *[Vector(x, 1, 0) for x in range(3)]) == is_past


@pytest.mark.parametrize("x", [0.02, 0.3, 0.45, 0.55, -0.2])
def test_does_not_run_through_a_mob_in_its_own_cell(field, x):
    """In a corridor. The middle of the cell and the next one were as far from the mob, but it was between them and the
    bot."""
    for z in (-1, 1):
        fill(field.grid, (-20, 1, z), (10, 3, z), "stone")
    body = field.bot.bot_object
    body.set_xyz(3.85, 1, 0.5)
    mob(field, "creeper", 6.5)
    while body.x >= 1:
        run(field, 1)
    assert body.x > 0.95  # it can still stop
    mob(field, "creeper", x, eid=21)
    for _ in range(60):
        run(field, 1)
        assert body.x > 0.6  # it needs some way to stop


@pytest.mark.parametrize("x,z,is_past", [(0.02, 0.5, True), (0.02, 0.75, True), (0.97, 1.0, False), (1.3, 0.5, False),
                                         (-2.4, 0.5, True), (0.3, 1.4, False)])
def test_first_part_of_the_way_begins_at_the_body(field, x, z, is_past):
    """From the east side of the cell to the west."""
    enemies = [(mob(field, "creeper", x, z), danger.MOBS["creeper"])]
    assert danger.leads_past(enemies, Vector(0, 1, 0), Vector(-1, 1, 0), body=Vector(0.97, 1, 0.5)) == is_past


def test_leaves_the_cell_of_a_mob_that_is_beside_it(field):
    """At both sides of the bot, and in the way to neither side."""
    mobs = [mob(field, "creeper", 0.9), mob(field, "creeper", 0.1, 0.45, eid=21)]
    run(field, 40)
    assert min(field.bot.bot_object.position.distance(entity.position) for entity in mobs) > 6


def test_first_step_away_begins_at_the_body(field):
    """The best cell for who stands in the middle is behind the mob for the bot, which stood there for ever."""
    body = field.bot.bot_object
    body.set_xyz(0.97, 1, 0.5)
    creeper = mob(field, "creeper", 0.55)
    run(field, 40)
    assert body.x > 5 and body.position.distance(creeper.position) > 5


def test_plan_and_run_agree_when_it_goes_to_the_middle_first(field):
    """The bot has to go around the cactus, a little towards the mob."""
    fill(field.grid, (-1, 1, 1), (-1, 1, 1), "cactus")
    body = field.bot.bot_object
    body.set_xyz(0.2, 1, 0.95)
    creeper = mob(field, "creeper", 1.7, 0.6)
    run(field, 40)
    assert body.position.distance(creeper.position) > 6


def test_plan_and_run_agree_beside_a_step(field):
    """The way up to the west is longer, but the mob is in front of it. The bot is not in the middle of its cell."""
    fill(field.grid, (-20, 1, -1), (4, 4, 1), "stone")
    fill(field.grid, (0, 1, 0), (3, 4, 0), "air")
    fill(field.grid, (-20, 2, 0), (-1, 4, 0), "air")
    body = field.bot.bot_object
    body.set_xyz(0.65, 1, 0.5)
    mob(field, "creeper", 0.35, 0.75)
    run(field, 40)
    assert body.x > 3


def test_leaves_a_block_on_the_side_away_from_the_mob(field):
    """It stands on the edge there. The middle of the block is nearer to the mob."""
    fill(field.grid, (2, 1, 0), (2, 1, 0), "stone")
    body = field.bot.bot_object
    body.set_xyz(1.82, 2, 0.5)
    creeper = mob(field, "creeper", 3.31)
    run(field, 40)
    assert body.position.distance(creeper.position) > 6


def test_plan_knows_that_the_bot_goes_to_the_middle_first(field):
    """It does before a step up. The way there is longer, but the mob is between the bot and the middle."""
    fill(field.grid, (-20, 1, -4), (1, 4, 1), "stone")
    fill(field.grid, (0, 1, -3), (0, 4, 0), "air")
    fill(field.grid, (-20, 2, 0), (-1, 4, 0), "air")
    body = field.bot.bot_object
    body.set_xyz(0.5, 1, 0.15)
    mob(field, "creeper", 0.55, 0.35)
    run(field, 40)
    assert body.z < -2


def test_does_not_run_through_a_mob_that_came_while_it_planned(field, west):
    for z in (-1, 1):
        fill(field.grid, (-20, 1, z), (10, 3, z), "stone")
    body = field.bot.bot_object
    body.set_xyz(0.97, 1, 0.5)
    mob(field, "creeper", 5.2)
    west.append(lambda: mob(field, "creeper", 0.55, eid=21))
    for _ in range(40):
        run(field, 1)
        assert body.x > 0.6


@pytest.mark.parametrize("y,is_past", [(1, True), (2.5, True), (-0.5, True), (-1, False), (4, False)])
def test_mob_above_or_below_is_not_in_the_way(field, y, is_past):
    enemies = [(mob(field, "creeper", 0.1, y=y), danger.MOBS["creeper"])]
    assert danger.leads_past(enemies, Vector(0, 1, 0), Vector(-1, 1, 0), body=Vector(0.97, 1, 0.5)) == is_past


@pytest.mark.parametrize("seed", [74, 217, 539])
def test_does_not_touch_harm_when_it_runs_away(field, seed):
    """The whole bot, which does not sprint in the air, on the terrain of the tests of walking."""
    grid = field.dimension.grid = field.sign_waypoints.grid = rough_terrain(seed, "cactus")
    fill(grid, (-5, 1, 1), (-1, 3, 1), "air")
    body = field.bot.bot_object
    body.set_xyz(0.5, 1, 1.5)
    run(field, 5)
    mob(field, "creeper", -4, 1.5)
    for _ in range(150):
        run(field, 1)
        for block in grid.blocks_in_aabb(body.aabb.expand(-1e-5, -1e-5, -1e-5)):
            assert not block.state.is_harmful, f"the bot at {body.position} touches {block}"
    assert body.x > 10


def test_does_not_sprint_in_a_jump(field):
    """Also not on the way up. It pushes the bot on, and the plan does not know that."""
    fill(field.grid, (-60, 0, -60), (60, 0, 60), "air")
    fill(field.grid, (-6, 0, 0), (3, 0, 0), "stone")
    fill(field.grid, (4, 1, 0), (4, 1, 5), "stone")
    body, highest = field.bot.bot_object, 0
    mob(field, "creeper", -3)
    for _ in range(40):
        run(field, 1)
        if body.y > 1 and not body.on_ground:
            highest = max(highest, body.y)
            assert not field.bot.was_sprinting
    assert highest > 2


def test_plans_again_after_a_blow_on_the_way(field, west):
    """It went back to the way from which the blow had thrown it."""
    mob(field, "creeper", 5)
    run(field, 12)
    body = field.bot.bot_object
    body.set_xyz(body.x, body.y, body.z + 2)
    field.bot.dangers.on_hit(None, field.game_ticks)
    run(field, 10)
    assert body.z > 2.4


def test_plans_again_after_a_blow_while_it_plans(field, west):
    mob(field, "creeper", 5)
    body = field.bot.bot_object
    west.append(lambda: body.set_xyz(0.5, 1, 2.5))
    run(field, 12)
    assert body.x < 0 and body.z > 2.4


def test_does_not_stop_between_two_ways(field, west):
    creeper = mob(field, "creeper", 5)
    run(field, 12)
    creeper.position = field.bot.bot_object.position.offset(3, 0, 0)
    field.bot.dangers.on_hit(None, field.game_ticks)
    before = field.bot.bot_object.position
    run(field, 1)
    assert field.bot.bot_object.position.distance(before) > 0.2


def test_does_not_go_to_a_mob_beside_the_next_cell(field, west):
    mob(field, "creeper", 5)
    body = field.bot.bot_object
    while body.x > -0.5:
        run(field, 1)
    other = mob(field, "creeper", -1.35, 1.5, eid=21)
    before = nearest = body.position.distance(other.position)
    for _ in range(12):
        run(field, 1)
        nearest = min(nearest, body.position.distance(other.position))
    assert nearest > before - 0.15  # what it needs to stop


def test_does_not_stop_for_a_mob_right_behind_it(field, west):
    """In a corridor, where it cannot go on before it has a plan."""
    for z in (-1, 1):
        fill(field.grid, (-20, 1, z), (5, 3, z), "stone")
    west.append(lambda: None)
    body = field.bot.bot_object
    creeper, slow = mob(field, "creeper", 5), []
    run(field, 8)
    for tick in range(20):
        before = body.position
        creeper.position = Vector(body.x + 1.3, 1, body.z)
        run(field, 1)
        if body.position.distance(before) < 0.2:
            slow.append(tick)
    assert slow == []


def test_does_not_go_to_the_middle_first_on_open_ground(field, west):
    """That was a step towards the mob."""
    mob(field, "creeper", 5)
    body, most = field.bot.bot_object, 0.05
    body.set_xyz(most, 1, 0.5)
    for _ in range(8):
        run(field, 1)
        most = max(most, body.x)
    assert body.x < -0.5 and most <= 0.05


def test_goes_to_the_middle_first_where_something_is_in_the_way(field, west):
    fill(field.grid, (-1, 1, 1), (-1, 1, 1), "cactus")
    mob(field, "creeper", 5)
    body = field.bot.bot_object
    body.set_xyz(0.5, 1, 0.95)
    for _ in range(15):
        run(field, 1)
        assert body.aabb.min_x > 0 or body.aabb.max_z < 1
    assert body.x < -1


def test_looks_for_another_way_when_a_mob_comes_in_front_of_it(field):
    mob(field, "creeper", 4)
    body = field.bot.bot_object
    run(field, 15)
    way = body.velocities
    other = mob(field, "creeper", body.x + 5 * math.copysign(1, way.x), body.z, eid=21)
    nearest = 9
    for _ in range(60):
        run(field, 1)
        nearest = min(nearest, body.position.distance(other.position))
    assert nearest > 2.5


@pytest.mark.parametrize("name,data,is_danger", [
    ("polar_bear", {"health": 30.0}, True), ("wolf", {"health": 8.0}, True), ("polar_bear", {"health": 0.0}, False),
    ("polar_bear", {}, True),  # the server does not send what is usual, and that is a health of 1
    ("player", {"health": 20.0}, False), ("tnt", {}, False)])
def test_whoever_hits_the_bot_is_a_danger(field, name, data, is_danger):
    entity = mob(field, name, 2)
    entity.data.update(data)
    assert names(field) == []
    field.bot.dangers.on_hit(entity, field.game_ticks)
    assert names(field) == [name] * is_danger


@pytest.mark.parametrize("bear_at,cub_at,is_danger", [
    (10, 14, True), (10, 18, True), (10, 20, False), (13, 14, False), (10, None, False)])
def test_grown_bear_is_a_danger_near_its_cub(field, bear_at, cub_at, is_danger):
    mob(field, "polar_bear", bear_at)
    if cub_at is not None:
        mob(field, "polar_bear", cub_at, eid=21).data["baby"] = True
    assert names(field) == ["polar_bear"] * is_danger


def test_two_cubs_are_no_danger(field):
    for eid, x in (20, 3), (21, 5):
        mob(field, "polar_bear", x, eid=eid).data["baby"] = True
    assert names(field) == []


def test_runs_from_a_bear_with_a_cub_before_it_comes(field):
    bear = mob(field, "polar_bear", 10)
    mob(field, "polar_bear", 12, eid=21).data["baby"] = True
    nearest = 10
    for _ in range(200):
        follow(field, bear, 1, speed=0.21)
        nearest = min(nearest, field.bot.bot_object.position.distance(bear.position))
    assert nearest > 4


def test_runs_from_who_shoots_from_afar(field):
    blaze = mob(field, "blaze", 19.5)
    field.bot.dangers.on_hit(blaze, field.game_ticks)
    run(field, 60)
    assert field.bot.bot_object.position.distance(blaze.position) > 22


def test_runs_from_a_bear_also_when_it_was_not_hit_for_long(field):
    bear = mob(field, "polar_bear", 2)
    bear.data["health"] = 30.0
    field.bot.dangers.on_hit(bear, field.game_ticks)
    assert follow(field, bear, 400) > 21


@pytest.mark.parametrize("sees_it", [True, False])
def test_log_says_who_hit_the_bot(field, caplog, sees_it):  # noqa: F811
    """A death at night could not be explained: nothing said who had hit the bot, where and how often."""
    zombie = mob(field, "zombie", 2.5, 0.5)
    field.bot.status.health = 13
    came(field, "damage_event", eid=field.bot.eid, kind=1, attacker=zombie.eid if sees_it else None, direct=None,
         position=None)
    assert ("hit by zombie at <" if sees_it else "hit by nobody that I see at ?") in caplog.text
    assert "my health was 13" in caplog.text


def test_runs_far_from_zombies_that_it_cannot_beat(field):
    """A zombie follows from 35 blocks. The bot stopped 8 blocks away, and they came again before it could do anything
    else, the whole night."""
    zombies = [mob(field, "zombie", 5.5, z, eid=20 + z) for z in (-2, 0, 2)]
    run(field, 400)
    here = field.bot.bot_object.position
    assert field.bot.jobs.urgent is None and min(zombie.position.distance(here) for zombie in zombies) > 35


@pytest.mark.parametrize("name", ["cave_spider", "silverfish"])
def test_does_not_run_far_from_the_others(field, name):
    field.bot.status.health = 7
    other = mob(field, name, 5.5, 0.5)
    run(field, 200)
    assert field.bot.jobs.urgent is None and 6 < other.position.distance(field.bot.bot_object.position) < 10


def test_does_not_run_far_from_zombies_that_it_does_not_see(field):
    zombies = [mob(field, "zombie", 5.5, z, eid=20 + z) for z in (-2, 0, 2)]
    run(field, 10)
    fill(field.grid, (4, 1, -20), (4, 4, 20), "stone")
    run(field, 200)
    here = field.bot.bot_object.position
    assert field.bot.jobs.urgent is None and min(zombie.position.distance(here) for zombie in zombies) < 15


def test_does_not_run_from_an_archer_that_its_blow_has_thrown_up(field):
    """There is no cell in which it stands then. The bot had taken that for no way to it, and ran 60 blocks away."""
    field.inventory.set_slot(0, 36, stack("iron_sword"))
    skeleton = mob(field, "skeleton", 4.6, y=1.4)
    run(field, 10)
    skeleton.position = Vector(4.6, 1, 0.5)
    run(field, 20)
    assert field.bot.bot_object.position.distance(Vector(0.5, 1, 0.5)) < 2 and "attack" in blows(field)

"""Mobs that want to kill the bot. It fights those that it can beat, and gets away from the others.

This goes before every order: the job that runs waits until the danger is over. The numbers are those of the official
server: how far a mob gets to hit, how much it does on normal difficulty, and when a creeper explodes. A player is
faster than all of them but the baby zombies.
"""

import heapq
import itertools
import math
from dataclasses import dataclass
from weakref import WeakKeyDictionary

from . import config, gamedata, logbot, packets
from .axisbox import AABB
from .gridspace import GridSpace
from .jobs import Failed, alarm, skill
from .moving import MAX_STEP_TICKS, Step, ahead, find_path, is_open_way, walk
from .pathfinding import AStar, edge_cost
from .skills import hold_item
from .sleeping import get_up
from .using import free_hand
from .utils import Vector, Vector2D, grid_shift

log = logbot.getlogger("DANGER")

REACH = 3  # blocks, from the eyes to the body of the mob
MOB_COOLDOWN = 10  # ticks in which a mob that was hit cannot be hit again
MOB_ATTACK = 20  # ticks between two hits of a mob
SHOT = 40  # and between two arrows
FIST = 1, 4  # damage, and hits in a second
ATTACK_DAMAGE, ATTACK_SPEED = 3, 5  # numbers of the attributes
PUSHED_BACK, KEPT_OFF = 0.5, 0.2  # part of the time in which a mob hits: after blows, and when the bot steps back too
WELL = 10  # health, with less it does not begin what it may not win
RESERVE = 6  # the health with which the bot wants to come out of a fight
TOO_NEAR = 3  # blocks from a mob, not to run past it
STRAIGHT_AT = 0.7  # of the distance to a mob is left on a way that goes 45 degrees beside it
IN_A_HURRY = 4  # blocks from a mob
ROOM = 6  # of the eight cells around one, that are free and level
AROUND = [(x, z) for x in (-1, 0, 1) for z in (-1, 0, 1) if x or z]
LOOK_AHEAD = 6  # steps of the way that a mob must not come near
GUARDED = 16  # blocks around the commander; most monsters see a player from there
MAX_CELLS = 250  # where it can run to
MAX_TICKS = 600
KEEP_OFF = 2.7  # blocks from the eyes to a mob while the next blow is not ready; it hits from about one
KEEP_OFF_CREEPER = 3.5  # it begins to swell when the bot is within 3 blocks of its middle
SWELL_ENDS = 7.5  # blocks; it explodes after 30 ticks, unless the bot gets further than 7 from it
STEP_BACK = 1.6  # blocks that have to be free behind the bot
TURNS = (0, 45, -45, 90, -90)  # degrees, where else it can step
APPROACH, APPROACH_TICKS = 5, 15  # cells and ticks, before it looks again where the mob is
ANGRY_TICKS = 200  # so long a mob goes for the bot that has hit it
CHECK_TICKS = 20
HARMLESS_TICKS = 100
SEEN_TICKS = 100  # so long it is afraid of who has hit it


@dataclass(frozen=True)
class Mob:
    """From notice on it is a danger, and safe is how far the bot goes away from it. Most forget who is more than 16
    blocks away."""
    damage: float
    health: float = 20
    height: float = 1.95
    width: float = 0.6
    notice: float = 6
    safe: float = 12
    can_fight: bool = True
    from_afar: float = 2  # what cannot come nearer than this to the bot is harmless
    is_neutral: bool = False  # until somebody hits it, or in the light
    explodes: bool = False  # the bot fights it only for the commander, with a blow each time that it comes
    follows_far: bool = False  # the bot has to go on when it is further away than it would notice it


ZOMBIE = Mob(3, safe=40, follows_far=True)  # it follows from 35
SPIDER = Mob(2, health=16, height=0.9, width=1.4, is_neutral=True)
ARCHER = Mob(4, height=1.99, notice=15, safe=20, from_afar=15)
MOBS = {
    "zombie": ZOMBIE, "husk": ZOMBIE, "zombie_villager": ZOMBIE, "drowned": ZOMBIE,
    "spider": SPIDER, "cave_spider": Mob(5, health=12, height=0.5, width=0.7),
    "silverfish": Mob(1, health=8, height=0.3, width=0.4),
    "skeleton": ARCHER, "stray": ARCHER, "bogged": ARCHER, "pillager": ARCHER,
    "creeper": Mob(43, height=1.7, notice=7, safe=18, can_fight=False, from_afar=5, explodes=True),
    "witch": Mob(6, health=26, notice=11, safe=16, can_fight=False, from_afar=11),
    "vindicator": Mob(13, health=24, notice=14, safe=20, can_fight=False),
    "wither_skeleton": Mob(8, height=2.4, notice=10, safe=16, can_fight=False),
    "enderman": Mob(7, health=40, height=2.9, is_neutral=True, can_fight=False),
}
BEAR_NOTICE = 12  # two more than its own, to be away before it comes
NEAR_CUB = 9  # blocks to each side, with half of both bodies
# such as a polar bear, or a blaze that shoots
STRANGER = Mob(7, health=30, height=1.4, width=1.4, notice=22, safe=22, is_neutral=True, can_fight=False)


class Dangers:
    """What the bot remembers about those who hit it."""

    def __init__(self):
        self.attackers = WeakKeyDictionary()  # entity: the last tick
        self.checked = WeakKeyDictionary()  # entity: when to look again whether it can come
        self.harmless = WeakKeyDictionary()  # entity: until which tick, because it cannot come to the bot
        self.provoked = WeakKeyDictionary()  # entity: tick of the last blow that it got from the bot
        self.hits = 0  # how many the bot got
        self.last_blow = -100  # tick of the bot, for the strength of the next one

    def on_hit(self, attacker, now):
        self.hits += 1
        if attacker is not None:
            self.attackers[attacker] = now

    def is_harmless(self, entity, now):
        return self.harmless.get(entity, 0) > now and not self.has_hit(entity, now)

    def has_hit(self, entity, now):
        return now - self.attackers.get(entity, -SEEN_TICKS) < SEEN_TICKS


# ---- who is a danger

def threats(world, extra=0, followers=()):
    """The mobs that are dangerous now with their kind, the nearest first. The followers are those from which the bot
    runs away already: they come after it further than it notices them, the worst ones also when it does not see
    them."""
    body, now, found = world.bot.bot_object, world.game_ticks, []
    for entity in world.entities.entities.values():
        has_hit = world.bot.dangers.has_hit(entity, now)
        is_angry = has_hit or guards_a_cub(world, entity, extra)
        mob = MOBS.get(entity.name)
        if mob is None and (is_angry or entity in followers) and entity.name != "player" and is_living(entity):
            mob = STRANGER
        if mob is None or entity.data.get("health", 1) <= 0:
            continue
        distance = entity.position.distance(body.position)
        if entity in followers and distance <= mob.safe and (not mob.can_fight or (
                not world.bot.dangers.is_harmless(entity, now)
                and sees(world.grid, body.position_eyelevel, entity, mob))):
            found.append((distance, entity, mob))
            continue
        if distance > max(mob.notice, 16 * has_hit) + extra or mob.is_neutral and not is_angry:
            continue
        if distance > mob.from_afar and world.bot.dangers.is_harmless(entity, now):
            continue
        if has_hit or sees(world.grid, body.position_eyelevel, entity, mob):
            found.append((distance, entity, mob))
    return [(entity, mob) for _, entity, mob in sorted(found, key=lambda threat: threat[0])]


def guards_a_cub(world, entity, extra):
    """A grown polar bear goes for a player within 10 blocks when a cub is near it, see PolarBearAttackPlayersGoal."""
    if (entity.name != "polar_bear" or entity.data.get("baby")
            or entity.position.distance(world.bot.bot_object.position) > BEAR_NOTICE + extra):
        return False
    ways = [other.position - entity.position for other in world.entities.entities.values()
            if other.name == "polar_bear" and other.data.get("baby")]
    return any(max(abs(way.x), abs(way.z)) < NEAR_CUB and abs(way.y) < NEAR_CUB / 2 + 1 for way in ways)


def is_living(entity):
    return "health" in gamedata.ENTITY_FIELDS[entity.etype]


def sees(grid, eyes, entity, mob):
    way = entity.position.offset(dy=mob.height * 0.8) - eyes
    return way.size == 0 or grid.raycast_to_block(eyes, way, max_distance=1, sees_through_plants=True) is None


def weapon(items):
    """The best one with its damage and the ticks between two full blows."""
    best = None, *FIST
    for item in items:
        damage, speed = FIST
        for number, _, amount, operation, *_ in item.get("attribute_modifiers") or ():
            damage += amount * (number == ATTACK_DAMAGE and operation == 0)
            speed += amount * (number == ATTACK_SPEED and operation == 0)
        if speed > 0 and strength(damage, speed) > strength(*best[1:]):
            best = item.name, damage, speed
    name, damage, speed = best
    return name, damage, math.ceil(round(20 / speed, 3))


def strength(damage, speed):
    """In a second. More blows than two in it do nothing."""
    return damage * min(speed, 20 / MOB_COOLDOWN)


def can_win(world, enemies):
    """Whether the bot would have enough health left after killing all of them, one after another. For the commander it
    begins also when that is not sure, as long as it is well itself. When it has to run then, they come after it."""
    if not all(can_fight(world, *enemy) for enemy in enemies) or world.bot.status.health is None:
        return False
    name, damage, ticks = weapon([item for _, item in world.inventory.occupied_slots()])
    loss, time, can_step_back = 0, 0, name is not None and has_room(world)
    if any(mob.explodes for _, mob in enemies) and (not can_step_back or world.bot.status.health <= WELL):
        return False
    for entity, mob in enemies:
        if mob.explodes:  # it does nothing to who keeps off
            continue
        time += math.ceil(entity.data.get("health", mob.health) / damage) * max(ticks, MOB_COOLDOWN)
        part = KEPT_OFF if can_step_back and not shoots(mob) else PUSHED_BACK
        loss += mob.damage * part * time / (SHOT if shoots(mob) else MOB_ATTACK)
    is_brave = name is not None and any(is_near_commander(world, entity) for entity, _ in enemies)
    return world.bot.status.health - loss >= RESERVE or is_brave and world.bot.status.health > WELL


def can_fight(world, entity, mob):
    return mob.can_fight or mob.explodes and is_near_commander(world, entity)


def has_room(world):
    """For steps back. On open ground three zombies hit the bot once, and in a corner they would all the time."""
    start = world.grid.standing_on(world.bot.bot_object.aabb)
    return start is not None and sum(
        is_open(world.grid, start, start.offset(x, 0, z)) for x, z in AROUND) >= ROOM


# ---- what to do

@alarm
def mobs(world):
    if world.bot.status.game_mode not in ("survival", "adventure") or not threats(world):
        return None
    return "defend"


@skill("defend", title=lambda world: "defend myself")
async def defend(job):
    """Until there is no danger any more."""
    get_up(job.world)
    followers = set()
    for _ in range(MAX_TICKS):
        enemies = threats(job.world, 2, followers)
        if enemies and await cannot_come(job, *enemies[0]):
            continue
        if not enemies:
            return
        if can_win(job.world, enemies):
            entity, mob = first_to_hit(job.world, enemies)
            if not await fight(job, entity, mob, enemies) and shoots(mob):
                await get_away(job, enemies, set())
        else:
            followers.update(entity for entity, mob in enemies if not mob.can_fight or mob.follows_far)
            before = job.world.game_ticks
            await get_away(job, enemies, followers)
            if job.world.game_ticks != before:  # no stop between two parts of the way
                continue
        await job.tick()


async def cannot_come(job, entity, mob):
    """It is behind a fence or has a long way. A spider climbs over everything."""
    grid, dangers, now = job.world.grid, job.bot.dangers, job.world.game_ticks
    is_near = entity.position.distance(job.body.position) <= mob.from_afar
    if (is_near or entity.name.endswith("spider") or dangers.checked.get(entity, 0) > now
            or dangers.has_hit(entity, now)):
        return False
    dangers.checked[entity] = now + CHECK_TICKS
    start, goal = cell_of(grid, entity, mob), grid.standing_on(job.body.aabb)
    if start is None or goal is None:
        return False
    way = AStar(grid, start, [goal], cost_of_water=0)
    for _ in way:
        if len(way.closed) >= MAX_CELLS:
            break
        await job.pause()
    if way.path is not None:
        return False
    dangers.harmless[entity] = now + HARMLESS_TICKS
    log.msg(f"{entity.name} cannot come to me")
    return True


def cell_of(grid, entity, mob):
    x, y, z = entity.position.tuple
    half = mob.width / 2
    return grid.standing_on(AABB(x - half, y, z - half, x + half, y + mob.height, z + half))


def is_provoked(world, entity):
    return world.game_ticks - world.bot.dangers.provoked.get(entity, -ANGRY_TICKS) < ANGRY_TICKS


def is_near_commander(world, entity):
    """One that mobs go for."""
    commander = world.commander.entity
    return (commander is not None and world.commander.game_mode not in ("creative", "spectator")
            and entity.position.distance(commander.position) <= GUARDED)


def first_to_hit(world, enemies):
    """A mob goes for who has hit it. So each one that is near the commander gets a blow first, and after that the bot
    kills them one after another. Enemies are in the order in which it would go for them."""
    eyes = world.bot.bot_object.position_eyelevel
    others = [enemy for enemy in enemies if is_near_commander(world, enemy[0]) and not is_provoked(world, enemy[0])]
    return next((enemy for enemy in others if distance_to_mob(eyes, *enemy) <= REACH), (others or enemies)[0])


def is_swelling(entity):
    return entity.data.get("swell_dir", -1) > 0


def shoots(mob):
    return mob.notice > ZOMBIE.notice


async def fight(job, entity, mob, enemies):
    """One look or one blow. It goes nearer only to those who shoot, and to those near the commander, because they may
    go there. The others come. Returns False when it should go nearer and there is no way."""
    if any(is_swelling(other) and is_provoked(job.world, other) for other, _ in enemies):
        if not step_back(job, enemies):
            await get_away(job, enemies, set())
        return True
    if await strike(job, entity, mob, provokes=True):
        step_back(job, enemies)
        return True
    if shoots(mob) or is_near_commander(job.world, entity) and not is_provoked(job.world, entity):
        return await go_nearer(job, entity, mob)
    return True


def step_back(job, enemies):
    """Presses the keys for this tick. A player walks twice as fast as a zombie and hits from further away, so between
    two blows it can keep out of reach. Only over open ground, and not towards the commander. Those who shoot
    would like it. Returns whether it goes."""
    world, body = job.world, job.body
    ticks = weapon([world.inventory.held_item] if world.inventory.held_item else [])[2]
    near = [entity.position for entity, mob in enemies
            if not shoots(mob) and distance_to_mob(body.position_eyelevel, entity, mob) < keep_off(entity, mob)]
    is_ready = world.game_ticks - job.bot.dangers.last_blow >= max(ticks, MOB_COOLDOWN) - 1
    if not near or is_ready and not any(is_swelling(entity) for entity, _ in enemies):
        return False
    if world.commander.entity is not None:
        near.append(world.commander.entity.position)
    x = z = 0
    for place in near:
        way = Vector(body.x - place.x, 0, body.z - place.z)
        x, z = x + way.x / (way.size_pow or 1), z + way.z / (way.size_pow or 1)
    if not (size := math.hypot(x, z)):
        return False
    space = GridSpace(world.grid)
    for turn in map(math.radians, TURNS):
        to_x, to_z = (x * math.cos(turn) - z * math.sin(turn)) / size, (x * math.sin(turn) + z * math.cos(turn)) / size
        cell = Vector(grid_shift(body.x + to_x * STEP_BACK), grid_shift(body.y), grid_shift(body.z + to_z * STEP_BACK))
        if is_open_way(space, body, cell):
            job.bot.is_holding_position = False
            body.direction = Vector2D(to_x, to_z)
            return True
    return False


def keep_off(entity, mob):
    if not mob.explodes:
        return KEEP_OFF
    return SWELL_ENDS if is_swelling(entity) else KEEP_OFF_CREEPER


async def strike(job, entity, mob, may_hit=lambda: True, may_hold=lambda item: True, provokes=False):
    """Returns whether the mob is near enough. It hits only when the blow has its full strength, and asks right before
    it whether it may. May_hold can leave out some of the weapons. Provokes is for a first blow that only has to make
    the mob go for the bot and not for the commander: a weak one is enough."""
    world, body = job.world, job.body
    name, _, ticks = weapon([item for _, item in world.inventory.occupied_slots() if may_hold(item)])
    held = world.inventory.held_item
    if name is not None and (held is None or held.name != name):
        await hold_item(job, name)
    elif not may_hold(held):
        await free_hand(job, may_hold)
    middle = entity.position.offset(dy=min(mob.height * 0.7, body.position_eyelevel.y - entity.position.y))
    job.bot.turn_to_point(body, middle)
    if distance_to_mob(body.position_eyelevel, entity, mob) > REACH:
        return False
    is_weak_enough = provokes and is_near_commander(world, entity) and not is_provoked(world, entity)
    if is_weak_enough or world.game_ticks - job.bot.dangers.last_blow >= max(ticks, MOB_COOLDOWN):
        await job.tick()  # the server has to know where the bot looks
        if world.entities.get_entity(entity.eid) is entity and may_hit():
            job.world.protocol.send("attack", packets.attack(entity.eid))
            job.world.protocol.send("punch")  # after it: a blow starts from nothing again
            job.bot.dangers.last_blow = job.bot.dangers.provoked[entity] = world.game_ticks
    return True


def distance_to_mob(eyes, entity, mob):
    """To the nearest point of its body."""
    x, y, z = (eyes - entity.position).tuple
    half = mob.width / 2
    return math.hypot(max(0, abs(x) - half), max(0, -y, y - mob.height), max(0, abs(z) - half))


async def go_nearer(job, entity, mob):
    """Until the mob is in reach, or for some steps, because it moves too. Returns whether there is a way."""
    grid = job.world.grid
    goal = cell_of(grid, entity, mob)
    start = grid.standing_on(job.body.aabb)
    if start is None or goal is None:  # one of them is in the air, for example after a blow
        return True
    path = await find_path(job, start, [goal], ())
    if not path:
        return False
    walking = walk(job, path[:APPROACH], set())
    try:
        for _ in range(APPROACH_TICKS):
            if distance_to_mob(job.body.position_eyelevel, entity, mob) < REACH or is_at_end(walking):
                break
            await job.tick()
    except Failed as e:
        log.msg(e.detail)
    finally:
        walking.close()
    return True


async def take_steps(job, path):
    try:
        await walk(job, path, set())
    except Failed as e:
        log.msg(e.detail)


def is_at_end(running):
    """Lets it run until its next tick, which is still to be waited for."""
    try:
        running.send(None)
    except StopIteration:
        return True
    return False


async def get_away(job, enemies, followers):
    """To the place that is best, unless one of them comes in its way. It does not stop to look for a better one: who is
    right behind it would have it then."""
    start = job.world.grid.standing_on(job.body.aabb)
    if start is None:  # in the air, for example after a blow
        return
    path = first_step(job.world.grid, start, enemies, job.body) or await way_out(job, start, enemies)
    if job.world.grid.standing_on(job.body.aabb) != start:  # a blow has thrown it away meanwhile
        return
    if len(path) < 2:  # nowhere to go
        await strike(job, *enemies[0])
        return
    try:
        await run_along(job, path, followers)
    except Failed as e:
        log.msg(e.detail)


def first_step(grid, start, enemies, body=None):
    """Straight away from a mob that is near, on open ground: there it can look for the way while it runs. None when
    there is not much room, because it could be a dead end."""
    def distance(cell):
        return min(entity.position.distance(cell.offset(0.5, 0, 0.5)) for entity, _ in enemies)

    def open_around(cell):
        return [beside for x, z in AROUND if is_open(grid, cell, beside := cell.offset(x, 0, z))]
    if distance(start) > IN_A_HURRY:
        return None
    cells = [cell for cell in open_around(start) if distance(cell) > distance(start)
             and not leads_past(enemies, *beginning(grid, body, start, cell), body=body and body.position)
             and len(open_around(cell)) >= ROOM]
    return [start, max(cells, key=distance)] if cells else None


async def run_along(job, path, followers):
    """Until a mob comes in the way, a blow has thrown the bot off it, or there is no danger any more. Near the end it
    looks for the rest of the way while it runs."""
    dangers, search, is_at_end, i = job.bot.dangers, None, False, 1
    hits = dangers.hits
    path = beginning(job.world.grid, job.body, *path[:2]) + path[2:]
    while i < len(path):
        step = Step(job.world, path[i - 1], path[i], sprints=True, ahead=ahead(path, i))
        for _ in range(MAX_STEP_TICKS):
            enemies = threats(job.world, 2, followers)
            if (not enemies or dangers.hits != hits
                    or leads_past(enemies, *path[i - 1:i + LOOK_AHEAD], body=job.body.position)):
                return
            if search is None and not is_at_end and len(path) - i <= LOOK_AHEAD:
                search = way_out(job, path[-1], enemies)
            if search is not None and (rest := do_a_part(search)) is not None:
                path, search, is_at_end = path + rest[1:], None, len(rest) == 1
            step.following_coords = path[i + 1] if i + 1 < len(path) else None
            if step.press_keys():
                break
            await job.tick()
        else:
            raise step.stuck(job.body)
        i += 1


def do_a_part(search):
    """As much as fits in this tick. Returns the result at the end, None before."""
    try:
        search.send(None)
    except StopIteration as e:
        return e.value
    return None


def is_open(grid, start, target, *others):
    """Whether the bot can go straight to the next cell, without the middle of this one. Others are cells that it
    touches too."""
    space, cells = GridSpace(grid, start), [start, target, *others]
    around = [space.get_state_coords(Vector(x, start.y, z)) for x in {c.x for c in cells} for z in {c.z for c in cells}]
    return start.y == target.y and all(state.can_stand and state.platform_y == around[0].platform_y for state in around)


def beginning(grid, body, start, target):
    """The first cells of a way. The bot goes to the middle of its own cell first when it cannot go straight on:
    it touches a third cell, and there is no level floor in all of them."""
    if body is None:
        return [start, target]
    box = body.aabb
    corners = [Vector(grid_shift(x), start.y, grid_shift(z))
               for x, z in ((box.min_x, box.min_z), (box.max_x, box.max_z))]
    columns = {(corner.x, corner.z) for corner in corners}
    is_on_the_line = columns <= {(start.x, start.z), (target.x, target.z)} and (
        len(columns) == 1 or start.x == target.x or start.z == target.z)
    return [start, target] if is_on_the_line or is_open(grid, start, target, *corners) else [start, start, target]


def leads_past(enemies, *cells, body=None):
    """Whether one of the steps ends nearer to a mob that is already near, or goes through one. The first step begins
    where the body is, if that is given. The plan and the run have to ask the same, or the bot makes a plan and gives it
    up for ever."""
    middles = [cell.offset(0.5, 0, 0.5) for cell in cells]
    places = middles if body is None else [Vector(body.x, middles[0].y, body.z), *middles[1:]]
    return any(there.distance(entity.position) < min(TOO_NEAR, here.distance(entity.position))
               or goes_through(entity.position, mob, place, there)
               for place, (here, there) in zip(places, itertools.pairwise(middles), strict=False)
               for entity, mob in enemies)


def goes_through(position, mob, start, end):
    """Whether the bot comes much nearer to the mob on the straight way there: it is less than 45 degrees beside it. Who
    is right beside a mob may go on past it, or the bot could not leave a place between two of them."""
    if not min(start.y, end.y) - mob.height < position.y < max(start.y, end.y) + config.PLAYER_HEIGHT:
        return False  # it is above or below the way
    way, to_mob = (Vector(place.x - start.x, 0, place.z - start.z) for place in (end, position))
    along = way.x * to_mob.x + way.z * to_mob.z
    nearest = way * min(1, max(0, along) / (way.size_pow or 1))
    return nearest.distance(to_mob) < min(TOO_NEAR, STRAIGHT_AT * to_mob.size)


async def way_out(job, start, enemies):
    """The path to the cell that is the furthest from all of them, not one that leads near them."""
    grid, body = job.world.grid, job.body
    space, order = GridSpace(grid, start), itertools.count()
    position = body.position if grid.standing_on(body.aabb) == start else None
    places = [(entity.position, mob) for entity, mob in enemies]

    def fear(coords):
        """0 where it is safe, 1 at the mob."""
        middle = coords.offset(0.5, 0, 0.5)
        return sum(max(0, 1 - middle.distance(place) / mob.safe) for place, mob in places)

    came_from, costs = {start: None}, {start: 0}
    heap, closed = [(0, next(order), start)], set()
    best, least = start, fear(start)
    while heap and len(closed) < MAX_CELLS:
        cost, _, current = heapq.heappop(heap)
        if current in closed:
            continue
        closed.add(current)
        worst = fear(current) + cost / 200  # near enough is better than far
        if worst < least:
            best, least = current, worst
        for state in space.neighbours_of(current):
            coords = state.coords
            if position is not None and current == start:
                is_past = leads_past(enemies, *beginning(grid, body, start, coords), body=position)
            else:
                is_past = leads_past(enemies, current, coords)
            if is_past:
                continue
            total = (cost + edge_cost(current, coords) + 10 * max(0, fear(coords) - fear(current))
                     + config.COST_WATER * state.block.is_water)
            if total < costs.get(coords, math.inf):
                costs[coords], came_from[coords] = total, current
                heapq.heappush(heap, (total, next(order), coords))
        await job.pause()
    path = [best]
    while came_from[path[-1]] is not None:
        path.append(came_from[path[-1]])
    return path[::-1]

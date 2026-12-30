"""What the bot can do when it is asked to, or on its own."""

from . import logbot, utils
from .jobs import Failed, Reason, skill
from .moving import cell_at_sign, cell_under, travel

log = logbot.getlogger("SKILLS")

PAUSE = 20  # ticks after something that has not worked
ANSWER_TICKS = 5  # in which the server usually answers a click
MAX_ANSWER_TICKS = 100


def commander_entity(job):
    entity = job.world.commander.entity
    if entity is None:
        raise Failed(Reason.NOT_FOUND, f"cannot see {job.world.commander.name}")
    return entity


@skill("nothing", title=lambda world: "doing nothing")
async def do_nothing(job):
    while True:
        await job.tick()


@skill("look at player", title=lambda world: f"look at player {world.commander.name}", needs_commander=True)
async def look_at_player(job):
    while True:
        await look_at(job, commander_entity(job))


async def look_at(job, entity):
    job.bot.turn_to_point(job.body, entity.position_eyelevel)
    await job.tick()


@skill("show cursor", title=lambda world: f"show player {world.commander.name} cursor", needs_commander=True)
async def show_cursor(job):
    last = None
    while True:
        player = commander_entity(job)
        look_vector = utils.yaw_pitch_to_vector(player.yaw, player.pitch)
        block = job.world.grid.raycast_to_block(player.position_eyelevel, look_vector)
        text = "cursor too far" if block is None else f"cursor at {block}"
        if text != last:
            last = text
            job.say(text, replaces="cursor")
            if block is None:
                job.bot.turn_to_vector(job.body, look_vector)
            else:
                job.bot.turn_to_point(job.body, block.coords.offset(0.5, 0.5, 0.5))
        await job.tick()


@skill("follow", title=lambda world: f"following {world.commander.name}", needs_commander=True)
async def follow(job):
    last_coords = None
    avoid = set()
    while True:
        entity, grid = commander_entity(job), job.world.grid
        if entity.vehicle is None:
            position = entity.position
            coords = grid.standing_on(entity.aabb)
        else:
            position = entity.vehicle.position
            coords = cell_under(grid, position)
        if coords is not None and (coords != last_coords or position.distance(job.body.position) > 4):
            try:
                await travel(job, coords, near=position, avoid=avoid)
                last_coords = coords
            except Failed as e:
                log.msg(e.detail)
                last_coords = None
                await job.wait(PAUSE)
        await look_at(job, commander_entity(job))


@skill("go to sign", title=lambda world, sign_name: f"go to {sign_name}")
async def go_to_sign(job, sign_name):
    max_attempts, max_searches_without_path = 5, 2
    avoid = set()
    without_path = 0
    for attempt in range(max_attempts + 1):
        signs = job.world.sign_waypoints
        sign = signs.find(sign_name)
        if sign is None or not signs.check_sign(sign):
            raise Failed(Reason.NOT_FOUND, f"cannot identify sign with name {sign_name}")
        coords = cell_at_sign(job.world.grid, sign)
        if job.world.grid.standing_on(job.body.aabb) == coords:
            return
        if attempt == max_attempts:
            raise Failed(Reason.STUCK, f"cannot get to {sign_name}")
        try:
            await travel(job, coords, avoid=avoid)
        except Failed as e:
            log.msg(e.detail)
            without_path += e.reason is Reason.NO_PATH
            if without_path == max_searches_without_path:
                raise Failed(Reason.NO_PATH, f"cannot get to {sign_name}") from e
            await job.wait(PAUSE)


@skill("walk signs", title=lambda world, group, walk_type: f'{walk_type} signs in group "{group}"')
async def walk_signs(job, group, walk_type):
    """Rotate goes from the last sign to the first one again, circulate goes back in the opposite order. A sign that the
    bot cannot get to is left out. The tour ends when there is only one."""
    signpoint, is_forward, failure = None, True, None
    avoid = set()
    while True:
        signs = job.world.sign_waypoints
        if not signs.has_group(group):
            raise Failed(Reason.NOT_FOUND, f"no group named '{group}'")
        if signpoint is not None:  # its number may have been changed
            sign = signs.signs.get(signpoint.coords)
            if sign is not None and sign.is_groupable and sign.group == group:
                signpoint = sign
        next_sign = {"circulate": signs.next_circulate, "rotate": signs.next_rotate}[walk_type]
        following, is_forward = next_sign(group, signpoint, is_forward)
        if signpoint is not None and following.coords == signpoint.coords:
            if failure is not None:
                raise failure
            return
        signpoint = following
        if not signs.check_sign(signpoint):
            continue  # it is not in the group any more
        log.msg(f"go to sign {signpoint}")
        ticks, failure = job.ticks, None
        try:
            await travel(job, cell_at_sign(job.world.grid, signpoint), avoid=avoid)
        except Failed as e:
            log.msg(e.detail)
            failure = e
            await job.wait(PAUSE)
        if job.ticks == ticks:  # more signs may belong to the place where the bot is
            await job.tick()


@skill("drop inventory", title=lambda world: "drop inventory")
async def drop_inventory(job):
    """The server answers each click with the new content of the slots, so the result is checked there."""
    inventory = job.world.inventory
    for _ in range(MAX_ANSWER_TICKS // ANSWER_TICKS):
        for slot, _ in inventory.occupied_slots():
            inventory.drop_slot(slot)
        await job.wait(ANSWER_TICKS)
        if not inventory.occupied_slots():
            return
    raise Failed(Reason.REFUSED, "drop inventory failed, the server did not accept it")


@skill("hold item", title=lambda world, item_name: f"hold item {item_name}")
async def hold_item(job, item_name):
    inventory = job.world.inventory
    if inventory.held_item is not None and inventory.held_item.name == item_name:
        return
    slot = inventory.find_item(item_name)
    if slot is None:
        raise Failed(Reason.MISSING, f"don't have {item_name} in my inventory")
    if not inventory.is_active(slot):  # once: before the answer comes, another click would undo it
        inventory.hold_slot(slot)

        def is_moved():
            found = inventory.find_item(item_name)
            return found is not None and inventory.is_active(found)
        await job.until(is_moved, MAX_ANSWER_TICKS, Reason.REFUSED,
                        f"hold item {item_name} failed, the server did not accept it")
    if inventory.held_item is None or inventory.held_item.name != item_name:
        inventory.hold_slot(inventory.find_item(item_name))

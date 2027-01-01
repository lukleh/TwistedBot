"""Ways from the loot tables: to dig, to kill, to shear, to open, to fish and what else gives by such a table."""

import collections

from . import costs, drops, rules
from .book import item, there, used
from .game import strip
from .hands import Hands

FIRE = "other:fire"  # something to set a mob on fire
PIGLINS_LIKE = there([item(f"golden_{piece}") for piece in ("helmet", "chestplate", "leggings", "boots")])
# Tables of the folder gameplay that a class asks for: what the bot does, what has to be there, ticks at work, waiting.
GAMEPLAY = {
    "fishing": ("fish", [there("item:fishing_rod"), there("block:water")], costs.FISH, 0, "FishingHook.retrieve"),
    "piglin_bartering": ("barter", [used("item:gold_ingot"), there("mob:piglin"), PIGLINS_LIKE], costs.BARTER, 0,
                         "PiglinAi.stopHoldingOffHandItem"),
    "cat_morning_gift": ("sleep", [there("mob:cat{tame}"), there("other:bed"), there("other:dark")], 200, 0,
                         "Cat$CatRelaxOnOwnerGoal.giveMorningGift"),
    "chicken_lay": ("wait", [there("mob:chicken")], 0, 9000, "Chicken.aiStep"),
    "armadillo_shed": ("wait", [there("mob:armadillo")], 0, 9000, "Armadillo.customServerAiStep"),
    "turtle_grow": ("wait", [used("mob:turtle{baby}")], 0, 24000, "Turtle.ageBoundaryReached"),
    "panda_sneeze": ("wait", [there("mob:panda{baby}")], 0, 24000, "Panda.afterSneeze"),
    "sniffer_digging": ("wait", [there("mob:sniffer")], 0, 9600, "Sniffer.dropSeed"),
}
JUMP_AWAY = {"dragon_egg"}  # before anybody can break it, see rules.json
CONTAINERS = ("chests", "barrels", "dispensers", "pots", "spawners")


def add(book, game):
    hands, wears = Hands(game), worn(game)
    book.way("none", "other:hand", source="the body")
    inner = {part for table in game.loot.values() for part in parts_of(table)}
    for name, table in game.loot.items():
        folder, _, rest = name.partition("/")
        source = f"loot_table/{name}"
        found = drops.drops(game, table)
        if folder == "blocks":
            blocks = [b for b, *t in game.tables["table"] if t == [name] and b not in JUMP_AWAY]
            if not blocks:
                continue
            if not (ages := drops.ages(table)):
                digging(book, game, hands, source, found, blocks)
                continue
            first = game.first_state[blocks[0]]["age"]
            for age in dict.fromkeys([first, max(ages)]):  # a young plant, and one that is ripe
                found = drops.drops(game, drops.at_age(table, age))
                digging(book, game, hands, source, found, blocks, "" if age == first else f"{{age={age}}}")
        elif folder == "entities":
            if "/" not in rest:  # the others are parts of these
                killing(book, hands, source, found, rest, wears)
        elif folder == "shearing":
            if "/" not in rest:
                shearing(book, source, found, rest)
        elif folder in CONTAINERS:
            if name in inner:  # it is a part of another one
                continue
            for needs, gives in by_needs(found):
                book.way("open", gives, used(f"loot:{name}"), *extra(needs), ticks=costs.OPEN, source=source)
        elif folder == "archaeology":
            for needs, gives in by_needs(found):
                book.way("brush", gives, used(f"loot:{name}"), there("item:brush"), *extra(needs), ticks=costs.BRUSH,
                         source=source)
        elif folder == "charged_creeper":
            if rest == "root":
                for needs, gives in by_needs(found):
                    victim = next(what for kind, what in needs if kind == "victim")
                    book.way("lure", gives, used("mob:creeper{charged}"), used(f"mob:{victim}"), ticks=costs.LURE,
                             source=source)
        elif folder == "gameplay":
            gameplay(book, source, found, rest)
        elif folder not in ("harvest", "till", "carve", "brush", "equipment"):  # rules.json says what is done for them
            raise SystemExit(f"{source}: nobody knows what this table is for")


def parts_of(table):
    """The tables that it names."""
    if isinstance(table, list):
        return [p for t in table for p in parts_of(t)]
    if not isinstance(table, dict):
        return []
    name = table.get("value") if table.get("type") == "minecraft:loot_table" else None
    return ([strip(name)] if isinstance(name, str) else []) + parts_of(list(table.values()))


def by_needs(found):
    """[(needs, gives)], in the order of the table. What has the same needs comes together."""
    out = collections.defaultdict(dict)
    for d in found:
        if d.item != "air":
            out[d.needs][name_of(d.item)] = d.mean, d.chance
    return out.items()


def name_of(name):
    kind, brace, what = name.partition("{")
    return item(kind, what[:-1] if brace else "")


def extra(needs):
    """The needs that are about the place."""
    for need in sorted(needs):
        if need[0] == "biome":
            yield there([f"place:{b}" for b in need[1]])
        elif need[0] == "lightning":
            yield there("other:thunder")
        elif need[0] == "fire":
            yield there(FIRE)
        else:
            raise SystemExit(f"nobody knows what to do for {need}")


def digging(book, game, hands, source, found, blocks, age=""):
    for needs, gives in by_needs(found):
        if any(name.startswith("item:dynamic") for name in gives):  # the sherds of a pot, which ground.py knows
            continue
        kinds = dict(needs)
        if (state := kinds.pop("state", None)) is not None:
            names = [f"block:{b}{{{state}}}" for b in blocks if state_exists(game, b, state)]
        else:
            names = [f"block:{b}{age}" for b in blocks]
        if game.hardness[blocks[0]] < 0:
            continue
        only = kinds.pop("tool", None) or (["shears"] if "shears" in kinds else None)
        kinds.pop("shears", None)
        with_silk = "silk" in kinds
        kinds.pop("silk", None)
        points = float(dict(game.tables["experience"]).get(blocks[0], 0))
        if points and not with_silk:
            gives = gives | {"other:experience": points}
        if tool := hands.digging(blocks[0], with_silk, only):
            book.way("dig", gives, used(names), tool, *extra(kinds.items()), source=source)


def state_exists(game, block, state):
    return all(part.partition("=")[0] in game.first_state[block] for part in state.split(","))


def worn(game):
    """mob -> item -> how many it leaves, from "wears" in rules.json:

        mobs     who wears it
        holds    item -> in how many of them. It drops only now and then, and is worn out
        armour   whether they wear armour like a zombie
        always   item or block -> in how many of them. It drops each time
    """
    out = collections.defaultdict(collections.Counter)
    for rule in rules.load(game, "wears"):
        for mob in [m for text in rule["mobs"] for m in rules.names(game, text, {})]:
            for key, share in (("holds", costs.WEARS), ("always", 1)):
                for text, n in rule.get(key, {}).items():
                    for name in rules.names(game, text, {}):
                        if name.startswith("block:"):
                            name = item(game.item_of[name[6:]])
                        out[mob][name] += n * share
            if rule.get("armour"):
                for name, n in armour():
                    out[mob][item(name)] += n * costs.WEARS
    return out


def armour():
    """(piece, in how many), from Mob.populateDefaultEquipmentSlots. The kind is 0 to 2, and up to three more."""
    kinds = collections.Counter()
    for more, chance in drops.binomial(3, 0.1087).items():
        for first in range(3):
            kinds[("leather", "copper", "golden", "chainmail", "iron", "diamond")[first + more]] += chance / 3
    for i, piece in enumerate(("helmet", "chestplate", "leggings", "boots")):
        for kind, chance in kinds.items():  # after each piece it stops in one of four cases
            yield f"{kind}_{piece}", costs.ARMOUR * 0.75 ** i * chance


def killing(book, hands, source, found, mob, wears):
    found = list(by_needs(found))
    for name in sorted(n for n in wears if n[4:].partition("{")[0] == mob):
        if name == f"mob:{mob}" and any(not needs for needs, _ in found):
            continue  # both come together
        book.way("kill", dict(wears[name]), used(name), hands.fighting(mob), danger=hands.danger(mob),
                 source=f"{source}, and what it wears")
    for needs, gives in found:
        if not needs:
            gives = with_worn(gives, wears[f"mob:{mob}"])
        kinds = dict(needs)
        name = f"mob:{mob}{{{kinds.pop('is')}}}" if "is" in kinds else f"mob:{mob}"
        if killer := kinds.pop("killer", None):
            book.way("lure", gives, used(name), there(killers(hands.game, killer)), *extra(kinds.items()),
                     ticks=costs.LURE, danger=hands.danger(mob), source=source)
            continue
        if ball := kinds.pop("sent back", None):
            book.way("kill", gives, used(name), used(f"other:{ball}_sent_back"), source=source)
            continue
        if points := experience(hands.game, mob):
            gives = gives | {"other:experience": points}
        book.way("kill", gives, used(name), hands.fighting(mob), *extra(kinds.items()), danger=hands.danger(mob),
                 source=source)


def with_worn(gives, more):
    out = dict(gives)
    for name, n in more.items():
        mean, chance = out.get(name, (0, 0))
        out[name] = mean + n, 1 - (1 - chance) * (1 - min(1, n))
    return out


# Points for who kills it, from the constructors of the classes. Those of Monster give 5 and animals 1 to 3.
EXPERIENCE = {"blaze": 10, "guardian": 10, "elder_guardian": 10, "breeze": 10, "evoker": 10, "ravager": 20,
              "piglin_brute": 20, "wither": 50, "ender_dragon": 12000, "vex": 3, "endermite": 3, "creaking": 0,
              "slime": 2, "magma_cube": 2}
OF_ANIMALS = {"creature", "water_creature", "water_ambient", "underground_water_creature", "axolotls"}


def experience(game, mob):
    kind = game.category[mob]
    return EXPERIENCE.get(mob, 5 if kind == "monster" else 2 if kind in OF_ANIMALS else 0)


def killers(game, name):
    if name in game.registries["entity_type"] or "{" in name:
        return [f"mob:{name}"]
    return [f"mob:{m}" for m in game.tag(name, "entity_type")]


def shearing(book, source, found, mob):
    for needs, gives in by_needs(found):
        kinds = dict(needs)
        name = f"mob:{mob}{{{kinds.pop('is')}}}" if "is" in kinds else f"mob:{mob}"
        book.way("shear", gives, there(name), there("item:shears"), *extra(kinds.items()), ticks=costs.SHEAR,
                 source=source)


def gameplay(book, source, found, name):
    if name.startswith("fishing/"):  # they are parts of fishing
        return
    if name.startswith("hero_of_the_village/"):
        job = name.partition("/")[2].removesuffix("_gift")
        whom = {"baby": "villager{baby}", "unemployed": "villager"}.get(job, f"villager{{{job}}}")
        action, *rest = ("wait", [there(f"mob:{whom}"), there("effect:hero_of_the_village")], 0, 600,
                         "GiveGiftToHero.throwGift")
    else:
        action, *rest = GAMEPLAY[name]
    needs, ticks, wait, method = rest
    for kinds, gives in by_needs(found):
        kinds = dict(kinds)
        mine = needs
        if "is" in kinds:  # a chicken of one kind
            mine = [there(f"mob:{name.partition('_')[0]}{{{kinds.pop('is')}}}")]
        book.way(action, gives, *mine, *extra(kinds.items()), ticks=ticks, wait=wait, source=f"{source}, {method}",
                 danger=costs.BARTER_DANGER if action == "barter" else 0)



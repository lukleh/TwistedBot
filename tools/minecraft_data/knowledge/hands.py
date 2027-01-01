"""Work with tools and weapons: how long it takes with each, from the components of the items."""

import math

from . import costs
from .book import item, tool
from .game import strip

HAND = "other:hand"
SILK = "silk_touch"


class Hands:
    def __init__(self, game):
        self.game = game
        self.rules = {}  # tool -> [(blocks, correct for drops or None, speed or None), ...]
        for name, components in game.components.items():
            if rules := components.get("tool", {}).get("rules"):
                self.rules[name] = [(set(game.any_of(r["blocks"], "block")), r.get("correct_for_drops"), r.get("speed"))
                                    for r in rules]
        self.can_have_silk = set(game.any_of(game.enchantments[SILK]["supported_items"]))
        self.weapons = {HAND: (1, 4)}  # name -> damage, blows in a second
        for name in [*game.tag("swords"), *game.tag("axes")]:
            values = {strip(m["type"]): m["amount"] for m in game.components[name]["attribute_modifiers"]}
            self.weapons[item(name)] = 1 + values["attack_damage"], 4 + values["attack_speed"]

    def of_tool(self, name, block):
        """(whether it gets the drops, its speed); the first rule that says it counts, as in the component."""
        correct = speed = None
        for blocks, is_correct, its_speed in self.rules[name]:
            if block in blocks:
                correct = is_correct if correct is None else correct
                speed = its_speed if speed is None else speed
        return bool(correct), speed or 1

    def digging(self, block, with_silk=False, only=None):
        """The need of a tool that gets the drops of the block, with the time by each. None when there is none."""
        hardness, needs_tool = self.game.hardness[block], self.game.needs_tool[block]
        work = {}
        if not needs_tool and not with_silk and not only:
            work[HAND] = digging_ticks(hardness, 1)
        for name in only or self.rules:
            correct, speed = self.of_tool(name, block)
            if needs_tool and not correct or with_silk and name not in self.can_have_silk:
                continue
            if speed == 1 and HAND in work:  # no better than the hand, and it wears out
                continue
            work[item(name, SILK if with_silk else "")] = digging_ticks(hardness, speed)
        return tool(work) if work else None

    def fighting(self, mob):
        """The need of a weapon, with the time by each until the mob is dead."""
        return tool({name: costs.APPROACH + self.blows(mob, *weapon) for name, weapon in self.weapons.items()})

    def blows(self, mob, damage, in_a_second):
        """How long it takes to hit it to death (CombatRules.getDamageAfterAbsorb for its armour)."""
        attributes = self.game.attributes[mob]
        armor, toughness = attributes.get("armor", 0), attributes.get("armor_toughness", 0)
        taken = min(20, max(armor / 5, armor - 4 * damage / (toughness + 8)))
        return math.ceil(attributes["max_health"] / (damage * (1 - taken / 25)) - 1e-9) * 20 / in_a_second

    def danger(self, mob):
        """Health that a fight costs without armour, with a stone sword."""
        if mob in costs.DANGER:
            return costs.DANGER[mob]
        damage = self.game.attributes[mob].get("attack_damage", 0)
        if self.game.category[mob] != "monster" or not damage:
            return 0
        return damage * self.blows(mob, *self.weapons["item:stone_sword"]) / 20 * costs.BLOWS_THAT_HIT


def digging_ticks(hardness, speed):
    """What the server counts, as in digging.go, and the time to go on to the next block."""
    ticks = math.ceil(30 * hardness / speed - 1e-9) if hardness * 30 > speed else 0
    return ticks + costs.NEXT_BLOCK

package skills

import (
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
)

// What a way to where monsters are costs the bot, by the state in which it is: the time to get again what a death would
// take from it, times how often one comes. No state is forbidden. What makes it safer comes first when it takes less time
// than it saves, and when there is nothing of that the bot goes, see plan.Question.Safer.

const (
	// Ticks until it has again what it had. In the logs of a day it had lost armor of iron three times, and had it back in none of
	// the 13 minutes and less that followed.
	costOfDeath = 16000
	// Of a death in a way of 2500 ticks, for who can take nothing. In 39 logs of two days 1 of 4 such times under y 50 ended with
	// one where the price was over 3000, mostly without armor and food, and 1 of 70 where it was lower.
	mostRisk    = 0.6
	usualWay    = 2500            // the same ticks
	lastsWell   = 50              // of damage, with a sword of iron; who can take so much loses nothing by going
	usualHit    = 4               // of a zombie or an arrow
	goodBlows   = 6.0 / 13        // of an iron sword: damage in a tick
	muchWorse   = costOfDeath / 8 // then it plans anew in the middle of a step
	nearOutside = 24              // blocks to each side, and half of that up and down
	waysAhead   = 2               // that count: for the iron of its tools, and for that of its first armor
)

// condition is what counts for it.
type condition struct {
	health  float64
	food    int     // in its stomach and in its bag
	passes  float64 // the part of a hit that gets through its armor
	strikes float64 // damage in a tick
}

func conditionOf(b *bot.Bot) condition {
	c := condition{health: fullHealth, food: fullFood + foodOf(b), passes: passes(b), strikes: strikes(itemsCarried(b))}
	if b.Status.IsKnown {
		c.health, c.food = b.Status.Health, b.Status.Food+foodOf(b)
	}
	return c
}

func passes(b *bot.Bot) float64 { return afterArmour(b, usualHit) / usualHit }

func strikes(items []protocol.Stack) float64 {
	arm := bestWeapon(items)
	return arm.damage / float64(max(arm.ticks, mobCooldown))
}

// price in ticks, 0 for who is well equipped. It gets well from what is over the food with which a player heals. Who
// strikes weakly is hit for longer.
func (c condition) price() int {
	heals := min(fullHealth, max(0, float64(c.food-healsFrom))/foodPerHealth)
	lasts := (c.health + heals) / c.passes * min(1, c.strikes/goodBlows)
	weakness := max(0, 1-lasts/lastsWell)
	return int(costOfDeath * mostRisk * weakness * weakness)
}

func dangerFor(b *bot.Bot) int {
	if !isMortal(b) {
		return 0
	}
	return conditionOf(b).price()
}

// saferWith is how much the danger falls with each goal that can do that, on all the ways that it has ahead.
func saferWith(b *bot.Bot) map[string]int {
	now, out := conditionOf(b), map[string]int{}
	with := func(goal string, change func(*condition)) {
		then := now
		change(&then)
		out[goal] = waysAhead * (now.price() - then.price())
	}
	for _, goal := range []string{"hunger", "food"} {
		with(goal, func(c *condition) { c.food = max(c.food, fullFood+enoughFood) })
	}
	iron := func(what string) protocol.Stack {
		return protocol.Stack{Item: protocol.ItemNamed("iron_" + what), Count: 1}
	}
	for i, piece := range armorPieces {
		if slot := firstArmorSlot + i; worthOfArmor(b.Inventory.Slots[slot], piece) < worthOfArmor(iron(piece), piece) {
			wearing := *b.Inventory
			wearing.Slots[slot] = iron(piece)
			with(piece, func(c *condition) { c.passes = passes(&bot.Bot{Inventory: &wearing}) })
		}
	}
	with("iron sword", func(c *condition) { c.strikes = strikes(append(itemsCarried(b), iron("sword"))) })
	return out
}

// oresOutside are those that it sees under the open sky near it, such as coal in a cliff. They are no way into the dark.
func oresOutside(b *bot.Bot) map[string]bool {
	out, view, here := map[string]bool{}, &b.Grid.View, feetOf(b)
	if isUnderGround(view, here) {
		return out
	}
	items := map[string]string{} // by the block
	for _, m := range miningTimes {
		if ore := minedOf(m.item); ore.isOre() {
			for _, name := range ore.from {
				items[name] = m.item
			}
		}
	}
	for x := -nearOutside; x <= nearOutside; x++ {
		for z := -nearOutside; z <= nearOutside; z++ {
			for y := -nearOutside / 2; y <= nearOutside/2; y++ {
				cell := here.Offset(x, y, z)
				if item := items[view.At(cell).Name]; item != "" && !out[item] && hasOpenSide(b, cell) {
					out[item] = true
				}
			}
		}
	}
	return out
}

// hasOpenSide from which the bot could take it under the open sky.
func hasOpenSide(b *bot.Bot, cell geom.Cell) bool {
	view := &b.Grid.View
	for _, side := range touching {
		beside := cell.Add(side)
		if state := view.At(beside); state.IsKnown() && !state.IsFull && !isUnderGround(view, beside) {
			return true
		}
	}
	return false
}

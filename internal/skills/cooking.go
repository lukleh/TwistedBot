package skills

import (
	"slices"
	"strings"
	"sync"

	"github.com/lukleh/TwistedBot/internal/know"
	"github.com/lukleh/TwistedBot/internal/plan"
)

// Cooking is one more way to food, beside hunting: the planner takes what needs less time.

const (
	mostAtOnce   = 8  // pieces, for one coal. So the furnace is free again soon, and the bot does not have to stay for long
	worthCooking = 9  // of food more than raw, as much as a hunt brings at least
	nearFurnace  = 16 // blocks; the bot does not go home for that, it cooks when it is there
)

// dish is what fills more when it is cooked.
type dish struct {
	raw, cooked string
	fills, more int  // the raw one, and how much more the cooked one
	harms       bool // the raw one can: the bot eats it only when there is nothing else, see chooseFood
}

var dishes = sync.OnceValue(func() (all []dish) {
	for cooked, from := range smelted() {
		food := know.FactsOf(named("item:" + cooked))
		for _, raw := range from {
			before := know.FactsOf(named("item:" + raw))
			if before.Food > 0 && food.Food > before.Food {
				all = append(all, dish{raw, cooked, before.Food, food.Food - before.Food, len(before.Effects) > 0})
			}
		}
	}
	slices.SortFunc(all, func(a, b dish) int { return strings.Compare(a.raw, b.raw) })
	return all
})

// moreFood are the ways to it: to hunt, to take it out of a chest, to get what is in a furnace near by, or to cook what the bot carries.
func (f facts) moreFood(hunt plan.Step) []plan.Way {
	ways := append([]plan.Way{{hunt}}, f.takingFood()...)
	here := len(ways)
	for _, a := range f.underWay {
		if a.grows || a.way > nearHome*ticksForBlock { // the field is a way of its own, and what it has left far away stays there
			continue
		}
		// Only the food, or iron would wait for this furnace when the bot has the stone for another one.
		a.gives = slices.DeleteFunc(slices.Clone(a.gives), func(g plan.Amount) bool {
			return know.FactsOf(named("item:"+g.Item)).Food == 0
		})
		if len(a.gives) > 0 {
			ways = append(ways, plan.Way{a.step(f)})
		}
	}
	if len(ways) > here {
		return ways
	}
	return append(ways, f.cooking()...)
}

// hasFurnace for its food: one that stands here or that it has with it, or the one at home when it is there. It makes none for that and does not
// go for it.
func (f facts) hasFurnace() bool {
	if f.stands[aFurnace] {
		return true
	}
	if f.isAtHome {
		return !f.isBurning && (f.isInHome || f.toHome <= nearFurnace*ticksWayHome)
	}
	return f.has["furnace"] > 0
}

// goodFood is what the food that it carries fills, without what it does not eat raw and can cook now. It went hungry with
// 30 raw chickens and a furnace, as they were enough food, and it did not eat them.
func (f facts) goodFood() int {
	food := f.food
	for _, d := range dishes() {
		if d.harms && f.hasFurnace() && !f.refused["smelt at my furnace "+d.cooked] {
			food -= f.has[d.raw] * d.fills
		}
	}
	return food
}

// cooking in its furnace.
// What the bot keeps is as much as it always wants to have: with less it could not get well when something hits it meanwhile.
// So it cooks a part first, and the rest when it has that.
func (f facts) cooking() (ways []plan.Way) {
	if !f.hasFurnace() {
		return nil
	}
	for _, d := range dishes() {
		count := min(f.has[d.raw], mostAtOnce)
		if !d.harms {
			count = min(count, (f.stomach+f.goodFood()-enoughFood)/d.fills)
		}
		if count*d.more < worthCooking {
			continue
		}
		for _, way := range smeltingWays(f, d.cooked, count) {
			load, later := way[len(way)-2].(plan.Step), way[len(way)-1].(plan.Step)
			load.Adds = false                                      // two goals want it, and together they would take all
			later.Ticks = ticksAtFurnace + later.Wait/waitingCosts // it does something else meanwhile
			way[len(way)-2], way[len(way)-1] = load, later
			ways = append(ways, way)
		}
	}
	return ways
}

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
	fills, more int // the raw one, and how much more the cooked one
}

var dishes = sync.OnceValue(func() (all []dish) {
	for cooked, from := range smelted() {
		food := know.FactsOf(named("item:" + cooked))
		for _, raw := range from {
			before := know.FactsOf(named("item:" + raw))
			if before.Food > 0 && food.Food > before.Food {
				all = append(all, dish{raw, cooked, before.Food, food.Food - before.Food})
			}
		}
	}
	slices.SortFunc(all, func(a, b dish) int { return strings.Compare(a.raw, b.raw) })
	return all
})

// moreFood are the ways to it: to hunt, to get what is in a furnace, or to cook what the bot carries.
func (f facts) moreFood(hunt plan.Step) []plan.Way {
	ways, isCooking := []plan.Way{{hunt}}, false
	for _, a := range f.underWay {
		// Only the food, or iron would wait for this furnace when the bot has the stone for another one.
		a.gives = slices.DeleteFunc(slices.Clone(a.gives), func(g plan.Amount) bool {
			return know.FactsOf(named("item:"+g.Item)).Food == 0
		})
		if len(a.gives) > 0 {
			ways = append(ways, plan.Way{a.step(f)})
			isCooking = isCooking || a.way <= nearHome*ticksForBlock // what it has left far away may stay there
		}
	}
	if isCooking {
		return ways
	}
	return append(ways, f.cooking()...)
}

// cooking in the furnace that it has with it, or at home when it is there. It makes none for that and does not go for it.
// Iron that it needs goes first. What the bot keeps raw is enough until the rest is done.
func (f facts) cooking() (ways []plan.Way) {
	switch {
	case f.isAtHome && (f.isBurning || !f.isInHome && f.toHome > nearFurnace*ticksWayHome),
		!f.isAtHome && f.has["furnace"] == 0,
		f.carries(smelted()["iron_ingot"]) > 0 && f.needsIron():
		return nil
	}
	for _, d := range dishes() {
		count := min(f.has[d.raw], mostAtOnce, (f.stomach+f.food-scarceFood)/d.fills)
		if count*d.more < worthCooking {
			continue
		}
		for _, way := range smeltingWays(f, d.cooked, count) {
			last := len(way) - 1
			later := way[last].(plan.Step)
			later.Ticks = ticksAtFurnace + later.Wait/waitingCosts // it does something else meanwhile
			way[last] = later
			ways = append(ways, way)
		}
	}
	return ways
}

// needsIron is whether a tool or a piece of armor is missing that it makes of iron.
func (f facts) needsIron() bool {
	return slices.ContainsFunc(append([]string{"pickaxe", "sword", "axe"}, armors...), func(kind string) bool {
		return f.carries(toolOf(kind, ironOrBetter).Items) == 0
	})
}

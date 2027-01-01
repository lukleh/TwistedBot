package skills

import (
	"fmt"
	"math"
	"slices"

	"github.com/lukleh/TwistedBot/internal/know"
	"github.com/lukleh/TwistedBot/internal/plan"
)

// What the bot gets more of when all else is done, without an end: first a little of each, then twice as much of each, and
// so on. So it always works for what it has the least of, its chests do not fill with one thing, and the more it has, the
// longer it stays with one thing. What is in its chests counts.
//
// Another thing needs only a line in stocks: what it is, how much of it is worth as much as 16 logs, and how to get more.

const (
	mostAhead    = 3  // doublings that the rest may be ahead of what it does not get here, before it looks at new land for that
	mostDoubling = 10 // and when it cannot do that, such as at night
	mostParts    = 4  // of the first stock that it gets at once
	usedEvery    = 4  // when it has so much more than that it gets a part of it, so that it is worth the way
	freeForStock = 4  // slots; with fewer it puts things away first
)

type stock struct {
	get    string   // what it gets
	names  []string // what counts as that, all together
	first  int      // how many are worth having at first
	after  int      // doublings of the rest that come before that
	inUse  int      // of those, which are not a stock
	most   int      // that it carries, 0 for any number: more would be of no use
	isMade bool     // of the others
	how    func(f facts, s stock, count int) []plan.Way
}

var rawFood, cookedFood = foodToCook()

func stocks() []stock {
	return append([]stock{
		{get: "logs", names: logNames, first: 16, how: fromTheWorld},
		{get: "cobblestone", names: stones, first: 32, how: fromTheWorld},
		{get: "coal", names: []string{"coal", "charcoal"}, first: 8, how: fromTheWorld},
		{get: "raw_iron", names: []string{"raw_iron", "iron_ingot"}, first: 8, how: fromTheWorld},
		{get: "iron_ingot", names: []string{"iron_ingot"}, first: 8, after: 1, isMade: true, how: smeltingMore},
		{get: "meat", names: append(slices.Clip(rawFood), cookedFood...), first: 8, how: huntingMore},
		{get: "cooked food", names: cookedFood, first: 8, after: 1, isMade: true, how: cookingMore},
		{get: aChest, names: []string{aChest}, first: 1, after: 1, most: 1, isMade: true, how: craftingMore}, // for its mine at night
		{get: "torch", names: []string{"torch"}, first: 8, after: 1, isMade: true, how: craftingMore},
	}, spares()...)
}

// spares are for when something breaks, or when the bot dies and does not get its things back.
func spares() (all []stock) {
	for _, kind := range append([]string{"pickaxe", "sword", "axe"}, armors...) {
		all = append(all, stock{get: "iron_" + kind, names: toolOf(kind, ironOrBetter).Items, first: 1, after: 3, inUse: 1,
			isMade: true, how: craftingMore})
	}
	return all
}

func foodToCook() (raw, cooked []string) {
	for _, d := range dishes() {
		raw = append(raw, d.raw)
		if !slices.Contains(cooked, d.cooked) {
			cooked = append(cooked, d.cooked)
		}
	}
	return raw, cooked
}

// owns so many of them, wherever they are.
func (f facts) owns(names []string) (count int) {
	for _, name := range names {
		count += f.has[name] + f.chest[name] + f.farChests[name]
	}
	for _, a := range f.underWay {
		for _, g := range a.gives {
			if slices.Contains(names, g.Item) {
				count += g.Count
			}
		}
	}
	return count
}

// level is how many times the stock has been doubled, 0 when the first one is not there yet.
func (s stock) level(f facts) int {
	level, there := s.after, f.owns(s.names)-s.inUse
	for wanted := s.first; there >= wanted; wanted *= 2 {
		level++
	}
	return level
}

// room is how much more of it the bot would keep. Of stone its chest does not take all: it would throw that away, and then
// get it again.
func (s stock) room(f facts) int {
	switch {
	case slices.Contains(s.names, stones[0]) && f.makesRoomHere():
		return stockOfStone - f.carries(stones)
	case slices.Contains(s.names, stones[0]):
		return stockOfStone + f.stoneRoom - f.carries(stones)
	case s.most > 0 && !f.hasChest: // it needs them only for more room than it has at home
		return 0
	case s.most > 0:
		return s.most - f.carries(s.names)
	}
	return math.MaxInt
}

func (s stock) isOfUse(f facts) bool { return s.room(f) >= s.first }

// isFull is whether it has no room for more. While it can put something away it does that first. What it does not get
// into a chest it would throw away later, so without one it stops sooner.
func (f facts) isFull() bool {
	return f.freeSlots == 0 || f.freeSlots < freeForStock && (f.isTooFull || !f.hasChest)
}

// moreStock are the ways to get more of all that is so many doublings ahead of what the bot has the least of, and nothing
// when there is no room or nothing is so far ahead.
func moreStock(f facts, ahead int) (ways []plan.Way) {
	if f.isFull() {
		return isReached
	}
	useful := slices.DeleteFunc(stocks(), func(s stock) bool { return !s.isOfUse(f) })
	least := slices.MinFunc(useful, func(a, b stock) int { return a.level(f) - b.level(f) }).level(f)
	for _, s := range useful {
		if s.level(f) == least+ahead && !(s.isMade && ahead >= mostAhead) {
			part := max(s.first, min(mostParts*s.first, f.owns(s.names)/usedEvery))
			ways = append(ways, s.how(f, s, min(part, s.room(f)))...)
		}
	}
	if len(ways) == 0 {
		return isReached
	}
	return ways
}

// addMoreStock as goals, one for each number of doublings ahead: when nothing can be done for the first, such as at night
// for what is under the open sky, the bot works for the next one.
func addMoreStock(p *plan.Planner[facts], from, to int) {
	for ahead := from; ahead < to; ahead++ {
		name := "more stock"
		if ahead > 0 {
			name = fmt.Sprintf("more stock, %d ahead", ahead)
		}
		p.EndlessGoal(name, func(f facts) []plan.Way { return moreStock(f, ahead) })
	}
}

// ---- how to get more

// fromTheWorld, or from under the ground when there is none here.
func fromTheWorld(f facts, s stock, count int) []plan.Way {
	way := plan.Way{gettingStep(s.get, "", count, ticksForLog)}
	if f.refused["get more "+s.get] || f.searches["get more "+s.get].Missing {
		way = belowWay(f, s.get, count)
	} else if s.get != "logs" {
		way = diggingWay(f, s.get, count)
	}
	if way == nil {
		return nil
	}
	return []plan.Way{way}
}

// huntingMore of the animals that it sees. It does not go to look for some: on the way to new land it meets them too.
func huntingMore(f facts, _ stock, count int) []plan.Way {
	step := gettingStep("meat", "", min(count, meatAtOnce), ticksForAnimal)
	if !f.seesMeat || f.searches[step.Key].Missing {
		return nil
	}
	return []plan.Way{{step}}
}

// craftingMore is to make new ones. To take them out of a chest would bring nothing.
func craftingMore(_ facts, s stock, count int) []plan.Way {
	return []plan.Way{{plan.More{Item: s.get, Count: count}}}
}

// isSmelting is whether a furnace near by is in use. For a stock one is enough: it had seven of them in its house.
func (f facts) isSmelting() bool {
	return slices.ContainsFunc(f.underWay, func(a arriving) bool { return a.way <= nearHome*ticksForBlock })
}

func smeltingMore(f facts, s stock, count int) []plan.Way {
	count = min(count, f.has["raw_iron"]+f.chest["raw_iron"]) // to get more of it is a stock of its own
	if count == 0 || f.isSmelting() {
		return nil
	}
	return smeltingWays(f, s.get, count)
}

func cookingMore(f facts, _ stock, count int) (ways []plan.Way) {
	if f.isSmelting() {
		return nil
	}
	for _, d := range dishes() {
		if count := min(count, f.has[d.raw]+f.chest[d.raw]); count*d.more >= worthCooking {
			ways = append(ways, smeltingWays(f, d.cooked, count)...)
		}
	}
	return ways
}

// takingFood out of a chest, the kind that fills the most, until the bot carries its stock.
func (f facts) takingFood() (ways []plan.Way) {
	best, fills := "", 0
	for _, name := range cookedFood {
		if n := know.FactsOf(named("item:" + name)).Food; f.chest[name] > 0 && n > fills {
			best, fills = name, n
		}
	}
	if missing := stockOfFood - f.goodFood(); best != "" && missing > 0 {
		for _, way := range fromChest(f, &plan.Draft{}, best, (missing+fills-1)/fills) {
			step := way[0].(plan.Step)
			step.Adds = false // two goals want it, and together they would take all
			ways = append(ways, plan.Way{step})
		}
	}
	return ways
}

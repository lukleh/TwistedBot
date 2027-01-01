package plan

import (
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
)

// waysTo get so many of the item: those of the methods, and the recipes.
func (s *search[W]) waysTo(d *Draft, item int32, count int) (ways []Way) {
	name := gamedata.Items[item]
	for _, source := range s.sources {
		ways = append(ways, s.ask(name, func() []Way { return source(s.facts, d, name, count) })...)
	}
	for _, m := range makings()[item] {
		times := (count + m.each - 1) / m.each
		if !s.hasOrGets(d, m, times) {
			continue // before the search for the other parts
		}
		ways = append(ways, s.crafting(name, count, times, m))
	}
	return ways
}

func (s *search[W]) hasOrGets(d *Draft, m making, times int) bool {
	return !slices.ContainsFunc(m.needs, func(n need) bool {
		there := 0
		for _, item := range n.items {
			if s.canGet[item] {
				return false
			}
			there += int(d.items[item].count)
		}
		return there < n.count*times
	})
}

func (s *search[W]) crafting(name string, count, times int, m making) (way Way) {
	step := Step{Key: "craft " + name, Count: count, Gives: []Amount{{name, m.each * times}}, Ticks: ticksToCraft,
		Inside: !m.needsTable || s.asked.Table}
	if m.needsTable {
		step.Key, step.Ticks, step.Elsewhere = "craft at my table "+name, ticksAtTable, ticksToRoom // where there is room for it
		if !s.asked.HasTable {
			way = append(way, needs{tableNumber(), 1, true})
		}
	}
	step.Do = func(count int) bot.Order { return s.craft(name, count, m.needsTable) }
	for _, n := range m.needs {
		way = append(way, needs{n.items, n.count * times, false})
	}
	return append(way, step)
}

// needs is Have with the numbers of the items.
type needs need

func (needs) isPart() {}

package skills

import (
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
)

// miner lives alone with one goal, to get 24 blocks to the east over the meadow. What it breaks it gets.
type miner struct {
	*quarry
	trips int
	isOff bool // the goal
}

func startMiner(t *testing.T, world *grid.Grid, tools ...string) *miner {
	m := &miner{quarry: openQuarry(t, world, cellAt(0, 1, 0), tools...)}
	m.Inventory.Slots[30] = protocol.Stack{Item: protocol.ItemNamed("cooked_beef"), Count: 20}
	Living(m.Bot)
	m.Apply(protocol.SetTime{GameTime: 1000})
	livingOf(m.Bot).planner = plan.New[facts](func(string, int, bool) bot.Order { return bot.Order{} })
	m.goal("go there", func(j *bot.Job) { (&Trip{Goals: []geom.Cell{cellAt(24, 1, 0)}, CanLeave: true}).Go(j) })
	return m
}

func (m *miner) goal(name string, do func(*bot.Job)) {
	livingOf(m.Bot).planner.Goal(name, func(facts) []plan.Way {
		if m.isOff {
			return isReached
		}
		return []plan.Way{{simpleStep(name, 10, func(j *bot.Job) { m.trips++; do(j); m.isOff = true })}}
	})
}

func (m *miner) lives(ticks int, until func() bool) bool {
	if _, ok := m.Jobs.Command(); !ok {
		m.Obey("live")
	}
	for range ticks {
		if until() {
			return true
		}
		m.tick()
	}
	return until()
}

func (m *miner) passes(x float64) func() bool { return func() bool { return m.Body.Position.X > x } }

func (m *miner) find(item string) *find {
	for i := range livingOf(m.Bot).finds.all {
		if f := &livingOf(m.Bot).finds.all[i]; f.item == item {
			return f
		}
	}
	return nil
}

// diamonds is a wall 3 blocks beside the way, with three in it.
func diamonds(world *grid.Grid) {
	fill(world, 8, 1, 4, 12, 3, 6, "stone")
	fill(world, 9, 1, 4, 11, 1, 4, "diamond_ore")
}

func TestKnowsWhatItHasSeenAndTheWayThere(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		change func(*grid.Grid)
		tool   string
		count  int // -1 when it is not among the finds
		why    string
	}{
		{"beside the way", diamonds, "iron_pickaxe", 3, ""},
		{"the pickaxe does not get them", diamonds, "wooden_pickaxe", 0, "it does not give what the bot wants, or not with its tools"},
		{"not seen", func(w *grid.Grid) {
			diamonds(w)
			for x := 9; x <= 11; x++ {
				w.Change(cellAt(x, 1, 4), blocks.UnseenID)
			}
		}, "iron_pickaxe", -1, ""},
		{"behind what it does not break", func(w *grid.Grid) { diamonds(w); fill(w, 7, 1, 2, 13, 4, 3, "stone_bricks") }, "iron_pickaxe", 0,
			"this is beside it and not from nature"},
		{"up in the air", func(w *grid.Grid) { fill(w, 9, 12, 4, 11, 12, 4, "diamond_ore") }, "iron_pickaxe", 3, "it is too far from where the bot gets"},
		{"one coal far away with 40", func(w *grid.Grid) { fill(w, 9, 1, 24, 9, 1, 24, "coal_ore") }, "iron_pickaxe", 1, "it is too far for so few"},
	} {
		world := meadow()
		c.change(world)
		m := startMiner(t, world, c.tool)
		m.Inventory.Slots[20] = protocol.Stack{Item: protocol.ItemNamed("coal"), Count: 40}
		m.lives(60, m.passes(6))
		item := "diamond"
		if c.why == "it is too far for so few" {
			item = "coal"
		}
		f := m.find(item)
		switch {
		case f == nil:
			if c.count >= 0 {
				t.Errorf("%s: it knows of none", c.name)
			}
		case f.count != c.count || f.why != c.why || f.isWorthIt() != (c.why == ""):
			t.Errorf("%s: %v, %q, worth %.0f, %d ticks", c.name, f, f.why, f.worth, f.ticks)
		}
	}
}

// It hears of each block, so a new one counts at once, and one that is gone does not any more.
func TestFindsComeIntoSightAndGo(t *testing.T) {
	t.Parallel()
	m := startMiner(t, meadow(), "iron_pickaxe")
	m.lives(60, m.passes(4))
	if f := m.find("diamond"); f != nil {
		t.Error(f)
	}
	fill(m.Grid, 9, 1, 4, 11, 1, 4, "diamond_ore")
	m.lives(2*soonestFinds, func() bool { return m.find("diamond") != nil })
	if f := m.find("diamond"); f == nil || f.count != 3 || f.seen <= 0 {
		t.Error("not at once", f)
	}
	fill(m.Grid, 9, 1, 4, 10, 1, 4, "air")
	m.lives(3*nextFinds, func() bool { m.isOff = false; return m.find("diamond").count == 1 })
	if f := m.find("diamond"); f.count != 1 {
		t.Error("two of them are gone", f)
	}
}

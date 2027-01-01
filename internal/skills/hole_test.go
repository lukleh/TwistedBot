package skills

import (
	"context"
	"slices"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// getsAlone is the bot on its own that gets so many, as the planner lets it.
func (q *quarry) getsAlone(item string, count, ticks int) bot.Outcome {
	q.t.Helper()
	order := getMore(item, count)
	order.Skill = liveAlone
	return q.ends(order, ticks)
}

func (q *quarry) laid() []geom.Cell { return placesOf(q.Bot).laid[q.Dimension.Name] }

// Where the bot of a player stood on the 1st of January: in a hole that it had dug for ore, with more ore under its feet and
// water in the rock beside. The way out leads over the edge of the hole.
var (
	inItsHole = cellAt(0, minesAt-1, 2)
)

func onOreInAHole(t *testing.T, change func(*grid.Grid), things ...string) *quarry {
	q := inRockAt(t, minesAt, func(world *grid.Grid) {
		fill(world, -1, minesAt, 1, 1, minesAt+1, 1, "stone")
		fill(world, 0, minesAt, 1, 0, minesAt+1, 1, "air")
		fill(world, 0, minesAt-1, 2, 0, minesAt+1, 2, "air")
		testworld.Put(world, inItsHole.Offset(0, -1, 0), "iron_ore")
		change(world)
	}, things...)
	q.Body.Position = middle(inItsHole)
	q.hideAll(cellAt(-20, minesAt-12, -20), cellAt(20, minesAt+8, 20))
	fill(q.Grid, 2, minesAt, 1, 2, minesAt+2, 1, "water")
	return q
}

func TestTakesTheOreUnderItsFeet(t *testing.T) {
	t.Parallel()
	ore := inItsHole.Offset(0, -1, 0)
	for _, c := range []struct {
		name   string
		change func(*grid.Grid)
		blocks int
		count  int // that it gets
		digs   bool
	}{
		{"with plenty of blocks", asItIs, 64, 1, true},
		{"with one", asItIs, 1, 1, true},
		{"without any, it digs one first", asItIs, 0, 1, true},
		{"without any, in rock that it does not dig", func(w *grid.Grid) {
			fill(w, -20, minesAt-12, -20, 20, minesAt+8, 20, "obsidian")
			fill(w, 0, minesAt, 0, 0, minesAt+1, 2, "air")
			testworld.Put(w, inItsHole, "air")
			testworld.Put(w, ore, "iron_ore")
		}, 0, 0, false},
		{"one more below", func(w *grid.Grid) { testworld.Put(w, ore.Offset(0, -1, 0), "iron_ore") }, 64, 2, true},
		{"one more beside it", func(w *grid.Grid) { testworld.Put(w, ore.Offset(0, 0, 1), "iron_ore") }, 64, 2, true},
		{"lava below", func(w *grid.Grid) { testworld.Put(w, ore.Offset(0, -1, 0), "lava") }, 64, 0, true},
		{"an abyss below", func(w *grid.Grid) { fill(w, ore.X, ore.Y-9, ore.Z, ore.X, ore.Y-1, ore.Z, "air") }, 64, 0, true},
	} {
		q := onOreInAHole(t, c.change, "stone_pickaxe")
		if c.blocks > 0 {
			q.has("cobblestone", c.blocks)
		}
		lowest := q.Body.Position.Y
		q.EachTick(func() { lowest = min(lowest, q.Body.Position.Y) })
		outcome := q.getsAlone("raw_iron", max(1, c.count), 1500)
		if digs := slices.Contains(q.cells(), ore); digs != c.digs || q.held("raw_iron") != c.count {
			t.Errorf("%s: it has %d, dug %v, laid %v: %v", c.name, q.held("raw_iron"), q.broken, q.laid(), outcome)
		}
		if c.blocks > 0 && len(q.broken) != max(1, c.count) {
			t.Error(c.name, "it has dug more than the ore", q.broken)
		}
		if lowest < float64(ore.Y+1-c.count)-0.01 {
			t.Error(c.name, "it was down to", lowest)
		}
		laid := len(q.laid())
		q.comesUp(cellAt(0, minesAt, 0))
		if len(q.laid()) != laid {
			t.Error(c.name, "there was no way back without more blocks")
		}
		t.Log(c.name, q.Ticks, q.broken, q.laid(), outcome)
	}
}

// The ore is the only floor of a tunnel. From there the bot sees three blocks down.
func TestTakesAVeinThatGoesDown(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		depth int
		below string
		count int
	}{{1, "stone", 1}, {2, "stone", 2}, {3, "stone", 3}, {1, "lava", 0}, {2, "lava", 0}, {1, "air", 0}} {
		q := inRockAt(t, minesAt, func(world *grid.Grid) {
			fill(world, -1, minesAt, -1, 1, minesAt+1, 1, "stone")
			fill(world, 0, minesAt, -4, 0, minesAt+1, 4, "air")
			fill(world, 0, minesAt-c.depth-9, 2, 0, minesAt-c.depth-1, 2, c.below)
			fill(world, 0, minesAt-c.depth, 2, 0, minesAt-1, 2, "iron_ore")
		}, "stone_pickaxe")
		q.hideAll(cellAt(-20, minesAt-14, -20), cellAt(20, minesAt+8, 20))
		q.has("cobblestone", 20)
		outcome := q.getsAlone("raw_iron", c.depth, 1500)
		if q.held("raw_iron") != c.count || len(q.broken) != c.depth {
			t.Error(c, q.held("raw_iron"), q.broken, q.laid(), outcome)
		}
		laid := len(q.laid())
		for _, end := range []int{4, -4} { // wherever it has come from
			q.comesUp(cellAt(0, minesAt, end))
		}
		if len(q.laid()) != laid || laid > c.depth {
			t.Error(c, "it has laid", q.laid())
		}
		t.Log(c, q.Ticks, q.laid())
	}
}

// It sees the lava below the ore through a crack, and does not open a way for it.
func TestLeavesOreOverLavaThatItSees(t *testing.T) {
	t.Parallel()
	q := onOreInAHole(t, asItIs, "stone_pickaxe")
	testworld.Put(q.Grid, inItsHole.Offset(0, -2, 0), "lava")
	q.has("cobblestone", 64)
	q.getsAlone("raw_iron", 1, 1500)
	if len(q.broken) > 0 {
		t.Error(q.broken)
	}
}

// The ore carries a step of its stairs, and the bot sees it from the next one below. It did not take it, as the way up would
// be gone.
func TestTakesTheOreUnderItsStairs(t *testing.T) {
	t.Parallel()
	ore, below := inItsHole.Offset(0, -1, 0), inItsHole.Offset(0, -1, 1)
	q := onOreInAHole(t, func(w *grid.Grid) { fill(w, below.X, below.Y, below.Z, below.X, below.Y+2, below.Z, "air") }, "stone_pickaxe")
	q.Body.Position = middle(below)
	q.has("cobblestone", 9)
	q.wants(q.getsAlone("raw_iron", 1, 1500), "")
	if q.held("raw_iron") != 1 || len(q.broken) != 1 || !q.Grid.At(ore).IsFull {
		t.Error(q.held("raw_iron"), q.broken, q.laid())
	}
	laid := len(q.laid())
	q.comesUp(cellAt(0, minesAt, 0))
	q.comesUp(below)
	if len(q.laid()) != laid {
		t.Error("there was no way without more blocks")
	}
}

// A single piece at the end of a long tunnel. Coal it finds soon again, and iron it would have to look for under the ground.
func TestLeavesWhatCostsMoreThanItIsWorth(t *testing.T) {
	t.Parallel()
	alone := func(order bot.Order) bot.Order { order.Skill = liveAlone; return order }
	for _, c := range []struct {
		name, item, ore string
		far             int
		order           bot.Order
		wants           bool
	}{
		{"coal, near", "coal", "coal_ore", 4, alone(getMore("coal", 1)), true},
		{"coal, far", "coal", "coal_ore", 13, alone(getMore("coal", 1)), false},
		{"coal, far, for somebody", "coal", "coal_ore", 13, getMore("coal", 1), true},
		{"iron, far, when it looks for it", "raw_iron", "iron_ore", 10, alone(lookUnderGround("raw_iron", 1)), true},
	} {
		at := cellAt(1+c.far, minesAt, 0)
		q := inRockAt(t, minesAt, func(world *grid.Grid) {
			testworld.Put(world, at, c.ore)
			testworld.Put(world, at.Offset(0, 1, 0), "air") // it sees it, and no way leads there
		}, "stone_pickaxe")
		q.ends(c.order, 3000)
		if got := q.held(c.item) > 0; got != c.wants || !got && len(q.broken) > 0 || len(q.broken) > 2*c.far+2 {
			t.Error(c.name, "it has", q.held(c.item), "and dug", len(q.broken))
		}
		if c.wants {
			continue
		}
		_, from := newGround(q.Bot, c.item)
		if g := from.(*groundSource); !g.refused()[at] {
			t.Error(c.name, "it looks for a tunnel to it again and again")
		} else if q.Body.Position.X += nearHole + 1; g.refused()[at] {
			t.Error(c.name, "nearer to it it does not think again")
		}
	}
}

// It walked 60 blocks to other coal and left that which needed one step of digging.
func TestTakesWhatIsNearBeforeWhatIsFar(t *testing.T) {
	t.Parallel()
	near := cellAt(4, minesAt, 0)
	q := inRockAt(t, minesAt, func(world *grid.Grid) {
		fill(world, 0, minesAt, -60, 0, minesAt+1, 0, "air")
		testworld.Put(world, cellAt(1, minesAt, -60), "coal_ore")
		testworld.Put(world, near, "coal_ore")
		testworld.Put(world, near.Offset(0, 1, 0), "air")
	}, "stone_pickaxe")
	q.wants(q.getsAlone("coal", 1, 3000), "")
	if cells := q.cells(); len(cells) == 0 || cells[len(cells)-1] != near {
		t.Error(cells)
	}
}

// With its only block it shut out the water behind the second ore, and then it had none to come out again.
func TestKeepsABlockForWhatFlowsIn(t *testing.T) {
	t.Parallel()
	ore := inItsHole.Offset(0, -1, 0)
	for blocks, count := range map[int]int{1: 1, 2: 2} {
		q := onOreInAHole(t, func(w *grid.Grid) {
			testworld.Put(w, ore.Offset(0, 0, 1), "iron_ore")
			testworld.Put(w, ore.Offset(0, 0, 2), "water")
		}, "stone_pickaxe")
		q.has("cobblestone", blocks)
		outcome := q.getsAlone("raw_iron", 2, 1500)
		if here := q.Body.Position.Cell(); q.held("raw_iron") != count || len(q.broken) != count || !q.leads(here, cellAt(0, minesAt, 0)) {
			t.Error(blocks, "it has", q.held("raw_iron"), q.broken, q.laid(), "and is at", here, outcome)
		}
	}
}

// leads is whether a way goes there without a hand on any block.
func (q *quarry) leads(from, to geom.Cell) bool {
	return path.Find(context.Background(), q.Grid.Freeze(), path.Query{Start: from, Goals: []geom.Cell{to}}).Outcome == path.Found
}

// A vein in the floor of a narrow tunnel that is longer than one block. Only over the first one there was a floor again, and
// the bot had cut its own way home.
func TestLeavesAFloorOverAWholeVein(t *testing.T) {
	t.Parallel()
	home, end := cellAt(0, minesAt, -4), cellAt(0, minesAt, 8)
	for _, c := range []struct{ long, deep, from, blocks int }{
		{2, 2, 7, 64}, {2, 2, 0, 64}, {2, 3, 0, 64}, {3, 2, 7, 64}, {3, 1, 0, 64}, {2, 2, 7, 2},
	} {
		q := inRockAt(t, minesAt, func(world *grid.Grid) {
			fill(world, -1, minesAt, -1, 1, minesAt+1, 1, "stone")
			fill(world, 0, minesAt, home.Z, 0, minesAt+1, end.Z, "air")
			fill(world, 0, minesAt-c.deep, 2, 0, minesAt-1, 1+c.long, "iron_ore")
		}, "stone_pickaxe")
		q.Body.Position = middle(cellAt(0, minesAt, c.from))
		q.hideAll(cellAt(-20, minesAt-14, -20), cellAt(20, minesAt+8, 20))
		q.has("cobblestone", c.blocks)
		outcome := q.getsAlone("raw_iron", c.long*c.deep, 4000)
		if c.blocks >= c.long*c.deep && (q.held("raw_iron") != c.long*c.deep || len(q.broken) != c.long*c.deep) {
			t.Error(c, "it has", q.held("raw_iron"), q.broken, outcome)
		}
		if here := q.Body.Position.Cell(); !q.leads(home, end) || !q.leads(end, home) || !q.leads(here, home) {
			t.Error(c, "the tunnel is cut, the bot is at", here, "and has laid", q.laid())
		}
		t.Log(c, q.Ticks, q.held("raw_iron"), q.laid(), outcome)
	}
}

// One piece of coal that is nearer, and not worth the way, was the only one that it asked about.
func TestTakesAVeinBehindASinglePiece(t *testing.T) {
	t.Parallel()
	single := cellAt(9, minesAt, 0)
	q := inRockAt(t, minesAt, func(world *grid.Grid) {
		fill(world, -12, minesAt, -1, -11, minesAt+1, 1, "coal_ore")
		fill(world, -12, minesAt+2, -1, -11, minesAt+2, 1, "air") // it sees them, and no way leads there
		testworld.Put(world, single, "coal_ore")
		testworld.Put(world, single.Offset(0, 1, 0), "air")
	}, "stone_pickaxe")
	outcome := q.getsAlone("coal", 6, 4000)
	if q.held("coal") < 6 || slices.Contains(q.cells(), single) {
		t.Error(q.held("coal"), q.broken, outcome)
	}
}

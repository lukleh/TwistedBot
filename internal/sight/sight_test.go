package sight_test

import (
	"testing"
	"time"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/sight"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// nothing is a world of which nobody has seen anything.
func nothing(world *grid.Grid) *grid.Grid {
	known := grid.New()
	for _, column := range world.Columns() {
		known.Load(grid.Hide(world.Chunk(column), nil))
	}
	return known
}

// looks several times from the place, as the bot does, and returns what is known then.
func looks(world *grid.Grid, eyes geom.Vec) *grid.Grid {
	known := nothing(world)
	for seed := range uint64(8) {
		for _, cell := range sight.Look(&world.View, &known.View, eyes, seed) {
			known.Change(cell, world.At(cell).ID)
		}
	}
	return known
}

func top(world *grid.Grid, x, z int) geom.Cell {
	for y := 100; ; y-- {
		if !world.At(geom.Cell{X: x, Y: y - 1, Z: z}).IsAir {
			return geom.Cell{X: x, Y: y, Z: z}
		}
	}
}

func TestSeesOnlyWhatAPlayerWould(t *testing.T) {
	world := testworld.Flat()
	at := top(world, 8, 8)
	put := func(x, y, z int, block string) geom.Cell {
		cell := at.Offset(x, y, z)
		testworld.Put(world, cell, block)
		return cell
	}
	testworld.Fill(world, at.Offset(-5, 0, 4), at.Offset(5, 5, 7), "stone") // a hill with a wall towards the bot
	eyes := at.Vec().Offset(0.5, 1.62, 0.5)
	cases := map[string]struct {
		cell geom.Cell
		sees bool
	}{
		"ore in the wall":      {put(-1, 1, 4, "iron_ore"), true},
		"ore one block deeper": {put(1, 1, 5, "diamond_ore"), false},
		"a closed cave":        {put(3, 1, 5, "air"), false},
		"behind glass":         {(func() geom.Cell { put(-3, 1, 4, "glass"); return put(-3, 1, 5, "gold_ore") })(), true},
		"behind a leaf":        {(func() geom.Cell { put(-4, 1, 4, "oak_leaves"); return put(-4, 1, 5, "gold_ore") })(), true},
		"behind lava":          {(func() geom.Cell { put(0, 3, 4, "lava"); return put(0, 3, 5, "gold_ore") })(), false},
		"behind a fence": {(func() geom.Cell {
			put(0, 1, 4, "oak_fence[east=false,north=false,south=false,waterlogged=false,west=false]")
			return put(0, 1, 5, "coal_ore")
		})(), true},
		"the ground under grass": {at.Offset(2, -2, 0), false},
		"the ground":             {at.Offset(2, -1, 0), true},
		"behind the hill":        {put(0, 0, 9, "chest"), false},
		"the other end":          {at.Offset(-6, -1, -7), true},
	}
	known := looks(world, eyes)
	for name, c := range cases {
		if got := known.At(c.cell) == world.At(c.cell); got != c.sees {
			t.Errorf("%s: seen is %v", name, got)
		}
		if got := sight.CanSee(&world.View, eyes, c.cell); got != c.sees {
			t.Errorf("%s: can see is %v", name, got)
		}
	}
}

// What is not known hides what is behind it, so nobody can ask the known world for more.
func TestUnseenIsNotSeenThrough(t *testing.T) {
	world := testworld.Flat()
	at := top(world, 8, 8)
	known := nothing(world)
	if hit, ok := known.Ray(at.Vec().Offset(.5, .5, .5), geom.Vec{Y: -1}, 5, false); !ok || hit.State != blocks.Unseen {
		t.Error(hit, ok)
	}
}

// The bot remembers what it has seen when the server sends the chunk again.
func TestHideKeepsWhatWasSeen(t *testing.T) {
	world := testworld.Flat()
	at := top(world, 8, 8)
	known := nothing(world)
	known.Change(at, world.At(at).ID)
	column := grid.ColumnOf(at.X, at.Z)
	again := grid.New()
	again.Load(grid.Hide(world.Chunk(column), grid.SeenOf(known.Chunk(column))))
	if again.At(at) != world.At(at) || again.At(at.Offset(0, -1, 0)) != blocks.Unseen {
		t.Error(again.At(at), again.At(at.Offset(0, -1, 0)))
	}
}

func TestLookIsQuick(t *testing.T) {
	world := testworld.Flat()
	known := nothing(world)
	begin := time.Now()
	sight.Look(&world.View, &known.View, top(world, 8, 8).Vec().Offset(.5, 1.62, .5), 1)
	if took := time.Since(begin); took > slower*time.Second {
		t.Error(took)
	} else {
		t.Log(took)
	}
}

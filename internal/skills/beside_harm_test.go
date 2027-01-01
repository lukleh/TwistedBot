package skills

import (
	"slices"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// The bot jumped up a step with lava beside it, drifted to the side in the air, and burned to death.
func TestKeepsAwayFromWhatHurtsAtItsSide(t *testing.T) {
	from, to := geom.Cell{Y: 1}, geom.Cell{X: 10, Y: 1}
	beside := func(way []geom.Cell) bool {
		return slices.ContainsFunc(way, func(c geom.Cell) bool { return c.X >= 4 && c.X <= 6 && c.Z <= 0 })
	}
	for _, c := range []struct {
		what, block string
		resists     bool // fire
		isNarrow    bool // there is only the way past it
		isBeside    bool
	}{
		{"nothing", "air", false, false, true},
		{"lava", "lava", false, false, false},
		{"fire", "fire", false, false, false},
		{"cactus", "cactus", false, false, false},
		{"lava does not hurt it", "lava", true, false, true},
		{"cactus hurts it also then", "cactus", true, false, false},
		{"the only way", "lava", false, true, true},
	} {
		world := testworld.New(5, "stone")
		testworld.Fill(world, geom.Cell{X: -2, Y: 1, Z: -2}, geom.Cell{X: 12, Y: 3, Z: -1}, "stone")
		if c.isNarrow {
			testworld.Fill(world, geom.Cell{X: -2, Y: 1, Z: 1}, geom.Cell{X: 12, Y: 3, Z: 2}, "stone")
		}
		testworld.Put(world, geom.Cell{X: 5, Y: 1, Z: -1}, c.block)
		f := fieldAt(t, world, from)
		if c.resists {
			f.Status.Effects = map[string]int{"fire_resistance": 0}
		}
		var found path.Result
		f.Jobs.Give(bot.Order{Skill: "test", Title: "test", Run: func(j *bot.Job) {
			found = Search(j, path.Query{Start: from, Goals: []geom.Cell{to}})
		}})
		for range 5 {
			f.tick()
		}
		if found.Outcome != path.Found || beside(found.Way) != c.isBeside {
			t.Error(c.what, found.Outcome, found.Way)
		}
	}
}

// In the air the bot cannot hold against what it drifts to. As it was in the cave: lava beside the upper cell only.
func TestHarmBesideAJumpCostsMore(t *testing.T) {
	world := testworld.New(5, "stone")
	testworld.Put(world, geom.Cell{X: 1, Y: 1}, "stone")
	testworld.Put(world, geom.Cell{X: 1, Y: 2, Z: -1}, "lava")
	testworld.Put(world, geom.Cell{X: 2, Y: 1}, "stone")
	f := fieldAt(t, world, geom.Cell{Y: 1})
	price, _ := priceOfDangers(f.Bot, &f.Grid.View)
	space := path.NewSpace(&f.Grid.View)
	low, up, next := space.At(geom.Cell{Y: 1}), space.At(geom.Cell{X: 1, Y: 2}), space.At(geom.Cell{X: 2, Y: 2})
	if jump, walk := price(low, up), price(up, next); walk <= 0 || jump <= walk {
		t.Error(jump, walk)
	}
	if away := price(low, space.At(geom.Cell{Z: 1, Y: 1})); away != 0 {
		t.Error("nothing is beside it there", away)
	}
}

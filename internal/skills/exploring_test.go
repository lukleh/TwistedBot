package skills

import (
	"math"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

func explorer(t *testing.T, world *grid.Grid, at geom.Cell) *quarry {
	q := openQuarry(t, world, at)
	return q
}

func (q *quarry) explores() geom.Cell {
	q.t.Helper()
	q.wants(q.ends(Explore(), 10000), "")
	return standsOn(q.Bot).cell
}

func flatDistance(a, b geom.Cell) float64 { return math.Hypot(float64(a.X-b.X), float64(a.Z-b.Z)) }

func TestExploresAlwaysAnotherPlace(t *testing.T) {
	q := explorer(t, testworld.New(12, "stone"), cellAt(0, 1, 0))
	places := []geom.Cell{cellAt(0, 1, 0)}
	for range 4 {
		here := q.explores()
		for _, place := range places {
			if flatDistance(here, place) < 16 {
				t.Error(here, places)
			}
		}
		places = append(places, here)
	}
}

// It looked for animals in a cave, and went deeper and deeper. What is closed behind it does not stop it: it digs out, and
// where it cannot dig it goes on in the cave.
func TestExploresUnderTheOpenSky(t *testing.T) {
	for _, c := range []struct {
		rock            string
		isClosed, stays bool
	}{{"stone", false, false}, {"stone", true, false}, {"bedrock", true, true}} {
		world := testworld.New(6, "stone")
		fill(world, -90, 1, -90, 20, 9, 90, c.rock)
		fill(world, -85, 1, -3, 20, 3, 3, "air")
		q := startWithMemory(t, world, cellAt(30, 1, 0))
		into := bot.Order{Skill: "test", Title: "test", Run: func(j *bot.Job) { (&Trip{Goals: []geom.Cell{cellAt(-50, 1, 0)}}).Go(j) }}
		q.wants(q.ends(into, 3000), "")
		seen := map[grid.Column]bool{} // the land where it has come from, so that there is more to see beyond the end of the cave
		for _, c := range q.Grid.Columns() {
			for far := range 12 {
				seen[grid.Column{X: c.X + far, Z: c.Z}] = true
			}
		}
		exploredBy(q.Bot).seen["overworld"] = seen
		if c.isClosed {
			fill(world, 10, 1, -3, 10, 3, 3, "bedrock")
		}
		q.wants(q.ends(bot.Order{Skill: liveAlone, Title: "test", Run: explore}, 10000), "")
		if here := standsOn(q.Bot).cell; isUnderGround(&q.Grid.View, here) != c.stays {
			t.Errorf("%+v: %v", c, here)
		}
	}
}

// On open ground it had gone 150 blocks in one direction, and then in a circle back to where it had begun.
func TestExploresOnOutwards(t *testing.T) {
	for _, side := range sidesOfCell {
		q := explorer(t, testworld.New(3, "stone"), cellAt(0, 1, 0))
		known := exploredBy(q.Bot)
		for far := 0; far < 150; far += 8 {
			known.places["overworld"] = append(known.places["overworld"], cellAt(-side.X*far, 1, -side.Z*far))
		}
		known.seen["overworld"] = map[grid.Column]bool{}
		for _, c := range q.Grid.Columns() {
			for back := range 10 {
				known.seen["overworld"][grid.Column{X: c.X - side.X*back, Z: c.Z - side.Z*back}] = true
			}
		}
		if here := q.explores(); here.X*side.X+here.Z*side.Z < 25 {
			t.Error(side, here)
		}
	}
}

// The bot sees farther than it walks. On this side it was in no place, but it saw all from the others.
func TestExploresWhereItHasNotSeenTheLand(t *testing.T) {
	for _, side := range []int{1, -1} {
		q := explorer(t, testworld.New(3, "stone"), cellAt(0, 1, 0))
		seen := map[grid.Column]bool{}
		for _, c := range q.Grid.Columns() {
			for far := range 10 {
				seen[grid.Column{X: c.X + side*far, Z: c.Z}] = true
			}
		}
		exploredBy(q.Bot).seen["overworld"] = seen
		if here := q.explores(); here.X*side > -10 {
			t.Error(side, here)
		}
	}
}

// Trees grow and animals come. It had stopped looking for good.
func TestExploresAgainWhenItHasBeenEverywhere(t *testing.T) {
	world := testworld.Flat()
	fill(world, -6, 1, -6, 14, 2, 6, "stone")
	fill(world, -5, 1, -5, 13, 2, 5, "air")
	q := explorer(t, world, cellAt(0, 1, 0))
	if here := q.explores(); here.X != 13 {
		t.Error(here)
	}
	for range 6 {
		q.explores()
	}
	if places := exploredBy(q.Bot).places["overworld"]; len(places) > 20 {
		t.Error(len(places))
	}
}

func TestNowhereToExplore(t *testing.T) {
	world := testworld.Flat()
	fill(world, -3, 1, -3, 3, 2, 3, "stone_bricks")
	fill(world, -2, 1, -2, 2, 2, 2, "air")
	q := explorer(t, world, cellAt(0, 1, 0))
	q.wants(q.ends(Explore(), 1000), routine.NoPath)
}

// All around is two blocks lower.
func TestExploresOnlyWhereItComesBackFrom(t *testing.T) {
	world := testworld.Flat()
	fill(world, -32, 0, -32, 31, 0, 31, "air")
	fill(world, -32, -2, -32, 31, -2, 31, "stone")
	fill(world, -10, 0, -3, 3, 0, 3, "stone")
	q := explorer(t, world, cellAt(0, 1, 0))
	if here := q.explores(); here.Y != 1 || here.X != -10 {
		t.Error(here)
	}
}

// From a treetop, for example. Not deeper than what does not hurt.
func TestJumpsDownWhenThereIsNothingElse(t *testing.T) {
	world := testworld.New(2, "")
	fill(world, -32, -8, -32, 0, -8, 31, "stone")
	fill(world, 1, -3, -32, 31, -3, 31, "stone")
	fill(world, -3, 0, -3, 3, 0, 3, "stone")
	q := explorer(t, world, cellAt(0, 1, 0))
	if here := q.explores(); here.Y != -2 {
		t.Error(here)
	}
}

func TestExploresOnlyLand(t *testing.T) {
	world := testworld.Flat() // an island in a lake
	fill(world, -32, 0, -32, 31, 0, 31, "water")
	fill(world, -32, -1, -32, 31, -1, 31, "stone")
	fill(world, -10, 0, -10, 12, 0, 10, "stone")
	q := explorer(t, world, cellAt(0, 1, 0))
	if here := q.explores(); here.Y != 1 {
		t.Error(here)
	}
	world = testworld.New(2, "") // a ladder in the air
	fill(world, 0, 0, 0, 7, 0, 0, "stone")
	fill(world, 9, 0, 0, 9, 9, 0, "stone")
	fill(world, 8, 1, 0, 8, 4, 0, "ladder[facing=west]")
	q = explorer(t, world, cellAt(0, 1, 0))
	q.wants(q.ends(Explore(), 1000), routine.NoPath)
}

// The sea is deep, and land is farther away than one leg.
func TestSwimsWhenThereIsOnlyTheSea(t *testing.T) {
	world := testworld.New(3, "")
	fill(world, -48, -8, -48, 47, 0, 47, "water")
	fill(world, -46, -8, -46, -40, 0, -40, "stone")
	fill(world, 30, -8, 30, 47, 0, 47, "stone")
	q := explorer(t, world, cellAt(-43, 1, -43))
	if here := q.explores(); here.X < 30 || here.Z < 30 || here.Y != 1 {
		t.Error(here)
	}
}

func aCorridor(from, to int) *grid.Grid {
	world := testworld.Flat()
	fill(world, from-1, 1, -1, to+1, 2, 1, "stone")
	fill(world, from, 1, 0, to, 2, 0, "air")
	return world
}

// The water comes to the longer end while the bot goes there.
func TestExploresElsewhereWhenThePlaceIsFlooded(t *testing.T) {
	q := explorer(t, aCorridor(-10, 13), cellAt(0, 1, 0))
	q.EachTick(func() {
		if q.Body.Position.X > 5 {
			testworld.Put(q.Grid, cellAt(13, 1, 0), "water")
		}
	})
	if here := q.explores(); here.X != -10 {
		t.Error(here)
	}
}

// Another side the next time, not only another place on the same one. Another dimension is new.
func TestExploresAnotherSide(t *testing.T) {
	q := explorer(t, aCorridor(-10, 13), cellAt(0, 1, 0))
	if here := q.explores(); here.X != 13 {
		t.Error(here)
	}
	q.Body.Position = middle(cellAt(0, 1, 0))
	if here := q.explores(); here.X != -10 {
		t.Error(here)
	}
	q.Body.Position = middle(cellAt(0, 1, 0))
	q.Dimension.Name = "the_nether"
	if here := q.explores(); here.X != 13 {
		t.Error(here)
	}
}

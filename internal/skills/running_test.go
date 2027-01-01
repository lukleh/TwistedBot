package skills

import (
	"fmt"
	"math/rand/v2"
	"runtime"
	"sync"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

const (
	roughWorlds = 400 / slower
	roughLength = 24
	pit         = 6 // blocks deep, it does not get out again
)

// roughGround is up and down a little, with slabs, walls, pits and lava, more or less of them. Every other one has more
// pits and nothing that is as high as a block.
func roughGround(number int) *grid.Grid {
	r := rand.New(rand.NewPCG(11, uint64(number)))
	g := testworld.New(2, "")
	testworld.Fill(g, geom.Cell{X: -4, Y: -pit - 1, Z: -6}, geom.Cell{X: roughLength + 4, Y: 0, Z: 6}, "stone")
	rough := 1 + number%8*5 // of 100 cells
	for x := 1; x < roughLength; x++ {
		for z := -6; z <= 6; z++ {
			cell := geom.Cell{X: x, Y: 1, Z: z}
			if r.IntN(100) >= rough {
				continue
			}
			switch r.IntN(6 - number%2*2) {
			case 0, 1:
				testworld.Fill(g, cell.Offset(0, -pit, 0), cell.Offset(0, -1, 0), "air")
			case 2:
				testworld.Put(g, cell.Offset(0, -1, 0), "lava")
			case 3:
				testworld.Put(g, cell, "stone_slab[type=bottom]")
			case 4:
				testworld.Put(g, cell, "stone")
			case 5:
				testworld.Fill(g, cell, cell.Offset(0, 2, 0), "stone")
			}
		}
	}
	return g
}

// crosses the rough ground. It is hurt when it touches lava or falls into a pit.
func crosses(t *testing.T, number, food int) (ticks int, isThere, isHurt bool) {
	g := start(t, roughGround(number), geom.Cell{Y: 1})
	g.Status.Food = food
	order := trip(geom.Cell{X: roughLength, Y: 1})
	g.Jobs.Give(order)
	for before := g.Ticks; ticks < 1500; ticks = g.Ticks - before {
		g.tick()
		isHurt = isHurt || g.Body.Position.Y < -1
		for _, block := range g.Grid.BlocksIn(g.Body.Box()) {
			isHurt = isHurt || block.State.IsHarmful
		}
		for _, outcome := range g.Jobs.History() {
			if outcome.Skill == order.Skill {
				return ticks, standsOn(g.Bot) == spot{geom.Cell{X: roughLength, Y: 1}, true}, isHurt
			}
		}
	}
	return ticks, false, isHurt
}

// To run is faster and as safe as to walk, over ground of all kinds. With food for less than to heal it walks.
func TestRunsAsSafelyAsItWalks(t *testing.T) {
	type found struct {
		ticks           [2]int
		isThere, isHurt [2]bool
	}
	worlds, next := make([]found, roughWorlds), make(chan int)
	var working sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		working.Go(func() {
			for number := range next {
				here := &worlds[number]
				for i, food := range [2]int{healsFrom - 1, healsFrom} {
					here.ticks[i], here.isThere[i], here.isHurt[i] = crosses(t, number, food)
				}
			}
		})
	}
	for number := range worlds {
		next <- number
	}
	close(next)
	working.Wait()

	var ticks, there, hurt [2]int
	for number, world := range worlds {
		for i := range 2 {
			if world.isThere[i] {
				there[i]++
			}
			if world.isHurt[i] {
				hurt[i]++
				t.Logf("world %d: hurt, %d", number, i)
			}
			if world.isThere[0] && world.isThere[1] {
				ticks[i] += world.ticks[i]
			}
		}
	}
	t.Logf("walking and running: %v of %d get there, %v are hurt, %v ticks", there, roughWorlds, hurt, ticks)
	if there[1] < there[0] || hurt[1] > hurt[0] || there[1] < roughWorlds/2 {
		t.Error("it is not as safe to run")
	}
	if float64(ticks[1]) > 0.9*float64(ticks[0]) {
		t.Error("it is not faster to run")
	}
}

// Over open ground it jumps while it runs, which is faster still. Not under a ceiling that would cut the jump, and not on
// a field, which it would spoil.
func TestLeapsOverOpenGround(t *testing.T) {
	from, to := geom.Cell{X: -25, Y: 1}, geom.Cell{X: 25, Y: 1, Z: 5}
	crosses := func(world *grid.Grid, food int) (ticks, leaps int) {
		g := start(t, world, from)
		g.Status.Food = food
		g.Jobs.Give(trip(to))
		for wasOnGround := true; standsOn(g.Bot).cell != to; ticks++ {
			if ticks == 600 {
				t.Fatal("it is still at", g.Body.Position)
			}
			g.tick()
			if wasOnGround && !g.Body.OnGround {
				leaps++
			}
			wasOnGround = g.Body.OnGround
		}
		return ticks, leaps
	}
	low, high, field := testworld.Flat(), testworld.Flat(), testworld.Flat()
	testworld.Fill(low, geom.Cell{X: -32, Y: 4, Z: -32}, geom.Cell{X: 31, Y: 4, Z: 31}, "stone")
	testworld.Fill(high, geom.Cell{X: -32, Y: 5, Z: -32}, geom.Cell{X: 31, Y: 5, Z: 31}, "stone")
	testworld.Fill(field, geom.Cell{X: -23, Y: 0, Z: -32}, geom.Cell{X: 22, Y: 0, Z: 31}, "farmland")

	walked, leaps := crosses(testworld.Flat(), healsFrom-1)
	if leaps != 0 {
		t.Error("it leaps without enough food")
	}
	for _, c := range []struct {
		name  string
		world *grid.Grid
		leaps bool
		part  float64 // of the time that it takes to walk
	}{
		{"open", testworld.Flat(), true, 0.7},
		{"under a high ceiling", high, true, 0.7},
		{"under a low ceiling", low, false, 0.85},
		{"on a field", field, false, 0.85},
	} {
		ticks, leaps := crosses(c.world, healsFrom)
		if leaps > 5 != c.leaps || leaps > 0 != c.leaps || float64(ticks) > c.part*float64(walked) {
			t.Errorf("%s: %d leaps in %d ticks, and %d to walk", c.name, leaps, ticks, walked)
		}
	}
}

// Who leaps comes down where it has planned to: not in the lava or the hole behind its goal, behind a bend, or beside the
// way, from whatever distance it begins.
func TestLeapsNotTooFar(t *testing.T) {
	for _, danger := range []string{"lava", "air"} {
		for far := 4; far <= 22; far++ {
			world := testworld.New(2, "")
			testworld.Fill(world, geom.Cell{X: -30, Y: -pit, Z: -30}, geom.Cell{X: 30, Y: 0, Z: 30}, "stone")
			testworld.Fill(world, geom.Cell{X: -25, Y: -pit + 1, Z: -25}, geom.Cell{X: 30, Y: 0, Z: 30}, danger)
			testworld.Fill(world, geom.Cell{X: -22, Y: 0, Z: -1}, geom.Cell{X: -22 + far, Y: 0, Z: 1}, "stone") // there
			testworld.Fill(world, geom.Cell{X: -22 + far, Y: 0, Z: -1}, geom.Cell{X: -20 + far, Y: 0, Z: far}, "stone")
			g, goal := start(t, world, geom.Cell{X: -22, Y: 1}), geom.Cell{X: -19 + far - 1, Y: 1, Z: far}
			g.Status.Food = healsFrom
			g.Jobs.Give(trip(goal))
			leaps, wasOnGround := 0, true
			for ticks := 0; standsOn(g.Bot) != (spot{goal, true}) && ticks < 600; ticks++ {
				g.tick()
				if wasOnGround && !g.Body.OnGround {
					leaps++
				}
				wasOnGround = g.Body.OnGround
				if g.Body.Position.Y < 0.9 {
					t.Fatalf("%s, %d blocks: it is down at %v", danger, far, g.Body.Position)
				}
			}
			for range 20 { // it does not slide over the edge either
				g.tick()
			}
			if standsOn(g.Bot) != (spot{goal, true}) || far > 12 && leaps == 0 {
				t.Errorf("%s, %d blocks: it is at %v after %d leaps", danger, far, g.Body.Position, leaps)
			}
		}
	}
}

// In a leap it was for a moment over the corner of a pit, and took the way for closed, though it came down well past it.
func TestLeapsPastTheCornerOfAPit(t *testing.T) {
	for z := 2; z <= 18; z += 4 {
		world := testworld.New(3, "")
		testworld.Fill(world, geom.Cell{X: -30, Y: -pit, Z: -30}, geom.Cell{X: 40, Y: 0, Z: 30}, "stone")
		testworld.Fill(world, geom.Cell{X: -9, Y: -1, Z: 3}, geom.Cell{X: 9, Y: 0, Z: 6}, "air")
		g, goal := start(t, world, geom.Cell{Y: 1}), geom.Cell{X: 30, Y: 1, Z: z}
		g.Status.Food = healsFrom
		arrives(t, g, goal, fmt.Sprintf("to %v", goal))
	}
}

// An order that comes while it runs and leaps began to search a way, and then the bot was not where that began.
func TestTurnsRoundInALeap(t *testing.T) {
	routine.ResultsAtOnce = false
	defer func() { routine.ResultsAtOnce = true }()
	for ticks := 15; ticks < 45; ticks += 2 {
		world := testworld.New(3, "")
		testworld.Fill(world, geom.Cell{X: -30, Y: 0, Z: -30}, geom.Cell{X: 40, Y: 0, Z: 30}, "stone")
		g := start(t, world, geom.Cell{Y: 1})
		g.Status.Food = healsFrom
		away := trip(geom.Cell{X: 38, Y: 1})
		away.Skill = "away"
		g.Jobs.Give(away)
		for before := g.Body.Position; g.Body.Position == before; { // until the first search is done
			g.tick()
		}
		for range ticks {
			g.tick()
		}
		arrives(t, g, geom.Cell{Y: 1}, fmt.Sprintf("back after %d ticks", ticks))
	}
}

func arrives(t *testing.T, g *game, goal geom.Cell, name string) {
	outcome := g.ends(trip(goal), 20000)
	if outcome.Reason != "" || standsOn(g.Bot) != (spot{goal, true}) {
		t.Errorf("%s: it is at %v, %s", name, g.Body.Position, outcome.Detail)
	}
}

// Near an animal that hides from who runs it has to walk, and so it does not leap there either.
func TestWalksAndDoesNotLeapWhereItMust(t *testing.T) {
	g := start(t, testworld.Flat(), geom.Cell{X: -25, Y: 1})
	g.Status.Food = healsFrom
	goal, far := geom.Cell{X: 25, Y: 1}, 0
	order := bot.Order{Skill: "trip", Title: "trip", Run: func(j *bot.Job) {
		(&Trip{Goals: []geom.Cell{goal}, MustWalk: func() bool { return g.Body.Position.X > 0 }}).Go(j)
	}}
	g.Jobs.Give(order)
	for ticks, wasOnGround := 0, true; standsOn(g.Bot).cell != goal; ticks++ {
		if ticks == 600 {
			t.Fatal("it is still at", g.Body.Position)
		}
		x := g.Body.Position.X
		g.tick()
		if leaps := wasOnGround && !g.Body.OnGround; leaps && x <= 0 {
			far++
		} else if x > 0 && (leaps || g.Body.IsSprinting) {
			t.Fatal("it runs or leaps at", g.Body.Position)
		}
		wasOnGround = g.Body.OnGround
	}
	if far == 0 {
		t.Error("it does not leap where it may")
	}
}

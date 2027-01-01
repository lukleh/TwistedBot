package skills

import (
	"math/rand/v2"
	"runtime"
	"sync"
	"testing"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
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
	rough := 6 + number%8*5 // of 100 cells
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

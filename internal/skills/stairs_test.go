package skills

import (
	"testing"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// flight of ten steps up to the east, each of that block, with stone under it.
func flight(block string) *grid.Grid {
	world := testworld.Flat()
	for i := range 10 {
		testworld.Fill(world, geom.Cell{X: 2 + i, Y: 1, Z: -1}, geom.Cell{X: 2 + i, Y: i, Z: 1}, "stone")
		testworld.Fill(world, geom.Cell{X: 2 + i, Y: 1 + i, Z: -1}, geom.Cell{X: 2 + i, Y: 1 + i, Z: 1}, block)
	}
	testworld.Fill(world, geom.Cell{X: 12, Y: 1, Z: -1}, geom.Cell{X: 16, Y: 10, Z: 1}, "stone")
	return world
}

// climbsUp to the goal and counts how often it is off the ground.
func climbsUp(t *testing.T, world *grid.Grid, food int, to geom.Cell) (ticks, jumps int) {
	g := start(t, world, geom.Cell{Y: 1})
	g.Status.Food = food
	g.Jobs.Give(trip(to))
	for wasOnGround := true; standsOn(g.Bot) != (spot{to, true}); ticks++ {
		if ticks == 1000 {
			t.Fatal("it is still at", g.Body.Position)
		}
		g.tick()
		if wasOnGround && !g.Body.OnGround {
			jumps++
		}
		wasOnGround = g.Body.OnGround
	}
	return ticks, jumps
}

// A player walks up stairs and jumps up blocks. It depends on the shape that is before it: from behind, stairs are as high
// as a block.
func TestWalksUpStairsWithoutJumping(t *testing.T) {
	top := geom.Cell{X: 14, Y: 11}
	stairs := func(facing, shape string) string {
		return "stone_brick_stairs[facing=" + facing + ",half=bottom,shape=" + shape + ",waterlogged=false]"
	}
	for _, food := range []int{healsFrom - 1, healsFrom} {
		low := flight(stairs("east", "straight")) // as low as the search allows it
		for i := range 10 {
			testworld.Fill(low, geom.Cell{X: 2 + i, Y: i + 5, Z: -1}, geom.Cell{X: 2 + i, Y: i + 5, Z: 1}, "stone")
		}
		if _, jumps := climbsUp(t, low, food, top); jumps > 0 {
			t.Errorf("food %d, under a low ceiling: %d jumps", food, jumps)
		}
		stone, _ := climbsUp(t, flight("stone"), food, top)
		for _, c := range []struct {
			name  string
			block string
			jumps bool
		}{
			{"stairs", stairs("east", "straight"), false},
			{"outer corner", stairs("east", "outer_left"), false},
			{"inner corner", stairs("east", "inner_left"), true}, // one half of it is as high as a block
			{"from behind", stairs("west", "straight"), true},
			{"from the side", stairs("north", "straight"), true},
			{"blocks", "stone", true},
			{"stairs upside down", "stone_brick_stairs[facing=east,half=top,shape=straight,waterlogged=false]", true},
		} {
			ticks, jumps := climbsUp(t, flight(c.block), food, top)
			t.Logf("food %d, %s: %d ticks, %d jumps, and %d ticks over blocks", food, c.name, ticks, jumps, stone)
			if jumps > 0 != c.jumps || !c.jumps && float64(ticks) > 0.75*float64(stone) {
				t.Errorf("food %d, %s: %d jumps in %d ticks, and %d ticks over blocks", food, c.name, jumps, ticks, stone)
			}
		}
	}
}

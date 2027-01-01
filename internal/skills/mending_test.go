package skills

import (
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// onItsStairs, which it has dug, is a bot that knows them, with an end at the bottom. They go down to the east.
func onItsStairs(t *testing.T, steps int) (q *quarry, top, bottom geom.Cell) {
	world := meadow()
	top, bottom = cellAt(-10, 1, 0), cellAt(-10+steps, 1-steps, 0)
	for n := 1; n <= steps; n++ {
		fill(world, top.X+n, 1-n, 0, top.X+n, 3-n, 0, "air")
	}
	q = openQuarry(t, world, top, "stone_pickaxe")
	known := placesOf(q.Bot)
	known.mines = map[string][]geom.Cell{q.Dimension.Name: {bottom}}
	for n := 0; n <= steps; n++ {
		at := cellAt(top.X+n, 1-n, 0)
		known.trailsOf(q.Bot).step(at)
		if n > 0 {
			known.dugStep(q.Bot, digStep{at.Offset(-1, 1, 0), at})
		}
	}
	return q, top, bottom
}

func (q *quarry) explodes(at geom.Cell, radius float64) {
	for x := -4; x <= 4; x++ {
		for y := -4; y <= 4; y++ {
			for z := -4; z <= 4; z++ {
				if cell := at.Offset(x, y, z); cell.Distance(at) <= radius {
					testworld.Put(q.Grid, cell, "air")
				}
			}
		}
	}
}

// A creeper has blown a hole into its stairs. A player with some stone mends them where he goes along, once.
func TestMendsItsStairsOnTheWay(t *testing.T) {
	t.Parallel()
	for _, goesDown := range []bool{true, false} {
		for _, radius := range []float64{1, 2, 3, 3.6} {
			q, top, bottom := onItsStairs(t, 14)
			q.Inventory.Slots[bot.FirstRowSlot+1] = protocol.Stack{Item: protocol.ItemNamed("cobblestone"), Count: 40}
			q.explodes(cellAt(-3, -6, 0), radius)
			to, next := bottom, top
			if !goesDown {
				q.Body.Position, to, next = middle(bottom), top, bottom
			}
			changes := func() int { return len(q.broken) + len(placesOf(q.Bot).laid[q.Dimension.Name]) }
			mended := 0
			for round := range 4 {
				outcome := q.ends(bot.Order{Skill: liveAlone, Title: liveAlone, Run: func(j *bot.Job) { goFar(j, to) }}, 6000)
				t.Log(goesDown, radius, round, changes())
				if outcome.Reason != "" || q.Body.Position.Cell().Distance(to) > 2*aroundPlace {
					t.Error(goesDown, radius, "it does not get there", outcome, q.Body.Position)
				}
				if to, next = next, to; round == 1 {
					mended = changes()
				}
			}
			if mended == 0 || changes() > mended {
				t.Error(goesDown, radius, "changes in the first two ways", mended, "and then", changes()-mended)
			}
		}
	}
}

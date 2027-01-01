package skills

import (
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// A torch gives 14, and one less with each block. Nothing gets through a wall, and around a corner it is farther.
func TestLightOfBlocks(t *testing.T) {
	world := testworld.Flat()
	fill(world, -16, 1, -16, 15, 8, 15, "stone")
	fill(world, -14, 1, 0, 14, 2, 0, "air")
	fill(world, 5, 1, 1, 5, 2, 5, "air")
	testworld.Put(world, cellAt(0, 1, 0), "torch")
	for cell, want := range map[geom.Cell]int{cellAt(0, 1, 0): 14, cellAt(13, 1, 0): 1, cellAt(14, 1, 0): 0, cellAt(0, 2, 0): 13,
		cellAt(5, 1, 5): 4, cellAt(0, 1, 4): 0} {
		if got := lightAt(&world.View, cell); got != want {
			t.Error(cell, got, "instead of", want)
		}
	}
	testworld.Put(world, cellAt(0, 1, 0), "glowstone") // light comes out of a whole block too
	if got := lightAt(&world.View, cellAt(13, 1, 0)); got != 2 {
		t.Error(got)
	}
}

func (q *quarry) torches() (count int) {
	for _, slot := range q.Inventory.Occupied() {
		if s := q.Inventory.Slots[slot]; s.Name() == "torch" {
			count += s.Count
		}
	}
	return count
}

// Who goes back through its tunnel meets no monster: they come only where there is no light at all. It takes no more torches
// than that needs, and with a few it lights no tunnel, because that it does not need again.
func TestLightsItsTunnel(t *testing.T) {
	t.Parallel()
	for count, want := range map[int]int{16: 2, leastTorches + 1: 1, leastTorches: 0} {
		q := inRock(t, asItIs, "stone_pickaxe", "stone_pickaxe", "stone_pickaxe")
		q.has("torch", count)
		q.looksFor("raw_iron", 3, 20000)
		if used := count - q.torches(); used != want {
			t.Errorf("%d of %d torches", used, count)
		}
		dark, longest := 0, 0
		for _, l := range q.levels() {
			for at, n := l.from, 0; n < l.steps; n++ {
				at = at.Add(l.direction())
				if dark++; lightAt(&q.Grid.View, at) > 0 {
					dark = 0
				}
				longest = max(longest, dark)
			}
		}
		if longest >= torchLight && want == 2 {
			t.Error(longest, "dark cells one after another", q.levels())
		}
	}
}

// The first ones are for its home. The way is lit once.
func TestLightsTheStairsThatItGoesAgain(t *testing.T) {
	t.Parallel()
	for count, want := range map[int]int{16: 1, torchesInHome + 1: 1, torchesInHome: 0} {
		q, top, bottom := onItsStairs(t, 15)
		q.Inventory.Slots[bot.FirstRowSlot+1] = protocol.Stack{Item: protocol.ItemNamed("torch"), Count: count}
		for round := range 4 {
			to := []geom.Cell{bottom, top}[round%2]
			q.wants(q.ends(bot.Order{Skill: liveAlone, Title: liveAlone, Run: func(j *bot.Job) { goFar(j, to) }}, 6000), "")
			t.Log(count, round, q.torches())
		}
		if used := count - q.torches(); used != want {
			t.Errorf("%d of %d torches", used, count)
		}
		for n := 5; n <= 15 && want == 1; n++ { // under the ground
			if at := cellAt(top.X+n, 1-n, 0); lightAt(&q.Grid.View, at) == 0 && isUnderGround(&q.Grid.View, at) {
				t.Error("it is dark at", at)
			}
		}
	}
}

// The dark stairs of a player. In an order the bot places nothing there, and never beside what somebody has built.
func TestLightsNoStairsOfAPlayer(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		skill string
		block string
		want  int
	}{
		"alone in the rock":    {liveAlone, "stone", 1},
		"an order in the rock": {"go to place", "stone", 0},
		"alone on planks":      {liveAlone, "oak_planks", 0},
		"an order on planks":   {"go to place", "oak_planks", 0},
		"alone, stone bricks":  {liveAlone, "stone_bricks", 0},
	} {
		q, top, bottom := onItsStairs(t, 15)
		for n := 1; n <= 15; n++ {
			testworld.Put(q.Grid, cellAt(top.X+n, -n, 0), c.block)
		}
		q.has("torch", 16)
		for _, to := range []geom.Cell{bottom, top, bottom} {
			q.wants(q.ends(bot.Order{Skill: c.skill, Title: c.skill, Run: func(j *bot.Job) { goFar(j, to) }}, 6000), "")
		}
		if used := 16 - q.torches(); used != c.want {
			t.Errorf("%s: %d torches", name, used)
		}
	}
}

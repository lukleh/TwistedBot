package skills

import (
	"math"
	"slices"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// turnsStairs: a stair goes up to where who places it looks, by StairBlock of the official game.
func (q *quarry) turnsStairs() {
	facing := map[geom.Cell]string{{Z: 1}: "south", {X: -1}: "west", {Z: -1}: "north", {X: 1}: "east"}
	seen := map[geom.Cell]bool{}
	q.EachTick(func() {
		for _, w := range placesOf(q.Bot).worn[q.Dimension.Name] {
			if cell := w.block(); q.Grid.At(cell).Name == stairBlock && !seen[cell] {
				seen[cell] = true
				z, x := math.Cos(q.Body.Yaw*math.Pi/180), -math.Sin(q.Body.Yaw*math.Pi/180)
				for side, name := range facing {
					if x*float64(side.X)+z*float64(side.Z) > 0.8 {
						q.changes(cell, stairBlock+"[facing="+name+",half=bottom]")
					}
				}
			}
		}
	})
}

func (q *quarry) goes(to geom.Cell) (ticks int) {
	q.t.Helper()
	from := q.Ticks
	q.wants(q.ends(bot.Order{Skill: liveAlone, Title: liveAlone, Run: func(j *bot.Job) { goFar(j, to) }}, 6000), "")
	return q.Ticks - from
}

// It goes down and up its stairs until they are worth it, lays stair blocks, and walks over them: on the server it is
// quicker up by 5 ticks for each, and down by 2.
func TestLaysStairsWhereItOftenGoes(t *testing.T) {
	t.Parallel()
	q, top, bottom := onItsStairs(t, 15)
	q.turnsStairs()
	slot := &q.Inventory.Slots[bot.FirstRowSlot+1]
	*slot = protocol.Stack{Item: protocol.ItemNamed(stairBlock), Count: 30}
	down, up := 0, 0
	for walks := 0; walks < walksForStair; walks += 2 {
		if steps := stepsForStairs(q.Bot); len(steps) > 0 {
			t.Fatal("after", walks, "ways it is not worth it", steps)
		}
		down, up = q.goes(bottom), q.goes(top)
	}
	steps := stepsForStairs(q.Bot)
	if len(steps) < 8 {
		t.Fatal(len(steps), "steps are worth it")
	}
	q.wants(q.ends(bot.Order{Skill: liveAlone, Title: liveAlone, Run: layStairs}, 6000), "")
	q.Tick()
	for _, w := range steps {
		if state := q.Grid.At(w.block()); state.Name != stairBlock || state.Property("facing") != "west" {
			t.Error(w, state)
		}
	}
	if left := stepsForStairs(q.Bot); len(left) > 0 {
		t.Error("again", left)
	}
	q.goes(top)
	t.Log(len(steps), "stairs, before", down, up)
	if downNow, upNow := q.goes(bottom), q.goes(top); downNow >= down || upNow >= up-3*len(steps) {
		t.Error("down", down, "then", downNow, "up", up, "then", upNow)
	} else {
		t.Log("now", downNow, upNow)
	}
}

// Stairs that somebody has dug in the rock look like its own. It knows the ones that it has dug itself, in an order too, and
// lays no stair on others, however often it goes there.
func TestKeepsTheStairsOfAPlayer(t *testing.T) {
	t.Parallel()
	q, top, bottom := onItsStairs(t, 9)
	placesOf(q.Bot).worn = nil
	for walks := 0; walks < walksForStair; walks += 2 {
		q.goes(bottom)
		q.goes(top)
	}
	if steps := stepsForStairs(q.Bot); len(steps) > 0 {
		t.Error("it would lay stairs at", steps)
	}

	// It digs on from the end of them.
	q.Body.Position = middle(bottom)
	testworld.Fill(q.Grid, bottom.Offset(-10, -5, -10), bottom.Offset(10, -5, 10), "coal_ore")
	q.hideFrom(bottom.Offset(-10, -5, -10), bottom.Offset(10, -1, 10))
	q.wants(q.gets("coal", 1, 20000), "")
	own := placesOf(q.Bot).worn[q.Dimension.Name]
	if len(own) < 3 {
		t.Error("it knows only", own, "of its own")
	}
	for _, w := range own {
		if w.Walks > 1 || !slices.Contains(q.cells(), w.Low) {
			t.Error(w, "is not its own")
		}
	}
}

// What is not the bot's to take stays, and where a torch stands, and where there is nothing under the step.
func TestWhereItLaysNoStair(t *testing.T) {
	top := cellAt(-10, 1, 0)
	low, high := cellAt(top.X+8, -7, 0), cellAt(top.X+7, -6, 0)
	for name, c := range map[string]struct {
		at    geom.Cell
		block string
		walks int
		wants int
	}{
		"as it is":              {high, "air", walksForStair, 1},
		"a torch on it":         {high, "torch", walksForStair, 0},
		"nothing below":         {high.Offset(0, -2, 0), "air", walksForStair, 0},
		"planks":                {high.Offset(0, -1, 0), "oak_planks", walksForStair, 0},
		"water beside it":       {high.Offset(0, -1, 1), "water", walksForStair, 0},
		"a wall of somebody":    {high.Offset(0, -1, 1), "oak_planks", walksForStair, 0},
		"it is not there often": {high, "air", walksForStair - 1, 0},
	} {
		q, _, _ := onItsStairs(t, 12)
		placesOf(q.Bot).worn = map[string][]wornStep{q.Dimension.Name: {{low, high, c.walks}}}
		testworld.Put(q.Grid, c.at, c.block)
		if steps := stepsForStairs(q.Bot); len(steps) != c.wants {
			t.Error(name, steps)
		}
	}
}

// Only with stone that it has anyway, and a table.
func TestPlansStairs(t *testing.T) {
	for _, c := range []struct {
		name          string
		stairs, stone int
		table         bool
		want          string
	}{
		{"stone and a table", 9, 44, true, "craft at my table " + stairBlock + " 8"},
		{"too little stone", 9, 43, true, ""},
		{"no table", 9, 64, false, ""},
		{"too few steps", 3, 64, true, ""},
	} {
		l := newLife(t, itemCounts{"cobblestone": c.stone})
		l.stairs = c.stairs
		if c.table {
			l.has["crafting_table"] = 1
		}
		if got := nextOf(l.plan("stairs")); got != c.want {
			t.Errorf("%s: %q", c.name, got)
		}
		if c.want != "" {
			l.has[stairBlock], l.has["cobblestone"] = 8, 40
			if got := nextOf(l.plan("stairs")); got != "lay stairs" {
				t.Errorf("with the stairs: %q", got)
			}
		}
	}
}

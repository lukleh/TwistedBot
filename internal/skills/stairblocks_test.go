package skills

import (
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

func (q *quarry) goes(to geom.Cell) (ticks int) {
	q.t.Helper()
	from := q.Ticks
	q.wants(q.ends(bot.Order{Skill: liveAlone, Title: liveAlone, Run: func(j *bot.Job) { goFar(j, to) }}, 6000), "")
	return q.Ticks - from
}

// stairs that lie on the steps down from the top.
func (q *quarry) stairs(top geom.Cell, steps int) (count int) {
	for n := 1; n <= steps; n++ {
		if state := q.Grid.At(top.Offset(n-1, -n, 0)); state.Name == stairBlock {
			if count++; state.Property("facing") != "west" {
				q.t.Error("the stair to", top.Offset(n-1, 1-n, 0), "is", state)
			}
		}
	}
	return count
}

// The user wants this also of steps that somebody else has dug: "Just optimize any ways you are walking." Nobody has told the
// bot about these, and it goes there for the first time. It makes them better a piece at a time, as it comes along, and then
// it is quicker: on the server up by 5 ticks for each stair, and down by 2.
func TestMakesOldStepsBetter(t *testing.T) {
	t.Parallel()
	before, top, bottom := onItsStairs(t, 15)
	down, up := before.goes(bottom), before.goes(top)
	q, _, _ := onItsStairs(t, 15)
	placesOf(q.Bot).mines = nil
	q.livesNear(15)
	q.has(stairBlock, 30)
	var laid []int
	for range 4 {
		if ticks := q.goes(bottom); ticks > down+mostEffort+100 {
			t.Error(ticks, "ticks, somebody waits for it")
		}
		q.goes(top)
		laid = append(laid, q.stairs(top, 15))
	}
	if laid[0] < 4 || laid[3] < 11 {
		t.Error("stairs after each time", laid)
	}
	broken := len(q.broken)
	if downNow, upNow := q.goes(bottom), q.goes(top); downNow >= down-15 || upNow >= up-3*laid[3] || len(q.broken) > broken {
		t.Error("down", down, "then", downNow, "up", up, "then", upNow, q.broken[broken:], laid)
	} else {
		t.Log("down", down, "then", downNow, "up", up, "then", upNow, laid)
	}
	for n := 8; n <= 13; n++ { // in the stone, where it has a pickaxe
		if room := top.Offset(n, -n+roomToRun, 0); !isNothing(q.Grid.At(room)) {
			t.Error("no room at", room)
		}
	}
}

// Steps of somebody else that are good already stay, and so does what they have built beside the way, to the last block.
func TestKeepsWhatIsBuiltAtTheWay(t *testing.T) {
	t.Parallel()
	for _, block := range []string{"oak_planks", "stone_bricks", "oak_stairs[facing=west,half=bottom]"} {
		q, top, bottom := onItsStairs(t, 15)
		q.livesNear(15)
		q.has(stairBlock, 30)
		for n := 1; n <= 15; n++ {
			testworld.Put(q.Grid, top.Offset(n-1, -n, 0), block)
		}
		for range 2 {
			q.goes(bottom)
			q.goes(top)
		}
		if q.stairs(top, 15) > 0 {
			t.Error("it has changed the steps of", block)
		}
	}
	q, top, bottom := onItsStairs(t, 15) // a room of planks in the ground, with the way through it
	q.livesNear(25)
	q.has(stairBlock, 30)
	low, high := top.Offset(7, -9, -3), top.Offset(11, -4, 3)
	planks := map[geom.Cell]bool{}
	for x := low.X; x <= high.X; x++ {
		for y := low.Y; y <= high.Y; y++ {
			for z := low.Z; z <= high.Z; z++ {
				if c := cellAt(x, y, z); (x == low.X || x == high.X || z == low.Z || z == high.Z) && q.Grid.At(c).IsFull {
					testworld.Put(q.Grid, c, "oak_planks")
					planks[c] = true
				}
			}
		}
	}
	for range 3 {
		q.goes(bottom)
		q.goes(top)
	}
	if count := q.stairs(top, 15); count < 4 {
		t.Error("it has made only", count, "steps better beside the room")
	}
	for c := range planks {
		if q.Grid.At(c).Name != "oak_planks" {
			t.Error("it has taken the wall at", c)
		}
	}
	for _, c := range q.cells() {
		for _, side := range touching {
			if planks[c.Add(side)] {
				t.Error("it has dug", c, "beside the wall")
			}
		}
	}
}

// The way from the house to the mine is long, as on the server of the user, where the mine ended 86 blocks away. It gets better as
// one beside the house does.
func TestMakesALongWayToItsMineBetter(t *testing.T) {
	t.Parallel()
	for home, isGood := range map[int]bool{86: true, 120: true, 200: false} {
		q, top, bottom := onItsStairs(t, 15)
		q.livesNear(home)
		q.has(stairBlock, 30)
		for range 3 {
			q.goes(bottom)
			q.goes(top)
		}
		if count := q.stairs(top, 15); isGood && count < 9 || !isGood && count > 0 {
			t.Error(count, "stairs with the home", home, "blocks away")
		}
	}
}

// It walks down to where it digs on, and has not asked for its mine by name. In an order nothing changes.
func TestMakesTheWayToTheNextStepBetter(t *testing.T) {
	t.Parallel()
	for skill, isGood := range map[string]bool{liveAlone: true, "collect": false} {
		q, top, bottom := onItsStairs(t, 15)
		q.livesNear(86)
		q.has(stairBlock, 30)
		_, s := newGround(q.Bot, "cobblestone")
		next := digStep{bottom, bottom.Offset(1, 0, 0)}
		q.wants(q.ends(bot.Order{Skill: skill, Title: skill, Run: func(j *bot.Job) {
			s.(*groundSource).dig(j, &groundPlan{steps: []digStep{next}})
		}}, 6000), "")
		q.wantsAt(next.to)
		if count := q.stairs(top, 15); isGood != (count >= 4) || !isGood && count > 0 {
			t.Error(count, "stairs in", skill)
		}
	}
}

// Where it does not come again it changes nothing, and neither in an order, nor far from its home, where it does not pay.
func TestLeavesTheStepsWhereItDoesNotComeAgain(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		skill     string
		home      int
		goesAgain bool
	}{"once": {liveAlone, 15, false}, "in an order": {"go to place", 15, true}, "far from home": {liveAlone, 300, true}} {
		q, _, bottom := onItsStairs(t, 15)
		q.livesNear(c.home)
		q.has(stairBlock, 30)
		q.wants(q.ends(bot.Order{Skill: c.skill, Title: c.skill, Run: func(j *bot.Job) { goFarFor(j, bottom, c.goesAgain) }}, 6000), "")
		if len(q.broken) > 0 {
			t.Error(name, "it has dug", q.broken)
		}
	}
}

// A cutting leads down to the mine, open to the sky. At night it goes by there, and by day it makes the steps better.
func TestMakesNoStepsBetterUnderTheSkyAtNight(t *testing.T) {
	t.Parallel()
	for ticks, isGood := range map[int64]bool{6000: true, 18000: false} {
		q, top, bottom := onItsStairs(t, 7)
		q.livesNear(15)
		q.has(stairBlock, 30)
		for n := 1; n <= 7; n++ {
			fill(q.Grid, top.X+n, 1-n, 0, top.X+n, 1, 0, "air")
		}
		q.Apply(protocol.SetTime{Clocks: map[string]protocol.Clock{"overworld": {Ticks: ticks}}})
		q.goes(bottom)
		if isGood != (len(q.broken) > 0) {
			t.Error("at", ticks, "it has dug", q.broken)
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
		wants bool
	}{
		"as it is":           {high, "air", true},
		"a torch on it":      {high, "torch", false},
		"nothing below":      {high.Offset(0, -2, 0), "air", false},
		"planks":             {high.Offset(0, -1, 0), "oak_planks", false},
		"water beside it":    {high.Offset(0, -1, 1), "water", false},
		"a wall of somebody": {high.Offset(0, -1, 1), "oak_planks", false},
	} {
		q, _, _ := onItsStairs(t, 12)
		testworld.Put(q.Grid, c.at, c.block)
		if may := mayLayStair(q.Bot, soilOf(q.Bot, &q.Grid.View, "cobblestone"), stepUp{low, high}); may != c.wants {
			t.Error(name, may)
		}
	}
}

// Stairs to a new mine get stair blocks from the start: it lays each when it is a step further down.
func TestLaysStairsWhereItDigsDown(t *testing.T) {
	t.Parallel()
	for home, isGood := range map[int]bool{15: true, 300: false} {
		q := openQuarry(t, meadow(), cellAt(0, 1, 0), "stone_pickaxe")
		q.livesNear(home)
		q.has(stairBlock, 30)
		q.hide()
		q.wants(q.digsDown(liveAlone, 12), "")
		if count := q.stairs(cellAt(0, 1, 0), 12); isGood && count < 9 || !isGood && count > 0 {
			t.Error(count, "stairs with the home", home, "blocks away")
		}
	}
}

// In the user's world it came up from the step below, slid with one foot on the stair behind the cell, and the whole search for
// coal ended: "not at the end of my stairs".
func TestDigsOnWithOneFootOnAStair(t *testing.T) {
	t.Parallel()
	world := meadow()
	at, below, next := cellAt(0, -5, 0), cellAt(1, -6, 0), cellAt(0, -5, 1)
	fill(world, -3, -5, 0, 0, -3, 0, "air")
	fill(world, 1, -6, 0, 1, -3, 0, "air")
	testworld.Put(world, at.Offset(-1, 0, 0), stairBlock+"[facing=west,half=bottom]")
	q := openQuarry(t, world, below, "stone_pickaxe")
	_, s := newGround(q.Bot, "cobblestone")
	wasOnStair := false
	outcome := q.ends(bot.Order{Skill: "dig", Title: "dig", Run: func(j *bot.Job) {
		(&Trip{Goals: []geom.Cell{at}}).Go(j)
		standStill(j)
		wasOnStair = standsOn(q.Bot).cell == at.Offset(-1, 0, 0)
		q.Body.Position = middle(below)
		s.(*groundSource).digStep(j, digStep{at, next})
	}}, 600)
	if outcome.Reason != "" || !isNothing(q.Grid.At(next)) || !wasOnStair {
		t.Error(outcome, q.Grid.At(next), "was on the stair:", wasOnStair)
	}
}

// The less stone is left, the more it is worth. To make them where it digs, and not at home, costs the time for the table, so
// it makes more of them at once.
func TestHowManyStairsPay(t *testing.T) {
	for _, c := range []struct {
		wanted, stone int
		walks         float64
		ticks         float64
		want          int
	}{
		{16, 128, walksNearHome, 0, 16}, {16, 64, walksNearHome, ticksForTable, 16}, {16, 30, walksNearHome, 0, 4},
		{16, 12, walksNearHome, 0, 0}, {16, 24, walksNearHome, ticksForTable, 0}, {3, 128, walksNearHome, 0, 0},
		{16, 128, walksElsewhere, 0, 0}, {16, 128, 0, 0, 0},
	} {
		if got := stairsToMake(c.wanted, c.stone, c.walks, c.ticks); got != c.want {
			t.Error(c, got)
		}
	}
}

// Only with stone that it has anyway, and a table. It lays them as it comes along.
func TestPlansStairs(t *testing.T) {
	for _, c := range []struct {
		name          string
		stairs, stone int
		table         bool
		toHome        int // ticks
		want          string
	}{
		{"plenty of stone", 9, 64, true, 999, "craft at my table " + stairBlock + " 8"},
		{"less stone", 9, 30, true, 999, "craft at my table " + stairBlock + " 4"},
		{"hardly any stone", 9, 12, true, 999, ""},
		{"no table", 9, 64, false, 999, ""},
		{"the table in its home", 9, 64, false, 0, "craft at my table " + stairBlock + " 8"},
		{"the table in the house behind it", 9, 64, false, 4 * ticksWayHome, "craft at my table " + stairBlock + " 8"},
		{"too few steps", 3, 64, true, 999, ""},
	} {
		l := newLife(t, itemCounts{"cobblestone": c.stone})
		l.stairs, l.walks = c.stairs, walksNearHome
		l.livesAt(c.toHome)
		if c.table {
			l.has["crafting_table"] = 1
		}
		if got := nextOf(l.plan("stairs")); got != c.want {
			t.Errorf("%s: %q", c.name, got)
		}
		l.has[stairBlock] = 8
		if got := nextOf(l.plan("stairs")); got != "" {
			t.Errorf("%s, with the stairs: %q", c.name, got)
		}
	}
}

package skills

import (
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
)

// overLand is a way over the meadow from the home in the west to somewhere in the east, 24 blocks straight on.
func overLand(t *testing.T, change func(q *quarry)) (q *quarry, west, east geom.Cell) {
	west, east = cellAt(-12, 1, 0), cellAt(12, 1, 0)
	q = openQuarry(t, meadow(), west, "stone_pickaxe")
	q.livesNear(5)
	change(q)
	return q, west, east
}

// pond across the way, two deep and too long to go around.
func pond(q *quarry) { fill(q.Grid, -3, -1, -20, 3, 0, 20, "water") }

// wall of earth across it, as a hill is.
func bank(q *quarry) {
	fill(q.Grid, -2, 1, -25, 2, 1, 25, "dirt")
	fill(q.Grid, -1, 2, -25, 1, 2, 25, "dirt")
	fill(q.Grid, 0, 3, -25, 0, 3, 25, "dirt")
}

// "There is water and everything. It spends so much time." A few blocks over the pond are enough, and by the second time it
// goes over them.
func TestLaysAPathOverAPond(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		stone     int
		skill     string
		goesAgain bool
		isGood    bool
	}{
		"between its places":    {64, liveAlone, true, true},
		"looking for something": {64, liveAlone, false, false},
		"in an order":           {64, "go to place", true, false},
	} {
		q, west, east := overLand(t, pond)
		q.has("cobblestone", c.stone)
		var ticks []int
		for _, to := range []geom.Cell{east, west, east} {
			from := q.Ticks
			q.wants(q.ends(bot.Order{Skill: c.skill, Title: c.skill, Run: func(j *bot.Job) { goFarFor(j, to, c.goesAgain) }}, 6000), "")
			ticks = append(ticks, q.Ticks-from)
		}
		laid := c.stone - q.held("cobblestone")
		if c.isGood != (laid >= 7) || !c.isGood && laid > 0 || c.isGood && (ticks[1] > 125 || laid > 9) {
			t.Errorf("%s: %d blocks laid, %v ticks", name, laid, ticks)
		}
		t.Log(name, laid, ticks)
	}
}

// A bump on the way goes, without a hole that is left there.
func TestTakesABumpAway(t *testing.T) {
	t.Parallel()
	q, west, east := overLand(t, bank)
	q.goes(east)
	back := q.goes(west)
	t.Log(back, len(q.broken))
	for _, b := range q.broken {
		if b.cell.Y < 1 {
			t.Error("it has dug", b)
		}
	}
	if len(q.broken) == 0 || back > 130 {
		t.Error("back in", back, "ticks, it has dug", q.broken)
	}
}

// Ground that is 2 higher is the most usual bump, and it went around it each time: through it, it would have cut the way of who
// walks on top. A step in the edge is enough, and that way stays.
func TestCutsAStepIntoABank(t *testing.T) {
	t.Parallel()
	for thick := 2; thick <= 4; thick++ {
		q, west, east := overLand(t, func(q *quarry) { fill(q.Grid, 0, 1, -25, thick-1, 2, 25, "dirt") })
		for range 2 {
			q.goes(east)
			q.goes(west)
		}
		if ticks := q.goes(east); ticks > 130 {
			t.Error(thick, "thick: it still takes", ticks, "ticks")
		}
		for _, b := range q.broken {
			if b.cell.Y < 2 {
				t.Error(thick, "thick: it has cut the way on top at", b)
			}
		}
	}
}

// A wall that somebody has built stays, also one of plain earth, or with a fence on it, and the bot goes around it. It is thin.
// Through a hill it goes.
func TestLeavesAWallOnTheWay(t *testing.T) {
	t.Parallel()
	for block, isGround := range map[string]bool{"a hill": true, "dirt": false, "stone": false, "cobblestone": false, "oak_planks": false, "oak_fence": false,
		"bricks": false, "fence on earth": false} {
		q, west, east := overLand(t, func(q *quarry) {
			if block == "a hill" {
				fill(q.Grid, 0, 1, -25, 1, 3, 25, "dirt")
				return
			}
			if block == "fence on earth" {
				fill(q.Grid, 0, 1, -25, 0, 1, 25, "dirt")
				fill(q.Grid, 0, 2, -25, 0, 2, 25, "oak_fence")
				return
			}
			fill(q.Grid, 0, 1, -25, 0, 3, 25, block)
		})
		q.has("cobblestone", 64)
		q.goes(east)
		q.goes(west)
		if isGround != (len(q.broken) > 0) {
			t.Error("through", block, q.broken)
		}
	}
}

// A house stands on the straight way, of what is also ground, and the bot saves a second when it goes through its walls. It
// leaves them, also when they are 2 thick.
func TestLeavesAHouseOfEarth(t *testing.T) {
	t.Parallel()
	for _, block := range []string{"dirt", "stone", "deepslate"} {
		for thick := 1; thick <= 2; thick++ {
			q, west, east := overLand(t, func(q *quarry) {
				fill(q.Grid, -2-thick, 1, -4-thick, 2+thick, 4, 4+thick, block)
				fill(q.Grid, -2, 1, -4, 2, 3, 4, "air")
				fill(q.Grid, 0, 1, 5, 0, 2, 4+thick, "air") // the doorway
			})
			q.has("cobblestone", 64)
			q.goes(east)
			q.goes(west)
			if laid := 64 - q.held("cobblestone"); len(q.broken) > 0 || laid > 0 {
				t.Error(block, thick, "thick: it has dug", q.broken, "and laid", laid)
			}
		}
	}
}

// The better way begins in a doorway. It shuts the door behind itself before it lays anything.
func TestShutsTheDoorBeforeItBuilds(t *testing.T) {
	t.Parallel()
	q, west, east := overLand(t, pond)
	at := cellAt(4, 1, 0)
	fill(q.Grid, 4, 1, -20, 4, 3, 20, "oak_planks")
	putDoor(q.Grid, at, "east")
	q.has("cobblestone", 64)
	q.EachTick(func() {
		if q.Body.Position.X < 2 && !q.Grid.At(at).IsClosedDoor {
			t.Fatal("the door is open, and the bot at", q.Body.Position)
		}
	})
	q.goes(east)
	q.goes(west)
	if laid := 64 - q.held("cobblestone"); laid == 0 {
		t.Error("it has laid nothing")
	}
}

// By night it does not stop under the open sky to build.
func TestBuildsNoPathAtNight(t *testing.T) {
	t.Parallel()
	q, _, east := overLand(t, pond)
	q.has("cobblestone", 64)
	q.Apply(protocol.SetTime{Clocks: map[string]protocol.Clock{"overworld": {Ticks: 18000}}})
	q.wants(q.ends(bot.Order{Skill: liveAlone, Title: liveAlone, Run: func(j *bot.Job) { goFar(j, east) }}, 6000), "")
	if laid := 64 - q.held("cobblestone"); laid > 0 {
		t.Error(laid, "blocks laid")
	}
}

// Over lava, or beside it, it lays nothing: who falls there is dead.
func TestLaysNoPathAtLava(t *testing.T) {
	t.Parallel()
	q, west, east := overLand(t, func(q *quarry) { fill(q.Grid, -3, -1, -12, 3, 0, 12, "lava") })
	q.has("cobblestone", 64)
	q.goes(east)
	q.goes(west)
	if laid := 64 - q.held("cobblestone"); laid > 0 || len(q.broken) > 0 {
		t.Error(laid, "blocks laid", q.broken)
	}
}

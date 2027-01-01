package skills

import (
	"slices"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// stepsWithRoom are its own steps with so many blocks of room over each.
func stepsWithRoom(t *testing.T, steps, room int) (q *quarry, top, bottom geom.Cell) {
	q, top, bottom = onItsStairs(t, steps)
	q.Status.Food = healsFrom
	for n := 1; n <= steps; n++ {
		fill(q.Grid, top.X+n, 1-n, 0, top.X+n, room-n, 0, "air")
	}
	return q, top, bottom
}

// walksTo exactly this cell, and not only beside it.
func (q *quarry) walksTo(to geom.Cell) (ticks int) {
	q.t.Helper()
	from := q.Ticks
	q.wants(q.ends(trip(to), 2000), "")
	q.wantsAt(to)
	return q.Ticks - from
}

// A player who holds the keys takes 85 ticks for 16 steps down when his head does not hit the ceiling. Cell after cell the bot
// took 122 with 3 blocks of room over each step, and 149 with 4.
func TestRunsDownStepsWithRoom(t *testing.T) {
	t.Parallel()
	down, up := map[int]int{}, map[int]int{}
	for room := 3; room <= 5; room++ {
		q, top, bottom := stepsWithRoom(t, 16, room)
		down[room], up[room] = q.walksTo(bottom), q.walksTo(top)
	}
	t.Log("down", down, "up", up)
	if down[4] > 85 || down[5] > 85 || down[3] > 145 || up[3] > 165 || up[4] > 165 {
		t.Error("down", down, "up", up)
	}
}

// Steps begin right behind a door. It shuts that first, and runs only then: it had run from the doorway and left its mine open
// to all that comes.
func TestShutsTheDoorBeforeItRuns(t *testing.T) {
	t.Parallel()
	for _, steps := range []int{1, 2, 6} {
		world, at := testworld.New(2, "stone"), cellAt(0, 1, 0)
		fill(world, -16, -12, -16, 15, 0, 15, "stone")
		fill(world, -5, 1, 0, 5, 4, 0, "stone")
		for n := 1; n <= steps; n++ {
			fill(world, 0, 1-n, n, 0, 5-n, n, "air")
		}
		putDoor(world, at, "south")
		g := start(t, world, at.Offset(0, 0, -3))
		g.Status.Food = healsFrom
		if out := g.ends(trip(at.Offset(0, -steps, steps)), 400); out.Reason != "" {
			t.Error(steps, "steps:", out)
		}
		if g.clicks != 2 || !g.Grid.At(at).IsClosedDoor {
			t.Error(steps, "steps: the door is", g.Grid.At(at), "after", g.clicks, "clicks")
		}
	}
}

// Nothing stops it beside these steps, and what is there or behind them it must not touch: lava or a deep hole. The steps are
// 1 wide, and end at the edge.
func TestRunsDownBesideWhatHurts(t *testing.T) {
	t.Parallel()
	const steps = 9
	for _, below := range []string{"air", "lava"} {
		for turns := range 2 { // straight on over the last step, or to the side
			world := testworld.New(2, "stone")
			fill(world, -20, -16, -20, 20, 0, 20, "air")
			fill(world, -20, -16, -20, 20, -14, 20, "stone")
			for n := range steps + 1 { // pillars with air above
				fill(world, n, -14, 0, n, -n, 0, "stone")
			}
			end := cellAt(steps, 1-steps, 0)
			for n := range turns * 4 {
				end.Z++
				fill(world, steps, -14, n+1, steps, -steps, n+1, "stone")
			}
			if below == "lava" { // as high as the last step
				for x := -2; x <= steps+3; x++ {
					for z := -3; z <= 6; z++ {
						for y := -13; y <= -steps; y++ {
							if world.At(cellAt(x, y, z)).IsAir {
								testworld.Put(world, cellAt(x, y, z), "lava")
							}
						}
					}
				}
			}
			q := openQuarry(t, world, cellAt(0, 1, 0))
			q.Status.Food = healsFrom
			q.EachTick(func() {
				if at := q.Body.Position; at.Y < float64(1-steps)-0.01 || q.Body.FallDistance > path.MaxFall {
					t.Fatal(below, turns, "it has fallen to", at)
				}
			})
			for range 3 {
				ticks := q.walksTo(end)
				t.Log(below, turns, ticks)
				q.walksTo(cellAt(0, 1, 0))
			}
		}
	}
}

// digsDown steps to the east, as it does for stairs to a mine.
func (q *quarry) digsDown(skill string, steps int) bot.Outcome {
	now, from := &groundPlan{isStairs: true}, standsOn(q.Bot).cell
	for n := range steps {
		now.steps = append(now.steps, digStep{from.Offset(n, -n, 0), from.Offset(n+1, -n-1, 0)})
	}
	_, s := newGround(q.Bot, "cobblestone")
	return q.ends(bot.Order{Skill: skill, Title: skill, Run: func(j *bot.Job) {
		for next := now; next != nil; next = s.(*groundSource).begun {
			s.(*groundSource).dig(j, next)
		}
	}}, 6000)
}

// livesNear has its home so many blocks to the south.
func (q *quarry) livesNear(blocks int) {
	placesOf(q.Bot).home = &home{Dimension: q.Dimension.Name, Entrance: standsOn(q.Bot).cell.Offset(0, 0, blocks), Inwards: geom.Cell{Z: 1}}
}

// What it digs down to a mine has the room from the start, when it will walk there often enough for its pickaxe.
func TestDigsStepsWithRoom(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		pickaxe string
		home    int // blocks away
		skill   string
		isRoomy bool
	}{
		"near its home":      {"stone_pickaxe", 15, liveAlone, true},
		"far from its home":  {"stone_pickaxe", 300, liveAlone, false},
		"with iron far away": {"iron_pickaxe", 300, liveAlone, true},
		"in an order":        {"iron_pickaxe", 15, "collect", false},
	} {
		q := openQuarry(t, meadow(), cellAt(0, 1, 0), c.pickaxe)
		q.livesNear(c.home)
		q.hide()
		q.wants(q.digsDown(c.skill, 12), "")
		for n := 8; n <= 12; n++ { // in the stone
			if cell := cellAt(n, 1-n+roomToRun, 0); isNothing(q.Grid.At(cell)) != c.isRoomy {
				t.Error(name, cell, q.Grid.At(cell).Name)
			}
		}
		if slices.Contains(q.cells(), cellAt(4, 0, 0)) {
			t.Error(name, "it has opened the roof")
		}
	}
}

// It digs into old steps. Those it runs down, and does not look at each of them as at one to dig: it took 15 ticks for each.
func TestGoesOverOldSteps(t *testing.T) {
	t.Parallel()
	world := meadow()
	for n := 3; n <= 13; n++ {
		fill(world, n, 1-n, 0, n, 3-n, 0, "air")
	}
	q := openQuarry(t, world, cellAt(0, 1, 0), "stone_pickaxe")
	from := 0
	q.EachTick(func() {
		if from == 0 && q.Body.Position.X > 3 {
			from = q.Ticks
		}
	})
	q.wants(q.digsDown("dig", 13), "")
	q.wantsAt(cellAt(13, -12, 0))
	if ticks := q.Ticks - from; ticks > 125 {
		t.Error(ticks, "ticks for 11 open steps")
	} else {
		t.Log(ticks)
	}
}

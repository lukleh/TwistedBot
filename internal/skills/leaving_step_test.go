package skills

import (
	"slices"
	"sync/atomic"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// commuter lives alone and has one goal: to get to a far place. An alarm comes when the test says so.
type commuter struct {
	*aloneBot
	far     geom.Cell
	trips   int
	flights int
	flees   func() // what the alarm does
	isDue   bool
}

func startCommuter(t *testing.T, build func(*commuter), do func(w *commuter, j *bot.Job)) *commuter {
	w := &commuter{aloneBot: startAlone(t), flees: func() {}}
	here := feetOf(w.Bot)
	w.far = here.Offset(40, 0, 0)
	if build != nil {
		build(w)
	}
	w.Alarm("danger", 1, func(*bot.Bot) *bot.Order {
		if !w.isDue {
			return nil
		}
		w.isDue = false
		return &bot.Order{Skill: "run", Title: "run", Run: func(j *bot.Job) { w.flights++; w.flees(); j.Tick() }}
	})
	livingOf(w.Bot).planner.Goal("far", func(facts) []plan.Way {
		return []plan.Way{{simpleStep("go far", 10, func(j *bot.Job) { w.trips++; do(w, j) })}}
	})
	return w
}

func goThere(w *commuter, j *bot.Job) { (&Trip{Goals: []geom.Cell{w.far}, CanLeave: true}).Go(j) }

// livesUntil it is there, or fails.
func (w *commuter) livesUntil(what string, is func() bool) {
	w.t.Helper()
	for range 600 {
		if is() {
			return
		}
		w.lives(1)
	}
	w.t.Errorf("never: %s. It is at %v", what, w.Body.Position)
}

func (w *commuter) passes(x int) func() bool {
	return func() bool { return w.Body.Position.X > float64(w.far.X-40+x) }
}

// What is worth the most has changed while the bot fled. Before, it went on with the old step.
func TestPlansAnewAfterAnAlarm(t *testing.T) {
	for _, comes := range []bool{true, false} {
		w := startCommuter(t, nil, goThere)
		w.livesUntil("half of the way", w.passes(12))
		did := ""
		livingOf(w.Bot).planner.GoalBefore("far", "near", func(facts) []plan.Way {
			if did != "" {
				return []plan.Way{{}}
			}
			return []plan.Way{{simpleStep("take it", 1, func(j *bot.Job) { did = feetOf(w.Bot).String(); j.Tick() })}}
		})
		w.isDue = comes
		w.lives(10)
		if (did != "") != comes {
			t.Errorf("an alarm %v: did it at %q, the bot is at %v", comes, did, w.Body.Position)
		}
	}
}

// On a bridge over a deep fall it goes on to the other side first.
func TestDoesNotLeaveAStepOnABridge(t *testing.T) {
	w := startCommuter(t, func(w *commuter) {
		here := feetOf(w.Bot)
		testworld.Fill(w.Grid, here.Offset(10, -9, -20), here.Offset(25, 8, 20), "air")
		testworld.Fill(w.Grid, here.Offset(10, -1, 0), here.Offset(25, -1, 0), "stone")
	}, goThere)
	w.livesUntil("on the bridge", w.passes(14))
	w.isDue = true
	w.livesUntil("planned anew", func() bool { return w.trips == 2 })
	if at := w.Body.Position.X - float64(w.far.X-40); at < 25 || at > 30 {
		t.Errorf("it has left the step %.1f blocks from the start", at)
	}
}

// What must not stay as it is gets finished, and a need is not a step of the plan.
func TestDoesNotLeaveWhatIsUnfinished(t *testing.T) {
	for name, do := range map[string]func(w *commuter, j *bot.Job){
		"unfinished":              func(w *commuter, j *bot.Job) { defer unfinished(w.Bot)(); goThere(w, j) },
		"not the way to its work": func(w *commuter, j *bot.Job) { (&Trip{Goals: []geom.Cell{w.far}}).Go(j) },
		"a need":                  func(w *commuter, j *bot.Job) { defer j.OnlyStaying()(); goThere(w, j) },
	} {
		w := startCommuter(t, nil, do)
		w.livesUntil("on its way", w.passes(12))
		w.isDue = true
		w.livesUntil("there", w.passes(39))
		if w.trips != 1 {
			t.Errorf("%s: begun %d times", name, w.trips)
		}
	}
}

// The plan is the same each time while the danger stays, so it soon does something else. The trips of a step counted
// that so far, but each plan makes new ones.
func TestGivesUpAStepOffWhichItIsDrivenEachTime(t *testing.T) {
	w := startCommuter(t, nil, goThere)
	start := w.Body.Position
	w.flees = func() { w.Body.Position = start }
	for range 2000 {
		w.isDue = w.Body.Position.X > start.X+8
		w.lives(1)
		if w.flights == mostDrivenOff && livingOf(w.Bot).refusedNow(w.Bot)["go far"] {
			break
		}
	}
	w.lives(100)
	if w.trips != mostDrivenOff || w.flights != mostDrivenOff {
		t.Errorf("begun %d times, %d flights", w.trips, w.flights)
	}
}

// The plan was for the place from which it has fled.
func TestPlansAgainWhenAnAlarmHasComeMeanwhile(t *testing.T) {
	before := routine.ResultsAtOnce
	routine.ResultsAtOnce = false
	defer func() { routine.ResultsAtOnce = before }()
	a, goOn := startAlone(t), make(chan bool)
	plans, done, isDue := atomic.Int32{}, int32(0), false
	a.Alarm("danger", 1, func(*bot.Bot) *bot.Order {
		if !isDue {
			return nil
		}
		isDue = false
		return &bot.Order{Skill: "run", Title: "run", Run: func(j *bot.Job) { j.Tick() }}
	})
	livingOf(a.Bot).planner.Goal("it", func(facts) []plan.Way {
		if plans.Add(1) == 1 {
			<-goOn
		}
		return []plan.Way{{simpleStep("do it", 10, func(j *bot.Job) { done = max(done, plans.Load()); j.Wait(1000) })}}
	})
	for range 500 {
		if a.lives(1); plans.Load() == 1 {
			break
		}
	}
	isDue = true
	a.lives(5)
	close(goOn)
	a.lives(100)
	if done < 2 {
		t.Error("it does what it has planned before the alarm, plans:", done)
	}
}

// wins is an alarm that is over in a moment, and the bot has hit somebody and has not run.
func wins(b *bot.Bot, isDue func() bool, then func()) {
	b.Alarm("danger", 1, func(*bot.Bot) *bot.Order {
		if !isDue() {
			return nil
		}
		return &bot.Order{Skill: "fight", Title: "fight", Run: func(j *bot.Job) { dangersOf(b).fought++; j.Wait(3); then() }}
	})
}

// What it had dug lay there for ever: the block was gone, so there was nothing any more for which it would go back.
func TestPicksUpWhatItHasDugBeforeItLeaves(t *testing.T) {
	t.Parallel()
	for _, after := range []int{0, 1, 5, 12, 20} {
		world := meadow()
		fill(world, 5, 1, 4, 9, 2, 4, "copper_ore")
		q := openQuarry(t, world, cellAt(0, 1, 0), "stone_pickaxe")
		Living(q.Bot)
		q.Apply(protocol.SetTime{GameTime: 1000})
		waited, fights, begun, lies := 0, 0, 0, 0
		wins(q.Bot, func() bool {
			if len(q.broken) < 3 || fights > 0 {
				return false
			}
			waited++
			return waited > after
		}, func() { fights++ })
		livingOf(q.Bot).planner = plan.New[facts](func(string, int, bool) bot.Order { return bot.Order{} })
		livingOf(q.Bot).planner.Goal("copper", func(facts) []plan.Way {
			return []plan.Way{{simpleStep("get copper", 10, func(j *bot.Job) {
				if begun++; begun == 1 {
					getMore("raw_copper", 9).Run(j)
				}
				lies = len(q.broken) - q.held("raw_copper")
				j.Wait(1000)
			})}}
		})
		q.Obey("live")
		for range 800 {
			if q.tick(); begun == 2 {
				break
			}
		}
		if begun != 2 || lies != 0 || len(q.broken) > 5 {
			t.Errorf("an alarm %d ticks after the third one: begun %d times, %d lie there, dug %d", after, begun, lies, len(q.broken))
		}
	}
}

// Its table stood there, and it had to make another one. Now it stays where it was used, and comes along when the bot goes away
// for its next step.
func TestTakesItsTableWithItAfterAnAlarm(t *testing.T) {
	t.Parallel()
	y := onLot(t, testworld.New(2, "stone"), geom.Cell{Y: 1}, map[string]int{plan.Table: 1, "iron_axe": 1})
	Living(y.Bot)
	y.Apply(protocol.SetTime{GameTime: 1000})
	fights, ended, stood := 0, 0, 0
	wins(y.Bot, func() bool { return fights == 0 && y.placed(plan.Table) > 0 }, func() {
		fights++
		y.Body.Position = y.Body.Position.Offset(-12, 0, 0)
	})
	livingOf(y.Bot).planner = plan.New[facts](func(string, int, bool) bot.Order { return bot.Order{} })
	livingOf(y.Bot).planner.Goal("sword", func(facts) []plan.Way {
		if stood > 0 {
			return []plan.Way{{simpleStep("go away", 10, func(j *bot.Job) { ended++; j.Wait(1000) })}}
		}
		return []plan.Way{{simpleStep("craft ", 10, func(j *bot.Job) {
			defer func() { stood = y.placed(plan.Table) }()
			craftAtTable("stone_sword", 1).Run(j)
		})}}
	})
	y.Obey("live")
	for range 1500 {
		if y.ticks(1); ended > 0 {
			break
		}
	}
	if fights != 1 || ended != 1 || stood != 1 || y.held(plan.Table) != 1 || y.placed(plan.Table) != 0 {
		t.Errorf("%d fights, ended %d, %d stood there after it, has %d, %d stand there", fights, ended, stood, y.held(plan.Table), y.placed(plan.Table))
	}
}

// The alarm comes while it is in a doorway. It shuts the door behind it before it plans anew.
func TestShutsItsDoorBeforeItLeavesAStep(t *testing.T) {
	t.Parallel()
	world, at := testworld.New(2, "stone"), cellAt(0, 1, 0)
	fill(world, -20, 1, 0, 20, 4, 0, "stone")
	putDoor(world, at, "south")
	g := start(t, world, at.Offset(0, 0, -3))
	Living(g.Bot)
	g.Apply(protocol.SetTime{GameTime: 1000})
	fights, begun, isShut := 0, 0, false
	wins(g.Bot, func() bool { return fights == 0 && !g.Grid.At(at).IsClosedDoor }, func() { fights++ })
	livingOf(g.Bot).planner = plan.New[facts](func(string, int, bool) bot.Order { return bot.Order{} })
	livingOf(g.Bot).planner.Goal("far", func(facts) []plan.Way {
		return []plan.Way{{simpleStep("go far", 10, func(j *bot.Job) {
			if begun++; begun == 2 {
				isShut = g.Grid.At(at).IsClosedDoor
				j.Wait(1000)
			}
			(&Trip{Goals: []geom.Cell{at.Offset(0, 0, 12)}, CanLeave: true}).Go(j)
		})}}
	})
	g.Obey("live")
	for range 400 {
		if g.tick(); begun == 2 {
			break
		}
	}
	if fights != 1 || begun != 2 || !isShut || g.Body.Position.Z > 5 {
		t.Errorf("%d fights, begun %d times, the door is shut: %v, at %v", fights, begun, isShut, g.Body.Position)
	}
}

// It runs down its steps without a stop, and an alarm on them does not wait for the lower end.
func TestLeavesItsStepWhileItRunsDown(t *testing.T) {
	t.Parallel()
	q, top, bottom := stepsWithRoom(t, 16, 5)
	q.Body.Position = middle(top)
	Living(q.Bot)
	q.Apply(protocol.SetTime{GameTime: 1000})
	fights, begun, left := 0, 0, 0.0
	wins(q.Bot, func() bool { return fights == 0 && q.Body.Position.Y < float64(top.Y-3) }, func() { fights++ })
	livingOf(q.Bot).planner = plan.New[facts](func(string, int, bool) bot.Order { return bot.Order{} })
	livingOf(q.Bot).planner.Goal("down", func(facts) []plan.Way {
		return []plan.Way{{simpleStep("go down", 10, func(j *bot.Job) {
			if begun++; begun == 2 {
				left = q.Body.Position.Y
				j.Wait(1000)
			}
			(&Trip{Goals: []geom.Cell{bottom}, CanLeave: true}).Go(j)
		})}}
	})
	q.Obey("live")
	for range 400 {
		if q.tick(); begun == 2 {
			break
		}
	}
	if fights != 1 || begun != 2 || left < float64(top.Y-9) {
		t.Errorf("%d fights, begun %d times, left it at %.1f, from %d to %d", fights, begun, left, top.Y, bottom.Y)
	}
}

// In the hole of the ore it is nowhere, and the floor of the tunnel is gone. It comes out first, with a block under its feet.
func TestDoesNotLeaveAStepInTheHoleOfTheOre(t *testing.T) {
	q := inRockAt(t, minesAt, func(world *grid.Grid) {
		fill(world, -1, minesAt, -1, 1, minesAt+1, 1, "stone")
		fill(world, 0, minesAt, -4, 0, minesAt+1, 4, "air")
		fill(world, 0, minesAt-2, 2, 0, minesAt-1, 2, "iron_ore")
	}, "stone_pickaxe")
	q.hideAll(cellAt(-20, minesAt-14, -20), cellAt(20, minesAt+8, 20))
	q.has("cobblestone", 20)
	q.Status.GameMode, q.Status.IsKnown, q.Status.Health, q.Status.Food = bot.Survival, true, fullHealth, healsFrom-1
	q.EachTick(func() {
		if len(q.broken) > 0 {
			q.Status.Health = 9 // and it has nothing to eat
		}
	})
	why, hasLeft := "", false
	outcome := q.ends(bot.Order{Skill: liveAlone, Title: liveAlone, Run: func(j *bot.Job) {
		why, hasLeft = routine.Leaving(func() {
			livingOf(q.Bot).step = newUnderway(j)
			getMore("raw_iron", 9).Run(j)
		})
	}}, 1500)
	if !hasLeft || q.held("raw_iron") == 0 || feetOf(q.Bot).Y != minesAt {
		t.Errorf("left %v, %q, with %d, at %v: %v", hasLeft, why, q.held("raw_iron"), q.Body.Position, outcome)
	}
	q.comesUp(cellAt(0, minesAt, 4))
	q.comesUp(cellAt(0, minesAt, -4))
}

// In a tunnel the table stands in the way, so it is taken along also when an alarm has come before the bot has used it.
func TestDoesNotLeaveItsTableInTheWay(t *testing.T) {
	world := testworld.New(2, "bedrock")
	fill(world, -12, 1, -12, 12, 6, 12, "bedrock")
	fill(world, 0, 1, -12, 0, 2, 12, "air")
	s := atBench(t, world, map[string]int{aTable: 1, "cobblestone": 9, "stone_axe": 1})
	fled := false
	s.Alarm("danger", 1, func(*bot.Bot) *bot.Order {
		if fled || s.placed(aTable) == 0 {
			return nil
		}
		fled = true
		return &bot.Order{Skill: "run", Title: "run", Run: func(j *bot.Job) {
			away := cellAt(0, 1, 9)
			if slices.ContainsFunc([]int{1, 2, 3, 4}, func(z int) bool { return s.Grid.At(cellAt(0, 1, z)).Name == aTable }) {
				away.Z = -away.Z
			}
			s.Body.Position = middle(away)
			j.Tick()
		}}
	})
	hasLeft := false
	outcome := s.ends(bot.Order{Skill: liveAlone, Title: liveAlone, Run: func(j *bot.Job) {
		_, hasLeft = routine.Leaving(func() {
			livingOf(s.Bot).step = newUnderway(j)
			craftAtTable(aFurnace, 1).Run(j)
		})
	}}, 1500)
	if !fled || hasLeft || s.placed(aTable) != 0 || s.held(aTable) != 1 || s.held(aFurnace) != 1 {
		t.Errorf("fled %v, left %v, %d tables stand there, it has %v: %v", fled, hasLeft, s.placed(aTable), s.Inventory.Counts(), outcome)
	}
}

// The alarm comes when it has dug up a step for its stair. That one is whole again before it leaves.
func TestDoesNotLeaveAHoleInItsSteps(t *testing.T) {
	t.Parallel()
	for _, runs := range []bool{false, true} {
		const steps = 15
		q, top, bottom := onItsStairs(t, steps)
		q.livesNear(steps)
		q.has(stairBlock, 30)
		start, fled, why, hasLeft := q.Body.Position, 0, "", false
		holes := func() (count int) {
			for n := 1; n <= steps; n++ {
				if isNothing(q.Grid.At(top.Offset(n-1, -n, 0))) {
					count++
				}
			}
			return count
		}
		wins(q.Bot, func() bool { return fled == 0 && holes() > 0 }, func() {
			if fled++; runs {
				q.Body.Position = start
			}
		})
		outcome := q.ends(onItsOwn(func(j *bot.Job) {
			why, hasLeft = routine.Leaving(func() {
				livingOf(q.Bot).step = newUnderway(j)
				goFar(j, bottom)
			})
		}), 3000)
		if fled != 1 || !hasLeft || holes() > 0 {
			t.Errorf("runs %v: fled %d times, left %v, %q, %d holes, at %v: %v", runs, fled, hasLeft, why, holes(), q.Body.Position, outcome)
		}
	}
}

// In the night a step is a part of a need, and so an alarm in the middle of it looks the same. It is hurt, but it has to get
// out of the danger first.
func TestLeavesNoStepWithinAnAlarm(t *testing.T) {
	t.Parallel()
	for _, isOther := range []bool{false, true} {
		q, why := openQuarry(t, meadow(), cellAt(0, 1, 0)), ""
		q.Status.GameMode, q.Status.IsKnown, q.Status.Health, q.Status.Food = bot.Survival, true, fullHealth, fullFood
		q.wants(q.ends(onItsOwn(func(j *bot.Job) {
			defer j.OnlyStaying()()
			step := newUnderway(j)
			if isOther {
				step.job = &bot.Job{}
			}
			livingOf(q.Bot).step = step
			q.Status.Health, q.Status.Food = 9, healsFrom-1
			why, _ = whyLeave(j)
		}), 100), "")
		if (why == "") != isOther {
			t.Errorf("in an alarm %v: %q", isOther, why)
		}
	}
}

package skills

import (
	"fmt"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// onMeadow is a bot without a home at night on open ground. In its hut it has only its hands.
func onMeadow(t *testing.T, world *grid.Grid, items map[string]int) *awake {
	return startAwake(t, func() *awake {
		y := onLot(t, world, origin, items)
		addGroundTags(y)
		return &awake{lot: y}
	})
}

// inTheLid are the blocks of its hut that stand there.
func (a *awake) inTheLid() int { return a.placed("oak_planks") }

// Earth can be dug by hand, and three blocks below the hut the night changes nothing. So it works there all night with the
// hut above it. In the morning it comes up, and has all of its blocks again.
func TestDigsDownFromItsHutForWork(t *testing.T) {
	a := onMeadow(t, meadow(), map[string]int{"oak_planks": 10})
	a.work("dig", 100, facts.canDig, func() bool { return true })
	a.Jobs.Give(Live())
	a.until(13000, 14500)
	a.wants("under the ground", isUnderGround(&a.Grid.View, feetOf(a.Bot)), true)
	a.wants("feet", feetOf(a.Bot).Y, -2)
	a.wants("in the lid", a.inTheLid(), 10)
	a.outside = 0
	a.until(14500, lightTicks)
	a.wants("ticks outside", a.outside, 0)
	if a.partAtWork() < 0.8 {
		t.Errorf("it works %.2f of the night", a.partAtWork())
	}
	a.until(lightTicks, lightTicks+1500)
	a.wants("under the ground by day", isUnderGround(&a.Grid.View, feetOf(a.Bot)), false)
	a.wants("left of the hut", a.inTheLid(), 0)
	a.wants("planks", a.held("oak_planks"), 10)
}

// It stays in its hut as before when it must not dig there or cannot, and when it has nothing to do down there.
func TestStaysInItsHutWhereItCannotDigDown(t *testing.T) {
	all := func() bool { return true }
	for what, s := range map[string]struct {
		change   func(world *grid.Grid)
		isInside func(facts) bool
		items    map[string]int
		digs     bool
	}{
		"earth":                    {isInside: facts.canDig, digs: true},
		"nothing to do down there": {isInside: never},
		"stone by hand":            {change: func(w *grid.Grid) { fill(w, -32, -3, -32, 31, 0, 31, "stone") }, isInside: facts.canDig},
		"stone with a pickaxe": {change: func(w *grid.Grid) { fill(w, -32, -3, -32, 31, 0, 31, "stone") }, isInside: facts.canDig,
			items: map[string]int{"wooden_pickaxe": 1}, digs: true},
		"stone below the grass": {change: func(w *grid.Grid) { fill(w, -32, -3, -32, 31, -1, 31, "stone") }, isInside: facts.canDig},
		"water below":           {change: func(w *grid.Grid) { fill(w, -32, -2, -32, 31, -2, 31, "water") }, isInside: facts.canDig},
		"lava below":            {change: func(w *grid.Grid) { fill(w, -32, -2, -32, 31, -2, 31, "lava") }, isInside: facts.canDig},
		"a cave below":          {change: func(w *grid.Grid) { fill(w, -32, -6, -32, 31, -2, 31, "air") }, isInside: facts.canDig},
		"gravel over a cave": {change: func(w *grid.Grid) {
			fill(w, -32, -6, -32, 31, -3, 31, "air")
			fill(w, -32, -2, -32, 31, -2, 31, "gravel")
		}, isInside: facts.canDig},
		"sand on the earth":    {change: func(w *grid.Grid) { fill(w, -32, 0, -32, 31, 0, 31, "sand") }, isInside: facts.canDig},
		"gravel on the earth":  {change: func(w *grid.Grid) { fill(w, -32, -1, -32, 31, 0, 31, "gravel") }, isInside: facts.canDig},
		"on somebody's cellar": {change: func(w *grid.Grid) { fill(w, -32, -2, -32, 31, -2, 31, "stone_bricks") }, isInside: facts.canDig},
	} {
		t.Run(what, func(t *testing.T) {
			world, items := meadow(), map[string]int{"oak_planks": 10}
			if s.change != nil {
				s.change(world)
			}
			for name, count := range s.items {
				items[name] = count
			}
			a := onMeadow(t, world, items)
			a.work("dig", 100, s.isInside, all)
			a.Jobs.Give(Live())
			a.until(13000, 14500)
			a.wants("under the ground", isUnderGround(&a.Grid.View, feetOf(a.Bot)), s.digs)
			a.wants("works", a.done["dig"] > 0, s.digs)
			a.wants("in its hut", housingOf(a.Bot).isClosedIn(a.Bot), !s.digs)
			if !s.digs {
				a.wants("height", feetOf(a.Bot).Y, 1)
				a.wants("the ground is whole", len(a.broken), 0)
			}
			a.wants("in the walls", a.inTheLid(), 10)
		})
	}
}

// It does not see that there is stone under the grass. Then it is a block deeper, still closed in, and stays there.
func TestStaysClosedInWhenItSeesTooLateThatItGetsNoDeeper(t *testing.T) {
	world := meadow()
	fill(world, -32, -3, -32, 31, -1, 31, "stone")
	for x := -12; x <= 12; x++ {
		for z := -12; z <= 12; z++ {
			world.Change(cellAt(x, -1, z), blocks.UnseenID)
			world.Change(cellAt(x, -2, z), blocks.UnseenID)
		}
	}
	a := onMeadow(t, world, map[string]int{"oak_planks": 10})
	a.work("dig", 100, facts.canDig, func() bool { return true })
	a.Jobs.Give(Live())
	a.until(13000, 14500)
	a.wants("in its hut", housingOf(a.Bot).isClosedIn(a.Bot), true)
	a.wants("height", feetOf(a.Bot).Y, 0)
	a.until(lightTicks, lightTicks+1500)
	a.wants("planks", a.held("oak_planks"), 10)
}

// hides the ground below the meadow. What a block has hidden, the bot sees when that is gone, and only what is right beside.
type hidden struct{ world, truth *grid.Grid }

func (h hidden) ColumnReplaced(grid.Column) {}

func (h hidden) BlockChanged(cell geom.Cell) {
	if !h.world.At(cell).IsAir {
		return
	}
	for _, side := range normals {
		if beside := cell.Add(side); h.world.At(beside) == blocks.Unseen {
			h.world.Change(beside, h.truth.At(beside).ID)
		}
	}
}

func hideTheGround(change func(w *grid.Grid)) *grid.Grid {
	world, truth := meadow(), meadow()
	change(world)
	change(truth)
	for x := -12; x <= 12; x++ {
		for y := -14; y < 0; y++ {
			for z := -12; z <= 12; z++ {
				world.Change(cellAt(x, y, z), blocks.UnseenID)
			}
		}
	}
	world.Observe(hidden{world, truth})
	return world
}

// Lava or a high cave under two or three blocks of earth: before it digs away the second block on which it stands, it looks
// beside that what is below. Then it stays where it is, also later in the night, and has its blocks again in the morning.
func TestLooksWhatIsBelowBeforeItDigsDown(t *testing.T) {
	for what, s := range map[string]struct {
		change func(w *grid.Grid)
		feet   int
	}{
		"earth":                  {func(*grid.Grid) {}, -2},
		"lava under two blocks":  {func(w *grid.Grid) { fill(w, -12, -3, -12, 12, -2, 12, "lava") }, 0},
		"water under two blocks": {func(w *grid.Grid) { fill(w, -12, -3, -12, 12, -2, 12, "water") }, 0},
		"cave under two blocks":  {func(w *grid.Grid) { fill(w, -12, -12, -12, 12, -2, 12, "air") }, 0},
		"cave under three":       {func(w *grid.Grid) { fill(w, -12, -12, -12, 12, -3, 12, "air") }, -1},
	} {
		t.Run(what, func(t *testing.T) {
			a := onMeadow(t, hideTheGround(s.change), map[string]int{"oak_planks": 14})
			a.work("dig", 100, facts.canDig, func() bool { return true })
			a.Jobs.Give(Live())
			a.until(13000, 16500)
			a.wants("feet", feetOf(a.Bot).Y, s.feet)
			a.until(lightTicks, lightTicks+1500)
			a.wants("under the ground by day", isUnderGround(&a.Grid.View, feetOf(a.Bot)), false)
			a.wants("planks", a.held("oak_planks"), 14)
		})
	}
}

// The evening came when its stairs were two steps deep. Its hut was the roof over them, so it took that for a mine and opened
// the hut for its work, and had no roof any more. It closed itself in again, all night long.
func TestDigsDownFromItsHutInStairsThatItHasBegun(t *testing.T) {
	for steps := 1; steps <= 4; steps++ {
		t.Run(fmt.Sprint(steps), func(t *testing.T) {
			a := onMeadow(t, rock(), map[string]int{"dirt": 14, "stone_pickaxe": 1})
			for step := range steps + 1 {
				fill(a.Grid, step, 1-step, 0, step, 4-step, 0, "air")
			}
			end := cellAt(steps, 1-steps, 0)
			placesOf(a.Bot).dugStairs(a.Bot, end, end)
			a.goesTo(end)
			a.work("dig", 100, facts.canDig, func() bool { return true })
			a.Jobs.Give(Live())
			a.until(12600, 15000)
			if part := float64(a.busy) / (15000 - 12600); part < 0.7 {
				t.Errorf("it works %.2f of the time, at %v", part, feetOf(a.Bot))
			}
			a.until(15000, lightTicks+1500)
			a.wants("under the ground by day", isUnderGround(&a.Grid.View, feetOf(a.Bot)), false)
			laid := len(placesOf(a.Bot).laidIn(a.Dimension.Name)) // a step on its way out
			a.wants("earth", a.held("dirt")+laid, 14)
		})
	}
}

// The home of the bot does not get a hole in its floor or before its door.
func TestDoesNotDigDownInItsHome(t *testing.T) {
	a := livesAtHome(t)
	home, _ := homeOf(a.Bot)
	ground := soilOf(a.Bot, &a.Grid.View, "")
	for what, cell := range map[string]geom.Cell{"inside": home.at(0, 1), "before the door": home.at(0, -3), "": home.at(0, -12)} {
		testworld.Put(a.Grid, cell.Offset(0, 3, 0), "stone") // a roof
		why := "the home of the bot stands on it"
		if what == "" {
			why = ""
		}
		a.wants("why not "+what, ground.whyNotDeeper(cell).why, why)
	}
}

// A mine with more cells than a place to be caught in has: the way out is still beside the hut.
func TestComesOutOfALargeMine(t *testing.T) {
	a := onMeadow(t, meadow(), map[string]int{"oak_planks": 10, "stone_pickaxe": 1})
	a.work("dig", 100, facts.canDig, func() bool { return true })
	a.Jobs.Give(Live())
	a.until(13000, 14500)
	here := feetOf(a.Bot)
	fill(a.Grid, here.X-12, here.Y-1, here.Z-12, here.X+12, here.Y+1, here.Z+12, "air")
	fill(a.Grid, here.X-12, here.Y-2, here.Z-12, here.X+12, here.Y-2, here.Z+12, "stone")
	testworld.Put(a.Grid, here.Offset(0, -1, 0), "stone")
	a.until(lightTicks-200, lightTicks+1500)
	a.wants("under the ground by day", isUnderGround(&a.Grid.View, feetOf(a.Bot)), false)
	a.wants("planks", a.held("oak_planks"), 10)
}

// Somebody calls it in the middle of the night: it gets out of there for that, and leaves its hut where it is.
func TestComesOutForAnOrderAtNight(t *testing.T) {
	a := onMeadow(t, hideTheGround(func(*grid.Grid) {}), map[string]int{"oak_planks": 10})
	a.work("dig", 100, facts.canDig, func() bool { return true })
	a.Jobs.Give(Live())
	a.until(13000, 14500)
	a.wants("under the ground", isUnderGround(&a.Grid.View, feetOf(a.Bot)), true)
	there := cellAt(12, 1, 12)
	a.Jobs.Give(bot.Order{Skill: "go", Title: "go", Run: func(j *bot.Job) {
		j.LookAfterItself()
		(&Trip{Goals: []geom.Cell{there}}).Go(j)
	}})
	a.until(14500, 14900)
	a.wants("where it is", standsOn(a.Bot).cell, there)
	a.wants("planks of the hut", a.placed("oak_planks"), 10)
}

package skills

import (
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// It wants one log, and more lie around. Somebody who asks for a number gets that.
func TestTakesAlongWhatIsWorthTheWay(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		lies []geom.Vec
		what string
		want int
	}{
		{"near", []geom.Vec{at(4.5, 1, 0.5), at(8.5, 1, 3.5), at(6.5, 1, -8.5)}, "oak_log", 3},
		{"too far", []geom.Vec{at(4.5, 1, 0.5), at(24.5, 1, 3.5)}, "oak_log", 1},
		{"a long way round", []geom.Vec{at(4.5, 1, 0.5), at(-6.5, 1, 0.5)}, "oak_log", 1},
		{"worth nothing", []geom.Vec{at(4.5, 1, 0.5), at(8.5, 1, 3.5)}, "dead_bush", 1},
	} {
		world := testworld.Flat()
		box(world, -4, 1, -28, -4, 5, 28, "stone")
		y := newYard(t, world, home0, at(20.5, 1, 20.5))
		y.dropLog("oak_log", c.lies[0])
		for _, place := range c.lies[1:] {
			y.dropLog(c.what, place)
		}
		isDone := false
		y.alone(func(j *bot.Job) {
			w, from, _ := sourceOf(y.Bot, "logs")
			collect(j, w, 1, from)
			isDone = true
		})
		y.until(func() bool { return isDone }, 3000)
		if got := y.held("oak_log") + y.held("dead_bush"); got != c.want {
			t.Errorf("%s: %d", c.name, got)
		}
	}
}

// The leaves are too high to get up there.
func TestBreaksTheLeavesOnWhichALogLies(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{grownLeaves("oak"), "oak_leaves[persistent=true]", "stone"} {
		world := testworld.Flat()
		box(world, 5, 3, 3, 7, 4, 5, kind)
		y := newYard(t, world, home0, at(20.5, 1, 20.5))
		y.dropLog("oak_log", at(6.5, 5, 4.5))
		isDone := false
		y.alone(func(j *bot.Job) {
			w, from, _ := sourceOf(y.Bot, "logs")
			routine.Try(func() { collect(j, w, 1, from) })
			isDone = true
		})
		y.until(func() bool { return isDone }, 3000)
		want := 0
		if kind == grownLeaves("oak") {
			want = 1
		}
		if got := y.held("oak_log"); got != want || want == 0 && world.State(6, 4, 4).IsAir {
			t.Errorf("%s: it has %d", kind, got)
		}
	}
}

func TestWorthOfDrop(t *testing.T) {
	t.Parallel()
	y := newYard(t, testworld.Flat(), home0, boss0)
	for _, c := range []struct {
		item  string
		count int
		want  float64
	}{{"oak_log", 2, 2 * ticksForLog}, {"raw_iron", 1, 200}, {"mutton", 1, ticksForAnimal}, {"cobblestone", 3, 180}, {"dirt", 9, 0}} {
		if got := worthOfDrop(y.Bot, c.item, c.count); got != c.want {
			t.Errorf("%s: %v", c.item, got)
		}
	}
	y.has(20, "cobblestone", stockOfStone)
	y.tick()
	if got := worthOfDrop(y.Bot, "cobblestone", 9); got != 0 {
		t.Error("there is plenty of it", got)
	}
	if worthOfDrop(y.Bot, "diamond", 1) <= worthOfDrop(y.Bot, "raw_iron", 1) {
		t.Error("a diamond")
	}
}

package skills

import (
	"math"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/physics"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Down over steps without a stop on each, as a player who holds the keys: with room over the head the body flies over the
// edges of some. The physics says before each tick where it comes down, and whether it could still stop there on the way.
// So it needs no rule for how much room that takes, and goes step by step where there is too little.

const (
	fewestInARun = 2  // steps
	mostInAir    = 20 // ticks, until it comes down on the way
	ticksToStop  = 20
)

// straightDown is the index of the last cell to which the way goes on in one direction from the one before i, level or
// down, past nothing that hurts. Less than i when it does not.
func straightDown(view *grid.View, way []geom.Cell, i int) (last int) {
	if i < 1 {
		return i - 1
	}
	space, turn, falls := path.NewSpace(view), way[i].Sub(way[i-1]), false
	if turn.X == 0 && turn.Z == 0 {
		return i - 1
	}
	from := space.At(way[i-1])
	for last = i - 1; last+1 < len(way); last++ {
		to := space.At(way[last+1])
		side := to.Cell.Sub(from.Cell)
		if side.X != turn.X || side.Z != turn.Z || geom.Gt(to.FloorY, from.FloorY) || !to.CanStand || to.CanHold || to.IsSlippery ||
			view.At(from.Cell).IsClosedDoor || view.At(to.Cell).IsClosedDoor || path.IsField(view.At(to.Cell)) ||
			path.IsField(view.At(to.Cell.Offset(0, -1, 0))) || !space.CanGo(from, to) || hasHarmBeside(view, from, to, true) {
			break
		}
		falls, from = falls || to.FloorY < from.FloorY, to
	}
	if !falls {
		return i - 1
	}
	return last
}

// runDown from before the cell i, as far as the way goes straight. It returns the index of the next cell to go to, i when
// there is nothing to gain. The last step is left to one of its own, which knows whether the bot has to stop there.
func (t *Trip) runDown(j *bot.Job, way []geom.Cell, i int) int {
	b := j.Bot
	last := straightDown(&b.Grid.View, way, i)
	if last-i+1 < fewestInARun || standsOn(b) != (spot{way[i-1], true}) {
		return i
	}
	r, done, interruptions := downhill{way: way[:last+1], from: i - 1}, i-1, j.Interruptions
	for ticks := 0; ticks < mostStepTicks; ticks++ {
		if b.Body.OnGround && t.isOver() {
			return len(way)
		}
		target := middle(way[last])
		keys := physics.Keys{Direction: geom.Vec2{X: target.X - b.Body.Position.X, Z: target.Z - b.Body.Position.Z}.Normalized(),
			Sprint: t.mayRun(b)}
		if keys.Sprint && !r.isSafe(&b.Grid.View, b.Body, keys, b.Status.Food) { // slower it may get under the next edge
			keys.Sprint = false
		}
		if !keys.Sprint && !r.isSafe(&b.Grid.View, b.Body, keys, b.Status.Food) {
			if b.Body.OnGround {
				break
			}
			keys = b.Body.Hold(&b.Grid.View) // until it has come down
		}
		t.walksAt(b.Body.Position)
		lookAhead(b, ahead(way, done))
		b.Press(keys)
		j.Tick()
		if j.Interruptions > interruptions {
			if k := r.at(&b.Body); k < 0 && b.Body.OnGround {
				routine.Fail(routine.Stuck, "driven from the steps from %v to %v to %v", way[i-1], way[last], b.Body.Position)
			}
			interruptions = j.Interruptions
		}
		k := min(r.at(&b.Body), last-1) // it can be over the last cell, and still on the edge of the step before
		if k <= done {
			continue
		}
		now := j.Ticks
		for ; done < k; done++ {
			t.passes(j, way[done], way[done+1])
		}
		t.mayLeave(j)
		if ticks = 0; done == last-1 || j.Ticks > now { // it has put up a torch, and can be somewhere else
			break
		}
	}
	return done + 1
}

// downhill is a part of a way that goes straight down, from the cell with that index on.
type downhill struct {
	way  []geom.Cell
	from int
}

// at is the index of the cell over which the body stands, on its floor, on the lower half of a stair or still on the edge
// of the one before. -1 when it is in the air or beside the way.
func (d downhill) at(body *physics.Body) int {
	if !body.OnGround {
		return -1
	}
	here := body.Position.Cell()
	for k := d.from; k < len(d.way); k++ {
		if c := d.way[k]; c.X == here.X && c.Z == here.Z {
			if up := body.Position.Y - float64(c.Y); up < -path.StepHeight || up > 1+geom.Tolerance {
				return -1
			}
			return k
		}
	}
	return -1
}

// isSafe is whether the body can press the keys now. It comes down on the way, hits nothing with its head before, does not
// fall too deep, and can stop there.
func (d downhill) isSafe(view *grid.View, body physics.Body, keys physics.Keys, food int) bool {
	tick := func(keys physics.Keys) bool {
		if keys.Sprint && !body.CanSprint(view, keys, food) {
			keys.Sprint = false
		}
		fallen, y := body.FallDistance, body.Position.Y
		body.Tick(view, keys)
		return fallen+max(0, y-body.Position.Y) <= path.MaxFall+geom.Tolerance
	}
	for n := 0; n == 0 || !body.OnGround; n++ {
		if n == mostInAir || !tick(keys) || body.HitsWall {
			return false
		}
	}
	for range ticksToStop {
		if body.OnGround && math.Hypot(body.Velocity.X, body.Velocity.Z) < slow {
			break
		}
		if !tick(physics.Keys{Direction: body.Steer(view, geom.Vec2{}, false)}) { // a wall is no harm now
			return false
		}
	}
	return d.at(&body) >= 0
}

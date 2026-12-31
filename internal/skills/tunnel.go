package skills

import (
	"context"
	"math"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
)

// The bot digs a way one step after another: down as stairs, level, or up. Each step is good only when the bot can also
// take it back, so it comes out again as it has come. A search over such steps finds the way to ore that no way leads
// to, and one down that does not end after a few steps at lava, gravel or somebody's house.

const (
	digPrice     = 4   // blocks of a way that take as long as to dig one away
	turnPrice    = 0.5 // so that stairs are straight
	enoughDeeper = 5   // steps down that stairs have to have before them
	mostTunnel   = 16  // steps to ore
	mostTunnels  = 600 // steps that the search looks at
	eachDeeper   = 1 + path.CostFall + 3*digPrice
)

var stairDirections = [...]geom.Cell{{X: 1}, {Z: 1}, {X: -1}, {Z: -1}}

// digStep is a step to a neighbouring column, for which the bot has to dig.
type digStep struct{ from, to geom.Cell }

func (s digStep) direction() geom.Cell { return geom.Cell{X: s.to.X - s.from.X, Z: s.to.Z - s.from.Z} }

// stepsFrom the cell, those in the direction first. The lowest is the lowest from which the bot can jump up again: one
// block down, but not from mud and such.
func stepsFrom(space *path.Space, from, direction geom.Cell) (out []digStep) {
	first := 0
	for i, d := range stairDirections {
		if d == direction {
			first = i
		}
	}
	lowest := int(math.Ceil(space.At(from).FloorY - path.JumpHeight))
	for up := range 3 {
		for i := range stairDirections {
			side := stairDirections[(first+i)%len(stairDirections)]
			out = append(out, digStep{from, geom.Cell{X: from.X + side.X, Y: lowest + up, Z: from.Z + side.Z}})
		}
	}
	return out
}

// roomFor the step: all cells that have to be free, in the order in which the bot digs them. Down there is also room to
// jump up again.
func roomFor(space *path.Space, step digStep) (out []geom.Cell) {
	start, end := space.At(step.from).FloorY, float64(step.to.Y)
	top := geom.Floor(max(start, end) + geom.PlayerHeight - geom.Tolerance)
	if step.to.Y > step.from.Y { // to jump
		for y := step.from.Y + 2; y <= top; y++ {
			out = append(out, geom.Cell{X: step.from.X, Y: y, Z: step.from.Z})
		}
	}
	for y := top; y >= step.to.Y; y-- {
		out = append(out, geom.Cell{X: step.to.X, Y: y, Z: step.to.Z})
	}
	return out
}

// toDig are the blocks to dig for the step, in order. Not ok when the bot must not do it: the floor has to be firm, all
// that is in the way has to be the bot's to take, and there has to be a way there and back when that is gone.
func (s *soil) toDig(step digStep) (dug []geom.Cell, ok bool) {
	floor := s.At(step.to.Offset(0, -1, 0))
	if floor != blocks.Unseen && (!floor.IsFull || s.has(floor, isFalling) || floor.IsHarmful) || step.to.Y-1 < s.lowest {
		return nil, false
	}
	space := path.NewSpace(s.View)
	for _, cell := range roomFor(space, step) {
		state := s.At(cell)
		if state.IsHarmful && state != blocks.Unseen || !s.isSafe(cell) {
			return nil, false
		}
		if !isNothing(state) {
			if !s.mayClear(cell) {
				return nil, false
			}
			dug = append(dug, cell)
		}
	}
	after := path.NewSpace(s.after(step, dug))
	here, there := after.At(step.from), after.At(step.to)
	return dug, after.CanGo(here, there) && after.CanGo(there, here)
}

// after the step is dug. Its floor is stone when the bot does not see it yet.
func (s *soil) after(step digStep, dug []geom.Cell) *grid.View {
	view, floor := s.without(dug...), step.to.Offset(0, -1, 0)
	if s.At(floor) == blocks.Unseen {
		view = view.With(map[geom.Cell]*blocks.State{floor: stone})
	}
	return view
}

// digSeed is a cell from which the bot could begin, and what it costs to get there.
type digSeed struct {
	cell geom.Cell
	cost float64
}

// digSearch is what to look for.
type digSearch struct {
	seeds     []digSeed
	direction geom.Cell // to go on with
	bad       map[digStep]bool
	targets   map[geom.Cell]bool // blocks to get, one is enough; nil for stairs down
}

type dugCell struct {
	step   digStep // that leads to it; from == to at a seed
	before *dugCell
	soil   *soil // with all that was dug on the way there
	cost   float64
	steps  int
	depth  int // below its seed
	isGoal bool
}

// search for steps to a target, or down as far as it takes to know that the stairs do not end soon. When all of them do,
// it returns those that get the deepest.
func (q digSearch) search(ctx context.Context, s *soil) []digStep {
	waiting, closed, looked := cheapest[*dugCell]{}, map[geom.Cell]bool{}, 0
	for _, seed := range q.seeds {
		at := &dugCell{step: digStep{seed.cell, seed.cell}, soil: s, cost: seed.cost}
		waiting.push(seed.cost+q.estimate(at), at)
	}
	var deepest *dugCell
	for looked < mostTunnels && ctx.Err() == nil {
		_, here, ok := waiting.pop()
		if !ok {
			break
		}
		if here.isGoal || q.targets == nil && here.depth >= enoughDeeper {
			return here.way()
		}
		if closed[here.step.to] {
			continue
		}
		closed[here.step.to] = true
		looked++
		if here.depth > 0 && (deepest == nil || here.depth > deepest.depth) {
			deepest = here
		}
		if q.targets != nil && here.steps == mostTunnel {
			continue
		}
		direction := here.step.direction()
		if here.before == nil {
			direction = q.direction
		}
		for _, step := range stepsFrom(path.NewSpace(here.soil.View), here.step.to, direction) {
			if closed[step.to] || q.bad[step] {
				continue
			}
			dug, ok := here.soil.toDig(step)
			if !ok || len(dug) > 0 && closesAWay(here.soil.View, dug) {
				continue
			}
			next := &dugCell{step: step, before: here, soil: here.soil, cost: here.cost + 1, steps: here.steps + 1,
				depth: here.depth + step.from.Y - step.to.Y}
			if len(dug) > 0 {
				next.soil = here.soil.in(here.soil.after(step, dug))
			}
			switch {
			case step.to.Y < step.from.Y:
				next.cost += path.CostFall
			case step.to.Y > step.from.Y:
				next.cost += path.CostClimb
			}
			if direction != step.direction() {
				next.cost += turnPrice
			}
			for _, cell := range dug {
				if len(here.soil.At(cell).Collision) > 0 {
					next.cost += digPrice
				}
				next.isGoal = next.isGoal || q.targets[cell]
			}
			waiting.push(next.cost+q.estimate(next), next)
		}
	}
	if q.targets == nil && deepest != nil {
		return deepest.way()
	}
	return nil
}

// estimate is about what the rest costs through stone. It can be too much, then the search is quicker and the way not
// quite the cheapest.
func (q digSearch) estimate(at *dugCell) float64 {
	if at.isGoal {
		return 0
	}
	if q.targets == nil {
		return float64(max(0, enoughDeeper-at.depth)) * eachDeeper
	}
	least := math.Inf(1)
	for target := range q.targets {
		way := target.Sub(at.step.to)
		steps := max(abs(way.X)+abs(way.Z), abs(way.Y))
		least = min(least, float64(max(0, steps-1))*(1+2*digPrice))
	}
	return least
}

func abs(n int) int { return max(n, -n) }

func (c *dugCell) way() []digStep {
	out := make([]digStep, c.steps)
	for i := len(out) - 1; i >= 0; i-- {
		out[i], c = c.step, c.before
	}
	return out
}

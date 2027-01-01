package skills

import (
	"context"
	"maps"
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
	// A hole that is wider it does not cross. Its own tunnels and the corridors of a mineshaft have up to 3 blocks. To lay one is
	// no dearer than to dig a step, but on a bridge there is no wall beside the bot, and what hits it there throws it down.
	mostFloors = 4
	layPrice   = (ticksToLay + ticksToGetAgain) / path.TicksPerBlock
	lavaBelow  = 16 // blocks, in which there must be none under a floor that it lays
	eachDeeper = 1 + path.CostFall + 3*digPrice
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

// toDig are the blocks to dig for the step, in order, or why the bot must not do it: the floor has to be firm, or the bot
// has to be able to lay one, all that is in the way has to be the bot's to take, and there has to be a way there and back
// when that is gone.
func (s *soil) toDig(step digStep) (dug []geom.Cell, no noDig) {
	lays := s.lacksFloor(step)
	if lays {
		no = s.whyNotLay(step)
	} else {
		no = s.whyNoFloor(step.to.Offset(0, -1, 0))
	}
	if !no.isAllowed() {
		return nil, no
	}
	space := path.NewSpace(s.View)
	for _, cell := range roomFor(space, step) {
		state := s.At(cell)
		if state.IsHarmful && state != blocks.Unseen {
			return nil, noDig{why: "this hurts", at: cell}
		}
		if no = s.whyUnsafe(cell); !no.isAllowed() {
			return nil, no
		}
		if !isNothing(state) {
			if no = s.whyNotClear(cell); !no.isAllowed() {
				return nil, no
			}
			dug = append(dug, cell)
		}
	}
	changed := s.after(step, dug)
	if below := step.to.Offset(0, -2, 0); lays && closesIn(s.View, changed, []geom.Cell{below}) {
		return dug, noDig{why: "a floor there would be in somebody's way", at: below}
	}
	after := path.NewSpace(changed)
	here, there := after.At(step.from), after.At(step.to)
	if why := after.WhyNot(here, there); why != path.Allowed {
		return dug, noDig{"there would be no step there", step.to, why}
	}
	if why := after.WhyNot(there, here); why != path.Allowed {
		return dug, noDig{"there would be no step back", step.from, why}
	}
	return dug, noDig{}
}

// whyNoFloor is why the bot must not dig its way to where it stands on the block.
func (s *soil) whyNoFloor(under geom.Cell) noDig {
	switch floor := s.At(under); {
	case floor == blocks.Unseen:
	case !floor.IsFull:
		return noDig{why: "this is no whole block to stand on", at: under}
	case s.has(floor, isFalling):
		return noDig{why: "the floor could fall", at: under}
	case floor.IsHarmful:
		return noDig{why: "the floor hurts", at: under}
	}
	if under.Y < s.lowest {
		return noDig{why: "it is too near to the bottom of the world", at: under}
	}
	return noDig{}
}

// lacksFloor is whether there is nothing where the floor of the step has to be, and the bot could lay one.
func (s *soil) lacksFloor(step digStep) bool {
	state := s.At(step.to.Offset(0, -1, 0))
	return s.mayLay != nil && state.IsKnown() && isNothing(state) && state.FluidAmount == 0
}

// whyNotLay a floor for the step: only under the ground, over a narrow hole without lava, and beside something firm.
func (s *soil) whyNotLay(step digStep) noDig {
	under, way := step.to.Offset(0, -1, 0), step.to.Sub(step.from)
	switch {
	case !isUnderGround(s.View, step.to):
		return noDig{why: "there is no ground under the open sky", at: under}
	case under.Y < s.lowest:
		return noDig{why: "it is too near to the bottom of the world", at: under}
	case !s.mayLay(s.View, under):
		return noDig{why: "the bot must not place a floor there", at: under}
	}
	if no := s.whyUnsafe(under); !no.isAllowed() {
		return no
	}
	isOpen := func(cell geom.Cell) bool { return s.At(cell) != blocks.Unseen && !s.At(cell).IsFull }
	width := 1
	for at := under.Add(way); isOpen(at) && width <= mostFloors; at = at.Add(way) {
		width++
	}
	for at := under.Sub(way); !isOpen(at) && isOpen(at.Offset(0, -1, 0)) && width <= mostFloors; at = at.Sub(way) {
		width++ // it stands on a bridge already
	}
	if width > mostFloors {
		return noDig{why: "the hole is too wide", at: under}
	}
	if width > s.blocks {
		return noDig{why: "the bot has too few blocks for the hole", at: under}
	}
	isFirm := false
	for _, side := range touching {
		if side.Y > 0 {
			continue
		}
		isFirm = isFirm || !isOpen(under.Add(side))
		for at, n := under.Add(side), 0; n < lavaBelow && len(s.At(at).Collision) == 0; at, n = at.Offset(0, -1, 0), n+1 {
			if s.At(at).IsLava {
				return noDig{why: "there is lava below", at: at}
			}
		}
	}
	if !isFirm {
		return noDig{why: "there is nothing beside it to place a floor on", at: under}
	}
	return noDig{}
}

// after the step is dug, and its floor is laid when there is none. That and what is over it are stone when the bot does not
// see them yet. It looks again when they are open.
func (s *soil) after(step digStep, dug []geom.Cell) *grid.View {
	view, hidden := s.without(dug...), map[geom.Cell]*blocks.State{}
	if floor := step.to.Offset(0, -1, 0); s.At(floor) == blocks.Unseen || s.lacksFloor(step) {
		hidden[floor] = stone
	}
	for _, cell := range dug {
		if over := cell.Offset(0, 1, 0); view.At(over) == blocks.Unseen {
			hidden[over] = stone
		}
	}
	if len(hidden) > 0 {
		view = view.With(hidden)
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
	targets   map[geom.Cell]bool       // blocks to get, one is enough; nil for stairs
	isWorth   func(way []digStep) bool // whether what such a way gets is worth it; the search goes on to other targets when not
	isUp      bool                     // stairs up, which stay under the ground

	notes *digNotes // nil when there is no debug log
}

type dugCell struct {
	step   digStep // that leads to it; from == to at a seed
	before *dugCell
	soil   *soil // with all that was dug on the way there
	cost   float64
	steps  int
	depth  int // below its seed, or above it for stairs up
	isGoal bool
}

// search for steps to a target, or down as far as it takes to know that the stairs do not end soon. When all of them do,
// it returns those that get the deepest.
func (q digSearch) search(ctx context.Context, s *soil) []digStep {
	q.notes = newDigNotes()
	way, looked := q.find(ctx, s)
	q.describe(s, way, looked)
	return way
}

func (q digSearch) find(ctx context.Context, s *soil) (way []digStep, looked int) {
	waiting, closed := cheapest[*dugCell]{}, map[geom.Cell]bool{}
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
			way := here.way()
			if !here.isGoal || q.isWorth == nil || q.isWorth(way) {
				return way, looked
			}
			maps.DeleteFunc(q.targets, func(c geom.Cell, _ bool) bool { return isNothing(here.soil.At(c)) })
			if len(q.targets) == 0 {
				break
			}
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
			if closed[step.to] {
				continue
			}
			if q.bad[step] {
				q.notes.add(here.soil.View, step.from, step.to, noDig{why: "it has not worked before", at: step.to})
				continue
			}
			if q.isUp && !isUnderGround(here.soil.View, step.to) {
				continue
			}
			dug, no := here.soil.toDig(step)
			if no.isAllowed() && len(dug) > 0 && closesAWay(here.soil.View, dug) {
				no = noDig{why: wouldClose, at: dug[0]}
			}
			if !no.isAllowed() {
				q.notes.add(here.soil.View, step.from, step.to, no)
				continue
			}
			deeper := step.from.Y - step.to.Y
			if q.isUp {
				deeper = -deeper
			}
			next := &dugCell{step: step, before: here, soil: here.soil, cost: here.cost + 1, steps: here.steps + 1,
				depth: here.depth + deeper}
			lays := here.soil.lacksFloor(step)
			if lays {
				next.cost += layPrice
			}
			if len(dug) > 0 || lays {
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
				next.isGoal = next.isGoal || q.targets[cell] && !lays // it would fall into the hole before that has a floor
			}
			waiting.push(next.cost+q.estimate(next), next)
		}
	}
	if q.targets == nil && deepest != nil {
		return deepest.way(), looked
	}
	return nil, looked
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

package physics

import (
	"math"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
)

const (
	epsilon = 1e-7
	above   = float64(float32(1e-5))
)

// obstacle is a block in the way. It matters which boxes belong together, and in which order the blocks come, because a
// movement that gets shorter than epsilon at one of them stops completely at the next one.
type obstacle struct {
	cell  geom.Cell
	state *blocks.State
	boxes []geom.Box // in the block, not in the world
}

// enoughObstacles for nearly each tick without a slice on the heap.
const enoughObstacles = 32

// solids are the blocks as they are for one body: scaffolding is solid only for some.
type solids struct {
	view       *grid.View
	feetY      float64
	isSneaking bool
}

var scaffoldingBottom = []geom.Box{{MinX: 0, MinY: 0, MinZ: 0, MaxX: 1, MaxY: 0.125, MaxZ: 1}}

// shape [BlockState.getCollisionShape]
func (s solids) shape(state *blocks.State, y int) []geom.Box {
	if state.Name != "scaffolding" {
		return state.Collision
	}
	// [ScaffoldingBlock.getCollisionShape] solid only for who stands on it, and does not want to go down
	if s.feetY > float64(y)+1-above && !s.isSneaking {
		return state.Collision
	}
	if state.Property("bottom") == "true" && state.Property("distance") != "0" && s.feetY > float64(y)-above {
		return scaffoldingBottom
	}
	return nil
}

// each calls the function for the blocks that reach into the box, until it returns false. [BlockCollisions.computeNext]
func (s solids) each(b geom.Box, do func(obstacle) bool) {
	const e = epsilon
	firstX, lastX := geom.Floor(b.MinX-e), geom.Floor(b.MaxX+e)
	firstY, lastY := geom.Floor(b.MinY-e), geom.Floor(b.MaxY+e)
	firstZ, lastZ := geom.Floor(b.MinZ-e), geom.Floor(b.MaxZ+e)
	isEmpty := min(b.MaxX-b.MinX, b.MaxY-b.MinY, b.MaxZ-b.MinZ) < e // but not for full blocks [Shapes.create]
	for z := firstZ; z <= lastZ; z++ {
		for y := firstY - 1; y <= lastY; y++ {
			for x := firstX; x <= lastX; x++ {
				state := s.view.State(x, y, z)
				if len(state.Collision) == 0 || y < firstY && state.Height <= 1 {
					continue
				}
				cell := geom.Cell{X: x, Y: y, Z: z}
				margin, boxes := e, state.Collision
				if state.IsFull {
					margin = 0
				} else if isEmpty {
					continue
				} else {
					boxes = s.shape(state, y)
				}
				if reachesInto(boxes, cell, b, margin) && !do(obstacle{cell, state, boxes}) {
					return
				}
			}
		}
	}
}

func reachesInto(boxes []geom.Box, cell geom.Cell, b geom.Box, margin float64) bool {
	for i := range boxes {
		o := boxes[i].At(cell)
		if b.MinX < o.MaxX-margin && b.MaxX > o.MinX+margin && b.MinY < o.MaxY-margin && b.MaxY > o.MinY+margin &&
			b.MinZ < o.MaxZ-margin && b.MaxZ > o.MinZ+margin {
			return true
		}
	}
	return false
}

func (s solids) appendTo(found []obstacle, box geom.Box) []obstacle {
	s.each(box, func(o obstacle) bool {
		found = append(found, o)
		return true
	})
	return found
}

// isFree [CollisionGetter.noCollision]
func (s solids) isFree(box geom.Box) bool {
	free := true
	s.each(box, func(obstacle) bool {
		free = false
		return false
	})
	return free
}

// supporting is the nearest of the blocks that reach into the box. [CollisionGetter.findSupportingBlock]
func (s solids) supporting(box geom.Box, position geom.Vec) (best geom.Cell, found bool) {
	least := 0.0
	s.each(box, func(o obstacle) bool {
		distance := o.cell.Vec().Offset(0.5, 0.5, 0.5).Sub(position).SizeSquared()
		if !found || distance < least || distance == least && isLater(o.cell, best) {
			best, least, found = o.cell, distance, true
		}
		return true
	})
	return best, found
}

// isLater decides between blocks at the same distance. [Vec3i.compareTo]
func isLater(a, b geom.Cell) bool {
	if a.Y != b.Y {
		return a.Y > b.Y
	}
	if a.Z != b.Z {
		return a.Z > b.Z
	}
	return a.X > b.X
}

// ---- along the axes, with 0 for x, 1 for y and 2 for z

type axes [3]float64

func axesOf(v geom.Vec) axes                 { return axes{v.X, v.Y, v.Z} }
func (a axes) vec() geom.Vec                 { return geom.Vec{X: a[0], Y: a[1], Z: a[2]} }
func lowest(b geom.Box) axes                 { return axes{b.MinX, b.MinY, b.MinZ} }
func highest(b geom.Box) axes                { return axes{b.MaxX, b.MaxY, b.MaxZ} }
func shrunk(b geom.Box, by float64) geom.Box { return b.Expand(-by, -by, -by) }

// axisOrder [Direction.axisStepOrder]
func axisOrder(movement geom.Vec) [3]int {
	if math.Abs(movement.X) < math.Abs(movement.Z) {
		return [3]int{1, 2, 0}
	}
	return [3]int{1, 0, 2}
}

// sweep is how far the box gets along the axes, one after another. [Entity.collideWithShapes]
func sweep(movement geom.Vec, box geom.Box, obstacles []obstacle) geom.Vec {
	if len(obstacles) == 0 {
		return movement
	}
	wanted, done := axesOf(movement), axes{}
	for _, axis := range axisOrder(movement) {
		if wanted[axis] != 0 {
			done[axis] = slide(axis, box.Offset(done[0], done[1], done[2]), obstacles, wanted[axis])
		}
	}
	return done.vec()
}

// slide [Shapes.collide, VoxelShape.collideX]
func slide(axis int, box geom.Box, obstacles []obstacle, d float64) float64 {
	low, high := lowest(box), highest(box)
	i, j := (axis+1)%3, (axis+2)%3
	lowI, highI, lowJ, highJ := low[i]+epsilon, high[i]-epsilon, low[j]+epsilon, high[j]-epsilon
	for _, o := range obstacles {
		if -epsilon < d && d < epsilon {
			return 0
		}
		for n := range o.boxes {
			other := o.boxes[n].At(o.cell)
			oLow, oHigh := lowest(other), highest(other)
			if highI < oLow[i] || lowI >= oHigh[i] || highJ < oLow[j] || lowJ >= oHigh[j] {
				continue
			}
			if d > 0 {
				if gap := oLow[axis] - high[axis]; -epsilon <= gap && gap < d {
					d = gap
				}
			} else if gap := oHigh[axis] - low[axis]; epsilon >= gap && gap > d {
				d = gap
			}
		}
	}
	return d
}

// collide is how far the body gets, with a step up to a slab or stairs. [Entity.collide]
func (s solids) collide(box geom.Box, movement geom.Vec, stepHeight float64, onGround bool) geom.Vec {
	var enough [enoughObstacles]obstacle
	done := sweep(movement, box, s.appendTo(enough[:0], box.ExtendTo(movement.X, movement.Y, movement.Z)))
	hitGround := done.Y != movement.Y && movement.Y < 0
	if stepHeight <= 0 || !hitGround && !onGround || done.X == movement.X && done.Z == movement.Z {
		return done
	}
	base := box
	if hitGround {
		base = box.Offset(0, done.Y, 0)
	}
	region := base.ExtendTo(movement.X, stepHeight, movement.Z)
	if !hitGround {
		region = region.ExtendTo(0, -above, 0)
	}
	obstacles := s.appendTo(enough[:0], region)
	var enoughHeights [64]float64
	for _, height := range stepHeights(enoughHeights[:0], base.MinY, obstacles, stepHeight, f32(done.Y)) {
		step := sweep(geom.Vec{X: movement.X, Y: height, Z: movement.Z}, base, obstacles)
		if along(step) > along(done) {
			return step.Offset(0, -(box.MinY - base.MinY), 0)
		}
	}
	return done
}

// along the ground, how far, squared
func along(v geom.Vec) float64 { return float64(v.X*v.X) + float64(v.Z*v.Z) }

// stepHeights to try, from the lowest. [Entity.collectCandidateStepUpHeights]
func stepHeights(out []float64, feetY float64, obstacles []obstacle, most, done float64) []float64 {
	for _, o := range obstacles {
		eachLevel(o.state, func(level float64) {
			if height := f32(float64(o.cell.Y) + level - feetY); 0 <= height && height <= most && height != done {
				out = append(out, height)
			}
		})
	}
	slices.Sort(out)
	return slices.Compact(out)
}

var levelsOfAnvil = [...]float64{0, 0.25, 0.3125, 0.5, 0.625, 0.75, 1}

// eachLevel are the heights at which the official code cuts the shape, more than the edges of its boxes. A box that fits
// into a grid of halves, quarters or eighths brings all the levels of that grid. [VoxelShape.getCoords, Shapes.create]
func eachLevel(state *blocks.State, do func(float64)) {
	if strings.HasSuffix(state.Name, "anvil") { // made of boxes that are larger than the ones in the data
		for _, level := range levelsOfAnvil {
			do(level)
		}
		return
	}
	for _, b := range state.Collision {
		x, y, z := parts(b.MinX, b.MaxX), parts(b.MinY, b.MaxY), parts(b.MinZ, b.MaxZ)
		if x == 0 || y == 0 || z == 0 {
			do(b.MinY)
			do(b.MaxY)
			continue
		}
		for i := range y + 1 {
			do(float64(i) / float64(y))
		}
	}
}

// parts is how many equal parts of a block are enough for both edges, 0 when 8 are not. [Shapes.findBits]
func parts(low, high float64) int {
	if low < 0 || high > 1 {
		return 0
	}
	for n := 1; n <= 8; n *= 2 {
		if low, high := low*float64(n), high*float64(n); low == math.Trunc(low) && high == math.Trunc(high) {
			return n
		}
	}
	return 0
}

// hasFullSide is whether the whole side in the direction is solid. [BlockState.isFaceSturdy]
func hasFullSide(state *blocks.State, dx, dz int) bool {
	switch {
	case state.Name == "soul_sand" || state.Name == "mud" || state.Name == "honey_block",
		state.Name == "snow" && state.Property("layers") == "8":
		return true
	case strings.HasSuffix(state.Name, "_leaves") || state.Name == "chorus_flower":
		return false
	}
	across, along := 0, 2
	if dx == 0 {
		across, along = 2, 0
	}
	// The boxes that reach to the side, as rectangles on it. All of it is covered when each piece between two of their
	// edges is.
	type rectangle struct{ left, right, bottom, top float64 }
	var touching []rectangle
	cutsAlong, cutsUp := []float64{0, 1}, []float64{0, 1}
	for _, b := range state.Collision {
		low, high := lowest(b), highest(b)
		if dx+dz > 0 && high[across] >= 1 || dx+dz < 0 && low[across] <= 0 {
			r := rectangle{max(0, low[along]), min(1, high[along]), max(0, b.MinY), min(1, b.MaxY)}
			touching = append(touching, r)
			cutsAlong, cutsUp = append(cutsAlong, r.left, r.right), append(cutsUp, r.bottom, r.top)
		}
	}
	slices.Sort(cutsAlong)
	slices.Sort(cutsUp)
	for i := range len(cutsAlong) - 1 {
		for j := range len(cutsUp) - 1 {
			left, right, bottom, top := cutsAlong[i], cutsAlong[i+1], cutsUp[j], cutsUp[j+1]
			if left < right && bottom < top && !slices.ContainsFunc(touching, func(r rectangle) bool {
				return r.left <= left && r.right >= right && r.bottom <= bottom && r.top >= top
			}) {
				return false
			}
		}
	}
	return true
}

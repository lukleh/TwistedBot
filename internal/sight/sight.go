// Package sight finds out what somebody could see from a place: the server sends all blocks around, also ore inside
// the rock and caves behind it, and the bot must know only what a player would.
//
// It looks to all sides, as a player who turns around, and does not care about light.
package sight

import (
	"math"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
)

const (
	nearAcross = 32 // blocks, where it looks at each block by itself
	nearUp     = 20
	inside     = 0.001 // of a block, so that the ray does not end just before it
)

var ( // only the tests change them
	farthest = 128.0 // blocks
	rays     = 16000 // to what is farther than nearAcross, more than half of them close to the horizon
)

// walk goes from cell to cell along the ray, until visit returns false or after so many times the direction.
func walk(origin, direction geom.Vec, most float64, visit func(geom.Cell) bool) {
	cell := origin.Cell()
	at := [3]*int{&cell.X, &cell.Y, &cell.Z}
	start, step := [3]float64{origin.X, origin.Y, origin.Z}, [3]float64{direction.X, direction.Y, direction.Z}
	var advance [3]int
	var perCell, border [3]float64
	for i, d := range step {
		switch {
		case d > 0:
			advance[i], perCell[i], border[i] = 1, 1/d, (float64(*at[i])+1-start[i])/d
		case d < 0:
			advance[i], perCell[i], border[i] = -1, -1/d, (float64(*at[i])-start[i])/d
		default:
			perCell[i], border[i] = math.Inf(1), math.Inf(1)
		}
	}
	for travelled := 0.0; travelled <= most; {
		if !visit(cell) {
			return
		}
		axis := 0
		for i := 1; i < 3; i++ {
			if border[i] < border[axis] {
				axis = i
			}
		}
		travelled = border[axis]
		border[axis] += perCell[axis]
		*at[axis] += advance[axis]
	}
}

// look along the ray and call seen for each block that one sees: those that it goes through, and the one where it ends.
func look(world *grid.View, eyes, direction geom.Vec, most float64, seen func(geom.Cell, *blocks.State)) {
	walk(eyes, direction, most, func(cell geom.Cell) bool {
		state := world.At(cell)
		if state == blocks.Unknown {
			return false
		}
		if state.IsSeeThrough {
			seen(cell, state)
			return true
		}
		if state.IsFull || state.IsLava {
			seen(cell, state)
			return false
		}
		for _, box := range state.Outline {
			if box.At(cell).Hits(eyes, direction) {
				seen(cell, state)
				return false
			}
		}
		return true // beside its shape
	})
}

// reaches is whether one sees the block at the end of the ray.
func reaches(world *grid.View, eyes, point geom.Vec, cell geom.Cell) (yes bool) {
	look(world, eyes, point.Sub(eyes), 1+inside, func(at geom.Cell, _ *blocks.State) { yes = yes || at == cell })
	return yes
}

// CanSee is whether one sees some part of the block: the middle of what it consists of or of its sides, or a corner.
func CanSee(world *grid.View, eyes geom.Vec, cell geom.Cell) bool {
	state := world.At(cell)
	if state == blocks.Unknown {
		return false
	}
	return eyes.Cell() == cell || isOpen(world, eyes, cell, state) && canSee(world, eyes, cell, func(yield func(geom.Vec) bool) {
		for _, part := range [...]geom.Vec{{X: .5, Y: .5, Z: .5}, {X: .1, Y: .1, Z: .1}, {X: .9, Y: .1, Z: .1}, {X: .1, Y: .1, Z: .9},
			{X: .9, Y: .1, Z: .9}, {X: .1, Y: .9, Z: .1}, {X: .9, Y: .9, Z: .1}, {X: .1, Y: .9, Z: .9}, {X: .9, Y: .9, Z: .9}} {
			if !yield(part) {
				return
			}
		}
	})
}

var cube = []geom.Box{{MaxX: 1, MaxY: 1, MaxZ: 1}}

// canSee tries rays to parts, from 0 to 1, of the block or of the sides that look towards the eyes.
func canSee(world *grid.View, eyes geom.Vec, cell geom.Cell, parts func(func(geom.Vec) bool)) bool {
	return sidesInSight(eyes, cell, world.At(cell), func(point geom.Vec, cell geom.Cell) bool {
		return reaches(world, eyes, point, cell)
	}, parts)
}

func sidesInSight(eyes geom.Vec, cell geom.Cell, state *blocks.State, reaches func(geom.Vec, geom.Cell) bool,
	parts func(func(geom.Vec) bool)) bool {
	boxes := state.Outline
	if state.IsSeeThrough || state.IsLava {
		boxes = cube
	}
	for _, shape := range boxes {
		box := shape.At(cell)
		for part := range parts {
			point := geom.Vec{X: box.MinX + float64((box.MaxX-box.MinX)*part.X), Y: box.MinY + float64((box.MaxY-box.MinY)*part.Y),
				Z: box.MinZ + float64((box.MaxZ-box.MinZ)*part.Z)}
			if state.IsSeeThrough {
				if reaches(point, cell) {
					return true
				}
				continue
			}
			for axis := range 3 {
				if on, ok := onSide(box, eyes, point, axis); ok && reaches(on, cell) {
					return true
				}
			}
		}
	}
	return false
}

// onSide moves the point to the side of the box that looks towards the eyes. Not ok when neither of the two does.
func onSide(box geom.Box, eyes, point geom.Vec, axis int) (geom.Vec, bool) {
	eye := [3]float64{eyes.X, eyes.Y, eyes.Z}[axis]
	low, high := [3]float64{box.MinX, box.MinY, box.MinZ}[axis], [3]float64{box.MaxX, box.MaxY, box.MaxZ}[axis]
	at := low
	if eye > high {
		at = high
	} else if eye >= low {
		return point, false
	}
	*[3]*float64{&point.X, &point.Y, &point.Z}[axis] = at
	return point, true
}

// IsInSight is whether nothing hides the point.
func IsInSight(world *grid.View, eyes, point geom.Vec) bool {
	return reaches(world, eyes, point, point.Cell()) || !isBlocked(world, eyes, point)
}

func isBlocked(world *grid.View, eyes, point geom.Vec) (blocked bool) {
	look(world, eyes, point.Sub(eyes), 1, func(_ geom.Cell, state *blocks.State) { blocked = blocked || !state.IsSeeThrough })
	return blocked || world.At(point.Cell()) == blocks.Unknown
}

// isOpen is whether something that one sees through is at a side of the block that looks towards the eyes. It saves the
// rays to all that is inside the rock.
func isOpen(world *grid.View, eyes geom.Vec, c geom.Cell, state *blocks.State) bool {
	if state.IsSeeThrough || !state.IsFull {
		return true
	}
	at, here := eyes.Cell(), c
	for _, way := range [...]geom.Cell{{X: sign(at.X - c.X)}, {Y: sign(at.Y - c.Y)}, {Z: sign(at.Z - c.Z)}} {
		if way == (geom.Cell{}) {
			continue
		}
		if next := world.State(here.X+way.X, here.Y+way.Y, here.Z+way.Z); next.IsSeeThrough || !next.IsFull {
			return true
		}
	}
	return false
}

func sign(n int) int { return max(-1, min(1, n)) }

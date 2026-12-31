package path

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
)

const (
	vehicleRadius = 0.7 // of a horse
	maxDepth      = 64  // of the ground under those who fly
	nearSomebody  = 3   // blocks, where the bot stops when it goes to somebody
	maxStraight   = 10  // blocks, how far ahead it goes in a straight line over open ground
	straightStep  = 0.25

	// Around is how far from the middle of the bot all has to be open ground before it leaves the middle of the cells,
	// and Touched is what the bot itself takes. Both are for IsOpenWay.
	Around  = 0.5
	Touched = 0.3
)

// CellOfVehicle is the cell with the feet of a vehicle, which may stand over an edge. False in the air.
func CellOfVehicle(view *grid.View, at geom.Vec) (geom.Cell, bool) {
	space := NewSpace(view)
	if c, ok := view.StandingOn(geom.BodyBox(at, 1, vehicleRadius)); ok && space.At(c).IsReachable() {
		return c, true
	}
	c := at.Cell() // on rails or water
	if space.At(c).IsReachable() {
		return c, true
	}
	c = c.Offset(0, -1, 0) // at the top of a slope the minecart is higher than the block with the rail
	place := space.At(c)
	return c, place.IsReachable() && strings.HasSuffix(place.Block.Name, "rail")
}

// CellBelow is where one gets by falling. False when there is nothing for a long way.
func CellBelow(view *grid.View, at geom.Vec) (geom.Cell, bool) {
	return firstBelow(view, at.Cell(), maxDepth)
}

// CellAtSign is where to go to be at the sign: one on a wall hangs above the place where one can stand.
func CellAtSign(view *grid.View, sign geom.Cell) geom.Cell {
	if c, ok := firstBelow(view, sign, 3); ok {
		return c
	}
	return sign
}

func firstBelow(view *grid.View, c geom.Cell, depth int) (geom.Cell, bool) {
	space := NewSpace(view)
	for below := range depth {
		if to := c.Offset(0, -below, 0); space.At(to).IsReachable() {
			return to, true
		}
	}
	return c, false
}

// PlacesToGetFree are where the bot could go from a cell in which it does not fit, the nearest first. All ways go through
// the middle of the cells, but it can get to one with something in its middle or over it, such as a vine with cocoa
// above. There are none when the cell is all right. Whether the bot gets there in a straight line is for the physics.
func PlacesToGetFree(view *grid.View, cell geom.Cell, body geom.Vec) (out []*Place) {
	if NewSpaceFrom(view, cell).At(cell).IsReachable() {
		return nil
	}
	space := NewSpace(view)
	for _, side := range sides {
		for _, y := range [2]int{0, -1} {
			if place := space.At(cell.Offset(side[0], y, side[1])); place.IsReachable() {
				out = append(out, place)
			}
		}
	}
	distance := func(p *Place) float64 { return math.Hypot(p.Middle().X-body.X, p.Middle().Z-body.Z) }
	slices.SortStableFunc(out, func(a, b *Place) int { return cmp.Compare(distance(a), distance(b)) })
	return out
}

// Shorten leaves out up to two steps at the end of a way to somebody, as long as the bot still comes close to them.
// Nothing is left when it is there already.
func Shorten(way []geom.Cell, near geom.Vec) []geom.Cell {
	for range 2 {
		if len(way) == 0 || len(way) > 1 && way[len(way)-2].Vec().Offset(0.5, 0, 0.5).Distance(near) > nearSomebody {
			break
		}
		way = way[:len(way)-1]
	}
	return way
}

// IsOpenWay is whether all cells that the bot comes near on the straight line to this one are level ground without
// anything. Near is Around or Touched.
func (s *Space) IsOpenWay(from geom.Vec, to geom.Cell, near float64) bool {
	way := geom.Vec2{X: float64(to.X) + 0.5 - from.X, Z: float64(to.Z) + 0.5 - from.Z}
	length := way.Size()
	if !(length <= maxStraight) { // nor when the server has sent something that is no number
		return false
	}
	count := int(math.Ceil(length/straightStep)) + 1
	for n := range count + 1 {
		part := float64(n) / float64(count)
		x, z := from.X+float64(way.X*part), from.Z+float64(way.Z*part)
		for _, dx := range [3]float64{-near, 0, near} {
			for _, dz := range [3]float64{-near, 0, near} {
				place := s.At(geom.Cell{X: geom.Floor(x + dx), Y: to.Y, Z: geom.Floor(z + dz)})
				if !place.CanStand || place.CanHold || place.IsSlippery || !geom.Eq(place.FloorY, from.Y) ||
					strings.HasSuffix(place.Block.Name, "_door") {
					return false
				}
			}
		}
	}
	return true
}

// CouldHide is whether there can be a way to one of the cells that the bot has not seen: one of the places that lead
// there, or the cell itself, is beside something unseen. When not, there is none, and nothing to look for. The cell is
// that one, if the search knows of one.
func CouldHide(ctx context.Context, view *grid.View, goals []geom.Cell) (beside geom.Cell, could bool) {
	space := NewSpace(view)
	var waiting []*Place
	known := map[int32]bool{}
	for _, goal := range goals {
		p := space.reachable(goal)
		if p == nil && isSeen(view, goal) { // nobody can be there, wherever they come from
			continue
		}
		if isBesideUnseen(view, goal) {
			return goal, true
		}
		if p != nil && !known[p.id] {
			known[p.id] = true
			waiting = append(waiting, p)
		}
	}
	var before []*Place
	for ; len(waiting) > 0; waiting = waiting[1:] {
		if len(known) > UsualCells || ctx.Err() != nil {
			return beside, true // nobody knows
		}
		before = space.appendBefore(before[:0], waiting[0])
		for _, p := range before {
			if known[p.id] {
				continue
			}
			if isBesideUnseen(view, p.Cell) {
				return p.Cell, true
			}
			known[p.id] = true
			waiting = append(waiting, p)
		}
	}
	return beside, false
}

// isSeen is whether the bot has seen all that decides whether it can be there: the floor, and what its body touches.
func isSeen(view *grid.View, c geom.Cell) bool {
	for up := -1; up <= 2; up++ {
		if !view.At(c.Offset(0, up, 0)).IsKnown() {
			return false
		}
	}
	return true
}

// isBesideUnseen is whether somebody could come there from a place that the bot has not seen.
func isBesideUnseen(view *grid.View, c geom.Cell) bool {
	return view.At(c) == blocks.Unseen || view.At(c.Offset(0, 1, 0)) == blocks.Unseen || view.At(c.Offset(0, -1, 0)) == blocks.Unseen ||
		LeadsToUnseen(view, c, -1, mostFall)
}

const mostFall = 3 // blocks

// LeadsToUnseen is whether beside the cell, so many blocks lower to so many higher, there can be a place to stand that
// the bot has not seen. That it has not seen what is in a wall or below one does not count.
func LeadsToUnseen(view *grid.View, c geom.Cell, lowest, highest int) bool {
	if here := view.At(c); here.IsClimbable || here.IsWater {
		if view.At(c.Offset(0, -1, 0)) == blocks.Unseen || view.At(c.Offset(0, 2, 0)) == blocks.Unseen {
			return true
		}
	}
	mayBeOpen := func(state *blocks.State) bool { return state == blocks.Unseen || len(state.Passage) == 0 }
	for _, side := range sides {
		at := func(up int) *blocks.State { return view.At(c.Offset(side[0], up, side[1])) }
		for up := lowest; up <= highest; up++ {
			feet, head, floor := at(up), at(up+1), at(up-1)
			if !mayBeOpen(feet) || !mayBeOpen(head) || floor.IsAir ||
				feet != blocks.Unseen && head != blocks.Unseen && floor != blocks.Unseen {
				continue
			}
			isConnected := true // through the air of the higher one of both columns
			for between := min(up, 0) + 2; between <= max(up, 0)+1; between++ {
				if up < 0 {
					isConnected = isConnected && mayBeOpen(at(between))
				} else {
					isConnected = isConnected && mayBeOpen(view.At(c.Offset(0, between, 0)))
				}
			}
			if isConnected {
				return true
			}
		}
	}
	return false
}

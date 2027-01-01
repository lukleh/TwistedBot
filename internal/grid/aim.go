package grid

import "github.com/lukleh/TwistedBot/internal/geom"

// Aims are points of a block to aim at: the middle, and near the middle of each side.
var Aims = [...]geom.Vec{{X: 0.5, Y: 0.5, Z: 0.5}, {X: 0.5, Y: 0.05, Z: 0.5}, {X: 0.5, Y: 0.95, Z: 0.5},
	{X: 0.5, Y: 0.5, Z: 0.05}, {X: 0.5, Y: 0.5, Z: 0.95}, {X: 0.05, Y: 0.5, Z: 0.5}, {X: 0.95, Y: 0.5, Z: 0.5}}

// Aim is where to look to hit the block, or what somebody may break before it: the block that is hit and the point.
// Everything that has an outline is in the way of a hand, also what stops nobody who walks, such as grass or a vine.
// False when the block is too far, or something else is before it. The search for a way asks the same as the hand.
func (v *View) Aim(eyes geom.Vec, cell geom.Cell, reach float64, mayBreak func(Block) bool) (hit Block, point geom.Vec, ok bool) {
	if Distance(eyes, cell) > reach {
		return hit, point, false
	}
	for _, aim := range Aims {
		at := cell.Vec().Add(aim)
		way := at.Sub(eyes)
		block, isHit := v.Ray(eyes, way, min(1, reach/way.Size()), false)
		if !isHit {
			continue
		}
		if block.Cell == cell {
			return block, at, true
		}
		if !ok && mayBreak != nil && mayBreak(block) {
			hit, point, ok = block, at, true
		}
	}
	return hit, point, ok
}

// Distance from the point to the nearest one of the block.
func Distance(point geom.Vec, cell geom.Cell) float64 {
	low := cell.Vec()
	outside := func(p, low float64) float64 { return max(low-p, 0, p-low-1) }
	return geom.Vec{X: outside(point.X, low.X), Y: outside(point.Y, low.Y), Z: outside(point.Z, low.Z)}.Size()
}

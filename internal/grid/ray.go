package grid

import (
	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/geom"
)

// Hit is what somebody looks at.
type Hit struct {
	Block
	Side  geom.Cell // the step to the cell before it: {Y: 1} when it is the top that is hit
	Point geom.Vec
}

// Hit is like Ray, and says also which side of the block it hits and where. An empty bucket and a bottle stop at water and
// lava too, but only at a source and not at what flows; all else looks through them. [Item.getPlayerPOVHitResult]
func (v *View) Hit(origin, direction geom.Vec, most float64, stopsAtSources bool) (hit Hit, ok bool) {
	end, nearest := origin.Add(direction.Mul(most)), most
	way := geom.Box{MinX: min(origin.X, end.X), MinY: min(origin.Y, end.Y), MinZ: min(origin.Z, end.Z),
		MaxX: max(origin.X, end.X), MaxY: max(origin.Y, end.Y), MaxZ: max(origin.Z, end.Z)}
	for _, block := range v.BlocksIn(way) {
		try := func(box geom.Box) {
			if at, side, hits := box.At(block.Cell).Entry(origin, direction); hits && (at < nearest || at == nearest && !ok) {
				hit, nearest, ok = Hit{block, side, origin.Add(direction.Mul(at))}, at, true
			}
		}
		for _, box := range block.State.Outline {
			try(box)
		}
		if block.State == blocks.Unknown { // nobody knows what is in the way there
			try(geom.Box{MaxX: 1, MaxY: 1, MaxZ: 1})
		}
		if stopsAtSources && block.State.IsSource() {
			height := block.State.FluidHeight
			if v.At(block.Cell.Offset(0, 1, 0)).Fluid == block.State.Fluid {
				height = 1
			}
			try(geom.Box{MaxX: 1, MaxY: height, MaxZ: 1})
		}
	}
	return hit, ok && hit.State != blocks.Unknown
}

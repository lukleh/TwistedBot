package geom

import (
	"fmt"
	"math"
)

// Box has its sides along the axes.
type Box struct{ MinX, MinY, MinZ, MaxX, MaxY, MaxZ float64 }

// Of the player. Floats in the official code, so these are the doubles that it computes with.
const (
	PlayerHeight = 1.7999999523162842
	PlayerRadius = 0.30000001192092896
)

// PlayerBox is that of somebody standing with the middle of their feet there.
func PlayerBox(feet Vec) Box { return BodyBox(feet, PlayerHeight, PlayerRadius) }

func BodyBox(feet Vec, height, radius float64) Box {
	return Box{feet.X - radius, feet.Y, feet.Z - radius, feet.X + radius, feet.Y + height, feet.Z + radius}
}

// CellBox is the whole cell.
func CellBox(c Cell) Box { return Box{0, 0, 0, 1, 1, 1}.At(c) }

func (b Box) Offset(x, y, z float64) Box {
	return Box{b.MinX + x, b.MinY + y, b.MinZ + z, b.MaxX + x, b.MaxY + y, b.MaxZ + z}
}

// At moves the shape of a block to its cell.
func (b Box) At(c Cell) Box { return b.Offset(float64(c.X), float64(c.Y), float64(c.Z)) }

// ExtendTo makes the box longer in the direction, only there.
func (b Box) ExtendTo(x, y, z float64) Box {
	return Box{b.MinX + min(x, 0), b.MinY + min(y, 0), b.MinZ + min(z, 0),
		b.MaxX + max(x, 0), b.MaxY + max(y, 0), b.MaxZ + max(z, 0)}
}

func (b Box) Expand(x, y, z float64) Box {
	return Box{b.MinX - x, b.MinY - y, b.MinZ - z, b.MaxX + x, b.MaxY + y, b.MaxZ + z}
}

// Collides is whether the insides overlap. To touch is not enough.
func (b Box) Collides(o Box) bool {
	return Gt(b.MaxX, o.MinX) && Lt(b.MinX, o.MaxX) && Gt(b.MaxY, o.MinY) && Lt(b.MinY, o.MaxY) &&
		Gt(b.MaxZ, o.MinZ) && Lt(b.MinZ, o.MaxZ)
}

func (b Box) MiddleX() float64 { return (b.MinX + b.MaxX) / 2 }
func (b Box) MiddleZ() float64 { return (b.MinZ + b.MaxZ) / 2 }

func (b Box) String() string {
	return fmt.Sprintf("[%v %v %v : %v %v %v]", b.MinX, b.MinY, b.MinZ, b.MaxX, b.MaxY, b.MaxZ)
}

// Span are the cells from low to high, without high. At least one, also for something flat.
func Span(low, high float64) (first, end int) {
	first = Floor(low + Tolerance)
	return first, max(first+1, -Floor(Tolerance-high))
}

// Hits is whether the ray meets the box.
func (b Box) Hits(origin, direction Vec) bool {
	enter, leave := 0.0, math.Inf(1)
	for _, axis := range [3][4]float64{
		{b.MinX - origin.X, b.MaxX - origin.X, direction.X},
		{b.MinY - origin.Y, b.MaxY - origin.Y, direction.Y},
		{b.MinZ - origin.Z, b.MaxZ - origin.Z, direction.Z},
	} {
		low, high, step := axis[0], axis[1], axis[2]
		if step == 0 {
			if low > 0 || high < 0 {
				return false
			}
			continue
		}
		near, far := low/step, high/step
		if near > far {
			near, far = far, near
		}
		enter, leave = max(enter, near), min(leave, far)
	}
	return enter <= leave
}

// Entry is where the ray gets into the box: so many times the direction from the origin, and the side through which, as the
// step to the cell before it. Not ok when it does not hit the box. Who is inside is there at 0.
func (b Box) Entry(origin, direction Vec) (at float64, side Cell, ok bool) {
	enter, leave := math.Inf(-1), math.Inf(1)
	for axis, a := range [3][4]float64{
		{b.MinX - origin.X, b.MaxX - origin.X, direction.X},
		{b.MinY - origin.Y, b.MaxY - origin.Y, direction.Y},
		{b.MinZ - origin.Z, b.MaxZ - origin.Z, direction.Z},
	} {
		low, high, step := a[0], a[1], a[2]
		if step == 0 {
			if low > 0 || high < 0 {
				return 0, Cell{}, false
			}
			continue
		}
		near, far, back := low/step, high/step, -1
		if near > far {
			near, far, back = far, near, 1
		}
		if leave = min(leave, far); near > enter {
			enter, side = near, [3]Cell{{X: back}, {Y: back}, {Z: back}}[axis]
		}
	}
	return max(0, enter), side, max(0, enter) <= leave
}

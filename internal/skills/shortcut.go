package skills

import (
	"math"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/path"
)

// The search goes around what costs something, such as a monster. The bot walks in straight lines where it can, and a
// line must not lead back over what the search has avoided.

const costIgnored = 0.1 // blocks of way; the same way in other pieces is not measured at the same places

// priceOfStep is the Price of a path.Query.
type priceOfStep = func(from, to *path.Place) float64

// isDearer is whether the straight line to a point costs more than that over the corner.
func isDearer(space *path.Space, price priceOfStep, from, corner, to geom.Vec) bool {
	if price == nil {
		return false
	}
	straight := costOfLine(space, price, from, to)
	if straight <= costIgnored {
		return false
	}
	return straight > costOfLine(space, price, from, corner)+costOfLine(space, price, corner, to)+costIgnored
}

// costOfLine on the same level, as a search counts it: once for each block. What the sides of the bot touch counts too.
func costOfLine(space *path.Space, price priceOfStep, from, to geom.Vec) (sum float64) {
	const parts = 2 // of each block, so that the bot does not get past a corner unseen
	way := to.Sub(from)
	length := max(math.Abs(way.X), math.Abs(way.Z))
	blocks := math.Ceil(length)
	before := space.At(from.Cell())
	for n := range int(blocks) {
		most := 0.0
		for part := 1; part <= parts; part++ {
			done := (float64(n) + float64(part)/parts) / blocks
			at := geom.Vec{X: from.X + way.X*done, Y: to.Y, Z: from.Z + way.Z*done}
			for _, side := range [...]geom.Vec{{}, {X: path.Touched, Z: path.Touched}, {X: path.Touched, Z: -path.Touched},
				{X: -path.Touched, Z: path.Touched}, {X: -path.Touched, Z: -path.Touched}} {
				most = max(most, price(before, space.At(at.Add(side).Cell())))
			}
			before = space.At(at.Cell())
		}
		sum += most * length / blocks
	}
	return sum
}

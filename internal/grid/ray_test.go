package grid_test

import (
	"math/rand/v2"
	"testing"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// What was recorded on the official server: a bucket takes a source through flowing water, from a slab that has water only
// when it looks at the slab, and a full one pours at the block behind the water.
func TestHitOfABucket(t *testing.T) {
	eyes := geom.Vec{X: 0.5, Y: 2.62, Z: 0.5}
	up, west := geom.Cell{Y: 1}, geom.Cell{X: -1}
	for what, c := range map[string]struct {
		block   string
		to      geom.Vec
		sources bool
		cell    geom.Cell
		side    geom.Cell
	}{
		"source, empty bucket":                {"water", geom.Vec{X: 2.5, Y: 0.8, Z: 0.5}, true, geom.Cell{X: 2}, up},
		"source, full bucket":                 {"water", geom.Vec{X: 2.5, Y: 0.8, Z: 0.5}, false, geom.Cell{X: 3}, west},
		"flowing water, empty bucket":         {"water[level=1]", geom.Vec{X: 2.5, Y: 0.8, Z: 0.5}, true, geom.Cell{X: 3}, west},
		"falling water, empty bucket":         {"water[level=8]", geom.Vec{X: 2.5, Y: 0.8, Z: 0.5}, true, geom.Cell{X: 3}, west},
		"lava, empty bucket":                  {"lava", geom.Vec{X: 2.5, Y: 0.8, Z: 0.5}, true, geom.Cell{X: 2}, up},
		"over the source, into the wall":      {"water", geom.Vec{X: 3, Y: 0.95, Z: 0.5}, true, geom.Cell{X: 3}, west},
		"slab with water, the slab":           {"oak_slab[type=bottom,waterlogged=true]", geom.Vec{X: 2.5, Y: 0.5, Z: 0.5}, false, geom.Cell{X: 2}, up},
		"slab with water, the water above it": {"oak_slab[type=bottom,waterlogged=true]", geom.Vec{X: 2.5, Y: 0.8, Z: 0.5}, true, geom.Cell{X: 2}, up},
		"the floor":                           {"stone", geom.Vec{X: 2.5, Y: 1, Z: 0.5}, true, geom.Cell{X: 2}, up},
	} {
		world := testworld.Flat()
		testworld.Put(world, geom.Cell{X: 2}, c.block)
		hit, ok := world.Hit(eyes, c.to.Sub(eyes).Normalized(), 4.5, c.sources)
		if !ok || hit.Cell != c.cell || hit.Side != c.side {
			t.Errorf("%s: %v at the side %v, %v", what, hit, hit.Side, ok)
		}
		if _, ok := world.Hit(eyes, c.to.Sub(eyes).Normalized(), 2, c.sources); ok {
			t.Errorf("%s: it is out of reach", what)
		}
	}
}

// Water under water is a full block.
func TestHitOfDeepWater(t *testing.T) {
	eyes, deep := geom.Vec{X: 0.5, Y: 1.95, Z: 0.5}, geom.Cell{X: 2, Y: 1}
	for top, want := range map[string]geom.Cell{"water": deep, "air": {X: 3, Y: 1}} {
		world := testworld.Flat()
		testworld.Put(world, geom.Cell{X: 3, Y: 1}, "stone")
		testworld.Put(world, deep, "water")
		testworld.Put(world, deep.Offset(0, 1, 0), top)
		if hit, ok := world.Hit(eyes, geom.Vec{X: 1}, 4.5, true); !ok || hit.Cell != want {
			t.Errorf("%s above: %v %v", top, hit, ok)
		}
	}
}

// Without liquids it hits the same block as Ray, or a nearer part of it, and the point is at its side.
func TestHitAgreesWithRay(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 7))
	world := landscape(random)
	hits := 0
	for range 20000 {
		eyes := geom.Vec{X: random.Float64()*16 - 8, Y: random.Float64() * 8, Z: random.Float64()*16 - 8}
		way := geom.Vec{X: random.NormFloat64(), Y: random.NormFloat64(), Z: random.NormFloat64()}.Normalized()
		block, want := world.Ray(eyes, way, 5, false)
		hit, ok := world.Hit(eyes, way, 5, false)
		if ok && (!want || hit.Cell != block.Cell) {
			t.Fatalf("from %v along %v: %v, and the ray hits %v %v", eyes, way, hit, block, want)
		}
		if want && !ok && block.Cell.Vec().Offset(.5, .5, .5).Distance(eyes) < 4 {
			t.Fatalf("from %v along %v it does not hit %v", eyes, way, block)
		}
		if ok {
			hits++
			if side := hit.Side.Vec(); way.X*side.X+way.Y*side.Y+way.Z*side.Z >= 0 {
				t.Fatalf("from %v along %v: the side %v of %v is not the one in view", eyes, way, hit.Side, hit)
			}
		}
	}
	if hits < 5000 {
		t.Error("only", hits)
	}
}

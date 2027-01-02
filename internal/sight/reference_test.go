package sight

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
)

// slowLook is Look with one question for each block, as it was before it went by sections.
func slowLook(world, known *grid.View, eyes geom.Vec, seed uint64) (news []geom.Cell) {
	random := rand.New(rand.NewPCG(seed, 1))
	found := map[geom.Cell]bool{}
	seen := func(cell geom.Cell, state *blocks.State) {
		if known.At(cell) != state && !found[cell] {
			found[cell] = true
			news = append(news, cell)
		}
	}
	for range rays {
		up := random.Float64()*2 - 1
		if random.IntN(3) > 0 {
			up *= 0.35
		}
		turn, across := random.Float64()*2*math.Pi, math.Sqrt(1-up*up)
		look(world, eyes, geom.Vec{X: across * math.Cos(turn), Y: up, Z: across * math.Sin(turn)}, farthest, seen)
	}
	here := eyes.Cell()
	for x := here.X - nearAcross; x <= here.X+nearAcross; x++ {
		for z := here.Z - nearAcross; z <= here.Z+nearAcross; z++ {
			for y := here.Y - nearUp; y <= here.Y+nearUp; y++ {
				cell := geom.Cell{X: x, Y: y, Z: z}
				state := world.At(cell)
				if state == blocks.Unknown || known.At(cell) == state || found[cell] || !isOpen(world, eyes, cell, state) {
					continue
				}
				part := geom.Vec{X: random.Float64(), Y: random.Float64(), Z: random.Float64()}
				if canSee(world, eyes, cell, func(yield func(geom.Vec) bool) {
					_ = yield(geom.Vec{X: .5, Y: .5, Z: .5}) && yield(part)
				}) {
					seen(cell, state)
				}
			}
		}
	}
	return news
}

// country has hills, caves, water, lava, glass, leaves and blocks of all shapes, holes where nothing is loaded, and it
// ends near the top and the bottom of the world.
func country(random *rand.Rand) *grid.Grid {
	g := grid.New()
	minY, sections := -16*(1+random.IntN(4)), 3+random.IntN(8)
	id := func(name string) int {
		for i := range gamedata.Blocks {
			if gamedata.Blocks[i].Name == name {
				return gamedata.Blocks[i].FirstState
			}
		}
		panic(name)
	}
	stone, water, lava, glass, leaves := id("stone"), id("water"), id("lava"), id("glass"), id("oak_leaves")
	for x := -5; x <= 5; x++ {
		for z := -5; z <= 5; z++ {
			if random.IntN(12) == 0 && (x != 0 || z != 0) {
				continue
			}
			chunk := &grid.Chunk{Column: grid.Column{X: x, Z: z}, MinY: minY}
			for range sections {
				chunk.Sections = append(chunk.Sections, grid.SingleSection(0))
			}
			g.Load(chunk)
		}
	}
	phase, top := random.Float64()*6, 16*sections+minY
	for x := -80; x < 96; x++ {
		for z := -80; z < 96; z++ {
			ground := min(top, int(12*math.Sin(float64(x)/17+phase)+9*math.Cos(float64(z)/11)))
			for y := minY; y < ground; y++ {
				if math.Sin(float64(x)/5)+math.Sin(float64(y)/4+phase)+math.Sin(float64(z)/6) < 1.3 { // the rest are caves
					g.Change(geom.Cell{X: x, Y: y, Z: z}, stone)
				}
			}
			if y := ground; random.IntN(6) == 0 {
				g.Change(geom.Cell{X: x, Y: y, Z: z}, []int{water, lava, glass, leaves, random.IntN(gamedata.StateCount)}[random.IntN(5)])
			}
		}
	}
	return g
}

// The news have to be the same ones in the same order, from everywhere, also in the looks after the first and when
// blocks have changed meanwhile.
func TestLookIsAsBlockByBlock(t *testing.T) {
	defer func(blocks float64, count int) { farthest, rays = blocks, count }(farthest, rays)
	usual := rays
	far := 0
	for seed := range uint64(10) {
		if seed >= 6 { // so near that rays end at the edge of the scene and not where nothing is loaded
			farthest, rays = []float64{.5, 7.3, 33.5, 47.999}[seed-6], usual/4
		}
		random := rand.New(rand.NewPCG(seed, 3))
		world := country(random)
		for place := range 2 {
			known := grid.New()
			for _, column := range world.Columns() {
				if place == 1 && random.IntN(20) == 0 {
					continue // it is not even known that it is there
				}
				known.Load(grid.Hide(world.Chunk(column), nil))
			}
			eyes := geom.Vec{X: random.Float64()*40 - 20, Y: random.Float64()*40 - 15, Z: random.Float64()*40 - 20}
			if place == 1 {
				eyes = eyes.Cell().Vec() // on the edges
			}
			for turn := range uint64(3) {
				want := slowLook(&world.View, &known.View, eyes, turn)
				got := Look(&world.View, &known.View, eyes, turn)
				if !slices.Equal(got, want) {
					t.Fatalf("world %d, place %d at %v, look %d: %d news instead of %d", seed, place, eyes, turn, len(got), len(want))
				}
				far += len(want)
				for _, cell := range got {
					known.Change(cell, max(world.At(cell).ID, 0))
				}
				for range 20 {
					world.Change(eyes.Cell().Offset(random.IntN(9)-4, random.IntN(9)-4, random.IntN(9)-4), random.IntN(gamedata.StateCount))
				}
				eyes = eyes.Offset(random.Float64()*3-1.5, random.Float64()-.5, random.Float64()*3-1.5)
			}
		}
	}
	if far < 10000 {
		t.Errorf("only %d blocks were seen, that is no test", far)
	}
}

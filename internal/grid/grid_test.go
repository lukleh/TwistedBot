package grid_test

import (
	"math/rand/v2"
	"sync"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/testworld"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// packed writes numbers as the server does, with ones in the bits that belong to none.
func packed(w *wire.Writer, bits int, values []int) *wire.Writer {
	for start := 0; start < len(values); start += 64 / bits {
		long := ^uint64(0)
		for i, v := range values[start:min(start+64/bits, len(values))] {
			long = long&^((1<<bits-1)<<(i*bits)) | uint64(v)<<(i*bits)
		}
		w.I64(int64(long))
	}
	return w
}

func TestSection(t *testing.T) {
	for bits, size := range map[int]int{4: 3, 5: 20, 8: 200, 16: 0} {
		w := wire.Write().Bytes(byte(bits))
		limit := gamedata.StateCount
		if size > 0 {
			limit = size
			w.VarInt(size)
			for i := range size {
				w.VarInt(100 + i)
			}
		}
		head := w.Done()
		values := make([]int, 4096)
		for i := range values {
			values[i] = i * 7 % limit
		}
		r := wire.NewReader(packed(wire.Write().Bytes(head...), bits, values).Done())
		section := grid.ReadSection(r)
		if err := r.End(); err != nil {
			t.Fatal(bits, err)
		}
		for i, v := range values {
			if size > 0 {
				v += 100
			}
			if section.Get(i) != v {
				t.Fatalf("%d bits, block %d: %d instead of %d", bits, i, section.Get(i), v)
			}
		}
		// A wrong one would end the bot when it gets there, or the bot would fall through it
		for _, place := range []int{0, 1000, 4095} {
			values[place] = limit
			r := wire.NewReader(packed(wire.Write().Bytes(head...), bits, values).Done())
			if grid.ReadSection(r); r.Err() == nil {
				t.Errorf("%d bits, a wrong block at %d", bits, place)
			}
			values[place] = 0
		}
	}
	for _, w := range []*wire.Writer{wire.Write().Bytes(0).VarInt(gamedata.StateCount), wire.Write().Bytes(0).VarInt(-1)} {
		r := wire.NewReader(w.Done())
		if grid.ReadSection(r); r.Err() == nil {
			t.Error("no such state")
		}
	}
}

var kinds = []string{"stone", "oak_fence", "oak_slab[type=bottom]", "oak_slab[type=top]", "white_carpet", "short_grass",
	"lantern", "oak_stairs", "lava", "ladder", "oak_door"}

func landscape(rand *rand.Rand) *grid.Grid {
	g := testworld.New(1, "stone")
	for range 500 {
		testworld.Put(g, geom.Cell{X: rand.IntN(18) - 9, Y: 1 + rand.IntN(5), Z: rand.IntN(18) - 9}, kinds[rand.IntN(len(kinds))])
	}
	return g
}

// The quick check against the plain one, also beyond the chunks and on the borders of blocks.
func TestFreeIsWhatNoBoxCollidesWith(t *testing.T) {
	rand := rand.New(rand.NewPCG(1, 1))
	g, free := landscape(rand), 0
	place := func(low, high float64) float64 {
		if rand.IntN(2) == 0 {
			return low + rand.Float64()*(high-low)
		}
		return low + float64(rand.IntN(int(high-low))) + []float64{0, 0.2, 0.5, 1e-7}[rand.IntN(4)]
	}
	for range 50000 {
		x, y, z := place(-18, 17), place(-1, 7), place(-18, 17)
		box := geom.Box{MinX: x, MinY: y, MinZ: z, MaxX: x + []float64{0.4, 0.6, 1, 1.6}[rand.IntN(4)],
			MaxY: y + []float64{0.5, 1, 1.8, 3}[rand.IntN(4)], MaxZ: z + 0.6}
		want := true
		for _, other := range g.CollisionsIn(box) {
			want = want && !other.Collides(box)
		}
		if g.IsFree(box) != want {
			t.Fatal(box, want)
		}
		if want {
			free++
			if !g.IsPassable(box) {
				t.Fatal(box, "is free, so it is passable")
			}
		}
	}
	if free < 5000 || free > 45000 {
		t.Error("too easy", free)
	}
}

func TestStandingOn(t *testing.T) {
	g := testworld.Flat()
	testworld.Put(g, geom.Cell{X: 5, Y: 1, Z: 5}, "stone_slab[type=bottom]")
	testworld.Put(g, geom.Cell{X: 8, Y: 1, Z: 8}, "oak_fence")
	testworld.Put(g, geom.Cell{X: 1, Y: 3, Z: 1}, "ladder")
	for _, c := range []struct {
		feet geom.Vec
		want geom.Cell
		ok   bool
	}{
		{geom.Vec{X: 0.5, Y: 1, Z: 0.5}, geom.Cell{Y: 1}, true}, {geom.Vec{X: 5.5, Y: 1.5, Z: 5.5}, geom.Cell{X: 5, Y: 1, Z: 5}, true},
		{geom.Vec{X: 8.5, Y: 2.5, Z: 8.5}, geom.Cell{X: 8, Y: 2, Z: 8}, true}, {geom.Vec{X: 0.5, Y: 1.4, Z: 0.5}, geom.Cell{Y: 1}, false},
		{geom.Vec{X: 1.5, Y: 3.3, Z: 1.5}, geom.Cell{X: 1, Y: 3, Z: 1}, true},
	} {
		if got, ok := g.StandingOn(geom.PlayerBox(c.feet)); ok != c.ok || ok && got != c.want {
			t.Error(c, got, ok)
		}
	}
}

func TestRay(t *testing.T) {
	g := testworld.Flat()
	testworld.Put(g, geom.Cell{X: 5, Y: 2}, "stone")
	testworld.Put(g, geom.Cell{X: 4, Y: 2}, "short_grass")
	testworld.Put(g, geom.Cell{X: 3, Y: 2}, "stone_slab[type=bottom]")
	eyes := geom.Vec{X: 0.5, Y: 2.62, Z: 0.5}
	for _, c := range []struct {
		direction geom.Vec
		most      float64
		plants    bool
		want      string
	}{
		{geom.Vec{X: 1}, 40, false, "short grass at <4 2 0>"}, {geom.Vec{X: 1}, 40, true, "stone at <5 2 0>"}, // over the slab
		{geom.Vec{X: 1}, 3, false, ""}, {geom.Vec{Y: -1}, 40, false, "stone at <0 0 0>"}, {geom.Vec{Y: 1}, 40, false, ""},
		{geom.Vec{X: -1}, 400, false, ""}, // it ends where nothing is known
	} {
		got := ""
		if block, ok := g.Ray(eyes, c.direction, c.most, c.plants); ok {
			got = block.String()
		}
		if got != c.want {
			t.Errorf("%v: %q", c, got)
		}
	}
}

func TestOtherBlocks(t *testing.T) {
	g := testworld.Flat()
	ground := geom.Cell{X: 1, Z: 1}
	dug := g.With(map[geom.Cell]*blocks.State{ground: blocks.Air})
	if !dug.IsFree(geom.CellBox(ground)) || g.IsFree(geom.CellBox(ground)) || g.State(100, 0, 0) != blocks.Unknown {
		t.Error("only the other world has a hole")
	}
}

func TestWatch(t *testing.T) {
	g := testworld.Flat()
	near, far := geom.Cell{X: 1, Z: 1}, geom.Cell{X: 20, Z: 1}
	watched, kept := grid.Places[bool]{near: true, far: true}, grid.Places[bool]{near: true, far: true}
	stop := grid.Watch(g, watched)
	grid.Keep(g, kept)
	g.Change(near, testworld.State("stone"))
	if len(watched) != 2 {
		t.Error("it is the same block")
	}
	g.Change(near, 0)
	g.Change(near, testworld.State("stone"))
	g.Unload(grid.ColumnOf(far.X, far.Z))
	if len(watched) != 0 || len(kept) != 1 || !kept[far] {
		t.Error(watched, kept)
	}
	stop()
	watched[near] = true
	g.Change(near, 0)
	if len(watched) != 1 {
		t.Error("nobody watches any more")
	}
}

// Run with -race. Threads read what was, while the bot changes everything.
func TestFrozenWorldStays(t *testing.T) {
	rand := rand.New(rand.NewPCG(3, 3))
	g := landscape(rand)
	var threads sync.WaitGroup
	for range 20 {
		view := g.Freeze()
		want := map[geom.Cell]*blocks.State{}
		for range 500 {
			cell := geom.Cell{X: rand.IntN(32) - 16, Y: rand.IntN(8), Z: rand.IntN(32) - 16}
			want[cell] = g.At(cell)
		}
		threads.Go(func() {
			for range 20 {
				for cell, state := range want {
					if view.At(cell) != state {
						t.Errorf("%v was %v and is %v", cell, state, view.At(cell))
						return
					}
				}
			}
		})
		for range 300 {
			g.Change(geom.Cell{X: rand.IntN(32) - 16, Y: rand.IntN(8), Z: rand.IntN(32) - 16}, rand.IntN(20))
		}
		g.Unload(grid.Column{X: 0, Z: rand.IntN(2) - 1})
	}
	threads.Wait()
}

func BenchmarkFreeze(b *testing.B) {
	g := testworld.New(9, "stone")
	for b.Loop() {
		g.Freeze()
	}
}

// Over shows at once what its owner changes, and With keeps what was so.
func TestOver(t *testing.T) {
	g := testworld.Flat()
	a, b := geom.Cell{X: 1}, geom.Cell{X: 2}
	stone, dirt := g.At(a), blocks.Of(testworld.State("dirt"))
	instead := map[geom.Cell]*blocks.State{}
	view := g.Freeze().With(map[geom.Cell]*blocks.State{b: dirt}).Over(instead)
	if view.At(a) != stone || view.At(b) != dirt {
		t.Error("before", view.At(a), view.At(b))
	}
	instead[a], instead[b] = blocks.Air, blocks.Air
	kept, twice := view.With(nil), view.Over(map[geom.Cell]*blocks.State{b: stone})
	if view.At(a) != blocks.Air || view.At(b) != blocks.Air || twice.At(a) != blocks.Air || twice.At(b) != stone {
		t.Error("changed", view.At(a), view.At(b), twice.At(a), twice.At(b))
	}
	clear(instead)
	if view.At(a) != stone || view.At(b) != dirt || kept.At(a) != blocks.Air || g.At(b) != stone {
		t.Error("changed back", view.At(a), view.At(b), kept.At(a), g.At(b))
	}
}

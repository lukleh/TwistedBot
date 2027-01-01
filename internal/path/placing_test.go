package path_test

import (
	"context"
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// What the bot can do and what it needs for it comes from the recordings of tools/placing_reference.

// works finds the way and does it block by block in the world.
func works(t *testing.T, g *grid.Grid, q path.Query, digs, puts int) path.Result {
	t.Helper()
	result := wants(t, path.Find(context.Background(), g.Freeze(), q), path.Found)
	if dug(result) != digs || placed(result) != puts {
		t.Errorf("it digs %d and places %d, and not %d and %d: %v %v", dug(result), placed(result), digs, puts, result.Way, result.Work)
	}
	if k := path.Check(&g.View, q.Hands, result.Way, result.Work, 1, q.Return); k != len(result.Way) {
		t.Errorf("the check says no to step %d of %v %v", k, result.Way, result.Work)
	}
	if _, wrong := walks(g, q, result); wrong != "" {
		t.Error(wrong, result.Way, result.Work)
	}
	return result
}

func toThere(blocks int) path.Query {
	return path.Query{Start: here, Goals: []geom.Cell{there}, Hands: builder(0, blocks)}
}

// aGap in the floor of a corridor, too deep to climb out of it.
func aGap(wide int, bottom string) *grid.Grid {
	return tube(fill(0, 1, 0, 9, 3, 0, "air"), fill(9, 0, 0, 12, 0, 0, "obsidian"), fill(10, 1, -1, 10, 3, 1, "obsidian"),
		fill(1, -6, 0, wide, 0, 0, "air"), fill(1, -7, 0, wide, -7, 0, bottom))
}

func TestBridgesAGap(t *testing.T) {
	for _, wide := range []int{1, 3, 8} {
		for _, how := range []path.Return{path.Anyhow, path.ByEachStep} {
			q := toThere(wide)
			q.Goals, q.Return = []geom.Cell{cell(9, 1, 0)}, how
			works(t, aGap(wide, "obsidian"), q, 0, wide)
			q.Hands = builder(0, wide-1)
			wants(t, path.Find(context.Background(), aGap(wide, "obsidian").Freeze(), q), path.GaveUp)
		}
	}
}

func TestBridgesOverLava(t *testing.T) {
	g := aGap(3, "lava")
	testworld.Fill(g, cell(1, 0, 0), cell(3, 0, 0), "lava") // up to the edge
	q := toThere(5)
	q.Hands.MayPut = func(view *grid.View, c geom.Cell) bool { return putRule(view, c) || view.At(c).IsLava }
	result := wants(t, path.Find(context.Background(), g.Freeze(), q), path.Found)
	if placed(result) != 3 {
		t.Error(result.Way, result.Work)
	}
}

// It needs a step two blocks high for a wall of three.
func TestClimbsAWall(t *testing.T) {
	wall := func() *grid.Grid { return tube(fill(0, 1, 0, 6, 6, 0, "air"), fill(3, 1, 0, 3, 3, 0, "obsidian")) }
	works(t, wall(), toThere(5), 0, 2)
	wants(t, path.Find(context.Background(), wall().Freeze(), toThere(1)), path.GaveUp)
	q := toThere(9)
	q.Return = path.ByEachStep // stairs, and no pillar on which it could not climb again
	result := wants(t, path.Find(context.Background(), tube(fill(0, 1, 0, 6, 6, 0, "air"), fill(4, 1, 0, 6, 1, 0, "obsidian"),
		fill(3, 1, 0, 3, 2, 0, "obsidian")).Freeze(), path.Query{Start: here, Goals: []geom.Cell{cell(6, 2, 0)}, Return: path.ByEachStep, Hands: q.Hands}), path.Found)
	for _, w := range result.Work {
		if len(w.Put) > 0 && path.IsRise(result.Way[w.At-1], result.Way[w.At]) {
			t.Error("a pillar:", result.Way, result.Work)
		}
	}
}

func aPitIn(ground string) *grid.Grid {
	return tubeless(fill(-9, 1, -9, 9, 5, 9, ground), fill(0, 1, 0, 0, 5, 0, "air"))
}

func tubeless(parts ...part) *grid.Grid { return ground(2, parts...) }

// Nobody can dig sand from below without more of it coming down.
func TestGetsOutOfAPitInSand(t *testing.T) {
	q := path.Query{Start: here, Goals: []geom.Cell{cell(1, 6, 0)}, Hands: builder(0, 9)}
	works(t, aPitIn("sand"), q, 0, 4)
	q.Hands = builder(0, 0)
	wants(t, path.Find(context.Background(), aPitIn("sand").Freeze(), q), path.GaveUp)
}

// The water ends one block below the rim, which is too high to climb out of it. One block in it is enough.
func TestGetsOutOfWater(t *testing.T) {
	for _, deep := range []int{1, 2, 5} {
		for _, wide := range []int{0, 1} {
			pool := func() *grid.Grid {
				return tubeless(fill(-9, 1, -9, 9, deep+1, 9, "obsidian"), fill(-wide, 1, -wide, wide, deep, wide, "water"),
					fill(-wide, deep+1, -wide, wide, deep+1, wide, "air"))
			}
			t.Run(fmt.Sprint(deep, " deep, ", 2*wide+1, " wide"), func(t *testing.T) {
				for _, start := range []geom.Cell{here, cell(0, deep, 0)} {
					q := path.Query{Start: start, Goals: []geom.Cell{cell(2, deep+2, 0)}, Hands: builder(0, 4)}
					works(t, pool(), q, 0, 1)
					q.Hands = builder(0, 0)
					wants(t, path.Find(context.Background(), pool().Freeze(), q), path.GaveUp)
				}
			})
		}
	}
}

// From water that is full up to the rim it climbs out without any work, and from a cell where nothing is beside or below
// it cannot place anything.
func TestPlacesOnlyWhereThereIsSomethingToClickOn(t *testing.T) {
	full := tubeless(fill(-9, 1, -9, 9, 3, 9, "obsidian"), fill(-1, 1, -1, 1, 3, 1, "water"))
	works(t, full, path.Query{Start: here, Goals: []geom.Cell{cell(3, 4, 0)}, Hands: builder(0, 4)}, 0, 0)
	lake := tubeless(fill(-9, 1, -9, 9, 9, 9, "water"))
	q := path.Query{Start: cell(0, 9, 0), Goals: []geom.Cell{cell(0, 10, 0)}, Hands: builder(0, 4)}
	result := path.Find(context.Background(), lake.Freeze(), q)
	if len(result.Work) > 0 && slices.Contains(result.Work[0].Put, cell(0, 9, 0)) {
		t.Error("it places in the middle of a lake:", result.Way, result.Work)
	}
}

// Around is longer than over the gap, but there it needs nothing.
func TestPrefersToWalk(t *testing.T) {
	world := func(far int) *grid.Grid {
		return tubeless(fill(3, -3, -14, 3, 0, 14, "air"), fill(3, -4, -14, 3, -4, 14, "obsidian"), fill(3, 0, far, 3, 0, far, "stone"),
			fill(3, 1, 15, 3, 5, 31, "obsidian"), fill(3, 1, -32, 3, 5, -15, "obsidian"))
	}
	works(t, world(3), toThere(5), 0, 0)
	works(t, world(12), toThere(5), 0, 1)
}

// ---- digging in water

// In a flooded room it digs a hole into the ceiling and stands up in it. The water does not rise there. Then its eyes are
// in the air, and it digs on.
func TestDigsUnderWaterOnlyAsLongAsItsBreathLasts(t *testing.T) {
	room := func() *grid.Grid {
		return tubeless(fill(-9, 1, -9, 9, 5, 9, "dirt"), fill(-1, 1, -1, 1, 2, 1, "water"))
	}
	for now, isFound := range map[int]bool{300: true, 171: true, 169: false} { // 100 for the block, 30 to place one, and 40 that are left
		q := path.Query{Start: here, Goals: []geom.Cell{cell(0, 6, 0)}, Hands: builder(0, 9)}
		q.Hands.Breath = &path.Breath{Now: now, Full: 300}
		result := path.Find(context.Background(), room().Freeze(), q)
		if got := result.Outcome == path.Found; got != isFound {
			t.Errorf("%d ticks: %v %v", now, result.Outcome, result.Work)
		}
		if k := path.Check(&room().View, q.Hands, result.Way, result.Work, 1, q.Return); isFound && k != len(result.Way) {
			t.Errorf("%d ticks: the check says no to step %d", now, k)
		}
	}
	// and it swims only as far as its breath lasts
	pipe := tube(fill(1, 2, 0, 5, 2, 0, "water"), fill(1, 1, 0, 5, 1, 0, "water"))
	for now, isFound := range map[int]bool{90: true, 89: false} {
		q := toThere(0)
		q.Hands.Breath = &path.Breath{Now: now, Full: 90}
		if got := path.Find(context.Background(), pipe.Freeze(), q).Outcome == path.Found; got != isFound {
			t.Errorf("a pipe with %d ticks: %v", now, got)
		}
	}
}

// It knows nothing but its chamber and the flooded passage from there. Up is where it wants to go, and not into the water.
func TestDoesNotDiveWhenItKnowsNothingOutside(t *testing.T) {
	g := testworld.New(3, "")
	for x := -48; x < 48; x++ {
		for z := -48; z < 48; z++ {
			for y := -16; y < 48; y++ {
				g.Change(cell(x, y, z), blocks.UnseenID)
			}
		}
	}
	testworld.Fill(g, cell(-1, 0, -1), cell(15, 6, 9), "obsidian")
	testworld.Fill(g, cell(0, 1, 0), cell(14, 2, 8), "water")
	testworld.Fill(g, cell(0, 3, 0), cell(0, 5, 0), "air")
	q := path.Query{Start: cell(0, 2, 0), Out: 300, Hands: builder(0, 0), WalkPrice: func(_, to *path.Place) float64 {
		if to.Cell != cell(0, 2, 0) {
			return math.Inf(1)
		}
		return 0
	}}
	q.Hands.Breath = &path.Breath{Now: 300, Full: 300}
	wants(t, path.Find(context.Background(), g.Freeze(), q), path.GaveUp)
}

// It sinks four times slower than it swims: 3 blocks take 120 ticks, and 40 have to be left.
func TestSinksSlowly(t *testing.T) {
	shaft := tubeless(fill(-9, 1, -9, 9, 9, 9, "obsidian"), fill(0, 1, 0, 1, 7, 0, "water"), fill(0, 1, 0, 0, 3, 0, "obsidian"))
	for now, isFound := range map[int]bool{170: true, 150: false} {
		q := path.Query{Start: cell(0, 4, 0), Goals: []geom.Cell{cell(1, 1, 0)}, Hands: builder(0, 0)}
		q.Hands.Breath = &path.Breath{Now: now, Full: 300}
		if got := path.Find(context.Background(), shaft.Freeze(), q).Outcome == path.Found; got != isFound {
			t.Errorf("with %d ticks of breath: %v", now, got)
		}
	}
}

// From under water it can swim to both chambers, but from each of them it does not dive. So it is out in none of them, and not
// under water either.
func TestIsNotOutUnderWater(t *testing.T) {
	chambers := tubeless(fill(-9, 1, -9, 12, 9, 9, "obsidian"), fill(0, 1, 0, 6, 2, 0, "water"), fill(0, 3, 0, 0, 9, 0, "air"),
		fill(5, 3, 0, 6, 5, 0, "air"), fill(0, 3, 0, 1, 3, 0, "water"), fill(5, 3, 0, 6, 3, 0, "water"))
	isUnder := func(p *path.Place) bool { return chambers.At(p.Cell.Offset(0, 1, 0)).IsWater }
	for blocks, want := range map[int]path.Outcome{9: path.Found, 0: path.GaveUp} {
		q := path.Query{Start: cell(0, 3, 0), Out: 8, Hands: builder(0, blocks), WalkPrice: func(from, to *path.Place) float64 {
			if isUnder(to) && !isUnder(from) {
				return math.Inf(1)
			}
			return 0
		}}
		q.Hands.Breath = &path.Breath{Now: 300, Full: 300}
		result := wants(t, path.Find(context.Background(), chambers.Freeze(), q), want)
		if n := len(result.Way); want == path.Found && result.Way[n-1].Y < 10 {
			t.Errorf("with %d blocks it wants to get to %v", blocks, result.Way[n-1])
		}
	}
}

// ---- the check on the way

func TestCheckSeesThatABlockCannotBePlacedAnyMore(t *testing.T) {
	q := toThere(3)
	result := wants(t, path.Find(context.Background(), aGap(3, "obsidian").Freeze(), q), path.Found)
	for _, c := range []struct {
		name   string
		change func(*grid.Grid)
		blocks int
		want   int
	}{
		{"nothing", func(*grid.Grid) {}, 3, 7},
		{"one block is lost", func(*grid.Grid) {}, 2, 3},
		{"somebody has placed one", func(g *grid.Grid) { testworld.Put(g, cell(2, 0, 0), "stone") }, 3, 7},
		{"a wall behind it", func(g *grid.Grid) { testworld.Put(g, cell(3, 1, 0), "obsidian") }, 3, 3},
		{"where it must not", func(g *grid.Grid) { testworld.Put(g, cell(2, 0, 1), "gravel") }, 3, 2},
	} {
		g := aGap(3, "obsidian")
		c.change(g)
		if k := path.Check(&g.View, builder(0, c.blocks), result.Way, result.Work, 1, path.Anyhow); k != c.want {
			t.Errorf("%s: step %d and not %d of %v", c.name, k, c.want, result.Way)
		}
	}
}

func TestKnowsWhetherItIsClosedIn(t *testing.T) {
	hall := ground(2, fill(-20, 1, -20, 20, 6, 20, "obsidian"), fill(-15, 1, -15, 15, 4, 15, "air"))
	if reach := path.Flood(context.Background(), hall.Freeze(), path.Query{Start: here}); !reach.IsClosed() || reach.Len() < 900 {
		t.Error("a large hall:", reach.IsClosed(), reach.Len())
	}
	if path.Flood(context.Background(), hall.Freeze(), path.Query{Start: here, MaxCells: 500}).IsClosed() {
		t.Error("it has not seen all of it")
	}
	if path.Flood(context.Background(), ground(2).Freeze(), path.Query{Start: here}).IsClosed() {
		t.Error("the land goes on where nothing is loaded")
	}
}

package path_test

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// digRule is that of the tests: earth, stone, leaves and small plants, when nothing falls down or flows in.
func digRule(view *grid.View, c geom.Cell, how path.Stance) float64 {
	for _, side := range []geom.Cell{{X: 1}, {X: -1}, {Y: 1}, {Y: -1}, {Z: 1}, {Z: -1}} {
		if beside := view.At(c.Add(side)); beside == blocks.Unknown || beside.FluidAmount > 0 && side.Y >= 0 {
			return math.Inf(1)
		}
	}
	if view.At(c.Offset(0, 1, 0)).Name == "gravel" {
		return math.Inf(1)
	}
	slower := 1.0
	for _, is := range []bool{how.UnderWater, how.Afloat} {
		if is {
			slower *= 5
		}
	}
	switch state := view.At(c); {
	case state == blocks.Unseen || state.Name == "stone" || state.Name == "dirt" || state.Name == "mud":
		return 20 * slower
	case state.Name == "glow_lichen" || state.Name == "short_grass" || state.Name == "snow":
		return 10 * slower
	case strings.HasSuffix(state.Name, "_leaves"):
		return 14 * slower
	}
	return math.Inf(1)
}

func hands(hurt int) *path.Hands { return &path.Hands{Dig: digRule, Rock: 20, Hurt: hurt} }

const putTicks = 30

var putState = blocks.Of(testworld.State("cobblestone"))

// builder can also place so many blocks, but not beside gravel.
func builder(hurt, blocks int) *path.Hands {
	h := hands(hurt)
	h.Put, h.PutFor, h.Blocks, h.MayPut = putState, putTicks, blocks, putRule
	return h
}

func putRule(view *grid.View, c geom.Cell) bool {
	for _, side := range []geom.Cell{{X: 1}, {X: -1}, {Y: 1}, {Y: -1}, {Z: 1}, {Z: -1}} {
		if view.At(c.Add(side)).Name == "gravel" {
			return false
		}
	}
	return view.At(c).IsAir || view.At(c).IsWater
}

// placed counts the blocks of a way.
func placed(result path.Result) (count int) {
	for _, w := range result.Work {
		count += len(w.Put)
	}
	return count
}

func dug(result path.Result) (count int) {
	for _, w := range result.Work {
		count += len(w.Dig)
	}
	return count
}

func mayNotDig(*grid.View, geom.Cell, path.Stance) float64 { return math.Inf(1) }

// ---- each way is right

const across, highOfExact = 3, 4 // cells to each side of a small world, from 1

func cellsOfSmall(high int) (out []geom.Cell) {
	for x := 1; x <= across; x++ {
		for y := 1; y <= high; y++ {
			for z := 1; z <= across; z++ {
				out = append(out, cell(x, y, z))
			}
		}
	}
	return out
}

// small is a world in a box that nobody can dig, and what the bot has seen of it. What it has not seen is stone.
func small(r *rand.Rand, high, earth int, others ...string) (world, seen *grid.Grid) {
	world, seen = testworld.New(1, "obsidian"), testworld.New(1, "obsidian")
	for _, g := range []*grid.Grid{world, seen} {
		testworld.Fill(g, cell(0, 0, 0), cell(across+1, high+4, across+1), "obsidian")
	}
	for _, c := range cellsOfSmall(high) {
		block := "air"
		switch k := r.IntN(100); {
		case k < earth:
			block = "dirt"
		case k < earth+15:
			block = "obsidian"
		case k < earth+20:
			block = "gravel"
		case k < earth+32 && len(others) > 0:
			block = others[r.IntN(len(others))]
		}
		testworld.Put(world, c, block)
		testworld.Put(seen, c, block)
		if block == "stone" {
			seen.Change(c, blocks.UnseenID)
		}
	}
	return world, seen
}

// aStart where somebody can stand, and a goal in the air or in what can be dug.
func aStart(r *rand.Rand, g *grid.Grid, high int) (start, goal geom.Cell, ok bool) {
	space, all := path.NewSpace(&g.View), cellsOfSmall(high)
	stands := slices.DeleteFunc(slices.Clone(all), func(c geom.Cell) bool { return !space.At(c).CanStand })
	all = slices.DeleteFunc(all, func(c geom.Cell) bool { return g.At(c).Name == "obsidian" || g.At(c).Name == "gravel" })
	if len(stands) == 0 {
		return start, goal, false
	}
	start, goal = stands[r.IntN(len(stands))], all[r.IntN(len(all))]
	return start, goal, start != goal
}

// walks does all of the way in the world, one block after another, and returns what it costs. It asks for each step what
// the bot asks when it goes there. A fall that hurts is none of its steps, so that is looked at here.
func walks(world *grid.Grid, q path.Query, result path.Result) (cost float64, wrong string) {
	hurt, work, blocksLeft := 0, result.Work, q.Hands.Blocks
	for i := 1; i < len(result.Way); i++ {
		a, b, w := result.Way[i-1], result.Way[i], path.Work{}
		if len(work) > 0 && work[0].At == i {
			w, work = work[0], work[1:]
		}
		is := path.NewSpaceFrom(&world.View, a).At(a)
		how := path.Stance{UnderWater: world.At(is.Middle().Offset(0, 1.62, 0).Cell()).IsWater, Afloat: !is.CanStand}
		if how.Afloat && !is.Block.IsWater && len(w.Dig)+len(w.Put) > 0 {
			return 0, fmt.Sprint("it works on a ladder at ", a)
		}
		for _, c := range w.Dig {
			ticks := digRule(&world.View, c, how)
			if len(world.At(c).Outline) == 0 || math.IsInf(ticks, 1) {
				return 0, fmt.Sprintf("it digs %s at %v", world.At(c).Name, c)
			}
			eyes := path.NewSpaceFrom(&world.View, a).At(a).Middle().Offset(0, 1.62, 0)
			if _, _, ok := world.Aim(eyes, c, 4.5, nil); !ok {
				return 0, fmt.Sprintf("from %v it does not see %s at %v", a, world.At(c).Name, c)
			}
			cost += ticks / path.TicksPerBlock
			testworld.Put(world, c, "air")
		}
		for _, c := range w.Put {
			if wrong := places(world, a, b, c, how); wrong != "" {
				return 0, wrong
			}
			blocksLeft--
			cost += putTicks / path.TicksPerBlock
		}
		if len(w.Put) > 0 && a.X == b.X && a.Z == b.Z { // it stands on the block now
			if to := path.NewSpace(&world.View).At(b); !to.CanStand || b != w.Put[0].Offset(0, 1, 0) {
				return 0, fmt.Sprint("it does not stand at ", b)
			}
			if cost += 0.5; world.At(b).IsWater {
				cost += 4
			}
			continue
		}
		space := path.NewSpaceFrom(&world.View, a)
		from, to := space.At(a), space.At(b)
		if w.Hurt == 0 && !space.CanGo(from, to) {
			return 0, fmt.Sprintf("it cannot go from %v to %v", a, b)
		}
		if w.Hurt > 0 {
			hurt += w.Hurt
			top := geom.BodyBox(geom.Vec{X: to.Middle().X, Y: from.FloorY, Z: to.Middle().Z}, geom.PlayerHeight, geom.PlayerRadius)
			top.MinY = to.FloorY
			over := top // over the edge, also at an angle
			over.MinY, over.MinX, over.MaxX = from.FloorY, min(over.MinX, from.Middle().X-0.2), max(over.MaxX, from.Middle().X+0.2)
			over.MinZ, over.MaxZ = min(over.MinZ, from.Middle().Z-0.2), max(over.MaxZ, from.Middle().Z+0.2)
			if fall := from.FloorY - to.FloorY; int(math.Ceil(fall))-3 != w.Hurt || !to.IsReachable() || !world.IsFree(top) || !world.IsFree(over) {
				return 0, fmt.Sprintf("it falls %v from %v to %v for %d", fall, a, b, w.Hurt)
			}
		}
		cost += math.Hypot(float64(a.X-b.X), float64(a.Z-b.Z)) + 50*float64(w.Hurt)
		if b.Y > a.Y {
			cost += 0.5
		} else if b.Y < a.Y {
			cost += 0.3
		}
		if to.Block.IsWater {
			cost += 4
		}
	}
	if len(work) > 0 || hurt > q.Hands.Hurt || blocksLeft < 0 {
		return 0, fmt.Sprintf("work that belongs to no step, or it hurts too much, or it has no more blocks: %v %d %d", work, hurt, blocksLeft)
	}
	if q.Return == path.Anyhow {
		return cost, ""
	}
	space := path.NewSpaceFrom(&world.View, q.Start)
	for i := len(result.Way) - 1; i > 0; i-- {
		if a, b := result.Way[i], result.Way[i-1]; !space.CanGo(space.At(a), space.At(b)) {
			return 0, fmt.Sprintf("it cannot go back from %v to %v", a, b)
		}
	}
	return cost, ""
}

// places the block when the official server and the reach of the bot allow it, as recorded: into something that gives way,
// on the side of a whole block, and not into the body.
func places(world *grid.Grid, from, to, c geom.Cell, how path.Stance) (wrong string) {
	place := path.NewSpaceFrom(&world.View, from).At(from)
	if len(world.At(c).Collision) > 0 || !putRule(&world.View, c) {
		return fmt.Sprintf("it places into %s at %v", world.At(c).Name, c)
	}
	hasSide := false
	for _, side := range []geom.Cell{{X: 1}, {X: -1}, {Y: -1}, {Z: 1}, {Z: -1}} {
		hasSide = hasSide || world.At(c.Add(side)).IsFull
	}
	if !hasSide {
		return fmt.Sprintf("there is nothing to click on at %v", c)
	}
	if from.X == to.X && from.Z == to.Z { // the feet have to get over the block, from the ground or in water
		most := 1.25
		if how.Afloat {
			most = 1
		}
		top := place.Middle()
		top.Y = float64(c.Y + 1)
		if top.Y-place.FloorY > most || !world.IsFree(geom.BodyBox(top, geom.PlayerHeight, 0.29)) {
			return fmt.Sprintf("it does not get over %v from %v", c, from)
		}
	} else if how.Afloat || place.CanHold || c != to.Offset(0, -1, 0) {
		return fmt.Sprintf("it cannot place at %v from %v", c, from)
	}
	testworld.Put(world, c, "cobblestone")
	return ""
}

func TestEachWayIsPossibleBlockByBlock(t *testing.T) {
	others := []string{"stone", "stone", "oak_leaves[persistent=false]", "oak_slab[type=bottom]", "ladder[facing=west]", "water",
		"oak_fence", "honey_block", "soul_sand", "snow[layers=3]", "cobweb", "mud", "mud", "short_grass", "glow_lichen[west=true]",
		"glow_lichen[down=true,north=true]"}
	found, dug, put, hurts := 0, 0, 0, 0
	for seed := range uint64(12000) {
		r := rand.New(rand.NewPCG(seed, 2))
		world, seen := small(r, 8, 30, others...)
		hurt := 0
		if seed%2 == 0 { // a shaft, to fall down
			hurt = 1 + r.IntN(3)
			for _, g := range []*grid.Grid{world, seen} {
				testworld.Fill(g, cell(2, 2, 2), cell(3, 8, 3), "air")
			}
		}
		start, goal, ok := aStart(r, seen, 8)
		if !ok {
			continue
		}
		q := path.Query{Start: start, Goals: []geom.Cell{goal}, Return: path.Return(r.IntN(3)), Hands: builder(hurt, r.IntN(4))}
		view := seen.Freeze()
		result := path.Find(context.Background(), view, q)
		if result.Outcome != path.Found {
			if result.Outcome != path.GaveUp {
				t.Fatalf("seed %d: %v, but it has not tried everything", seed, result.Outcome)
			}
			continue
		}
		if way := result.Way; way[0] != start || way[len(way)-1] != goal ||
			(q.Return == path.Anyhow) != (result.Back == nil) || result.Back != nil && !slices.Equal(result.Back, reversed(way)) {
			t.Fatalf("seed %d: from %v to %v: %v, back %v", seed, start, goal, way, result.Back)
		}
		for from := range result.Way { // the check on the way says the same
			if k := path.Check(view, q.Hands, result.Way, result.Work, from, q.Return); from <= 1 && k != len(result.Way) {
				t.Fatalf("seed %d: the check says no to step %d of %v %v", seed, k, result.Way, result.Work)
			}
		}
		cost, wrong := walks(world, q, result)
		if wrong != "" || math.Abs(cost-result.Cost) > 1e-6 {
			t.Fatalf("seed %d, return %d: %s; it costs %v and not %v: %v %v", seed, q.Return, wrong, cost, result.Cost, result.Way, result.Work)
		}
		found++
		for _, w := range result.Work {
			dug, put, hurts = dug+len(w.Dig), put+len(w.Put), hurts+w.Hurt
		}
	}
	if found < 1000 || dug < 1500 || put < 1000 || hurts < 10 {
		t.Error("these worlds show nothing:", found, dug, put, hurts)
	}
	t.Logf("%d ways, %d blocks dug and %d placed, %d points of health", found, dug, put, hurts)
}

// ---- in water

// Afloat with its head over the water it digs out through the wall, five times slower. The last block it digs from the dry.
func TestDigsAfloat(t *testing.T) {
	pool := ground(2, fill(-9, 1, -9, 9, 5, 9, "dirt"), fill(0, 1, 0, 0, 5, 0, "obsidian"), fill(0, 1, 0, 0, 3, 0, "water"),
		fill(0, 4, 0, 0, 5, 0, "air"))
	q := path.Query{Start: cell(0, 3, 0), Goals: []geom.Cell{cell(2, 6, 0)}, Hands: hands(0)}
	result := wants(t, path.Find(context.Background(), pool.Freeze(), q), path.Found)
	if k := path.Check(&pool.View, q.Hands, result.Way, result.Work, 1, q.Return); k != len(result.Way) {
		t.Errorf("the check says no to step %d", k)
	}
	if _, wrong := walks(pool, q, result); wrong != "" || result.Cost < 2*100/path.TicksPerBlock {
		t.Error(wrong, "or it is not that quick:", result.Cost, result.Work)
	}
}

// ---- against a search that keeps each world apart

// dugCells are the cells of a small world that have been dug, one bit for each.
type dugCells uint64

func numberOf(c geom.Cell) int { return ((c.X-1)*highOfExact+c.Y-1)*across + c.Z - 1 }

func (d dugCells) with(c geom.Cell) dugCells { return d | 1<<numberOf(c) }

// exact is the lowest cost of a way that is not dearer than the limit, infinite when there is none. A place with other blocks dug is another place for it.
// It gives up, with NaN, after so many of them. With a way back it can miss one too: two ways to a place with the same blocks dug
// count as one.
func exact(world *grid.View, q path.Query, limit float64, most int) float64 {
	type state struct {
		c   geom.Cell
		dug dugCells
	}
	type node struct {
		state
		cost   float64
		before int
	}
	nodes, best := []node{{state{c: q.Start}, 0, -1}}, map[state]float64{{c: q.Start}: 0}
	waiting := []int{0} // sorted, the cheapest last
	closed := map[state]bool{}
	for len(waiting) > 0 {
		n := waiting[len(waiting)-1]
		waiting = waiting[:len(waiting)-1]
		here := nodes[n]
		if closed[here.state] {
			continue
		}
		if closed[here.state] = true; here.c == q.Goals[0] {
			return here.cost
		}
		if len(closed) > most {
			return math.NaN()
		}
		instead := map[geom.Cell]*blocks.State{}
		for _, c := range cellsOfSmall(highOfExact) {
			if here.dug|1<<numberOf(c) == here.dug {
				instead[c] = blocks.Air
			}
		}
		view := world.With(instead)
		// all steps to these cells for which it has to dig what is in the room
		add := func(room []geom.Cell, goals ...geom.Cell) {
			then, dug, price := map[geom.Cell]*blocks.State{}, here.dug, 0.0
			for _, c := range room {
				if view.At(c).IsAir {
					continue
				}
				if math.IsInf(digRule(view.With(then), c, path.Stance{}), 1) {
					return
				}
				then[c], dug, price = blocks.Air, dug.with(c), price+20/path.TicksPerBlock
			}
			space := path.NewSpace(view.With(then))
			from := space.At(here.c)
			for i := n; q.Return != path.Anyhow && len(then) > 0 && nodes[i].before >= 0; i = nodes[i].before {
				if !space.CanGo(space.At(nodes[i].c), space.At(nodes[nodes[i].before].c)) {
					return
				}
			}
			if goals == nil {
				for _, to := range space.Next(from) {
					goals = append(goals, to.Cell)
				}
			}
			for _, to := range goals {
				if !space.CanGo(from, space.At(to)) || q.Return != path.Anyhow && !space.CanGo(space.At(to), from) {
					continue
				}
				next := node{state{to, dug}, here.cost + price + math.Hypot(float64(here.c.X-to.X), float64(here.c.Z-to.Z)), n}
				if to.Y > here.c.Y {
					next.cost += 0.5
				} else if to.Y < here.c.Y {
					next.cost += 0.3
				}
				if old, ok := best[next.state]; ok && old <= next.cost || next.cost > limit+1e-6 {
					continue
				}
				best[next.state] = next.cost
				nodes = append(nodes, next)
				at, _ := slices.BinarySearchFunc(waiting, next.cost, func(i int, cost float64) int { return cmp.Compare(cost, nodes[i].cost) })
				waiting = slices.Insert(waiting, at, len(nodes)-1)
			}
		}
		add(nil)
		for _, side := range []geom.Cell{{X: 1}, {X: -1}, {Z: 1}, {Z: -1}} {
			at := func(up int) geom.Cell { return here.c.Add(side).Offset(0, up, 0) }
			add([]geom.Cell{here.c.Offset(0, 2, 0), at(2), at(1)}, at(1))
			add([]geom.Cell{at(1), at(0)}, at(0), at(-1), at(-2), at(-3))
			add([]geom.Cell{at(1), at(0), at(-1)}, at(-1), at(-2), at(-3))
		}
		under := here.c.Offset(0, -1, 0)
		add([]geom.Cell{under}, under, under.Offset(0, -1, 0), under.Offset(0, -2, 0))
	}
	return math.Inf(1)
}

func TestAgainstAnExactSearchInSmallWorlds(t *testing.T) {
	for _, how := range []path.Return{path.Anyhow, path.ByEachStep} {
		t.Run(fmt.Sprint("return ", how), func(t *testing.T) {
			t.Parallel()
			there, missed, unknown, dearer, more := 0, 0, 0, 0, 0.0
			for seed := range uint64(200) {
				r := rand.New(rand.NewPCG(seed, 3))
				_, seen := small(r, highOfExact, 35)
				start, goal, ok := aStart(r, seen, highOfExact)
				if !ok {
					continue
				}
				q := path.Query{Start: start, Goals: []geom.Cell{goal}, Return: how, Hands: hands(0)}
				result, limit := path.Find(context.Background(), &seen.View, q), math.Inf(1)
				isFound := result.Outcome == path.Found
				if isFound {
					limit = result.Cost
				}
				switch best := exact(&seen.View, q, limit, 1000); {
				case math.IsNaN(best):
					unknown++
				case isFound && best > result.Cost+1e-6:
					t.Fatalf("seed %d: a way of %v, and the best is %v: %v %v", seed, result.Cost, best, result.Way, result.Work)
				case isFound:
					there++
					if part := result.Cost/best - 1; part > 1e-9 {
						dearer, more = dearer+1, more+part
					}
				case !math.IsInf(best, 1):
					there++
					missed++
				}
			}
			text := fmt.Sprintf("%d ways, %d missed, %d dearer, by %.0f %%; %d worlds are too large for it", there, missed, dearer,
				100*more/float64(max(1, dearer)), unknown)
			if t.Log(text); there < 45 || missed*20 > there || dearer*20 > there || unknown > 35 {
				t.Error("too many, or it shows nothing")
			}
		})
	}
}

// ---- out of small places

// countries are where the bot is caught, with ground that it knows around.
func countries() map[string]struct {
	g     *grid.Grid
	start geom.Cell
} {
	type country = struct {
		g     *grid.Grid
		start geom.Cell
	}
	all := map[string]country{
		"in a treetop": {ground(4, fill(-2, 3, -2, 2, 7, 2, "oak_leaves[persistent=false]"), fill(0, 5, 0, 0, 6, 0, "air")), cell(0, 5, 0)},
		"in a pit":     {ground(4, fill(-40, 1, -40, 40, 3, 40, "dirt"), fill(0, 1, 0, 0, 3, 0, "air")), here},
		"in a large pit": {ground(4, fill(-47, 1, -47, 47, 6, 47, "dirt"), fill(-12, 1, -12, 12, 6, 12, "air")),
			here},
		"in a hut": {ground(4, fill(-1, 1, -1, 1, 3, 1, "dirt"), fill(0, 1, 0, 0, 2, 0, "air")), here},
		// the way to the surface goes past a hollow from which nobody gets anywhere
		"below another cave": {ground(4, fill(-60, 1, -60, 60, 30, 60, "stone"), fill(0, 15, 0, 6, 17, 6, "air"),
			fill(-5, 23, -5, 5, 25, 5, "air")), cell(0, 15, 0)},
	}
	for _, deep := range []int{6, 10, 15, 20, 23} {
		all[fmt.Sprint("in a cave ", deep, " deep")] = country{ground(4, fill(-60, 1, -60, 60, 40, 60, "stone"),
			fill(0, 40-deep, 0, 6, 42-deep, 6, "air")), cell(0, 40-deep, 0)}
	}
	return all
}

func TestGetsOutOfSmallPlaces(t *testing.T) {
	for name, c := range countries() {
		t.Run(name, func(t *testing.T) {
			size := path.Flood(context.Background(), &c.g.View, path.Query{Start: c.start}).Len() + 300
			for _, how := range []path.Return{path.Anyhow, path.ByEachStep} {
				if name == "in a treetop" && how == path.ByEachStep { // it cannot jump up there again
					continue
				}
				q := path.Query{Start: c.start, Out: size, Return: how, Hands: hands(0)}
				result := wants(t, path.Find(context.Background(), c.g.Freeze(), q), path.Found)
				if result.Reached.Len() >= size-300+200 { // the place itself it looks at first, from there it has to know the way
					t.Errorf("return %d: it has looked at %d cells", how, result.Reached.Len())
				}
				world, end := c.g.Freeze(), result.Way[len(result.Way)-1]
				if reach := path.Flood(context.Background(), world, path.Query{Start: end, MaxCells: size}); reach.Len() < size {
					t.Errorf("return %d: it is not out at %v", how, end)
				}
				blocks := 0
				for _, w := range result.Work {
					blocks += len(w.Dig)
				}
				t.Logf("return %d: %d cells, %d steps, %d dug, cost %.0f", how, result.Reached.Len(), len(result.Way), blocks, result.Cost)
				copied := testworld.New(4, "")
				for x := -64; x < 64; x++ {
					for z := -64; z < 64; z++ {
						for y := -1; y < 42; y++ {
							copied.Change(cell(x, y, z), world.State(x, y, z).ID)
						}
					}
				}
				if cost, wrong := walks(copied, q, result); wrong != "" || math.Abs(cost-result.Cost) > 1e-6 {
					t.Errorf("return %d: %s; it costs %v and not %v", how, wrong, cost, result.Cost)
				}
			}
		})
	}
}

// A mountain with sixty caves, with water, gravel and earth in some. From each dry one there is a way out.
func TestGetsOutOfCavesInAMountain(t *testing.T) {
	caught := 0
	for seed := range uint64(40) {
		r := rand.New(rand.NewPCG(seed, 9))
		g := ground(3, fill(-40, 1, -40, 40, 22, 40, "stone"))
		for range 60 {
			x, y, z := r.IntN(70)-35, 1+r.IntN(22), r.IntN(70)-35
			testworld.Fill(g, cell(x, y, z), cell(x+1+r.IntN(6), y+1+r.IntN(3), z+1+r.IntN(6)),
				[]string{"air", "air", "air", "gravel", "water", "dirt", "oak_leaves[persistent=false]"}[r.IntN(7)])
		}
		space, start := path.NewSpace(&g.View), geom.Cell{}
		for p := space.At(start); !p.CanStand || p.CanHold; p = space.At(start) {
			start = cell(r.IntN(60)-30, 1+r.IntN(20), r.IntN(60)-30)
		}
		q := path.Query{Start: start, Out: 300, Hands: hands(0)}
		result := path.Find(context.Background(), g.Freeze(), q)
		if result.Outcome != path.Found {
			t.Errorf("seed %d, from %v: %v after %d cells", seed, start, result.Outcome, result.Reached.Len())
			continue
		}
		if len(result.Work) > 0 {
			caught++
		}
		end := result.Way[len(result.Way)-1]
		if reach := path.Flood(context.Background(), g.Freeze(), path.Query{Start: end, MaxCells: 300}); reach.Len() < 300 {
			t.Errorf("seed %d: it is not out at %v", seed, end)
		}
		if cost, wrong := walks(g, q, result); wrong != "" || math.Abs(cost-result.Cost) > 1e-6 {
			t.Errorf("seed %d: %s; it costs %v and not %v", seed, wrong, cost, result.Cost)
		}
	}
	if caught < 30 {
		t.Error("this shows nothing:", caught)
	}
}

// From a tree beside a hill the bot wants to get to the ground, and not through the hill to somewhere behind it.
func TestLeavesAHillAlone(t *testing.T) {
	g := ground(4, fill(8, 1, -6, 30, 12, 6, "stone"), fill(-1, 3, -1, 1, 5, 1, "oak_leaves[persistent=false]"))
	q := path.Query{Start: cell(0, 6, 0), Out: 300, Hands: hands(0)}
	result, dug := wants(t, path.Find(context.Background(), g.Freeze(), q), path.Found), 0
	for _, w := range result.Work {
		for _, c := range w.Dig {
			if dug++; c.X > 1 {
				t.Error("it digs in the hill:", c)
			}
		}
	}
	if dug > 2 {
		t.Error("it digs", dug, result.Way, result.Work)
	}
}

func TestIsNotCaughtOrCannotGetOut(t *testing.T) {
	open := ground(2)
	q := path.Query{Start: here, Out: 300, Hands: hands(0)}
	if result := wants(t, path.Find(context.Background(), open.Freeze(), q), path.Found); !slices.Equal(result.Way, []geom.Cell{here}) ||
		result.Work != nil {
		t.Error(result.Way, result.Work)
	}
	hut := ground(2, fill(-1, 1, -1, 1, 3, 1, "obsidian"), fill(0, 1, 0, 0, 2, 0, "air"), fill(0, 0, 0, 0, 0, 0, "obsidian"))
	wants(t, path.Find(context.Background(), hut.Freeze(), q), path.GaveUp)
	q.Hands = nil // then it knows for certain
	wants(t, path.Find(context.Background(), hut.Freeze(), q), path.NoWay)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	wants(t, path.Find(ctx, hut.Freeze(), q), path.Cancelled)
	q.Hands = hands(0)
	wants(t, path.Find(ctx, hut.Freeze(), q), path.Cancelled)
}

// ---- the rules, one by one

// tube is a corridor in blocks that nobody can dig.
func tube(parts ...part) *grid.Grid {
	return ground(2, append([]part{fill(-3, -4, -2, 9, 6, 2, "obsidian"), fill(0, 1, 0, 6, 2, 0, "air")}, parts...)...)
}

// On a pillar five blocks high that nobody can dig. It jumps when it may lose two points, and only onto ground that it has
// seen.
func TestJumpsFarOnlyWhenItMay(t *testing.T) {
	g := ground(2, fill(0, 1, 0, 0, 5, 0, "obsidian"))
	for hurt := range 4 {
		q := path.Query{Start: cell(0, 6, 0), Out: 300, Hands: hands(hurt)}
		result := path.Find(context.Background(), g.Freeze(), q)
		if hurt < 2 {
			wants(t, result, path.GaveUp)
			continue
		}
		if wants(t, result, path.Found); len(result.Work) != 1 || result.Work[0].Hurt != 2 || result.Work[0].At != 1 {
			t.Error(result.Way, result.Work)
		}
		if k := path.Check(&g.View, hands(1), result.Way, result.Work, 1, path.Anyhow); k != 1 {
			t.Error("it has got weaker meanwhile:", k)
		}
	}
	for x := -32; x < 32; x++ {
		for z := -32; z < 32; z++ {
			if max(x, -x, z, -z) == 1 {
				g.Change(cell(x, 0, z), blocks.UnseenID)
			}
		}
	}
	wants(t, path.Find(context.Background(), g.Freeze(), path.Query{Start: cell(0, 6, 0), Out: 300, Hands: hands(3)}), path.GaveUp)
}

// The bot has not seen what is under a block beside the diagonal. It walks by the rule of everybody, which forbids that step.
func TestWayWithHandsHasOnlyDiagonalsThatItWalks(t *testing.T) {
	g := testworld.Flat()
	g.Change(cell(1, 0, 0), blocks.UnseenID)
	testworld.Put(g, cell(1, 1, 0), "stone")
	testworld.Put(g, cell(1, 1, 1), "stone")
	found := path.Find(context.Background(), &g.View, path.Query{Start: cell(0, 1, 0), Goals: []geom.Cell{cell(1, 2, 1)}, Hands: hands(0)})
	if want := []geom.Cell{cell(0, 1, 0), cell(0, 1, 1), cell(1, 2, 1)}; !slices.Equal(found.Way, want) {
		t.Error(found.Outcome, found.Way, "instead of", want)
	}
}

// What is under its feet it digs only when it knows where it comes down.
func TestDigsDownOnlyOntoWhatItHasSeen(t *testing.T) {
	for floor, isThere := range map[int]bool{testworld.State("obsidian"): true, blocks.UnseenID: false} {
		g := tube(fill(1, 1, 0, 6, 2, 0, "obsidian"), put(0, 0, 0, "dirt"), put(0, -1, 0, "air"))
		g.Change(cell(0, -2, 0), floor)
		q := path.Query{Start: here, Goals: []geom.Cell{cell(0, -1, 0)}, Hands: hands(0)}
		if got := path.Find(context.Background(), g.Freeze(), q).Outcome == path.Found; got != isThere {
			t.Errorf("onto %d: %v", floor, got)
		}
	}
}

// What is on the wall stops nobody who walks, but the hand. It goes away first, and a bare wall is better.
func TestDigsWhatIsBeforeTheWall(t *testing.T) {
	for block, ticks := range map[string]float64{ // more than for the two blocks of earth
		"air": 0, "vine[east=true]": math.Inf(1),
		"short_grass":            10, // the eyes are in it
		"glow_lichen[east=true]": 10, // when the upper block has gone, the hand gets to the lower one from above
	} {
		g := tube(fill(1, 1, 0, 1, 2, 0, "dirt"), fill(0, 1, 0, 0, 2, 0, block))
		q := path.Query{Start: here, Goals: []geom.Cell{cell(2, 1, 0)}, Hands: hands(0)}
		view := g.Freeze()
		result := path.Find(context.Background(), view, q)
		if math.IsInf(ticks, 1) {
			wants(t, result, path.GaveUp)
			continue
		}
		if wants(t, result, path.Found); math.Abs(result.Cost-2-(40+ticks)/path.TicksPerBlock) > 1e-6 {
			t.Error(block, result.Cost, result.Work)
		}
		if k := path.Check(view, q.Hands, result.Way, result.Work, 1, path.Anyhow); k != len(result.Way) {
			t.Error(block, "the check says no to step", k)
		}
		if cost, wrong := walks(g, q, result); wrong != "" || math.Abs(cost-result.Cost) > 1e-6 {
			t.Error(block, wrong, cost, result.Cost)
		}
	}
}

// In ground that is lower than a block the feet are in its cell, and the head one cell higher than on stone.
func TestGetsOutOfAShaftInLowGround(t *testing.T) {
	for _, name := range []string{"mud", "dirt"} {
		for room := range 3 {
			g := ground(3, fill(-40, 0, -40, 40, 4, 40, name), fill(-room, 1, -room, room, 4, room, "air"))
			start := here
			if name == "mud" {
				start.Y = 0
			}
			for _, how := range []path.Return{path.Anyhow, path.ByEachStep} {
				q := path.Query{Start: start, Out: 1000, Return: how, Hands: hands(0)}
				result := wants(t, path.Find(context.Background(), g.Freeze(), q), path.Found)
				if end := result.Way[len(result.Way)-1]; end.Y != start.Y+4 {
					t.Error(name, room, result.Way)
				}
			}
		}
	}
}

// Leaves with water in them, or beside it, leave water. The bot does not dig from there, and it is no ground.
func TestWaterStaysWhereTheBlockWas(t *testing.T) {
	wet := &path.Hands{Rock: 20, Dig: func(view *grid.View, c geom.Cell, _ path.Stance) float64 {
		if strings.HasSuffix(view.At(c).Name, "_leaves") {
			return 14
		}
		return math.Inf(1)
	}}
	const leaf = "oak_leaves[persistent=false]"
	for name, c := range map[string]struct {
		parts []part
		water int // steps into it
	}{
		"dry":         {[]part{fill(1, 1, 0, 1, 2, 0, leaf)}, 0},
		"in it":       {[]part{fill(1, 1, 0, 1, 2, 0, "oak_leaves[persistent=false,waterlogged=true]")}, 1},
		"beside it":   {[]part{fill(1, 1, 0, 1, 2, 0, leaf), put(1, 1, 1, "water")}, 1},
		"above it":    {[]part{put(1, 1, 0, "air"), put(1, 2, 0, leaf), put(1, 3, 0, "water")}, 0},
		"on the side": {[]part{put(1, 2, 0, "air"), put(1, 1, 0, leaf), put(1, 1, -1, "water")}, 1},
	} {
		result := wants(t, path.Find(context.Background(), tube(c.parts...).Freeze(),
			path.Query{Start: here, Goals: []geom.Cell{cell(2, 1, 0)}, Hands: wet}), path.Found)
		dug := 0
		for _, w := range result.Work {
			dug += len(w.Dig)
		}
		if want := 2 + float64(dug)*14/path.TicksPerBlock + 4*float64(c.water); math.Abs(result.Cost-want) > 1e-6 {
			t.Errorf("%s: %v and not %v: %v", name, result.Cost, want, result.Work)
		}
	}
}

// The land is above everything else that it knows, too far away to be around it.
func TestGetsOutFromDeepDown(t *testing.T) {
	for _, deep := range []int{30, 31, 32, 40, 58} {
		g := ground(5, fill(-80, -16, -80, 79, 44, 79, "stone"))
		start := cell(0, 45-deep, 0)
		testworld.Fill(g, start, start.Offset(3, 1, 3), "air")
		result := wants(t, path.Find(context.Background(), g.Freeze(), path.Query{Start: start, Out: 300, Hands: hands(0)}), path.Found)
		if end := result.Way[len(result.Way)-1]; end.Y != 45 || result.Reached.Len() > 500 {
			t.Error(deep, end, result.Reached.Len())
		}
		t.Logf("%d deep: %d cells", deep, result.Reached.Len())
	}
}

// The floor is mud, in the cell where the feet come down. What is under that does not matter.
func TestDigsDownOntoLowGround(t *testing.T) {
	g := tube(fill(1, 1, 0, 6, 2, 0, "obsidian"), put(0, 0, 0, "dirt"), put(0, -1, 0, "air"), put(0, -2, 0, "mud"))
	g.Change(cell(0, -3, 0), blocks.UnseenID)
	q := path.Query{Start: here, Goals: []geom.Cell{cell(0, -2, 0)}, Hands: hands(0)}
	wants(t, path.Find(context.Background(), g.Freeze(), q), path.Found)
}

// It has just started in a cave and has seen nothing else. It goes up, and from there it searches again.
func TestGoesUpWhenItKnowsNothingOutside(t *testing.T) {
	g := testworld.New(3, "")
	for x := -48; x < 48; x++ {
		for z := -48; z < 48; z++ {
			for y := -16; y < 48; y++ {
				g.Change(cell(x, y, z), blocks.UnseenID)
			}
		}
	}
	testworld.Fill(g, cell(-1, 0, -1), cell(3, 0, 3), "stone")
	testworld.Fill(g, cell(0, 1, 0), cell(2, 2, 2), "air")
	q := path.Query{Start: here, Out: 300, Hands: hands(0)}
	result := wants(t, path.Find(context.Background(), g.Freeze(), q), path.Found)
	if end := result.Way[len(result.Way)-1]; end.Y != here.Y+8 || result.Reached.Len() > 200 {
		t.Error(result.Way, result.Reached.Len())
	}
	testworld.Fill(g, cell(-48, 5, -48), cell(47, 47, 47), "air") // the open sky, it has not seen what is under that
	result = wants(t, path.Find(context.Background(), g.Freeze(), q), path.Found)
	if end := result.Way[len(result.Way)-1]; end.Y != 5 {
		t.Error(result.Way)
	}
	q.Hands = &path.Hands{Dig: mayNotDig, Rock: 20}
	wants(t, path.Find(context.Background(), g.Freeze(), q), path.GaveUp)
}

// Nobody sees what is under mud or a path, and the bot stands on it all the same. What is under a whole block it does not
// ask either, but it has to have seen the block.
func TestStandsOnLowGroundThatHidesWhatIsUnderIt(t *testing.T) {
	for name, y := range map[string]int{"mud": 0, "dirt_path": 0, "stone": 1} {
		g := ground(1, fill(-16, 0, -16, 15, 0, 15, name))
		for x := -16; x < 16; x++ {
			for z := -16; z < 16; z++ {
				g.Change(cell(x, -1, z), blocks.UnseenID)
			}
		}
		q := path.Query{Start: cell(0, y, 0), Goals: []geom.Cell{cell(5, y, 3)}}
		wants(t, path.Find(context.Background(), g.Freeze(), q), path.Found)
		g.Change(cell(5, 0, 3), blocks.UnseenID)
		wants(t, path.Find(context.Background(), g.Freeze(), q), path.NoWay)
	}
}

// With hands that may not do anything it is a search like the others.
func TestHandsThatMayDoNothing(t *testing.T) {
	bound := &path.Hands{Dig: mayNotDig, Rock: 20}
	for seed := range uint64(6) {
		r := rand.New(rand.NewPCG(seed, 1))
		g := rough(r)
		space, places := path.NewSpace(&g.View), []geom.Cell{}
		for x := -20; x < 20; x++ {
			for z := -20; z < 20; z++ {
				for y := -4; y < 8; y++ {
					if space.At(cell(x, y, z)).IsReachable() {
						places = append(places, cell(x, y, z))
					}
				}
			}
		}
		view := g.Freeze()
		for n := range 12 {
			q := randomQuery(r, g, places)
			if q.MaxCells = path.UsualCells; q.Return == path.ByAnyWay {
				q.Return = path.Anyhow
			}
			plain := path.Find(context.Background(), view, q)
			q.Hands = bound
			result := path.Find(context.Background(), view, q)
			if (result.Outcome == path.Found) != (plain.Outcome == path.Found) || math.Abs(result.Cost-plain.Cost) > 1e-6 || result.Work != nil {
				t.Errorf("seed %d, query %d: %v %v instead of %v %v", seed, n, result.Outcome, result.Cost, plain.Outcome, plain.Cost)
			}
		}
	}
}

// ---- the check on the way

func TestCheckSeesWhatHasChanged(t *testing.T) {
	build := func() *grid.Grid { return tube(fill(2, 1, 0, 4, 2, 0, "dirt")) }
	q := path.Query{Start: here, Goals: []geom.Cell{there}, Hands: hands(0)}
	result := wants(t, path.Find(context.Background(), build().Freeze(), q), path.Found)
	if len(result.Work) != 3 {
		t.Fatal(result.Way, result.Work)
	}
	for _, c := range []struct {
		name  string
		x, y  int
		block string
		want  int
	}{
		{"nothing", 3, 5, "air", 7}, {"a block has gone", 3, 2, "air", 7}, {"somebody has put another one there", 3, 1, "obsidian", 3},
		{"gravel has come down on it", 4, 3, "gravel", 4}, {"water behind it", 5, 2, "water", 4}, {"the floor has gone", 5, 0, "lava", 5},
		{"a wall where nothing was to dig", 5, 1, "oak_fence", 5}, {"behind the bot", 0, 1, "obsidian", 7},
	} {
		g := build()
		testworld.Put(g, cell(c.x, c.y, 0), c.block)
		from := 1
		if c.name == "behind the bot" {
			from = 2
		}
		if k := path.Check(&g.View, q.Hands, result.Way, result.Work, from, path.Anyhow); k != c.want {
			t.Errorf("%s: step %d and not %d of %v", c.name, k, c.want, result.Way)
		}
	}
}

// What it digs at the end is the floor of a step before that.
func TestCheckKeepsTheWayBack(t *testing.T) {
	g := tube(put(1, 0, 0, "dirt"), fill(1, -4, 0, 1, -1, 0, "air"))
	way, work := []geom.Cell{here, cell(1, 1, 0), cell(2, 1, 0), cell(3, 1, 0)}, []path.Work{{At: 3, Dig: []geom.Cell{cell(1, 0, 0)}}}
	for how, want := range map[path.Return]int{path.Anyhow: 4, path.ByEachStep: 3} {
		if k := path.Check(&g.View, hands(0), way, work, 1, how); k != want {
			t.Errorf("return %d: step %d and not %d", how, k, want)
		}
	}
}

// Water in the cell of the head lifts the bot off the ground, so it does not dig there.
func TestDoesNotDigWhereWaterLiftsIt(t *testing.T) {
	for name, want := range map[string]path.Outcome{"air": path.Found, "water": path.GaveUp} {
		g := tube(put(0, 2, 0, name), put(1, 1, 0, "dirt"), put(1, 2, 0, "dirt"))
		wants(t, path.Find(context.Background(), g.Freeze(), path.Query{Start: here, Goals: []geom.Cell{cell(2, 1, 0)},
			Hands: &path.Hands{Rock: 20, Dig: func(view *grid.View, c geom.Cell, _ path.Stance) float64 {
				if view.At(c).Name == "dirt" { // with water beside it or not
					return 20
				}
				return math.Inf(1)
			}}}), want)
	}
}

func BenchmarkOut(b *testing.B) {
	for _, name := range []string{"in a treetop", "in a large pit", "in a cave 20 deep"} {
		b.Run(name, func(b *testing.B) {
			c, cells := countries()[name], 0
			view := c.g.Freeze()
			for b.Loop() {
				cells += path.Find(context.Background(), view, path.Query{Start: c.start, Out: 1000, Hands: hands(0)}).Reached.Len()
			}
			b.ReportMetric(float64(cells)/float64(b.N), "cells")
		})
	}
}

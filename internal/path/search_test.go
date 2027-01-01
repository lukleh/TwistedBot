package path_test

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

func find(g *grid.Grid, start, goal geom.Cell) path.Result {
	return path.Find(context.Background(), &g.View, path.Query{Start: start, Goals: []geom.Cell{goal}})
}

var here, there = cell(0, 1, 0), cell(6, 1, 0) // the ends of the corridor

func wants(t *testing.T, result path.Result, outcome path.Outcome) path.Result {
	t.Helper()
	if result.Outcome != outcome || (outcome == path.Found) != (result.Way != nil) {
		t.Fatalf("%v %v instead of %v", result.Outcome, result.Way, outcome)
	}
	return result
}

func wantsWay(t *testing.T, g *grid.Grid, start, goal geom.Cell, isThere bool) {
	t.Helper()
	outcome := path.NoWay
	if isThere {
		outcome = path.Found
	}
	wants(t, find(g, start, goal), outcome)
}

// ---- what is in the way

func TestGoesStraightAndAroundAWall(t *testing.T) {
	var straight []geom.Cell
	for x := range 7 {
		straight = append(straight, cell(x, 1, 0))
	}
	if way := find(corridor(), here, there).Way; !slices.Equal(way, straight) {
		t.Error(way)
	}
	way := find(ground(2, fill(3, 1, -3, 3, 3, 1, "stone")), here, there).Way
	if len(way) != 7 || !slices.Contains(way, cell(3, 1, 2)) {
		t.Error(way)
	}
}

func TestWhatStopsTheBot(t *testing.T) {
	for _, c := range []struct {
		block   string
		height  int
		isThere bool
	}{
		{"stone", 3, false}, {"oak_fence", 1, false}, {"cobblestone_wall", 1, false}, {"lava", 1, false}, {"fire", 1, false},
		{"cactus", 1, false}, {"cobweb", 2, false}, {"sweet_berry_bush", 1, false}, {"powder_snow", 1, false},
		{"glass_pane", 2, false}, {"oak_fence_gate[open=false,facing=east]", 1, false}, {"iron_door[open=false,facing=east]", 2, false},
		{"campfire", 1, false}, {"nether_portal", 2, false},
		// the bot would slip from the top of these when it jumps there, or it is not where its shape says
		{"brewing_stand", 1, false}, {"lightning_rod[facing=up]", 1, false}, {"sulfur_spike", 1, false},
		{"lava_cauldron", 1, false},
		{"stone", 1, true}, {"stone_slab[type=bottom]", 1, true}, {"oak_stairs", 1, true}, {"red_carpet", 1, true},
		{"short_grass", 1, true}, {"oak_sign", 1, true}, {"torch", 1, true}, {"water[level=0]", 1, true}, {"rail", 1, true},
		{"oak_fence_gate[open=true,facing=east]", 1, true},
	} {
		t.Run(fmt.Sprint(c.block, c.height), func(t *testing.T) {
			wantsWay(t, corridor(fill(3, 1, 0, 3, c.height, 0, c.block)), here, there, c.isThere)
		})
	}
	door := corridor(put(3, 1, 0, "oak_door[half=lower,open=false,facing=east]"),
		put(3, 2, 0, "oak_door[half=upper,open=false,facing=east]"))
	wantsWay(t, door, here, there, true)
	for _, floor := range []string{"lava", "magma_block", "cactus"} { // too wide to be jumped over, with nothing below
		wantsWay(t, corridor(fill(2, 0, 0, 4, 0, 0, floor)), here, there, false)
	}
}

func TestHarmAtTheHead(t *testing.T) {
	for _, harm := range []string{"lava", "fire", "cobweb"} {
		down := corridor(fill(0, 1, 0, 2, 1, 0, "stone"), put(3, 3, 0, harm))
		wantsWay(t, down, cell(0, 2, 0), there, false)
		// jumping up, the head gets over three blocks
		up := corridor(fill(3, 1, 0, 7, 1, 0, "stone"), put(2, 4, 0, harm))
		wantsWay(t, up, here, cell(6, 2, 0), false)
		wantsWay(t, corridor(put(3, 3, 0, harm)), here, there, true) // walking under it is all right
	}
}

// A jump reaches 1.25; from honey only half as strong.
func TestStepUpFromGroundThatIsLower(t *testing.T) {
	for _, c := range []struct {
		floor, block string
		startY       int
		goalY        int
		isThere      bool
	}{
		{"farmland", "stone", 0, 2, true}, {"dirt_path", "stone", 0, 2, true}, {"soul_sand", "stone", 0, 2, true},
		{"honey_block", "stone", 0, 2, false}, {"honey_block", "stone_slab[type=bottom]", 0, 1, true},
		{"stone", "stone", 1, 2, true},
	} {
		g := corridor(fill(-1, 0, 0, 3, 0, 0, c.floor), fill(4, 0, 0, 7, 0, 0, "stone"), fill(4, 1, 0, 7, 1, 0, c.block))
		t.Run(c.floor+c.block, func(t *testing.T) { wantsWay(t, g, cell(0, c.startY, 0), cell(6, c.goalY, 0), c.isThere) })
	}
}

func TestLowCeiling(t *testing.T) {
	wantsWay(t, corridor(put(3, 3, 0, "stone")), here, there, true)
	wantsWay(t, corridor(put(3, 2, 0, "stone")), here, there, false)
	// there is no room to jump on the block
	wantsWay(t, corridor(put(3, 1, 0, "stone"), put(2, 3, 0, "stone")), here, there, false)
}

func TestFallsOnlyFromASafeHeight(t *testing.T) {
	for depth, isThere := range map[int]bool{3: true, 4: false} {
		g := ground(2, fill(1, 0, -32, 31, 0, 31, "air"), fill(1, -depth, -32, 31, -depth, 31, "stone"))
		wantsWay(t, g, here, cell(6, 1-depth, 0), isThere)
	}
}

func TestLadderBothWays(t *testing.T) {
	g := ground(2, fill(3, 1, -32, 31, 5, 31, "stone"), fill(2, 1, 0, 2, 5, 0, "ladder[facing=west]"))
	top := cell(5, 6, 0)
	if way := find(g, here, top).Way; !slices.Contains(way, cell(2, 5, 0)) {
		t.Error(way)
	}
	wantsWay(t, g, top, here, true)
	testworld.Fill(g, cell(2, 1, 0), cell(2, 5, 0), "air")
	wantsWay(t, g, here, top, false)
}

// Between two vines that touch only at a corner there is nothing to hold on to.
func TestDoesNotGoFromVineToVineOverACorner(t *testing.T) {
	g := ground(2, fill(1, 1, 0, 1, 9, 0, "vine[north=true]"), fill(2, 1, 1, 2, 9, 1, "vine[north=true]"))
	space := path.NewSpace(&g.View)
	if why := space.WhyNot(space.At(cell(1, 5, 0)), space.At(cell(2, 5, 1))); why != path.NothingToHold {
		t.Errorf("over the corner: %v", why)
	}
	testworld.Fill(g, cell(2, 1, 0), cell(2, 9, 0), "vine[north=true]")
	space = path.NewSpace(&g.View)
	if !space.CanGo(space.At(cell(1, 5, 0)), space.At(cell(2, 5, 0))) || !space.CanGo(space.At(cell(2, 5, 0)), space.At(cell(2, 5, 1))) {
		t.Error("not one after the other")
	}
}

func TestCornersAreNotCut(t *testing.T) {
	way := find(ground(2, fill(1, 1, 0, 1, 2, 0, "stone")), here, cell(1, 1, 1)).Way
	if !slices.Equal(way, []geom.Cell{here, cell(0, 1, 1), cell(1, 1, 1)}) {
		t.Error(way)
	}
}

func TestDoesNotLeaveWhatIsLoaded(t *testing.T) {
	wantsWay(t, ground(2), here, cell(40, 1, 0), false)
}

// ---- what it would rather not do

func count(g *grid.Grid, way []geom.Cell, is func(from, to *path.Place) bool) (count int) {
	space := path.NewSpace(&g.View)
	for i := 1; i < len(way); i++ {
		if is(space.At(way[i-1]), space.At(way[i])) {
			count++
		}
	}
	return count
}

// Down a block the bot spoils a field. It takes a way around that is up to 20 blocks longer.
func TestGoesAroundToAField(t *testing.T) {
	for _, c := range []struct {
		entrance int // where it can go down beside the field
		falls    int
	}{{4, 0}, {30, 1}} {
		g := ground(3, fill(1, 0, -40, 9, 0, 40, "farmland"), fill(-4, 1, -40, 0, 1, 40, "stone"),
			put(1, 0, c.entrance, "stone"), fill(10, 1, -40, 10, 4, 40, "stone"), fill(-5, 1, -40, -5, 4, 40, "stone"),
			fill(-4, 1, -41, 9, 4, -41, "stone"), fill(-4, 1, 41, 9, 4, 41, "stone"))
		way := wants(t, find(g, cell(-1, 2, 0), cell(4, 0, 0)), path.Found).Way
		if falls := count(g, way, path.SpoilsFarmland); falls != c.falls {
			t.Errorf("entrance at %d: %d falls", c.entrance, falls)
		}
	}
}

func TestGoesAroundALakeUnlessItIsNarrow(t *testing.T) {
	inWater := func(_, to *path.Place) bool { return to.Block.IsWater }
	for _, c := range []struct {
		lakes []part
		swims int
	}{
		{[]part{fill(3, 0, -6, 8, 0, 6, "water")}, 0},
		{[]part{fill(3, 0, -32, 6, 0, 31, "water")}, 4}, // to the edge of what it knows
		{[]part{fill(3, 0, -32, 8, 0, 3, "water"), fill(5, 0, 4, 5, 0, 31, "water")}, 1},
	} {
		g := ground(2, c.lakes...)
		if swims := count(g, wants(t, find(g, here, cell(12, 1, 0)), path.Found).Way, inWater); swims != c.swims {
			t.Errorf("%v: it swims %d cells", c.lakes, swims)
		}
	}
}

func TestPriceAndAvoid(t *testing.T) {
	g := corridor()
	q := path.Query{Start: here, Goals: []geom.Cell{there}, Avoid: []path.Step{{From: cell(2, 1, 0), To: cell(3, 1, 0)}}}
	wants(t, path.Find(context.Background(), &g.View, q), path.NoWay)
	q.Avoid = []path.Step{{From: cell(3, 1, 0), To: cell(2, 1, 0)}} // only the other direction
	wants(t, path.Find(context.Background(), &g.View, q), path.Found)

	// a mob beside the straight way: at a price it goes around, and when it is forbidden it does not go at all
	open, mob := ground(2), geom.Vec{X: 3.5, Y: 1, Z: 0.5}
	near := func(p *path.Place) bool { return p.Middle().Distance(mob) < 3 }
	q = path.Query{Start: here, Goals: []geom.Cell{there}, Price: func(_, to *path.Place) float64 {
		if near(to) {
			return 10
		}
		return 0
	}}
	way := wants(t, path.Find(context.Background(), &open.View, q), path.Found).Way
	if passes := count(open, way, func(_, to *path.Place) bool { return near(to) }); passes != 0 {
		t.Error("it goes past the mob:", way)
	}
	q.Price = func(_, to *path.Place) float64 {
		if near(to) {
			return math.Inf(1)
		}
		return 0
	}
	wants(t, path.Find(context.Background(), &open.View, q), path.Found)
	wants(t, path.Find(context.Background(), &g.View, q), path.NoWay) // in the corridor
}

func TestAmong(t *testing.T) {
	g, detour := ground(2), []geom.Cell{cell(1, 1, 1), cell(2, 1, 2), cell(3, 1, 2), cell(4, 1, 1), cell(5, 1, 0)}
	q := path.Query{Start: here, Goals: []geom.Cell{cell(5, 1, 0)}, Among: detour}
	if way := wants(t, path.Find(context.Background(), &g.View, q), path.Found).Way; !slices.Equal(way[1:], detour) {
		t.Error(way)
	}
	q.Among = slices.Delete(slices.Clone(detour), 2, 3)
	wants(t, path.Find(context.Background(), &g.View, q), path.NoWay)
	q.Among = []geom.Cell{}
	wants(t, path.Find(context.Background(), &g.View, q), path.NoWay)
	q.Goals = []geom.Cell{here} // it is there already, and nobody has to say that it may be
	wants(t, path.Find(context.Background(), &g.View, q), path.Found)
}

// The only way is the step from the start, which is not among them, down to a field. It costs more than all the others,
// so the search looks from the goal before it goes there.
func TestAmongWithAGoalBesideTheStart(t *testing.T) {
	g := ground(2, put(0, 1, 0, "stone"), put(1, 0, 0, "farmland"))
	q := path.Query{Start: cell(0, 2, 0), Goals: []geom.Cell{cell(1, 0, 0)}, Among: []geom.Cell{cell(1, 0, 0)}}
	for x := -20; x < 0; x++ {
		for z := -10; z < 10; z++ {
			q.Among = append(q.Among, cell(x, 1, z))
		}
	}
	wants(t, path.Find(context.Background(), &g.View, q), path.Found)
}

func TestSeveralGoals(t *testing.T) {
	g := ground(2)
	q := path.Query{Start: here, Goals: []geom.Cell{cell(20, 1, 5), cell(0, 30, 0), cell(-5, 1, -3), cell(9, 1, 0)}}
	if way := wants(t, path.Find(context.Background(), &g.View, q), path.Found).Way; way[len(way)-1] != cell(-5, 1, -3) {
		t.Error(way)
	}
	q.Goals = append(q.Goals, here)
	if way := path.Find(context.Background(), &g.View, q).Way; !slices.Equal(way, []geom.Cell{here}) {
		t.Error("it is there already:", way)
	}
	q.Goals = nil
	wants(t, path.Find(context.Background(), &g.View, q), path.NoWay)
}

// ---- the way back

func TestReturn(t *testing.T) {
	rock := []part{fill(0, 1, 0, 4, 3, 4, "stone")}
	stairs := append(slices.Clone(rock), put(5, 1, 2, "stone"), put(5, 2, 3, "stone")) // beside each other
	top, down := cell(2, 4, 2), cell(10, 1, 2)
	for _, c := range []struct {
		name  string
		g     *grid.Grid
		kind  path.Return
		start geom.Cell
		want  path.Outcome
	}{
		{"a drop", ground(2, rock...), path.Anyhow, top, path.Found},
		{"no way up", ground(2, rock...), path.ByAnyWay, top, path.NoWay},
		{"a drop is no step to take back", ground(2, rock...), path.ByEachStep, top, path.NoWay},
		{"stairs", ground(2, stairs...), path.ByAnyWay, top, path.Found},
		{"by the stairs both ways", ground(2, stairs...), path.ByEachStep, top, path.Found},
	} {
		t.Run(c.name, func(t *testing.T) {
			q := path.Query{Start: c.start, Goals: []geom.Cell{down}, Return: c.kind}
			result := wants(t, path.Find(context.Background(), &c.g.View, q), c.want)
			if c.want != path.Found || c.kind == path.Anyhow {
				return
			}
			back := result.Back
			if back[0] != down || back[len(back)-1] != top {
				t.Fatal(back)
			}
			if steps := count(c.g, back, path.NewSpace(&c.g.View).CanGo); steps != len(back)-1 {
				t.Error("the bot cannot go back like that:", back)
			}
			if isSame := slices.Equal(back, reversed(result.Way)); c.kind == path.ByEachStep && !isSame {
				t.Error(back)
			}
		})
	}
	g := ground(2, stairs...)
	drop := find(g, top, cell(2, 1, -2)).Way
	if back, outcome := path.WayBack(context.Background(), &g.View, drop, nil); outcome != path.Found ||
		slices.Equal(back, reversed(drop)) || !slices.Contains(back, cell(5, 2, 2)) {
		t.Error(outcome, back)
	}
}

func TestWayBackAvoidsAStep(t *testing.T) {
	g, way := ground(2), []geom.Cell{here, cell(1, 1, 0), cell(2, 1, 0)}
	if back, _ := path.WayBack(context.Background(), &g.View, way, nil); !slices.Equal(back, reversed(way)) {
		t.Error(back)
	}
	avoid := []path.Step{{From: cell(1, 1, 0), To: here}}
	back, outcome := path.WayBack(context.Background(), &g.View, way, avoid)
	if outcome != path.Found || slices.Contains(back, cell(1, 1, 0)) || back[len(back)-1] != here {
		t.Error(outcome, back)
	}
}

// Shorten leaves nothing of the way when the bot is there already.
func TestWayBackOfNoWay(t *testing.T) {
	if back, outcome := path.WayBack(context.Background(), &ground(1).View, nil, nil); outcome != path.Found || len(back) > 0 {
		t.Error(outcome, back)
	}
}

func reversed(way []geom.Cell) []geom.Cell {
	way = slices.Clone(way)
	slices.Reverse(way)
	return way
}

// Many goals are down in a pit, which is the nearest. It costs one more search and not one for each.
func TestLeavesAllGoalsWithoutAWayBackAtOnce(t *testing.T) {
	g := ground(3, fill(4, -2, -6, 16, 0, 6, "air"))
	testworld.Fill(g, cell(4, -3, -6), cell(16, -3, 6), "stone")
	var goals []geom.Cell
	for x := 4; x <= 16; x++ {
		for z := -6; z <= 6; z++ {
			goals = append(goals, cell(x, -2, z))
		}
	}
	calls := 0
	q := path.Query{Start: here, Goals: goals, Return: path.ByAnyWay, MaxCells: 6000,
		Price: func(_, _ *path.Place) float64 { calls++; return 0 }}
	wants(t, path.Find(context.Background(), &g.View, q), path.NoWay)
	q.Goals = append(q.Goals, cell(-15, 1, 0))
	if way := wants(t, path.Find(context.Background(), &g.View, q), path.Found).Way; way[len(way)-1] != cell(-15, 1, 0) {
		t.Error(way)
	}
	q.MaxCells = 60 // it gets to the pit, but does not know whether it could come back
	wants(t, path.Find(context.Background(), &g.View, q), path.GaveUp)
	q.Goals = goals[:1]
	wants(t, path.Find(context.Background(), &g.View, q), path.GaveUp)
}

// ---- no way, or not found

func TestKnowsWhetherItHasSeenAll(t *testing.T) {
	g, up := corridor(fill(7, 1, 0, 7, 3, 0, "stone")), cell(0, 2, 0) // eight cells, and a goal in the air
	q := path.Query{Start: here, Goals: []geom.Cell{up}, NeedsAll: true, MaxCells: 8}
	if result := wants(t, path.Find(context.Background(), &g.View, q), path.NoWay); !result.Reached.IsWhole ||
		result.Reached.Len() != 8 {
		t.Error(result.Reached.Cells())
	}
	q.MaxCells = 7
	if result := wants(t, path.Find(context.Background(), &g.View, q), path.GaveUp); result.Reached.IsWhole {
		t.Error("it has not seen all")
	}
}

// A log lay on a branch, three blocks from the bot. The search for a way there took more than a minute, in the dark among
// monsters. The same holds for caves and for a bot that is in a small place itself.
func TestSoonKnowsThatThereIsNoWay(t *testing.T) {
	for name, c := range map[string]struct {
		g           *grid.Grid
		start, goal geom.Cell
	}{
		"up to a branch": {ground(6, fill(2, 4, 0, 4, 4, 0, "stone")), here, cell(3, 5, 0)},
		"into a cave": {ground(6, fill(-30, -12, -30, 30, 0, 30, "stone"), fill(5, -8, 5, 15, -6, 15, "air")), here,
			cell(9, -8, 9)},
		"out of a hole": {ground(6, fill(-5, -9, -5, 5, -1, 5, "stone"), fill(0, -4, 0, 1, 0, 1, "air")), cell(0, -4, 0),
			cell(20, 1, 0)},
		"to where nobody can stand": {ground(6), here, cell(20, 9, 20)},
	} {
		t.Run(name, func(t *testing.T) {
			q := path.Query{Start: c.start, Goals: []geom.Cell{c.goal}}
			result := wants(t, path.Find(context.Background(), &c.g.View, q), path.NoWay)
			if result.Reached.Len() > 400 {
				t.Error("it has looked at", result.Reached.Len())
			}
			q.NeedsAll = true
			whole := wants(t, path.Find(context.Background(), &c.g.View, q), path.NoWay).Reached
			if !whole.IsWhole || name != "out of a hole" && whole.Len() < 5000 || whole.Has(c.goal) || !whole.Has(c.start) {
				t.Error("not all that the bot can get to:", whole.IsWhole, whole.Len())
			}
		})
	}
}

// The same when it is the query that leaves no way to the goal, and not the ground.
func TestSoonKnowsThatTheWayIsForbidden(t *testing.T) {
	g, goal := ground(6), cell(30, 1, 0)
	near := func(c geom.Cell) bool { return c != goal && c.Distance(goal) < 3 }
	q := path.Query{Start: here, Goals: []geom.Cell{goal}, Price: func(_, to *path.Place) float64 {
		if near(to.Cell) {
			return math.Inf(1)
		}
		return 0
	}}
	among := path.Query{Start: here, Goals: q.Goals}
	for x := -90; x < 90; x++ {
		for z := -90; z < 90; z++ {
			if c := cell(x, 1, z); !near(c) {
				among.Among = append(among.Among, c)
			}
		}
	}
	for _, q := range []path.Query{q, among} {
		if result := wants(t, path.Find(context.Background(), &g.View, q), path.NoWay); result.Reached.Len() > 400 {
			t.Error("it has looked at", result.Reached.Len())
		}
	}
}

// The look from the goal must not stop these.
func TestGoalThatOnlyALongWayLeadsTo(t *testing.T) {
	wall := ground(4, fill(3, 1, -40, 3, 3, 40, "stone"))
	if way := wants(t, find(wall, here, there), path.Found).Way; len(way) < 80 {
		t.Error(len(way))
	}
	pit := ground(4, fill(20, 1, -5, 30, 4, 5, "stone"), fill(21, 1, -4, 29, 4, 4, "air"), fill(30, 1, 0, 30, 2, 0, "air"))
	wantsWay(t, pit, here, cell(25, 1, 0), true)
	var steps []part
	for i := range 12 {
		steps = append(steps, fill(10+i, 1, 0, 10+i, 1+i, 0, "stone"))
	}
	wantsWay(t, ground(4, steps...), here, cell(21, 13, 0), true)
}

// The goal is on the same rock, behind a wall. From there it does not take long to see all that leads to it, while the
// search is still on the plain below, which is nearer to the goal and from where no way leads up.
func TestFewCellsThatLeadToTheGoalAreNotNoWay(t *testing.T) {
	g := ground(4, fill(6, 1, 0, 12, 3, 30, "stone"), fill(9, 4, 0, 9, 7, 29, "stone"))
	result := wants(t, find(g, cell(8, 4, 0), cell(10, 4, 0)), path.Found)
	if len(result.Way) < 60 || result.Reached.Len() < 1000 {
		t.Error("this shows nothing:", len(result.Way), result.Reached.Len())
	}
}

func TestFlood(t *testing.T) {
	g := ground(2, fill(-3, 1, -3, 3, 3, -3, "stone"), fill(-3, 1, 3, 3, 3, 3, "stone"), fill(-3, 1, -3, -3, 3, 3, "stone"),
		fill(3, 1, -3, 3, 3, 3, "stone"))
	room := path.Flood(context.Background(), &g.View, path.Query{Start: here})
	if !room.IsWhole || room.Len() != 25 || room.Has(cell(5, 1, 0)) || room.WayTo(cell(5, 1, 0)) != nil {
		t.Error(room.IsWhole, room.Cells())
	}
	last := 0.0
	for place, cost := range room.All() {
		dx, dz := math.Abs(float64(place.Cell.X)), math.Abs(float64(place.Cell.Z))
		if want := max(dx, dz) + (math.Sqrt2-1)*min(dx, dz); math.Abs(cost-want) > 1e-9 || cost < last {
			t.Errorf("%v costs %v and not %v, after %v", place.Cell, cost, want, last)
		}
		last = cost
		if way := room.WayTo(place.Cell); way[0] != here || way[len(way)-1] != place.Cell {
			t.Error(way)
		}
	}
	part := path.Flood(context.Background(), &g.View, path.Query{Start: cell(10, 1, 0), MaxCells: 100})
	if part.IsWhole || part.Len() != 100 {
		t.Error(part.IsWhole, part.Len())
	}
	// for exploring: not down from where the bot cannot jump up again
	rock := ground(2, fill(0, 1, 0, 4, 3, 4, "stone"))
	top := path.Flood(context.Background(), &rock.View, path.Query{Start: cell(2, 4, 2), Return: path.ByEachStep})
	if !top.IsWhole || top.Len() != 25 {
		t.Error(top.Cells())
	}
}

// ---- against a plain search

// rough has rocks with flat tops, holes, roofs, water and some other blocks.
func rough(r *rand.Rand) *grid.Grid {
	g := ground(2, fill(-20, -6, -20, 20, 0, 20, "stone"))
	size := func() int { return r.IntN(6) }
	at := func() int { return r.IntN(38) - 20 }
	for range 60 {
		x, z := at(), at()
		testworld.Fill(g, cell(x, 1, z), cell(x+size(), []int{1, 1, 2, 3, 4}[r.IntN(5)], z+size()), "stone")
	}
	for range 14 {
		x, z, depth := at(), at(), 1+r.IntN(5)
		testworld.Fill(g, cell(x, 1-depth, z), cell(x+size(), 0, z+size()), []string{"air", "air", "water"}[r.IntN(3)])
	}
	for range 6 {
		x, z := at(), at()
		testworld.Fill(g, cell(x, 5, z), cell(x+6, 5, z+6), "stone")
	}
	for range 80 {
		block := []string{"oak_fence", "ladder", "cactus", "farmland", "lava", "oak_slab"}[r.IntN(6)]
		testworld.Put(g, cell(at(), r.IntN(4), at()), block)
	}
	return g
}

// simple goes through the steps until nothing gets cheaper, without any order. It takes the prices from the text of
// the constants.
func simple(g *grid.Grid, q path.Query) map[geom.Cell]float64 {
	space, costs := path.NewSpaceFrom(&g.View, q.Start), map[geom.Cell]float64{q.Start: 0}
	among, avoid := map[geom.Cell]bool{}, map[path.Step]bool{}
	for _, c := range q.Among {
		among[c] = true
	}
	for _, step := range q.Avoid {
		avoid[step] = true
	}
	for left := []geom.Cell{q.Start}; len(left) > 0; {
		c := left[0]
		left = left[1:]
		from := space.At(c)
		for _, to := range space.Next(from) {
			if q.Return == path.ByEachStep && !space.CanGo(to, from) || q.Among != nil && !among[to.Cell] ||
				avoid[path.Step{From: c, To: to.Cell}] {
				continue
			}
			cost := costs[c] + math.Hypot(float64(c.X-to.Cell.X), float64(c.Z-to.Cell.Z))
			if to.Cell.Y > c.Y {
				cost += 0.5
			} else if to.Cell.Y < c.Y {
				cost += 0.3
			}
			if to.Block.IsWater {
				cost += 4
			}
			if to.Block.Name == "farmland" && from.FloorY-to.FloorY > 0.5 {
				cost += 20
			}
			if q.Price != nil {
				cost += q.Price(from, to)
			}
			if old, ok := costs[to.Cell]; !math.IsInf(cost, 1) && (!ok || cost < old-1e-9) {
				costs[to.Cell] = cost
				left = append(left, to.Cell)
			}
		}
	}
	return costs
}

// randomQuery has some of all that a query can ask for.
func randomQuery(r *rand.Rand, g *grid.Grid, places []geom.Cell) path.Query {
	some := func() geom.Cell { return places[r.IntN(len(places))] }
	q := path.Query{Start: some(), Return: path.Return(r.IntN(3)), NeedsAll: r.IntN(4) == 0}
	if r.IntN(4) == 0 { // then it may give up, but not say something wrong
		q.MaxCells = 1 + r.IntN(600)
	}
	for range 1 + r.IntN(3) {
		q.Goals = append(q.Goals, some())
	}
	if r.IntN(3) == 0 { // it can get to a third of them, and to a goal beside the start
		q.Among = []geom.Cell{}
		middle := some()
		for _, c := range places {
			if c != q.Start && c.Distance(middle) < 14 && r.IntN(12) > 0 {
				q.Among = append(q.Among, c)
			}
		}
		if len(q.Among) > 0 {
			q.Goals[0] = q.Among[r.IntN(len(q.Among))]
		}
	}
	space := path.NewSpaceFrom(&g.View, q.Start)
	for range r.IntN(3) * 100 {
		from := space.At(some())
		for _, to := range space.Next(from) {
			q.Avoid = append(q.Avoid, path.Step{From: from.Cell, To: to.Cell})
		}
	}
	if r.IntN(3) == 0 {
		mob, forbids := some(), r.IntN(2) == 0
		q.Price = func(from, to *path.Place) float64 {
			switch distance := to.Cell.Distance(mob); {
			case distance > 6 || distance >= from.Cell.Distance(mob):
				return 0
			case forbids:
				return math.Inf(1)
			default:
				return 2 * (6 - distance)
			}
		}
	}
	return q
}

func TestFindsTheBestWayOnRoughGround(t *testing.T) {
	seen := map[path.Outcome]int{}
	for seed := range uint64(8) {
		r := rand.New(rand.NewPCG(seed, 1))
		g := rough(r)
		space, places := path.NewSpace(&g.View), []geom.Cell{}
		for x := -20; x < 20; x++ {
			for y := -4; y < 8; y++ {
				for z := -20; z < 20; z++ {
					if space.At(cell(x, y, z)).IsReachable() {
						places = append(places, cell(x, y, z))
					}
				}
			}
		}
		view := g.Freeze()
		for n := range 12 {
			q := randomQuery(r, g, places)
			costs, best := simple(g, q), math.Inf(1)
			for _, goal := range q.Goals {
				cost, ok := costs[goal]
				if ok && q.Return == path.ByAnyWay {
					_, ok = simple(g, path.Query{Start: goal, Avoid: q.Avoid})[q.Start]
				}
				if ok {
					best = min(best, cost)
				}
			}
			result := path.Find(context.Background(), view, q)
			seen[result.Outcome]++
			if q.MaxCells > 0 && result.Reached.Len() > q.MaxCells {
				t.Errorf("seed %d, query %d: %d cells with a limit of %d", seed, n, result.Reached.Len(), q.MaxCells)
			}
			if q.MaxCells > 0 && result.Outcome == path.GaveUp {
				continue
			}
			if want := math.IsInf(best, 1); want != (result.Outcome == path.NoWay) || result.Outcome > path.NoWay {
				t.Errorf("seed %d, query %d: %v instead of a way of %v", seed, n, result.Outcome, best)
				continue
			} else if want {
				if q.NeedsAll && (!result.Reached.IsWhole || result.Reached.Len() != len(costs)) {
					t.Errorf("seed %d, query %d: %d cells instead of %d", seed, n, result.Reached.Len(), len(costs))
				}
				continue
			}
			if math.Abs(result.Cost-best) > 1e-6 {
				t.Errorf("seed %d, query %d: %v instead of %v", seed, n, result.Cost, best)
			}
			if steps := count(g, result.Way, space.CanGo); steps != len(result.Way)-1 {
				t.Errorf("seed %d, query %d: it cannot go %v", seed, n, result.Way)
			}
		}
	}
	if min(seen[path.Found], seen[path.NoWay], seen[path.GaveUp]) < 5 {
		t.Error("these show nothing:", seen)
	}
}

// ---- threads

// Many searches at the same time on one view, while the bot changes the world: each finds what one alone finds.
func TestSameWayEachTimeWhileTheWorldChanges(t *testing.T) {
	g := rough(rand.New(rand.NewPCG(3, 1)))
	testworld.Fill(g, cell(-20, 1, -20), cell(-18, 5, -18), "air")
	testworld.Fill(g, cell(-20, 0, -20), cell(-18, 0, -18), "stone")
	view := g.Freeze()
	q := path.Query{Start: cell(-19, 1, -19), Goals: []geom.Cell{cell(24, 1, 24), cell(25, 1, 24)}}
	alone := wants(t, path.Find(context.Background(), view, q), path.Found)
	var group sync.WaitGroup
	for range 4 {
		group.Go(func() {
			for range 5 {
				if again := path.Find(context.Background(), view, q); !slices.Equal(again.Way, alone.Way) {
					t.Error("another way:", again.Outcome, again.Way)
				}
			}
		})
	}
	for i := range 3000 {
		testworld.Put(g, cell(i%40-20, 1+i%3, i/40%40-20), []string{"stone", "air", "lava"}[i%3])
	}
	group.Wait()
}

func TestCancel(t *testing.T) {
	g := ground(10)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls, after := 0, 0
	q := path.Query{Start: here, Price: func(_, _ *path.Place) float64 {
		if calls++; calls == 20000 {
			cancel()
		}
		if ctx.Err() != nil {
			after++
		}
		return 0
	}}
	begin := time.Now()
	reached := path.Flood(ctx, g.Freeze(), q)
	if reached.IsWhole || calls < 20000 || after > 1000 { // a check comes after 64 cells, and each has 8 steps
		t.Error("it goes on:", reached.Len(), calls, after, time.Since(begin))
	}
	q = path.Query{Start: here, Goals: []geom.Cell{cell(100, 1, 0)}}
	wants(t, path.Find(ctx, g.Freeze(), q), path.Cancelled)
	q.Goals, q.Return = []geom.Cell{cell(30, 1, 0)}, path.ByAnyWay
	wants(t, path.Find(ctx, g.Freeze(), q), path.Cancelled)
}

func BenchmarkFlood(b *testing.B) {
	view := rough(rand.New(rand.NewPCG(1, 1))).Freeze()
	cells := 0
	for b.Loop() {
		cells += path.Flood(context.Background(), view, path.Query{Start: cell(25, 1, 25)}).Len()
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(cells), "ns/cell")
}

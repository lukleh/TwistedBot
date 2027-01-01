package physics

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// Expected numbers follow from the constants and formulas in the official server, see the names in brackets in the
// code, unless a test says something else.

var east = geom.Vec2{X: 1}

func near(a, b, tolerance float64) bool { return math.Abs(a-b) <= tolerance }

func allNear(a, b []float64, tolerance float64) bool {
	return slices.EqualFunc(a, b, func(x, y float64) bool { return near(x, y, tolerance) })
}

func standingAt(x, y, z float64) Body {
	b := New(geom.Vec{X: x, Y: y, Z: z})
	b.OnGround = true
	return b
}

// run gives the positions after each tick.
func run(view *grid.View, b *Body, ticks int, keys Keys) (out []geom.Vec) {
	for range ticks {
		b.Tick(view, keys)
		out = append(out, b.Position)
	}
	return out
}

func stepsX(start float64, positions []geom.Vec) (out []float64) {
	for _, p := range positions {
		out = append(out, p.X-start)
		start = p.X
	}
	return out
}

func stepsY(start float64, positions []geom.Vec) (out []float64) {
	for _, p := range positions {
		out = append(out, p.Y-start)
		start = p.Y
	}
	return out
}

func fill(g *grid.Grid, x0, y0, z0, x1, y1, z1 int, block string) {
	testworld.Fill(g, geom.Cell{X: x0, Y: y0, Z: z0}, geom.Cell{X: x1, Y: y1, Z: z1}, block)
}

func TestWalkingSpeed(t *testing.T) {
	for _, c := range []struct {
		ground string
		keys   Keys
		first  []float64
		last   float64
	}{
		{"stone", Keys{}, []float64{0.098, 0.151508, 0.180723}, 0.215859},
		{"stone", Keys{Sneak: true}, nil, 0.064758},
		{"stone", Keys{Sprint: true}, []float64{0.1274}, 0.280617}, // 1.3 times as much
		{"ice", Keys{}, []float64{0.022491}, 0.2079},
		{"soul_sand", Keys{}, nil, 0.125384},
	} {
		g := testworld.New(3, c.ground)
		b := standingAt(-40, 1, 0.5)
		run(&g.View, &b, 5, Keys{})
		c.keys.Direction = east
		moves := stepsX(-40, run(&g.View, &b, 250, c.keys))
		if !allNear(moves[:len(c.first)], c.first, 1e-6) || !near(moves[249], c.last, 1e-4) {
			t.Errorf("%s %+v: %v ... %v", c.ground, c.keys, moves[:3], moves[249])
		}
	}
}

func TestJump(t *testing.T) {
	g, b := testworld.Flat(), standingAt(0.5, 1, 0.5)
	run(&g.View, &b, 2, Keys{})
	var heights []float64
	for _, p := range run(&g.View, &b, 12, Keys{Jump: true}) {
		heights = append(heights, p.Y-1)
	}
	want := []float64{0.42, 0.7532, 1.001336, 1.166109, 1.249187, 1.252203, 1.176759, 1.024424, 0.796736, 0.495201,
		0.121297, 0}
	if !allNear(heights, want, 1e-6) || heights[11] != 0 || !b.OnGround {
		t.Errorf("%v", heights)
	}
}

func TestFall(t *testing.T) {
	g, b := testworld.New(2, ""), New(geom.Vec{X: 0.5, Z: 0.5})
	run(&g.View, &b, 600, Keys{})
	if !near(b.Velocity.Y, -3.92, 1e-3) {
		t.Errorf("the highest speed is %v", b.Velocity.Y)
	}
	g, b = testworld.Flat(), New(geom.Vec{X: 0.5, Y: 5.3, Z: 0.5})
	most := 0.0
	for range 40 {
		b.Tick(&g.View, Keys{})
		most = max(most, b.FallDistance)
	}
	if b.Position.Y != 1 || !b.OnGround || b.FallDistance != 0 {
		t.Errorf("landed at %v, on the ground: %v, has fallen %v", b.Position, b.OnGround, b.FallDistance)
	}
	if most <= 3 || most >= 4.3 {
		t.Errorf("the longest fall was %v", most)
	}
}

func TestStepsUp(t *testing.T) {
	for block, height := range map[string]float64{
		"stone_slab[type=bottom]": 1.5, "white_carpet": 1.0625, "oak_stairs[facing=east,half=bottom,shape=straight]": 2,
	} {
		g, b := testworld.Flat(), standingAt(0.5, 1, 0.5)
		testworld.Put(g, geom.Cell{X: 3, Y: 1}, block)
		highest := 0.0
		for _, p := range run(&g.View, &b, 25, Keys{Direction: east}) {
			highest = max(highest, p.Y)
		}
		if highest != height || b.Position.X <= 3.5 {
			t.Errorf("%s: at most %v, ends at %v", block, highest, b.Position)
		}
	}
}

func TestStopsAtWhatIsTooHigh(t *testing.T) {
	for _, c := range []struct {
		block string
		edge  float64
		jumps bool // over it
	}{{"stone", 3, true}, {"oak_fence[north=true,south=true,east=false,west=false]", 3.375, false}} {
		g, b := testworld.Flat(), standingAt(0.5, 1, 0.5)
		fill(g, 3, 1, -5, 3, 1, 5, c.block)
		run(&g.View, &b, 60, Keys{Direction: east})
		if !near(b.Position.X, c.edge-0.3, 1e-6) || !b.HitsWall {
			t.Errorf("%s: at %v, hits a wall: %v", c.block, b.Position, b.HitsWall)
		}
		run(&g.View, &b, 25, Keys{Direction: east, Jump: true})
		if (b.Position.X > 3.5) != c.jumps {
			t.Errorf("%s: at %v after a jump", c.block, b.Position)
		}
	}
}

func TestLadder(t *testing.T) {
	g, b := testworld.Flat(), standingAt(0.5, 1, 0.5)
	fill(g, 1, 1, 0, 1, 6, 0, "stone")
	fill(g, 0, 1, 0, 0, 6, 0, "ladder[facing=west]")
	if up := stepsY(1, run(&g.View, &b, 30, Keys{Direction: east})); !near(up[29], 0.1176, 1e-4) {
		t.Errorf("climbs %v in a tick", up[29])
	}
	if keys := b.Hold(&g.View); keys != (Keys{Sneak: true}) {
		t.Errorf("holds with %+v", keys)
	}
	held := run(&g.View, &b, 5, Keys{Sneak: true})
	if held[4].Y != held[3].Y {
		t.Errorf("does not hold: %v", held)
	}
	if down := stepsY(b.Position.Y, run(&g.View, &b, 5, Keys{})); !near(down[4], -0.15, 1e-6) {
		t.Errorf("goes down %v in a tick", down[4])
	}
}

// In its hut it jumped within a vine, held on right above the floor, and did not stand on it any more for an hour.
func TestStandsOnTheFloorWithinAVine(t *testing.T) {
	for _, feet := range []float64{1, 1.1, 1.5, 3} {
		g, b := testworld.Flat(), standingAt(0.5, feet, 0.5)
		fill(g, 1, 1, 0, 1, 6, 0, "stone")
		fill(g, 0, 1, 0, 0, 6, 0, "vine[east=true]")
		b.OnGround = false
		for range 20 {
			b.Tick(&g.View, b.Hold(&g.View))
		}
		if isNear := feet < 1.15; b.OnGround != isNear || !isNear && b.Position.Y < feet-0.2 {
			t.Errorf("from %v: at %v, on the ground: %v", feet, b.Position, b.OnGround)
		}
	}
}

func TestWater(t *testing.T) {
	g, b := testworld.New(2, ""), New(geom.Vec{X: 0.5, Z: 0.5})
	fill(g, -5, -10, -5, 5, 10, 5, "water[level=0]")
	down := stepsY(0, run(&g.View, &b, 60, Keys{}))
	if !allNear(down[:4], []float64{0, -0.005, -0.009, -0.0122}, 1e-6) || !near(down[59], -0.025, 1e-4) {
		t.Errorf("sinks %v ... %v", down[:4], down[59])
	}
	if keys := b.Hold(&g.View); keys != (Keys{Jump: true}) {
		t.Errorf("holds with %+v", keys)
	}
	if up := stepsY(b.Position.Y, run(&g.View, &b, 25, Keys{Jump: true})); !near(up[24], 0.175, 2e-3) {
		t.Errorf("rises %v in a tick", up[24])
	}
}

func TestCurrentPushes(t *testing.T) {
	g, b := testworld.Flat(), standingAt(0.5, 1, 1.5)
	for z := range 8 {
		testworld.Put(g, geom.Cell{Y: 1, Z: z}, "water[level="+string(rune('0'+z))+"]")
	}
	fill(g, -1, 1, -1, -1, 2, 9, "stone")
	fill(g, 1, 1, -1, 1, 2, 9, "stone")
	run(&g.View, &b, 20, Keys{})
	if b.Position.Z <= 2 || !near(b.Position.X, 0.5, 1e-6) {
		t.Errorf("at %v", b.Position)
	}
}

func TestCobwebSlowsDown(t *testing.T) {
	g, b := testworld.Flat(), standingAt(5.5, 1, 0.5)
	fill(g, 0, 1, 0, 30, 2, 0, "cobweb")
	run(&g.View, &b, 20, Keys{Direction: east})
	if way := b.Position.X - 5.5; way >= 0.6 || way < 0.2 {
		t.Errorf("walks %v blocks", way)
	}
}

// The columns are not exact at their edges, so they are not among the recordings. [BubbleColumnBlock.entityInside]
func TestBubbles(t *testing.T) {
	for drag, want := range map[string]float64{"false": 0.7, "true": -0.3} {
		g, b := testworld.New(2, ""), New(geom.Vec{X: 0.5, Z: 0.5})
		fill(g, -2, -16, -2, 2, 47, 2, "bubble_column[drag="+drag+"]")
		run(&g.View, &b, 40, Keys{})
		if b.Velocity.Y != want || b.FallDistance != 0 {
			t.Errorf("drag %s: velocity %v, has fallen %v", drag, b.Velocity, b.FallDistance)
		}
	}
}

// Each block acts once in a tick, also on who goes through it along two axes. [Entity.checkInsideBlocks]
func TestABlockActsOnceInATick(t *testing.T) {
	g := testworld.New(2, "")
	fill(g, -2, -16, -2, 2, 47, 2, "bubble_column[drag=false]")
	speed := func(sideways float64) float64 {
		b := New(geom.Vec{X: 0.5, Y: 0.5, Z: 0.5})
		b.Velocity = geom.Vec{X: sideways, Y: -0.1}
		b.Tick(&g.View, Keys{})
		return b.Velocity.Y
	}
	if straight, slanted := speed(0), speed(0.05); straight != slanted {
		t.Errorf("rises with %v, and with %v when it also goes aside", straight, slanted)
	}
}

// What is left of a movement at one block counts as nothing at the next one. [Shapes.collide]
func TestTheLastBitOfAMovement(t *testing.T) {
	stone := blocks.Of(testworld.State("stone"))
	wall := []obstacle{{geom.Cell{X: 1}, stone, stone.Collision}, {geom.Cell{X: 1, Y: 1}, stone, stone.Collision}}
	box := geom.PlayerBox(geom.Vec{X: 1 - geom.PlayerRadius - 5e-8, Z: 0.5})
	if d := slide(0, box, wall[:1], 0.1); d <= 0 || d >= epsilon {
		t.Errorf("moves by %v to a wall of one block", d)
	}
	if d := slide(0, box, wall, 0.1); d != 0 {
		t.Errorf("moves by %v to a wall of two blocks", d)
	}
}

func TestSneakingDoesNotFallFromTheEdge(t *testing.T) {
	g, b := testworld.New(2, ""), standingAt(0.5, 1, 0.5)
	testworld.Put(g, geom.Cell{}, "stone")
	run(&g.View, &b, 100, Keys{Direction: east, Sneak: true})
	if b.Position.Y != 1 || !b.OnGround || b.Position.X < 1 {
		t.Errorf("at %v", b.Position)
	}
	run(&g.View, &b, 20, Keys{Direction: east})
	if b.Position.Y >= 1 {
		t.Errorf("does not fall: %v", b.Position)
	}
}

func TestNothingStopsWhereTheServerHasSentNothing(t *testing.T) {
	b := New(geom.Vec{X: 0.5, Y: 1, Z: 0.5})
	run(&grid.New().View, &b, 5, Keys{Direction: east})
	if b.OnGround || b.Position.Y >= 1 {
		t.Errorf("at %v, on the ground: %v", b.Position, b.OnGround)
	}
}

// The packet of a velocity can have up to 1.7e10 [network.LpVec3], and that of a place any number.
func TestATickEndsWithAnyNumbers(t *testing.T) {
	ends := func(name string, do func()) {
		done := make(chan struct{})
		go func() { do(); close(done) }()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: the tick does not end", name)
		}
	}
	for _, size := range []float64{1e10, -1e10} {
		for _, keys := range []Keys{{}, {Sneak: true}} {
			ends(fmt.Sprintf("velocity %v with %+v", size, keys), func() {
				g, b := testworld.Flat(), standingAt(0.5, 1, 0.5)
				b.Velocity = geom.Vec{X: size, Y: size, Z: size}
				run(&g.View, &b, 3, keys)
			})
		}
		ends(fmt.Sprintf("height %v", 1e10*size), func() {
			g, b := testworld.Flat(), New(geom.Vec{X: 0.5, Y: 1e10 * size, Z: 0.5})
			b.Tick(&g.View, b.Hold(&g.View))
		})
	}
}

// Who stands on a fence steps on it and not on what is in the block above, where the feet are. A shelf mushroom would
// throw the body up. [Entity.getOnPos, Block.getBounceRestitution]
func TestAFenceCarriesWhoIsInTheBlockAbove(t *testing.T) {
	g, b := testworld.Flat(), New(geom.Vec{X: 0.5, Y: 4, Z: 0.2})
	testworld.Put(g, geom.Cell{Y: 1}, "oak_fence[north=false,south=false,east=false,west=false]")
	testworld.Put(g, geom.Cell{Y: 2}, "shelf_mushroom[facing=north]")
	for range 40 {
		b.Tick(&g.View, Keys{})
		if b.OnGround {
			break
		}
	}
	if b.Position.Y != 2.5 || b.Velocity.Y >= 0 {
		t.Errorf("at %v with the velocity %v", b.Position, b.Velocity)
	}
}

// The block that carries the body is where it was before the movement, when there is none after it. But not when none
// was found in the last tick either, as after a step over a slab. [Entity.checkSupportingBlock, onGroundNoBlocks]
func TestTheBlockBeforeTheEdgeCounts(t *testing.T) {
	for _, c := range []struct {
		overASlab bool
		ground    string
	}{{false, "blue_ice"}, {true, "air"}} {
		g, b := testworld.New(2, ""), standingAt(0.5, 1, 0.5)
		fill(g, 0, 0, 0, 3, 0, 0, "blue_ice")
		if c.overASlab {
			testworld.Put(g, geom.Cell{X: 1, Y: 1}, "stone_slab[type=bottom]")
			b.Velocity = geom.Vec{X: 3, Y: -0.1}
			b.Tick(&g.View, Keys{})
			if b.Position != (geom.Vec{X: 3.5, Y: 1.5, Z: 0.5}) || !b.OnGround {
				t.Fatalf("at %v after the slab", b.Position)
			}
		} else {
			b.Position = geom.Vec{X: 3.5, Y: 1.5, Z: 0.5}
		}
		b.Velocity = geom.Vec{X: 1.5, Y: -0.6}
		b.Tick(&g.View, Keys{})
		if b.Position != (geom.Vec{X: 5, Y: 1, Z: 0.5}) || !b.OnGround || b.Ground(&g.View).Name != c.ground {
			t.Errorf("over a slab: %v: at %v, on the ground: %v, on %s", c.overASlab, b.Position, b.OnGround,
				b.Ground(&g.View))
		}
	}
}

// [EntityDimensions.scale] Half of 1.8 and 0.6. It changes at the end of the next tick. [LivingEntity.tick]
func TestSizeFollowsTheAttribute(t *testing.T) {
	g, b := testworld.Flat(), standingAt(0.5, 1, 0.5)
	b.Attributes.set(t, "scale", 0.5)
	for _, want := range [][2]float64{{1.8, 0.3}, {0.9, 0.15}} {
		if box := b.Box(); !near(box.MaxY-1, want[0], 1e-6) || !near(box.MaxX-0.5, want[1], 1e-6) {
			t.Errorf("%v instead of %v", box, want)
		}
		b.Tick(&g.View, Keys{})
	}
	b.scale = 0.9
	if height := float64(float32(1.8) * float32(0.9)); b.Height() != height { // the official code has floats there
		t.Errorf("the height is %v instead of %v", b.Height(), height)
	}
	b.scale = 0.5
	if y := b.Eyes().Y; !near(y, 1.81, 1e-6) {
		t.Errorf("the eyes are at %v", y)
	}
}

// Eyes of a player [Avatar.POSES]: 1.62 standing, 1.27 crouching and 0.4 lying.
func TestPose(t *testing.T) {
	g, b := testworld.Flat(), standingAt(0.5, 1, 0.5)
	check := func(name string, pose Pose, eyes float64) {
		t.Helper()
		if b.Pose != pose || !near(b.Eyes().Y-1, eyes, 1e-6) {
			t.Errorf("%s: pose %v, eyes at %v", name, b.Pose, b.Eyes())
		}
	}
	check("new", Standing, 1.62)
	b.Tick(&g.View, Keys{Sneak: true})
	check("sneaking", Crouching, 1.27)
	testworld.Put(g, geom.Cell{Y: 2}, "stone_slab[type=top]")
	b.Tick(&g.View, Keys{})
	check("without room to stand up", Crouching, 1.27)
	testworld.Put(g, geom.Cell{Y: 2}, "stone")
	b.Tick(&g.View, Keys{})
	check("under a block", Lying, 0.4)
	testworld.Put(g, geom.Cell{Y: 2}, "air")
	b.Tick(&g.View, Keys{})
	check("free again", Standing, 1.62)
}

// [AttributeInstance.calculateValue] What is added comes first, then parts of the base, then parts of the total.
func TestAttributesFromTheServer(t *testing.T) {
	speed := Modifier{"minecraft:effect.speed", 0.2, AddMultipliedTotal}
	for _, c := range []struct {
		name      string
		base      float64
		modifiers []Modifier
		value     func(*Attributes) float64
		want      float64
	}{
		// the body adds the sprint itself
		{"movement_speed", 0.1, []Modifier{{"sprinting", 0.3, AddMultipliedTotal}, speed},
			func(a *Attributes) float64 { return a.MovementSpeed }, 0.12},
		{"mining_efficiency", 2, []Modifier{speed,
			{"a", 0.5, AddMultipliedBase}, {"b", 0.5, AddMultipliedBase}, {"c", 1, AddValue}},
			func(a *Attributes) float64 { return a.MiningEfficiency }, 7.2},
		{"gravity", 0.08, []Modifier{{"a", 5, AddValue}}, func(a *Attributes) float64 { return a.Gravity }, 1},
		{"scale", 0, nil, func(a *Attributes) float64 { return a.Scale }, 0.0625},
		{"step_height", math.NaN(), nil, func(a *Attributes) float64 { return a.StepHeight }, 0},
	} {
		a := DefaultAttributes()
		if !a.Update(c.name, c.base, c.modifiers) || !near(c.value(&a), c.want, 1e-12) {
			t.Errorf("%s is %v instead of %v", c.name, c.value(&a), c.want)
		}
	}
	a := DefaultAttributes()
	if a.Update("luck", 1, nil) || a != DefaultAttributes() {
		t.Error("something has changed with an attribute that the bot does not use")
	}
}

// A search or a skill goes ahead on a copy, in a world where it has changed something.
func TestACopyGoesAhead(t *testing.T) {
	g, b := testworld.Flat(), standingAt(0.5, 1, 0.5)
	run(&g.View, &b, 5, Keys{Direction: east, Jump: true})
	before, ahead := b, b
	view := g.Freeze()
	hole := view.With(map[geom.Cell]*blocks.State{{X: 1}: blocks.Air, {X: 2}: blocks.Air})
	foreseen := run(view, &ahead, 30, Keys{Direction: east, Sprint: true})
	if b != before {
		t.Fatalf("the body has changed: %+v", b)
	}
	testworld.Put(g, geom.Cell{X: 2, Y: 1}, "stone") // which the frozen world does not have
	again := b
	if !slices.Equal(foreseen, run(view, &again, 30, Keys{Direction: east, Sprint: true})) {
		t.Error("the same keys lead to another place")
	}
	if run(hole, &b, 30, Keys{Sneak: false}); b.Position.Y >= 1 {
		t.Errorf("stands in the air at %v", b.Position)
	}
}

func TestCanSprint(t *testing.T) {
	dry, wet := testworld.Flat(), testworld.Flat()
	fill(wet, -2, 1, -2, 2, 1, 2, "water[level=0]")
	ground, air := standingAt(0.5, 1, 0.5), New(geom.Vec{X: 0.5, Y: 3, Z: 0.5})
	running := air
	running.IsSprinting = true
	for _, c := range []struct {
		name string
		body Body
		g    *grid.Grid
		keys Keys
		food int
		want bool
	}{
		{"on the ground", ground, dry, Keys{Direction: east}, 7, true},
		{"hungry", ground, dry, Keys{Direction: east}, 6, false},
		{"jumping", ground, dry, Keys{Jump: true}, 20, false},
		{"leaping", ground, dry, Keys{Jump: true, Leap: true}, 20, true},
		{"sneaking", ground, dry, Keys{Sneak: true}, 20, false},
		{"in the air", air, dry, Keys{}, 20, false},
		{"over a hole in a run", running, dry, Keys{}, 20, true},
		{"in water", ground, wet, Keys{}, 20, false},
	} {
		if got := c.body.CanSprint(&c.g.View, c.keys, c.food); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	g, b := testworld.Flat(), ground
	b.Tick(&g.View, Keys{Direction: east, Sprint: true})
	if !b.IsSprinting {
		t.Error("does not know that it sprints")
	}
	if b.Tick(&g.View, Keys{Direction: east}); b.IsSprinting {
		t.Error("still sprints")
	}
}

// It gets to the place and stays there, also where it slides.
func TestSteersToAPlace(t *testing.T) {
	for _, ground := range []string{"stone", "blue_ice", "soul_sand"} {
		g, b := testworld.New(2, ground), standingAt(0.5, 1, 0.5)
		farthest := 0.0
		for range 200 {
			b.Tick(&g.View, Keys{Direction: b.SteerTo(&g.View, 4.5, -1.5, false)})
			farthest = max(farthest, b.Position.X)
		}
		if b.Position.Distance(geom.Vec{X: 4.5, Y: b.Position.Y, Z: -1.5}) > 0.02 || farthest > 4.6 {
			t.Errorf("%s: at %v, was at %v", ground, b.Position, farthest)
		}
	}
}

func TestHoldsOnIce(t *testing.T) {
	g := testworld.New(2, "blue_ice")
	slide := func(keys func(*Body) Keys) float64 {
		b := standingAt(0.5, 1, 0.5)
		b.Velocity.X = 0.2
		for range 60 {
			b.Tick(&g.View, keys(&b))
		}
		return b.Position.X - 0.5
	}
	held, free := slide(func(b *Body) Keys { return b.Hold(&g.View) }), slide(func(*Body) Keys { return Keys{} })
	if held > 1.2 || free < 2*held {
		t.Errorf("slides %v, and %v without keys", held, free)
	}
	stone, b := testworld.Flat(), standingAt(0.5, 1, 0.5)
	if keys := b.Hold(&stone.View); keys != (Keys{}) {
		t.Errorf("presses %+v on stone", keys)
	}
}

// On arm64 a product and a sum may become one operation that rounds only once, and gives another last digit than the
// official code. It would show only there and only in some numbers, so this looks at the machine code.
func TestNoFusedOperations(t *testing.T) {
	command := exec.Command("go", "build", "-gcflags=-S", ".", "../geom")
	command.Env = append(os.Environ(), "GOARCH=arm64", "CGO_ENABLED=0")
	code, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, code)
	}
	if !regexp.MustCompile(`\sFMULD\s`).Match(code) {
		t.Fatal("no machine code to look at")
	}
	for _, line := range regexp.MustCompile(`(?m)^.*\sFN?M(ADD|SUB)[SD]\s.*$`).FindAll(code, 10) {
		t.Errorf("%s", line)
	}
}

func BenchmarkTick(b *testing.B) {
	stairs := testworld.Flat()
	fill(stairs, 2, 1, -2, 2, 1, 2, "oak_stairs[facing=east,half=bottom,shape=straight]")
	water := testworld.Flat()
	fill(water, -5, 1, -5, 5, 4, 5, "water[level=0]")
	for _, c := range []struct {
		name  string
		g     *grid.Grid
		start geom.Vec
		keys  Keys
	}{
		{"walking", testworld.Flat(), geom.Vec{X: 0.5, Y: 1, Z: 0.5}, Keys{Direction: east}},
		{"stairs", stairs, geom.Vec{X: 1.5, Y: 1, Z: 0.5}, Keys{Direction: east}},
		{"sneaking", testworld.Flat(), geom.Vec{X: 0.5, Y: 1, Z: 0.5}, Keys{Direction: east, Sneak: true}},
		{"water", water, geom.Vec{X: 0.5, Y: 1, Z: 0.5}, Keys{Direction: east, Jump: true}},
	} {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			view := c.g.Freeze()
			body := standingAt(c.start.X, c.start.Y, c.start.Z)
			for i := 0; b.Loop(); i++ {
				if i%16 == 0 {
					body = standingAt(c.start.X, c.start.Y, c.start.Z)
				}
				body.Tick(view, c.keys)
			}
		})
	}
}

// Skills try their steps on what the bot has seen, so any block can be beside one that is not known.
func TestATickEndsBesideWhatIsNotKnown(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(1, 2))
	kinds := []int{0, blocks.UnseenID, blocks.UnseenID, testworld.State("water"), testworld.State("water[level=3]"),
		testworld.State("water[level=8]"), testworld.State("lava"), testworld.State("lava[level=4]")}
	for range 3000 {
		g := grid.New()
		g.Load(&grid.Chunk{MinY: 0, Sections: []*grid.Section{grid.SingleSection(blocks.UnseenID)}}) // and nothing around it
		for x := range 4 {
			for z := range 16 {
				for y := range 5 {
					id := kinds[r.IntN(len(kinds))]
					if r.IntN(4) == 0 {
						id = r.IntN(gamedata.StateCount)
					}
					g.Change(geom.Cell{X: x, Y: y, Z: z}, id)
				}
			}
		}
		b := New(geom.Vec{X: 3 * r.Float64(), Y: 1 + 2*r.Float64(), Z: 15 * r.Float64()})
		for range 10 {
			b.Tick(&g.View, Keys{Direction: geom.Vec2{X: 2*r.Float64() - 1, Z: 2*r.Float64() - 1}.Normalized(), Jump: r.IntN(2) == 0})
		}
	}
}

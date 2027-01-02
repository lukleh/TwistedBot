package skills

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// game is a server that lets the bot go everywhere and opens every door that it clicks on.
type game struct {
	*bot.Bot
	t      *testing.T
	clicks int
}

// start puts the bot in the cell of the world, with its commander far away in the air.
func start(t *testing.T, world *grid.Grid, cell geom.Cell) *game {
	g := &game{Bot: bot.New("Boss", Basics), t: t}
	g.Apply(protocol.Login{Entity: 1, Dimension: protocol.Dimension{Name: "overworld", MinY: -64}})
	g.Game = protocol.NewGame(func(name string, body []byte) {
		if name == "use_item_on" {
			r := wire.NewReader(body)
			r.VarInt()
			g.clicks++
			g.click(r.Position())
			g.Acknowledged++
		}
	}, func(event protocol.Event, err error) { t.Errorf("%T: %v", event, err) })
	g.Grid = world
	g.Apply(protocol.PlayerPosition{Position: middle(cell)})
	for range 30 { // what the bot waits after it has joined
		g.Tick()
	}
	return g
}

func (g *game) click(cell geom.Cell) {
	state := g.Grid.At(cell)
	is := map[string]string{"true": "false", "false": "true"}[state.Property("open")]
	if is == "" {
		return
	}
	if !isDoor(state) {
		testworld.Put(g.Grid, cell, state.With("open", is).String())
		return
	}
	if state.Property("half") == "upper" {
		cell.Y--
	}
	now := state.With("open", is)
	testworld.Put(g.Grid, cell, now.With("half", "lower").String())
	testworld.Put(g.Grid, cell.Offset(0, 1, 0), now.With("half", "upper").String())
}

const door = "oak_door[facing=south,half=lower,hinge=left,open=false,powered=false]"

func putDoor(world *grid.Grid, cell geom.Cell, facing string) {
	lower := strings.Replace(door, "facing=south", "facing="+facing, 1)
	testworld.Put(world, cell, lower)
	testworld.Put(world, cell.Offset(0, 1, 0), strings.Replace(lower, "lower", "upper", 1))
}

// tick gives a search on another thread the time that it has in the game, when the bot stands and waits for it.
func (g *game) tick() {
	before := g.Body.Position
	g.Tick()
	if g.Body.Position == before {
		time.Sleep(2 * time.Millisecond)
	}
}

// ends runs the order and returns how it has ended.
func (g *game) ends(order bot.Order, ticks int) bot.Outcome {
	g.t.Helper()
	g.Jobs.Give(order)
	before := len(g.Jobs.History())
	for range ticks {
		g.tick()
		for _, outcome := range g.Jobs.History()[before:] {
			if outcome.Skill == order.Skill {
				return outcome
			}
		}
	}
	g.t.Fatalf("it is still at %v", g.Body.Position)
	return bot.Outcome{}
}

func trip(to ...geom.Cell) bot.Order {
	return bot.Order{Skill: "trip", Title: "trip", Run: func(j *bot.Job) { (&Trip{Goals: to}).Go(j) }}
}

func (g *game) wantsAt(cell geom.Cell) {
	g.t.Helper()
	if here := standsOn(g.Bot); here != (spot{cell, true}) {
		g.t.Errorf("it is at %v and not in %v", g.Body.Position, cell)
	}
}

// ground is the cell on the floor of the flat world.
func ground(world *grid.Grid, x, z int) geom.Cell {
	for y := 100; y > -60; y-- {
		if world.State(x, y-1, z).IsFull {
			return geom.Cell{X: x, Y: y, Z: z}
		}
	}
	panic("no ground")
}

func TestWalks(t *testing.T) {
	world := testworld.Flat()
	from, to := ground(world, 2, 2), ground(world, 12, 9)
	for x := 4; x < 11; x++ { // a wall, a step up and down
		testworld.Put(world, from.Offset(x-2, 0, 3), "stone")
		testworld.Put(world, from.Offset(x-2, 1, 3), "stone")
	}
	testworld.Fill(world, from.Offset(-2, 0, 4), from.Offset(1, 0, 4), "stone")
	g := start(t, world, from)
	if outcome := g.ends(trip(to), 400); outcome.Reason != "" {
		t.Error(outcome)
	}
	g.wantsAt(to)
	if outcome := g.ends(trip(to.Offset(0, 20, 0)), 100); outcome.Reason != routine.NoPath {
		t.Error(outcome)
	}
}

// A long way over open ground takes little more than the straight line, at 4.3 blocks a second.
// One moment in the air ended the way home, the night there and the way to the mine, all in the same tick.
func TestLandsBeforeItSetsOut(t *testing.T) {
	for _, up := range []float64{0.4, 1.2, 6} {
		g := start(t, testworld.Flat(), geom.Cell{Y: 1})
		g.Body.Position.Y += up
		g.Body.OnGround = false
		if out := g.ends(trip(geom.Cell{X: 5, Y: 1}), 200); out.Reason != "" {
			t.Error(up, out.Reason, out.Detail)
		}
	}
}

func TestWalksStraight(t *testing.T) {
	world := testworld.Flat()
	from := ground(world, 1, 1)
	to := from.Offset(25, 0, 14)
	g := start(t, world, from)
	g.Jobs.Give(trip(to))
	walks := 0 // not the ticks of the search, which are much shorter here than in the game
	for range 5000 {
		position := g.Body.Position
		g.Tick()
		if g.Body.Position != position {
			walks++
		}
	}
	if fastest := from.Distance(to) / 4.317 * 20; float64(walks) > fastest*1.1+15 {
		t.Errorf("%d ticks, %.0f are possible", walks, fastest)
	}
	g.wantsAt(to)
}

func TestGoesThroughADoorAndClosesIt(t *testing.T) {
	world := testworld.Flat()
	from := ground(world, 5, 2)
	testworld.Fill(world, from.Offset(-40, 0, 3), from.Offset(40, 3, 3), "stone")
	doorway := from.Offset(0, 0, 3)
	testworld.Put(world, doorway, door)
	testworld.Put(world, doorway.Offset(0, 1, 0), strings.Replace(door, "lower", "upper", 1))
	g := start(t, world, from)
	if outcome := g.ends(trip(from.Offset(0, 0, 6)), 400); outcome.Reason != "" {
		t.Error(outcome)
	}
	if g.clicks != 2 || world.At(doorway).Property("open") != "false" {
		t.Error(g.clicks, world.At(doorway).Property("open"))
	}
}

// When a block comes in the way, it searches again.
func TestWayIsClosedMeanwhile(t *testing.T) {
	world := testworld.Flat()
	from := ground(world, 2, 2)
	g := start(t, world, from)
	g.Apply(protocol.PlayerInfoUpdate{Players: []protocol.PlayerInfo{{UUID: wire.UUID{1}, Name: "Boss"}}},
		protocol.AddEntity{Entity: 5, UUID: wire.UUID{1}, Type: 0, Position: middle(from.Offset(0, 0, 20))})
	player := g.Entities.Get(5)
	player.Name, player.Username = "player", "Boss"
	g.Jobs.Give(Follow(g.Bot))
	for range 30 {
		g.tick()
	}
	testworld.Fill(world, from.Offset(-1, 0, 10), from.Offset(6, 2, 10), "stone")
	for range 400 {
		g.tick()
	}
	if distance := g.Body.Position.Distance(player.Position()); distance > 3.5 || distance < 1 {
		t.Error("too far or too near:", distance, g.Body.Position)
	}
}

// A tree that grows over the next step is no end of the way: the bot goes around it, and through its leaves where there is no
// way around. On 2027-01-02 it gave up the way home, two blocks beside an open one.
func TestGoesOnWhenATreeGrowsOverTheWay(t *testing.T) {
	for name, isTunnel := range map[string]bool{"around": false, "through the leaves": true} {
		t.Run(name, func(t *testing.T) {
			world := testworld.Flat()
			from := ground(world, 2, 2)
			to, leaves := from.Offset(0, 0, 12), from.Offset(0, 1, 7)
			if isTunnel {
				testworld.Fill(world, from.Offset(-2, 0, -2), from.Offset(2, 3, 14), "bedrock")
				testworld.Fill(world, from.Offset(0, 0, -1), from.Offset(0, 1, 13), "air")
			}
			d, hasGrown := inDen(t, world, from, nil), false
			order := trip(to)
			d.Jobs.Give(order)
			isDone := func() bool {
				return slices.ContainsFunc(d.Jobs.History(), func(o bot.Outcome) bool { return o.Skill == order.Skill })
			}
			for n := 0; n < 600 && !isDone(); n++ {
				if d.tick(); !hasGrown && d.Body.Position.Z > float64(leaves.Z)-2 {
					hasGrown = true
					for x := -1; x <= 1; x++ {
						if x == 0 || !isTunnel {
							d.sets(leaves.Offset(x, 0, 0), "oak_leaves[distance=1,persistent=false,waterlogged=false]")
						}
					}
				}
			}
			if !hasGrown || len(d.dug) > 0 != isTunnel {
				t.Errorf("grown %v, dug %v", hasGrown, d.dug)
			}
			d.wantsAt(to)
		})
	}
}

// The ways of a bigger world, which the search finds, can also be walked.
func TestStrideIsTheOneOfTheSearch(t *testing.T) {
	world := testworld.Flat()
	from := ground(world, 8, 8)
	for i, block := range []string{"stone_slab[type=bottom]", "oak_stairs[facing=south,half=bottom,shape=straight]", "ladder[facing=north]",
		"oak_leaves", "white_carpet", "packed_ice", "soul_sand", "farmland", "snow[layers=5]"} {
		testworld.Fill(world, from.Offset(-6+i, 0, 4), from.Offset(-6+i, 0, 4), block)
	}
	testworld.Fill(world, from.Offset(-8, 0, 8), from.Offset(7, 0, 8), "stone")
	testworld.Fill(world, from.Offset(-8, 1, 9), from.Offset(7, 1, 9), "stone")
	for x := -6; x < 3; x++ {
		g := start(t, world, from.Offset(x, 0, 1))
		to := from.Offset(x, 2, 9)
		if outcome := g.ends(trip(to), 600); outcome.Reason != "" {
			t.Error(x, outcome)
		}
		g.wantsAt(to)
	}
}

// joins a world as the server sends it, of which the bot sees only a part.
func joins(t *testing.T, world *grid.Grid, cell geom.Cell) *game {
	g := start(t, testworld.Flat(), cell)
	g.Apply(protocol.Login{Entity: 1, Dimension: protocol.Dimension{Name: "overworld", MinY: -64}})
	for _, column := range world.Columns() {
		g.Apply(protocol.LevelChunk{Chunk: world.Chunk(column)})
	}
	g.Apply(protocol.PlayerPosition{Position: middle(cell)})
	for g.Looks() < 3 {
		g.tick()
	}
	return g
}

// The way goes round two walls that hide each other's gap. A player goes to the first gap and sees the other one.
func TestLooksForAWayThatItDoesNotSee(t *testing.T) {
	world := testworld.Flat()
	from := ground(world, 5, 2)
	testworld.Fill(world, from.Offset(-40, 0, 3), from.Offset(40, 4, 3), "stone")
	testworld.Fill(world, from.Offset(-40, 0, 6), from.Offset(40, 4, 6), "stone")
	testworld.Fill(world, from.Offset(6, 0, 3), from.Offset(6, 1, 3), "air")
	testworld.Fill(world, from.Offset(-4, 0, 6), from.Offset(-4, 1, 6), "air")
	g := joins(t, world, from)
	to := from.Offset(0, 0, 9)
	if g.Grid.At(to).ID >= 0 {
		t.Fatal("it sees the end from the start")
	}
	if outcome := g.ends(trip(to), 3000); outcome.Reason != "" {
		t.Error(outcome)
	}
	g.wantsAt(to)
}

func TestGivesUpWhereThereIsNoWay(t *testing.T) {
	world := testworld.Flat()
	from := ground(world, 5, 2)
	to := from.Offset(0, 0, 9)
	testworld.Fill(world, to.Offset(-2, 0, -2), to.Offset(2, 4, 2), "stone")
	testworld.Fill(world, to, to.Offset(0, 1, 0), "air")
	g := joins(t, world, from)
	if outcome := g.ends(trip(to), 6000); outcome.Reason != "no path" {
		t.Error(outcome)
	}
}

// In a mine it had dug the next step, saw no way to it, and climbed 60 blocks up its stairs to look for one: with each
// step away from the goal it was allowed to go still further.
func TestDoesNotLookForAWayFartherAndFarther(t *testing.T) {
	world := testworld.Flat()
	from := ground(world, 5, 5).Offset(0, 2, 0)
	testworld.Fill(world, from.Offset(-6, -2, -6), from.Offset(6, 61, 6), "stone")
	step := from
	for i := range 60 { // round and round, as it digs them
		testworld.Fill(world, step, step.Offset(0, 2, 0), "air")
		way := [...]geom.Cell{{X: 1}, {Z: -1}, {X: -1}, {Z: 1}}[i%4]
		step = step.Add(way).Offset(0, 1, 0)
	}
	to := from.Offset(0, -1, 3) // behind rock
	testworld.Fill(world, to, to.Offset(0, 1, 0), "air")
	g := joins(t, world, from)
	used, isOver, highest := &Trip{Goals: []geom.Cell{to}}, false, from.Y
	g.Jobs.Give(bot.Order{Skill: "trip", Title: "trip", Run: func(j *bot.Job) { defer func() { isOver = true }(); used.Go(j) }})
	for !isOver && highest <= from.Y+mostExtra/2 {
		g.tick()
		highest = max(highest, g.Body.Position.Cell().Y)
	}
	if !isOver {
		t.Error("it is still looking, and has gone up by", highest-from.Y)
	}
}

// It has dug a step and sees that there is no floor below it, or lava. Nothing that it could see from somewhere else
// changes that, although there is much around that it has not seen.
func TestDoesNotLookForAWayToWhereNobodyCanStand(t *testing.T) {
	for below, looks := range map[string]bool{"air": false, "lava": false, "": true} {
		world := testworld.Flat()
		from := ground(world, 5, 5).Offset(0, 6, 0)
		testworld.Fill(world, from.Offset(-6, -6, -6), from.Offset(6, 8, 6), "stone")
		testworld.Fill(world, from, from.Offset(4, 2, 0), "air")
		to := from.Offset(-1, -1, 0)
		testworld.Fill(world, to, to.Offset(0, 2, 0), "air")
		if below != "" {
			testworld.Fill(world, to.Offset(0, -3, 0), to.Offset(0, -1, 0), below)
		}
		for x := -5; x <= 3; x++ {
			for z := -5; z <= 5; z++ {
				for y := -5; y <= 7; y++ {
					if c := from.Offset(x, y, z); world.At(c).Name == "stone" && (c != from.Offset(0, -1, 0)) {
						world.Change(c, blocks.UnseenID)
					}
				}
			}
		}
		g := joins(t, world, from)
		used, isOver := &Trip{Goals: []geom.Cell{to}}, false
		g.Jobs.Give(bot.Order{Skill: "trip", Title: "trip", Run: func(j *bot.Job) { defer func() { isOver = true }(); used.Go(j) }})
		for range 2000 {
			if g.tick(); isOver {
				break
			}
		}
		if !isOver || len(used.looked) > 0 != looks {
			t.Errorf("%q: it is over: %v, it looked from %v", below, isOver, used.looked)
		}
	}
}

// A tour takes one trip for all its signs. What it has looked at for one of them does not count for the next.
func TestLooksAgainForTheNextGoal(t *testing.T) {
	world := testworld.Flat()
	from := ground(world, 5, 2)
	testworld.Fill(world, from.Offset(-40, 0, 3), from.Offset(40, 4, 3), "stone")
	testworld.Fill(world, from.Offset(6, 0, 3), from.Offset(6, 1, 3), "air")
	g := joins(t, world, from)
	used := &Trip{Goals: []geom.Cell{from.Offset(0, 0, 9)}, looked: make([]geom.Cell, mostLookouts)}
	order := bot.Order{Skill: "trip", Title: "trip", Run: func(j *bot.Job) { used.Go(j) }}
	if outcome := g.ends(order, 3000); outcome.Reason != "" {
		t.Error(outcome)
	}
}

// It sees that nobody can stand there, or get to it, so it does not walk around to find a way.
func TestDoesNotLookForAWayThatCannotBe(t *testing.T) {
	world := testworld.Flat()
	from := ground(world, 5, 2)
	inGlass, onPole := from.Offset(3, 0, 5), from.Offset(-3, 4, 5)
	testworld.Fill(world, inGlass.Offset(-1, 0, -1), inGlass.Offset(1, 3, 1), "glass")
	testworld.Fill(world, inGlass, inGlass.Offset(0, 1, 0), "air")
	testworld.Fill(world, onPole.Offset(0, -4, 0), onPole.Offset(0, -1, 0), "stone")
	for _, to := range []geom.Cell{inGlass, onPole} {
		g := joins(t, world, from)
		for end := g.Looks() + 8; g.Looks() < end; { // all sides of it
			g.tick()
		}
		used := &Trip{Goals: []geom.Cell{to}}
		outcome := g.ends(bot.Order{Skill: "trip", Title: "trip", Run: func(j *bot.Job) { used.Go(j) }}, 3000)
		if outcome.Reason != routine.NoPath || len(used.looked) > 0 {
			t.Error(to, outcome, used.looked)
		}
	}
}

// From live runs: along a block on which it can go on, but whose neighbour it has not seen, and down a ladder.
func TestLooksOverAnEdgeAndDownALadder(t *testing.T) {
	over := testworld.Flat()
	from := ground(over, 5, 2)
	testworld.Fill(over, from.Offset(-40, -1, 2), from.Offset(40, -1, 14), "lava")
	testworld.Put(over, from.Offset(0, 0, 1), "stone")
	testworld.Fill(over, from.Offset(0, 1, 2), from.Offset(0, 1, 7), "stone")
	testworld.Put(over, from.Offset(0, 0, 8), "stone")
	down := testworld.Flat()
	testworld.Fill(down, from.Offset(-4, 3, -3), from.Offset(4, 3, 8), "stone")
	testworld.Fill(down, from.Offset(-4, 0, 6), from.Offset(4, 7, 6), "stone")
	testworld.Fill(down, from.Offset(0, 0, 5), from.Offset(0, 4, 5), "ladder[facing=north]")
	for name, c := range map[string]struct {
		world    *grid.Grid
		from, to geom.Cell
	}{"over": {over, from, from.Offset(0, 1, 8)}, "down": {down, from.Offset(0, 4, 0), from}} {
		g := joins(t, c.world, c.to) // it knows both ends, but not what is between
		g.Apply(protocol.PlayerPosition{Position: middle(c.from)})
		for end := g.Looks() + 3; g.Looks() < end; {
			g.tick()
		}
		if outcome := g.ends(trip(c.to), 4000); outcome.Reason != "" {
			t.Error(name, outcome)
		}
	}
}

// From the roof the bot falls into the doorway, but its hand does not reach the door from there. It went to a place from
// where it does, over the same way, and so on without an end.
func TestTheWayOverTheRoofLeadsThroughAClosedDoor(t *testing.T) {
	for _, side := range []int{0, 1, -1} {
		world := testworld.Flat()
		from := ground(world, 5, 6)
		testworld.Fill(world, from.Offset(-3, 0, -3), from.Offset(3, 1, 3), "stone")
		testworld.Fill(world, from.Offset(-2, 0, -2), from.Offset(2, 1, 2), "air")
		testworld.Fill(world, from.Offset(-3, 1, -3), from.Offset(3, 1, 3), "stone")
		doorway := from.Offset(side, 0, 3)
		testworld.Put(world, doorway, door)
		testworld.Put(world, doorway.Offset(0, 1, 0), strings.Replace(door, "lower", "upper", 1))
		g := start(t, world, from.Offset(0, 2, 2))
		g.Jobs.Give(trip(doorway))
		for range 600 {
			g.Tick()
		}
		if at := g.Body.Position.Distance(middle(doorway)); at > 1 {
			t.Error("the door at", doorway, "the bot is at", g.Body.Position)
		}
	}
}

// Before the gate hangs a vine, and the bot holds on to it a little above the ground, as it does by sneaking. The server
// opens no gate and no door for who sneaks with something in the hand.
func TestOpensAGateFromAVine(t *testing.T) {
	world, doorway, vine := testworld.Flat(), geom.Cell{Y: 1, Z: -1}, geom.Cell{Y: 1}
	testworld.Put(world, doorway, "oak_fence_gate[facing=south,open=false]")
	testworld.Fill(world, vine.Offset(1, 0, 0), vine.Offset(1, 2, 0), "stone")
	testworld.Fill(world, vine, vine.Offset(0, 2, 0), "vine[east=true,north=false,south=false,up=false,west=false]")
	g, sneaks := start(t, world, vine), false
	g.Game = protocol.NewGame(func(name string, body []byte) {
		switch name {
		case "player_input":
			sneaks = body[0]&0x20 != 0
		case "use_item_on":
			r := wire.NewReader(body)
			r.VarInt()
			if cell := r.Position(); !sneaks {
				g.click(cell)
			}
			g.Acknowledged++
		}
	}, func(event protocol.Event, err error) { t.Errorf("%T: %v", event, err) })
	g.Apply(protocol.PlayerPosition{Position: middle(vine).Offset(0, 0.87, 0)})
	for range 5 {
		g.Tick()
	}
	if !sneaks {
		t.Fatal("this shows nothing: it does not hold on to the vine at", g.Body.Position)
	}
	g.ends(bot.Order{Skill: "open", Title: "open", Run: func(j *bot.Job) { setOpen(j, doorway, true) }}, 200)
	if g.Grid.At(doorway).Property("open") != "true" {
		t.Error("the gate is shut, the bot is at", g.Body.Position)
	}
}

// A step for which it does not see the floor it does not take, and it does not try the same one again.
func TestAvoidsAStepThatItCannotTake(t *testing.T) {
	world := testworld.Flat()
	from, to := geom.Cell{Y: 1}, geom.Cell{X: 1, Y: 1}
	world.Change(to.Offset(0, -1, 0), blocks.UnseenID)
	g, trip := start(t, world, from), &Trip{}
	g.ends(bot.Order{Skill: "step", Title: "step", Run: func(j *bot.Job) {
		failed := routine.Try(func() { trip.step(j, stride{from: from, to: to, ahead: to}) })
		if failed == nil || failed.Reason != routine.Stuck || !slices.Equal(trip.avoid, []path.Step{{From: from, To: to}}) {
			t.Error(failed, trip.avoid)
		}
	}}, 50)
}

// From a ledge under water to the bottom three lower: that takes the bot 120 ticks.
func TestSinksAsLongAsItTakes(t *testing.T) {
	world := testworld.New(2, "obsidian")
	testworld.Fill(world, geom.Cell{X: -3, Y: 1, Z: -3}, geom.Cell{X: 3, Y: 6, Z: 3}, "water")
	testworld.Fill(world, geom.Cell{X: -3, Y: 1, Z: -3}, geom.Cell{X: 0, Y: 3, Z: 3}, "obsidian")
	from, to := geom.Cell{Y: 4}, geom.Cell{X: 1, Y: 1}
	g := start(t, world, from)
	g.ends(bot.Order{Skill: "step", Title: "step", Run: func(j *bot.Job) {
		began := j.Ticks
		if failed := routine.Try(func() { (&Trip{}).step(j, stride{from: from, to: to, ahead: to}) }); failed != nil {
			t.Error(failed.Detail)
		}
		if took := j.Ticks - began; took <= mostStepTicks {
			t.Error("this shows nothing:", took)
		}
	}}, 400)
}

// In the user's world it ran, turned and jumped up beside lava that it knew, and the speed that it still had carried its side
// into it. It gets slow before such a corner, and is as quick as ever where there is nothing harmful.
func TestGetsSlowBeforeACornerWithLava(t *testing.T) {
	t.Parallel()
	for _, rise := range []int{0, 1} {
		for run := range 6 {
			took := map[string]int{}
			for _, block := range []string{"lava", "fire", "cactus", "air"} {
				world := testworld.New(3, "stone")
				fill(world, -3, 1, -5, 12, 9, 5, "stone")
				fill(world, 3, 2, 0, 8, 4, 0, "air") // it comes down one step, goes on for a block and turns
				fill(world, 1, 1, 0, 2, 4, 0, "air")
				fill(world, 0, 1+rise, 0, 0, 4, 0, "air")
				corner := cellAt(1, 1+rise, -1)
				fill(world, 1, corner.Y, -1, 1, 4, -1, "air")
				fill(world, 0, corner.Y, -1, 0, corner.Y+1, -1, block)
				g := start(t, world, cellAt(3+run, 2, 0))
				g.Status.Food = 20
				g.Jobs.Give(trip(corner))
				for standsOn(g.Bot) != (spot{corner, true}) && took[block] < 400 {
					took[block]++
					if g.tick(); harmAt(&g.Grid.View, g.Body.Box(), true) > 0 {
						t.Fatal("it touches", block, "at", g.Body.Position, "rise", rise, "run", run)
					}
				}
				g.wantsAt(corner)
			}
			if most := took["air"] + 10; took["lava"] > most || took["fire"] > most || took["cactus"] > most {
				t.Error("rise", rise, "run", run, "ticks", took)
			}
			t.Log("rise", rise, "run", run, "ticks", took)
		}
	}
}

// In the user's world a current had carried it aside, until its head was at the leaves beside the way. There it pressed towards
// the middle of the next cell, against the leaves, and what that gave to the side was as strong as the current: it hung there
// for 4 s. A player gets away from the leaves first.
func TestGetsFreeOfWhatACurrentPressesItAgainst(t *testing.T) {
	t.Parallel()
	world := testworld.New(3, "stone")
	from, to := cellAt(0, 1, 0), cellAt(-1, 1, 0)
	fill(world, -3, 1, 1, 3, 1, 3, "stone") // the bank
	for z, levels := range [][]int{{8, 1}, {2, 0}, {3, 3}, {4, 4}} {
		for x, level := range levels {
			testworld.Put(world, cellAt(x, 1, -z), fmt.Sprintf("water[level=%d]", level))
		}
	}
	testworld.Put(world, from, "water[level=1]")
	testworld.Put(world, cellAt(1, 1, 0), "water[level=8]")
	testworld.Put(world, cellAt(1, 2, 0), "water[level=3]")
	fill(world, 1, 1, -1, 1, 4, -1, "oak_log[axis=y]")
	testworld.Put(world, cellAt(-1, 2, -1), "oak_leaves[distance=3,persistent=false,waterlogged=false]")
	g := start(t, world, from)
	g.Body.Position, g.Body.Velocity = geom.Vec{X: 0.366, Y: 1.2, Z: 0.217}, geom.Vec{X: -0.045, Z: -0.029} // as it was there
	g.ends(bot.Order{Skill: "step", Title: "step", Run: func(j *bot.Job) {
		if failed := routine.Try(func() { (&Trip{}).step(j, stride{from: from, to: to, ahead: to}) }); failed != nil {
			t.Error(failed.Detail)
		}
	}}, 400)
}

// In the user's world it jumped onto the tip of a dripstone in a fight, and no search found a way from there, for 24 s, until
// the next creeper came. What stands beside it is no way down: there it would touch something new that hurts.
func TestGetsDownFromWhatHurts(t *testing.T) {
	t.Parallel()
	for _, block := range []string{"pointed_dripstone[thickness=tip,vertical_direction=up]", "magma_block"} {
		world := testworld.New(3, "stone")
		tip := cellAt(0, 1, 0)
		testworld.Put(world, tip, block)
		for _, side := range []geom.Cell{{X: 1}, {X: -1}, {Z: 1}} {
			testworld.Put(world, tip.Add(side), "cactus")
		}
		g := start(t, world, cellAt(0, 2, 0))
		if on := g.Body.Ground(&g.Grid.View); !g.Body.OnGround || !on.IsHarmful {
			t.Fatal("it stands on", on, g.Body.Position)
		}
		if outcome := g.ends(trip(cellAt(0, 1, -5)), 400); outcome.Reason != "" {
			t.Error(block, outcome)
		}
		g.wantsAt(cellAt(0, 1, -5))
	}
}

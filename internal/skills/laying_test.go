package skills

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"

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

// den is a server that answers after some ticks, digs and places by the rules that tools/placing_reference has recorded, and
// lets the bot run out of breath.
type den struct {
	*lot
	real    *grid.Grid // what the server knows; the bot can know less
	late    int        // ticks
	answers []answer
	digs    *geom.Cell
	since   int
	air     int
	leastOf int // breath that it had
	laid    []geom.Cell
	dug     []geom.Cell
	refused int
	hidden  bool
}

type answer struct {
	at int
	do func()
}

// inDen puts the bot into the cell. With spots it has seen only what is in sight from there and from the cell.
func inDen(t *testing.T, world *grid.Grid, cell geom.Cell, items map[string]int, spots ...geom.Cell) *den {
	d := &den{lot: onLot(t, world, cell, items), real: world, late: 2, air: fullBreath, leastOf: fullBreath, hidden: len(spots) > 0}
	Safety(d.Bot) // it comes up for air
	d.Tags["block"]["logs"] = []int{blocks.Of(testworld.State("oak_log")).BlockID}
	d.Game = protocol.NewGame(d.hears, func(event protocol.Event, err error) { t.Errorf("%T: %v", event, err) })
	d.setTime(1000)
	if !d.hidden {
		return d
	}
	d.real = copyOf(world) // the search of the bot reads its own on another thread
	slots := d.Inventory.Slots
	d.Apply(protocol.Login{Entity: 1, Dimension: protocol.Dimension{Name: "overworld", MinY: -64}})
	d.Inventory.Slots = slots
	d.setTime(1000)
	for _, column := range world.Columns() {
		d.Apply(protocol.LevelChunk{Chunk: world.Chunk(column)})
	}
	for _, spot := range append(spots, cell) {
		d.Apply(protocol.PlayerPosition{Position: middle(spot)})
		for before := d.Looks(); d.Looks() < before+4; {
			d.tick()
		}
	}
	return d
}

func copyOf(world *grid.Grid) *grid.Grid {
	copied := testworld.New(3, "")
	for _, column := range world.Columns() {
		for i := range 16 * 16 {
			for y := -16; y < 32; y++ {
				c := geom.Cell{X: column.X*16 + i%16, Y: y, Z: column.Z*16 + i/16}
				copied.Change(c, world.State(c.X, c.Y, c.Z).ID)
			}
		}
	}
	return copied
}

func (d *den) hears(name string, body []byte) {
	r := wire.NewReader(slices.Clone(body))
	switch name {
	case "player_input":
		d.isSneaking = body[0]&32 != 0
	case "use_item_on":
		r.VarInt()
		cell, face := r.Position(), protocol.Face(r.VarInt())
		r.Bytes(3*4 + 2)
		number, at := r.VarInt(), cell.Add(normals[face])
		if hit, ok := d.Grid.Ray(d.Body.Eyes(), geom.Direction(d.Body.Yaw, d.Body.Pitch), reachDistance+0.01, false); !ok || hit.Cell != cell {
			d.t.Errorf("clicks on %v and looks at %v", cell, hit)
		}
		held := d.Inventory.Held()
		isRight := !held.IsEmpty() && len(d.real.At(at).Collision) == 0 && d.real.At(cell).IsFull && !d.Body.Box().Collides(geom.CellBox(at))
		if isRight {
			stack := &d.Inventory.Slots[bot.FirstRowSlot+d.Inventory.ActiveSlot]
			if stack.Count--; stack.Count == 0 {
				*stack = protocol.Stack{}
			}
			d.laid = append(d.laid, at)
		} else {
			d.refused++
		}
		d.later(func() {
			if isRight {
				d.sets(at, held.Name())
			}
			d.Acknowledged = max(d.Acknowledged, number)
		})
	case "player_action":
		action, cell := protocol.DigAction(r.VarInt()), r.Position()
		r.U8()
		number := r.VarInt()
		switch state := d.Grid.At(cell); action {
		case protocol.DigStart:
			d.digs, d.since = &cell, d.Ticks
			if digProgress(d.Bot, state, d.Inventory.Held()) >= 1 {
				d.breaksNow(cell)
			}
		case protocol.DigAbort:
			d.digs = nil
		case protocol.DigStop: // by the speed at the end, for the whole time
			if d.digs == nil || *d.digs != cell || float64(d.Ticks-d.since+1)*digProgress(d.Bot, state, d.Inventory.Held()) < 0.7 {
				d.t.Errorf("it has not dug %v long enough: %d ticks", cell, d.Ticks-d.since)
			}
			d.breaksNow(cell)
		}
		d.later(func() { d.Acknowledged = max(d.Acknowledged, number) })
	default:
		d.lot.hears(name, body)
	}
}

func (d *den) breaksNow(cell geom.Cell) {
	d.dug = append(d.dug, cell)
	d.later(func() { d.sets(cell, "air") })
}

func (d *den) later(do func()) { d.answers = append(d.answers, answer{d.Ticks + d.late, do}) }

func (d *den) sets(cell geom.Cell, block string) {
	if d.hidden {
		testworld.Put(d.real, cell, block)
	}
	d.Apply(protocol.BlocksChanged{Changes: []protocol.BlockChange{{Cell: cell, State: testworld.State(block)}}})
	if box := geom.CellBox(cell); d.Body.Box().Collides(box) && blocks.Of(testworld.State(block)).IsFull { // it puts the bot back
		at := d.Body.Position
		at.Y = box.MaxY
		d.Apply(protocol.PlayerPosition{Position: at})
	}
}

func (d *den) tick() {
	for len(d.answers) > 0 && d.answers[0].at <= d.Ticks {
		do := d.answers[0].do
		d.answers = d.answers[1:]
		do()
	}
	if d.real.At(d.Body.Eyes().Cell()).IsWater {
		d.air--
	} else {
		d.air = min(fullBreath, d.air+4)
	}
	if d.leastOf = min(d.leastOf, d.air); d.air < 0 {
		d.t.Fatal("it drowns at ", d.Body.Position)
	}
	d.Status.Data["air_supply"] = d.air
	d.lot.tick()
}

// goesTo is what the bot tries as long as it lives alone. It returns after how many ticks it was there, and false when it
// was not.
func (d *den) goesTo(goal geom.Cell, ticks int) (took int, isThere bool) {
	d.t.Helper()
	d.Jobs.Give(bot.Order{Skill: liveAlone, Title: liveAlone, GoesOn: true, Run: func(j *bot.Job) {
		for {
			routine.Try(func() { (&Trip{Goals: []geom.Cell{goal}}).Go(j) })
			j.Wait(20)
		}
	}})
	for took = range ticks {
		if here := standsOn(d.Bot); here.found && here.cell == goal {
			return took, true
		}
		d.tick()
	}
	return ticks, false
}

// The bot stands on its stairs, and blocks are in the way to both sides: a few to a large cave, more to its goal. It had
// gone to the cave, beside it or down below, because there it can walk farther.
func TestDigsToItsGoalAndNotToTheLargestPlace(t *testing.T) {
	for _, isBelow := range []bool{false, true} {
		world, y := testworld.New(3, "obsidian"), 1
		box(world, -40, 1, -20, 20, 9, 20, "obsidian")
		box(world, -30, 1, -12, -4, 2, 12, "air") // the cave
		way := geom.Cell{X: -3, Y: 1}
		box(world, -3, 1, 0, -3, 2, 0, "dirt")
		if isBelow {
			y, way = 5, geom.Cell{X: -2, Y: 4}
			box(world, -3, 1, 0, -2, 2, 0, "air")
			box(world, -2, 3, 0, -2, 4, 0, "dirt")
		}
		box(world, -2, y, -19, 0, y+2, 19, "air") // the stairs, with more air than where it is shut in
		box(world, 1, y, 0, 3, y+1, 0, "dirt")
		box(world, 4, y, 0, 8, y+1, 0, "air")
		d := inDen(t, world, geom.Cell{Y: y}, nil)
		took, isThere := d.goesTo(geom.Cell{X: 7, Y: y}, 1200)
		if !isThere || world.At(way).IsAir {
			t.Error("below ", isBelow, ": it is at ", d.Body.Position, " after ", took, " ticks")
		}
	}
}

// The bot has fallen out of its tunnel into a large cave. Its goal is at the other end of the tunnel, too far away for a
// search with digging, but the tunnel itself is only a few blocks above it.
func TestDigsToItsKnownWayWhenTheGoalIsFar(t *testing.T) {
	for _, isKnown := range []bool{true, false} {
		world := testworld.New(3, "obsidian")
		box(world, -48, 1, -48, 47, 12, 47, "obsidian")
		box(world, -44, 1, -44, 44, 2, 44, "air") // the cave
		box(world, -40, 6, 0, 40, 7, 0, "air")    // the tunnel
		box(world, -38, 3, 0, -34, 5, 0, "dirt")
		start, goal := geom.Cell{X: -38, Y: 1, Z: 4}, geom.Cell{X: 40, Y: 6}
		d := inDen(t, world, start, map[string]int{"dirt": 10})
		if isKnown {
			trails := placesOf(d.Bot).trailsOf(d.Bot)
			trails.leave()
			for x := 40; x >= -40; x -= 8 {
				trails.step(geom.Cell{X: x, Y: 6})
			}
			trails.step(start) // the fall
		}
		if took, isThere := d.goesTo(goal, 900); isThere != isKnown {
			t.Error("knows the tunnel ", isKnown, ": it is at ", d.Body.Position, " after ", took, " ticks")
		}
	}
}

// The bot stands in the open, and the way that it knows cannot be walked now. From the beginning of one it had gone to that of
// another and back, eight times, because each was a beginning as soon as it stood at the other.
func TestGoesToAKnownWayOnlyOnce(t *testing.T) {
	world := testworld.New(3, "obsidian")
	box(world, -48, 1, -48, 47, 12, 47, "air")
	box(world, 30, 1, -8, 47, 6, 8, "obsidian")
	box(world, 36, 1, -4, 44, 2, 4, "air") // where the goal is, closed on all sides
	north, south, goal := geom.Cell{X: -10, Y: 1, Z: -12}, geom.Cell{X: -10, Y: 1, Z: 12}, geom.Cell{X: 40, Y: 1}
	d := inDen(t, world, geom.Cell{X: -10, Y: 1}, nil)
	trails := placesOf(d.Bot).trailsOf(d.Bot)
	trails.leave()
	trails.step(goal)
	for _, begin := range []geom.Cell{north, south} { // both lead to the goal
		n := trails.add(begin)
		trails.link(0, n)
	}
	isDone := false
	d.Jobs.Give(bot.Order{Skill: liveAlone, Title: liveAlone, GoesOn: true, Run: func(j *bot.Job) {
		routine.Try(func() { (&Trip{Goals: []geom.Cell{goal}}).Go(j) })
		isDone = true
		j.Wait(1000)
	}})
	visits, last := 0, geom.Cell{}
	for n := 0; n < 4000 && !isDone; n++ {
		d.tick()
		for _, begin := range []geom.Cell{north, south} {
			if here := standsOn(d.Bot); here.found && here.cell.Distance(begin) < 3 && begin != last {
				visits, last = visits+1, begin
			}
		}
	}
	if !isDone || visits != 1 {
		t.Errorf("done %v, it has been %d times at the beginning of a way, not once", isDone, visits)
	}
}

// The goal is so far away that the server has not sent it. Then no search for a way with digging begins: that would look
// at thousands of cells for nothing.
func TestDigsToNoGoalThatTheServerHasNotSent(t *testing.T) {
	world := aPit(3, 1, "dirt")
	d := inDen(t, world, geom.Cell{Y: 1}, nil)
	worked := -1
	d.Jobs.Give(bot.Order{Skill: liveAlone, Title: liveAlone, GoesOn: true, Run: func(j *bot.Job) {
		trip := &Trip{Goals: []geom.Cell{{X: 500, Y: 4}}, StopsAtDanger: true}
		routine.Try(func() { trip.once(j) })
		worked = trip.worked
		j.Wait(1000)
	}})
	for i := 0; i < 300 && worked < 0; i++ {
		d.tick()
	}
	if worked != 0 {
		t.Error("it has asked ", worked, " times")
	}
}

// ---- the places where a bot was caught

// deepCave is that of caveMap, with stone around.
func deepCave() (world *grid.Grid, at func(x, y, z int) geom.Cell) {
	at = func(x, y, z int) geom.Cell { return geom.Cell{X: x - 136, Y: y - 50, Z: z + 501} }
	world = testworld.New(3, "")
	box(world, -48, -16, -48, 47, 14, 47, "stone")
	names := map[rune]string{'.': "air", '#': "dirt", 's': "stone", 'w': "water", 'r': "granite", 'd': "dirt", 'a': "andesite",
		'D': "diorite", 'G': "gravel", 'C': "coal_ore", 'U': "copper_ore", 'I': "iron_ore", 'E': "magma_block", 'A': "water", 'B': "water"}
	for y, layer := range caveMap {
		for z, row := range layer {
			for x, kind := range row {
				testworld.Put(world, at(136+x, 38+y, z-510), names[kind])
			}
		}
	}
	return world, at
}

// The bot had cobblestone and earth and no pickaxe. It has to get out of the cave from everywhere, whether it knows all of
// it or has only seen what is in sight from there and from the land above.
func TestGetsOutOfTheDeepCave(t *testing.T) {
	for _, from := range []geom.Cell{{X: 146, Y: 45, Z: -500}, {X: 144, Y: 44, Z: -498}, {X: 146, Y: 47, Z: -500}, {X: 145, Y: 51, Z: -500},
		{X: 144, Y: 58, Z: -501}, {X: 145, Y: 60, Z: -499}, {X: 144, Y: 63, Z: -500}} {
		for _, isHidden := range []bool{false, true} {
			for _, late := range []int{2, 0, 6} {
				if late != 2 && (isHidden || from.Y > 45) {
					continue
				}
				t.Run(fmt.Sprint(from, " hidden ", isHidden, " late ", late), func(t *testing.T) {
					world, at := deepCave()
					goal, spots := at(145, 65, -503), []geom.Cell(nil)
					if isHidden {
						spots = []geom.Cell{at(145, 65, -503), at(149, 65, -499), at(144, 63, -500)}
					}
					d := inDen(t, world, at(from.X, from.Y, from.Z), map[string]int{"cobblestone": 320, "dirt": 91}, spots...)
					d.late = late
					took, isOut := d.goesTo(goal, 6000)
					most := 1000 // when it knows the cave. Otherwise it first looks for a way everywhere in it
					if isHidden {
						most = 5000
					}
					if !isOut {
						t.Fatal("it is still in there, at ", d.Body.Position)
					}
					if len(d.laid) > 25 || took > most || d.refused > 0 {
						t.Errorf("%d ticks, %d blocks placed, %d dug, %d refused", took, len(d.laid), len(d.dug), d.refused)
					}
					t.Logf("%d ticks, %d blocks placed, %d dug, least breath %d", took, len(d.laid), len(d.dug), d.leastOf)
				})
			}
		}
	}
}

// ---- alone in small worlds

// aPit in ground that nobody can dig, with the land around it. Its bottom is at y 1.
func aPit(deep, wide int, ground string) *grid.Grid {
	world := testworld.New(2, "obsidian")
	box(world, -32, 1, -32, 31, deep, 31, ground)
	box(world, 0, 1, 0, wide-1, deep, wide-1, "air")
	return world
}

func TestGetsOutOfAPitWithItsBlocks(t *testing.T) {
	for _, c := range []struct {
		name      string
		deep      int
		water     int
		wide      int
		ground    string
		has, uses int
	}{
		{"a wall of three", 3, 0, 1, "obsidian", 9, 2}, {"sand", 5, 0, 2, "sand", 9, 4}, {"exactly enough", 6, 0, 1, "obsidian", 5, 5},
		{"one is missing", 6, 0, 1, "obsidian", 4, 0}, {"no blocks", 3, 0, 1, "obsidian", 0, 0},
		{"water one deep", 2, 1, 1, "obsidian", 9, 1}, {"water two deep", 3, 2, 3, "obsidian", 9, 1},
		{"water five deep", 6, 5, 3, "obsidian", 9, 1}, {"low water", 6, 2, 3, "obsidian", 9, 4},
	} {
		t.Run(c.name, func(t *testing.T) {
			world := aPit(c.deep, c.wide, c.ground)
			if c.water > 0 {
				box(world, 0, 1, 0, c.wide-1, c.water, c.wide-1, "water")
			}
			d := inDen(t, world, geom.Cell{Y: 1}, map[string]int{"cobblestone": c.has})
			took, isOut := d.goesTo(geom.Cell{X: 6, Y: c.deep + 1, Z: 2}, 1200)
			if isOut != (c.uses > 0) || len(d.laid) != c.uses || d.refused > 0 {
				t.Errorf("out %v after %d ticks, placed %v, refused %d, at %v", isOut, took, d.laid, d.refused, d.Body.Position)
			}
			t.Log(took, "ticks")
		})
	}
}

// ledge is a place high in the air for the bot, and land so many blocks away.
func ledge(wide int, below string) *grid.Grid {
	world := testworld.New(3, below)
	box(world, -4, 1, -2, 0, 9, 2, "obsidian")
	box(world, wide+1, 1, -20, 40, 9, 20, "obsidian")
	return world
}

func TestBridgesTheGapsAroundIt(t *testing.T) {
	for _, wide := range []int{1, 3, 8} {
		for _, below := range []string{"stone", "lava"} {
			d := inDen(t, ledge(wide, below), geom.Cell{X: -2, Y: 10}, map[string]int{"dirt": 12})
			took, isOut := d.goesTo(geom.Cell{X: wide + 5, Y: 10}, 1500)
			if !isOut || len(d.laid) != wide || d.refused > 0 {
				t.Errorf("%d over %s: out %v after %d ticks, placed %v, refused %d, at %v", wide, below, isOut, took, d.laid, d.refused, d.Body.Position)
			}
			t.Log(wide, below, took, "ticks")
		}
	}
}

// Where it can walk it places nothing, however long the way is.
func TestPlacesNothingWhereItCanWalk(t *testing.T) {
	world := ledge(2, "stone")
	box(world, 1, 9, 20, 2, 9, 20, "obsidian")
	box(world, -4, 9, 2, 0, 9, 20, "obsidian")
	d := inDen(t, world, geom.Cell{X: -2, Y: 10}, map[string]int{"dirt": 12})
	if _, isOut := d.goesTo(geom.Cell{X: 5, Y: 10}, 1500); !isOut || len(d.laid)+len(d.dug) > 0 {
		t.Error(isOut, d.laid, d.dug)
	}
}

// From the bottom of the pit one side is a house of a player. The bot goes up at another side and touches nothing of it.
func TestDoesNotBuildAtAHouse(t *testing.T) {
	house := func(world *grid.Grid) { box(world, 0, 1, 0, 1, 5, 4, "oak_planks") }
	world := aPit(5, 5, "obsidian")
	house(world)
	d := inDen(t, world, geom.Cell{X: 2, Y: 1, Z: 2}, map[string]int{"cobblestone": 20})
	if _, isOut := d.goesTo(geom.Cell{X: 8, Y: 6, Z: 2}, 1500); !isOut || len(d.laid) == 0 {
		t.Fatal("out ", isOut, d.laid, d.Body.Position)
	}
	for _, cell := range d.laid {
		if cell.X < 3 {
			t.Error("it builds at the house:", cell)
		}
	}
	world = aPit(5, 3, "obsidian") // here is nothing else
	house(world)
	box(world, 2, 1, 2, 2, 5, 2, "obsidian")
	d = inDen(t, world, geom.Cell{X: 2, Y: 1}, map[string]int{"cobblestone": 20})
	if _, isOut := d.goesTo(geom.Cell{X: 8, Y: 6, Z: 2}, 600); isOut || len(d.laid) > 0 {
		t.Error("out", isOut, d.laid)
	}
}

// Something throws it down again when it has placed two. It goes on with what is there, also when it does not know any more
// what it was doing.
func TestGoesOnWithItsPillarAfterADanger(t *testing.T) {
	for _, isNew := range []bool{false, true} {
		d := inDen(t, aPit(6, 2, "obsidian"), geom.Cell{Y: 1}, map[string]int{"cobblestone": 9})
		goal, isDown := geom.Cell{X: 6, Y: 7, Z: 1}, false
		for range 3 {
			d.goesTo(goal, 1)
			for n := 0; n < 1500 && standsOn(d.Bot).cell != goal; n++ {
				d.tick()
				if len(d.laid) == 2 && !isDown && len(d.answers) == 0 {
					isDown = true
					d.Apply(protocol.PlayerPosition{Position: at(1.5, 1, 1.5)})
					if isNew { // the next start: only what is in its file
						text, err := placesOf(d.Bot).toJSON()
						if err != nil {
							t.Fatal(err)
						}
						*placesOf(d.Bot) = places{}
						if err := placesOf(d.Bot).fromJSON(text); err != nil {
							t.Fatal(err)
						}
						break
					}
				}
			}
		}
		if standsOn(d.Bot).cell != goal || !isDown || len(d.laid) > 7 {
			t.Errorf("new %v: at %v, placed %v, down %v", isNew, d.Body.Position, d.laid, isDown)
		}
	}
}

// While it builds its bridge, somebody closes the land behind it. Then no block more is of any use.
func TestLooksAgainBeforeEachBlock(t *testing.T) {
	d := inDen(t, ledge(8, "stone"), geom.Cell{X: -2, Y: 10}, map[string]int{"dirt": 12})
	d.goesTo(geom.Cell{X: 13, Y: 10}, 1)
	for n := 0; n < 1500 && len(d.laid) < 3; n++ {
		d.tick()
	}
	for len(d.answers) > 0 { // the third is there
		d.tick()
	}
	box(d.real, 9, 10, -47, 9, 30, 47, "obsidian")
	before := len(d.laid)
	for range 1000 {
		d.tick()
	}
	if before > 4 || len(d.laid) != before {
		t.Errorf("it had placed %d, and then %v", before, d.laid[before:])
	}
}

// However large the place is: when there is no way out, the bot is caught.
func TestGetsOutOfALargeClosedPlace(t *testing.T) {
	d := inDen(t, aPit(4, 24, "obsidian"), geom.Cell{X: 12, Y: 1, Z: 12}, map[string]int{"cobblestone": 9})
	if size := path.Flood(t.Context(), d.Grid.Freeze(), path.Query{Start: geom.Cell{X: 12, Y: 1, Z: 12}}).Len(); size < 2*mostPocket-100 {
		t.Fatal("it is not that large:", size)
	}
	if took, isOut := d.goesTo(geom.Cell{X: 28, Y: 5, Z: 12}, 1500); !isOut || len(d.laid) > 6 {
		t.Error(isOut, took, d.laid, d.Body.Position)
	}
}

// twoChambers with air over their water, joined by a flooded passage. The land is ten above the water of the first one.
func twoChambers(deep, long int) *grid.Grid {
	world := testworld.New(3, "obsidian")
	box(world, -48, 1, -48, 47, 29, 47, "obsidian")
	box(world, 0, 20-deep, 0, 1, 20, 1, "water")
	box(world, 0, 21, 0, 1, 29, 1, "air")
	box(world, 2, 20-deep, 0, 1+long, 21-deep, 1, "water")
	box(world, 2+long, 20-deep, -9, 20+long, 20, 9, "water")
	box(world, 2+long, 21, -9, 20+long, 23, 9, "air")
	return world
}

// Under water it is not out, however much it can swim to from there: it has to come up again. So it builds where it is, and
// without blocks it waits there and keeps its breath.
func TestDoesNotDiveToAndFro(t *testing.T) {
	for _, deep := range []int{7, 9} {
		for _, has := range []int{64, 0} {
			d := inDen(t, twoChambers(deep, 2), geom.Cell{Y: 20}, map[string]int{"dirt": has})
			took, isOut := d.goesTo(geom.Cell{X: -6, Y: 30, Z: 2}, 1000)
			if isOut != (has > 0) || d.leastOf < fullBreath-20 {
				t.Errorf("%d deep with %d blocks: out %v after %d ticks, least breath %d, at %v", deep, has, isOut, took, d.leastOf, d.Body.Position)
			}
		}
	}
}

// aYard of a player with a wall on all sides, on deep earth.
func aYard(wall string, high int) *grid.Grid {
	world := testworld.New(3, "obsidian")
	box(world, -48, 1, -48, 47, 9, 47, "dirt")
	box(world, -7, 10, -7, 7, 9+high, 7, wall)
	box(world, -6, 10, -6, 6, 9+high, 6, "air")
	return world
}

// With blocks it goes over the wall, and without any under it. It neither takes the wall nor what the wall stands on, and
// builds nothing at it.
func TestLeavesTheWallOfAPlayer(t *testing.T) {
	for _, wall := range []string{"cobblestone", "stone_bricks", "oak_planks"} {
		for _, has := range []int{20, 0} {
			d := inDen(t, aYard(wall, 3), geom.Cell{X: 1, Y: 10, Z: 1}, map[string]int{"dirt": has})
			_, isOut := d.goesTo(geom.Cell{X: 12, Y: 10, Z: 2}, 1500)
			if !isOut || len(d.dug) > 0 != (has == 0) {
				t.Errorf("%s with %d blocks: out %v, placed %v, dug %v, at %v", wall, has, isOut, d.laid, d.dug, d.Body.Position)
			}
			for _, cell := range slices.Concat(d.dug, d.laid) {
				for _, side := range touching {
					if d.Grid.At(cell.Add(side)).Name == wall || d.Grid.At(cell).Name == wall {
						t.Errorf("%s: it works at the wall: %v", wall, cell)
					}
				}
			}
		}
	}
}

// Its own cobblestone closes the pit over its head.
func TestDigsWhatItHasLaid(t *testing.T) {
	for _, isOwn := range []bool{true, false} {
		world := aPit(6, 1, "obsidian")
		testworld.Put(world, geom.Cell{Y: 5}, "cobblestone")
		d := inDen(t, world, geom.Cell{Y: 1}, map[string]int{"cobblestone": 9})
		if isOwn {
			placesOf(d.Bot).hasLaid(d.Bot, geom.Cell{Y: 5})
		}
		if _, isOut := d.goesTo(geom.Cell{X: 6, Y: 7, Z: 2}, 1000); isOut != isOwn || !isOwn && len(d.dug) > 0 {
			t.Errorf("own %v: out %v, dug %v, placed %v", isOwn, isOut, d.dug, d.laid)
		}
	}
}

// At night no work is worth the open ground, so it does not begin to dig out of its cave. A need is.
func TestStaysInTheCaveAtNight(t *testing.T) {
	for _, isNight := range []bool{false, true} {
		world := testworld.New(3, "obsidian")
		box(world, -48, 1, -48, 47, 9, 47, "dirt")
		box(world, 0, 1, 0, 2, 2, 2, "air")
		d := inDen(t, world, geom.Cell{X: 1, Y: 1, Z: 1}, map[string]int{"dirt": 9})
		if isNight {
			d.setTime(14000)
		}
		if _, isOut := d.goesTo(geom.Cell{X: 9, Y: 10, Z: 2}, 1500); isOut == isNight || isNight && len(d.dug)+len(d.laid) > 0 {
			t.Errorf("night %v: out %v, dug %v, placed %v", isNight, isOut, d.dug, d.laid)
		}
	}
}

// ---- what it may, and how long it takes

func TestWhereItMayLayBlocks(t *testing.T) {
	world := testworld.Flat()
	put := func(x, y, z int, block string) { testworld.Put(world, geom.Cell{X: x, Y: y, Z: z}, block) }
	put(5, 1, 0, "oak_planks")
	put(-5, 1, 0, "cobblestone")
	put(-9, 1, 0, "cobblestone")
	put(0, 1, 5, "short_grass")
	put(0, 1, -5, "wheat[age=7]")
	put(9, 1, 9, "water")
	put(9, 1, -9, "torch")
	d := inDen(t, world, geom.Cell{Y: 1}, map[string]int{"dirt": 1})
	placesOf(d.Bot).hasLaid(d.Bot, geom.Cell{X: -5, Y: 1})
	d.Jobs.Give(alone())
	d.tick()
	may := handsOf(d.Bot, tradeOf(d.Bot)).MayPut
	for cell, want := range map[geom.Cell]bool{{X: 2, Y: 1}: true, {X: 4, Y: 1}: false, {X: 4, Y: 2, Z: 1}: false, {X: 3, Y: 1}: true, {X: -4, Y: 1}: true,
		{X: -8, Y: 1}: false, {Y: 1, Z: 5}: true, {Y: 1, Z: -5}: false, {X: 9, Y: 1, Z: 9}: true, {X: 8, Y: 1, Z: -9}: true, {X: 1}: false} {
		if may(&d.Grid.View, cell) != want {
			t.Errorf("%v: %v", cell, !want)
		}
	}
}

// To dig earth beside what somebody has built costs a lot. Its own rubble and its own table do not count, and the rubble it
// digs too.
func TestWhereItMayDig(t *testing.T) {
	world := testworld.Flat()
	for cell, block := range map[geom.Cell]string{{X: 5, Y: 1}: "cobblestone", {X: -5, Y: 1}: "cobblestone", {X: 5, Y: 1, Z: 5}: "crafting_table",
		{X: -5, Y: 1, Z: 5}: "crafting_table", {Y: 1, Z: 5}: "oak_planks", {Y: 1, Z: -5}: "oak_log"} {
		testworld.Put(world, cell, block)
	}
	d := inDen(t, world, geom.Cell{Y: 1}, nil)
	placesOf(d.Bot).hasLaid(d.Bot, geom.Cell{X: 5, Y: 1})
	placesOf(d.Bot).hasPlaced(d.Bot, geom.Cell{X: 5, Y: 1, Z: 5})
	d.Jobs.Give(alone())
	d.tick()
	dig := handsOf(d.Bot, tradeOf(d.Bot)).Dig
	const usual, dear, never = "usual", "dear", "never"
	for cell, want := range map[geom.Cell]string{{X: 5, Y: 1}: usual, {X: 5}: usual, {X: -5, Y: 1}: never, {X: -5}: dear, {X: -4}: dear,
		{X: -3}: usual, {X: 5, Z: 5}: usual, {X: 5, Y: 1, Z: 5}: never, {X: -5, Z: 5}: dear, {Z: 5}: dear, {Z: -5}: usual, {X: 1}: usual} {
		got, price := usual, dig(&d.Grid.View, cell, path.Stance{})
		switch {
		case math.IsInf(price, 1):
			got = never
		case price >= ticksAroundBuilt:
			got = dear
		}
		if got != want {
			t.Errorf("%v: %v and not %v", cell, got, want)
		}
	}
}

func TestWhatItLays(t *testing.T) {
	d := inDen(t, testworld.Flat(), geom.Cell{Y: 1}, map[string]int{"cobblestone": 5, "dirt": 3, "granite": 2, "sand": 9, "oak_planks": 9, "packed_ice": 4, "raw_iron": 3})
	names, count := toLay(d.Bot)
	if !slices.Equal(names, []string{"dirt", "granite", "cobblestone"}) || count != 10 {
		t.Error(names, count)
	}
	if h := handsOf(d.Bot, tradeOf(d.Bot)); h.Put != nil {
		t.Error("for the order of somebody it builds nothing")
	}
}

// It hangs in the water of a shaft, and the only way out is through the earth over the water, where it has no ground.
func TestDigsWhileItSwims(t *testing.T) {
	world := aPit(9, 1, "obsidian")
	box(world, 0, 1, 0, 0, 4, 0, "water")
	box(world, 1, 5, 0, 3, 6, 0, "dirt")
	box(world, 3, 7, 0, 3, 9, 0, "air")
	box(world, 2, 7, 0, 2, 8, 0, "air")
	box(world, 4, 8, 0, 9, 11, 0, "air")
	box(world, 4, 7, 0, 4, 7, 0, "air")
	box(world, 5, 9, 0, 5, 9, 0, "air")
	d := inDen(t, world, geom.Cell{Y: 4}, nil)
	for n := 0; n < 40; n++ {
		d.tick()
	}
	var failed *routine.Failed
	isDone := false
	d.Jobs.Give(bot.Order{Skill: liveAlone, Title: liveAlone, Run: func(j *bot.Job) {
		trade := tradeOf(j.Bot)
		hands := func() *path.Hands { return handsOf(j.Bot, trade) }
		found := path.Find(t.Context(), j.Bot.Grid.Freeze(), path.Query{Start: geom.Cell{Y: 4}, Goals: []geom.Cell{{X: 2, Y: 5}}, Hands: hands()})
		if found.Outcome != path.Found {
			t.Error(found.Outcome)
		} else {
			failed = routine.Try(func() { (&Trip{}).walkAndWork(j, hands, found.Way, found.Work) })
		}
		isDone = true
		j.Wait(1000)
	}})
	for n := 0; n < 1500 && !isDone; n++ {
		d.tick()
	}
	if here := standsOn(d.Bot); failed != nil || here.cell != (geom.Cell{X: 2, Y: 5}) || len(d.dug) != 4 {
		t.Error(failed, here, d.dug)
	}
}

func TestRemembersWhatItHasLaid(t *testing.T) {
	d := inDen(t, testworld.Flat(), geom.Cell{Y: 1}, nil)
	known := placesOf(d.Bot)
	for n := range mostLaid + 5 {
		known.hasLaid(d.Bot, geom.Cell{X: n})
		known.hasLaid(d.Bot, geom.Cell{X: n})
	}
	text, err := known.toJSON()
	if err != nil {
		t.Fatal(err)
	}
	again := &places{}
	if err := again.fromJSON(text); err != nil {
		t.Fatal(err)
	}
	if !maps.EqualFunc(again.laid, known.laid, slices.Equal) || len(again.laidIn("overworld")) != mostLaid || again.laidIn("overworld")[geom.Cell{X: 4}] {
		t.Error(len(again.laid["overworld"]))
	}
	if text, _ := (&places{}).toJSON(); strings.Contains(string(text), "laid") {
		t.Error("the file of who has laid nothing stays as it was")
	}
}

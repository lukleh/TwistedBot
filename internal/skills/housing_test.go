package skills

import (
	"context"
	"maps"
	"math/rand"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
	"github.com/lukleh/TwistedBot/internal/wire"
)

const (
	midnight = 18000
	noon     = 6000
)

// lot is a server that places and breaks blocks as the official one does, see ServerPlayerGameMode.useItemOn and
// BlockItem.place. What a block drops gets to the bot at once, without lying on the ground.
type lot struct {
	*game
	isSneaking bool
	allows     func() bool // whether the next click counts
	useBed     func(cell geom.Cell)
	getUp      func()
	inChest    []protocol.Stack // what its window shows, with that of the bot
	bites      int              // begun
	changes    int              // clicks on slots
	gotUp      int
	usesItem   func(cell geom.Cell)               // what is no block
	dropsFrom  func(state *blocks.State) []string // nil for the block itself
	isSilent   bool                               // does what it is told, but the answer gets lost
	broken     []string
	clicked    []geom.Cell
}

func onLot(t *testing.T, world *grid.Grid, cell geom.Cell, items map[string]int) *lot {
	y := &lot{game: &game{Bot: bot.New("Boss", Basics, Upkeep), t: t}, allows: func() bool { return true }}
	y.joins(world, cell)
	slot := bot.MainSlot
	for _, name := range slices.Sorted(maps.Keys(items)) {
		for left := items[name]; left > 0; slot++ {
			stack := protocol.Stack{Item: protocol.ItemNamed(name)}
			stack.Count = min(left, stack.MaxStack())
			y.Inventory.Slots[slot], left = stack, left-stack.Count
		}
	}
	return y
}

// joins also again, after a lost connection.
func (y *lot) joins(world *grid.Grid, cell geom.Cell) {
	slots := y.Inventory.Slots
	y.Apply(protocol.Login{Entity: 1, Dimension: protocol.Dimension{Name: "overworld", MinY: -64}})
	replaceable := []int{}
	for _, name := range []string{"air", "water", "lava", "short_grass", "snow", "fire"} {
		replaceable = append(replaceable, blocks.Of(testworld.State(name)).BlockID)
	}
	y.Tags = protocol.Tags{"block": {"replaceable": replaceable, "small_flowers": {blocks.Of(testworld.State("poppy")).BlockID}}}
	y.Game = protocol.NewGame(y.hears, func(event protocol.Event, err error) { y.t.Errorf("%T: %v", event, err) })
	y.Grid, y.Inventory.Slots = world, slots
	y.Apply(protocol.PlayerPosition{Position: middle(cell)})
	y.ticks(25)
}

func (y *lot) ticks(count int) {
	for range count {
		y.Tick()
	}
}

func (y *lot) setTime(ticks int) {
	y.Apply(protocol.SetTime{Clocks: map[string]protocol.Clock{"overworld": {Ticks: int64(ticks)}}})
}

func (y *lot) hears(name string, body []byte) {
	r := wire.NewReader(body)
	switch name {
	case "player_input":
		y.isSneaking = body[0]&32 != 0
	case "use_item_on":
		r.VarInt()
		cell, face := r.Position(), protocol.Face(r.VarInt())
		r.Bytes(3*4 + 2) // the point, inside, at the border
		hit, ok := y.Grid.Ray(y.Body.Eyes(), geom.Direction(y.Body.Yaw, y.Body.Pitch), reachDistance+0.01, false)
		if !y.isSneaking && (!ok || hit.Cell != cell) { // it aims before it bends down
			y.t.Errorf("clicks on %v and looks at %v", cell, hit)
		}
		y.clicked = append(y.clicked, cell)
		if y.allows() {
			y.uses(cell, face)
		}
		if !y.isSilent {
			y.Acknowledged = r.VarInt()
		}
	case "player_action":
		action, cell := protocol.DigAction(r.VarInt()), r.Position()
		state := y.Grid.At(cell)
		if action == protocol.DigStop || action == protocol.DigStart && ticksToDig(y.Bot, state) == 0 {
			y.breaks(cell, state)
		}
		r.U8() // face
		y.Acknowledged = max(y.Acknowledged, r.VarInt())
	case "use_item":
		y.bites++
	case "player_command":
		if y.gotUp++; y.getUp != nil {
			y.getUp()
		}
	case "container_click":
		y.changes++
		r.VarInt()
		r.VarInt()
		slot, button, mode := int(int16(r.U16())), int(r.U8()), r.VarInt()
		slots := y.Inventory.Slots
		if to := bot.FirstRowSlot + button; mode == bot.Swap && y.allows() {
			slots[slot], slots[to] = slots[to], slots[slot]
		}
		if mode == bot.Throw && button == 1 {
			slots[slot] = protocol.Stack{}
		}
		y.Apply(protocol.ContainerSetContent{Slots: slots[:]})
	}
}

func (y *lot) uses(cell geom.Cell, face protocol.Face) {
	state, held := y.Grid.At(cell), y.Inventory.Held()
	if state.Property("open") != "" && !y.isSneaking {
		if state.Property("half") == "upper" {
			cell.Y--
		}
		for up, half := range []string{"lower", "upper"} {
			testworld.Put(y.Grid, cell.Offset(0, up, 0), state.Name+"[facing="+state.Property("facing")+",half="+half+
				",open="+choice(state.Property("open") == "true", "false", "true")+"]")
		}
		return
	}
	if state.Name == "chest" && !y.isSneaking {
		if y.inChest != nil {
			y.Apply(protocol.OpenScreen{Window: 4, Menu: "generic_9x3"}, protocol.ContainerSetContent{Window: 4, Slots: y.inChest})
		}
		return
	}
	if isBed(state.Name) && !y.isSneaking {
		if y.useBed != nil {
			y.useBed(cell)
		}
		return
	}
	if held.IsEmpty() || !blockNames[held.Name()] {
		if y.usesItem != nil && !held.IsEmpty() {
			y.usesItem(cell)
		}
		return
	}
	replaces := replaceableBlocks(y.Bot)
	if !replaces.isFor(state, held.Name()) {
		cell = cell.Add(normals[face])
	}
	if !replaces.isFor(y.Grid.At(cell), held.Name()) {
		return
	}
	way := mainDirection(geom.Direction(y.Body.Yaw, 0))
	side := sideName(way)
	switch name := held.Name(); {
	case name == "chest": // ChestBlock.getStateForPlacement of one that sneaks
		looks := sideName(geom.Cell{X: -way.X, Z: -way.Z})
		beside := cell.Sub(normals[face])
		if other := y.Grid.At(beside); y.isSneaking && normals[face].Y == 0 && other.Property("type") == "single" &&
			(other.Property("facing") == "north" || other.Property("facing") == "south") == (normals[face].X != 0) {
			looks = other.Property("facing")
			types := []string{"left", "right"}
			if half, _ := otherHalfOf(beside, blocks.Of(testworld.State("chest[facing="+looks+",type=left]"))); half != cell {
				slices.Reverse(types)
			}
			testworld.Put(y.Grid, beside, "chest[facing="+looks+",type="+types[0]+"]")
			testworld.Put(y.Grid, cell, "chest[facing="+looks+",type="+types[1]+"]")
		} else {
			testworld.Put(y.Grid, cell, "chest[facing="+looks+",type=single]")
		}
	case strings.HasSuffix(name, "_door"):
		for up, half := range []string{"lower", "upper"} {
			testworld.Put(y.Grid, cell.Offset(0, up, 0), name+"[facing="+side+",half="+half+",open=false]")
		}
	case isBed(name):
		testworld.Put(y.Grid, cell, name+"[facing="+side+",part=foot,occupied=false]")
		testworld.Put(y.Grid, cell.Add(way), name+"[facing="+side+",part=head,occupied=false]")
	default:
		if blocks.Of(testworld.State(name)).IsFull && y.Body.Box().Collides(geom.CellBox(cell)) {
			return // nothing solid into a player
		}
		testworld.Put(y.Grid, cell, name)
	}
	stack := &y.Inventory.Slots[bot.FirstRowSlot+y.Inventory.ActiveSlot]
	if stack.Count--; stack.Count == 0 {
		*stack = protocol.Stack{}
	}
}

func (y *lot) breaks(cell geom.Cell, state *blocks.State) {
	y.broken = append(y.broken, state.Name)
	testworld.Put(y.Grid, cell, "air")
	if isBed(state.Name) {
		for _, side := range sidesOfCell {
			if isBed(y.Grid.At(cell.Add(side)).Name) {
				testworld.Put(y.Grid, cell.Add(side), "air")
			}
		}
	}
	if y.dropsFrom != nil {
		for _, name := range y.dropsFrom(state) {
			y.gets(name)
		}
		return
	}
	name := state.Name
	if name == "grass_block" {
		name = "dirt"
	}
	if _, drops := toolFor(y.Bot, state, y.Inventory.Held()); drops {
		y.gets(name)
	}
}

func (y *lot) gets(name string) {
	empty := -1
	for i := bot.MainSlot; i < bot.OffhandSlot; i++ {
		stack := &y.Inventory.Slots[i]
		if stack.IsEmpty() && empty < 0 {
			empty = i
		} else if !stack.IsEmpty() && stack.Name() == name && stack.Count < stack.MaxStack() {
			stack.Count++
			return
		}
	}
	y.Inventory.Slots[empty] = protocol.Stack{Item: protocol.ItemNamed(name), Count: 1}
}

func (y *lot) placed(names ...string) (count int) {
	for x := -20; x <= 20; x++ {
		for z := -20; z <= 20; z++ {
			for up := -3; up < 8; up++ {
				if slices.Contains(names, y.Grid.At(geom.Cell{X: x, Y: up, Z: z}).Name) {
					count++
				}
			}
		}
	}
	return count
}

func (y *lot) held(name string) int { return y.Inventory.Counts()[name] }

// isSafe is whether nothing as small as a baby zombie or a spider gets from the outside to the bot: a search through all
// cells without a full block, which does not ask the code that builds.
func (y *lot) isSafe() bool {
	start := y.Body.Position.Offset(0, 0.01, 0).Cell()
	seen, waiting := map[geom.Cell]bool{start: true}, []geom.Cell{start}
	for i := 0; i < len(waiting); i++ {
		if waiting[i].Distance(start) > 8 {
			return false
		}
		for _, way := range normals {
			next := waiting[i].Add(way)
			if state := y.Grid.At(next); !seen[next] && !state.IsFull && !strings.HasSuffix(state.Name, "_door") {
				seen[next] = true
				waiting = append(waiting, next)
			}
		}
	}
	return true
}

func (y *lot) wants(what string, got, want any) {
	y.t.Helper()
	if got != want {
		y.t.Errorf("%s: %v instead of %v", what, got, want)
	}
}

func (y *lot) wantsEnd(order bot.Order, reason routine.Reason, detail string) {
	y.t.Helper()
	if outcome := y.ends(order, 6000); outcome.Reason != reason || !strings.Contains(outcome.Detail, detail) {
		y.t.Fatalf("%s: %q %s instead of %q %s", outcome.Title, outcome.Reason, outcome.Detail, reason, detail)
	}
}

// alone is the order to live alone, of which here only the needs count.
func alone() bot.Order {
	return bot.Order{Skill: liveAlone, Title: liveAlone, GoesOn: true, Run: func(j *bot.Job) {
		for {
			j.LookAfterItself()
			j.Tick()
		}
	}}
}

var origin = geom.Cell{Y: 1}

func shelterAt(what design) bot.Order {
	return bot.Order{Skill: "shelter for test", Title: "shelter", Run: func(j *bot.Job) { takeShelter(j, what) }}
}

// ---- a hut

// Eight blocks around the bot, the roof, and one that holds it.
func TestHutInTheOpen(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, map[string]int{"oak_planks": 12})
	y.setTime(midnight)
	y.wantsEnd(TakeShelter(), "", "")
	y.wants("safe", y.isSafe(), true)
	y.wants("in the walls", y.placed("oak_planks"), 10)
	y.ticks(300)
	y.wants("it stays", y.placed("oak_planks"), 10)
	y.setTime(noon)
	y.ticks(1500)
	y.wants("left in the morning", y.placed("oak_planks"), 0)
	y.wants("in the bag again", y.held("oak_planks"), 12)
	if housingOf(y.Bot).hut != nil {
		t.Error("it still thinks of the hut")
	}
}

// Under the ground it had closed itself in with 6 health, wanted something from outside, and dug itself out through the
// rock beside it for that.
func TestDoesNotDigItselfOutOfItsHut(t *testing.T) {
	y := onLot(t, rock(), cellAt(8, -12, 8), map[string]int{"dirt": 12, "stone_pickaxe": 1})
	addGroundTags(y)
	fill(y.Grid, 8, -12, 8, 12, -11, 8, "air")
	fill(y.Grid, 11, -12, 11, 20, -11, 20, "air")
	y.Body.Position = middle(cellAt(8, -12, 8))
	y.setTime(midnight)
	var failed *routine.Failed
	y.wantsEnd(bot.Order{Skill: liveAlone, Title: liveAlone, Run: func(j *bot.Job) {
		takeShelter(j, hutDesign)
		defer housingOf(y.Bot).use()()
		failed = routine.Try(func() { (&Trip{Goals: []geom.Cell{cellAt(15, -12, 15)}}).Go(j) })
	}}, "", "")
	if failed == nil || failed.Reason != routine.NoPath || !housingOf(y.Bot).isClosedIn(y.Bot) {
		t.Errorf("%+v, it is at %v", failed, y.Body.Position)
	}
}

// The trunk is a part of the wall and holds the roof. Exactly enough blocks are enough.
func TestHutBesideATree(t *testing.T) {
	world := testworld.Flat()
	testworld.Fill(world, geom.Cell{X: 4, Y: 1}, geom.Cell{X: 4, Y: 5}, "oak_log")
	y := onLot(t, world, origin, map[string]int{"oak_planks": 7})
	y.setTime(midnight)
	y.wantsEnd(TakeShelter(), "", "")
	y.wants("safe", y.isSafe(), true)
	y.wants("in the walls", y.placed("oak_planks"), 7)
}

func TestDoesNotBeginAHutThatWouldStayOpen(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, map[string]int{"oak_planks": 9})
	y.wantsEnd(TakeShelter(), routine.Missing, "need 10")
	y.wants("placed", y.placed("oak_planks"), 0)
}

// Stone would be lost without a pickaxe, so it comes last.
func TestTakesStoneLast(t *testing.T) {
	y := onLot(t, testworld.New(2, "dirt"), origin, map[string]int{"oak_planks": 8, "cobblestone": 20})
	y.setTime(midnight)
	y.wantsEnd(TakeShelter(), "", "")
	y.wants("stone in the walls", y.placed("cobblestone"), 2)
}

func TestNoHutOnSlabs(t *testing.T) {
	world := testworld.New(2, "oak_slab[type=bottom]")
	testworld.Fill(world, geom.Cell{X: -32, Y: -1, Z: -32}, geom.Cell{X: 31, Y: -1, Z: 31}, "sand")
	y := onLot(t, world, geom.Cell{}, map[string]int{"oak_planks": 30})
	y.Apply(protocol.PlayerPosition{Position: geom.Vec{X: 0.5, Y: 0.5, Z: 0.5}})
	y.wantsEnd(TakeShelter(), routine.NotFound, "no place")
	y.wants("placed", y.placed("oak_planks"), 0)
}

// Also before one for which the bot does not have to walk.
func TestOpensItsHutBeforeAnOrder(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, map[string]int{"oak_planks": 12, "stick": 1})
	y.setTime(midnight)
	y.wantsEnd(TakeShelter(), "", "")
	y.wantsEnd(HoldItem("stick"), "", "")
	y.wants("left", y.placed("oak_planks"), 0)
	y.wants("in the bag again", y.held("oak_planks"), 12)
}

// What somebody else has placed there stays, also when it is of the same kind.
func TestTakesOnlyItsOwnBlocks(t *testing.T) {
	for _, name := range []string{"bricks", "oak_planks"} {
		y := onLot(t, testworld.Flat(), origin, map[string]int{"oak_planks": 12, "stick": 1})
		y.setTime(midnight)
		y.wantsEnd(TakeShelter(), "", "")
		cell := housingOf(y.Bot).hut.blocks[2].cell
		testworld.Put(y.Grid, cell, "air")
		testworld.Put(y.Grid, cell, name)
		y.wantsEnd(HoldItem("stick"), "", "")
		y.wants("the other one", y.Grid.At(cell).Name, name)
		y.wants("in the bag again", y.held("oak_planks"), 11)
	}
}

// It had no pickaxe, and dug all its hut of cobblestone by hand: 50 seconds, and it got nothing for it.
func TestDigsOnlyItsWayOutOfStoneWithoutAPickaxe(t *testing.T) {
	for _, c := range []struct {
		name         string
		items        map[string]int
		left, inBag  int
		isInTheWater bool
	}{
		{"by hand", map[string]int{"cobblestone": 12}, 8, 2, false},
		{"with a pickaxe", map[string]int{"cobblestone": 12, "stone_pickaxe": 1}, 0, 12, false},
		{"water all around", map[string]int{"cobblestone": 12}, 0, 2, true},
	} {
		y := onLot(t, testworld.Flat(), origin, c.items)
		addGroundTags(y)
		y.setTime(midnight)
		y.wantsEnd(TakeShelter(), "", "")
		y.wants(c.name+": in the walls", y.placed("cobblestone"), 10)
		if c.isInTheWater {
			for _, side := range sidesOfCell {
				for up := range 2 {
					cell := origin.Offset(2*side.X, up, 2*side.Z)
					fill(y.Grid, cell.X, cell.Y, cell.Z, cell.X, cell.Y, cell.Z, "water")
				}
			}
		}
		y.setTime(noon)
		y.ticks(4000)
		y.wants(c.name+": left", y.placed("cobblestone"), c.left)
		y.wants(c.name+": in the bag", y.held("cobblestone"), c.inBag)
		y.wants(c.name+": it is out", housingOf(y.Bot).hut == nil, true)
	}
}

// Of earth and stone it takes the earth, and digs no more when that has opened the hut.
func TestTakesTheEarthOfAMixedHut(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, map[string]int{"dirt": 6, "cobblestone": 6})
	y.setTime(midnight)
	y.wantsEnd(TakeShelter(), "", "")
	stone := y.placed("cobblestone")
	y.setTime(noon)
	y.ticks(3000)
	y.wants("earth in the bag", y.held("dirt"), 6)
	y.wants("earth that is left", y.placed("dirt"), 0)
	if now := y.placed("cobblestone"); stone == 0 || now < stone-2 {
		t.Error("stone that stands", stone, now)
	}
}

// Earth in a wall becomes grass when it is light. It is still that of the bot, and drops earth.
func TestGrassGrowsOverItsHut(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, map[string]int{"dirt": 12})
	y.setTime(midnight)
	y.wantsEnd(TakeShelter(), "", "")
	testworld.Put(y.Grid, housingOf(y.Bot).hut.plan.inside[0].Offset(0, 2, 0), "grass_block")
	y.setTime(noon)
	y.ticks(1500)
	y.wants("in the bag again", y.held("dirt"), 12)
	y.wants("left", y.placed("dirt", "grass_block"), 0)
}

// Whatever ends the order, nothing is left of a hut that is not closed.
func TestNothingIsLeftOfHalfAHut(t *testing.T) {
	for _, ends := range []string{"stop", "order", "refused"} {
		y := onLot(t, testworld.Flat(), origin, map[string]int{"oak_planks": 12, "stick": 1})
		y.setTime(midnight)
		y.Jobs.Give(TakeShelter())
		if ends == "refused" {
			y.allows = func() bool { return len(y.clicked) < 5 }
		}
		for range 1000 {
			if y.Tick(); len(y.clicked) >= 4 {
				break
			}
		}
		switch ends {
		case "stop":
			y.Jobs.Stop()
		case "order":
			y.Jobs.Give(HoldItem("stick"))
		}
		y.ticks(100)
		y.ticks(3000)
		y.wants(ends+": left", y.placed("oak_planks"), 0)
		y.wants(ends+": in the bag again", y.held("oak_planks"), 12)
	}
}

// After a new connection it still knows its blocks and stays in until the morning.
func TestStaysInItsHutAfterANewConnection(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, map[string]int{"oak_planks": 12})
	y.setTime(midnight)
	y.wantsEnd(TakeShelter(), "", "")
	cell := standsOn(y.Bot).cell
	world := testworld.New(0, "")
	for _, column := range y.Grid.Columns() {
		world.Load(y.Grid.Chunk(column))
	}
	y.joins(world, cell)
	y.ticks(100) // the time is not known yet
	y.wants("in the walls", y.placed("oak_planks"), 10)
	y.setTime(midnight)
	y.ticks(300)
	y.wants("in the walls", y.placed("oak_planks"), 10)
	y.setTime(noon)
	y.ticks(1500)
	y.wants("in the bag again", y.held("oak_planks"), 12)
}

// The connection ends right after a click, so the bot has never heard whether the block is there.
func TestKnowsABlockWhoseAnswerWasLost(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, map[string]int{"oak_planks": 12})
	y.setTime(midnight)
	y.Jobs.Give(TakeShelter())
	y.isSilent = true
	for range 200 {
		if y.Tick(); len(y.clicked) > 0 {
			break
		}
	}
	y.Jobs.Stop()
	world := testworld.New(0, "")
	for _, column := range y.Grid.Columns() {
		world.Load(y.Grid.Chunk(column))
	}
	y.isSilent = false
	y.joins(world, origin)
	y.setTime(noon)
	y.ticks(500)
	y.wants("in the bag again", y.held("oak_planks"), 12)
}

// Something has pushed it out of the open hut at night. It takes its blocks first and does not lie down on the way.
func TestTakesItsHutBeforeItGoesToBed(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, map[string]int{"oak_planks": 12, "white_bed": 1})
	y.setTime(midnight)
	y.wantsEnd(TakeShelter(), "", "")
	y.useBed = func(geom.Cell) {
		y.wants("in the bag before it lies down", y.held("oak_planks"), 11)
	}
	testworld.Put(y.Grid, origin.Offset(1, 0, 0), "air")
	testworld.Put(y.Grid, origin.Offset(1, 1, 0), "air")
	y.gets("oak_planks") // one of the two that are lost
	y.Apply(protocol.PlayerPosition{Position: middle(geom.Cell{X: 7, Y: 1})})
	y.ticks(2000)
	y.wants("went to bed", y.held("white_bed"), 0)
}

// The plan was made for what it sees from there.
func TestStandsInTheMiddle(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, nil)
	y.Apply(protocol.PlayerPosition{Position: geom.Vec{X: 0.31, Y: 1, Z: 0.69}})
	y.wantsEnd(bot.Order{Skill: "stand", Title: "stand", Run: func(j *bot.Job) { standIn(j, origin) }}, "", "")
	if y.Body.Position.Distance(middle(origin)) > aboutTheMiddle {
		t.Error("at", y.Body.Position)
	}
}

func TestLeavesAHutThatIsFarAway(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, map[string]int{"oak_planks": 12})
	y.setTime(midnight)
	y.wantsEnd(TakeShelter(), "", "")
	y.Apply(protocol.PlayerPosition{Position: geom.Vec{X: 20.5, Y: 1, Z: 20.5}})
	y.ticks(200)
	y.wants("left", y.placed("oak_planks"), 10)
	if housingOf(y.Bot).hut != nil {
		t.Error("it still thinks of the hut")
	}
}

// On a small island in a swamp the walls stand in shallow water.
func TestHutInASwamp(t *testing.T) {
	world := testworld.New(2, "water[level=0]")
	testworld.Fill(world, geom.Cell{X: -32, Y: -1, Z: -32}, geom.Cell{X: 31, Y: -1, Z: 31}, "clay")
	testworld.Put(world, geom.Cell{}, "clay")
	testworld.Put(world, geom.Cell{X: 1, Y: 1}, "lily_pad")
	y := onLot(t, world, origin, map[string]int{"oak_planks": 20})
	y.setTime(midnight)
	y.wantsEnd(TakeShelter(), "", "")
	y.wants("safe", y.isSafe(), true)
	y.setTime(noon)
	y.ticks(2500)
	y.wants("in the bag again", y.held("oak_planks"), 20)
}

// ---- a room

func TestRoomInTheOpen(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, map[string]int{"oak_planks": blocksForRoom, "white_bed": 1})
	y.setTime(duskTicks)
	y.wantsEnd(shelterAt(roomDesign), "", "")
	y.wants("safe", y.isSafe(), true)
	y.wants("in the walls", y.placed("oak_planks"), blocksForRoom)
	foot, ok := placedBed(y.Bot)
	if !ok || y.Grid.At(foot).Property("part") != "foot" || standsOn(y.Bot).cell.Distance(foot) != 1 {
		t.Error("the bed:", foot, y.Grid.At(foot))
	}
	y.setTime(noon)
	y.ticks(3000)
	y.wants("in the bag again", y.held("oak_planks"), blocksForRoom)
	y.wants("beds", y.held("white_bed"), 1)
	if _, ok := placedBed(y.Bot); ok {
		t.Error("it still thinks that its bed stands there")
	}
}

func TestTooFewBlocksForARoom(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, map[string]int{"oak_planks": blocksForRoom - 1, "white_bed": 1})
	y.wantsEnd(shelterAt(roomDesign), routine.Missing, "need 20")
	y.wants("placed", y.placed("oak_planks"), 0)
}

// Among trees, stones, pools and steps. In the morning nothing is left.
func TestRoomWhereverItIs(t *testing.T) {
	places := 0
	for seed := range 60 {
		random, world := rand.New(rand.NewSource(int64(seed))), testworld.Flat()
		testworld.Fill(world, geom.Cell{X: -20, Y: -1, Z: -20}, geom.Cell{X: 20, Y: -1, Z: 20}, "stone")
		for range 25 {
			x, z := random.Intn(19)-9, random.Intn(19)-9
			if max(x, -x)+max(z, -z) <= 1 {
				continue
			}
			if random.Intn(4) == 0 {
				testworld.Put(world, geom.Cell{X: x, Z: z}, "water[level=0]")
			} else {
				testworld.Fill(world, geom.Cell{X: x, Y: 1, Z: z}, geom.Cell{X: x + random.Intn(2), Y: 1 + random.Intn(4), Z: z}, "stone")
			}
		}
		y := onLot(t, world, origin, map[string]int{"oak_planks": 26, "white_bed": 1})
		y.setTime(duskTicks)
		outcome := y.ends(shelterAt(roomDesign), 6000)
		if outcome.Reason == routine.NotFound {
			y.wants("placed", y.placed("oak_planks"), 0)
			continue
		}
		places++
		if outcome.Reason != "" || !y.isSafe() {
			t.Error(seed, outcome.Reason, outcome.Detail, y.isSafe())
		}
		y.setTime(noon)
		y.ticks(3000)
		if y.placed("oak_planks") != 0 || y.held("oak_planks") != 26 || y.held("white_bed") != 1 {
			t.Error(seed, "left:", y.placed("oak_planks"), "in the bag:", y.held("oak_planks"), y.held("white_bed"))
		}
	}
	if places < 45 {
		t.Error("only", places, "rooms of 60")
	}
}

// ---- out of a closed place

func closedBox(world *grid.Grid, name string) {
	testworld.Fill(world, geom.Cell{X: -1, Y: 1, Z: -1}, geom.Cell{X: 1, Y: 3, Z: 1}, name)
	testworld.Fill(world, origin, geom.Cell{Y: 2}, "air")
}

// The program was started again, and it does not know that these are its walls.
func TestGetsOutOfAHutThatItHasForgotten(t *testing.T) {
	for _, name := range []string{"oak_planks", "dirt", "stone", "bricks"} {
		world := testworld.Flat()
		closedBox(world, name)
		y := onLot(t, world, origin, nil)
		y.setTime(midnight)
		y.Jobs.Give(alone())
		y.ticks(300)
		y.wants(name+": broken at night", len(y.broken), 0)
		y.setTime(noon)
		y.ticks(2000)
		y.wants(name+": it is closed in", y.isSafe(), name == "bricks")
		if len(y.broken) > 2 {
			t.Error(name, "it has broken more than its way:", y.broken)
		}
	}
}

func TestDoesNotDigOutOfAPlayersRoom(t *testing.T) {
	world := testworld.Flat()
	closedBox(world, "oak_planks")
	testworld.Fill(world, geom.Cell{X: 1, Y: 1}, geom.Cell{X: 1, Y: 2}, "air")
	testworld.Fill(world, geom.Cell{X: 2, Y: 1}, geom.Cell{X: 2, Y: 2}, "oak_planks")
	y := onLot(t, world, origin, nil)
	y.setTime(noon)
	y.Apply(protocol.AddEntity{Entity: 5, UUID: wire.UUID{1}, Type: 0, Position: middle(geom.Cell{X: 1, Y: 1})})
	y.Entities.Get(5).Name = "player"
	y.Jobs.Give(alone())
	y.ticks(500)
	y.wants("broken", len(y.broken), 0)
}

// Water behind the wall comes in when it is dug.
func TestDoesNotDigIntoWater(t *testing.T) {
	world := testworld.Flat()
	testworld.Fill(world, geom.Cell{X: -8, Y: 1, Z: -8}, geom.Cell{X: 8, Y: 8, Z: 8}, "water[level=0]")
	closedBox(world, "dirt")
	y := onLot(t, world, origin, nil)
	y.setTime(noon)
	y.Jobs.Give(alone())
	y.ticks(500)
	y.wants("broken", len(y.broken), 0)
}

// ---- the night

// In the evening it builds its room and lies down when it is dark. In the morning it goes with all of it.
func TestNightInARoom(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, map[string]int{"dirt": 24, "white_bed": 1})
	y.setTime(duskTicks + 100)
	y.Jobs.Give(alone())
	y.ticks(1500)
	y.wants("safe", y.isSafe(), true)
	foot, _ := placedBed(y.Bot)
	y.wants("clicks on the bed before it is dark", slices.Contains(y.clicked, foot), false)
	y.setTime(darkTicks)
	y.ticks(200)
	y.wants("clicks on the bed", slices.Contains(y.clicked, foot), true)
	y.setTime(24000) // as after sleeping
	y.ticks(3000)
	y.wants("in the bag again", y.held("dirt"), 24)
	y.wants("beds", y.held("white_bed"), 1)
}

// Without a bed it is closed in, and there it does what somebody has given it to do, but only as long as it is dark.
func TestDoesSomethingMeanwhile(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, map[string]int{"dirt": 12})
	did := 0
	housingOf(y.Bot).meanwhile = func(j *bot.Job) {
		if did++; !y.isSafe() {
			t.Error("not closed in")
		}
		if did == 3 {
			routine.Fail(routine.Missing, "nothing left to do")
		}
	}
	y.setTime(midnight)
	y.Jobs.Give(alone())
	y.ticks(1000)
	if did < 5 {
		t.Error("only", did, "times")
	}
	y.setTime(noon)
	y.ticks(1500)
	before := did
	y.ticks(500)
	y.wants("by day", did, before)
	y.wants("in the bag again", y.held("dirt"), 12)
}

// Something has blown a hole into the wall.
func TestClosesItsHutAgain(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, map[string]int{"dirt": 14})
	y.setTime(midnight)
	y.Jobs.Give(alone())
	y.ticks(1000)
	y.wants("safe", y.isSafe(), true)
	testworld.Put(y.Grid, standsOn(y.Bot).cell.Offset(1, 0, 0), "air")
	testworld.Put(y.Grid, standsOn(y.Bot).cell.Offset(1, 1, 0), "air")
	y.ticks(500)
	y.wants("safe again", y.isSafe(), true)
	y.setTime(noon)
	y.ticks(2000)
	y.wants("left", y.placed("dirt"), 0)
}

// ---- a home

var forHome = map[string]int{"oak_planks": blocksForHome, "oak_door": 1, "crafting_table": 1, "furnace": 1,
	"torch": torchesInHome, "white_bed": 1, "wooden_axe": 1}

func TestBuildsAHome(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, forHome)
	y.setTime(1000)
	y.wantsEnd(BuildHome(), "", "")
	mine, ok := homeOf(y.Bot)
	if !ok {
		t.Fatal("it has no home")
	}
	y.wants("torches", y.placed("torch"), 3)
	for cell, name := range map[geom.Cell]string{mine.door(): "oak_door", mine.table(): "crafting_table",
		mine.furnace(): "furnace", mine.bed(): "white_bed", mine.bed().Add(mine.Inwards): "white_bed"} {
		y.wants("at "+cell.String(), y.Grid.At(cell).Name, name)
	}
	if way := y.Grid.At(mine.door()).Property("facing"); (way == "north" || way == "south") != (mine.Inwards.X == 0) {
		t.Error("the door stands across", way, mine.Inwards)
	}
	y.wantsEnd(trip(mine.at(3, -6)), "", "")
	y.wantsEnd(bot.Order{Skill: "home", Title: "home", Run: func(j *bot.Job) { goHome(j, mine) }}, "", "")
	y.wants("safe", y.isSafe(), true)
	y.wants("it stays", y.placed("oak_planks") > 30, true)

	// A creeper has made a hole. Only that is built again, and no second house.
	testworld.Put(y.Grid, mine.at(2, 1), "air")
	testworld.Put(y.Grid, mine.table(), "air")
	if _, ok := homeOf(y.Bot); ok {
		t.Error("a home with a hole")
	}
	y.gets("crafting_table")
	y.gets("oak_planks")
	clicks := len(y.clicked)
	y.wantsEnd(BuildHome(), "", "")
	if again, ok := homeOf(y.Bot); !ok || again != mine || len(y.clicked)-clicks > 4 {
		t.Error("not the same home:", again, mine, len(y.clicked)-clicks)
	}
}

var withoutBed = func() map[string]int {
	items := maps.Clone(forHome)
	delete(items, "white_bed")
	return items
}()

var bedOrder = bot.Order{Skill: "bed", Title: "bed", Run: putBedIn}

// It lives in its house without a bed, and the place for that stays free. The bed comes in later, in a house that faces any
// way and has a chest.
func TestPutsTheBedIntoItsHomeLater(t *testing.T) {
	for _, way := range sidesOfCell {
		y := onLot(t, testworld.Flat(), origin, withoutBed)
		y.setTime(1000)
		housingOf(y.Bot).unfinished = newBuilding(y.Bot, homePlan(home{"overworld", origin, way}))
		y.wantsEnd(BuildHome(), "", "")
		mine, ok := homeOf(y.Bot)
		if !ok || mine.Inwards != way {
			t.Fatal("it has no home without a bed", mine)
		}
		if state := y.Grid.At(mine.bed()); len(state.Collision) > 0 {
			t.Error("in the place of the bed:", state.Name)
		}
		y.wants("its home lacks a bed", factsOf(y.Bot).lacksBed, true)
		y.wants("nothing to repair", len(placesOf(y.Bot).brokenHome(y.Bot)), 0)
		y.Jobs.Give(alone())
		y.ticks(200)
		y.wants("clicks where no bed is", respawnAtHome(y.Bot) == nil, true)
		y.wantsEnd(bedOrder, routine.Blocked, "I cannot place my bed")

		y.Grid.Change(mine.chest(), testworld.State("chest"))
		y.gets("white_bed")
		y.wantsEnd(trip(mine.at(0, -6)), "", "")
		y.wantsEnd(bedOrder, "", "")
		y.wants("foot", y.Grid.At(mine.bed()).Name, "white_bed")
		y.wants("head", y.Grid.At(mine.bed().Add(mine.Inwards)).Name, "white_bed")
		y.wants("its home lacks a bed now", factsOf(y.Bot).lacksBed, false)
		y.wants("its own bed", placesOf(y.Bot).at(y.Bot, mine.bed().Add(mine.Inwards)).isOwn, true)
		y.Jobs.Give(alone())
		y.wants("would come back there", respawnAtHome(y.Bot) != nil || comesBackHome(y.Bot, mine), true)
	}
}

// After a restart it sees its house only when it is there again. It knows whether a bed stands in it.
func TestRemembersWhetherItsHomeHasABed(t *testing.T) {
	for hasBed, items := range map[bool]map[string]int{true: forHome, false: withoutBed} {
		y := onLot(t, testworld.Flat(), origin, items)
		y.setTime(1000)
		y.wantsEnd(BuildHome(), "", "")
		mine, _ := homeOf(y.Bot)
		if !hasBed { // an older version took it for a hole in the house
			placesOf(y.Bot).broken = map[geom.Cell]bool{mine.bed(): true}
		}
		text, err := placesOf(y.Bot).toJSON()
		if err != nil {
			t.Fatal(err)
		}
		later := onLot(t, testworld.Flat(), cellAt(25, 1, 25), nil)
		later.setTime(1000)
		for dx := -8; dx <= 8; dx++ {
			for dz := -8; dz <= 8; dz++ {
				for dy := -2; dy <= 5; dy++ {
					later.Grid.Change(mine.Entrance.Offset(dx, dy, dz), blocks.UnseenID)
				}
			}
		}
		if err := placesOf(later.Bot).fromJSON(text); err != nil {
			t.Fatal(err)
		}
		if now, ok := homeOf(later.Bot); !ok || now != mine {
			t.Errorf("with a bed: %v, it has no home after a restart", hasBed)
		}
		later.wants("lacks a bed", factsOf(later.Bot).lacksBed, !hasBed)
	}
}

// In its house it is safe at night also without a bed, and goes on with what it can do there. A bed that it gets goes in.
func TestNightInItsHomeWithoutABed(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, withoutBed)
	y.setTime(1000)
	y.wantsEnd(BuildHome(), "", "")
	mine, _ := homeOf(y.Bot)
	y.wantsEnd(trip(mine.at(3, -6)), "", "")
	did := 0
	housingOf(y.Bot).meanwhile = func(j *bot.Job) {
		did++
		j.Tick()
	}
	y.setTime(midnight)
	y.Jobs.Give(alone())
	y.ticks(600)
	y.wants("in its home", isInHome(y.Bot), true)
	y.wants("safe", y.isSafe(), true)
	y.wants("a hut", housingOf(y.Bot).hut == nil, true)
	before := did
	y.ticks(600)
	y.wants("works", did >= before+500, true)
	for range 14 {
		y.gets("dirt")
	}
	housingOf(y.Bot).meanwhile = func(*bot.Job) { routine.Fail(routine.Missing, "nothing left to do") }
	y.ticks(600)
	y.wants("in its home with nothing to do", isInHome(y.Bot), true)
	y.wants("a hut in its home", housingOf(y.Bot).hut == nil, true)
	testworld.Put(y.Grid, mine.at(2, 0), "air")
	testworld.Put(y.Grid, mine.at(2, 0).Offset(0, 1, 0), "air")
	y.ticks(1000)
	y.wants("safe with a hole in its home", y.isSafe(), true)
}

// A creeper has broken its home, and the bot plans from where it has run to. Only what is missing is needed.
func TestRepairsItsHomeFromAfar(t *testing.T) {
	for _, c := range []struct {
		what   string
		change func(y *lot, mine home)
		steps  string
		failed routine.Reason
	}{
		{"some parts are missing", func(y *lot, mine home) {
			testworld.Put(y.Grid, mine.table(), "air")
			testworld.Put(y.Grid, mine.Entrance.Sub(mine.Inwards), "air")
			testworld.Put(y.Grid, mine.Entrance.Sub(mine.Inwards).Offset(0, 1, 0), "air")
		}, "repair my home", ""},
		{"most of it is gone", func(y *lot, mine home) {
			testworld.Fill(y.Grid, mine.Entrance.Offset(-6, 0, -6), mine.Entrance.Offset(6, 4, 6), "air")
		}, "build my home", ""},
		{"there is no way", func(y *lot, mine home) {
			testworld.Put(y.Grid, mine.table(), "air")
			for far := -10; far <= 10; far++ {
				for _, side := range []geom.Cell{{X: far, Z: -10}, {X: far, Z: 10}, {X: -10, Z: far}, {X: 10, Z: far}} {
					testworld.Fill(y.Grid, mine.Entrance.Add(side), mine.Entrance.Add(side).Offset(0, 5, 0), "bedrock")
				}
			}
		}, "repair my home", routine.NoPath},
	} {
		y := onLot(t, testworld.New(5, "stone"), origin, forHome)
		y.setTime(1000)
		y.wantsEnd(BuildHome(), "", "")
		mine, _ := homeOf(y.Bot)
		y.wantsEnd(trip(mine.at(0, -40)), "", "")
		c.change(y, mine)
		for name, count := range forHome {
			for range count {
				y.gets(name)
			}
		}
		made := newPlanner().Make(context.Background(), factsOf(y.Bot), plan.Question{Has: y.Inventory.Counts(), Goals: []string{"home"}})
		if got := textsOf(made); !slices.Equal(got, []string{c.steps}) {
			t.Errorf("%s: %q", c.what, got)
		}
		if c.steps == "build my home" {
			continue
		}
		made = newPlanner().Make(context.Background(), factsOf(y.Bot), plan.Question{Has: itemCounts{"oak_planks": 9}, Goals: []string{"home"}})
		if got := textsOf(made); !slices.Contains(got, "craft crafting_table 1") || strings.Contains(strings.Join(got, ","), "bed") {
			t.Errorf("%s, with some planks: %q", c.what, got)
		}
		y.wantsEnd(bot.Order{Skill: "repair my home", Title: "repair my home", Run: repairHome}, c.failed, "")
		if now, ok := homeOf(y.Bot); now != mine || ok != (c.failed == "") {
			t.Error(c.what, now, mine, ok)
		}
	}
}

// The order ends in the middle, and the bot goes on with the same house later.
func TestGoesOnWithItsHome(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, forHome)
	y.setTime(1000)
	y.Jobs.Give(BuildHome())
	for range 3000 {
		if y.Tick(); len(y.clicked) >= 20 {
			break
		}
	}
	y.Jobs.Stop()
	y.ticks(300)
	y.wants("broken", len(y.broken), 0)
	y.Apply(protocol.PlayerPosition{Position: middle(geom.Cell{X: 14, Y: 1, Z: 14})})
	y.wantsEnd(BuildHome(), "", "")
	if _, ok := homeOf(y.Bot); !ok || len(y.broken) > 0 {
		t.Error("it is not whole, or something was taken away:", y.broken)
	}
}

func TestDoesNotBeginAHomeWithoutADoor(t *testing.T) {
	items := maps.Clone(forHome)
	delete(items, "oak_door")
	y := onLot(t, testworld.Flat(), origin, items)
	y.wantsEnd(BuildHome(), routine.Missing, "no door")
	y.wants("placed", y.placed("oak_planks"), 0)
}

// ---- the checks of a plan

func TestChecksOfAPlan(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, nil)
	view, rules := y.Grid.Freeze(), rulesFor(y.Bot)
	of := func(change func(*blueprint)) string {
		plan := homePlan(home{Dimension: "overworld", Entrance: origin, Inwards: geom.Cell{Z: 1}})
		change(plan)
		return plan.settle(t.Context(), view, rules)
	}
	without := func(is func(part) bool) func(*blueprint) {
		return func(p *blueprint) { p.parts = slices.DeleteFunc(p.parts, is) }
	}
	h := home{Entrance: origin, Inwards: geom.Cell{Z: 1}}
	for _, c := range []struct {
		name   string
		change func(*blueprint)
		wants  string
	}{
		{"as it is", func(*blueprint) {}, ""},
		{"without a wall", without(func(p part) bool { return p.cell == h.at(2, 1) }), "open"},
		{"a dark one", func(p *blueprint) {
			for i := range p.parts {
				if p.parts[i].of == torchStuff && !p.parts[i].isOutside {
					p.parts[i].cell = h.at(1, 0).Offset(0, 1, 0) // nothing holds it there
				}
			}
		}, "dark"},
		{"a cell that nobody gets to", func(p *blueprint) {
			for i := range p.parts {
				if p.parts[i].of == furnaceStuff {
					p.parts[i].cell = h.at(0, 2)
				}
				if p.parts[i].of == tableStuff {
					p.parts[i].cell = h.at(1, 3)
				}
			}
			p.parts = append(p.parts, part{cell: h.at(1, 2), of: homeStuff, isInner: true}, part{cell: h.at(1, 2).Offset(0, 1, 0), of: homeStuff, isInner: true},
				part{cell: h.at(0, 2).Offset(0, 1, 0), of: homeStuff, isInner: true})
		}, "reached"},
	} {
		if got := of(c.change); got != c.wants && (c.wants == "" || !strings.Contains(got, c.wants)) {
			t.Errorf("%s: %q instead of %q", c.name, got, c.wants)
		}
	}
}

// A door and a bed stand as the bot looks when it places them, so from beside them it must not click.
func TestLooksTheRightWay(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, nil)
	replaces, cell := replaceableBlocks(y.Bot), geom.Cell{Y: 1, Z: 2}
	for _, c := range []struct {
		from  geom.Cell
		sees  bool
		looks geom.Cell
	}{{geom.Cell{Y: 1}, true, geom.Cell{Z: 1}}, {geom.Cell{X: 3, Y: 1, Z: 1}, false, geom.Cell{Z: 1}},
		{geom.Cell{X: 3, Y: 1, Z: 1}, true, geom.Cell{X: -1}}} {
		for _, of := range []*stuff{bedStuff, doorStuff} {
			find := part{cell: cell, of: of, facing: c.looks}.finder(of.items[0], replaces)
			_, sees := find(&y.Grid.View, middle(c.from).Offset(0, eyeLevel, 0))
			y.wants(of.name, sees, c.sees)
		}
	}
}

func TestSeesItAlsoWhenItStandsABitBeside(t *testing.T) {
	onlyFrom := func(isRight func(geom.Vec) bool) finder {
		return func(_ *grid.View, eyes geom.Vec) (touch, bool) { return touch{}, isRight(eyes) }
	}
	for _, c := range []struct {
		is   func(geom.Vec) bool
		sees bool
	}{{func(geom.Vec) bool { return true }, true}, {func(eyes geom.Vec) bool { return eyes.X < 0.55 }, false},
		{func(eyes geom.Vec) bool { return eyes.Z > 0.45 }, false}} {
		if isSeen(nil, onlyFrom(c.is), middle(origin), eyeLevel) != c.sees {
			t.Error("not", c.sees)
		}
	}
}

// After a start the bot has not seen all of its house yet. It still has one, until it sees that something is missing.
func TestHasItsHomeWhenItDoesNotSeeAllOfIt(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, forHome)
	y.setTime(1000)
	y.wantsEnd(BuildHome(), "", "")
	mine, _ := homeOf(y.Bot)
	hidden := map[geom.Cell]int{}
	for dx := -8; dx <= 8; dx++ {
		for dz := -8; dz <= 8; dz++ {
			for dy := -2; dy <= 5; dy++ {
				cell := mine.Entrance.Offset(dx, dy, dz)
				was := y.Grid.At(cell).ID
				hidden[cell] = was
				y.Grid.Change(cell, blocks.UnseenID)
				if _, ok := homeOf(y.Bot); !ok {
					t.Error("no home without seeing", cell, blocks.Of(was).Name)
				}
				y.Grid.Change(cell, was)
			}
		}
	}
	for cell := range hidden {
		y.Grid.Change(cell, blocks.UnseenID)
	}
	if _, ok := homeOf(y.Bot); !ok || !factsOf(y.Bot).hasHome {
		t.Error("no home when it sees nothing of it")
	}
	y.Grid.Change(mine.table(), 0)
	if _, ok := homeOf(y.Bot); ok {
		t.Error("it sees that the table is gone")
	}
}

// A bot went on to its mine with 4 of 20 health, past its own door, and the next arrow killed it.
func TestGetsWellAgainBeforeItGoesOn(t *testing.T) {
	for _, hasHome := range []bool{true, false} {
		items := map[string]int{"dirt": 14}
		if hasHome {
			items = forHome
		}
		y := onLot(t, testworld.Flat(), origin, items)
		y.Status.GameMode, y.Status.IsKnown, y.Status.Health, y.Status.Food = bot.Survival, true, 20, 20
		y.setTime(1000)
		isSafe := func() bool { return y.isSafe() }
		if hasHome {
			y.wantsEnd(BuildHome(), "", "")
			mine, _ := homeOf(y.Bot)
			comesBackTo(y.Bot, mine.bed()) // or it would go in for that
			y.wantsEnd(trip(mine.at(3, -6)), "", "")
			isSafe = func() bool { return slices.Contains(homePlan(mine).inside, standsOn(y.Bot).cell) }
		}
		y.Jobs.Give(alone())
		y.Status.Health = 11
		y.ticks(300)
		y.wants("goes on with half of its health", isSafe(), false)
		y.Status.Health = 5
		y.ticks(700)
		y.wants("hides", isSafe(), true)
		y.Status.Health = 15
		y.ticks(200)
		y.wants("still hides", isSafe(), true)
		y.Status.Health = 16
		y.ticks(5)
		y.wants("is done", housingOf(y.Bot).isInUse, false)
		if !hasHome {
			y.ticks(700)
			y.wants("the hut is gone", y.placed("dirt"), 0)
		}
		// Hungry and with nothing to eat it does not get well, and has to look for food.
		y.Status.Health, y.Status.Food = 5, 10
		y.wants("waits for nothing", healAlone(y.Bot) == nil, true)
	}
}

// Monsters drove it off one long way again and again for four minutes. It looked after itself only where a way begins, so
// it did not eat its mutton and did not hide, and died.
func TestLooksAfterItselfWhenADangerHasDrivenItOffItsWay(t *testing.T) {
	y := onLot(t, testworld.Flat(), cellAt(-24, 1, 8), map[string]int{"dirt": 20, "mutton": 4})
	y.setTime(1000)
	says := func(health float64, food int) {
		y.Status.GameMode = bot.Survival
		y.Apply(protocol.SetHealth{Health: health, Food: food})
	}
	says(20, 20)
	goal, flights, isInDanger := cellAt(24, 1, 8), 0, false
	y.Alarm("danger", 1, func(*bot.Bot) *bot.Order {
		if !isInDanger {
			return nil
		}
		isInDanger = false
		return &bot.Order{Title: "run", Run: func(*bot.Job) {
			flights++
			y.Body.Position = y.Body.Position.Offset(-3, 0, 2)
		}}
	})
	y.Jobs.Give(bot.Order{Skill: liveAlone, Title: liveAlone, Run: func(j *bot.Job) { (&Trip{Goals: []geom.Cell{goal}}).Go(j) }})
	for range 3 {
		y.ticks(30)
		isInDanger = true
		if flights == 2 {
			says(9.8, 11)
		}
	}
	y.ticks(20)
	y.wants("flights", flights, 3)
	y.wants("eats", y.bites, 1)
	y.ticks(15)
	y.Inventory.Slots[bot.FirstRowSlot+y.Inventory.ActiveSlot].Count--
	says(9.8, 20)
	y.ticks(600)
	y.wants("hides", housingOf(y.Bot).isClosedIn(y.Bot), true)
	says(16, 20)
	y.ticks(900)
	y.wants("goes on to the end", standsOn(y.Bot).cell, goal)
}

// Among snow, slabs and rocks: it chose the side to click on, sneaked, and from lower down did not see that one any more.
// It gave up then, stood up and chose the same one again, five times.
func TestPlacesAmongAllKindsOfShapes(t *testing.T) {
	random, places, failed := rand.New(rand.NewSource(5)), 0, 0
	things := []string{"stone", "stone", "stone", "short_grass", "snow[layers=2]", "snow[layers=3]", "snow[layers=4]", "stone_slab[type=bottom]",
		"stone_slab[type=top]", "white_carpet", "torch", "oak_leaves", "dirt_path", "oak_fence", "cobblestone_stairs[facing=east,half=bottom]"}
	for range 600 {
		world := testworld.Flat()
		here := cellAt(4, 1, 4)
		for x := -3; x <= 3; x++ {
			for z := -3; z <= 3; z++ {
				for y := range 3 {
					if (x != 0 || z != 0) && random.Intn(100) < 35 {
						testworld.Put(world, here.Offset(x, y, z), things[random.Intn(len(things))])
					}
				}
			}
		}
		y := onLot(t, world, here, map[string]int{"crafting_table": 1})
		at := middle(here).Offset(random.Float64()*0.36-0.18, 0, random.Float64()*0.36-0.18)
		y.Apply(protocol.PlayerPosition{Position: at}) // it does not stand in the middle to the millimetre
		y.ticks(5)
		cell, ok := roomForBlock(y.Bot, false)
		if !ok {
			continue
		}
		if _, sees := toPlace(cell, "crafting_table", replaceableBlocks(y.Bot))(&world.View, y.Body.Eyes()); !sees {
			continue // it has to go somewhere else first
		}
		places++
		y.Jobs.Give(Place("crafting_table", cell))
		y.ticks(60)
		if world.At(cell).Name != "crafting_table" {
			failed++
		}
	}
	if places < 200 || failed > 0 {
		t.Errorf("%d of %d are not placed", failed, places)
	}
}

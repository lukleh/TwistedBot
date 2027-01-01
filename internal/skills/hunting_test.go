package skills

import (
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// herd of which the bot spares none: most of these tests have only one animal. See TestSparesTheLastTwo.
func (f *field) herd(item string) *herd {
	_, from := newHunt(f.Bot, item)
	h := from.(*herd)
	h.spares = false
	return h
}

// What can have young ones later is left. A young one is none of them, and another kind neither.
func TestSparesTheLastTwo(t *testing.T) {
	for what, c := range map[string]struct {
		cows, calves, pigs int
		isAlone, isHunted  bool
	}{"three cows": {3, 0, 0, false, true}, "two": {2, 0, 0, false, false}, "two, a calf and pigs": {2, 1, 3, false, false},
		"one": {1, 0, 0, false, false}, "one, and the bot lives alone": {1, 0, 0, true, true}} {
		f := newField(t)
		for i := range c.cows + c.calves {
			cow := f.mob(20+i, "cow", 5.5+float64(i), 0.5)
			if i >= c.cows {
				cow.Data["baby"] = true
			}
		}
		for i := range c.pigs {
			f.mob(40+i, "pig", 5.5+float64(i), 5.5)
		}
		skill := "get"
		if c.isAlone {
			skill = liveAlone
		}
		f.Jobs.Give(bot.Order{Skill: skill, Title: skill, Run: func(j *bot.Job) { j.Wait(99) }})
		f.tick()
		_, from := newHunt(f.Bot, "beef")
		h := from.(*herd)
		if _, ok := h.nearest(nil, nil); ok != c.isHunted {
			t.Errorf("%s: %v", what, ok)
		}
		if reason, why := h.whyNoMore(); !c.isHunted && (reason != routine.Refused || !strings.Contains(why, "last two")) {
			t.Errorf("%s: %s", what, why)
		}
	}
}

// Another one dies while the bot is on its way, and it leaves the last two. But it goes on when it only does not see the
// others any more.
func TestSparesTheLastTwoOnItsWay(t *testing.T) {
	for what, c := range map[string]struct {
		dies, hides bool
		spares      bool
	}{"one dies": {dies: true, spares: true}, "nothing": {}, "they are out of sight": {hides: true}} {
		f := pasture(t)
		cow := f.mob(20, "cow", 44.5, 0.5)
		others := []*bot.Entity{f.mob(21, "cow", 0.5, -12.5), f.mob(22, "cow", 3.5, -12.5)}
		for _, e := range others {
			f.Apply(now(e, "custom_name", "Berta")) // it never goes for these
		}
		f.tick()
		h := f.herd("beef")
		h.spares = true
		done := f.startsToHunt(h)
		f.until(60, func() bool { return f.Body.Position.X > 3 })
		switch {
		case c.dies:
			f.Apply(now(others[0], "health", 0.0))
			f.until(20, func() bool { return false })
			f.Apply(protocol.RemoveEntities{Entities: []int{21}})
		case c.hides:
			for _, e := range others {
				f.put(e, geom.Vec{X: -30.5, Y: 1, Z: 8.5}) // behind the wall
			}
		}
		hasForgotten := false
		f.until(900, func() bool {
			hasForgotten = hasForgotten || f.Entities.Get(21) == nil
			return len(f.attacks) > 0 || len(done) > 0
		})
		if len(f.attacks) == 0 != c.spares || hasForgotten != (c.dies || c.hides) || h.isUnreachable(cow) {
			t.Errorf("%s: %d blows, at %v, forgotten: %v", what, len(f.attacks), f.Body.Position, hasForgotten)
		}
	}
}

func TestWhatIsCaught(t *testing.T) {
	for item, is := range map[string]bool{"meat": true, "beef": true, "feather": true, "white_wool": true, "black_wool": true,
		"cooked_beef": false, "oak_log": false, "steel_wool": false, "wool": false} {
		if isCaught(item) != is {
			t.Error(item, !is)
		}
	}
	f := newField(t)
	want, _ := newHunt(f.Bot, meat)
	if !want.isItem(protocol.Stack{Item: protocol.ItemNamed("mutton"), Count: 1}) || want.isItem(protocol.Stack{Item: protocol.ItemNamed("leather"), Count: 1}) {
		t.Error("meat")
	}
}

func TestWhichAnimals(t *testing.T) {
	const white, red = 0, 14
	for _, c := range []struct {
		item, animal string
		change       func(*bot.Entity)
		is           bool
	}{
		{"beef", "cow", nil, true}, {"leather", "mooshroom", nil, true}, {"beef", "pig", nil, false}, {meat, "rabbit", nil, true},
		{"beef", "cow", func(e *bot.Entity) { e.Data["baby"] = true }, false},
		{"beef", "cow", func(e *bot.Entity) { e.Data["custom_name"] = "Berta" }, false},
		{"beef", "cow", func(e *bot.Entity) { e.IsOnLead = true }, false},
		{"white_wool", "sheep", nil, true},
		{"white_wool", "sheep", func(e *bot.Entity) { e.Data["wool"] = red }, false},
		{"red_wool", "sheep", func(e *bot.Entity) { e.Data["wool"] = red }, true},
		{"red_wool", "sheep", func(e *bot.Entity) { e.Data["wool"] = red | shearedWool }, false},
		{"mutton", "sheep", func(e *bot.Entity) { e.Data["wool"] = white | shearedWool }, true},
	} {
		f := newField(t)
		e := f.mob(20, c.animal, 5.5, 0.5)
		if c.change != nil {
			c.change(e)
		}
		if _, ok := f.herd(c.item).nearest(nil, nil); ok != c.is {
			t.Errorf("%s from %s %v: %v", c.item, c.animal, e.Data, ok)
		}
	}
}

// The planner knows of those that the bot can go for: not of those too far away, nor of those that it could not get to or has lost.
func TestPlansWithTheAnimalsInSight(t *testing.T) {
	f := newField(t)
	if now := factsOf(f.Bot); now.seesMeat || len(now.sheep) > 0 {
		t.Error(now.sheep)
	}
	f.mob(20, "sheep", seenFrom+9, 0.5)
	if now := factsOf(f.Bot); now.seesMeat || len(now.sheep) > 0 {
		t.Error("too far away", now.sheep)
	}
	near := f.mob(21, "sheep", 5.5, 0.5)
	if now := factsOf(f.Bot); !now.seesMeat || now.sheep["white_wool"] != 1 {
		t.Error("beside it", now.sheep)
	}
	dangersOf(f.Bot).of(near).outOfReachUntil = f.Ticks + 9
	if now := factsOf(f.Bot); now.seesMeat || len(now.sheep) > 0 {
		t.Error("it cannot get there", now.sheep)
	}
	dangersOf(f.Bot).of(near).outOfReachUntil = 0
	f.herd(meat).hasLost(near)
	if now := factsOf(f.Bot); now.seesMeat || len(now.sheep) > 0 {
		t.Error("it has lost that one and not seen it since", now.sheep)
	}
	f.Status.IsKnown, f.Status.GameMode, f.Status.Food = true, bot.Survival, 7
	if now := factsOf(f.Bot); !now.isShortOfFood() {
		t.Error("it is hungry and has nothing", now.stomach, now.food)
	}
}

func TestRoomForMeat(t *testing.T) {
	for _, c := range []struct {
		empty, beef int
		lying       map[string]int
		is          bool
	}{{0, 63, nil, true}, {0, 64, nil, false}, {1, 64, nil, true}, {0, 60, map[string]int{"beef": 4}, false},
		{1, 64, map[string]int{"leather": 2}, false}, {2, 64, map[string]int{"leather": 2}, true}} {
		f := newField(t)
		for slot := bot.MainSlot + c.empty; slot < bot.OffhandSlot; slot++ {
			f.has(slot, "stone_sword")
		}
		f.Inventory.Slots[bot.OffhandSlot-1] = protocol.Stack{Item: protocol.ItemNamed("beef"), Count: c.beef}
		f.mob(20, "cow", 5.5, 0.5)
		h := f.herd("beef")
		if _, ok := h.nearest(nil, c.lying); ok != c.is {
			t.Errorf("%+v: %v", c, ok)
		}
		if reason, _ := h.whyNoMore(); !c.is && reason != routine.Refused {
			t.Error(reason)
		}
	}
}

// hunts one animal and returns whether that was possible.
func (f *field) hunts(item string, ticks int) (ok, isOver bool) {
	h := f.herd(item)
	f.Jobs.Give(bot.Order{Skill: "hunt", Title: "hunt", Run: func(j *bot.Job) {
		if _, found := h.nearest(j, nil); found {
			_, ok = h.get(j)
		}
		isOver = true
	}})
	for range ticks {
		if f.run(1); isOver {
			break
		}
	}
	return ok, isOver
}

func TestHunts(t *testing.T) {
	f := newField(t)
	f.has(bot.FirstRowSlot, "iron_sword")
	f.mob(20, "cow", 12.5, 0.5)
	done := make(chan bool, 1)
	h := f.herd("beef")
	f.Jobs.Give(bot.Order{Skill: "hunt", Title: "hunt", Run: func(j *bot.Job) {
		h.nearest(j, nil)
		_, ok := h.get(j)
		done <- ok
	}})
	for range 200 {
		if f.run(1); len(f.attacks) == 2 { // 10 of health
			f.Apply(protocol.RemoveEntities{Entities: []int{20}})
		}
	}
	if len(done) == 0 || !<-done {
		t.Error("it is not dead", f.attacks, f.Body.Position)
	}
}

// Somebody keeps the animals there. The bot could open the door, a cow cannot.
func TestLeavesAPen(t *testing.T) {
	for _, isClosed := range []bool{true, false} {
		f := newField(t)
		testworld.Fill(f.Grid, geom.Cell{X: -3, Y: 1, Z: 3}, geom.Cell{X: 3, Y: 3, Z: 9}, "stone")
		testworld.Fill(f.Grid, geom.Cell{X: -2, Y: 1, Z: 4}, geom.Cell{X: 2, Y: 2, Z: 8}, "air")
		doorway := geom.Cell{Y: 1, Z: 3}
		testworld.Put(f.Grid, doorway, door)
		testworld.Put(f.Grid, doorway.Offset(0, 1, 0), strings.Replace(door, "lower", "upper", 1))
		if !isClosed {
			f.click(doorway)
		}
		f.mob(20, "cow", 0.5, 7.5)
		f.hunts("beef", 200)
		if hits := len(f.attacks); hits > 0 == isClosed {
			t.Error(isClosed, hits, f.Body.Position)
		}
	}
}

// A sword also hits who stands beside. With an axe or the hand the bot hits only the one that it wants.
func TestTakesNoSwordWhenSomebodyIsBeside(t *testing.T) {
	for _, c := range []struct {
		z    float64
		held string
	}{{1.5, ""}, {5.5, "iron_sword"}} {
		f := newField(t)
		f.has(bot.FirstRowSlot, "iron_sword")
		f.mob(20, "cow", 2.5, 0.5)
		f.mob(21, "villager", 2.5, c.z)
		f.hunts("beef", 30)
		if held := f.Inventory.Held(); len(f.attacks) == 0 || held.IsEmpty() != (c.held == "") {
			t.Error(c, f.attacks, held)
		}
	}
}

// The ground between them is out of view, as behind a hill. The bot goes there and sees the way, or a fence.
func TestHuntsWhereItDoesNotSeeTheWay(t *testing.T) {
	for _, isKept := range []bool{false, true} {
		f := newField(t)
		f.has(bot.FirstRowSlot, "iron_sword")
		f.mob(20, "cow", 28.5, 0.5)
		if isKept {
			testworld.Fill(f.Grid, geom.Cell{X: 26, Y: 1, Z: -2}, geom.Cell{X: 31, Y: 1, Z: 3}, "oak_fence")
			testworld.Fill(f.Grid, geom.Cell{X: 27, Y: 1, Z: -1}, geom.Cell{X: 30, Y: 1, Z: 2}, "air")
		}
		hidden := map[geom.Cell]int{}
		for x := 14; x < 40; x++ {
			for z := -40; z < 40; z++ {
				for y := range 4 {
					cell := geom.Cell{X: x, Y: y, Z: z}
					hidden[cell] = f.Grid.At(cell).ID
					f.Grid.Change(cell, blocks.UnseenID)
				}
			}
		}
		h, ok, isOver := f.herd("beef"), false, false
		f.Jobs.Give(bot.Order{Skill: "hunt", Title: "hunt", Run: func(j *bot.Job) {
			h.nearest(j, nil)
			_, ok = h.get(j)
			isOver = true
		}})
		for range 600 {
			if f.Body.Position.X > 10 {
				for cell, state := range hidden {
					f.Grid.Change(cell, state)
				}
				clear(hidden)
			}
			if f.run(1); len(f.attacks) == 2 {
				f.Apply(protocol.RemoveEntities{Entities: []int{20}})
			}
			if isOver {
				break
			}
		}
		if ok == isKept || len(f.attacks) > 0 == isKept || len(hidden) > 0 {
			t.Error(isKept, ok, f.attacks, f.Body.Position)
		}
	}
}

// ---- out of sight

// ownEyes is a field in the world, where the bot sees with its own eyes. The server sends it all blocks and animals.
func ownEyes(t *testing.T, world *grid.Grid) *field {
	f := newField(t)
	f.Game = protocol.NewGame(func(name string, body []byte) {
		switch name {
		case "attack":
			f.attacks = append(f.attacks, wire.NewReader(body).VarInt())
		case "use_item_on":
			r := wire.NewReader(body)
			r.VarInt()
			f.clicks++
			cell := r.Position()
			state := f.Grid.At(cell)
			if state.Property("half") == "upper" {
				cell.Y--
			}
			f.turns(cell, state.IsClosedDoor)
			f.Acknowledged++
		}
	}, func(event protocol.Event, err error) { t.Errorf("%T: %v", event, err) })
	f.Apply(protocol.Login{Entity: 1, Dimension: protocol.Dimension{Name: "overworld", MinY: -64}})
	for _, column := range world.Columns() {
		f.Apply(protocol.LevelChunk{Chunk: world.Chunk(column)})
	}
	f.Apply(protocol.PlayerPosition{Position: geom.Vec{X: 0.5, Y: 1, Z: 0.5}})
	f.has(bot.FirstRowSlot, "iron_sword")
	f.Status.GameMode, f.Status.IsKnown, f.Status.Health, f.Status.Food = bot.Survival, true, 20, 20
	for end := f.Looks() + 3; f.Looks() < end; {
		f.tick()
	}
	return f
}

// turns the door, and the server says so.
func (f *field) turns(cell geom.Cell, isOpen bool) {
	now := door
	if isOpen {
		now = strings.Replace(door, "open=false", "open=true", 1)
	}
	f.Apply(protocol.BlocksChanged{Changes: []protocol.BlockChange{{Cell: cell, State: testworld.State(now)},
		{Cell: cell.Offset(0, 1, 0), State: testworld.State(strings.Replace(now, "lower", "upper", 1))}}})
}

// room of stone with a roof and a closed door.
func room(world *grid.Grid, low, high, doorway geom.Cell) {
	testworld.Fill(world, low, high, "stone")
	testworld.Fill(world, low.Offset(1, 0, 1), high.Offset(-1, -1, -1), "air")
	testworld.Put(world, doorway, door)
	testworld.Put(world, doorway.Offset(0, 1, 0), strings.Replace(door, "lower", "upper", 1))
}

// pasture is a field with a high wall to the south of the bot, up to x 40.
func pasture(t *testing.T) *field {
	world := testworld.New(4, "stone")
	testworld.Fill(world, geom.Cell{X: -40, Y: 1, Z: 4}, geom.Cell{X: 40, Y: 5, Z: 4}, "stone")
	return ownEyes(t, world)
}

// until the function says that it is enough, or so many ticks have passed.
func (f *field) until(ticks int, isEnough func() bool) bool {
	for range ticks {
		if f.tick(); isEnough() {
			return true
		}
	}
	return false
}

// hunt with the herd, as one try of an order. The channel gets whether it was of use.
func (f *field) startsToHunt(h *herd) chan bool {
	done := make(chan bool, 1)
	f.Jobs.Give(bot.Order{Skill: "hunt", Title: "hunt", Run: func(j *bot.Job) {
		_, ok := h.get(j)
		done <- ok
	}})
	return done
}

// The cow has gone round the end of the wall. It is out of sight for longer than the bot remembers an animal, and stands
// behind the corner: the bot goes to where it was, sees it again and gets it.
func TestGoesOnAfterAnAnimalOutOfSight(t *testing.T) {
	f := pasture(t)
	cow := f.mob(20, "cow", 44.5, 2.5)
	f.tick()
	done := f.startsToHunt(f.herd("beef"))
	f.until(20, func() bool { return f.Body.Position.X > 2 })
	f.put(cow, geom.Vec{X: 36.5, Y: 1, Z: 8.5})
	hasForgotten := false
	f.until(900, func() bool {
		hasForgotten = hasForgotten || f.Entities.Get(20) == nil
		return len(f.attacks) > 0 || len(done) > 0
	})
	if !hasForgotten || len(f.attacks) == 0 {
		t.Error("forgotten:", hasForgotten, "hit:", len(f.attacks), "at", f.Body.Position)
	}
}

// The server says where the cow is, but the bot has not seen it go there. It looks where it saw it last, and has lost it.
func TestDoesNotKnowWhereAnAnimalHasGone(t *testing.T) {
	f := pasture(t)
	h, was := f.herd("beef"), geom.Vec{X: 5.5, Y: 1, Z: -14.5}
	cow := f.mob(20, "cow", was.X, was.Z)
	f.tick()
	done := f.startsToHunt(h)
	f.until(20, func() bool { return f.Body.Position.Z < -1 })
	hidden := geom.Vec{X: -30.5, Y: 1, Z: 30.5}
	f.put(cow, hidden)
	nearest := was.Distance(f.Body.Position)
	f.until(900, func() bool {
		nearest = min(nearest, was.Distance(f.Body.Position))
		return len(done) > 0
	})
	if len(done) == 0 || <-done || nearest > 1.5 || f.Body.Position.Distance(was) > 3 {
		t.Fatal("it has not looked where the cow was:", nearest, f.Body.Position)
	}
	if h.next() != nil {
		t.Error("it hunts what it does not see")
	}

	// It has not cost much yet, so the bot hunts it when it sees it again, but others go first.
	f.put(cow, was.Offset(6, 0, 0))
	f.until(5, func() bool { return false })
	if h.next() != cow {
		t.Error("it does not hunt it again")
	}
	other := f.mob(21, "cow", was.X-20, was.Z)
	f.tick()
	if h.next() != other {
		t.Error("the one that it has lost goes first")
	}
	f.Apply(protocol.RemoveEntities{Entities: []int{21}})
	h.hasLost(cow)
	f.until(5, func() bool { return false })
	if h.next() != nil {
		t.Error("it starts over and over")
	}
	f.Ticks += unreachableTicks
	f.until(5, func() bool { return false })
	if h.next() != cow {
		t.Error("that is not for ever")
	}
}

// Somebody keeps the cow in a barn. Through one window the bot sees her and not all of the barn, and on the way round it
// to the door it does not see her. The door can be closed only when the bot is on the way through it.
func TestOpensNoDoorToAnAnimalThatIsKept(t *testing.T) {
	for _, isOpen := range []bool{false, true} {
		f := barn(t)
		doorway := geom.Cell{X: 21, Y: 1, Z: 4}
		f.turns(doorway, isOpen)
		f.mob(20, "cow", 19.5, -1.8)
		f.tick()
		done := f.startsToHunt(f.herd("beef"))
		f.until(1500, func() bool {
			if isOpen && f.Body.Position.Z > 5 && f.Body.Position.Distance(middle(doorway)) < 2.5 {
				f.turns(doorway, false) // somebody closes it
				isOpen = false
			}
			return len(f.attacks) > 0 || len(done) > 0
		})
		if len(done) == 0 || <-done || len(f.attacks) > 0 || f.clicks > 0 || isOpen {
			t.Error("clicks:", f.clicks, "hit:", len(f.attacks), "at", f.Body.Position, "open:", isOpen)
		}
	}
}

func barn(t *testing.T) *field {
	world := testworld.New(4, "stone")
	room(world, geom.Cell{X: 17, Y: 1, Z: -4}, geom.Cell{X: 25, Y: 4, Z: 4}, geom.Cell{X: 21, Y: 1, Z: 4})
	testworld.Fill(world, geom.Cell{X: 18, Y: 1, Z: 0}, geom.Cell{X: 20, Y: 3, Z: 0}, "stone")
	testworld.Put(world, geom.Cell{X: 17, Y: 2, Z: -2}, "glass")
	for _, x := range []int{20, 22} {
		testworld.Fill(world, geom.Cell{X: x, Y: 1, Z: 4}, geom.Cell{X: x, Y: 2, Z: 4}, "glass")
	}
	return ownEyes(t, world)
}

// Its own door is no such door. From the house the bot sees a cow through a gap in a wall, and hardly any ground around
// her. Then she goes behind that wall.
func TestGoesOutOfItsHouseToHunt(t *testing.T) {
	world := testworld.New(4, "stone")
	room(world, geom.Cell{X: -3, Y: 1, Z: -3}, geom.Cell{X: 3, Y: 4, Z: 3}, geom.Cell{Y: 1, Z: 3})
	testworld.Put(world, geom.Cell{X: 3, Y: 2, Z: 0}, "glass")
	for _, x := range []int{-1, 1} {
		testworld.Fill(world, geom.Cell{X: x, Y: 1, Z: 3}, geom.Cell{X: x, Y: 2, Z: 3}, "glass")
	}
	testworld.Fill(world, geom.Cell{X: 10, Y: 1, Z: -20}, geom.Cell{X: 10, Y: 4, Z: 20}, "stone")
	testworld.Fill(world, geom.Cell{X: 10, Y: 1, Z: 0}, geom.Cell{X: 10, Y: 2, Z: 0}, "air")
	f := ownEyes(t, world)
	cow := f.mob(20, "cow", 16.5, 0.5)
	f.tick()
	done := f.startsToHunt(f.herd("beef"))
	f.until(2, func() bool { return false })
	f.put(cow, geom.Vec{X: 16.5, Y: 1, Z: 9.5})
	f.until(900, func() bool { return len(f.attacks) > 0 || len(done) > 0 })
	if len(f.attacks) == 0 {
		t.Error("clicks:", f.clicks, "at", f.Body.Position)
	}
}

// From a house it does not run on through the door of a barn before the house.
func TestDecidesAtEachDoor(t *testing.T) {
	f := newField(t)
	room(f.Grid, geom.Cell{X: -3, Y: 1, Z: -3}, geom.Cell{X: 3, Y: 4, Z: 3}, geom.Cell{Y: 1, Z: 3})
	room(f.Grid, geom.Cell{X: -3, Y: 1, Z: 6}, geom.Cell{X: 3, Y: 4, Z: 12}, geom.Cell{Y: 1, Z: 6})
	cow, way := f.mob(20, "cow", 0.5, 10.5), []geom.Cell{}
	for z := range 10 {
		way = append(way, geom.Cell{Y: 1, Z: z})
	}
	f.tick()
	f.Jobs.Give(bot.Order{Skill: "hunt", Title: "hunt", Run: func(j *bot.Job) {
		h := f.herd("beef")
		if part, ok := h.uptoDoor(j, way, cow, animalKinds[cow.Type]); !ok || len(part) != 4 {
			t.Error("from the house:", part, ok)
		}
		if _, ok := h.uptoDoor(j, way[4:], cow, animalKinds[cow.Type]); ok {
			t.Error("it goes into the barn")
		}
		way = nil
	}})
	if f.until(50, func() bool { return way == nil }); way != nil {
		t.Error("it has not decided")
	}
}

// Lost once it is dearer than another one, but not too far away.
func TestHuntsALostAnimalAgainFromAfar(t *testing.T) {
	f := newField(t)
	cow := f.mob(20, "cow", 40.5, 0.5)
	f.run(2)
	h := f.herd("beef")
	h.hasLost(cow)
	if h.next() != nil {
		t.Error("it hunts one that it has not seen again")
	}
	f.run(2)
	if h.next() != cow {
		t.Error("it does not hunt the only one that it sees")
	}
	other := f.mob(21, "cow", -50.5, 0.5)
	f.run(2)
	if h.next() != other {
		t.Error("the one that it has lost goes first")
	}
	f.Apply(protocol.RemoveEntities{Entities: []int{21}})
	h.hasLost(cow)
	f.run(2)
	if h.next() != nil {
		t.Error("it starts over and over")
	}
}

// On the way to where it has seen one last it comes past another one.
func TestTakesTheAnimalThatItSeesFirst(t *testing.T) {
	f := pasture(t)
	h := f.herd("beef")
	cow := f.mob(20, "cow", 44.5, 2.5)
	f.tick()
	done := f.startsToHunt(h)
	f.until(20, func() bool { return f.Body.Position.X > 2 })
	f.put(cow, geom.Vec{X: 36.5, Y: 1, Z: 8.5})
	f.until(105, func() bool { return f.Body.Position.X > 22 })
	other := f.mob(21, "cow", f.Body.Position.X+4, -3.5)
	f.until(200, func() bool { return len(done) > 0 }) // it stops, and may have to wait for a look on another thread
	if len(done) == 0 || h.next() != other || f.Body.Position.X > other.Position().X {
		t.Error("it goes past the other one, at", f.Body.Position)
	}
	if dangersOf(f.Bot).about(cow).inVain != 0 {
		t.Error("it has not looked for the first one, but counts it as lost")
	}
}

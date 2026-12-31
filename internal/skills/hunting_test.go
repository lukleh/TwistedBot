package skills

import (
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

func (f *field) herd(item string) *herd {
	_, from := newHunt(f.Bot, item)
	return from.(*herd)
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

// pasture is a field with a high wall to the north of the bot, up to x 40. The bot sees with its own eyes there,
// and the server sends it all animals.
func pasture(t *testing.T) *field {
	world := testworld.New(4, "stone")
	testworld.Fill(world, geom.Cell{X: -40, Y: 1, Z: 4}, geom.Cell{X: 40, Y: 5, Z: 4}, "stone")
	f := newField(t)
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

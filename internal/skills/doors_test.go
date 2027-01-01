package skills

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// The room is 2 cells wide and 4 long, with the doorway in the middle of its northern wall. All mobs come from there.
var (
	doorway    = geom.Cell{Y: 1}
	behindDoor = geom.Cell{Y: 1, Z: 1}
	outsideIt  = geom.Vec{X: 0.5, Y: 1, Z: -3.9} // 5.4 blocks from there, as in the live run
)

const (
	openDoor = "oak_door[facing=south,half=lower,hinge=left,open=true,powered=false]"
	openGate = "oak_fence_gate[facing=south,open=true,powered=false,in_wall=false]"
)

// roomWith walls of the block, and in the doorway a door, a gate or something else.
func roomWith(wall, inDoorway string) *grid.Grid {
	world := testworld.New(5, "stone")
	testworld.Fill(world, geom.Cell{X: -1, Y: 1}, geom.Cell{X: 2, Y: 3, Z: 5}, wall)
	testworld.Fill(world, geom.Cell{Y: 1, Z: 1}, geom.Cell{X: 1, Y: 2, Z: 4}, "air")
	if wall != "stone" {
		testworld.Fill(world, geom.Cell{X: -1, Y: 2}, geom.Cell{X: 2, Y: 3, Z: 5}, "air")
	}
	testworld.Put(world, doorway, inDoorway)
	testworld.Put(world, doorway.Offset(0, 1, 0), "air")
	if strings.Contains(inDoorway, "_door[") {
		testworld.Put(world, doorway.Offset(0, 1, 0), strings.Replace(inDoorway, "lower", "upper", 1))
	}
	return world
}

// widen the room to 5 cells, with space for a fight in it.
func widen(world *grid.Grid, wall, inDoorway string) *grid.Grid {
	testworld.Fill(world, geom.Cell{X: -3, Y: 1}, geom.Cell{X: 3, Y: 1, Z: 5}, wall)
	if wall == "stone" {
		testworld.Fill(world, geom.Cell{X: -3, Y: 2}, geom.Cell{X: 3, Y: 3, Z: 5}, wall)
	}
	testworld.Fill(world, geom.Cell{X: -2, Y: 1, Z: 1}, geom.Cell{X: 2, Y: 2, Z: 4}, "air")
	testworld.Put(world, doorway.Offset(0, 1, 0), "air")
	(&field{game: &game{Bot: &bot.Bot{Grid: world}}}).door(inDoorway)
	return world
}

func (f *field) isOpen() bool { return f.Grid.At(doorway).Property("open") == "true" }

// comes after the bot over the way that it has, as the official server moves it: through no closed door. It returns how
// near it got with nothing between them.
func (f *field) comes(ticks int, e *bot.Entity) (nearest float64) {
	nearest = 100
	kind := mobKinds[e.Type]
	for range ticks {
		f.tick()
		if sees(&f.Grid.View, f.Body.Eyes(), e.Position(), kind) {
			nearest = min(nearest, e.Position().Distance(f.Body.Position))
		}
		here, start := standsOn(f.Bot), e.Position().Cell()
		if !here.found || here.cell == start {
			continue
		}
		way := path.Find(context.Background(), &f.Grid.View, path.Query{Start: start, Goals: []geom.Cell{here.cell},
			Price: asAnAnimal, Forbids: because(noAnimalOpens)}).Way
		if len(way) > 1 {
			step := middle(way[1]).Sub(e.Position())
			f.put(e, e.Position().Add(step.Mul(min(1, kind.pace(e)/max(step.Size(), 0.01)))))
		}
	}
	return nearest
}

// The bot had opened its door to throw rubble out. It ran to the back of the room from a creeper that came, and left it
// open; the creeper came in and exploded.
func TestShutsTheDoorOnACreeper(t *testing.T) {
	for _, name := range []string{"creeper", "zombie", "skeleton", "spider"} {
		f := fieldAt(t, roomWith("stone", openDoor), behindDoor)
		e := f.mobAt(20, name, outsideIt)
		if name == "spider" {
			f.hitBy(20)
		}
		nearest := f.comes(200, e)
		if f.isOpen() || nearest < 3.5 {
			t.Errorf("%s: the door is open: %v, it came as near as %.1f", name, f.isOpen(), nearest)
		}
		if f.clicks = 0; f.isBusy() {
			t.Error(name, "it is still afraid behind the closed door")
		}
	}
}

// From the back of the room it goes to the door first, as long as there is time for that.
func TestGoesToTheDoorWhenThereIsTime(t *testing.T) {
	for _, c := range []struct {
		z      float64 // of the mob
		isShut bool
	}{{-3.3, true}, {-1.2, false}} {
		f := fieldAt(t, roomWith("stone", openDoor), geom.Cell{Y: 1, Z: 3})
		f.mob(20, "creeper", 0.5, c.z)
		f.run(40)
		if f.isOpen() == c.isShut {
			t.Errorf("the creeper is at %v, the door is open: %v", c.z, f.isOpen())
		}
	}
}

// It comes in from outside when that is the safe side of the door.
func TestGoesInAndShutsTheDoor(t *testing.T) {
	f := fieldAt(t, roomWith("stone", openDoor), geom.Cell{Y: 1, Z: -1})
	f.comes(100, f.mob(20, "creeper", 0.5, -7))
	if f.isOpen() || f.Body.Position.Z < 1 {
		t.Error("the door is open:", f.isOpen(), "and the bot at", f.Body.Position)
	}
}

// It goes out and shuts it in.
func TestShutsTheDoorOnACreeperInside(t *testing.T) {
	f := fieldAt(t, roomWith("stone", openDoor), behindDoor)
	if f.comes(100, f.mob(20, "creeper", 0.5, 4.4)); f.isOpen() || f.Body.Position.Z > 0 {
		t.Error("the door is open:", f.isOpen(), "and the bot at", f.Body.Position)
	}
}

func TestLeavesTheDoorOpen(t *testing.T) {
	for what, c := range map[string]struct {
		mob  string
		z    float64
		with func(f *field)
	}{
		"there is another way in": {"creeper", -3.9, func(f *field) {
			testworld.Fill(f.Grid, geom.Cell{X: -1, Y: 1, Z: 4}, geom.Cell{X: -1, Y: 2, Z: 4}, "air")
		}},
		"it stands in the door":        {"creeper", 0.5, func(f *field) { f.put(f.Entities.Get(20), geom.Vec{X: 0.5, Y: 1, Z: 0.4}) }},
		"it opens doors":               {"vindicator", -3.9, func(*field) {}},
		"a small one gets through":     {"zombie", -3.9, func(f *field) { f.Entities.Get(20).Data["baby"] = true; f.hole() }},
		"nobody closes iron":           {"creeper", -3.9, func(f *field) { f.door(strings.Replace(openDoor, "oak", "iron", 1)) }},
		"an archer shoots in anyway":   {"skeleton", -3.9, func(f *field) { f.door(openGate) }},
		"the player needs help":        {"zombie", -3.9, func(f *field) { f.isGuard(2.5, -4) }},
		"somebody is in the door":      {"creeper", -3.9, func(f *field) { f.boss(0.5, 0.5) }},
		"the bot is outside, far away": {"creeper", -3.9, func(f *field) { f.Body.Position = geom.Vec{X: 0.5, Y: 1, Z: -8.5} }},
	} {
		f := fieldAt(t, roomWith("stone", openDoor), behindDoor)
		f.mob(20, c.mob, 0.5, c.z)
		c.with(f)
		if f.run(40); latchOf(f.Bot, doorway) != nil { // it may close it behind itself when it runs out
			t.Error(what, "but it shuts the door")
		}
	}
}

// hole in the wall beside the door, half a block high and at the height of the eyes.
func (f *field) hole() {
	testworld.Put(f.Grid, geom.Cell{X: 1, Y: 1}, "oak_slab[type=bottom]")
	testworld.Put(f.Grid, geom.Cell{X: 1, Y: 2}, "air")
	testworld.Put(f.Grid, geom.Cell{X: 1, Y: 3}, "air")
	testworld.Put(f.Grid, geom.Cell{X: 1, Y: 2}, "oak_slab[type=top]")
}

func (f *field) door(state string) {
	testworld.Put(f.Grid, doorway, state)
	if !strings.Contains(state, "_door[") {
		return
	}
	testworld.Put(f.Grid, doorway.Offset(0, 1, 0), strings.Replace(state, "lower", "upper", 1))
}

// isGuard with a sword, of a player who is there.
func (f *field) isGuard(x, z float64) {
	f.has(bot.FirstRowSlot, "iron_sword")
	f.boss(x, z)
}

// shutOnes are the doors that the bot has shut on somebody.
func shutOnes(b *bot.Bot) (n int) {
	for _, d := range latchesOf(b) {
		if d.isShut {
			n++
		}
	}
	return n
}

// Without a weapon it is of no help to the player outside, who can open the door.
func TestShutsTheDoorWhenItCannotHelp(t *testing.T) {
	f := fieldAt(t, roomWith("stone", openDoor), behindDoor)
	f.boss(2.5, -4)
	f.mob(20, "zombie", 0.5, -3.9)
	if f.run(40); shutOnes(f.Bot) != 1 { // it also closes it behind itself when it runs out
		t.Error("the door is open:", f.isOpen(), "and the bot at", f.Body.Position)
	}
}

// Behind its closed door it goes out to the player who has a creeper there, from a room in which it has space.
func TestComesOutForACreeperAtThePlayer(t *testing.T) {
	f := fieldAt(t, widen(roomWith("stone", door), "stone", door), geom.Cell{Y: 1, Z: 3})
	f.isGuard(0.5, -1.5)
	f.mob(20, "creeper", 0.5, -4.5)
	for range 200 {
		f.tick()
	}
	if len(f.attacks) < 5 {
		t.Error("it hit the creeper", len(f.attacks), "times, the door is open:", f.isOpen())
	}
}

// No creeper goes for a player in creative, so the one that stands beside them comes in to the bot.
func TestWaitsForACreeperBesideAPlayerInCreative(t *testing.T) {
	f := fieldAt(t, widen(roomWith("stone", door), "stone", door), geom.Cell{Y: 1, Z: 2})
	f.isGuard(0.5, -3.5)
	f.Apply(protocol.PlayerInfoUpdate{Players: []protocol.PlayerInfo{{UUID: wire.UUID{1}, Name: "Boss", GameMode: int(bot.Creative)}}})
	f.mob(20, "creeper", 0.5, -2.5)
	f.Jobs.Give(trip(geom.Cell{Y: 1, Z: -8}))
	for range 200 {
		f.tick()
	}
	if f.clicks > 0 {
		t.Error("it opens the door")
	}
}

// Inside with the bot the player is as safe as it is.
func TestShutsTheDoorWithThePlayerInside(t *testing.T) {
	f := fieldAt(t, roomWith("stone", openDoor), behindDoor)
	f.isGuard(1.5, 4.5)
	f.mob(20, "zombie", 0.5, -3.9)
	if f.run(40); f.isOpen() {
		t.Error("the door is open")
	}
}

// Behind its closed door it hears that the player needs help, opens it and goes there.
func TestComesOutToHelpThePlayer(t *testing.T) {
	f := fieldAt(t, roomWith("stone", door), behindDoor)
	f.isGuard(0.5, -8)
	f.mob(20, "zombie", 2.5, -8)
	for range 400 {
		if f.tick(); len(f.attacks) > 0 {
			return
		}
	}
	t.Error("it is at", f.Body.Position, "and the door is open:", f.isOpen())
}

// A gate keeps a creeper out too. The ways of the bot lead through no closed gate, so it opens it again.
func TestShutsAGateAndOpensItAgain(t *testing.T) {
	f := fieldAt(t, roomWith("oak_fence", openGate), geom.Cell{Y: 1, Z: 3})
	e := f.mob(20, "creeper", 0.5, -3.4)
	f.run(60)
	if f.isOpen() {
		t.Fatal("the gate is open")
	}
	f.put(e, geom.Vec{X: 0.5, Y: 1, Z: -30})
	if outcome := f.ends(trip(geom.Cell{Y: 1, Z: 4}), 200); outcome.Reason != "" { // it is not in a hurry to open it
		t.Error(outcome.Detail)
	}
	f.run(firstHold)
	f.ends(trip(geom.Cell{Y: 1, Z: -4}), 400)
	f.wantsAt(geom.Cell{Y: 1, Z: -4})
}

// A trapdoor over a hole, through which the mob would fall to the bot.
func TestShutsATrapdoor(t *testing.T) {
	const open = "oak_trapdoor[facing=north,half=bottom,open=true,powered=false]"
	world := testworld.New(5, "stone")
	testworld.Fill(world, geom.Cell{X: -8, Y: 1, Z: -8}, geom.Cell{X: 8, Y: 3, Z: 8}, "stone")
	testworld.Fill(world, geom.Cell{Y: 1, Z: 0}, geom.Cell{Y: 2, Z: 3}, "air")
	testworld.Put(world, geom.Cell{Y: 3}, open)
	f := fieldAt(t, world, geom.Cell{Y: 1, Z: 1})
	f.mobAt(20, "creeper", geom.Vec{X: 0.5, Y: 4, Z: -2})
	f.hitBy(20) // it does not see it from there
	if f.run(30); f.Grid.At(geom.Cell{Y: 3}).Property("open") != "false" {
		t.Error("the trapdoor is open")
	}
}

// With a danger right behind it the bot does not open its door, and goes on when it is gone. Without one it does not wait.
func TestWaitsBehindTheDoorUntilTheDangerIsGone(t *testing.T) {
	outside := geom.Cell{Y: 1, Z: -4}
	f := fieldAt(t, roomWith("stone", door), geom.Cell{Y: 1, Z: 2})
	f.ends(trip(outside), 100)

	f = fieldAt(t, roomWith("stone", door), geom.Cell{Y: 1, Z: 2})
	e := f.mob(20, "creeper", 0.5, -2.5)
	f.Jobs.Give(trip(outside))
	if f.run(200); f.clicks > 0 {
		t.Error("it opens the door to a creeper")
	}
	f.put(e, geom.Vec{X: 30, Y: 1, Z: 30})
	for range 200 {
		f.tick()
	}
	f.wantsAt(outside)
}

// It does not wait for ever, and does not open and close all the time: what is still there makes it wait longer.
func TestDoesNotOpenAndCloseForEver(t *testing.T) {
	f := fieldAt(t, roomWith("stone", openDoor), behindDoor)
	e := f.mob(20, "creeper", 0.5, -3.9)
	f.Jobs.Give(bot.Order{Skill: "walk", Title: "walk", Run: func(j *bot.Job) { goesOut(j) }})
	for range 6000 {
		f.run(1)
		f.put(e, geom.Vec{X: 0.5, Y: 1, Z: -3.9})
	}
	if f.clicks < 3 || f.clicks > 20 {
		t.Error("it clicked on the door", f.clicks, "times in five minutes")
	}
	if f.isOpen() {
		t.Error("the door is open")
	}
}

// Who comes when the player calls does not wait for what it only knows of, but shuts the door when it is there.
func TestComesToThePlayerPastADanger(t *testing.T) {
	f := fieldAt(t, roomWith("stone", door), geom.Cell{Y: 1, Z: 2})
	f.mob(20, "creeper", 5.5, -4)
	at := geom.Vec{X: -6.5, Y: 1, Z: -6.5}
	f.Jobs.Give(bot.Order{Skill: "come", Title: "come", Run: func(j *bot.Job) {
		(&Trip{Goals: []geom.Cell{at.Cell()}, Near: &at}).Go(j)
	}})
	for range 40 {
		if f.tick(); f.isOpen() {
			return
		}
	}
	t.Error("it waits behind the door")
}

func goesOut(j *bot.Job) {
	for {
		(&Trip{Goals: []geom.Cell{{X: 0, Y: 1, Z: -8}}}).Go(j)
		j.Tick()
	}
}

// The doors around are always looked at in the same order.
func TestDoorsNear(t *testing.T) {
	f := fieldAt(t, roomWith("stone", openDoor), behindDoor)
	testworld.Put(f.Grid, geom.Cell{X: 1, Y: 1, Z: 5}, openGate)
	testworld.Put(f.Grid, geom.Cell{X: 1, Y: 2, Z: 5}, "barrel[open=true]")
	if doors := openDoorsNear(f.Bot); !slices.Equal(doors, []geom.Cell{doorway, {X: 1, Y: 1, Z: 5}}) {
		t.Error(doors)
	}
}

// Who was called only waits for the one on which it has shut the door, and no longer when that is dead or far away. It had
// waited up to a minute after the fourth creeper, with all of them gone.
func TestWaitsOnlyAsLongAsTheDangerIsThere(t *testing.T) {
	at := geom.Vec{X: -6.5, Y: 1, Z: -6.5}
	come := bot.Order{Skill: "come", Title: "come", Run: func(j *bot.Job) {
		(&Trip{Goals: []geom.Cell{at.Cell()}, Near: &at}).Go(j)
	}}
	gone := func(f *field, e *bot.Entity) { f.Apply(protocol.RemoveEntities{Entities: []int{e.ID}}) }
	for what, c := range map[string]struct {
		then        func(f *field, e *bot.Entity)
		first, last int // ticks in which it opens the door
	}{
		"dead":    {func(f *field, e *bot.Entity) { e.Data["health"] = 0.0 }, 0, 40},
		"gone":    {gone, 0, 40},
		"far":     {func(f *field, e *bot.Entity) { f.put(e, geom.Vec{X: 40, Y: 1, Z: -4}) }, 0, 40},
		"another": {func(f *field, e *bot.Entity) { gone(f, e); f.mob(30, "creeper", 4.5, -3.9) }, 0, 40},
		"there":   {func(f *field, e *bot.Entity) {}, firstHold - 80, firstHold + 20}, // and the others before are gone
	} {
		f := fieldAt(t, roomWith("stone", openDoor), behindDoor)
		for i := range 4 {
			f.door(openDoor)
			e := f.mob(20+i, "creeper", 0.5, -3.9)
			if f.run(60); f.isOpen() {
				t.Fatal("it does not shut the door")
			}
			if i < 3 {
				gone(f, e)
			} else {
				c.then(f, e)
			}
		}
		f.Jobs.Give(come)
		opened := 0
		for ; opened < 2*firstHold && !f.isOpen(); opened++ {
			f.tick()
		}
		if opened < c.first || opened > c.last {
			t.Errorf("%s: it opens the door after %d ticks", what, opened)
		}
	}
}

// sightedAt is a field in which the bot knows only what it sees, as on the official server.
func sightedAt(t *testing.T, world *grid.Grid, cell geom.Cell) *field {
	f := fieldAt(t, world, cell)
	f.Apply(protocol.Login{Entity: 1, Dimension: protocol.Dimension{Name: "overworld", MinY: -64}})
	for _, column := range world.Columns() {
		f.Apply(protocol.LevelChunk{Chunk: world.Chunk(column)})
	}
	f.Apply(protocol.PlayerPosition{Position: middle(cell)})
	f.Status.GameMode, f.Status.IsKnown, f.Status.Health, f.Status.Food = bot.Survival, true, 20, 20
	f.Game = protocol.NewGame(func(name string, body []byte) {
		r := wire.NewReader(body)
		switch name {
		case "attack":
			f.attacks = append(f.attacks, r.VarInt())
		case "use_item_on":
			r.VarInt()
			at := r.Position()
			state := f.Grid.At(at)
			now := choice(state.Property("open") == "true", "false", "true")
			change := protocol.BlocksChanged{}
			for _, c := range append(doorCells(&f.Grid.View, doorway), at) {
				change.Changes = append(change.Changes, protocol.BlockChange{Cell: c, State: f.Grid.At(c).With("open", now).ID})
			}
			f.clicks++
			f.Acknowledged++
			f.Apply(change)
		}
	}, func(event protocol.Event, err error) { t.Errorf("%T: %v", event, err) })
	for range 60 {
		f.tick()
	}
	return f
}

// Behind the door it does not see the creeper any more and has soon forgotten it, which does not mean that it is gone. It
// opens it neither for an order that is urgent nor for the player, whom it sees attacked through a window, until it has
// waited for a while.
func TestWaitsForACreeperThatItDoesNotSeeAnyMore(t *testing.T) {
	for _, c := range []struct {
		mob         string
		isForPlayer bool
		least       int // ticks until it opens the door
	}{{"creeper", false, firstHold - 20}, {"creeper", true, firstHold - 20}, {"zombie", false, 110}} { // which it beats
		world := widen(roomWith("stone", openDoor), "stone", openDoor)
		testworld.Fill(world, geom.Cell{X: 3, Y: 2, Z: 1}, geom.Cell{X: 3, Y: 2, Z: 4}, "glass")
		f := sightedAt(t, world, geom.Cell{X: 8, Y: 1, Z: -4}) // from where it sees the ground outside
		f.Apply(protocol.PlayerPosition{Position: middle(behindDoor)})
		for seen := f.Looks() + 3; f.Looks() < seen; time.Sleep(time.Millisecond) { // it looks on another thread, in real time
			f.tick()
		}
		f.has(bot.FirstRowSlot, "iron_sword")
		f.mob(20, c.mob, 0.5, -3.9)
		shut := 0
		for ; shut < 40 && f.isOpen(); shut++ {
			f.tick()
		}
		for range 110 {
			f.tick()
		}
		if f.isOpen() || f.Entities.Get(20) != nil {
			t.Fatal("the door is open:", f.isOpen(), "it knows of", f.Entities.Get(20))
		}
		if c.isForPlayer {
			f.boss(12.5, 2.5)
			f.mob(21, "zombie", 10.5, 2.5)
		} else {
			at := geom.Vec{X: -6.5, Y: 1, Z: -6.5}
			f.Jobs.Give(bot.Order{Skill: "come", Title: "come", Run: func(j *bot.Job) {
				(&Trip{Goals: []geom.Cell{at.Cell()}, Near: &at}).Go(j)
			}})
		}
		opened := 110
		for ; opened < 500 && !f.isOpen(); opened++ {
			f.tick()
		}
		if opened < c.least || opened > c.least+150 || c.mob == "zombie" && opened > c.least+40 {
			t.Error(c, "it opens the door after", opened, "ticks")
		}
	}
}

// A mob that jumps is in no cell for a moment, and the bot had opened the door to it just then.
func TestWaitsForOneThatJumps(t *testing.T) {
	f := fieldAt(t, roomWith("stone", door), geom.Cell{Y: 1, Z: 2})
	f.mobAt(20, "creeper", geom.Vec{X: 0.5, Y: 2.1, Z: -2.5})
	f.Jobs.Give(trip(geom.Cell{Y: 1, Z: -8}))
	for range 60 {
		f.tick()
	}
	if f.clicks > 0 {
		t.Error("it opens the door")
	}
}

// The player is attacked while a creeper stands right behind the door that the bot has shut on it. It had opened it to
// them and died. When the creeper is gone it helps.
func TestDoesNotLetACreeperInToHelpThePlayer(t *testing.T) {
	for _, c := range []struct {
		wall, inDoorway string
		isWide          bool
		player, creeper float64
	}{{"stone", openDoor, false, -14, -0.9}, {"stone", openDoor, true, -14, -0.9}, {"stone", openDoor, true, -7, -0.9},
		{"oak_fence", openGate, true, -14, -0.9}, {"oak_fence", openGate, true, -14, -3.9}} {
		world := roomWith(c.wall, c.inDoorway)
		if c.isWide {
			widen(world, c.wall, c.inDoorway)
		}
		f := fieldAt(t, world, geom.Cell{Y: 1, Z: 3})
		creeper := f.mob(20, "creeper", 0.5, -2.9)
		if f.run(60); f.isOpen() {
			t.Fatal(c, "it does not shut it")
		}
		f.isGuard(0.5, c.player)
		f.mob(21, "zombie", 2.5, c.player)
		f.put(creeper, geom.Vec{X: 0.5, Y: 1, Z: c.creeper})
		for range 300 {
			if f.tick(); f.isOpen() {
				t.Fatal(c, "it opens it to the creeper")
			}
		}
		f.Apply(protocol.RemoveEntities{Entities: []int{20}})
		for range 600 {
			if f.tick(); slices.Contains(f.attacks, 21) {
				break
			}
		}
		if !slices.Contains(f.attacks, 21) {
			t.Error(c, "it does not help, it is at", f.Body.Position)
		}
	}
}

// The bot has opened the door itself and would fight a creeper that is near the player. This one comes to the bot.
func TestShutsTheDoorOnACreeperFarFromThePlayer(t *testing.T) {
	for _, hasFoe := range []bool{false, true} { // and the player is attacked there
		f := fieldAt(t, widen(roomWith("stone", door), "stone", door), behindDoor)
		f.Jobs.Give(bot.Order{Skill: "open", Title: "open", Run: func(j *bot.Job) { setOpen(j, doorway, true) }})
		if f.run(20); !f.isOpen() {
			t.Fatal("it does not open it")
		}
		f.isGuard(0.5, -14)
		if hasFoe {
			f.mob(21, "zombie", 2.5, -14)
			f.run(10)
			f.Body.Position = middle(behindDoor)
		}
		f.mob(20, "creeper", 0.5, -3.9)
		if f.run(30); f.isOpen() {
			t.Error("the door is open, the player is attacked:", hasFoe)
		}
	}
}

// Doors are forgotten one after the other, while the bot looks through them for a gate.
func TestForgetsDoors(t *testing.T) {
	f := fieldAt(t, roomWith("stone", door), behindDoor)
	for i := range 3 {
		addLatch(f.Bot, geom.Cell{X: i}).at += i
	}
	for left := 3; left >= 0; left-- {
		if shutGate(f.Bot); len(latchesOf(f.Bot)) != left {
			t.Error(len(latchesOf(f.Bot)), "doors and not", left)
		}
		if f.Ticks++; left == 3 {
			f.Ticks += remembersDoor
		}
	}
}

// In a room without space for a fight it had shut the player out with a creeper: it did not count as one that it beats.
func TestHelpsThePlayerBeforeItsNarrowRoom(t *testing.T) {
	f := fieldAt(t, roomWith("stone", openDoor), geom.Cell{Y: 1, Z: 2})
	f.isGuard(0.5, -1.5)
	f.mob(20, "creeper", 0.5, -4.5)
	for range 200 {
		f.tick()
	}
	if len(f.attacks) < 5 || latchOf(f.Bot, doorway) != nil {
		t.Error("it hit the creeper", len(f.attacks), "times, the door is open:", f.isOpen())
	}
}

// Mobs in a big cave below the house have no way up. The bot had waited for them each time that it went out.
func TestDoesNotWaitForWhoIsInACaveBelow(t *testing.T) {
	for _, name := range []string{"skeleton", "zombie", "creeper"} {
		world := roomWith("stone", door)
		testworld.Fill(world, geom.Cell{X: -26, Y: -8, Z: -26}, geom.Cell{X: 26, Y: 0, Z: 26}, "stone")
		testworld.Fill(world, geom.Cell{X: -25, Y: -4, Z: -25}, geom.Cell{X: 25, Y: -2, Z: 25}, "air")
		f := fieldAt(t, world, geom.Cell{Y: 1, Z: 2})
		f.mobAt(20, name, geom.Vec{X: 0.5, Y: -4, Z: 1.5})
		f.Jobs.Give(trip(geom.Cell{Y: 1, Z: -6}))
		for range 100 {
			f.tick()
		}
		if f.Body.Position.Z > -5 {
			t.Error(name, "it waits at", f.Body.Position)
		}
	}
}

// With a sword it goes out to one that it beats, and does not shut the door on it that it has just opened. Weak and
// without one it waits.
func TestDoesNotHideFromWhoItBeats(t *testing.T) {
	for _, name := range []string{"zombie", "skeleton"} {
		for _, isArmed := range []bool{true, false} {
			f := fieldAt(t, roomWith("stone", door), geom.Cell{Y: 1, Z: 2})
			if f.Status.Health = 10; isArmed {
				f.has(bot.FirstRowSlot, "iron_sword")
				f.Status.Health = 20
			}
			f.mob(20, name, 0.5, -3.5)
			f.Jobs.Give(trip(geom.Cell{Y: 1, Z: -8}))
			for range 200 {
				f.tick()
			}
			if isArmed && (len(f.attacks) < 5 || f.clicks != 1) || !isArmed && f.clicks > 0 {
				t.Error(name, "armed:", isArmed, "blows:", len(f.attacks), "clicks:", f.clicks)
			}
		}
	}
}

// It wants nothing outside, so its gate stays shut as long as the creeper is there. With an order it has to try.
func TestOpensTheGateOnlyWhenItHasTo(t *testing.T) {
	for _, hasOrder := range []bool{false, true} {
		f := fieldAt(t, roomWith("oak_fence", openGate), geom.Cell{Y: 1, Z: 3})
		e := f.mob(20, "creeper", 0.5, -3.4)
		if hasOrder {
			f.Jobs.Give(bot.Order{Skill: "walk", Title: "walk", Run: func(j *bot.Job) {
				for {
					routine.Try(func() { (&Trip{Goals: []geom.Cell{{Y: 1, Z: -8}}}).Go(j) })
					j.Wait(50)
				}
			}})
		}
		for range 1500 {
			f.run(1)
			f.put(e, geom.Vec{X: 0.5, Y: 1, Z: -3.4})
		}
		if f.clicks != 1 && !hasOrder || f.clicks < 2 && hasOrder {
			t.Error("has an order:", hasOrder, "clicks:", f.clicks)
		}
	}
}

// Somebody closes the door right before the bot, which had pushed against it for 5 seconds.
func TestOpensADoorAgainThatClosesBeforeIt(t *testing.T) {
	f := fieldAt(t, roomWith("stone", door), geom.Cell{Y: 1, Z: 2})
	f.Jobs.Give(trip(geom.Cell{Y: 1, Z: -4}))
	for range 60 {
		if f.tick(); f.isOpen() && f.Body.Velocity.Z < -0.05 { // it goes on already
			break
		}
	}
	f.door(strings.Replace(door, "south", "north", 1)) // on its side of the doorway
	for range 60 {
		f.tick()
	}
	f.wantsAt(geom.Cell{Y: 1, Z: -4})
}

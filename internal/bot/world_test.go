package bot

import (
	"cmp"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/physics"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// server writes down what the bot tells it.
type server struct {
	*harness
	sent   []string
	failed []string
}

func withServer(t *testing.T, plugins ...Plugin) *server {
	s := &server{harness: newHarness(t, plugins...)}
	s.Game = protocol.NewGame(func(name string, body []byte) { s.sent = append(s.sent, fmt.Sprintf("%s %x", name, body)) },
		func(event protocol.Event, err error) { s.failed = append(s.failed, fmt.Sprintf("%T", event)) })
	return s
}

func (s *server) wantsSent(what ...string) {
	s.t.Helper()
	if strings.Join(s.sent, "|") != strings.Join(what, "|") {
		s.t.Errorf("%q instead of %q", s.sent, what)
	}
	s.sent = nil
}

func stack(name string, count int) protocol.Stack {
	return protocol.Stack{Item: protocol.ItemNamed(name), Count: count}
}

func stacks(count int, of protocol.Stack) []protocol.Stack {
	out := make([]protocol.Stack, count)
	for i := range out {
		out[i] = of
	}
	return out
}

func (s *server) wantsItems(want string) {
	s.t.Helper()
	var got []string
	for _, slot := range s.Inventory.Occupied() {
		got = append(got, fmt.Sprintf("%d %s", slot, s.Inventory.Slots[slot].Name()))
	}
	if strings.Join(got, ", ") != want {
		s.t.Errorf("%v instead of %s", got, want)
	}
}

func entityType(name string) int {
	for i, n := range gamedata.Entities {
		if n == name {
			return i
		}
	}
	panic(name)
}

// ---- inventory

func TestInventoryNumbers(t *testing.T) {
	s := withServer(t)
	for index, name := range map[int]string{0: "stone", 9: "dirt", 36: "iron_boots", 39: "iron_helmet", 40: "shield"} {
		s.apply(protocol.SetPlayerInventory{Index: index, Stack: stack(name, 1)})
	}
	s.apply(protocol.ContainerSetSlot{Window: 0, Slot: 0, Stack: stack("bread", 1)}) // what could be crafted
	s.apply(protocol.ContainerSetSlot{Window: 3, Slot: 10, Stack: stack("bread", 1)})
	s.wantsItems("5 iron_helmet, 8 iron_boots, 9 dirt, 36 stone, 45 shield")
}

// While a chest is open, changes of the inventory come only with the numbers of its window.
func TestChangesInAnotherWindow(t *testing.T) {
	s := withServer(t)
	s.apply(protocol.OpenScreen{Window: 4, Menu: "generic_9x3"})
	s.apply(protocol.ContainerSetContent{Window: 4, Slots: append(stacks(27, stack("apple", 1)), stacks(36, protocol.Stack{})...)})
	s.wantsItems("")
	for slot, name := range map[int]string{26: "dirt", 27: "bread", 62: "stone"} {
		s.apply(protocol.ContainerSetSlot{Window: 4, Slot: slot, Stack: stack(name, 1)})
	}
	s.wantsItems("9 bread, 44 stone")
	if slots := s.Inventory.Window.Slots; len(slots) != 27 || slots[26].Name() != "dirt" {
		t.Error(slots)
	}
	s.apply(protocol.ContainerClose{Window: 4})
	s.apply(protocol.ContainerSetSlot{Window: 4, Slot: 28, Stack: stack("apple", 1)}) // an answer that was on the way
	s.wantsItems("9 bread, 10 apple, 44 stone")
}

// Nine slots, those of the player and then one more, by the official CrafterMenu.
func TestCrafter(t *testing.T) {
	s := withServer(t)
	s.apply(protocol.OpenScreen{Window: 4, Menu: "crafter_3x3"})
	slots := append(stacks(9, stack("apple", 1)), stack("bread", 1))
	slots = append(append(slots, stacks(34, protocol.Stack{})...), stack("dirt", 1), stack("apple", 1))
	s.apply(protocol.ContainerSetContent{Window: 4, Slots: slots})
	s.wantsItems("9 bread, 44 dirt")
	for slot, name := range map[int]string{8: "apple", 45: "apple", 36: "stone"} {
		s.apply(protocol.ContainerSetSlot{Window: 4, Slot: slot, Stack: stack(name, 1)})
	}
	s.wantsItems("9 bread, 36 stone, 44 dirt")
	s.apply(protocol.ContainerClose{Window: 4})
	s.apply(protocol.OpenScreen{Window: 5, Menu: "generic_9x1"})
	s.apply(protocol.ContainerSetContent{Window: 5, Slots: append(append(stacks(9, protocol.Stack{}), stack("bread", 1)),
		stacks(35, protocol.Stack{})...)})
	s.wantsItems("9 bread")
}

func TestWindowIsClosed(t *testing.T) {
	for _, event := range []protocol.Event{protocol.ContainerClose{Window: 4}, protocol.Respawn{Dimension: protocol.Dimension{Name: "overworld"}}} {
		s := withServer(t)
		s.apply(protocol.OpenScreen{Window: 4, Menu: "generic_9x3"})
		s.apply(protocol.SetCursorItem{Stack: stack("dirt", 1)})
		s.apply(event)
		if s.Inventory.Window != nil || !s.Inventory.Cursor.IsEmpty() {
			t.Errorf("%T", event)
		}
	}
}

func TestHoldAndDrop(t *testing.T) {
	s := withServer(t)
	for slot, name := range map[int]string{20: "bread", 36: "dirt", 37: "dirt"} {
		s.apply(protocol.ContainerSetSlot{Slot: slot, Stack: stack(name, 1)})
	}
	s.Inventory.Hold(20) // to an empty slot
	s.wantsSent("container_click 008080020014020200"+"00", "set_carried_item 0002")
	s.Inventory.Drop(38)
	s.wantsSent("container_click 00808002002601040000")
	s.Inventory.Hold(40)
	s.wantsSent("set_carried_item 0004")
	// The server selects the first one or keeps the old one after a death, depending on a game rule, and does not say it.
	s.apply(protocol.Respawn{Dimension: protocol.Dimension{Name: "overworld"}})
	s.wantsSent("set_carried_item 0004")
}

func TestAnswers(t *testing.T) {
	s := withServer(t)
	s.Inventory.AskForContent()
	s.Inventory.Click(9, 0, Click)
	content := protocol.ContainerSetContent{Slots: append(stacks(45, protocol.Stack{}), stack("bread", 3))}
	s.apply(content)
	if _, ok := s.Inventory.Answer(); ok || s.Inventory.Unanswered != 1 {
		t.Error("one answer for two clicks")
	}
	s.apply(content)
	if counts, ok := s.Inventory.Answer(); !ok || counts["bread"] != 3 {
		t.Error(counts, ok)
	}
}

// ---- the bot

// The attributes stay in another dimension. After a death the server sends them again.
func TestAttributesAfterARespawn(t *testing.T) {
	for keeps, want := range map[bool]float64{true: 0.12, false: 0.1} {
		s := withServer(t)
		// The server sends the speed with the sprint back to who sprints, and the physics adds it already.
		s.apply(protocol.UpdateAttributes{Entity: 1, Attributes: []protocol.Attribute{{Name: "movement_speed", Base: 0.1,
			Modifiers: []protocol.Modifier{{Name: "sprinting", Amount: 0.3, Operation: 2}, {Name: "effect.speed", Amount: 0.2, Operation: 2}}}}})
		if speed := s.Body.Attributes.MovementSpeed; math.Abs(speed-0.12) > 1e-9 {
			t.Error("sprint", speed)
		}
		s.apply(protocol.Respawn{Dimension: protocol.Dimension{Name: "the_nether"}, KeepAttributes: keeps})
		if speed := s.Body.Attributes.MovementSpeed; math.Abs(speed-want) > 1e-6 || s.Dimension.Name != "the_nether" {
			t.Error(keeps, speed)
		}
	}
}

const motion = protocol.RelativeVelocityX | protocol.RelativeVelocityY | protocol.RelativeVelocityZ

func TestRelativeTeleport(t *testing.T) {
	for _, c := range []struct {
		relative   protocol.Relative
		yaw, pitch float64
		velocity   geom.Vec
	}{
		{0, 90, 10, geom.Vec{}}, {protocol.RelativeYaw, 100, 10, geom.Vec{}}, {protocol.RelativePitch, 90, 30, geom.Vec{}},
		{motion, 90, 10, geom.Vec{Z: 1}},
	} {
		s := withServer(t)
		s.Body.Position, s.Body.Yaw, s.Body.Pitch, s.Body.Velocity = geom.Vec{X: 1, Y: 2, Z: 3}, 10, 20, geom.Vec{Z: 1}
		s.apply(protocol.PlayerPosition{Teleport: 7, Position: geom.Vec{X: 5, Y: 6, Z: 7}, Yaw: 90, Pitch: 10,
			Relative: c.relative | protocol.RelativeY})
		b := s.Body
		if b.Position != (geom.Vec{X: 5, Y: 8, Z: 7}) || b.Velocity != c.velocity || b.Yaw != c.yaw || b.Pitch != c.pitch {
			t.Errorf("%b: %+v", c.relative, b)
		}
		if len(s.sent) != 1 || !strings.HasPrefix(s.sent[0], "accept_teleportation 07") {
			t.Error(s.sent)
		}
	}
}

// What moved forward still moves forward, as through the portals of the Nether.
func TestVelocityTurnsWithTheBot(t *testing.T) {
	for relative, yaw := range map[protocol.Relative]float64{0: 90, protocol.RelativeYaw: 100} {
		s := withServer(t)
		s.Body.Yaw, s.Body.Velocity = 10, geom.Direction(10, 0)
		s.apply(protocol.PlayerPosition{Yaw: 90, Relative: relative | motion | protocol.RotatesVelocity})
		if s.Body.Velocity.Distance(geom.Direction(yaw, 0)) > 1e-9 {
			t.Error(yaw, s.Body.Velocity)
		}
	}
}

// The server sends the position on the other side relative to how the bot looked and moved.
func TestPortal(t *testing.T) {
	for keeps, want := range map[bool][3]float64{true: {135, 20, 0.2}, false: {}} {
		s := withServer(t)
		s.Body.Yaw, s.Body.Pitch, s.Body.Velocity = 135, 20, geom.Vec{X: 0.1, Z: 0.2}
		s.apply(protocol.Respawn{Dimension: protocol.Dimension{Name: "the_nether"}, KeepAttributes: true, KeepData: keeps})
		s.apply(protocol.PlayerPosition{Position: geom.Vec{X: 1, Y: 2, Z: 3},
			Relative: motion | protocol.RelativeYaw | protocol.RelativePitch | protocol.RotatesVelocity})
		if got := [3]float64{s.Body.Yaw, s.Body.Pitch, s.Body.Velocity.Z}; got != want {
			t.Error(keeps, got)
		}
	}
}

func TestLookAt(t *testing.T) {
	for _, c := range []struct {
		event      protocol.PlayerLookAt
		yaw, pitch float64
	}{{protocol.PlayerLookAt{FromEyes: true, Point: geom.Vec{X: 10, Y: 65.62, Z: 20}}, 0, 0},
		{protocol.PlayerLookAt{FromEyes: true, Point: geom.Vec{X: 0, Y: 65.62, Z: 10}}, 90, 0},
		{protocol.PlayerLookAt{Point: geom.Vec{X: 10, Y: 74, Z: 20}}, 0, -45}} {
		s := withServer(t)
		s.Body.Position = geom.Vec{X: 10, Y: 64, Z: 10}
		s.apply(c.event)
		if math.Abs(s.Body.Yaw-c.yaw) > 1e-4 || math.Abs(s.Body.Pitch-c.pitch) > 1e-4 {
			t.Error(s.Body.Yaw, s.Body.Pitch)
		}
	}
}

func (s *server) stands() {
	s.Grid = testworld.Flat()
	s.apply(protocol.PlayerPosition{Position: geom.Vec{X: 0.5, Y: 64, Z: 0.5}})
	for !s.Body.OnGround {
		s.Body.Tick(&s.Grid.View, physics.Keys{})
	}
	s.sent = nil
}

func names(sent []string) (out []string) {
	for _, line := range sent {
		out = append(out, strings.Fields(line)[0])
	}
	return out
}

// [LocalPlayer.tick] What a tick tells the server, and in what order. The server ignores moves before player_loaded.
func TestTick(t *testing.T) {
	s := withServer(t)
	s.commanderLeaves() // so that it says nothing
	s.Tick()
	s.wantsSent("client_tick_end ") // it does not know where it is
	s.stands()
	s.Tick()
	if got := names(s.sent); !reflect.DeepEqual(got, []string{"player_loaded", "player_input", "move_player_pos_rot", "client_tick_end"}) {
		t.Error(got)
	}
	s.sent = nil
	s.Tick()
	if got := names(s.sent); !reflect.DeepEqual(got, []string{"move_player_pos_rot", "client_tick_end"}) {
		t.Error(got)
	}
	s.apply(protocol.SetHealth{Health: 20, Food: 20})
	s.Ticks += 100
	s.Jobs.Give(Order{Skill: "run", Title: "run", Run: func(j *Job) {
		for range 3 {
			j.Bot.Press(physics.Keys{Direction: geom.Vec2{Z: 1}, Sprint: true})
			j.Tick()
		}
	}})
	s.sent = nil
	z := s.Body.Position.Z
	for range 6 {
		s.Tick()
	}
	if got := strings.Join(names(s.sent), " "); strings.Count(got, "player_command") != 2 || s.Body.Position.Z < z+0.5 {
		t.Error("it sprints and stops:", got, s.Body.Position.Z-z)
	}
}

func TestDeath(t *testing.T) {
	died := 0
	s := withServer(t, func(b *Bot) { On(b, func(Died) { died++ }) })
	s.stands()
	s.apply(protocol.SetHealth{Health: 0.5})
	if s.IsDead || died != 0 {
		t.Error("alive")
	}
	s.apply(protocol.SetHealth{})
	s.apply(protocol.SetHealth{})
	for range 60 {
		s.Tick()
	}
	if got := strings.Join(names(s.sent), " "); died != 1 || strings.Count(got, "client_command") != 1 || strings.Contains(got, "move") {
		t.Error(died, got)
	}
}

// Without the blocks around, it would fall through the ground.
func TestWaitsForTheWorld(t *testing.T) {
	s := withServer(t)
	s.stands()
	s.Grid.Unload(struct{ X, Z int }{0, 0})
	s.Tick()
	s.wantsSent("client_tick_end ")
}

func TestTurnsTheHeadSlowly(t *testing.T) {
	s := withServer(t)
	s.Body.Yaw = 170
	last, most := s.Body.Yaw, 0.0
	for range 60 {
		s.LookTowards(s.Body.Eyes().Add(geom.Direction(-100, 30).Mul(10)))
		most = max(most, math.Abs(s.Body.Yaw-last))
		last = s.Body.Yaw
		s.Ticks++
	}
	if most > 15 || math.Abs(s.Body.Yaw-260) > 1 || math.Abs(s.Body.Pitch-30) > 1 { // over 180, that is shorter
		t.Error(most, s.Body.Yaw, s.Body.Pitch)
	}
}

// ---- entities

func TestRiderIsWhereTheVehicleIs(t *testing.T) {
	s := withServer(t)
	s.apply(protocol.AddEntity{Entity: 8, Type: entityType("oak_boat"), Position: geom.Vec{X: 10, Y: 64}})
	move := protocol.MoveEntity{Entity: 8, Delta: [3]int{4096, 0, 0}}
	at := func(x, y float64) {
		t.Helper()
		if got := s.Commander.Entity().Position(); got.Distance(geom.Vec{X: x, Y: y}) > 1e-9 {
			t.Error(got)
		}
	}
	s.apply(protocol.SetPassengers{Vehicle: 8, Passengers: []int{bossID}})
	s.apply(move)
	at(11, 63.59)
	s.apply(protocol.SetPassengers{Vehicle: 8})
	s.apply(move)
	at(11, 63.59)
	s.apply(protocol.SetPassengers{Vehicle: 8, Passengers: []int{bossID}})
	s.apply(protocol.RemoveEntities{Entities: []int{8}})
	if s.Commander.Entity().Vehicle != nil {
		t.Error("the boat is gone")
	}
}

// The server says 64 also when a player took only a part of them. Then nobody knows how many are left.
func TestPartOfAnItemIsPickedUp(t *testing.T) {
	kind, field := entityType("item"), 0
	for i, name := range gamedata.EntityFields[kind] {
		if name == "item" {
			field = i
		}
	}
	for taken, left := range map[int]int{60: 4, 64: 64} {
		s := withServer(t)
		s.Grid = testworld.Flat() // of which it sees all
		s.apply(protocol.AddEntity{Entity: 50, Type: kind})
		s.apply(protocol.SetEntityData{Entity: 50, Fields: []protocol.Field{{Index: field, Value: stack("wheat", 64)}}})
		s.apply(protocol.TakeItemEntity{Entity: 50, Taker: 1, Count: taken})
		s.apply(protocol.TakeItemEntity{Entity: 51, Taker: 1, Count: 1}) // nobody knows it
		if item, _ := s.Entities.Get(50).Item(); item.Count != left || s.Inventory.PickedUp["wheat"] != taken || s.failed != nil {
			t.Error(item, s.Inventory.PickedUp, s.failed)
		}
	}
}

// The turn by 90 degrees makes south (z) from east (x), like for the bot.
func TestVelocityOfAnEntity(t *testing.T) {
	s := withServer(t)
	s.Grid = testworld.Flat() // of which it sees all
	s.apply(protocol.AddEntity{Entity: 8, Position: geom.Vec{X: 1, Y: 2, Z: 3}})
	e := s.Entities.Get(8)
	is := func(x, y, z float64) {
		t.Helper()
		if e.Velocity.Distance(geom.Vec{X: x, Y: y, Z: z}) > 1e-6 {
			t.Error(e.Velocity)
		}
	}
	teleport := protocol.TeleportEntity{Entity: 8, Position: geom.Vec{X: 10, Y: 64, Z: 5}, Velocity: geom.Vec{Y: 0.5}}
	s.apply(protocol.SetEntityMotion{Entity: 8, Velocity: geom.Vec{X: 1}})
	s.apply(protocol.AddEntityMotion{Entity: 8, Velocity: geom.Vec{X: 1}})
	is(2, 0, 0)
	teleport.Relative = motion
	s.apply(teleport)
	is(2, 0.5, 0)
	teleport.Relative, teleport.Yaw = motion|protocol.RotatesVelocity, 90
	s.apply(teleport)
	is(0, 1, 2)
	s.apply(protocol.EntityPositionSync{Entity: 8})
	is(0, 1, 2)
	teleport.Relative = 0
	s.apply(teleport)
	is(0, 0.5, 0)
}

// The error of many small moves does not add up.
func TestManySmallMoves(t *testing.T) {
	s := withServer(t)
	s.Grid = testworld.Flat() // of which it sees all
	s.apply(protocol.AddEntity{Entity: 8, Position: geom.Vec{X: 0.3}})
	for range 40960 {
		s.apply(protocol.MoveEntity{Entity: 8, Delta: [3]int{1, 0, 0}})
	}
	if x := s.Entities.Get(8).Position().X; math.Abs(x-10.3) > 1.0/4096 {
		t.Error(x)
	}
}

// ---- players and the connection

// Only messages of the commander to everyone or to the bot, not what the server or a plugin of it writes.
func TestWhoCanCommand(t *testing.T) {
	for _, c := range []struct {
		sender byte
		kind   string
		obeys  bool
	}{{1, "say_command", false}, {1, "msg_command_incoming", true}, {1, "chat", true}, {1, "", false}, {2, "chat", false}, {3, "chat", false}} {
		obeyed, heard := false, 0
		s := withServer(t, func(b *Bot) {
			b.Command(Command{Verb: "wave", Do: func([]string) { obeyed = true }})
			On(b, func(Heard) { heard++ })
		})
		s.uuid = wire.UUID{2} // it has the name of the commander
		s.apply(protocol.PlayerInfoUpdate{Players: []protocol.PlayerInfo{{UUID: wire.UUID{2}, Name: "Boss", GameMode: -1},
			{UUID: wire.UUID{3}, Name: "Other", GameMode: -1}}})
		s.apply(protocol.PlayerChat{Sender: wire.UUID{c.sender}, Message: "wave", Type: c.kind})
		if obeyed != c.obeys || (heard == 1) != (c.obeys || c.sender == 3) {
			t.Errorf("%+v %v %v", c, obeyed, heard)
		}
	}
}

func TestDisconnected(t *testing.T) {
	s := withServer(t)
	s.Jobs.Give(s.work("a", 100))
	s.steps(3)
	s.apply(protocol.Disconnected{})
	s.Jobs.step()
	if s.LoggedIn || s.Commander.InGame() || strings.Join(s.did, " ") != "a /a" {
		t.Error(s.LoggedIn, s.did)
	}
	s.Tick()
	s.wantsSent()
	if _, ok := s.Jobs.Command(); !ok {
		t.Error("it goes on after the next connection")
	}
}

// What the bot knows about the world is wrong then, so it has to connect again.
func TestBugInAnUpdate(t *testing.T) {
	s := withServer(t)
	s.apply(protocol.LevelChunk{}) // without the blocks, which cannot come from the server
	if !reflect.DeepEqual(s.failed, []string{"protocol.LevelChunk"}) {
		t.Error(s.failed)
	}
}

func TestStatus(t *testing.T) {
	s := withServer(t)
	s.apply(protocol.UpdateMobEffect{Entity: 1, Effect: "haste", Strength: 1})
	s.apply(protocol.UpdateMobEffect{Entity: 9, Effect: "speed"})
	s.apply(protocol.GameEvent{Kind: protocol.GameModeChanged, Value: 1})
	s.apply(protocol.SetTime{GameTime: 100, Clocks: map[string]protocol.Clock{"overworld": {Ticks: 30000, Rate: 1}}})
	s.apply(protocol.SetTime{GameTime: 120})
	if ticks, ok := s.Clock.Ticks(); !ok || ticks != 30020 || s.Status.GameMode != Creative || !reflect.DeepEqual(s.Status.Effects, map[string]int{"haste": 1}) {
		t.Error(ticks, s.Status)
	}
	s.apply(protocol.RemoveMobEffect{Entity: 1, Effect: "haste"})
	if len(s.Status.Effects) != 0 {
		t.Error(s.Status.Effects)
	}
}

func TestTour(t *testing.T) {
	s := withServer(t)
	for i, number := range []string{"3", "1", "2"} {
		cell := geom.Cell{X: 1000 + i} // not loaded, so they are believed to be there
		s.apply(protocol.SignChanged{Cell: cell, Lines: [4]string{"waypoint", number, "tour", ""}})
	}
	for goesBack, want := range map[bool]string{false: "1 2 3 1 2", true: "1 2 3 2 1"} {
		tour, got := Tour{Group: "tour", GoesBack: goesBack}, []string{}
		for range 5 {
			sign, isOther, ok := tour.Next(s.Signs, s.Grid)
			if !isOther || !ok {
				t.Error(sign)
			}
			got = append(got, fmt.Sprint(sign.Value))
		}
		if strings.Join(got, " ") != want {
			t.Error(goesBack, got)
		}
	}
	if _, _, ok := (&Tour{Group: "none"}).Next(s.Signs, s.Grid); ok {
		t.Error("there is no such group")
	}
}

// A fight in the user's world ended in the air. The bot came down on a ledge with the speed that it had, nobody pressed a key,
// and it slid over the edge and fell 19 blocks. The first case has the numbers from its log.
func TestComesToRestBeforeTheEdge(t *testing.T) {
	const top = 13.0
	for _, c := range []struct {
		name, below, beside string
		position, velocity  geom.Vec
		falls, isFree       bool
	}{
		{name: "down on a ledge", position: geom.Vec{X: 0.64, Y: top + 0.305, Z: -0.081}, velocity: geom.Vec{X: -0.038, Y: -0.652, Z: -0.167}},
		{name: "in the run", position: geom.Vec{X: 0.5, Y: top, Z: 0.1}, velocity: geom.Vec{Y: -0.0784, Z: -0.3}},
		{name: "on ice", below: "ice", position: geom.Vec{X: 0.5, Y: top, Z: 0.3}, velocity: geom.Vec{Y: -0.0784, Z: -0.4}},
		{name: "a cactus", beside: "cactus", position: geom.Vec{X: 0.5, Y: top, Z: 0.45}, velocity: geom.Vec{Y: -0.0784, Z: -0.12}},
		{name: "not deep", beside: "air", position: geom.Vec{X: 0.5, Y: top, Z: 0.1}, velocity: geom.Vec{Y: -0.0784, Z: -0.3}, falls: true, isFree: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := withServer(t)
			s.commanderLeaves()
			s.stands()
			ledge := geom.Cell{Y: int(top) - 1}
			testworld.Fill(s.Grid, ledge.Offset(-1, 0, 0), ledge.Offset(1, 0, 3), cmp.Or(c.below, "stone"))
			if c.beside != "" {
				testworld.Fill(s.Grid, ledge.Offset(-1, -2, -3), ledge.Offset(1, -2, -1), "stone")
				if c.beside == "cactus" {
					testworld.Fill(s.Grid, ledge.Offset(-1, 0, -1), ledge.Offset(1, 0, -1), "sand")
					testworld.Fill(s.Grid, ledge.Offset(-1, 1, -1), ledge.Offset(1, 1, -1), "cactus")
				}
			}
			s.Body.Position, s.Body.Velocity, s.Body.OnGround = c.position, c.velocity, c.position.Y == top
			for range 40 {
				s.Tick()
				if c.isFree && s.keys != (physics.Keys{}) {
					t.Fatal("it needs no keys here:", s.keys)
				}
				if c.beside == "cactus" && s.Body.Position.Z-0.3 < 0 {
					t.Fatal("it touches the cactus at", s.Body.Position)
				}
			}
			if fell := s.Body.Position.Y < top; fell != c.falls || !s.Body.OnGround || s.keys.Sneak {
				t.Error("at the end it is at", s.Body.Position, "with", s.keys)
			}
		})
	}
}

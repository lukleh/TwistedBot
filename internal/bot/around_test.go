package bot

import (
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/physics"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

func TestTimeOfAnEffect(t *testing.T) {
	h := newHarness(t)
	h.apply(protocol.UpdateMobEffect{Entity: 9, Effect: "poison", Duration: 100}) // somebody else
	h.apply(protocol.UpdateMobEffect{Entity: 1, Effect: "speed", Strength: 1, Duration: 100})
	h.apply(protocol.UpdateMobEffect{Entity: 1, Effect: "haste", Duration: -1})
	h.Ticks += 30
	for name, want := range map[string]int{"speed": 70, "haste": -1} {
		if ticks, ok := h.EffectTicks(name); ticks != want || !ok {
			t.Error(name, ticks, ok)
		}
	}
	if _, ok := h.EffectTicks("poison"); ok || h.Status.Effects["speed"] != 1 {
		t.Error(h.Status.Effects)
	}
	h.apply(protocol.UpdateMobEffect{Entity: 1, Effect: "speed", Duration: -1}) // now without an end
	h.apply(protocol.RemoveMobEffect{Entity: 1, Effect: "haste"})
	if ticks, _ := h.EffectTicks("speed"); ticks != -1 {
		t.Error(ticks)
	}
	if _, ok := h.EffectTicks("haste"); ok {
		t.Error("it has been taken away")
	}
}

func TestLastHarm(t *testing.T) {
	h := newHarness(t)
	h.apply(protocol.AddEntity{Entity: 7, Type: entityType("zombie"), Position: geom.Vec{X: 2, Y: 64}})
	h.apply(protocol.DamageEvent{Entity: 7, Kind: "cactus", Attacker: -1, Direct: -1})
	if h.Status.LastHarm != nil {
		t.Error("it was the zombie")
	}
	h.Ticks = 50
	h.apply(protocol.DamageEvent{Entity: 1, Kind: "mob_attack", Attacker: 7, Direct: 7})
	if harm := h.Status.LastHarm; harm.Kind != "mob_attack" || harm.Attacker == nil || harm.Attacker.Name != "zombie" || harm.Tick != 50 {
		t.Error(harm)
	}
	h.apply(protocol.DamageEvent{Entity: 1, Kind: "cactus", Attacker: -1, Direct: -1})
	if harm := h.Status.LastHarm; harm.Kind != "cactus" || harm.Attacker != nil {
		t.Error(harm)
	}
}

func TestWhatHoldsInTheDimension(t *testing.T) {
	h := newHarness(t)
	h.apply(protocol.DifficultyChanged{Difficulty: protocol.Hard})
	h.apply(protocol.GameEvent{Kind: protocol.RainLevel, Value: 0.2})
	if h.Weather.IsRaining() || h.Difficulty.String() != "hard" {
		t.Error(h.Weather, h.Difficulty)
	}
	h.apply(protocol.GameEvent{Kind: protocol.RainLevel, Value: 1})
	h.apply(protocol.GameEvent{Kind: protocol.ThunderLevel, Value: 0.5})
	if !h.Weather.IsRaining() || h.Weather.IsThundering() {
		t.Error(h.Weather)
	}
	h.apply(protocol.Border{X: 10, Z: -20, From: 100, To: 50, Ticks: 100})
	h.Ticks += 50
	if size, near := h.Border.Size(), h.Border.Distance(geom.Vec{X: 40, Z: -20}); size != 75 || near != 7.5 {
		t.Error(size, near)
	}
	h.apply(protocol.BorderMoved{X: 40, Z: -20})
	h.Ticks += 500
	if size, near := h.Border.Size(), h.Border.Distance(geom.Vec{X: 40, Z: 10}); size != 50 || near != -5 {
		t.Error(size, near)
	}
	h.apply(protocol.BorderResized{From: 8, To: 8})
	h.apply(protocol.OpenSignEditor{IsFront: true})
	if h.Border.Size() != 8 || !h.SignEditor.IsFront {
		t.Error(h.Border.Size(), h.SignEditor)
	}
	h.apply(protocol.Respawn{Dimension: protocol.Dimension{Name: "the_nether"}})
	if h.Weather.IsRaining() || h.SignEditor != nil || h.Border.Size() != usualBorder || h.Difficulty != protocol.Hard {
		t.Error("only the difficulty is the same elsewhere")
	}
}

func TestCooldownsAndEnchantments(t *testing.T) {
	h := newHarness(t)
	h.apply(protocol.Cooldown{Group: "ender_pearl", Ticks: 20})
	h.apply(protocol.Cooldown{Group: "shield", Ticks: 100})
	h.Ticks += 15
	for name, want := range map[string]int{"ender_pearl": 5, "shield": 85, "stick": 0} {
		if got := h.CooldownTicks(protocol.ItemNamed(name)); got != want {
			t.Error(name, got)
		}
	}
	h.apply(protocol.Cooldown{Group: "shield"})
	h.Ticks += 15
	if h.CooldownTicks(protocol.ItemNamed("shield"))+h.CooldownTicks(protocol.ItemNamed("ender_pearl")) != 0 {
		t.Error("they are over")
	}
	// Through a portal the server keeps them and does not say them again. After a death it is another player.
	h.apply(protocol.Cooldown{Group: "ender_pearl", Ticks: 100})
	h.apply(protocol.Respawn{Dimension: protocol.Dimension{Name: "the_nether"}, KeepAttributes: true, KeepData: true})
	if got := h.CooldownTicks(protocol.ItemNamed("ender_pearl")); got != 100 {
		t.Error("after a portal", got)
	}
	h.apply(protocol.Respawn{Dimension: protocol.Dimension{Name: "the_nether"}, KeepAttributes: true})
	if got := h.CooldownTicks(protocol.ItemNamed("ender_pearl")); got != 0 {
		t.Error("after a death", got)
	}
	h.Registries = protocol.Registries{"enchantment": {{Name: "sharpness"}, {Name: "mending"}}}
	sword := protocol.ItemNamed("diamond_sword").With("enchantments", []byte{2, 0, 5, 1, 1})
	if got := h.Enchantments(sword); len(got) != 2 || got["sharpness"] != 5 || got["mending"] != 1 {
		t.Error(got)
	}
}

func TestOffersOfTheOpenWindow(t *testing.T) {
	h := newHarness(t)
	h.apply(protocol.OpenScreen{Window: 4, Menu: "merchant"})
	h.apply(protocol.MerchantOffers{Window: 3, Level: 9})
	if h.Inventory.Window.Offers != nil {
		t.Error("they are of another window")
	}
	if h.apply(protocol.MerchantOffers{Window: 4, Level: 2}); h.Inventory.Window.Offers.Level != 2 {
		t.Error(h.Inventory.Window.Offers)
	}
}

// The window of a lectern has one slot, for the book, and none of the player.
func TestWindowWithoutTheSlotsOfThePlayer(t *testing.T) {
	h := newHarness(t)
	h.Inventory.Slots[FirstRowSlot] = stack("stick", 1)
	h.apply(protocol.OpenScreen{Window: 4, Menu: "lectern"})
	h.apply(protocol.ContainerSetContent{Window: 4, Slots: []protocol.Stack{stack("writable_book", 1)}})
	if slots := h.Inventory.Window.Slots; len(slots) != 1 || slots[0].Name() != "writable_book" {
		t.Error(slots)
	}
	h.apply(protocol.ContainerSetSlot{Window: 4, Slot: 0, Stack: stack("written_book", 1)})
	h.apply(protocol.ContainerSetSlot{Window: 4, Slot: 60, Stack: stack("dirt", 1)})
	if slots := h.Inventory.Window.Slots; slots[0].Name() != "written_book" || h.Inventory.Held().Name() != "stick" {
		t.Error(slots, h.Inventory.Slots)
	}
}

// The server sends the light, the biomes and the data of blocks also behind a wall. The bot may not know of them.
func TestKnowsLightAndDataOnlyOfWhatItHasSeen(t *testing.T) {
	y := height()
	s := withServer(t)
	s.joins(geom.Vec{X: 8.5, Y: float64(y), Z: 8.5}, func(put func(x, y, z int, block string)) {
		put(9, y, 11, "campfire")
		for x := range 16 {
			for up := range 3 {
				put(x, y+up, 14, "stone")
			}
		}
		put(9, y, 15, "campfire")
	})
	seen, hidden, column := geom.Cell{X: 9, Y: y, Z: 11}, geom.Cell{X: 9, Y: y, Z: 15}, grid.Column{}
	minY := s.Bot.sent.Chunk(column).MinY
	s.Dimension.MinY, s.Dimension.HasSky = minY, true
	if _, _, ok := s.SentLight(seen); ok {
		t.Error("the light of this chunk could not be read")
	}
	s.chunks[column].light = protocol.Light{Sky: map[int]protocol.LightSection{}, Block: map[int]protocol.LightSection{}}
	section := (y-minY)>>4 + 1
	bright := make(protocol.LightSection, 2048)
	for i := range bright {
		bright[i] = 0x77
	}
	s.apply(protocol.LightChanged{Column: column, Light: protocol.Light{Block: map[int]protocol.LightSection{section: bright}}})
	for _, cell := range []geom.Cell{seen, hidden} {
		s.apply(protocol.BlockDataChanged{BlockData: protocol.BlockData{Cell: cell, Kind: "campfire"}})
	}
	if blocks, sky, ok := s.SentLight(seen); blocks != 7 || sky != 15 || !ok {
		t.Error(blocks, sky, ok)
	}
	s.Dimension.HasSky = false // the server says nothing about the sky there
	if blocks, sky, ok := s.SentLight(seen); blocks != 7 || sky != 0 || !ok {
		t.Error("without a sky", blocks, sky, ok)
	}
	if data, ok := s.BlockData(seen); data.Kind != "campfire" || !ok {
		t.Error(data, ok)
	}
	if _, _, ok := s.SentLight(hidden); ok {
		t.Error("it knows the light behind the wall")
	}
	s.Registries = protocol.Registries{"worldgen/biome": {{Name: "desert"}}}
	if s.Biome(seen) == "desert" {
		t.Error("it is not a desert yet")
	}
	s.apply(protocol.BiomesChanged{Chunks: []protocol.ChunkBiomes{{Column: column, Biomes: make(protocol.Biomes, 24)}}})
	if s.Biome(seen) != "desert" {
		t.Error(s.Biome(seen))
	}
	if _, ok := s.BlockData(hidden); ok || s.Biome(hidden) != "" {
		t.Error("it knows what is behind the wall")
	}
	s.apply(protocol.BlocksChanged{Changes: []protocol.BlockChange{{Cell: seen, State: testworld.State("chest")}}})
	if data, ok := s.BlockData(seen); ok {
		t.Error("the campfire is gone", data)
	}
	s.apply(protocol.ForgetLevelChunk{Column: column})
	if _, _, ok := s.SentLight(seen); ok || s.chunks[column] != nil {
		t.Error("the chunk is gone")
	}
}

// The bot has seen a campfire, then a wall comes between them and something is put on the fire.
func TestDoesNotNoticeNewDataBehindAWall(t *testing.T) {
	y := height()
	s := withServer(t)
	s.joins(geom.Vec{X: 8.5, Y: float64(y), Z: 8.5}, func(put func(x, y, z int, block string)) { put(8, y, 13, "campfire") })
	fire := geom.Cell{X: 8, Y: y, Z: 13}
	wants := func(when string, want any) {
		t.Helper()
		if data, ok := s.BlockData(fire); ok != (want != nil) || data.Data["is"] != want {
			t.Errorf("%s: %v %v instead of %v", when, data, ok, want)
		}
	}
	change := func(what string) {
		s.apply(protocol.BlockDataChanged{BlockData: protocol.BlockData{Cell: fire, Kind: "campfire", Data: map[string]any{"is": what}}})
	}
	build := func(block string) {
		var wall []protocol.BlockChange
		for x := range 16 {
			for up := range 4 {
				wall = append(wall, protocol.BlockChange{Cell: geom.Cell{X: x, Y: y + up, Z: 10}, State: testworld.State(block)})
			}
		}
		s.apply(protocol.BlocksChanged{Changes: wall})
	}
	change("raw")
	wants("in sight", "raw")
	build("stone")
	change("cooked")
	s.looksAround()
	wants("behind the wall", "raw")
	build("air")
	s.looksAround()
	for range ticksOfChange {
		s.Tick()
	}
	wants("in sight again", "cooked")
	build("stone")
	s.apply(protocol.BlocksChanged{Changes: []protocol.BlockChange{{Cell: fire, State: testworld.State("chest")}}})
	wants("it does not know that it is gone", "cooked")
	build("air")
	s.looksAround()
	wants("gone", nil)
}

func startsWith(name string) func(string) bool {
	return func(packet string) bool { return strings.HasPrefix(packet, name) }
}

// The job wants to run on. In the boat the bot sneaks instead, and once it is out, the job goes on.
func TestGetsOffWhatItRides(t *testing.T) {
	y := height()
	s := withServer(t)
	s.joins(geom.Vec{X: 8.5, Y: float64(y), Z: 8.5}, func(func(x, y, z int, block string)) {})
	s.apply(protocol.AddEntity{Entity: 7, Type: entityType("oak_boat"), Position: geom.Vec{X: 4, Y: float64(y), Z: 4}})
	s.Jobs.Give(Order{Skill: "run", Title: "run", Run: func(j *Job) {
		for {
			s.Press(physics.Keys{Direction: geom.Vec2{X: 1}})
			j.Tick()
		}
	}})
	s.Tick()
	s.sent = nil
	s.apply(protocol.SetPassengers{Vehicle: 7, Passengers: []int{1}})
	if s.Vehicle == nil || s.Vehicle.Name != "oak_boat" {
		t.Fatal("it does not know that it rides")
	}
	s.Tick()
	s.Tick()
	if want := (geom.Vec{X: 4, Y: float64(y) - 0.41, Z: 4}); s.Body.Position != want {
		t.Error("the body is not in the boat", s.Body.Position)
	}
	if !slices.ContainsFunc(s.sent, startsWith("move_player")) {
		t.Error("the server does not hear where it looks", s.sent)
	}
	var keys []string
	for _, packet := range s.sent {
		if strings.HasPrefix(packet, "player_input") {
			keys = append(keys, packet)
		}
	}
	if !slices.Equal(keys, []string{"player_input 20"}) {
		t.Error("it has to sneak, once said", keys)
	}
	if !slices.ContainsFunc(s.sent, startsWith("client_tick_end")) {
		t.Error("the ticks go on")
	}
	s.sent = nil
	s.apply(protocol.SetPassengers{Vehicle: 7})
	before := s.Body.Position.X
	s.Tick()
	if s.Vehicle != nil || !slices.Contains(s.sent, "player_input 00") || s.Body.Position.X <= before {
		t.Error("it is out and goes on", s.sent, s.Body.Position)
	}
}

func TestRidesNoLonger(t *testing.T) {
	for name, event := range map[string]protocol.Event{
		"the boat is gone":     protocol.RemoveEntities{Entities: []int{7}},
		"another place":        protocol.Respawn{Dimension: protocol.Dimension{Name: "the_nether"}},
		"somebody else is in":  protocol.SetPassengers{Vehicle: 7, Passengers: []int{bossID}},
		"what nobody knows of": protocol.SetPassengers{Vehicle: 99, Passengers: []int{}},
	} {
		h := newHarness(t)
		vehicle := 7
		if name == "what nobody knows of" {
			vehicle = 99
		} else {
			h.apply(protocol.AddEntity{Entity: 7, Type: entityType("oak_boat")})
		}
		h.apply(protocol.SetPassengers{Vehicle: vehicle, Passengers: []int{1}})
		if h.Vehicle == nil {
			t.Error(name, "it did not ride before")
		}
		if h.apply(event); h.Vehicle != nil {
			t.Error(name)
		}
	}
	h := newHarness(t)
	h.apply(protocol.AddEntity{Entity: 7, Type: entityType("oak_boat")})
	h.apply(protocol.SetPassengers{Vehicle: 7, Passengers: []int{1}})
	h.apply(protocol.SetPassengers{Vehicle: 8, Passengers: []int{bossID}}) // another boat
	h.apply(protocol.VehicleMoved{Position: geom.Vec{X: 3}})
	if h.Vehicle == nil || h.Vehicle.Position().X != 3 {
		t.Error("it still rides", h.Vehicle)
	}
}

// After a login in a boat the server says first that the bot rides and then what.
func TestRidesBeforeItKnowsWhat(t *testing.T) {
	y := height()
	s := withServer(t)
	s.joins(geom.Vec{X: 8.5, Y: float64(y), Z: 8.5}, func(func(x, y, z int, block string)) {})
	s.apply(protocol.SetPassengers{Vehicle: 7, Passengers: []int{1}})
	s.Tick()
	if want := (geom.Vec{X: 8.5, Y: float64(y), Z: 8.5}); s.Body.Position != want || s.Vehicle == nil {
		t.Error("nobody has said that it is elsewhere", s.Body.Position, s.Vehicle)
	}
	s.apply(protocol.AddEntity{Entity: 8, Type: entityType("pig"), Position: geom.Vec{X: 1, Y: 64, Z: 1}})
	s.apply(protocol.AddEntity{Entity: 7, Type: entityType("oak_boat"), Position: geom.Vec{X: 4, Y: float64(y), Z: 4}})
	s.apply(protocol.SetPassengers{Vehicle: 7, Passengers: []int{1}})
	if s.Vehicle == nil || s.Vehicle.Name != "oak_boat" || s.Vehicle.Position() != (geom.Vec{X: 4, Y: float64(y), Z: 4}) {
		t.Fatal(s.Vehicle)
	}
	s.Tick()
	if want := (geom.Vec{X: 4, Y: float64(y) - 0.41, Z: 4}); s.Body.Position != want {
		t.Error("the body is not in the boat", s.Body.Position)
	}
	s.apply(protocol.SetPassengers{Vehicle: 7})
	if s.Vehicle != nil {
		t.Error("it is out")
	}
}

// What a newer server could send must not end the game.
func TestStrangeNumbers(t *testing.T) {
	s := withServer(t)
	s.apply(protocol.OpenScreen{Window: 4, Menu: "generic_9x3"})
	s.apply(protocol.ContainerSetContent{Window: 4, Slots: stacks(63, protocol.Stack{})})
	for _, slot := range []int{-5, 46, 63, 500} {
		s.apply(protocol.ContainerSetSlot{Window: 0, Slot: slot, Stack: stack("dirt", 1)})
		s.apply(protocol.ContainerSetSlot{Window: 4, Slot: slot, Stack: stack("dirt", 1)})
	}
	s.apply(protocol.ContainerSetContent{Window: 0, Slots: stacks(50, stack("dirt", 1))})
	s.apply(protocol.SetEntityData{Entity: bossID, Fields: []protocol.Field{{Index: 200, Value: 1}}})
	if len(s.failed) != 0 {
		t.Error(s.failed)
	}
}

package protocol

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// officialRegistries are what the server sends before the game.
func officialRegistries(t *testing.T) Registries {
	b := benchIn(t, "configuration")
	for label, packet := range official(t) {
		if strings.HasPrefix(label, "registry_") {
			b.good(packet.name, []byte(packet.body))
		}
	}
	return b.registries
}

// The values are those of tools/minecraft_data/Packets.java.
func TestOfficialPackets(t *testing.T) {
	packets, registries := official(t), officialRegistries(t)
	read := func(label string, body []byte) (Event, error) {
		r := newReader(body)
		r.registries = registries
		event := clientbound[packets[label].name](r)
		return event, r.End()
	}
	at, cell := geom.Vec{X: 1.5, Y: 64, Z: -2.5}, geom.Cell{X: 100, Y: -60, Z: -200}
	sword := ItemNamed("diamond_sword").With("enchantments", []byte{2, 33, 5, 40, 3})
	water := ItemNamed("potion").With("potion_contents", []byte{1, 0, 0, 0, 0})
	usual := gamedata.DimensionRules{Bed: gamedata.BedRule{CanSleep: "when_dark", CanSetSpawn: "always"},
		StrawBed: gamedata.BedRule{CanSleep: "when_dark", CanSetSpawn: "never", BreaksAfter: true}, CanStartRaid: true}
	explodes := gamedata.BedRule{CanSleep: "never", CanSetSpawn: "never", Explodes: true}
	overworld := Dimension{Name: "overworld", MinY: -64, Type: "overworld", Height: 384, LogicalHeight: 384, SeaLevel: 63,
		Scale: 1, HasSky: true, PiglinsZombify: true, DimensionRules: usual}
	nether := Dimension{Name: "the_nether", Type: "the_nether", Height: 256, LogicalHeight: 128, SeaLevel: 32, Scale: 8,
		HasCeiling: true, HasFixedTime: true, AmbientLight: float64(float32(0.1)), SpawnLight: 15, WaterEvaporates: true, FastLava: true,
		DimensionRules: gamedata.DimensionRules{Bed: explodes, StrawBed: explodes, AnchorWorks: true}}
	end := Dimension{Name: "the_end", Type: "the_end", Height: 256, LogicalHeight: 256, Scale: 1, HasSky: true,
		HasFixedTime: true, HasDragon: true, AmbientLight: 0.25, PiglinsZombify: true,
		DimensionRules: gamedata.DimensionRules{Bed: explodes, StrawBed: explodes, CanStartRaid: true}}
	proven := map[string]bool{"light": true, "biomes": true} // in tests of their own
	for label, want := range map[string]Event{
		"difficulty":      DifficultyChanged{Hard, true},
		"login":           Login{300, overworld, 0},
		"respawn_nether":  Respawn{nether, 0, true, true},
		"respawn_end":     Respawn{end, 0, false, false},
		"sound":           Sound{"block.bell.use", "hostile", geom.Vec{X: 1.5, Y: -60.25, Z: -2.5}, 0.75, 1.25, 0},
		"sound_direct":    Sound{"other:hum", "ui", geom.Vec{X: 1.5, Y: -60.25, Z: -2.5}, 0.75, 1.25, 24},
		"sound_entity":    EntitySound{"block.bell.use", "player", 300, 0.75, 1.25, 0},
		"border":          Border{10.5, -20.5, 500, 100, 300, 5, 15},
		"border_center":   BorderMoved{10.5, -20.5},
		"border_lerp":     BorderResized{500, 100, 300},
		"border_size":     BorderResized{250, 250, 0},
		"border_delay":    BorderWarningTime{15},
		"border_distance": BorderWarningDistance{5},
		"explosion":       Explosion{at, 3.5, 12, "block.bell.use"},
		"explosion_quiet": Explosion{at, 3.5, 12, ""},
		"cooldown":        Cooldown{"ender_pearl", 200},
		"entity_event":    EntityEvent{300, SavedByTotem},
		"offers": MerchantOffers{Window: 3, Level: 2, Experience: 70, IsVillager: true, Offers: []Offer{
			{First: Stack{ItemNamed("emerald"), 10}, Second: Stack{ItemNamed("book"), 1}, Result: Stack{sword, 1}, Uses: 1, MaxUses: 12,
				Experience: 15, SpecialPrice: -2, PriceMultiplier: float64(float32(0.2)), Demand: 3},
			{First: Stack{water, 1}, Result: Stack{ItemNamed("emerald"), 2}, IsSoldOut: true, Uses: 16, MaxUses: 16,
				Experience: 2, PriceMultiplier: float64(float32(0.05))},
		}},
		"editor_back":   OpenSignEditor{cell, false},
		"editor_front":  OpenSignEditor{cell, true},
		"block_data":    BlockDataChanged{BlockData{cell, "beacon", map[string]any{"Level": int32(4)}}},
		"vehicle_moved": VehicleMoved{at, 90, 30},
		"spawn":         SpawnMoved{"the_nether", cell, 90, 30},
		"level_event":   LevelEvent{2001, cell, 9, false},
		"block_event":   BlockEvent{cell, 1, 2, "chest"},
		"effect":        UpdateMobEffect{300, "poison", 1, 200},
	} {
		body := []byte(packets[label].body)
		event, err := read(label, body)
		if err != nil || !reflect.DeepEqual(event, want) {
			t.Errorf("%s: %+v instead of %+v, %v", label, event, want, err)
		}
		if _, err := read(label, body[:len(body)-1]); err == nil {
			t.Errorf("%s: read without its end", label)
		}
		if _, err := read(label, append(slices.Clone(body), 0)); err == nil {
			t.Errorf("%s: read with a byte more", label)
		}
		proven[label] = true
	}
	for label, packet := range packets {
		if clientbound[packet.name] != nil && !proven[label] && !strings.HasPrefix(label, "stack_") && label != "vehicle" {
			t.Error("nothing reads", label)
		}
	}
	if nether.HasWeather() || end.HasWeather() || !overworld.HasWeather() || overworld.Top() != 320 {
		t.Error("weather or height of a dimension")
	}
}

func TestOffers(t *testing.T) {
	emeralds := func(count int) Stack { return Stack{ItemNamed("emerald"), count} }
	for _, test := range []struct {
		offer Offer
		want  int
	}{
		{Offer{First: emeralds(10), Demand: 3, PriceMultiplier: 0.2, SpecialPrice: -2}, 14}, // 10 + 6 - 2
		{Offer{First: emeralds(10), Demand: -3, PriceMultiplier: 0.2}, 10},                  // no demand makes nothing cheaper
		{Offer{First: emeralds(3), SpecialPrice: -9}, 1},
		{Offer{First: emeralds(60), Demand: 5, PriceMultiplier: 0.2}, 64},
	} {
		if got := test.offer.Cost(); got != test.want {
			t.Errorf("%d instead of %d for %+v", got, test.want, test.offer)
		}
	}
}

// Of the sky section 5 has levels, 25 is full, 1 to 4 are dark. Of blocks 4 has levels and 0 to 2 are dark.
func TestLight(t *testing.T) {
	event := decoded[LightChanged](t, "light_update", []byte(official(t)["light"].body))
	same(t, event.Column, grid.Column{X: -3, Z: 7})
	light := event.Light
	at := func(x, y, z int) geom.Cell { return geom.Cell{X: x, Y: y, Z: z} }
	for _, test := range []struct {
		what      string
		got, want int
	}{
		{"the first block of section 5", light.SkyAt(at(-48, 0, 112), -64), 1},
		{"the next one in x", light.SkyAt(at(-47, 0, 112), -64), 3},
		{"the next one in z", light.SkyAt(at(-48, 0, 113), -64), 0},
		{"the last block", light.SkyAt(at(-33, 15, 127), -64), 14},
		{"a dark section", light.SkyAt(at(-48, -1, 112), -64), 0},
		{"a full section", light.SkyAt(at(-48, 320, 112), -64), 15},
		{"not sent, the next one above is full", light.SkyAt(at(-48, 100, 112), -64), 15},
		{"above all", light.SkyAt(at(-48, 400, 112), -64), 15},
		{"below all: the lowest is dark", light.SkyAt(at(-48, -80, 112), -64), 0},
		{"blocks", light.BlockAt(at(-47, -16, 112), -64), 3},
		{"blocks, dark", light.BlockAt(at(-47, -60, 112), -64), 0},
		{"blocks, not sent", light.BlockAt(at(-47, 100, 112), -64), 0},
	} {
		if test.got != test.want {
			t.Errorf("%s: %d instead of %d", test.what, test.got, test.want)
		}
	}
	// What is not in a change stays.
	changed := light.With(Light{Sky: map[int]LightSection{5: nil}, Block: map[int]LightSection{0: light.Block[4]}})
	if a, b, c := changed.SkyAt(at(-47, 0, 112), -64), changed.BlockAt(at(-47, -16, 112), -64), changed.BlockAt(at(-47, -80, 112), -64); a != 0 || b != 3 || c != 3 {
		t.Error(a, b, c)
	}
	if light.SkyAt(at(-47, 0, 112), -64) != 3 {
		t.Error("the old one has changed")
	}
	for _, body := range [][]byte{
		wire.Write().Bytes(0, 0, 1, 1, 0, 0, 0, 0, 0).Done(),             // one section is said, none comes
		wire.Write().Bytes(0, 0, 1, 1, 0, 0, 0, 1, 2, 0xff, 0xff).Done(), // a short one
	} {
		if _, err := decode("light_update", append(body, 0)); err == nil {
			t.Errorf("%x is no light", body)
		}
	}
}

func TestBiomes(t *testing.T) {
	event := decoded[BiomesChanged](t, "chunks_biomes", []byte(official(t)["biomes"].body))
	chunk := event.Chunks[0]
	if len(event.Chunks) != 1 || chunk.Column != (grid.Column{X: -3, Z: 7}) || len(chunk.Biomes) != 3 {
		t.Fatal(len(event.Chunks), chunk.Column, len(chunk.Biomes))
	}
	for cell, want := range map[geom.Cell]int{
		{X: -48, Y: -64, Z: 112}: 3, {X: -47, Y: -62, Z: 115}: 3, // all of the lowest
		{X: -47, Y: -46, Z: 115}: 5, {X: -47, Y: -45, Z: 114}: 3, {X: -33, Y: -33, Z: 127}: 67,
		{X: -48, Y: -32, Z: 112}: 0, {X: -45, Y: -32, Z: 112}: 3, {X: -48, Y: -32, Z: 113}: 16, {X: -48, Y: -31, Z: 112}: 256 % 68,
		{X: -48, Y: -16, Z: 112}: -1, {X: -48, Y: -65, Z: 112}: -1,
	} {
		if got := chunk.Biomes.At(cell, -64); got != want {
			t.Errorf("%d instead of %d at %v", got, want, cell)
		}
	}
	registries := officialRegistries(t)
	if name := registries.Name("worldgen/biome", 3); name != "beach" || registries.Name("worldgen/biome", 99) != "" {
		t.Error(name)
	}
	if name := registries.Name("enchantment", 33); name != "sharpness" {
		t.Error(name)
	}
}

// In one section 18 biomes were made with fillbiome, the rest of it is the one that was there.
func TestBiomesOfNaturalChunk(t *testing.T) {
	event := decoded[LevelChunk](t, "level_chunk_with_light", naturalChunk(t))
	most := 0
	for _, section := range event.Biomes {
		kinds := map[uint16]bool{}
		for _, number := range section.all {
			kinds[number] = true
		}
		most = max(most, len(kinds))
	}
	if len(event.Biomes) != 24 || most != 19 {
		t.Error(len(event.Biomes), most)
	}
	surface := 0 // the light of the sky is full above the ground and none at the bottom
	for y := 319; y >= -64; y-- {
		if event.Chunk.Get(16, y, 16) != 0 {
			surface = y
			break
		}
	}
	if up, down := event.Light.SkyAt(geom.Cell{X: 16, Y: surface + 1, Z: 16}, -64), event.Light.SkyAt(geom.Cell{X: 16, Y: -64, Z: 16}, -64); up < 10 || down != 0 {
		t.Error(surface, up, down)
	}
}

// Items by the official server.
func TestItemData(t *testing.T) {
	packets := official(t)
	stack := func(label string) Item {
		return decoded[SetCursorItem](t, "set_cursor_item", []byte(packets[label].body)).Stack.Item
	}
	both := []Enchantment{{33, 5}, {40, 3}}
	same(t, stack("stack_enchanted").Enchantments(), both)
	if stored := stack("stack_enchanted").StoredEnchantments(); len(stored) != 0 {
		t.Error(stored)
	}
	same(t, stack("stack_book").StoredEnchantments(), both)
	potion, ok := stack("stack_potion").Potion()
	if !ok {
		t.Error("it is a potion")
	}
	same(t, potion, Potion{"strong_healing", []Effect{{Name: "instant_health", Strength: 1, Duration: 1}}})
	same(t, stack("stack_crossbow").Loaded(), []Stack{{ItemNamed("arrow"), 1}})
	same(t, stack("stack_bundle").InBundle(), []Stack{{ItemNamed("apple"), 3}, {ItemNamed("stick"), 2}})

	pearl, ok := ItemNamed("ender_pearl").UseCooldown()
	if pearl != (UseCooldown{1, "ender_pearl"}) || !ok {
		t.Error(pearl, ok)
	}
	if shield, ok := ItemNamed("shield").UseCooldown(); shield.Group != "shield" || ok {
		t.Error(shield, ok)
	}
	same(t, ItemNamed("ender_pearl").With("use_cooldown", append([]byte{0x40, 0, 0, 0, 1, 3}, "a:b"...)).group(), "a:b")

	blocking, _ := ItemNamed("shield").Blocking()
	same(t, blocking, Blocking{Delay: 0.25, CooldownScale: 1, Reductions: []BlockedDamage{{Angle: 90, Factor: 1}},
		WearFrom: 3, WearBase: 1, WearFactor: 1, BypassedBy: &IDs{Tag: "bypasses_shield"}})
	for name, slot := range map[string]string{"shield": "offhand", "iron_helmet": "head", "iron_boots": "feet", "elytra": "chest",
		"saddle": "saddle", "leather_leggings": "legs", "diamond_horse_armor": "body"} {
		if wearable, ok := ItemNamed(name).Wearable(); !ok || wearable.Slot != slot {
			t.Error(name, wearable, ok)
		}
	}
	if _, ok := ItemNamed("stick").Wearable(); ok {
		t.Error("nobody wears a stick")
	}
	if axe, _ := ItemNamed("iron_axe").Weapon(); axe != (Weapon{2, 5}) {
		t.Error(axe)
	}
	if soup, _ := ItemNamed("mushroom_stew").Remainder(); soup != (Stack{ItemNamed("bowl"), 1}) {
		t.Error(soup)
	}
	for what, is := range map[string]bool{
		"elytra":       ItemNamed("elytra").IsGlider() && !ItemNamed("stick").IsGlider(),
		"totem":        ItemNamed("totem_of_undying").SavesFromDeath() && !ItemNamed("stick").SavesFromDeath(),
		"coal":         ItemNamed("coal").IsFuel() && !ItemNamed("diamond").IsFuel(),
		"wheat":        ItemNamed("wheat_seeds").IsCompostable() && !ItemNamed("diamond").IsCompostable(),
		"rocket":       ItemNamed("firework_rocket").Flight() == 1 && ItemNamed("stick").Flight() == 0,
		"using":        ItemNamed("bow").Using() == Using{false, 0.2} || ItemNamed("bow").Using().Speed == float64(float32(0.2)),
		"golden sword": ItemNamed("golden_sword").Enchantability() == 22 && ItemNamed("stick").Enchantability() == 0,
	} {
		if !is {
			t.Error(what)
		}
	}
	spear, isSpear := ItemNamed("iron_spear").Charging()
	if _, stabs := ItemNamed("iron_spear").Piercing(); !isSpear || !stabs || spear.Hurts == nil || spear.DelayTicks == 0 {
		t.Error(spear, isSpear, stabs)
	}
	if reach, ok := ItemNamed("iron_spear").AttackRange(); !ok || reach.Min != 2 || reach.Max != 4.5 {
		t.Error(reach, ok)
	}

	book := wire.Write().String("Title").Bytes(0).String("Me").Bytes(1, 1).Bytes(nbtText("page")...).Bytes(0, 0).Done()
	signed, _ := ItemNamed("written_book").With("written_book_content", book).Book()
	same(t, signed, Book{"Title", "Me", 1, []string{"page"}})
	same(t, ItemNamed("writable_book").With("writable_book_content", []byte{2, 1, 'a', 0, 1, 'b', 1, 1, 'c'}).Pages(), []string{"a", "b"})
	compass := ItemNamed("compass").With("lodestone_tracker",
		wire.Write().Bytes(1).String("minecraft:the_nether").Position(geom.Cell{X: 1, Y: 2, Z: 3}).Bytes(1).Done())
	if to, ok := compass.Lodestone(); to != (Lodestone{"the_nether", geom.Cell{X: 1, Y: 2, Z: 3}}) || !ok {
		t.Error(to, ok)
	}
	if _, ok := ItemNamed("compass").Lodestone(); ok {
		t.Error("a usual compass points to the start")
	}
}

// The values are those of "stack_things" in Packets.java.
func TestDataOfThings(t *testing.T) {
	registries := officialRegistries(t)
	item := decoded[SetCursorItem](t, "set_cursor_item", []byte(official(t)["stack_things"].body)).Stack.Item
	same(t, item.StewEffects(), []Effect{{Name: "poison", Strength: 0, Duration: 120}, {Name: "speed", Strength: 0, Duration: 80}})
	potion, _ := item.Potion()
	same(t, potion, Potion{"long_swiftness", []Effect{{Name: "speed", Strength: 0, Duration: 4800}, {Name: "haste", Strength: 2, Duration: 150}, {Name: "poison", Strength: 0, Duration: -1}}}) // half as long
	age := map[string]any{"Age": int32(7)}
	same(t, item.Bees(), []Bee{{Kept{"bee", age}, 11, 2400}})
	same(t, item.PlacedState(), map[string]string{"honey_level": "5"})
	fish, _ := item.InBucket()
	same(t, fish, age)
	boat, _ := item.MadeEntity()
	same(t, boat, Kept{"oak_boat", age})
	block, _ := item.PlacedData()
	same(t, block, Kept{"beacon", map[string]any{"Level": int32(4)}})
	hiding, _ := item.Hiding()
	same(t, hiding, Hiding{IDs{Numbers: []int{gamedata.EntityIDs["zombie"], gamedata.EntityIDs["pig"]}}, 0.25})
	tool, _ := item.Tool()
	same(t, tool, Tool{Rules: []ToolRule{}, Speed: 1.5, Wear: 2})
	omen, _ := item.OmenStrength()
	dye, _ := item.Number("dye")
	same(t, [3]int{omen, dye, item.VillagerFood()}, [3]int{3, 5, 6}) // lime is the fifth after white
	kind, _ := item.DamageType()
	horn, _ := item.Instrument()
	same(t, registries.Name("damage_type", kind), "cactus")
	same(t, registries.Name("instrument", horn), "seek_goat_horn")
}

func TestDataOfUsualItems(t *testing.T) {
	stick := ItemNamed("stick")
	_, makes := stick.MadeEntity()
	_, hides := stick.Hiding()
	_, hurts := stick.DamageType()
	_, plays := stick.Instrument()
	_, isOmen := stick.OmenStrength()
	_, holds := stick.InBucket()
	_, isDye := stick.Number("dye")
	if makes || hides || hurts || plays || isOmen || holds || isDye || stick.VillagerFood() != 0 || stick.IsBrewingFuel() ||
		len(stick.Bees())+len(stick.PlacedState())+len(stick.StewEffects()) != 0 || stick.DurationScale() != 1 || stick.Has("jukebox_playable") {
		t.Error("a stick is nothing of that")
	}
	boat, _ := ItemNamed("oak_boat").MadeEntity()
	same(t, boat, Kept{"oak_boat", map[string]any{}})
	sword, _ := ItemNamed("iron_sword").Tool()
	pickaxe, _ := ItemNamed("iron_pickaxe").Tool()
	same(t, [2]int{sword.Wear, pickaxe.Wear}, [2]int{2, 1})
	if !ItemNamed("blaze_powder").IsBrewingFuel() || !ItemNamed("music_disc_cat").Has("jukebox_playable") ||
		ItemNamed("bread").VillagerFood() != 4 || ItemNamed("tipped_arrow").DurationScale() != 0.125 {
		t.Error("data of the game")
	}
	// What a newer server could know is only without a name. The rest of the packet is read.
	potion, ok := stick.With("potion_contents", []byte{1, 99, 0, 0, 0}).Potion()
	if potion.Kind != "" || len(potion.Effects) != 0 || !ok {
		t.Error(potion, ok)
	}
	for name, wrong := range map[string]func(){"Has": func() { stick.Has("foot") }, "Number": func() { stick.Number("food") }} {
		func() {
			defer func() {
				if recover() == nil {
					t.Error(name, "takes what it does not know")
				}
			}()
			wrong()
		}()
	}
}

// What is wrong beside the blocks must not take the ground from under the bot.
func TestChunkThatIsPartlyWrong(t *testing.T) {
	good := chunkWith(0)
	data, light := append([]byte{1, 0x5f, 0, 70, 1}, 10, 0), make([]byte, 6) // a chest
	with := func(parts ...[]byte) []byte { return slices.Concat(append([][]byte{good[:len(good)-7]}, parts...)...) }
	// The biomes of the section with one bit for each block and one kind. In the second one a block has another number.
	section := good[len(good)-7-2-256*8-8 : len(good)-7-2]
	biomes := func(first byte) []byte {
		section := slices.Concat(section, []byte{1, 1, 0}, make([]byte, 7), []byte{first}, make([]byte, 63*8))
		return slices.Concat(wire.Write().I32(3).I32(-2).Bytes(0).VarInt(len(section)).Bytes(section...).Bytes(0).Done(), light)
	}
	for name, test := range map[string]struct {
		body              []byte
		data              int
		light, biome, bad bool
	}{
		"all is right":      {with(data, light), 1, true, true, false},
		"kind of data":      {with([]byte{2, 0x5f, 0, 70, 60, 10, 0}, data[1:], light), 1, true, true, true},
		"data of no kind":   {with([]byte{1, 0x5f, 0, 70, 1, 99}, light), 0, false, true, true},
		"count of light":    {with(data, []byte{0, 1, 1, 0, 0, 0, 0}), 1, false, true, true},
		"no light at all":   {with(data), 1, false, true, true},
		"more than that":    {with(data, light, []byte{7}), 1, false, true, true},
		"biomes of one bit": {biomes(0), 0, true, true, false},
		"no such biome":     {biomes(1), 0, true, false, true},
	} {
		event, err := decode("level_chunk_with_light", test.body)
		chunk, ok := event.(LevelChunk)
		if err != nil || !ok || chunk.Chunk.Get(48, -64, -32) != 1 {
			t.Errorf("%s: the blocks are lost, %v", name, err)
			continue
		}
		if len(chunk.Data) != test.data || chunk.Light.IsKnown() != test.light || (chunk.Wrong != nil) != test.bad ||
			(chunk.Biomes.At(geom.Cell{X: 48, Y: -64, Z: -32}, -64) == 0) != test.biome {
			t.Errorf("%s: %d data, light %v, biomes %v, %v", name, len(chunk.Data), chunk.Light.IsKnown(), chunk.Biomes[0].single, chunk.Wrong)
		}
	}
}

func (i Item) group() string { cooldown, _ := i.UseCooldown(); return cooldown.Group }

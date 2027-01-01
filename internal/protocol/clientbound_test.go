package protocol

import (
	"compress/gzip"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"hash/crc32"
	"io"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// registries like those of the official server, as far as the packets here need them.
func testRegistries() Registries {
	entries := func(names ...string) (out []Entry) {
		for _, name := range names {
			out = append(out, Entry{Name: name, Data: map[string]any{"min_y": int32(-64)}})
		}
		return out
	}
	return Registries{
		"dimension_type": entries("overworld", "the_nether", "the_end", "overworld_caves"),
		"chat_type":      entries("chat", "say_command", "msg_command_incoming"),
		"world_clock":    entries("overworld", "the_end"),
		"damage_type":    entries("arrow", "bad_respawn_point", "cactus"),
	}
}

func decode(name string, body []byte) (Event, error) {
	r := newReader(body)
	r.registries, r.minY = testRegistries(), -64
	event := clientbound[name](r)
	return event, r.End()
}

// decodeWhole fails also when something besides the blocks of a chunk is wrong.
func decodeWhole(name string, body []byte) (Event, error) {
	event, err := decode(name, body)
	if chunk, ok := event.(LevelChunk); ok && err == nil {
		err = chunk.Wrong
	}
	return event, err
}

func fromHex(t testing.TB, text string) []byte {
	data, err := hex.DecodeString(strings.ReplaceAll(text, " ", ""))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func examples(t testing.TB, file string) (out map[string][]string) {
	text, err := os.ReadFile("../../tests/unit/" + file)
	if err == nil {
		err = json.Unmarshal(text, &out)
	}
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// decoded has the event of a packet that has to be right.
func decoded[T Event](t *testing.T, name string, body []byte) T {
	t.Helper()
	event, err := decodeWhole(name, body)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return event.(T)
}

func same(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v instead of %+v", got, want)
	}
}

// Bodies that the official server has sent. Everything in them has to be understood, and nothing else.
func TestRealPackets(t *testing.T) {
	for name, bodies := range examples(t, "packets.json") {
		for _, text := range bodies {
			body := fromHex(t, text)
			event, err := decodeWhole(name, body)
			if err != nil {
				t.Errorf("%s %.80s: %v", name, text, err)
			}
			if _, err := decodeWhole(name, body[:len(body)-1]); err == nil {
				t.Errorf("%s %.80s: read without its end", name, text)
			}
			if _, err := decodeWhole(name, append(slices.Clone(body), 0)); err == nil {
				t.Errorf("%s %.80s: read with a byte more", name, text)
			}
			// The buffer is used again for the next packet.
			again, _ := decode(name, body)
			for i := range body {
				body[i] = 0xaa
			}
			if !reflect.DeepEqual(event, again) {
				t.Errorf("%s keeps a part of the packet", name)
			}
		}
	}
}

// The same as what the server was told to do when they were recorded.
func TestRealValues(t *testing.T) {
	real := examples(t, "packets.json")
	first := func(name string) []byte { return fromHex(t, real[name][0]) }
	effect := decoded[UpdateMobEffect](t, "update_mob_effect", first("update_mob_effect"))
	same(t, effect, UpdateMobEffect{13, "hunger", 200, 60})
	if menu := decoded[OpenScreen](t, "open_screen", first("open_screen")).Menu; menu != "crafting" {
		t.Error(menu)
	}
	var held []string
	for _, text := range real["set_equipment"] {
		for _, equipment := range decoded[SetEquipment](t, "set_equipment", fromHex(t, text)).Equipment {
			held = append(held, equipment.Slot+" "+equipment.Stack.Name())
		}
	}
	if !slices.Contains(held, "mainhand bow") {
		t.Error(held)
	}
	login := decoded[Login](t, "login", first("login"))
	if d := login.Dimension; d.Name != "overworld" || d.MinY != -64 || d.SeaLevel != 63 {
		t.Error(d)
	}
	position := decoded[PlayerPosition](t, "player_position", first("player_position"))
	same(t, position.Position, geom.Vec{X: 1.5, Y: 78, Z: 9.5})
	health := decoded[SetHealth](t, "set_health", first("set_health"))
	same(t, health, SetHealth{20, 20, 5})
	baby := decoded[UpdateAttributes](t, "update_attributes", fromHex(t, real["update_attributes"][1]))
	same(t, baby.Attributes, []Attribute{{"movement_speed", 0.23000000417232513, []Modifier{{"baby", 0.5, 1}}}})
	picked := decoded[TakeItemEntity](t, "take_item_entity", first("take_item_entity"))
	same(t, picked, TakeItemEntity{292, 13, 3})
}

// The usual flat world of the official server, and an empty place in the End, which is lower.
func TestRealChunk(t *testing.T) {
	var chunks []*grid.Chunk
	for _, text := range examples(t, "packets.json")["level_chunk_with_light"] {
		chunks = append(chunks, decoded[LevelChunk](t, "level_chunk_with_light", fromHex(t, text)).Chunk)
	}
	end, flat := chunks[0], chunks[1]
	if len(end.Sections) != 16 || len(flat.Sections) != 24 || flat.Column != (grid.Column{X: 0, Z: 1}) {
		t.Error(len(end.Sections), len(flat.Sections), flat.Column)
	}
	for i, want := range []string{"bedrock", "dirt", "dirt", "grass_block", "air"} {
		if got := blocks.Of(flat.Get(5, -64+i, 19)).Name; got != want {
			t.Error(i, got)
		}
	}
}

func nbtString(text string) []byte {
	return append(binary.BigEndian.AppendUint16(nil, uint16(len(text))), text...)
}

func nbtText(text string) []byte { return append([]byte{8}, nbtString(text)...) }

// chunkWith has one section and two kinds of blocks, 0 and 1. The last block has the number.
func chunkWith(number uint64) []byte {
	section := wire.Write().Bytes(0, 1, 0, 0, 4, 2, 0, 1)
	for range 255 {
		section.I64(0x1111111111111111)
	}
	section.I64(int64(number<<60|0x111111111111111)).Bytes(0, 0)
	return wire.Write().I32(3).I32(-2).Bytes(0).VarInt(len(section.Done())).Bytes(section.Done()...).
		Bytes(0).Bytes(make([]byte, 6)...).Done()
}

func TestChunk(t *testing.T) {
	event := decoded[LevelChunk](t, "level_chunk_with_light", chunkWith(0))
	same(t, event.Chunk.Column, grid.Column{X: 3, Z: -2})
	if a, b := event.Chunk.Get(48, -64, -32), event.Chunk.Get(63, -49, -17); a != 1 || b != 0 {
		t.Error(a, b)
	}
	if _, err := decode("level_chunk_with_light", chunkWith(2)); err == nil {
		t.Error("there are only 0 and 1 in the palette")
	}
}

func naturalChunk(t *testing.T) []byte {
	file, err := os.Open("testdata/natural_chunk.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	unpacked, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(unpacked)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// A chunk of a natural world. In one of its sections 18 biomes meet, made with fillbiome. The checksum of the blocks is
// that of what the bot in Python has read, which has walked around in such worlds for days.
func TestNaturalChunk(t *testing.T) {
	chunk := decoded[LevelChunk](t, "level_chunk_with_light", naturalChunk(t)).Chunk
	sum := uint32(0)
	for _, section := range chunk.Sections {
		for i := range 4096 {
			sum = crc32.Update(sum, crc32.IEEETable, binary.BigEndian.AppendUint32(nil, uint32(section.Get(i))))
		}
	}
	if chunk.Column != (grid.Column{X: 1, Z: 1}) || len(chunk.Sections) != 24 || sum != 4154393170 {
		t.Error(chunk.Column, len(chunk.Sections), sum)
	}
}

func TestSigns(t *testing.T) {
	sign := []byte{10, 10}
	sign = append(append(sign, nbtString("front_text")...), 9)
	sign = append(append(sign, nbtString("messages")...), 8, 0, 0, 0, 4)
	for _, line := range []string{"a", "", "b", "c"} {
		sign = append(sign, nbtString(line)...)
	}
	sign = append(sign, 0, 0)
	chunk := chunkWith(0)
	chunk = append(chunk[:len(chunk)-7], 2, 0x5f, 0, 70, 7) // two things with data at x 5, z 15 and y 70
	chunk = append(append(chunk, sign...), 0x00, 0, 0, 1, 0)
	event := decoded[LevelChunk](t, "level_chunk_with_light", append(chunk, make([]byte, 6)...))
	want := Sign{geom.Cell{X: 53, Y: 70, Z: -17}, [4]string{"a", "", "b", "c"}}
	same(t, event.Signs, []Sign{want})

	update := wire.Write().Position(want.Cell).VarInt(7)
	same(t, decoded[SignChanged](t, "block_entity_data", append(update.Done(), sign...)).Sign, want)
	chest := decoded[BlockDataChanged](t, "block_entity_data", wire.Write().Position(want.Cell).VarInt(1).Bytes(10, 0).Done())
	same(t, chest, BlockDataChanged{BlockData{want.Cell, "chest", map[string]any{}}})
	if _, err := decode("block_entity_data", wire.Write().Position(want.Cell).VarInt(99).Bytes(10, 0).Done()); err == nil {
		t.Error("there is no such kind")
	}
}

func TestAddEntity(t *testing.T) {
	body := wire.Write().VarInt(300).Bytes(make([]byte, 16)...).VarInt(gamedata.EntityIDs["item"]).F64(1.5).F64(64).F64(-2.5).
		Bytes(0, 0x20, 0x40, 0x80, 0).Done()
	event := decoded[AddEntity](t, "add_entity", body)
	same(t, event, AddEntity{Entity: 300, Type: 74, Position: geom.Vec{X: 1.5, Y: 64, Z: -2.5}, Pitch: 45, Yaw: 90, HeadYaw: -180})
	body[18] = 0xff
	if _, err := decode("add_entity", append(body, 0)); err == nil {
		t.Error("no such kind of entity")
	}
}

func TestEntityData(t *testing.T) {
	event := decoded[SetEntityData](t, "set_entity_data", fromHex(t, "ac02 000002 061405 ff"))
	same(t, event, SetEntityData{300, []Field{{0, 2}, {6, 5}}})
	same(t, decoded[SetEntityData](t, "set_entity_data", fromHex(t, "ac02ff")).Fields, []Field(nil))
	for _, text := range []string{"ac02 0063 02ff", "ac02", "ac02 0000"} {
		if _, err := decode("set_entity_data", fromHex(t, text)); err == nil {
			t.Error(text, "is wrong")
		}
	}
	// The cloud of a potion with particles of stone, written by the official server.
	for _, text := range []string{"010a100101ff", "010a107901ff", "010a107d01ff"} {
		event := decoded[SetEntityData](t, "set_entity_data", fromHex(t, text))
		same(t, event.Fields, []Field{{10, Raw(fromHex(t, text[6:10]))}})
	}

	cow := gamedata.EntityIDs["cow"]
	named, err := FieldNames(cow, []Field{{0, 2}, {9, 10.0}})
	if err != nil {
		t.Error(err)
	}
	same(t, named, map[string]any{"shared_flags": 2, "health": 10.0})
	if _, err := FieldNames(cow, []Field{{90, 1}}); err == nil {
		t.Error("a cow does not have so many fields")
	}
}

func TestValuesOfEntities(t *testing.T) {
	value := func(kind string, body ...byte) any {
		r := newReader(body)
		out := entityValues[slices.Index(gamedata.EntityValueKinds, kind)](r)
		if err := r.End(); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
		return out
	}
	at := geom.Cell{X: 1, Y: -2, Z: 3}
	same(t, value("byte", 0xff), -1)
	same(t, value("float", 0x3f, 0x80, 0, 0), 1.0)
	same(t, value("boolean", 1), true)
	same(t, value("optional_block_pos", 0), nil)
	same(t, value("optional_block_pos", wire.Write().Bool(true).Position(at).Done()...), at)
	same(t, value("optional_component", 0), nil)
	same(t, value("optional_component", append([]byte{1}, nbtText("Rex")...)...), "Rex")
	same(t, value("optional_unsigned_int", 0), nil)
	same(t, value("optional_unsigned_int", 1), 0)
	same(t, value("item_stack", 0), Stack{})
}

// Another slot follows when the highest bit is set.
func TestEquipment(t *testing.T) {
	dirt := ItemNamed("dirt")
	body := wire.Write().Bytes(7, 0x80, 1).VarInt(dirt.ID).Bytes(0, 0, 5, 0).Done()
	same(t, decoded[SetEquipment](t, "set_equipment", body),
		SetEquipment{7, []Equipment{{"mainhand", Stack{dirt, 1}}, {"head", Stack{}}}})
	if _, err := decode("set_equipment", []byte{7, 8, 0}); err == nil {
		t.Error("no such slot")
	}
}

// Numbers of entities are sent plus one. An arrow (6) that player 299 has shot, and nobody.
func TestDamage(t *testing.T) {
	event := decoded[DamageEvent](t, "damage_event", wire.Write().Bytes(1, 2).VarInt(300).VarInt(7).Bytes(0).Done())
	same(t, event, DamageEvent{Entity: 1, Kind: "cactus", Attacker: 299, Direct: 6})
	event = decoded[DamageEvent](t, "damage_event", []byte{1, 2, 0, 0, 0})
	same(t, event, DamageEvent{Entity: 1, Kind: "cactus", Attacker: -1, Direct: -1})
}

func respawnBody(kind int, name string, flags byte) []byte {
	return wire.Write().VarInt(kind).String("minecraft:"+name).Bytes(0, 0, 0, 0, 0, 0, flags).Done()
}

func TestRespawn(t *testing.T) {
	for flags, want := range map[byte][2]bool{0: {}, 1: {true, false}, 2: {false, true}} {
		event := decoded[Respawn](t, "respawn", respawnBody(0, "overworld", flags))
		if d := event.Dimension; d.Name != "overworld" || d.MinY != -64 {
			t.Error(d)
		}
		same(t, [2]bool{event.KeepAttributes, event.KeepData}, want)
	}
	if _, err := decode("respawn", respawnBody(9, "overworld", 0)); err == nil {
		t.Error("nobody knows how deep this dimension is")
	}
}

// On the ground, two steps; each is 10 ticks and a change in 1/4096 of a block.
func TestMoveEntity(t *testing.T) {
	step := wire.Write().U16(4096).U16(0xfff8).U16(1).Done()
	two := wire.Write().Bytes(7, 5, 1, 10).Bytes(step...).Bytes(10).Bytes(step...).Done()
	same(t, decoded[MoveEntity](t, "move_entity_pos", two), MoveEntity{7, [3]int{8192, -16, 2}, nil})
	one := append([]byte{7, 1}, step...)
	same(t, decoded[MoveEntity](t, "move_entity_pos", one), MoveEntity{7, [3]int{4096, -8, 1}, nil})
	same(t, decoded[MoveEntity](t, "move_entity_pos_rot", append(one, 0x40, 0x20)),
		MoveEntity{7, [3]int{4096, -8, 1}, &Look{90, 45}})
	same(t, decoded[MoveEntity](t, "move_entity_rot", []byte{7, 1, 0x40, 0x20}), MoveEntity{7, [3]int{}, &Look{90, 45}})
}

func TestBlocksChanged(t *testing.T) {
	section := int64(-1<<42 | 2<<20 | (1<<20 - 4)) // x -1, z 2, y -4
	change := 9<<12 | 1<<8 | 2<<4 | 3              // x 1, z 2, y 3
	same(t, decoded[BlocksChanged](t, "section_blocks_update", wire.Write().I64(section).Bytes(1).VarInt(change).Done()),
		BlocksChanged{[]BlockChange{{geom.Cell{X: -15, Y: -61, Z: 34}, 9}}})
	for _, state := range []int{gamedata.StateCount, 1e9} {
		if _, err := decode("block_update", wire.Write().I64(0).VarInt(state).Done()); err == nil {
			t.Error("no state", state)
		}
		if _, err := decode("section_blocks_update", wire.Write().I64(0).Bytes(1).VarInt(state<<12&math.MaxInt32).Done()); err == nil {
			t.Error("no state", state)
		}
	}
}

func TestSmallVector(t *testing.T) {
	if got := newReader([]byte{0}).smallVec(); got != (geom.Vec{}) {
		t.Error(got)
	}
	packed := uint64(1 | 32766<<3 | 16383<<18 | 0<<33) // scale 1; the biggest, zero and the smallest value
	data := binary.LittleEndian.AppendUint16(nil, uint16(packed))
	data = binary.BigEndian.AppendUint32(data, uint32(packed>>16))
	if got := newReader(data).smallVec(); got != (geom.Vec{X: 1, Y: 0, Z: -1}) {
		t.Error(got)
	}
}

func TestTime(t *testing.T) {
	real := examples(t, "packets.json")["set_time"]
	same(t, decoded[SetTime](t, "set_time", fromHex(t, real[1])),
		SetTime{531, map[string]Clock{"overworld": {531, 0, 1}, "the_end": {531, 0, 1}}})
	if _, err := decode("set_time", wire.Write().I64(1).Bytes(1, 9, 0).F32(0).F32(1).Done()); err == nil {
		t.Error("no such clock")
	}
}

// What comes from outside must not make a position that is no number.
func TestPlacesAreNumbers(t *testing.T) {
	for _, wrong := range []float64{math.NaN(), math.Inf(1)} {
		body := func(x float64, yaw float32) []byte {
			w := wire.Write().VarInt(1).F64(x)
			for range 5 {
				w.F64(0)
			}
			return w.F32(yaw).F32(0).I32(0).Done()
		}
		decoded[PlayerPosition](t, "player_position", body(1, 1))
		for _, body := range [][]byte{body(wrong, 1), body(1, float32(wrong))} {
			if _, err := decode("player_position", body); err == nil {
				t.Error(wrong)
			}
		}
	}
}

// Each value differs from the others, so that two in the wrong order do not pass. Layouts are from the documentation of
// the protocol. Nobody has recorded the first ones.
func TestLayouts(t *testing.T) {
	const one, two, minus = "3ff0000000000000", "4000000000000000", "c004000000000000" // 1, 2 and -2.5
	at := geom.Vec{X: 1, Y: 2, Z: -2.5}
	diamond := ItemNamed("diamond")
	stack := hex.EncodeToString(wire.Write().Bytes(3).VarInt(diamond.ID).Bytes(0, 0).Done())
	for _, test := range []struct {
		name, body string
		want       Event
	}{
		{"player_rotation", "42b40000 01 c1f00000 00", PlayerRotation{Yaw: 90, Pitch: -30, RelativeYaw: true}},
		{"player_rotation", "42b40000 00 c1f00000 01", PlayerRotation{Yaw: 90, Pitch: -30, RelativePitch: true}},
		{"player_look_at", "00" + one + two + minus + "00", PlayerLookAt{false, at}},
		{"player_look_at", "01" + one + two + minus + "01 ac02 01", PlayerLookAt{true, at}},
		{"teleport_entity", "ac02" + one + two + minus + two + one + minus + "42b40000 c1f00000 00000009 01",
			TeleportEntity{300, at, geom.Vec{X: 2, Y: 1, Z: -2.5}, 90, -30, RelativeX | RelativeYaw}},
		{"set_entity_link", "0000012c 0000000d", SetEntityLink{300, 13}},
		{"set_cursor_item", stack, SetCursorItem{Stack{diamond, 3}}},
		{"set_cursor_item", "00", SetCursorItem{}},
		{"set_player_inventory", "24" + stack, SetPlayerInventory{36, Stack{diamond, 3}}},
		{"mount_screen_open", "02 05 0000012c", MountScreenOpen{2, 5, 300}},
		{"container_close", "02", ContainerClose{2}},
		{"container_set_data", "02 0001 ffff", ContainerSetData{2, 1, -1}},

		{"container_set_content", "02 07 02 00" + stack + "00",
			ContainerSetContent{2, 7, []Stack{{}, {diamond, 3}}, Stack{}}},
		{"container_set_content", "02 07 00" + stack, ContainerSetContent{2, 7, []Stack{}, Stack{diamond, 3}}},
		{"container_set_slot", "02 07 0024" + stack, ContainerSetSlot{2, 7, 36, Stack{diamond, 3}}},
		{"set_held_slot", "05", SetHeldSlot{5}},
		{"set_experience", "3f000000 07 ac02", SetExperience{0.5, 7, 300}},
		{"set_health", "41200000 07 3f800000", SetHealth{10, 7, 1}},
		{"game_event", "03 40000000", GameEvent{GameModeChanged, 2}},
		{"remove_mob_effect", "ac02 00", RemoveMobEffect{300, gamedata.Effects[0]}},
		{"system_chat", hex.EncodeToString(nbtText("hi")) + "00", SystemChat{"hi", false}},
		{"system_chat", hex.EncodeToString(nbtText("hi")) + "01", SystemChat{"hi", true}},
		{"forget_level_chunk", "fffffffe 00000003", ForgetLevelChunk{grid.Column{X: 3, Z: -2}}}, // z is the first
		{"block_changed_ack", "ac02", BlockChangedAck{300}},
		{"remove_entities", "02 ac02 07", RemoveEntities{[]int{300, 7}}},
		{"set_passengers", "ac02 02 07 08", SetPassengers{300, []int{7, 8}}},
		{"set_passengers", "ac02 00", SetPassengers{300, []int{}}},
		{"rotate_head", "ac02 40", RotateHead{300, 90}},
		{"entity_position_sync", "ac02 00" + one + two + minus + "42b40000 c1f00000 41200000 01",
			EntityPositionSync{300, at, 90, -30, 10}},
	} {
		event, err := decode(test.name, fromHex(t, test.body))
		if err != nil {
			t.Errorf("%s: %v", test.name, err)
		}
		same(t, event, test.want)
	}
}

func TestPlayers(t *testing.T) {
	first, second := wire.UUID{15: 1}, wire.UUID{15: 2}
	// a new player with the game mode 1, and then only a change of the mode of another
	body := wire.Write().Bytes(1|1<<2, 1).Bytes(first[:]...).String("Steve").Bytes(0, 1).Done()
	same(t, decoded[PlayerInfoUpdate](t, "player_info_update", body), PlayerInfoUpdate{[]PlayerInfo{{first, "Steve", 1}}})
	body = wire.Write().Bytes(1<<2, 1).Bytes(second[:]...).Bytes(3).Done()
	same(t, decoded[PlayerInfoUpdate](t, "player_info_update", body), PlayerInfoUpdate{[]PlayerInfo{{second, "", 3}}})
	body = wire.Write().Bytes(1<<4, 1).Bytes(second[:]...).VarInt(300).Done() // only how quickly it answers
	same(t, decoded[PlayerInfoUpdate](t, "player_info_update", body), PlayerInfoUpdate{[]PlayerInfo{{second, "", -1}}})
	body = wire.Write().Bytes(1).Bytes(first[:]...).Done()
	same(t, decoded[PlayerInfoRemove](t, "player_info_remove", body), PlayerInfoRemove{[]wire.UUID{first}})

	chat := func(isSigned bool, kind int) []byte {
		w := wire.Write().VarInt(9).Bytes(first[:]...).VarInt(8).Bool(isSigned)
		if isSigned {
			w.Bytes(make([]byte, 256)...)
		}
		w.String("hello").I64(1).I64(2).Bytes(0, 0, 0).VarInt(kind + 1)
		return w.Bytes(nbtText("Steve")...).Bytes(0).Done()
	}
	same(t, decoded[PlayerChat](t, "player_chat", chat(false, 0)), PlayerChat{first, "hello", "chat", false})
	same(t, decoded[PlayerChat](t, "player_chat", chat(true, 2)), PlayerChat{first, "hello", "msg_command_incoming", true})
	same(t, decoded[PlayerChat](t, "player_chat", chat(false, 50)), PlayerChat{first, "hello", "", false})
}

func FuzzClientbound(f *testing.F) {
	names := slices.Sorted(func(yield func(string) bool) {
		for name := range clientbound {
			if !yield(name) {
				return
			}
		}
	})
	real := examples(f, "packets.json")
	for i, name := range names {
		for _, text := range real[name] {
			if body := fromHex(f, text); len(body) < 3000 {
				f.Add(uint8(i), body)
			}
		}
	}
	f.Fuzz(func(t *testing.T, number uint8, body []byte) {
		event, err := decode(names[int(number)%len(names)], body)
		if e, ok := event.(ContainerSetSlot); ok && err == nil {
			use(e.Stack)
		}
	})
}

// use everything of a stack that was read without an error.
func use(stack Stack) {
	item := stack.Item
	_, _ = item.Food()
	_, _ = item.Consumable()
	_, _ = item.Tool()
	_ = stack.String() + item.CustomName()
	_, _, _ = item.MaxStack(), item.Damage(), item.Modifiers()
	for _, inside := range item.Inside() {
		use(inside)
	}
}

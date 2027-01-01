package protocol

import (
	"errors"
	"fmt"

	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// clientbound are the packets of the game that the bot understands. The rest is skipped. nil is for one that says
// nothing that the bot needs.
var clientbound = map[string]func(*reader) Event{
	"login":                  readLogin,
	"respawn":                readRespawn,
	"player_position":        readPlayerPosition,
	"player_rotation":        readPlayerRotation,
	"player_look_at":         readPlayerLookAt,
	"set_health":             func(r *reader) Event { return SetHealth{r.float(), r.VarInt(), r.float()} },
	"set_experience":         func(r *reader) Event { return SetExperience{r.float(), r.VarInt(), r.VarInt()} },
	"game_event":             func(r *reader) Event { return GameEvent{int(r.U8()), r.float()} },
	"set_time":               readSetTime,
	"update_mob_effect":      readUpdateMobEffect,
	"remove_mob_effect":      readRemoveMobEffect,
	"update_attributes":      readUpdateAttributes,
	"player_info_update":     readPlayerInfoUpdate,
	"player_info_remove":     func(r *reader) Event { return PlayerInfoRemove{wire.List(r.Reader, r.UUID)} },
	"player_chat":            readPlayerChat,
	"system_chat":            func(r *reader) Event { return SystemChat{r.Text(), r.Bool()} },
	"level_chunk_with_light": readLevelChunk,
	"forget_level_chunk":     readForgetLevelChunk,
	"block_update":           readBlockUpdate,
	"section_blocks_update":  readSectionBlocksUpdate,
	"block_entity_data":      readBlockEntityData,
	"block_changed_ack":      func(r *reader) Event { return BlockChangedAck{r.VarInt()} },
	"add_entity":             readAddEntity,
	"remove_entities":        func(r *reader) Event { return RemoveEntities{wire.List(r.Reader, r.VarInt)} },
	"move_entity_pos":        func(r *reader) Event { return MoveEntity{Entity: r.VarInt(), Delta: readDelta(r)} },
	"move_entity_pos_rot":    func(r *reader) Event { return MoveEntity{r.VarInt(), readDelta(r), readLook(r)} },
	"move_entity_rot":        readMoveEntityRot,
	"rotate_head":            func(r *reader) Event { return RotateHead{r.VarInt(), r.Angle()} },
	"entity_position_sync":   readEntityPositionSync,
	"teleport_entity":        readTeleportEntity,
	"set_passengers":         func(r *reader) Event { return SetPassengers{r.VarInt(), wire.List(r.Reader, r.VarInt)} },
	"set_entity_link":        func(r *reader) Event { return SetEntityLink{int(r.I32()), int(r.I32())} },
	"set_entity_motion":      func(r *reader) Event { return SetEntityMotion{r.VarInt(), r.smallVec()} },
	"add_entity_motion":      func(r *reader) Event { return AddEntityMotion{r.VarInt(), r.smallVec()} },
	"set_entity_data":        func(r *reader) Event { return SetEntityData{r.VarInt(), readFields(r)} },
	"set_equipment":          readSetEquipment,
	"take_item_entity":       func(r *reader) Event { return TakeItemEntity{r.VarInt(), r.VarInt(), r.VarInt()} },
	"damage_event":           readDamageEvent,
	"container_set_content":  readContainerSetContent,
	"container_set_slot":     readContainerSetSlot,
	"set_player_inventory":   func(r *reader) Event { return SetPlayerInventory{r.VarInt(), readStack(r)} },
	"set_cursor_item":        func(r *reader) Event { return SetCursorItem{readStack(r)} },
	"set_held_slot":          func(r *reader) Event { return SetHeldSlot{r.VarInt()} },
	"container_set_data":     readContainerSetData,
	"open_screen":            readOpenScreen,
	"mount_screen_open":      func(r *reader) Event { return MountScreenOpen{r.VarInt(), r.VarInt(), int(r.I32())} },
	"container_close":        func(r *reader) Event { return ContainerClose{r.VarInt()} },
}

func nameOfEvent(event Event) string { return fmt.Sprintf("%T", event) }

// ---- the bot

func readSpawn(r *reader) (dimension Dimension, gameMode int) {
	kind := r.VarInt()
	dimension.Name, gameMode = plain(r.String()), r.VarInt()
	varInt(r)                        // game mode before
	boolean(r)                       // flat world
	optional(all(text, position))(r) // last death
	varInt(r)                        // rest from portals
	dimension.SeaLevel = r.VarInt()
	name, data := r.entry("dimension_type", kind) // the last, so that an error in it is not taken for one in the packet
	properties, _ := data.(map[string]any)
	lowest, ok := properties["min_y"].(int32)
	if !ok {
		r.Fail("dimension %d is not in the registry", kind)
	}
	dimension.MinY, dimension.Type = int(lowest), name
	dimension.describe(properties)
	return dimension, gameMode
}

func readLogin(r *reader) Event {
	entity := int(r.I32())
	boolean(r)                        // hardcore
	list(text)(r)                     // dimensions
	all(varInt, varInt, varInt)(r)    // most players, view distance, simulation distance
	all(boolean, boolean, boolean)(r) // reduced debug info, screen of death, limited crafting
	dimension, gameMode := readSpawn(r)
	all(boolean, boolean)(r) // online mode, only signed messages
	return Login{entity, dimension, gameMode}
}

func readRespawn(r *reader) Event {
	dimension, gameMode := readSpawn(r)
	flags := r.U8()
	return Respawn{dimension, gameMode, flags&1 != 0, flags&2 != 0}
}

func readPlayerPosition(r *reader) Event {
	return PlayerPosition{r.VarInt(), r.vec(), r.vec(), r.degrees(), r.degrees(), Relative(r.I32())}
}

func readPlayerRotation(r *reader) (event Event) {
	var out PlayerRotation
	out.Yaw, out.RelativeYaw = r.degrees(), r.Bool()
	out.Pitch, out.RelativePitch = r.degrees(), r.Bool()
	return out
}

func readPlayerLookAt(r *reader) Event {
	out := PlayerLookAt{r.VarInt() == 1, r.vec()}
	optional(all(varInt, varInt))(r) // the entity, and its feet or eyes
	return out
}

func readSetTime(r *reader) Event {
	out := SetTime{GameTime: r.I64(), Clocks: map[string]Clock{}}
	for count := r.Count(); count > 0 && r.Err() == nil; count-- {
		number := r.VarInt()
		clock := Clock{r.VarLong(), r.float(), r.float()}
		name, _ := r.entry("world_clock", number)
		if name == "" {
			r.Fail("unknown clock %d", number)
		}
		out.Clocks[name] = clock
	}
	return out
}

func readUpdateMobEffect(r *reader) Event {
	out := UpdateMobEffect{r.VarInt(), r.nameOf("effect", gamedata.Effects), r.VarInt(), r.VarInt()}
	r.U8() // how it is shown
	return out
}

func readRemoveMobEffect(r *reader) Event {
	return RemoveMobEffect{r.VarInt(), r.nameOf("effect", gamedata.Effects)}
}

func readUpdateAttributes(r *reader) Event {
	return UpdateAttributes{r.VarInt(), wire.List(r.Reader, func() Attribute {
		return Attribute{r.nameOf("attribute", gamedata.Attributes), r.F64(),
			wire.List(r.Reader, func() Modifier { return readModifier(r) })}
	})}
}

// ---- players and chat

func readProfile(r *reader) string {
	name := r.String()
	properties(r)
	return name
}

func readPlayerInfoUpdate(r *reader) Event {
	actions := r.U8()
	has := func(bit int) bool { return actions>>bit&1 != 0 }
	return PlayerInfoUpdate{wire.List(r.Reader, func() PlayerInfo {
		out := PlayerInfo{UUID: r.UUID(), GameMode: -1}
		if has(0) {
			out.Name = readProfile(r)
		}
		if has(1) {
			optional(all(uuid, position, text, text))(r) // the session of the chat, its end and the keys
		}
		if has(2) {
			out.GameMode = r.VarInt()
		}
		if has(3) {
			r.Bool() // listed
		}
		if has(4) {
			r.VarInt() // latency
		}
		if has(5) {
			optional(nbt)(r) // displayed name
		}
		if has(6) {
			r.VarInt() // order
		}
		if has(7) {
			r.Bool() // hat
		}
		return out
	})}
}

func signature(r *reader) { r.Bytes(256) }

func readPlayerChat(r *reader) Event {
	r.VarInt() // index among all messages
	out := PlayerChat{Sender: r.UUID()}
	r.VarInt() // index among messages of the sender
	if out.IsSigned = r.Bool(); out.IsSigned {
		signature(r)
	}
	out.Message = r.String()
	all(float64s, float64s)(r) // time and salt
	list(holder(signature))(r) // messages seen before
	optional(nbt)(r)           // changed by the server
	if r.VarInt() == 2 {
		text(r) // filtered characters
	}
	kind := r.VarInt() - 1
	if kind == -1 { // how to show and how to read it aloud follows
		decoration := all(text, list(varInt), nbt)
		all(decoration, decoration)(r)
	}
	nbt(r)           // name of the sender
	optional(nbt)(r) // name of the receiver
	out.Type, _ = r.entry("chat_type", kind)
	return out
}

// ---- blocks

func readLevelChunk(r *reader) Event {
	x, z := int(r.I32()), int(r.I32())
	for count := r.VarInt(); count > 0 && r.Err() == nil; count-- { // heights
		r.VarInt()
		r.Bytes(r.VarInt() * 8)
	}
	chunk := &grid.Chunk{X: x, Z: z, MinY: r.minY}
	out := LevelChunk{Chunk: chunk}
	data := wire.NewReader(r.Bytes(r.VarInt()))
	for data.Remaining() > 0 {
		data.U16() // number of blocks
		data.U16() // number of fluids
		chunk.Sections = append(chunk.Sections, grid.ReadSection(data))
		biomes, err := readBiomes(data)
		out.Biomes, out.Wrong = append(out.Biomes, biomes), errors.Join(out.Wrong, err)
	}
	if err := data.Err(); err != nil {
		r.Fail("%v", err)
	}
	if r.Err() != nil {
		return out
	}
	// The bot stands still where it has no blocks, and nobody sends the chunk again. So what is wrong from here on costs
	// only the data and the light.
	rest := *r
	rest.Reader = wire.NewReader(r.Rest())
	out.Wrong = errors.Join(out.Wrong, out.readBesides(&rest))
	return out
}

func (c *LevelChunk) readBesides(r *reader) (wrong error) {
	for count := r.Count(); count > 0 && r.Err() == nil; count-- {
		xz, y := int(r.U8()), int(r.I16())
		cell := geom.Cell{X: c.Chunk.X*16 + xz>>4, Y: y, Z: c.Chunk.Z*16 + xz&15}
		kind := r.VarInt()
		data := BlockData{Cell: cell}
		data.Data, _ = r.NBT().(map[string]any)
		if kind < 0 || kind >= len(gamedata.BlockEntities) {
			wrong = errors.Join(wrong, fmt.Errorf("unknown kind of data of a block %d at %v", kind, cell))
			continue
		}
		if r.Err() != nil {
			break
		}
		data.Kind = gamedata.BlockEntities[kind]
		if lines, ok := signLines(data.Data); ok {
			c.Signs = append(c.Signs, Sign{cell, lines})
		}
		c.Data = append(c.Data, data)
	}
	light := readLight(r)
	if err := r.End(); err != nil {
		return errors.Join(wrong, err)
	}
	c.Light = light
	return wrong
}

func readForgetLevelChunk(r *reader) Event {
	z, x := int(r.I32()), int(r.I32())
	return ForgetLevelChunk{grid.Column{X: x, Z: z}}
}

func readBlockUpdate(r *reader) Event {
	return BlocksChanged{[]BlockChange{{r.Position(), grid.ReadState(r.Reader)}}}
}

func readSectionBlocksUpdate(r *reader) Event {
	packed := r.I64()
	x, z, y := int(packed>>42)*16, int(packed<<22>>42)*16, int(packed<<44>>44)*16
	return BlocksChanged{wire.List(r.Reader, func() BlockChange {
		value := r.VarLong()
		state := value >> 12
		if state < 0 || state >= int64(gamedata.StateCount) {
			r.Fail("unknown block state %d among the changes", state)
		}
		in := int(value & 0xfff)
		return BlockChange{geom.Cell{X: x + in>>8, Y: y + in&15, Z: z + in>>4&15}, int(state)}
	})}
}

func readBlockData(r *reader, cell geom.Cell) BlockData {
	out := BlockData{Cell: cell, Kind: r.nameOf("kind of data of a block", gamedata.BlockEntities)}
	out.Data, _ = r.NBT().(map[string]any)
	return out
}

func readBlockEntityData(r *reader) Event {
	data := readBlockData(r, r.Position())
	if lines, ok := signLines(data.Data); ok {
		return SignChanged{Sign{data.Cell, lines}, data}
	}
	return BlockDataChanged{data}
}

// signLines is false for other blocks with data.
func signLines(data map[string]any) (lines [4]string, ok bool) {
	front, ok := data["front_text"].(map[string]any)
	messages, _ := front["messages"].([]any)
	for i, message := range messages[:min(len(messages), 4)] {
		lines[i] = wire.PlainText(message)
	}
	return lines, ok
}

// ---- entities

func readAddEntity(r *reader) Event {
	out := AddEntity{Entity: r.VarInt(), UUID: r.UUID(), Type: r.VarInt()}
	if out.Type < 0 || out.Type >= len(gamedata.Entities) {
		r.Fail("unknown kind of entity %d", out.Type)
	}
	out.Position, out.Velocity = r.vec(), r.smallVec()
	out.Pitch, out.Yaw, out.HeadYaw, out.Extra = r.Angle(), r.Angle(), r.Angle(), r.VarInt()
	return out
}

// readDelta: the move can have several steps, each from the end of the one before.
func readDelta(r *reader) (delta [3]int) {
	add := func() {
		for i := range delta {
			delta[i] += int(r.I16())
		}
	}
	steps := r.VarInt() >> 1 // the lowest bit is about the ground
	if steps == 0 {
		add()
		return delta
	}
	r.Bool() // starts immediately
	for ; steps > 0 && r.Err() == nil; steps-- {
		r.VarInt() // ticks
		add()
	}
	return delta
}

func readLook(r *reader) *Look { return &Look{r.Angle(), r.Angle()} }

func readMoveEntityRot(r *reader) Event {
	out := MoveEntity{Entity: r.VarInt()}
	r.Bool() // on the ground
	out.Look = readLook(r)
	return out
}

func readEntityPositionSync(r *reader) Event {
	out := EntityPositionSync{Entity: r.VarInt()}
	if r.VarInt() == 0 {
		out.Position = r.vec()
	} else {
		steps := wire.List(r.Reader, func() geom.Vec {
			defer r.VarInt() // ticks
			return r.vec()
		})
		if len(steps) == 0 {
			r.Fail("empty path of an entity")
		} else {
			out.Position = steps[len(steps)-1]
		}
		r.Bool() // starts immediately
	}
	out.Yaw, out.Pitch, out.HeadYaw = r.degrees(), r.degrees(), r.degrees()
	r.Bool() // on the ground
	return out
}

func readTeleportEntity(r *reader) Event {
	out := TeleportEntity{r.VarInt(), r.vec(), r.vec(), r.degrees(), r.degrees(), Relative(r.I32())}
	r.Bool() // on the ground
	return out
}

var equipmentSlots = []string{"mainhand", "offhand", "feet", "legs", "chest", "head", "body", "saddle"}

func readSetEquipment(r *reader) Event {
	out := SetEquipment{Entity: r.VarInt()}
	for more := true; more && r.Err() == nil; {
		slot := int(r.U8())
		more = slot&0x80 != 0
		slot &= 0x7f
		if slot >= len(equipmentSlots) {
			r.Fail("unknown equipment slot %d", slot)
			break
		}
		out.Equipment = append(out.Equipment, Equipment{equipmentSlots[slot], readStack(r)})
	}
	return out
}

func readDamageEvent(r *reader) Event {
	out := DamageEvent{Entity: r.VarInt()}
	out.Kind, _ = r.entry("damage_type", r.VarInt())
	out.Attacker, out.Direct = r.numberOrNone(), r.numberOrNone()
	out.Position = wire.Optional(r.Reader, r.vec)
	return out
}

// ---- inventory

func readContainerSetContent(r *reader) Event {
	return ContainerSetContent{r.VarInt(), r.VarInt(),
		wire.List(r.Reader, func() Stack { return readStack(r) }), readStack(r)}
}

func readContainerSetSlot(r *reader) Event {
	return ContainerSetSlot{r.VarInt(), r.VarInt(), int(r.I16()), readStack(r)}
}

func readContainerSetData(r *reader) Event {
	return ContainerSetData{r.VarInt(), int(r.I16()), int(r.I16())}
}

func readOpenScreen(r *reader) Event {
	return OpenScreen{r.VarInt(), r.nameOf("menu", gamedata.Menus), r.Text()}
}

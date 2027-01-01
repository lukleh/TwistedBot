package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// What both say all the time, whatever the bot does.
var usual = strings.Fields(`move_player_pos_rot client_tick_end keep_alive chunk_batch_received
	set_time chunk_batch_start chunk_batch_finished level_chunk_with_light forget_level_chunk set_chunk_cache_center`)

// tell what was heard, a line for each packet.
func (r *recorder) tell(all []heard, start time.Time, before *grid.View) {
	counts := map[string]int{}
	states := map[geom.Cell]*blocks.State{}
	for _, h := range all {
		if slices.Contains(usual, h.Name) {
			counts[h.Name]++
			continue
		}
		way := "->"
		if h.FromServer {
			way = "<-"
		}
		tick := float64(h.at.Sub(start)) / float64(timeStep)
		if h.Err != nil {
			fmt.Printf("%5.1f %s %s: %v\n", tick, way, h.Name, h.Err)
			continue
		}
		switch e := h.Event.(type) {
		case protocol.BlocksChanged:
			for _, c := range e.Changes {
				old := states[c.Cell]
				if old == nil {
					old = before.At(c.Cell)
				}
				states[c.Cell] = blocks.Of(c.State)
				fmt.Printf("%5.1f %s %s (%s): %v -> %v\n", tick, way, h.Name, r.from(c.Cell.Vec()), old, states[c.Cell])
			}
		default:
			fmt.Printf("%5.1f %s %s: %s\n", tick, way, h.Name, r.text(h.Packet))
		}
	}
	var left []string
	for _, name := range slices.Sorted(maps.Keys(counts)) {
		left = append(left, fmt.Sprintf("%dx %s", counts[name], name))
	}
	fmt.Println("and", strings.Join(left, ", "))
}

// from is a place as the trials count it.
func (r *recorder) from(at geom.Vec) string {
	at = at.Sub(r.origin.Vec())
	return fmt.Sprintf("%.4g %.4g %.4g", at.X, at.Y, at.Z)
}

func (r *recorder) looksAt() string {
	b := r.Bot
	block, ok := b.Grid.Ray(b.Body.Eyes(), geom.Direction(b.Body.Yaw, b.Body.Pitch), 5, false)
	if !ok {
		return "nothing solid"
	}
	return fmt.Sprintf("%v (%s)", block.State, r.from(block.Cell.Vec()))
}

// stackText has also the data in which the item differs from others with the name, the values as on the wire.
func stackText(stack protocol.Stack) string {
	out := stack.String()
	for in := wire.NewReader([]byte(stack.Changes)); in.Remaining() > 0 && in.Err() == nil; {
		kind, has, value := in.VarInt(), in.Bool(), in.Bytes(in.VarInt())
		if out += " " + gamedata.Components[kind]; has {
			out += fmt.Sprintf("=%x", value)
		} else {
			out += " gone"
		}
	}
	return out
}

func slotsText(slots []protocol.Stack) string {
	var out []string
	for i, stack := range slots {
		if !stack.IsEmpty() {
			out = append(out, fmt.Sprintf("%d: %s", i, stackText(stack)))
		}
	}
	return "[" + strings.Join(out, ", ") + "]"
}

// text of what is in the packet.
func (r *recorder) text(packet protocol.Packet) string {
	in := wire.NewReader(packet.Body)
	switch e := packet.Event.(type) {
	case protocol.ContainerSetSlot:
		return fmt.Sprintf("window %d, state %d, slot %d: %s", e.Window, e.State, e.Slot, stackText(e.Stack))
	case protocol.ContainerSetContent:
		return fmt.Sprintf("window %d, state %d, %s, cursor %v", e.Window, e.State, slotsText(e.Slots), e.Carried)
	case protocol.SetPlayerInventory:
		return fmt.Sprintf("slot %d: %s", e.Index, stackText(e.Stack))
	case protocol.AddEntity:
		return fmt.Sprintf("%d is a %s at %s, moves by %v, extra %d", e.Entity, gamedata.Entities[e.Type], r.from(e.Position),
			e.Velocity, e.Extra)
	case protocol.SetEntityData:
		return r.fieldsText(e)
	case nil:
	default:
		return fmt.Sprintf("%+v", e)
	}
	out := ""
	switch packet.Name { // what the bot does not read yet
	case "sound", "sound_entity":
		number := in.VarInt() - 1
		if number < 0 {
			out = in.String()
		} else if out = fmt.Sprint(number); number < len(r.sounds) {
			out = r.sounds[number]
		}
		in.VarInt() // whom it belongs to, such as blocks or players
		if packet.Name == "sound_entity" {
			out += fmt.Sprint(" of ", in.VarInt())
		} else { // in eighths of a block
			at := geom.Vec{X: float64(in.I32()) / 8, Y: float64(in.I32()) / 8, Z: float64(in.I32()) / 8}
			out += " at " + r.from(at)
		}
	case "level_event":
		kind, at, data := in.I32(), in.Position(), in.I32()
		out = fmt.Sprintf("%d at %s, data %d", kind, r.from(at.Vec()), data)
	case "level_particles":
		name := gamedata.Particles[in.VarInt()]
		if out = name; !gamedata.ParticlesWithData[name] {
			in.Bytes(2)
			out += " at " + r.from(geom.Vec{X: in.F64(), Y: in.F64(), Z: in.F64()})
		}
	case "entity_event":
		out = fmt.Sprintf("entity %d, event %d", in.I32(), in.I8())
	case "cooldown":
		out = fmt.Sprintf("%s, %d ticks", in.String(), in.VarInt())
	case "block_event":
		at := in.Position()
		out = fmt.Sprintf("%s, %d %d", r.from(at.Vec()), in.U8(), in.U8())
	case "player_action":
		out = fmt.Sprintf("action %d", in.VarInt())
		at, face := in.Position(), in.U8()
		out += fmt.Sprintf(" at %s, face %d, sequence %d", r.from(at.Vec()), face, in.VarInt())
	case "use_item":
		hand, sequence := in.VarInt(), in.VarInt()
		out = fmt.Sprintf("hand %d, sequence %d, yaw %.1f, pitch %.1f", hand, sequence, in.F32(), in.F32())
	case "use_item_on":
		hand, at, face := in.VarInt(), in.Position(), in.VarInt()
		in.Bytes(3*4 + 2) // the point and two flags
		out = fmt.Sprintf("hand %d, %s, side %s, sequence %d", hand, r.from(at.Vec()), faces[face], in.VarInt())
	default:
		out = fmt.Sprintf("%d bytes", len(packet.Body))
		if len(packet.Body) <= 16 {
			out = fmt.Sprintf("% x", packet.Body)
		}
	}
	if in.Err() != nil {
		out += fmt.Sprint(", ", in.Err())
	}
	return out
}

// fieldsText has the names of what the server says about an entity.
func (r *recorder) fieldsText(e protocol.SetEntityData) string {
	out, kind := fmt.Sprint(e.Entity), gamedata.EntityIDs["player"]
	if e.Entity != r.Bot.ID {
		entity := r.Bot.Entities.Get(e.Entity)
		if entity == nil {
			return fmt.Sprintf("%+v", e)
		}
		kind = entity.Type
		out += " " + entity.Name
	}
	fields, err := protocol.FieldNames(kind, e.Fields)
	if err != nil {
		return err.Error()
	}
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		out += fmt.Sprintf(", %s=%v", name, fields[name])
	}
	return out
}

func soundsIn(file string) ([]string, error) {
	text, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var all map[string]struct {
		Entries map[string]struct {
			Number int `json:"protocol_id"`
		}
	}
	if err := json.Unmarshal(text, &all); err != nil {
		return nil, err
	}
	sounds := all["minecraft:sound_event"].Entries
	out := make([]string, len(sounds))
	for name, sound := range sounds {
		out[sound.Number] = strings.TrimPrefix(name, "minecraft:")
	}
	return out, nil
}

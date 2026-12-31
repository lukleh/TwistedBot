package protocol

import (
	"slices"

	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// Field is what the server says about an entity besides its place: health, burning, what an item on the ground is and
// so on. The value is an int (also of a choice from a list), float64, string, bool, Stack, geom.Cell, wire.UUID, nil when
// it is not there, or Raw.
type Field struct {
	Index int // to gamedata.EntityFields of the kind of the entity
	Value any
}

// Raw is a value that the bot has no use for, as on the wire.
type Raw string

// FieldNames is the same by the names of the fields. An error when entities of the kind do not have them.
func FieldNames(entityType int, fields []Field) (map[string]any, error) {
	names := gamedata.EntityFields[entityType]
	out := make(map[string]any, len(fields))
	for _, field := range fields {
		if field.Index >= len(names) {
			return nil, &wire.Error{Text: gamedata.Entities[entityType] + " does not have so many fields"}
		}
		out[names[field.Index]] = field.Value
	}
	return out, nil
}

func readFields(r *reader) (out []Field) {
	for index := r.U8(); index != 0xff && r.Err() == nil; index = r.U8() {
		kind := r.VarInt()
		if kind < 0 || kind >= len(entityValues) {
			r.Fail("unknown kind %d of entity field %d", kind, index)
			break
		}
		out = append(out, Field{int(index), entityValues[kind](r)})
	}
	return out
}

var entityValues []func(*reader) any // by the number on the wire

func entityValueReaders() map[string]func(*reader) any {
	value := func(read skip) func(*reader) any { return func(r *reader) any { return Raw(r.raw(read)) } }
	maybe := func(read func(*reader) any) func(*reader) any {
		return func(r *reader) any {
			if !r.Bool() {
				return nil
			}
			return read(r)
		}
	}
	component := func(r *reader) any { return r.Text() }
	cell := func(r *reader) any { return r.Position() }
	readers := map[string]func(*reader) any{
		"byte":                             func(r *reader) any { return int(r.I8()) },
		"long":                             func(r *reader) any { return int(r.VarLong()) },
		"float":                            func(r *reader) any { return r.float() },
		"string":                           func(r *reader) any { return r.String() },
		"component":                        component,
		"optional_component":               maybe(component),
		"item_stack":                       func(r *reader) any { return readStack(r) },
		"boolean":                          func(r *reader) any { return r.Bool() },
		"block_pos":                        cell,
		"optional_block_pos":               maybe(cell),
		"optional_living_entity_reference": maybe(func(r *reader) any { return r.UUID() }),
		"optional_unsigned_int": func(r *reader) any {
			if value := r.numberOrNone(); value != -1 {
				return value
			}
			return nil
		},
		"rotations":           value(all(float32s, float32s, float32s)),
		"particle":            value(particle),
		"particles":           value(list(particle)),
		"villager_data":       value(all(varInt, varInt, varInt)),
		"optional_global_pos": value(optional(all(text, position))),
		"painting_variant":    value(painting),
		"vector3":             value(all(float32s, float32s, float32s)),
		"quaternion":          value(all(float32s, float32s, float32s, float32s)),
		"resolvable_profile":  value(profile),
	}
	for _, name := range []string{"int", "direction", "block_state", "optional_block_state", "pose", "cat_variant",
		"cat_sound_variant", "cow_variant", "cow_sound_variant", "wolf_variant", "wolf_sound_variant", "frog_variant",
		"pig_variant", "pig_sound_variant", "chicken_variant", "chicken_sound_variant", "zombie_nautilus_variant",
		"sniffer_state", "armadillo_state", "copper_golem_state", "weathering_copper_state", "humanoid_arm", "dye_color"} {
		readers[name] = func(r *reader) any { return r.VarInt() }
	}
	return readers
}

func particle(r *reader) {
	name := r.nameOf("particle", gamedata.Particles)
	if read, ok := particles[name]; ok {
		read(r)
	}
}

// The others have nothing but the kind.
var particles = map[string]skip{
	"block":                 varInt,
	"block_marker":          varInt,
	"dust_pillar":           varInt,
	"block_crumble":         varInt,
	"geyser":                int32s,
	"geyser_base":           all(int32s, float32s),
	"geyser_poof":           all(int32s, float32s),
	"geyser_plume":          int32s,
	"dragon_breath":         float32s,
	"dust":                  all(int32s, float32s),
	"dust_color_transition": all(int32s, int32s, float32s),
	"effect":                all(int32s, float32s),
	"entity_effect":         int32s,
	"falling_dust":          varInt,
	"tinted_leaves":         int32s,
	"sculk_charge":          float32s,
	"flash":                 int32s,
	"instant_effect":        all(int32s, float32s),
	"item":                  template,
	"vibration": all(func(r *reader) {
		if r.VarInt() == 0 {
			position(r)
		} else {
			all(varInt, float32s)(r) // an entity and the height of its eyes
		}
	}, varInt),
	"trail":            all(float64s, float64s, float64s, int32s, varInt),
	"current_down":     float32s,
	"bubble_column_up": float32s,
	"shriek":           varInt,
}

func init() {
	var have, need []string
	for name := range particles {
		have = append(have, name)
	}
	for name := range gamedata.ParticlesWithData {
		need = append(need, name)
	}
	slices.Sort(have)
	slices.Sort(need)
	if !slices.Equal(have, need) {
		panic("the program and the data of the game differ in particles")
	}
	for _, name := range need {
		if !slices.Contains(gamedata.Particles, name) {
			panic("the data of the game have no particle " + name)
		}
	}
}

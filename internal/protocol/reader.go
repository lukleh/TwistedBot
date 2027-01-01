package protocol

import (
	"math"
	"strings"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// An item can have items inside, and these again. Nobody makes more than a few levels.
const maxDepth = 100

// reader of a packet, with what is needed from the packets before it.
type reader struct {
	*wire.Reader
	depth      int
	registries Registries
	minY       int // of the dimension with the bot
}

func newReader(data []byte) *reader { return &reader{Reader: wire.NewReader(data)} }

// nested calls something that can have the same inside again.
func (r *reader) nested(read func()) {
	if r.depth++; r.depth > maxDepth {
		r.Fail("nested too deeply")
	}
	if r.Err() == nil {
		read()
	}
	r.depth--
}

// raw is what the function reads, as a copy.
func (r *reader) raw(read skip) string {
	start := *r.Reader
	read(r)
	return string(start.Bytes(start.Remaining() - r.Remaining()))
}

// finite number. Any other in a position would spoil all that is computed from it.
func (r *reader) finite(value float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		r.Fail("%v is no place and no angle", value)
		return 0
	}
	return value
}

func (r *reader) float() float64 { return float64(r.F32()) }

func (r *reader) degrees() float64 { return r.finite(r.float()) }

func (r *reader) vec() geom.Vec {
	return geom.Vec{X: r.finite(r.F64()), Y: r.finite(r.F64()), Z: r.finite(r.F64())}
}

// smallVec is a velocity in blocks per tick, usually in 6 bytes. [network.LpVec3]
func (r *reader) smallVec() geom.Vec {
	first := r.U8()
	if first == 0 {
		return geom.Vec{}
	}
	bits := uint64(first) | uint64(r.U8())<<8 | uint64(uint32(r.I32()))<<16
	scale := uint64(first & 3)
	if first&4 != 0 {
		scale |= uint64(uint32(r.VarInt())) << 2
	}
	part := func(shift int) float64 {
		value := float64(min(bits>>shift&0x7fff, 32766)) * 2 / 32766
		return (value - 1) * float64(scale)
	}
	return geom.Vec{X: part(3), Y: part(18), Z: part(33)}
}

// numberOrNone is sent as the number plus one, 0 for none. That is -1 here.
func (r *reader) numberOrNone() int { return r.VarInt() - 1 }

// nameOf reads an index to a list that does not change with the server.
func (r *reader) nameOf(what string, names []string) string {
	number := r.VarInt()
	if number < 0 || number >= len(names) {
		r.Fail("unknown %s %d", what, number)
		return ""
	}
	return names[number]
}

// nameIfKnown is for what does not stop the bot from reading on: empty for a number that is not in the list.
func (r *reader) nameIfKnown(names []string) string {
	if number := r.VarInt(); number >= 0 && number < len(names) {
		return names[number]
	}
	return ""
}

// plain is a name without the space in which all of the game itself are.
func plain(name string) string { return strings.TrimPrefix(name, "minecraft:") }

// ---- what has to be understood only to get behind it

type skip func(*reader)

func varInt(r *reader)   { r.VarInt() }
func int32s(r *reader)   { r.I32() }
func float32s(r *reader) { r.F32() }
func float64s(r *reader) { r.F64() }
func boolean(r *reader)  { r.Bool() }
func text(r *reader)     { r.Bytes(r.VarInt()) }
func uuid(r *reader)     { r.Bytes(16) }
func position(r *reader) { r.Bytes(8) }
func nbt(r *reader)      { r.NBT() }
func nothing(*reader)    {}

// drop makes a skip of a function that returns something.
func drop[T any](read func(*reader) T) skip { return func(r *reader) { read(r) } }

func all(parts ...skip) skip {
	return func(r *reader) {
		for _, part := range parts {
			part(r)
		}
	}
}

func optional(some skip) skip { return either(some, nothing) }

func either(first, second skip) skip {
	return func(r *reader) {
		if r.Bool() {
			first(r)
		} else {
			second(r)
		}
	}
}

func list(element skip) skip {
	return func(r *reader) {
		for count := r.Count(); count > 0 && r.Err() == nil; count-- {
			element(r)
		}
	}
}

// holder is the number in a registry plus one, or 0 and the value itself.
func holder(direct skip) skip {
	return func(r *reader) {
		if r.VarInt() == 0 {
			direct(r)
		}
	}
}

func oneOf(kinds ...skip) skip {
	return func(r *reader) {
		kind := r.VarInt()
		if kind < 0 || kind >= len(kinds) {
			r.Fail("unknown kind %d", kind)
			return
		}
		kinds[kind](r)
	}
}

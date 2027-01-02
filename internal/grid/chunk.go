package grid

import (
	"math/bits"

	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/wire"
)

const sectionSize = 16 * 16 * 16

var directBits = bits.Len(uint(gamedata.StateCount - 1))

// Section has the numbers of the block states of 16x16x16 blocks, ordered by y, z and x. Many are of one block only.
type Section struct {
	single uint16
	states *[sectionSize]uint16 // nil when all are the single one
	edit   int                  // of the grid, when this copy was made; see Grid.Freeze
}

// ReadState reads the number of a block state. A wrong one must not get into the world, it would fail only when
// something looks at it.
func ReadState(r *wire.Reader) int {
	id := r.VarInt()
	if id < 0 || id >= gamedata.StateCount {
		r.Fail("unknown block state %d", id)
		return 0
	}
	return id
}

func ReadSection(r *wire.Reader) *Section {
	size := int(r.U8())
	if size == 0 {
		return &Section{single: uint16(ReadState(r))}
	}
	var palette []uint16
	limit := gamedata.StateCount
	if size <= 8 {
		size = max(size, 4)
		palette = wire.List(r, func() uint16 { return uint16(ReadState(r)) })
		limit = len(palette)
	} else {
		size = directBits
	}
	s := &Section{states: new([sectionSize]uint16)}
	perLong, mask := 64/size, uint64(1)<<size-1
	for i := 0; i < sectionSize && r.Err() == nil; i += perLong {
		long := r.U64()
		for n := i; n < min(i+perLong, sectionSize); n++ {
			value := int(long & mask)
			long >>= size
			if value >= limit {
				r.Fail("block %d in a section that has %d", value, limit)
				break
			}
			if palette != nil {
				value = int(palette[value])
			}
			s.states[n] = uint16(value)
		}
	}
	return s
}

// SingleSection is of one block only.
func SingleSection(state int) *Section { return &Section{single: uint16(state)} }

// Get returns the state of a block, by y*256 + z*16 + x.
func (s *Section) Get(index int) int {
	if s.states == nil {
		return int(s.single)
	}
	return int(s.states[index])
}

func (s *Section) changed(index, state, edit int) *Section {
	if s.Get(index) == state {
		return s
	}
	if s.edit != edit || s.states == nil {
		copied := &Section{states: new([sectionSize]uint16), edit: edit}
		if s.states != nil {
			*copied.states = *s.states
		} else {
			for i := range copied.states {
				copied.states[i] = s.single
			}
		}
		s = copied
	}
	s.states[index] = uint16(state)
	return s
}

// Column of 16x16 blocks, by its coordinates in chunks.
type Column struct{ X, Z int }

// ColumnOf is the one with the block.
func ColumnOf(x, z int) Column { return Column{x >> 4, z >> 4} }

// Chunk is a column of blocks, divided into sections 16 blocks high.
type Chunk struct {
	Column
	MinY     int
	Sections []*Section
	edit     int
}

func (c *Chunk) Get(x, y, z int) int {
	number := (y - c.MinY) >> 4
	if number < 0 || number >= len(c.Sections) {
		return 0
	}
	return c.Sections[number].Get((y-c.MinY)&15<<8 | z&15<<4 | x&15)
}

// Section with the block at this height: its states by y*256 + z*16 + x, or nil when all are the single one. Nobody may
// change them. Out of the world there is air.
func (c *Chunk) Section(y int) (single int, states *[sectionSize]uint16) {
	number := (y - c.MinY) >> 4
	if number < 0 || number >= len(c.Sections) {
		return 0, nil
	}
	return int(c.Sections[number].single), c.Sections[number].states
}

// Find says where the blocks with these states are.
func (c *Chunk) Find(states map[int]bool) (out []geom.Cell) {
	for number, section := range c.Sections {
		if section.states == nil && !states[int(section.single)] {
			continue
		}
		for i := range sectionSize {
			if states[section.Get(i)] {
				out = append(out, geom.Cell{X: c.X*16 + i&15, Y: c.MinY + number*16 + i>>8, Z: c.Z*16 + i>>4&15})
			}
		}
	}
	return out
}

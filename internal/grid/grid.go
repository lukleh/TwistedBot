// Package grid has the blocks of one dimension that the server has sent, and questions about them.
package grid

import (
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/geom"
)

const maxBoxHeight = 1.5 // fences and walls reach into the block above them

// Block is a block state at a place.
type Block struct {
	Cell  geom.Cell
	State *blocks.State
}

// Name as somebody would say it.
func (b Block) Name() string   { return strings.ReplaceAll(b.State.Name, "_", " ") }
func (b Block) String() string { return b.Name() + " at " + b.Cell.String() }

// View answers questions about the blocks. That of a Grid is always up to date. One from Grid.Freeze stays as the world
// was then, so other threads can search in it while the bot goes on.
type View struct {
	chunks  map[Column]*Chunk
	instead map[geom.Cell]*blocks.State
	table   *table                      // of a frozen view, nil when it has none
	over    map[geom.Cell]*blocks.State // before all others; it belongs to somebody else, see Over
}

// table has the chunks once more, because a search asks for millions of blocks and a map is slow.
type table struct {
	first       Column
	width, long int
	chunks      []*Chunk
}

const biggestTable = 1 << 14 // chunks; when they are far from each other, the map has to do

func newTable(chunks map[Column]*Chunk) *table {
	if len(chunks) == 0 {
		return nil
	}
	low, high := Column{math.MaxInt, math.MaxInt}, Column{math.MinInt, math.MinInt}
	for c := range chunks {
		low, high = Column{min(low.X, c.X), min(low.Z, c.Z)}, Column{max(high.X, c.X), max(high.Z, c.Z)}
	}
	t := &table{first: low, width: high.X - low.X + 1, long: high.Z - low.Z + 1}
	if t.width > biggestTable || t.long > biggestTable || t.width*t.long > biggestTable {
		return nil
	}
	t.chunks = make([]*Chunk, t.width*t.long)
	for c, chunk := range chunks {
		t.chunks[(c.X-low.X)*t.long+c.Z-low.Z] = chunk
	}
	return t
}

// With is the same world with other blocks at some places, to find out what would be if the bot changed them.
func (v *View) With(instead map[geom.Cell]*blocks.State) *View {
	all := maps.Clone(v.instead)
	if all == nil {
		all = map[geom.Cell]*blocks.State{}
	}
	maps.Copy(all, v.over)
	maps.Copy(all, instead)
	return &View{chunks: v.chunks, instead: all, table: v.table}
}

// Over is With for somebody who tries many changes, one after another. It does not copy the map: what its owner puts in
// or takes out later is so in the view at once. It is for the goroutine of the owner only.
func (v *View) Over(instead map[geom.Cell]*blocks.State) *View {
	if v.over != nil {
		v = v.With(nil)
	}
	return &View{v.chunks, v.instead, v.table, instead}
}

// IsChanged is whether the view has other blocks than its chunks, see With and Over.
func (v *View) IsChanged() bool { return len(v.over)+len(v.instead) > 0 }

func (v *View) IsLoaded(x, z int) bool { return v.Chunk(ColumnOf(x, z)) != nil }

// Chunk is nil when the server has not sent it.
func (v *View) Chunk(column Column) *Chunk {
	if t := v.table; t != nil {
		x, z := column.X-t.first.X, column.Z-t.first.Z
		if uint(x) >= uint(t.width) || uint(z) >= uint(t.long) {
			return nil
		}
		return t.chunks[x*t.long+z]
	}
	return v.chunks[column]
}

// Columns of all chunks, in order.
func (v *View) Columns() []Column {
	return slices.SortedFunc(maps.Keys(v.chunks), func(a, b Column) int {
		if a.X != b.X {
			return a.X - b.X
		}
		return a.Z - b.Z
	})
}

func (v *View) At(c geom.Cell) *blocks.State { return v.State(c.X, c.Y, c.Z) }

func (v *View) State(x, y, z int) *blocks.State {
	if len(v.over) > 0 {
		if state := v.over[geom.Cell{X: x, Y: y, Z: z}]; state != nil {
			return state
		}
	}
	if len(v.instead) > 0 {
		if state := v.instead[geom.Cell{X: x, Y: y, Z: z}]; state != nil {
			return state
		}
	}
	chunk := v.Chunk(ColumnOf(x, z))
	if chunk == nil {
		return blocks.Unknown
	}
	return blocks.Of(chunk.Get(x, y, z))
}

func (v *View) Block(c geom.Cell) Block { return Block{c, v.At(c)} }

// BlocksIn are those whose cell the box overlaps; touching its side is not enough.
func (v *View) BlocksIn(box geom.Box) (out []Block) {
	x0, x1 := geom.Span(box.MinX, box.MaxX)
	y0, y1 := geom.Span(box.MinY, box.MaxY)
	z0, z1 := geom.Span(box.MinZ, box.MaxZ)
	for x := x0; x < x1; x++ {
		for y := y0; y < y1; y++ {
			for z := z0; z < z1; z++ {
				out = append(out, v.Block(geom.Cell{X: x, Y: y, Z: z}))
			}
		}
	}
	return out
}

// CollisionsIn are the collision boxes of all the blocks that can reach into the box.
func (v *View) CollisionsIn(box geom.Box) (out []geom.Box) {
	for _, block := range v.BlocksIn(box.ExtendTo(0, 1-maxBoxHeight, 0)) {
		for _, shape := range block.State.Collision {
			out = append(out, shape.At(block.Cell))
		}
	}
	return out
}

// IsFree is whether nothing of CollisionsIn collides with the box.
func (v *View) IsFree(box geom.Box) bool { return v.isFree(box, false) }

// IsPassable is the same for somebody who opens closed doors.
func (v *View) IsPassable(box geom.Box) bool { return v.isFree(box, true) }

// The search for a way spends most of its time here.
func (v *View) isFree(b geom.Box, opensDoors bool) bool {
	const t = geom.Tolerance
	lowX, lowY, lowZ, highX, highY, highZ := b.MinX+t, b.MinY+t, b.MinZ+t, b.MaxX-t, b.MaxY-t, b.MaxZ-t
	x0, x1 := geom.Span(b.MinX, b.MaxX)
	y0, y1 := geom.Span(b.MinY+1-maxBoxHeight, b.MaxY)
	z0, z1 := geom.Span(b.MinZ, b.MaxZ)
	for x := x0; x < x1; x++ {
		for z := z0; z < z1; z++ {
			for y := y0; y < y1; y++ {
				state := v.State(x, y, z)
				boxes := state.Collision
				if opensDoors {
					boxes = state.Passage
				}
				dx, dy, dz := float64(x), float64(y), float64(z)
				for i := range boxes {
					o := &boxes[i]
					if o.MaxY+dy > lowY && o.MinY+dy < highY && o.MaxX+dx > lowX && o.MinX+dx < highX &&
						o.MaxZ+dz > lowZ && o.MinZ+dz < highZ {
						return false
					}
				}
			}
		}
	}
	return true
}

// AllLoaded is whether the server has sent everything around the box.
func (v *View) AllLoaded(box geom.Box) bool {
	x0, x1 := geom.Span(box.MinX, box.MaxX)
	z0, z1 := geom.Span(box.MinZ, box.MaxZ)
	for x := x0 >> 4; x <= (x1-1)>>4; x++ {
		for z := z0 >> 4; z <= (z1-1)>>4; z++ {
			if v.chunks[Column{x, z}] == nil {
				return false
			}
		}
	}
	return true
}

// StandingOn is the cell with the feet of a standing, climbing or swimming player; false in the air.
func (v *View) StandingOn(body geom.Box) (geom.Cell, bool) {
	center := geom.Cell{X: geom.Floor(body.MiddleX()), Y: geom.Floor(body.MinY + geom.Tolerance), Z: geom.Floor(body.MiddleZ())}
	best, found := geom.Cell{}, false
	below := body.Offset(0, -0.01, 0)
	for _, box := range v.CollisionsIn(body.ExtendTo(0, -0.01, 0)) {
		if !geom.Eq(box.MaxY, body.MinY) || !box.Collides(below) {
			continue
		}
		x, z := geom.Floor(box.MinX), geom.Floor(box.MinZ)
		if x == center.X && z == center.Z {
			return center, true
		}
		if !found {
			best, found = geom.Cell{X: x, Y: center.Y, Z: z}, true
		}
	}
	if found {
		return best, true
	}
	state := v.At(center)
	return center, state.IsClimbable || state.IsWater
}

// Ray returns the first block that it hits, false when there is none in the distance. A click hits grass and torches
// too, but mobs see through everything that does not stop them.
func (v *View) Ray(origin, direction geom.Vec, most float64, seesThroughPlants bool) (Block, bool) {
	cell := [3]int{geom.Floor(origin.X), geom.Floor(origin.Y), geom.Floor(origin.Z)}
	start, step := [3]float64{origin.X, origin.Y, origin.Z}, [3]float64{direction.X, direction.Y, direction.Z}
	var advance [3]int
	var perCell, border [3]float64
	for i, d := range step {
		switch {
		case d > 0:
			advance[i], perCell[i], border[i] = 1, 1/d, (float64(cell[i])+1-start[i])/d
		case d < 0:
			advance[i], perCell[i], border[i] = -1, -1/d, (float64(cell[i])-start[i])/d
		default:
			perCell[i], border[i] = math.Inf(1), math.Inf(1)
		}
	}
	for travelled := 0.0; travelled <= most; {
		block := v.Block(geom.Cell{X: cell[0], Y: cell[1], Z: cell[2]})
		if block.State == blocks.Unknown {
			return Block{}, false
		}
		boxes := block.State.Outline
		if seesThroughPlants {
			boxes = block.State.Collision
		}
		for _, box := range boxes {
			if box.At(block.Cell).Hits(origin, direction) {
				return block, true
			}
		}
		axis := 0
		for i := 1; i < 3; i++ {
			if border[i] < border[axis] {
				axis = i
			}
		}
		travelled = border[axis]
		border[axis] += perCell[axis]
		cell[axis] += advance[axis]
	}
	return Block{}, false
}

// Observer hears what happens to the blocks, always in the tick.
type Observer interface {
	BlockChanged(cell geom.Cell)  // to another state
	ColumnReplaced(column Column) // by a new one, or it is not there any more
}

// Grid is the world as it is now. Only the thread of the tick may use it; others get a View from Freeze.
type Grid struct {
	View
	observers []Observer
	edit      int
}

func New() *Grid { return &Grid{chunks: map[Column]*Chunk{}} }

// Freeze returns the world as it is now, for other threads. It costs little: what changes later is copied before that.
func (g *Grid) Freeze() *View {
	g.edit++
	return &View{chunks: maps.Clone(g.chunks), instead: maps.Clone(g.instead), table: newTable(g.chunks)}
}

// Observe until the returned function is called.
func (g *Grid) Observe(observer Observer) (stop func()) {
	g.observers = append(slices.Clone(g.observers), observer)
	return func() {
		g.observers = slices.DeleteFunc(slices.Clone(g.observers), func(o Observer) bool { return o == observer })
	}
}

func (g *Grid) Load(chunk *Chunk) {
	g.chunks[chunk.Column] = chunk
	chunk.edit = -1 // it may be in the hands of the one who has made it
	g.replaced(chunk.Column)
}

func (g *Grid) Unload(column Column) {
	delete(g.chunks, column)
	g.replaced(column)
}

func (g *Grid) replaced(column Column) {
	for _, observer := range g.observers {
		observer.ColumnReplaced(column)
	}
}

// Seen says of which blocks of a column the bot knows what they are: one bit for each, nil for a section of none.
type Seen []*[sectionSize / 64]uint64

// SeenOf a chunk with places that are blocks.Unseen.
func SeenOf(chunk *Chunk) Seen {
	seen := make(Seen, len(chunk.Sections))
	for number, section := range chunk.Sections {
		if section.states == nil && int(section.single) == blocks.UnseenID {
			continue
		}
		bits := new([sectionSize / 64]uint64)
		for i := range sectionSize {
			if section.Get(i) != blocks.UnseenID {
				bits[i/64] |= 1 << (i % 64)
			}
		}
		seen[number] = bits
	}
	return seen
}

// Hide returns the chunk with blocks.Unseen in all places that are not among the seen ones. Of the open sky, sections
// of nothing but air above all others, it hides nothing.
func Hide(chunk *Chunk, seen Seen) *Chunk {
	out := &Chunk{Column: chunk.Column, MinY: chunk.MinY, Sections: slices.Clone(chunk.Sections)}
	isSky := true
	for number, section := range slices.Backward(chunk.Sections) {
		if isSky = isSky && section.isAir(); isSky {
			continue
		}
		hidden := SingleSection(blocks.UnseenID)
		if number < len(seen) && seen[number] != nil {
			for i := range sectionSize {
				if seen[number][i/64]&(1<<(i%64)) != 0 {
					hidden = hidden.changed(i, section.Get(i), 0)
				}
			}
		}
		out.Sections[number] = hidden
	}
	return out
}

func (s *Section) isAir() bool {
	if s.states == nil {
		return blocks.Of(int(s.single)).IsAir
	}
	for _, id := range s.states {
		if !blocks.Of(int(id)).IsAir {
			return false
		}
	}
	return true
}

// Change does nothing where the server has not sent the chunk.
func (g *Grid) Change(cell geom.Cell, state int) {
	column := ColumnOf(cell.X, cell.Z)
	chunk := g.chunks[column]
	if chunk == nil || chunk.Get(cell.X, cell.Y, cell.Z) == state {
		return
	}
	number := (cell.Y - chunk.MinY) >> 4
	if number < 0 || number >= len(chunk.Sections) {
		return
	}
	if chunk.edit != g.edit {
		chunk = &Chunk{chunk.Column, chunk.MinY, slices.Clone(chunk.Sections), g.edit}
		g.chunks[column] = chunk
	}
	index := (cell.Y-chunk.MinY)&15<<8 | cell.Z&15<<4 | cell.X&15
	chunk.Sections[number] = chunk.Sections[number].changed(index, state, g.edit)
	for _, observer := range g.observers {
		observer.BlockChanged(cell)
	}
}

// Places are cells with something about each.
type Places[T any] map[geom.Cell]T

// Watch removes the places whose block changes or that the bot does not see any more, until the returned function is
// called. What is still there has been the same all the time, not only the same again.
func Watch[T any](g *Grid, places Places[T]) (stop func()) {
	return g.Observe(&watched[T]{places, true})
}

// Keep is the same, but only a change takes a place out, not a chunk that has gone.
func Keep[T any](g *Grid, places Places[T]) (stop func()) {
	return g.Observe(&watched[T]{places, false})
}

type watched[T any] struct {
	places       Places[T]
	alsoOfChunks bool
}

func (w *watched[T]) BlockChanged(cell geom.Cell) { delete(w.places, cell) }

func (w *watched[T]) ColumnReplaced(column Column) {
	for cell := range w.places {
		if w.alsoOfChunks && ColumnOf(cell.X, cell.Z) == column {
			delete(w.places, cell)
		}
	}
}

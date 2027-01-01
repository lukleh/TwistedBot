// Package path knows where the bot can stand, between which cells it can move, and how to get from one to another. It
// opens the doors on its way.
//
// A search works on a frozen view of the world, on any goroutine, until its context ends. It goes from cell to cell and
// finds the best way there is; a hundred thousand cells take about half a second, and most ways a few milliseconds. So
// there is no coarser map of the world beside it, which would have to follow each change.
//
// All steps come from Space.appendNext, their prices from search.price. A movement of another kind belongs there. A step
// for which the bot has to dig first is one too: change.go tries it in the world as it is after that, with the same
// CanGo. The way then has some Work besides its cells.
package path

import (
	"math"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
)

const (
	MaxFall     = 3 // blocks, more would hurt
	StepHeight  = 0.6
	JumpHeight  = 1.25
	thin        = 0.25 // width of the post of a fence
	safeFall    = 0.5  // onto farmland; from higher it can turn into dirt, and the crop is lost
	slippery    = 0.6  // friction of ordinary blocks; the bot slides on those that have more
	highestStep = 2    // cells, when the bot stands on farmland and such, lower than a block
)

// The bot walks through the middle of blocks, so only this part of a block has to be free. Variables, because constants
// would be computed exactly and not as doubles.
var radius, half = geom.PlayerRadius, 0.5
var near, far = half - radius, half + radius

// sides are the eight neighbouring columns, the straight ones first.
var sides = [8][2]int{{-1, 0}, {0, -1}, {0, 1}, {1, 0}, {-1, -1}, {-1, 1}, {1, -1}, {1, 1}}

// floor is how high somebody in the middle of a block stands on it: NaN when nothing is there, and infinite for a thin
// post, such as a lightning rod or a brewing stand. The bot would slip from it when it jumps there, so it can only be a
// floor for the bot that already stands on it. Lower ones, such as a lantern, are stepped over.
type floor struct{ height, whenOnIt float64 }

var floors = func() []floor {
	out := make([]floor, gamedata.StateCount)
	for id := range out {
		out[id] = floorOf(blocks.Of(id))
	}
	return out
}()

func floorOf(state *blocks.State) floor {
	top, isWide := math.NaN(), false
	for _, b := range state.Collision {
		if !geom.Lt(b.MinX, far) || !geom.Gt(b.MaxX, near) || !geom.Lt(b.MinZ, far) || !geom.Gt(b.MaxZ, near) {
			continue
		}
		wide := max(b.MaxX-b.MinX, b.MaxZ-b.MinZ) > thin
		switch {
		case math.IsNaN(top) || b.MaxY > top:
			top, isWide = b.MaxY, wide
		case b.MaxY == top:
			isWide = isWide || wide
		}
	}
	if math.IsNaN(top) || isWide || geom.Lte(top, StepHeight) {
		return floor{top, top}
	}
	return floor{math.Inf(1), top}
}

// Place is the bot with its feet in a cell. It does not change.
type Place struct {
	Cell       geom.Cell
	Block      *blocks.State // at the feet
	FloorY     float64       // where the feet are; the bottom of the cell when nothing is there to stand on
	CanBe      bool          // there is room, and nothing harmful
	CanStand   bool
	CanHold    bool // in water or on something to climb
	IsSlippery bool
	Why        Refusal // it cannot be there; Allowed for a place where it can
	maxRise    float64
	id         int32 // in its Space, from 1; 0 when the bot cannot get there
}

// IsReachable is whether a way can lead there.
func (p *Place) IsReachable() bool { return p.CanStand || p.CanBe && p.CanHold }

// Middle of the floor.
func (p *Place) Middle() geom.Vec {
	return geom.Vec{X: float64(p.Cell.X) + 0.5, Y: p.FloorY, Z: float64(p.Cell.Z) + 0.5}
}

// IsUnder is whether the point is in the column of the cell.
func (p *Place) IsUnder(x, z float64) bool {
	cx, cz := float64(p.Cell.X), float64(p.Cell.Z)
	return geom.Lte(cx, x) && geom.Lte(x, cx+1) && geom.Lte(cz, z) && geom.Lte(z, cz+1)
}

// IsUnderAllOf is whether the whole body is in the column of the cell.
func (p *Place) IsUnderAllOf(body geom.Box) bool {
	return p.IsUnder(body.MinX, body.MinZ) && p.IsUnder(body.MaxX, body.MaxZ)
}

// Hangs is whether only what it climbs on holds the bot there, without a floor or water.
func (p *Place) Hangs() bool { return p.CanHold && !p.CanStand && !p.Block.IsWater }

// Carries is whether feet at this height stand on its floor, or are in its water or on its ladder.
func (p *Place) Carries(feetY float64) bool {
	y := float64(p.Cell.Y)
	return p.CanStand && geom.Eq(feetY, p.FloorY) || p.CanHold && geom.Lte(y, feetY) && feetY < y+1
}

// Space has the places of a view and the steps between them. It remembers what it has worked out, so it is of use only
// as long as the blocks stay as they are, and only for one goroutine. One without pages remembers nothing, for a world
// that changes all the time.
type Space struct {
	view   *grid.View
	unseen *blocks.State // what a block counts as that the bot has not seen
	depth  int           // blocks that a step may go down
	start  *Place
	pages  map[geom.Cell]*page
	recent [64]*page
	places [][]Place // in parts that never move
	count  int32
}

const partSize = 1024

// page is what is known about 16x16x16 cells.
type page struct {
	key   geom.Cell
	ids   [4096]int32 // of the places: 0 when it is not known yet, -1 when the bot cannot get there
	kinds [4096]kind
}

// kind of a block, as much as most of the questions need. A search asks a hundred times for each place, and to look
// into the world each time would take half of its time.
type kind uint8

const (
	known   kind = 1 << iota
	harmful      // also what is not loaded
	low          // nothing of it is in the way above its cell
	empty        // nothing of it is in the way of somebody who opens doors
	hidden       // the bot has not seen it, also where it expects stone
)

func NewSpace(view *grid.View) *Space {
	return &Space{view: view, unseen: blocks.Unseen, depth: MaxFall, pages: map[geom.Cell]*page{}}
}

// NewSpaceFrom is for somebody who is in the cell already, whatever it stands on, even in the air.
func NewSpaceFrom(view *grid.View, start geom.Cell) *Space { return NewSpace(view).from(start) }

func (s *Space) from(start geom.Cell) *Space {
	place := s.look(start, true)
	s.start = s.keep(place)
	if place.IsReachable() {
		*s.slot(start) = s.start.id
	} else {
		*s.slot(start) = -1
	}
	return s
}

func (s *Space) page(x, y, z int) *page {
	key := geom.Cell{X: x >> 4, Y: y >> 4, Z: z >> 4}
	recent := &s.recent[key.X&3|key.Z&3<<2|key.Y&3<<4]
	p := *recent
	if p == nil || p.key != key {
		if p = s.pages[key]; p == nil {
			p = &page{key: key}
			s.pages[key] = p
		}
		*recent = p
	}
	return p
}

func inPage(x, y, z int) int { return y&15<<8 | z&15<<4 | x&15 }

func (s *Space) slot(c geom.Cell) *int32 { return &s.page(c.X, c.Y, c.Z).ids[inPage(c.X, c.Y, c.Z)] }

func (s *Space) state(x, y, z int) *blocks.State {
	state := s.view.State(x, y, z)
	if state == blocks.Unseen {
		return s.unseen
	}
	return state
}

func (s *Space) kind(x, y, z int) kind {
	if s.pages == nil {
		return s.readKind(x, y, z)
	}
	k := &s.page(x, y, z).kinds[inPage(x, y, z)]
	if *k == 0 {
		*k = s.readKind(x, y, z)
	}
	return *k
}

func (s *Space) readKind(x, y, z int) kind {
	k := kindOf(s.state(x, y, z))
	if s.view.State(x, y, z) == blocks.Unseen {
		k |= hidden
	}
	return k
}

func kindOf(state *blocks.State) kind {
	k := known | low | empty
	if state.IsHarmful {
		k |= harmful
	}
	for _, box := range state.Passage {
		k &^= empty
		if box.MaxY > 1 {
			k &^= low
		}
	}
	return k
}

func (s *Space) isHarmful(x, y, z int) bool { return s.kind(x, y, z)&harmful != 0 }

// isFree is IsPassable of the view. Mostly there is only air around, and a floor below.
func (s *Space) isFree(b geom.Box) bool {
	x0, x1 := geom.Span(b.MinX, b.MaxX)
	y0, y1 := geom.Span(b.MinY, b.MaxY)
	z0, z1 := geom.Span(b.MinZ, b.MaxZ)
	for x := x0; x < x1; x++ {
		for z := z0; z < z1; z++ {
			if s.kind(x, y0-1, z)&low == 0 {
				return s.view.IsPassable(b)
			}
			for y := y0; y < y1; y++ {
				if s.kind(x, y, z)&empty == 0 {
					return s.view.IsPassable(b)
				}
			}
		}
	}
	return true
}

func (s *Space) keep(p Place) *Place {
	if int(s.count)%partSize == 0 {
		s.places = append(s.places, make([]Place, 0, partSize))
	}
	s.count++
	p.id = s.count
	last := &s.places[len(s.places)-1]
	*last = append(*last, p)
	return &(*last)[len(*last)-1]
}

func (s *Space) byID(id int32) *Place { return &s.places[(id-1)/partSize][(id-1)%partSize] }

// reachable is the place at the cell, nil when no way leads there.
func (s *Space) reachable(c geom.Cell) *Place {
	if s.pages == nil {
		if p := s.look(c, false); p.IsReachable() {
			return &p
		}
		return nil
	}
	slot := s.slot(c)
	switch {
	case *slot > 0:
		return s.byID(*slot)
	case *slot < 0:
		return nil
	}
	if p := s.look(c, false); p.IsReachable() {
		kept := s.keep(p)
		*slot = kept.id
		return kept
	}
	*slot = -1
	return nil
}

// At is the place at the cell, also when the bot cannot get there.
func (s *Space) At(c geom.Cell) *Place {
	if s.start != nil && s.start.Cell == c {
		return s.start
	}
	if p := s.reachable(c); p != nil {
		return p
	}
	p := s.look(c, false)
	return &p
}

func (s *Space) look(c geom.Cell, isStart bool) Place {
	below, here := s.state(c.X, c.Y-1, c.Z), s.state(c.X, c.Y, c.Z)
	p := Place{Cell: c, Block: here, FloorY: float64(c.Y), CanHold: here.IsWater || here.IsClimbable, maxRise: StepHeight,
		IsSlippery: max(below.Friction, here.Friction) > slippery}
	jump := here.JumpFactor
	if jump == 1 {
		jump = below.JumpFactor
	}
	if jump == 1 { // honey holds the bot
		p.maxRise = JumpHeight
	}
	hasFloor, isFilled, isLow := false, false, false
	if top := heightOf(here, isStart); !math.IsNaN(top) { // a slab, a carpet, soul sand...
		if isFilled = top >= 1; !isFilled {
			p.FloorY, hasFloor, isLow = p.FloorY+top, true, true
		}
	} else if top := heightOf(below, isStart); top >= 1 && !math.IsInf(top, 1) { // more than 1 for fences and walls
		p.FloorY, hasFloor = p.FloorY+top-1, true
	}
	if !hasFloor && !p.CanHold {
		p.Why = whyNoFloor(here, below, isFilled)
		if !isStart { // in the air the rest does not matter
			return p
		}
	}
	// Whoever stands on something low, such as mud, need not have seen what is under that. Nobody sees it.
	if here.IsHarmful || hasFloor && below.IsHarmful && !(isLow && below == blocks.Unseen) || s.isHarmful(c.X, c.Y+1, c.Z) {
		p.Why = Harmful
		if here.ID < 0 || s.view.State(c.X, c.Y+1, c.Z).ID < 0 {
			p.Why = Unseen
		}
		return p // so it is not unknown either
	}
	p.CanBe = s.isColumnFree(&p, p.FloorY, p.FloorY)
	p.CanStand = p.CanBe && hasFloor
	if !p.CanBe {
		p.Why = NoRoom
	}
	return p
}

// whyNoFloor says which of the two blocks is the reason. A wall is no hole.
func whyNoFloor(here, below *blocks.State, isFilled bool) Refusal {
	switch {
	case isFilled:
		return NoRoom
	case here.ID < 0:
		return Unseen
	case here.IsHarmful:
		return Harmful
	case below.ID < 0:
		return UnseenFloor
	}
	return NoFloor
}

func heightOf(state *blocks.State, isOnIt bool) float64 {
	switch {
	case state.ID < 0:
		return math.NaN()
	case isOnIt:
		return floors[state.ID].whenOnIt
	}
	return floors[state.ID].height
}

// Next are the places to which the bot can go in one step, always in the same order.
func (s *Space) Next(from *Place) []*Place { return s.appendNext(nil, from) }

func (s *Space) appendNext(out []*Place, from *Place) []*Place {
	c := from.Cell
	for _, side := range sides {
		for y := highestStep; y >= -s.depth; y-- {
			if to := s.reachable(c.Offset(side[0], y, side[1])); to != nil && s.CanGo(from, to) {
				out = append(out, to)
			}
		}
	}
	for _, y := range [2]int{1, -1} {
		if to := s.reachable(c.Offset(0, y, 0)); to != nil && s.CanGo(from, to) {
			out = append(out, to)
		}
	}
	return out
}

// Before are the places from which the bot can go to this one in one step.
func (s *Space) Before(to *Place) []*Place { return s.appendBefore(nil, to) }

func (s *Space) appendBefore(out []*Place, to *Place) []*Place {
	add := func(c geom.Cell) {
		from := s.reachable(c)
		if s.start != nil && s.start.Cell == c {
			from = s.start
		}
		if from != nil && s.CanGo(from, to) {
			out = append(out, from)
		}
	}
	for _, side := range sides {
		for y := -highestStep; y <= s.depth; y++ {
			add(to.Cell.Offset(side[0], y, side[1]))
		}
	}
	add(to.Cell.Offset(0, 1, 0))
	add(to.Cell.Offset(0, -1, 0))
	return out
}

// CanGo is whether the bot can get to a neighbouring column, or up and down in the same one.
func (s *Space) CanGo(from, to *Place) bool { return s.WhyNot(from, to) == Allowed }

// WhyNot is the first rule by which the bot cannot do the step, Allowed when it can.
func (s *Space) WhyNot(from, to *Place) Refusal {
	if !to.IsReachable() {
		return to.Why
	}
	dx, dz := to.Cell.X-from.Cell.X, to.Cell.Z-from.Cell.Z
	if dx > 1 || dx < -1 || dz > 1 || dz < -1 {
		return TooFar
	}
	if dx == 0 && dz == 0 {
		return s.whyNotVertically(from, to)
	}
	start, end, isDiagonal := from.FloorY, to.FloorY, dx != 0 && dz != 0
	rise := end - start
	if from.CanHold && !from.CanStand {
		// In water or on a ladder the bot is anywhere within the cell and can get up to the next one.
		if rise > 1 || rise > 0 && isDiagonal {
			return TooHigh
		}
	} else if geom.Gt(rise, from.maxRise) {
		return TooHigh
	}
	if -rise > float64(s.depth) {
		return TooDeep
	}
	if isDiagonal && !s.isCornerHarmless(from, to) {
		return HarmfulCorner
	}
	if isDiagonal && from.Hangs() && to.Hangs() { // at the corner it is in neither of them, and falls
		return NothingToHold
	}
	// Above what holds it the bot falls before it is over there. When that goes on higher up, it goes up first, and then across.
	if rise > 0 && from.CanHold && !from.CanStand && to.Hangs() {
		return NothingToHold
	}
	if to.Block.IsClosedDoor && geom.Gt(-rise, 1) { // no hand reaches the door from above
		return DoorFromAbove
	}
	level := max(start, end)
	highest := level + geom.PlayerHeight // what the head can touch on the way
	if geom.Gt(rise, StepHeight) {
		highest = max(highest, start+JumpHeight+geom.PlayerHeight)
	}
	x, z := float64(min(from.Cell.X, to.Cell.X)), float64(min(from.Cell.Z, to.Cell.Z))
	wayX, wayZ := float64(dx*dx), float64(dz*dz)
	switch {
	case !s.isHarmless(from, highest) || !s.isHarmless(to, highest):
		return HarmfulAbove
	case level != start && !s.isColumnFree(from, start, level):
		return NoRoomToRise
	case level != end && !s.isColumnFree(to, end, level):
		return NoRoomToFall
	case !s.isFree(geom.Box{MinX: x + near, MinY: level, MinZ: z + near,
		MaxX: x + wayX + far, MaxY: level + geom.PlayerHeight, MaxZ: z + wayZ + far}):
		return NoRoomBetween
	}
	return Allowed
}

func (s *Space) whyNotVertically(from, to *Place) Refusal {
	switch down := from.Cell.Y - to.Cell.Y; {
	case down == -1:
		if from.CanHold {
			if from.CanBe {
				return Allowed
			}
			return NoRoom
		}
		switch { // a jump to the end of a ladder
		case !from.CanStand || !to.CanHold:
			return NothingToHold
		case !geom.Lte(to.FloorY-from.FloorY, from.maxRise):
			return TooHigh
		case !s.isHarmless(to, to.FloorY+geom.PlayerHeight):
			return HarmfulAbove
		}
		return Allowed
	case down > 0 && down <= s.depth: // more than one only when the block below has just gone
		switch {
		case !s.isHarmless(to, from.FloorY+geom.PlayerHeight):
			return HarmfulAbove
		case !s.isColumnFree(to, to.FloorY, from.FloorY):
			return NoRoomToFall
		}
		return Allowed
	}
	return TooFar
}

// isHarmless is whether nothing harmful is in the column from the feet up to the height.
func (s *Space) isHarmless(p *Place, top float64) bool {
	for y := p.Cell.Y; y <= geom.Floor(top-geom.Tolerance); y++ {
		if s.isHarmful(p.Cell.X, y, p.Cell.Z) {
			return false
		}
	}
	return true
}

// isColumnFree is whether there is room to jump up from the bottom to the level, or to fall down from it.
func (s *Space) isColumnFree(p *Place, bottom, level float64) bool {
	x, z := float64(p.Cell.X), float64(p.Cell.Z)
	return s.isFree(geom.Box{MinX: x + near, MinY: bottom, MinZ: z + near,
		MaxX: x + far, MaxY: level + geom.PlayerHeight, MaxZ: z + far})
}

// isCornerHarmless looks at the two blocks beside a diagonal, which the bot brushes. Who digs expects stone where it has not
// seen anything, but walks by the same rule as everybody, so its way must not lead past such a corner.
func (s *Space) isCornerHarmless(from, to *Place) bool {
	start, end := from.FloorY, to.FloorY
	head := max(start, end) + geom.PlayerHeight
	if geom.Gt(end, start) { // maybe within one cell, such as from the ground to farmland
		head = max(head, start+JumpHeight+geom.PlayerHeight)
	}
	top := max(from.Cell.Y, to.Cell.Y) + 1
	if to.Cell.Y > from.Cell.Y {
		top++
	}
	top = max(top, geom.Floor(head-geom.Tolerance))
	for y := min(from.Cell.Y, to.Cell.Y) - 1; y <= top; y++ {
		if (s.kind(from.Cell.X, y, to.Cell.Z)|s.kind(to.Cell.X, y, from.Cell.Z))&(harmful|hidden) != 0 {
			return false
		}
	}
	return true
}

// IsField is whether the bot spoils it when it comes down on it from a jump.
func IsField(state *blocks.State) bool { return state.Name == "farmland" }

// SpoilsFarmland is whether the bot falls on a field. To walk on it does no harm, and neither does a jump up to it.
func SpoilsFarmland(from, to *Place) bool {
	return IsField(to.Block) && geom.Gt(from.FloorY-to.FloorY, safeFall)
}

// IsDangerBehind is whether the bot would touch something harmful if it went a little too far.
func (s *Space) IsDangerBehind(from, to *Place) bool {
	dx, dz := to.Cell.X-from.Cell.X, to.Cell.Z-from.Cell.Z
	for _, side := range [3][2]int{{dx, 0}, {0, dz}, {dx, dz}} {
		if side == [2]int{} {
			continue
		}
		for y := to.Cell.Y; y < max(from.Cell.Y, to.Cell.Y)+3; y++ {
			if s.isHarmful(to.Cell.X+side[0], y, to.Cell.Z+side[1]) {
				return true
			}
		}
	}
	return false
}

package path

import (
	"context"
	"maps"
	"math"
	"slices"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
)

// Steps for which the bot digs or places a block first. They are steps of the same search: what is in the way is taken
// out of the world, a floor that is missing is put into it, and then the usual rules say whether the bot can go there.
//
// A block goes under the feet, from the ground or from water, or it is the floor of a cell beside: a bridge, or a step
// up. For those the bot has to stand at the edge, so it does that only on dry ground.
//
// The world after a way is another one for each way, so there is no end of them. The search keeps one record for each
// cell, with what its own way has changed. A dearer way to the same cell with other changes is dropped. So what the
// search finds is right in each step, but it can miss a way or find one that is not the cheapest. That it has found
// nothing proves nothing.

const (
	// TicksPerBlock is how long the bot walks for one. With it the ticks of the hands become blocks of a way.
	TicksPerBlock = 4.63
	CostHurt      = 50 // rather this many blocks more than one point of health less

	// So many cells it looks at with the cheapest first, before it guesses where the way out is. A small question gets the
	// cheapest answer like that, and does not need to know what is around.
	cellsWithoutGuess = 50

	usualDug     = 8000 // cells to look at with hands. Each takes ten times as long as without, and most ways need a hundred
	aroundPocket = 24   // blocks, in which it looks for the ground outside
	upAtOnce     = 8    // blocks higher, when it knows no ground outside
	outsideBits  = 3    // places outside in the same 8 x 8 x 8 blocks are close together
	overestimate = 1.05 // of the way through rock. So it finishes one way and does not try all that are as good

	ticksASwim  = 10 // for a block
	TicksToSink = 40 // one block
	ticksAStep  = 5
	airBack     = 4  // ticks of breath in a tick with the eyes out of the water
	airReserve  = 40 // that has to be left; with less the bot stops what it does and comes up

	eyeHeight  = 1.62
	reach      = 4.5 // blocks, of the hand
	mostBefore = 8   // things before a block that go before it

	// How far from a cell a block can matter to the steps from there or to there.
	nearAside, nearAbove, nearBelow = 2, 5, 2
)

// Hands say what the bot may change on its way. They must not depend on what changes in the tick, because the search
// calls them from its own goroutine.
type Hands struct {
	// Dig is how many ticks the block takes, with looking at it and waiting for the server, and math.Inf(1) when the bot
	// must not dig it. What is changed before it is so in the view. It is also asked for blocks.Unseen.
	Dig  func(view *grid.View, cell geom.Cell, how Stance) float64
	Rock float64 // ticks for the usual block of the ground, to guess how far it is through it
	Hurt int     // points of health that all falls of a way together may cost

	Put    *blocks.State // that the bot places: a whole block that does not fall. Nil when it has none
	MayPut func(view *grid.View, cell geom.Cell) bool
	PutFor float64 // ticks for one, with those to get it again
	Blocks int     // that it has
	Walks  float64 // over the way that are to come, among which the work is shared out. 0 is for this one only

	Breath *Breath // nil when it does not need any
}

// Stance is how the bot is while it digs. Each of them makes it slower.
type Stance struct {
	UnderWater bool // with its eyes
	Afloat     bool
}

// Breath in ticks.
type Breath struct{ Now, Full int }

// Work belongs to the step from Way[At-1] to Way[At]. A step that has none is one that the bot can just walk.
type Work struct {
	At   int
	Dig  []geom.Cell // before the step, in this order
	Put  []geom.Cell // after that, at most one: under the feet, or the floor of the cell to which it goes
	Hurt int         // points of health that the bot loses when it goes there
}

// IsRise is whether the block goes under the feet of the bot, which comes to stand on it.
func IsRise(from, to geom.Cell) bool { return from.X == to.X && from.Z == to.Z && to.Y > from.Y }

// ---- the world as it is after some work

// site is a view in which the bot has dug and placed. What it has not seen counts as stone.
type site struct {
	hands   *Hands
	start   geom.Cell // where the bot is, whatever it stands on
	changed map[geom.Cell]*blocks.State
	try     []change   // for the step that it looks at, in this order. State is what was there before by this way, or nil
	view    *grid.View // with that
	space   *Space     // of the view
}

var stone, water = first("stone"), first("water")

func first(name string) *blocks.State {
	for id := 0; ; id++ {
		if state := blocks.Of(id); state.Name == name {
			return state
		}
	}
}

func newSite(view *grid.View, hands *Hands, start geom.Cell) *site {
	s := &site{hands: hands, start: start, changed: map[geom.Cell]*blocks.State{}}
	s.view = view.Over(s.changed)
	s.space = &Space{view: s.view, unseen: stone, depth: MaxFall + hands.Hurt}
	return s
}

func (s *site) look(c geom.Cell) Place { return s.space.look(c, c == s.start) }

func isInTheWay(state *blocks.State) bool { return len(state.Passage) > 0 || state.IsHarmful }

// change the cell for the step that it looks at.
func (s *site) change(c geom.Cell, state *blocks.State) {
	s.try = append(s.try, change{cell: c, state: s.changed[c]})
	s.changed[c] = state
}

// forget what was changed for a step.
func (s *site) forget() {
	for _, was := range slices.Backward(s.try) {
		if was.state == nil {
			delete(s.changed, was.cell)
		} else {
			s.changed[was.cell] = was.state
		}
	}
	s.try = s.try[:0]
}

// priceOf the block for the hand. What the way itself has placed stays.
func (s *site) priceOf(c geom.Cell, how Stance) float64 {
	if s.hands.Put != nil && s.changed[c] == s.hands.Put {
		return math.Inf(1)
	}
	return s.hands.Dig(s.view, c, how)
}

// clear takes the block away for somebody who works at the cell from, and first what the hand would hit before it. Not
// ok when it stays and nobody fits in beside it. Where it is something low, such as a slab, the step decides.
func (s *site) clear(from, c geom.Cell, how Stance) (ticks float64, ok bool) {
	for range mostBefore {
		state := s.view.At(c)
		if !isInTheWay(state) {
			return ticks, true
		}
		isLow := !state.IsFull && !state.IsHarmful
		price := s.priceOf(c, how)
		if math.IsInf(price, 1) {
			return ticks, isLow
		}
		place := s.look(from)
		hit, _, ok := s.view.Aim(place.Middle().Offset(0, eyeHeight, 0), c, reach,
			func(block grid.Block) bool { return !math.IsInf(s.priceOf(block.Cell, how), 1) })
		if !ok {
			return ticks, isLow
		}
		if hit.Cell != c {
			price = s.priceOf(hit.Cell, how)
		}
		ticks += price
		s.change(hit.Cell, s.remains(hit.Cell))
	}
	return ticks, false
}

// remains is what is in the cell when its block has gone: water, when some was in it or comes in from beside or above.
func (s *site) remains(c geom.Cell) *blocks.State {
	if s.view.At(c).IsWater || s.view.At(c.Offset(0, 1, 0)).IsWater {
		return water
	}
	for _, side := range sides[:4] {
		if s.view.At(c.Offset(side[0], 0, side[1])).IsWater {
			return water
		}
	}
	return blocks.Air
}

// groundOf the place is the block that carries the bot there. It is in the cell of the feet when it is lower than a
// block, such as mud.
func groundOf(p *Place) geom.Cell {
	return geom.Cell{X: p.Cell.X, Y: int(math.Ceil(p.FloorY-geom.Tolerance)) - 1, Z: p.Cell.Z}
}

// put a block there. Not ok when the bot must not, or when there is no side of another one to click on.
func (s *site) put(c geom.Cell) (ok bool) {
	state := s.view.At(c)
	if s.hands.Put == nil || !state.IsKnown() || len(state.Collision) > 0 || !s.hasSide(c) || !s.hands.MayPut(s.view, c) {
		return false
	}
	s.change(c, s.hands.Put)
	return true
}

// hasSide is whether a whole block is beside the cell or below it. The one above does not count, the bot goes there.
func (s *site) hasSide(c geom.Cell) bool {
	if s.view.At(c.Offset(0, -1, 0)).IsFull {
		return true
	}
	return slices.ContainsFunc(sides[:4], func(side [2]int) bool { return s.view.At(c.Offset(side[0], 0, side[1])).IsFull })
}

// feet is the cell for a block under the feet: the one in which they are, or the next one when something low is in it.
func feet(p *Place) geom.Cell {
	if geom.Gt(p.FloorY, float64(p.Cell.Y)) {
		return p.Cell.Offset(0, 1, 0)
	}
	return p.Cell
}

// canRise is whether the bot gets above the cell in which its feet are, by a jump or because it swims.
func (s *site) canRise(from *Place, to geom.Cell) bool {
	rise := float64(to.Y) - from.FloorY
	return from.CanBe && !geom.Gt(rise, from.maxRise) && (from.CanStand || !geom.Gt(rise, 1)) &&
		s.space.isHarmless(from, float64(to.Y)+geom.PlayerHeight) && s.space.isColumnFree(from, from.FloorY, float64(to.Y))
}

// Stance of the bot at the place, and whether it can work there at all: not where it only holds on, or where its feet are
// in the dry and water at its head lifts it.
func (p *Place) Stance(view *grid.View) (how Stance, ok bool) {
	eyes := p.Cell
	eyes.Y = geom.Floor(p.FloorY + eyeHeight)
	return Stance{UnderWater: view.At(eyes).IsWater, Afloat: !p.CanStand},
		p.Block.IsWater || p.CanStand && !view.At(p.Cell.Offset(0, 1, 0)).IsWater
}

// breathe for so many ticks there. Not ok when the bot would have to come up before.
func (s *site) breathe(p *Place, air int, ticks float64) (left int, ok bool) {
	breath := s.hands.Breath
	if breath == nil {
		return air, true
	}
	if how, _ := p.Stance(s.view); !how.UnderWater {
		return min(breath.Full, air+airBack*int(ticks)), true
	}
	left = air - int(math.Ceil(ticks))
	return left, left >= airReserve
}

// goes is how much breath is left after a step.
func (s *site) goes(from, to *Place, air int) (left int, ok bool) {
	way, each := to.Cell.Sub(from.Cell), ticksAStep
	if to.Block.IsWater {
		each = ticksASwim
	}
	ticks := float64(each) * geom.Vec{X: float64(way.X), Y: float64(way.Y), Z: float64(way.Z)}.Size()
	if to.Block.IsWater {
		ticks = max(ticks, float64(-TicksToSink*way.Y))
	}
	return s.breathe(to, air, ticks)
}

// fall is what the bot loses on a step: one point for each block after the third. [LivingEntity.calculateFallDamage] A
// part of a block counts as one and water as ground, so that each step without a point is one that the bot can just walk.
// Not ok when it has not seen the ground on which it would come down, and could not look at it before. That is so when the
// block goes from under it, and when it jumps down farther than its steps go.
func (s *site) fall(from, to *Place) (hurt int, ok bool) {
	hurt = max(0, int(math.Ceil(from.FloorY-to.FloorY-MaxFall-geom.Tolerance)))
	isBlind := hurt > 0 || from.Cell.X == to.Cell.X && from.Cell.Z == to.Cell.Z && from.Cell.Y > to.Cell.Y
	return hurt, !isBlind || s.view.At(groundOf(to)) != blocks.Unseen
}

// canGo is whether the bot can take the step now, and when it has to, also back.
func (s *site) canGo(from, to *Place, how Return) (hurt int, ok bool) {
	if !s.space.CanGo(from, to) || how != Anyhow && !s.space.CanGo(to, from) {
		return 0, false
	}
	return s.fall(from, to)
}

// spent is what a way has used up.
type spent struct {
	hurt, blocks, air int
}

func (h *Hands) isEnough(used spent) bool { return used.hurt <= h.Hurt && used.blocks <= h.Blocks }

func (h *Hands) nothingSpent() (out spent) {
	if h.Breath != nil {
		out.air = h.Breath.Now
	}
	return out
}

// leadsBack is whether the bot can still take a step back after it has done what it tries.
func (s *site) leadsBack(from, to geom.Cell) bool {
	if !slices.ContainsFunc(s.try, func(c change) bool { return isNear(to, c.cell, MaxFall) }) {
		return true
	}
	here, there := s.look(from), s.look(to)
	return s.space.CanGo(&there, &here)
}

// isNear is whether the block can matter to a step from the cell or to it.
func isNear(c, block geom.Cell, depth int) bool {
	way := block.Sub(c)
	return max(way.X, -way.X, way.Z, -way.Z) <= nearAside && way.Y <= nearAbove && way.Y >= -depth-nearBelow
}

// Check goes over the rest of a way in the world as it is now, by the same rules as the search. The bot is at
// way[from-1]. It returns the first step that is not possible any more, or len(way).
func Check(view *grid.View, hands *Hands, way []geom.Cell, work []Work, from int, how Return) int {
	from = max(from, 1)
	if from >= len(way) {
		return len(way)
	}
	s, used := newSite(view, hands, way[from-1]), hands.nothingSpent()
	for i := from; i < len(way); i++ {
		var w Work
		s.try = s.try[:0]
		if n := slices.IndexFunc(work, func(w Work) bool { return w.At == i }); n >= 0 {
			w = work[n]
		}
		if !s.isPossible(way[i-1], way[i], w, how, &used) || !hands.isEnough(used) {
			return i
		}
		for k := 1; k < i && how != Anyhow; k++ {
			if !s.leadsBack(way[k-1], way[k]) {
				return i
			}
		}
	}
	return len(way)
}

// isPossible does the work of one step in this world, and is whether the bot can go then.
func (s *site) isPossible(a, b geom.Cell, w Work, how Return, used *spent) (ok bool) {
	here := s.look(a)
	stance, _ := here.Stance(s.view)
	for _, c := range w.Dig {
		ticks, _ := s.clear(a, c, stance)
		if isInTheWay(s.view.At(c)) {
			return false
		}
		if used.air, ok = s.breathe(&here, used.air, ticks); !ok {
			return false
		}
	}
	here = s.look(a)
	isRise := len(w.Put) > 0 && IsRise(a, b)
	if isRise && !s.canRise(&here, b) {
		return false
	}
	for _, c := range w.Put {
		if !isRise && s.view.At(c).IsFull { // somebody was there first
			continue
		}
		if used.air, ok = s.breathe(&here, used.air, s.hands.PutFor); !ok || !s.put(c) {
			return false
		}
		used.blocks++
	}
	there := s.look(b)
	if isRise {
		if how != Anyhow || !there.CanStand {
			return false
		}
	} else {
		here = s.look(a)
		lost, isOpen := s.canGo(&here, &there, how)
		if used.hurt += lost; !isOpen {
			return false
		}
	}
	used.air, ok = s.goes(&here, &there, used.air)
	return ok
}

// ---- in the search

// change is a block that one way has dug or placed, and the one before it on that way, 0 for the first.
type change struct {
	cell   geom.Cell
	state  *blocks.State
	before int32
}

// arrival is how the bot is at a place when it has come there by the best way so far.
type arrival struct {
	place Place
	made  int32 // the last change of its way
	spent
}

// changing is what a search knows besides when the bot has hands.
type changing struct {
	*site
	changes  []change // of all ways; they only get more, so the ways can share them
	arrivals []arrival
	inRock   map[geom.Cell]int32 // the numbers of places that are there only when the bot has changed something
}

func newChanging(view *grid.View, hands *Hands, start *Place) *changing {
	d := &changing{site: newSite(view, hands, start.Cell), changes: make([]change, 1), inRock: map[geom.Cell]int32{}}
	*d.at(start.id) = arrival{place: *start, spent: hands.nothingSpent()}
	return d
}

func (d *changing) at(id int32) *arrival {
	for int(id) >= len(d.arrivals) {
		d.arrivals = append(d.arrivals, make([]arrival, max(partSize, len(d.arrivals)))...)
	}
	return &d.arrivals[id]
}

// enter the world of one way. It returns whether something has changed near the cell.
func (d *changing) enter(c geom.Cell, made int32) (isChanged bool) {
	clear(d.changed)
	d.try = d.try[:0]
	for ; made > 0; made = d.changes[made].before {
		change := &d.changes[made]
		if _, isLater := d.changed[change.cell]; !isLater { // it can dig a block and place another one there
			d.changed[change.cell] = change.state
		}
		isChanged = isChanged || isNear(c, change.cell, d.space.depth)
	}
	return isChanged
}

// numberOf the place, also of one that is not there before the bot has dug.
func (s *search) numberOf(p *Place) int32 {
	if id := s.idOf(p.Cell); id > 0 {
		return id
	}
	id := s.space.keep(*p).id
	s.changing.inRock[p.Cell] = id
	s.at(id).isGoal, s.at(id).isAmong = slices.Contains(s.query.Goals, p.Cell), slices.Contains(s.query.Among, p.Cell)
	return id
}

// takeStep when the bot may, and when it is the best way there so far. The price is that of the work, and used what the way
// has used up with it.
func (s *search) takeStep(id int32, space *Space, here *Place, to *Place, price float64, made int32, used spent) bool {
	to.id = s.numberOf(to)
	if s.at(to.id).isClosed {
		return false
	}
	hurt, ok := s.changing.fall(here, to)
	if used.hurt += hurt; !ok || !s.query.Hands.isEnough(used) {
		return false
	}
	if used.air, ok = s.changing.goes(here, to, used.air); !ok {
		return false
	}
	price += s.price(space, here, to) + float64(CostHurt*hurt)
	if !s.comeTo(to, id, price) {
		return false
	}
	*s.changing.at(to.id) = arrival{*to, made, used}
	return true
}

// goOnWithHands from the place, by all steps in the world that the way there has left.
func (s *search) goOnWithHands(id int32) {
	d := s.changing
	here := *d.at(id) // a copy, because new places can move the others
	c, space := here.place.Cell, s.space
	if d.enter(c, here.made) {
		space = d.space
	}
	s.steps = space.appendNext(s.steps[:0], &here.place)
	for _, to := range s.steps {
		s.takeStep(id, space, &here.place, to, 0, here.made, here.spent)
	}
	how, ok := here.place.Stance(d.view)
	if !ok {
		return
	}
	w := worker{search: s, id: id, here: &here, how: how}
	ground := groundOf(&here.place)
	for _, side := range sides[:4] {
		for low := 2; low >= 0; low-- { // up, level and down
			w.goAside(ground.Offset(side[0], low, side[1]), false)
			if low > 0 && here.place.CanStand && !here.place.CanHold {
				w.goAside(ground.Offset(side[0], low, side[1]), true)
			}
		}
	}
	if here.place.CanStand {
		w.digDown(ground)
	}
	w.rise()
}

// worker tries steps with work from one place.
type worker struct {
	*search
	id    int32
	here  *arrival
	how   Stance
	price float64
	used  spent
}

// begin a step in the world that the way has left.
func (w *worker) begin() {
	w.changing.forget()
	w.price, w.used = 0, w.here.spent
}

// takes so many ticks there. Not ok when the breath does not last.
func (w *worker) takes(ticks float64) (ok bool) {
	w.price += ticks / TicksPerBlock / max(1, w.changing.hands.Walks)
	w.used.air, ok = w.changing.breathe(&w.here.place, w.used.air, ticks)
	return ok
}

func (w *worker) dig(c geom.Cell) bool {
	ticks, ok := w.changing.clear(w.here.place.Cell, c, w.how)
	return ok && w.takes(ticks)
}

// digColumn from the top to the bottom, in the column of the cell.
func (w *worker) digColumn(c geom.Cell, top, bottom int) bool {
	for c.Y = top; c.Y >= bottom; c.Y-- {
		if !w.dig(c) {
			return false
		}
	}
	return true
}

func (w *worker) canPut(c geom.Cell) bool {
	d := w.changing
	return d.hands.Put != nil && w.here.blocks < d.hands.Blocks && len(d.view.At(c).Collision) == 0
}

func (w *worker) put(c geom.Cell) bool {
	w.used.blocks++
	return w.changing.put(c) && w.takes(w.changing.hands.PutFor)
}

// topOf the head, as a cell.
func topOf(floorY float64) int { return geom.Floor(floorY + geom.PlayerHeight - geom.Tolerance) }

// goAside is the step to the column beside, in which all has to be free from the lowest cell on. How high the bot comes
// out follows from what is under that: it can be lower than a block. When nothing is there, the bot falls, or it places
// the floor.
func (w *worker) goAside(lowest geom.Cell, puts bool) {
	d, p, floor := w.changing, &w.here.place, lowest.Offset(0, -1, 0)
	if puts && !w.canPut(floor) {
		return // the most usual cases first
	}
	to, level := lowest, p.FloorY
	height, falls := heightOf(d.space.state(floor.X, floor.Y, floor.Z), false), false
	if puts {
		height = 1
	}
	if falls = math.IsNaN(height); falls {
		if lowest.Y > groundOf(p).Y+1 { // to come down again it does not have to go up
			return
		}
	} else {
		floorY := float64(floor.Y) + height
		if height < 1 {
			to = floor
		}
		if geom.Gt(floorY-p.FloorY, p.maxRise) {
			return
		}
		level = max(level, floorY)
	}
	if known := w.idOf(to); known > 0 && w.at(known).isClosed {
		return
	}
	w.begin()
	if w.digColumn(p.Cell, topOf(level), topOf(p.FloorY)+1) && w.digColumn(lowest, topOf(level), lowest.Y) && (!puts || w.put(floor)) {
		w.comesOut(to, falls)
	}
}

// digDown is the step to where the bot comes down when what is under its feet has gone.
func (w *worker) digDown(ground geom.Cell) {
	w.begin()
	for to := w.here.place.Cell; ground.Y >= to.Y-1 && w.dig(ground); ground.Y-- { // under something low there is another floor
		if now := w.changing.look(to); !now.CanStand {
			w.comesOut(to.Offset(0, -1, 0), true)
			return
		}
	}
}

// rise on a block under the feet, from the ground or from water.
func (w *worker) rise() {
	under := feet(&w.here.place)
	to := under.Offset(0, 1, 0)
	if known := w.idOf(to); known > 0 && w.at(known).isClosed || !w.canPut(under) {
		return
	}
	w.begin()
	if !w.dig(under.Offset(0, 2, 0)) {
		return
	}
	if now := w.changing.look(w.here.place.Cell); w.changing.canRise(&now, to) && w.put(under) {
		w.comesOut(to, false)
	}
}

// comesOut at the cell after the work, or to the floor under it when the bot falls.
func (w *worker) comesOut(to geom.Cell, falls bool) {
	d := w.changing
	if len(d.try) == 0 { // the usual steps have it
		return
	}
	now, there := d.look(w.here.place.Cell), d.look(to)
	for fallen := 0; falls && !there.IsReachable() && fallen < d.space.depth; fallen++ {
		to.Y--
		there = d.look(to)
	}
	switch isSame := to.X == now.Cell.X && to.Z == now.Cell.Z; {
	case isSame && to.Y > now.Cell.Y:
		if !there.CanStand {
			return
		}
	case !isSame && w.here.place.CanStand && !now.CanStand || !d.space.CanGo(&now, &there): // it has lost its own ground
		return
	}
	if w.query.Return != Anyhow && !w.leadsBack(w.id) {
		return
	}
	before, made := len(d.changes), w.here.made
	for _, c := range d.try {
		d.changes = append(d.changes, change{c.cell, d.changed[c.cell], made})
		made = int32(len(d.changes) - 1)
	}
	if !w.takeStep(w.id, d.space, &now, &there, w.price, made, w.used) {
		d.changes = d.changes[:before]
	}
}

// leadsBack is whether the bot can still go back all the way from the place after it has changed what it tries.
func (s *search) leadsBack(id int32) bool {
	for s.records[id].from > 0 {
		from := s.records[id].from
		if !s.changing.leadsBack(s.changing.at(from).place.Cell, s.changing.at(id).place.Cell) {
			return false
		}
		id = from
	}
	return true
}

// workOn the way to the place.
func (s *search) workOn(id int32) (work []Work) {
	d := s.changing
	steps := 0
	for ; s.records[id].from > 0; id = s.records[id].from {
		here, before := d.at(id), d.at(s.records[id].from)
		w := Work{At: steps, Hurt: here.hurt - before.hurt}
		for made := here.made; made != before.made; made = d.changes[made].before {
			if change := d.changes[made]; change.state == d.hands.Put && d.hands.Put != nil {
				w.Put = append(w.Put, change.cell)
			} else {
				w.Dig = append(w.Dig, change.cell)
			}
		}
		if slices.Reverse(w.Dig); len(w.Dig) > 0 || len(w.Put) > 0 || w.Hurt > 0 {
			work = append(work, w)
		}
		steps++
	}
	for i := range work { // they were counted from the end
		work[i].At = steps - work[i].At
	}
	slices.Reverse(work)
	return work
}

// ---- out of a small place

// outside is where the bot wants to get when it is caught: to any place from which it can walk to so many cells. All of
// it is judged in the world as it is before the bot digs. When it knows no such place, such as after a new start in a
// cave, it wants to get higher up: there is the open land, and on the way it sees more.
type outside struct {
	ctx       context.Context
	size      int
	top       int  // of the world
	isUp      bool // it wants to get up to the height of start and upAtOnce, because it knows no place
	start     geom.Cell
	view      *grid.View
	pocket    *Reach
	inPocket  map[geom.Cell]bool
	space     *Space             // of the view, without hands
	small     map[geom.Cell]bool // places from which it does not get far
	hasLooked bool               // for the places around; before that it does not know any
	near      map[geom.Cell]bool // the parts in which it has looked
	higher    []geom.Cell        // the lowest ones above them
	areas     map[geom.Cell]*area
	price     func(from, to *Place) float64
	order     []*area // the same, always in the same order
	level, up float64 // what a block of the way costs through rock or over a gap, aside and up or down
}

// area has the other places in 8 x 8 x 8 blocks.
type area struct {
	places    []geom.Cell
	low, high geom.Cell
	isLarge   bool // from a place in it the bot gets far. Before somebody has asked for it, nobody knows
}

func newOutside(ctx context.Context, view *grid.View, q *Query, pocket *Reach) *outside {
	o := &outside{ctx: ctx, start: q.Start, size: q.Out, view: view, pocket: pocket, space: NewSpace(view),
		small: map[geom.Cell]bool{}, near: map[geom.Cell]bool{}, areas: map[geom.Cell]*area{}, price: q.WalkPrice}
	if chunk := view.Chunk(grid.ColumnOf(q.Start.X, q.Start.Z)); chunk != nil {
		o.top = chunk.MinY + 16*len(chunk.Sections)
	}
	rock := q.Hands.Rock / TicksPerBlock // a level step digs two blocks and one of a stair three
	o.level, o.up = 1+2*rock, rock+0.5
	if q.Hands.Put != nil && q.Hands.Blocks > 0 {
		put := q.Hands.PutFor / TicksPerBlock
		o.level, o.up = min(o.level, 1+put), min(o.up, put+0.5)
	}
	o.leaveOut(pocket)
	o.inPocket = maps.Clone(o.small) // the first that it knows
	return o
}

// isGone is whether there is nothing to get to, as far as it knows.
func (o *outside) isGone() bool { return o.hasLooked && !o.knowsAny() && !o.isUp }

// knowsAny place that could be outside. When not, up is the way.
func (o *outside) knowsAny() bool {
	if !o.hasLooked || len(o.order) > 0 || o.lookHigher() {
		return len(o.order) > 0
	}
	o.isUp = o.start.Y+upAtOnce < o.top
	return false
}

func partOf(c geom.Cell) geom.Cell {
	return geom.Cell{X: c.X >> outsideBits, Y: c.Y >> outsideBits, Z: c.Z >> outsideBits}
}

// lookAround for all other places that are not far from the pocket. How to go on from there, see lookHigher.
func (o *outside) lookAround() {
	o.hasLooked = true
	const parts = aroundPocket >> outsideBits
	seen, inOrder := map[geom.Cell]bool{}, []geom.Cell{}
	for place := range o.pocket.All() {
		part := partOf(place.Cell)
		if seen[part] {
			continue
		}
		seen[part] = true
		for x := -parts; x <= parts; x++ {
			for y := -parts; y <= parts; y++ {
				for z := -parts; z <= parts; z++ {
					if other := part.Offset(x, y, z); !o.near[other] {
						o.near[other], inOrder = true, append(inOrder, other)
						o.lookIn(other)
					}
				}
			}
		}
	}
	for _, part := range inOrder {
		if above := part.Offset(0, 1, 0); !o.near[above] {
			o.higher = append(o.higher, above)
		}
	}
}

// lookHigher for places when it knows none around: far down in the rock the open land is above. It looks at one layer
// after another until there is something, and to the top of the world.
func (o *outside) lookHigher() bool {
	for len(o.order) == 0 && len(o.higher) > 0 {
		layer := o.higher
		o.higher = nil
		for _, part := range layer {
			if part.Y<<outsideBits < o.top && !o.near[part] {
				o.near[part] = true
				o.lookIn(part)
				o.higher = append(o.higher, part.Offset(0, 1, 0))
			}
		}
	}
	return len(o.order) > 0
}

// lookIn one part for places.
func (o *outside) lookIn(part geom.Cell) {
	const size = 1 << outsideBits
	a := &area{}
	for x := part.X * size; x < (part.X+1)*size; x++ {
		for z := part.Z * size; z < (part.Z+1)*size; z++ {
			below := o.view.State(x, part.Y*size-1, z)
			for y := part.Y * size; y < (part.Y+1)*size; y++ {
				floor, here := below, o.view.State(x, y, z)
				below = here
				if here.IsFull || here.IsHarmful || floor.IsAir && here.IsAir { // most of them
					continue
				}
				if c := (geom.Cell{X: x, Y: y, Z: z}); !o.small[c] && o.canStay(c) {
					a.places = append(a.places, c)
				}
			}
		}
	}
	if len(a.places) > 0 {
		a.measure()
		o.areas[part], o.order = a, append(o.order, a)
	}
}

func (a *area) measure() {
	a.low, a.high = a.places[0], a.places[0]
	for _, c := range a.places {
		a.low = geom.Cell{X: min(a.low.X, c.X), Y: min(a.low.Y, c.Y), Z: min(a.low.Z, c.Z)}
		a.high = geom.Cell{X: max(a.high.X, c.X), Y: max(a.high.Y, c.Y), Z: max(a.high.Z, c.Z)}
	}
}

// leaveOut all these places, because the bot does not get far from there.
func (o *outside) leaveOut(reach *Reach) {
	changed := map[geom.Cell]*area{}
	for place := range reach.All() {
		o.small[place.Cell] = true
		if a := o.areas[partOf(place.Cell)]; a != nil {
			changed[partOf(place.Cell)] = a
		}
	}
	for part, a := range changed { // in any order, each only changes itself
		a.places = slices.DeleteFunc(a.places, func(c geom.Cell) bool { return o.small[c] })
		if len(a.places) == 0 {
			delete(o.areas, part)
			continue
		}
		a.measure()
	}
	o.order = slices.DeleteFunc(o.order, func(a *area) bool { return len(a.places) == 0 })
}

// getsFar is whether the bot is out when it is there. When not, it does not want to get there any more.
func (o *outside) getsFar(c geom.Cell) bool {
	reach := Flood(o.ctx, o.view, Query{Start: c, MaxCells: o.size, Price: o.price, For: "whether it is a large place"})
	if reach.Len() < o.size {
		o.leaveOut(reach)
		return false
	}
	for place := range reach.All() { // for the estimate it is enough that they are close to each other
		if a := o.areas[partOf(place.Cell)]; a != nil {
			a.isLarge = true
		}
	}
	return true
}

// canStay is whether the bot can be there for long. With its head in water it has to come up again, where it has come from or
// somewhere else. Only there it is right to ask how far it gets.
func (o *outside) canStay(c geom.Cell) bool {
	return o.space.reachable(c) != nil && !o.view.At(c.Offset(0, 1, 0)).IsWater
}

// has is whether the bot is out at the cell. IsAnother says that it has just learned of another small place.
func (o *outside) has(c geom.Cell) (isOut, isAnother bool) {
	if o.small[c] {
		return false, false
	}
	if o.isUp && !o.view.At(c.Offset(0, 1, 0)).IsWater { // also where there is air above ground that it has not seen, such as under the open sky
		if state := o.view.At(c); c.Y >= o.start.Y+upAtOnce || state.IsKnown() && !isInTheWay(state) {
			return true, false
		}
	}
	if !o.canStay(c) {
		return false, false
	}
	isOut = o.getsFar(c)
	return isOut, !isOut
}

// estimate is about what the way through rock or over a gap to the nearest place outside costs. It can be too much, when
// there is a way around. In the pocket it is nothing: there the bot can walk to where the work is least, and to count
// every block to there as work would make it build a ramp all the way. Other caves are no place to go to, so it looks
// whether the nearest place is a large one before it counts on it.
func (o *outside) estimate(c geom.Cell) float64 {
	if o.inPocket[c] {
		return 0
	}
	for o.knowsAny() {
		var best *area
		nearest := math.Inf(1)
		for _, a := range o.order {
			aside := max(a.low.X-c.X, c.X-a.high.X, 0) + max(a.low.Z-c.Z, c.Z-a.high.Z, 0)
			up := max(a.low.Y-c.Y, c.Y-a.high.Y, 0)
			if cost := o.through(aside, up); cost < nearest {
				best, nearest = a, cost
			}
		}
		if best.isLarge || o.getsFar(best.places[0]) {
			return overestimate * nearest
		}
	}
	if o.isUp {
		return overestimate * o.through(0, max(0, o.start.Y+upAtOnce-c.Y))
	}
	return 0
}

// through rock or over a gap, so far aside and up or down.
func (o *outside) through(aside, up int) float64 {
	return float64(float64(max(aside, up))*o.level) + float64(float64(up)*o.up)
}

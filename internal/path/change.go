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
	outsideBits  = 3    // places outside in the same 8 x 8 x 8 blocks are close together
	overestimate = 1.05 // of the way through rock. So it finishes one way and does not try all that are as good

	ticksASwim  = 10 // for a block
	TicksToSink = 40 // one block
	ticksAStep  = 5
	airBack     = 4  // ticks of breath in a tick with the eyes out of the water
	airReserve  = 40 // that has to be left; with less the bot stops what it does and comes up
	eyesUp      = 1.62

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
	view    *grid.View // with that
	space   *Space     // of the view
}

var stone = func() *blocks.State {
	for id := 0; ; id++ {
		if state := blocks.Of(id); state.Name == "stone" {
			return state
		}
	}
}()

func newSite(view *grid.View, hands *Hands, start geom.Cell) *site {
	s := &site{hands: hands, start: start, changed: map[geom.Cell]*blocks.State{}}
	s.view = view.Over(s.changed)
	s.space = &Space{view: s.view, unseen: stone, depth: MaxFall + hands.Hurt}
	return s
}

func (s *site) look(c geom.Cell) Place { return s.space.look(c, c == s.start) }

func isInTheWay(state *blocks.State) bool { return len(state.Passage) > 0 || state.IsHarmful }

// dig takes the block away. Not ok when it stays and nobody fits in beside it. Where it is something low, such as a
// slab, the step decides. What the way itself has placed stays.
func (s *site) dig(c geom.Cell, how Stance) (ticks float64, isDug, ok bool) {
	state := s.view.At(c)
	if !isInTheWay(state) {
		return 0, false, true
	}
	if _, isOwn := s.changed[c]; isOwn {
		return 0, false, false
	}
	ticks = s.hands.Dig(s.view, c, how)
	if math.IsInf(ticks, 1) {
		return 0, false, !state.IsFull && !state.IsHarmful
	}
	s.changed[c] = blocks.Air
	return ticks, true, true
}

// put a block there. Not ok when the bot must not, or when there is no side of another one to click on.
func (s *site) put(c geom.Cell) (ok bool) {
	state := s.view.At(c)
	if s.hands.Put == nil || !state.IsKnown() || len(state.Collision) > 0 || !s.hasSide(c) || !s.hands.MayPut(s.view, c) {
		return false
	}
	s.changed[c] = s.hands.Put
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

// Stance of the bot at the place, and whether it can work there at all: not on a ladder.
func (p *Place) Stance(view *grid.View) (how Stance, ok bool) {
	eyes := p.Cell
	eyes.Y = geom.Floor(p.FloorY + eyesUp)
	return Stance{UnderWater: view.At(eyes).IsWater, Afloat: !p.CanStand}, p.CanStand && !p.Block.IsClimbable || p.Block.IsWater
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
	return hurt, !isBlind || s.view.At(to.Cell.Offset(0, -1, 0)) != blocks.Unseen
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

// leadsBack is whether the bot can still take a step back after it has changed these.
func (s *site) leadsBack(from, to geom.Cell, changed []geom.Cell) bool {
	if !slices.ContainsFunc(changed, func(c geom.Cell) bool { return isNear(to, c, MaxFall) }) {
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
		if n := slices.IndexFunc(work, func(w Work) bool { return w.At == i }); n >= 0 {
			w = work[n]
		}
		if !s.isPossible(way[i-1], way[i], w, how, &used) || !hands.isEnough(used) {
			return i
		}
		for k := 1; k < i && how != Anyhow; k++ {
			if !s.leadsBack(way[k-1], way[k], append(slices.Clone(w.Dig), w.Put...)) {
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
		ticks, isDug, _ := s.dig(c, stance)
		if !isDug && isInTheWay(s.view.At(c)) {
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
	try      []geom.Cell         // changed for the step that it looks at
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

// takeStep when the bot may. The price is that of the work, and used what the way has used up with it.
func (s *search) takeStep(id int32, space *Space, here *Place, to *Place, price float64, made int32, used spent) {
	to.id = s.numberOf(to)
	if s.at(to.id).isClosed {
		return
	}
	hurt, ok := s.changing.fall(here, to)
	if used.hurt += hurt; !ok || !s.query.Hands.isEnough(used) {
		return
	}
	if used.air, ok = s.changing.goes(here, to, used.air); !ok {
		return
	}
	price += s.price(space, here, to) + float64(CostHurt*hurt)
	if s.comeTo(to, id, price) {
		*s.changing.at(to.id) = arrival{*to, made, used}
	}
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
	for _, side := range sides[:4] {
		over, beside, below := c.Offset(side[0], 1, side[1]), c.Offset(side[0], 0, side[1]), c.Offset(side[0], -1, side[1])
		s.workTo(id, &here, how, over, nil, c.Offset(0, 2, 0), over.Offset(0, 1, 0), over)
		s.workTo(id, &here, how, beside, nil, over, beside)
		s.workTo(id, &here, how, below, nil, over, beside, below)
		if here.place.CanStand && !here.place.CanHold {
			s.workTo(id, &here, how, over, &beside, c.Offset(0, 2, 0), over.Offset(0, 1, 0), over)
			s.workTo(id, &here, how, beside, &below, over, beside)
		}
	}
	if here.place.CanStand {
		under := c.Offset(0, -1, 0)
		s.workTo(id, &here, how, under, nil, under)
	}
	under := feet(&here.place)
	s.workTo(id, &here, how, under.Offset(0, 1, 0), &under, under.Offset(0, 2, 0))
}

// workTo is the step to the cell, for which all of the room has to be free, the first one first, and then the block to
// be placed, if there is one. When there is no floor, the bot falls from there.
func (s *search) workTo(id int32, here *arrival, how Stance, to geom.Cell, put *geom.Cell, room ...geom.Cell) {
	if known := s.idOf(to); known > 0 && s.at(known).isClosed {
		return
	}
	d := s.changing
	if put != nil && (d.hands.Put == nil || here.blocks == d.hands.Blocks || len(d.view.At(*put).Collision) > 0) {
		return // the most usual cases first
	}
	price, made, used, before, isDone := 0.0, here.made, here.spent, len(d.changes), false
	d.try = d.try[:0]
	defer func() {
		for _, c := range d.try {
			delete(d.changed, c)
		}
		if !isDone {
			d.changes = d.changes[:before]
		}
	}()
	now := *here
	works := func(c geom.Cell, state *blocks.State, ticks float64) (ok bool) {
		price += ticks / TicksPerBlock
		d.try, d.changes = append(d.try, c), append(d.changes, change{c, state, made})
		made = int32(len(d.changes) - 1)
		used.air, ok = d.breathe(&here.place, used.air, ticks)
		return ok
	}
	for _, c := range room {
		ticks, isDug, ok := d.dig(c, how)
		if !ok || isDug && !works(c, blocks.Air, ticks) {
			return
		}
	}
	if len(d.try) == 0 && put == nil { // the usual steps have it
		return
	}
	now.place = d.look(here.place.Cell)
	isRise := put != nil && IsRise(here.place.Cell, to)
	if isRise && !d.canRise(&now.place, to) {
		return
	}
	if put != nil {
		if !d.put(*put) || !works(*put, d.hands.Put, d.hands.PutFor) {
			return
		}
		used.blocks++
		now.place = d.look(here.place.Cell)
	}
	there := d.look(to)
	for fallen := 0; put == nil && !there.IsReachable() && to.Y <= here.place.Cell.Y && fallen < d.space.depth; fallen++ {
		to.Y--
		there = d.look(to)
	}
	if isRise && !there.CanStand || !isRise && !d.space.CanGo(&now.place, &there) || s.query.Return != Anyhow && !s.leadsBack(id) {
		return
	}
	isDone = true
	s.takeStep(id, d.space, &now.place, &there, price, made, used)
}

// leadsBack is whether the bot can still go back all the way from the place after it has changed what it tries.
func (s *search) leadsBack(id int32) bool {
	for s.records[id].from > 0 {
		from := s.records[id].from
		if !s.changing.leadsBack(s.changing.at(from).place.Cell, s.changing.at(id).place.Cell, s.changing.try) {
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
			if change := d.changes[made]; change.state == blocks.Air {
				w.Dig = append(w.Dig, change.cell)
			} else {
				w.Put = append(w.Put, change.cell)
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
// it is judged in the world as it is before the bot digs.
type outside struct {
	ctx       context.Context
	size      int
	view      *grid.View
	pocket    *Reach
	inPocket  map[geom.Cell]bool
	space     *Space             // of the view, without hands
	small     map[geom.Cell]bool // places from which it does not get far
	hasLooked bool               // for the places around; before that it does not know any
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
	o := &outside{ctx: ctx, size: q.Out, view: view, pocket: pocket, space: NewSpace(view), small: map[geom.Cell]bool{},
		areas: map[geom.Cell]*area{}, price: q.WalkPrice}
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
func (o *outside) isGone() bool { return o.hasLooked && len(o.order) == 0 }

func partOf(c geom.Cell) geom.Cell {
	return geom.Cell{X: c.X >> outsideBits, Y: c.Y >> outsideBits, Z: c.Z >> outsideBits}
}

// lookAround for all other places that are not far from the pocket.
func (o *outside) lookAround() {
	o.hasLooked = true
	const parts = aroundPocket >> outsideBits
	seen, near := map[geom.Cell]bool{}, map[geom.Cell]bool{}
	for place := range o.pocket.All() {
		part := partOf(place.Cell)
		if seen[part] {
			continue
		}
		seen[part] = true
		for x := -parts; x <= parts; x++ {
			for y := -parts; y <= parts; y++ {
				for z := -parts; z <= parts; z++ {
					if other := part.Offset(x, y, z); !near[other] {
						near[other] = true
						o.lookIn(other)
					}
				}
			}
		}
	}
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
	reach := Flood(o.ctx, o.view, Query{Start: c, MaxCells: o.size, Price: o.price, For: "whether the bot would be out"})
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
	if o.small[c] || !o.canStay(c) {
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
	for len(o.order) > 0 {
		var best *area
		nearest := math.Inf(1)
		for _, a := range o.order {
			aside := max(a.low.X-c.X, c.X-a.high.X, 0) + max(a.low.Z-c.Z, c.Z-a.high.Z, 0)
			up := max(a.low.Y-c.Y, c.Y-a.high.Y, 0)
			if cost := float64(float64(max(aside, up))*o.level) + float64(float64(up)*o.up); cost < nearest {
				best, nearest = a, cost
			}
		}
		if best.isLarge || o.getsFar(best.places[0]) {
			return overestimate * nearest
		}
	}
	return 0
}

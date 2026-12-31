package path

import (
	"context"
	"math"
	"slices"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
)

// Steps for which the bot digs first. They are steps of the same search: what is in the way is taken out of the world,
// and then the usual rules say whether the bot can go there.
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
	// must not dig it. What is dug before it is gone in the view. It is also asked for blocks.Unseen.
	Dig  func(view *grid.View, cell geom.Cell) float64
	Rock float64 // ticks for the usual block of the ground, to guess how far it is through it
	Hurt int     // points of health that all falls of a way together may cost
}

// Work belongs to the step from Way[At-1] to Way[At]. A step that has none is one that the bot can just walk.
type Work struct {
	At   int
	Dig  []geom.Cell // before the step, in this order
	Hurt int         // points of health that the bot loses when it goes there
}

// ---- the world as it is after some work

// site is a view in which the bot has dug. What it has not seen counts as stone.
type site struct {
	hands *Hands
	start geom.Cell // where the bot is, whatever it stands on
	dug   map[geom.Cell]*blocks.State
	taken []geom.Cell // in this order, by clear
	view  *grid.View  // with that
	space *Space      // of the view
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
	s := &site{hands: hands, start: start, dug: map[geom.Cell]*blocks.State{}}
	s.view = view.Over(s.dug)
	s.space = &Space{view: s.view, unseen: stone, depth: MaxFall + hands.Hurt}
	return s
}

func (s *site) look(c geom.Cell) Place { return s.space.look(c, c == s.start) }

func isInTheWay(state *blocks.State) bool { return len(state.Passage) > 0 || state.IsHarmful }

func (s *site) mayDig(block grid.Block) bool { return !math.IsInf(s.hands.Dig(s.view, block.Cell), 1) }

// clear takes the block away for somebody who stands at the cell from, and first what the hand would hit before it. Not
// ok when it stays and nobody fits in beside it. Where it is something low, such as a slab, the step decides.
func (s *site) clear(from, c geom.Cell) (ticks float64, ok bool) {
	for range mostBefore {
		state := s.view.At(c)
		if !isInTheWay(state) {
			return ticks, true
		}
		isLow := !state.IsFull && !state.IsHarmful
		price := s.hands.Dig(s.view, c)
		if math.IsInf(price, 1) {
			return ticks, isLow
		}
		place := s.look(from)
		hit, _, ok := s.view.Aim(place.Middle().Offset(0, eyeHeight, 0), c, reach, s.mayDig)
		if !ok {
			return ticks, isLow
		}
		if hit.Cell != c {
			price = s.hands.Dig(s.view, hit.Cell)
		}
		ticks += price
		s.dug[hit.Cell] = s.remains(hit.Cell)
		s.taken = append(s.taken, hit.Cell)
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

// leadsBack is whether the bot can still take a step back after it has dug these.
func (s *site) leadsBack(from, to geom.Cell, dug []geom.Cell) bool {
	if !slices.ContainsFunc(dug, func(c geom.Cell) bool { return isNear(to, c, MaxFall) }) {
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
	s, hurt := newSite(view, hands, way[from-1]), 0
	for i := from; i < len(way); i++ {
		var dug []geom.Cell
		if n := slices.IndexFunc(work, func(w Work) bool { return w.At == i }); n >= 0 {
			dug = work[n].Dig
		}
		s.taken = s.taken[:0]
		for _, c := range dug {
			if s.clear(way[i-1], c); isInTheWay(s.view.At(c)) {
				return i
			}
		}
		here, there := s.look(way[i-1]), s.look(way[i])
		lost, ok := s.canGo(&here, &there, how)
		if hurt += lost; !ok || hurt > hands.Hurt {
			return i
		}
		for k := 1; k < i && how != Anyhow; k++ {
			if !s.leadsBack(way[k-1], way[k], s.taken) {
				return i
			}
		}
	}
	return len(way)
}

// ---- in the search

// change is a block that one way has dug, and the one before it on that way, 0 for the first.
type change struct {
	cell   geom.Cell
	state  *blocks.State // what is there now
	before int32
}

// arrival is how the bot is at a place when it has come there by the best way so far.
type arrival struct {
	place Place
	made  int32 // the last change of its way
	hurt  int
}

// digging is what a search knows besides when the bot has hands.
type digging struct {
	*site
	changes  []change // of all ways; they only get more, so the ways can share them
	arrivals []arrival
	inRock   map[geom.Cell]int32 // the numbers of places that are there only when the bot has dug
}

func newDigging(view *grid.View, hands *Hands, start *Place) *digging {
	d := &digging{site: newSite(view, hands, start.Cell), changes: make([]change, 1), inRock: map[geom.Cell]int32{}}
	d.at(start.id).place = *start
	return d
}

func (d *digging) at(id int32) *arrival {
	for int(id) >= len(d.arrivals) {
		d.arrivals = append(d.arrivals, make([]arrival, max(partSize, len(d.arrivals)))...)
	}
	return &d.arrivals[id]
}

// enter the world of one way. It returns whether something has changed near the cell.
func (d *digging) enter(c geom.Cell, made int32) (isChanged bool) {
	clear(d.dug)
	for ; made > 0; made = d.changes[made].before {
		block := d.changes[made].cell
		d.dug[block] = d.changes[made].state
		isChanged = isChanged || isNear(c, block, d.space.depth)
	}
	return isChanged
}

// numberOf the place, also of one that is not there before the bot has dug.
func (s *search) numberOf(p *Place) int32 {
	if id := s.idOf(p.Cell); id > 0 {
		return id
	}
	id := s.space.keep(*p).id
	s.digging.inRock[p.Cell] = id
	s.at(id).isGoal, s.at(id).isAmong = slices.Contains(s.query.Goals, p.Cell), slices.Contains(s.query.Among, p.Cell)
	return id
}

// takeStep when the bot may, and when it is the best way there so far. The price is that of the digging.
func (s *search) takeStep(id int32, space *Space, here *arrival, to *Place, price float64, made int32) bool {
	to.id = s.numberOf(to)
	if s.at(to.id).isClosed {
		return false
	}
	hurt, ok := s.digging.fall(&here.place, to)
	if hurt += here.hurt; !ok || hurt > s.query.Hands.Hurt {
		return false
	}
	price += s.price(space, &here.place, to) + float64(CostHurt*(hurt-here.hurt))
	if !s.comeTo(to, id, price) {
		return false
	}
	*s.digging.at(to.id) = arrival{*to, made, hurt}
	return true
}

// goOnWithHands from the place, by all steps in the world that the way there has left.
func (s *search) goOnWithHands(id int32) {
	d := s.digging
	here := *d.at(id) // a copy, because new places can move the others
	c, space := here.place.Cell, s.space
	if d.enter(c, here.made) {
		space = d.space
	}
	s.steps = space.appendNext(s.steps[:0], &here.place)
	for _, to := range s.steps {
		s.takeStep(id, space, &here, to, 0, here.made)
	}
	// The bot digs only where it stands firmly, and not where water lifts it.
	if !here.place.CanStand || here.place.Block.IsWater || d.view.At(c.Offset(0, 1, 0)).IsWater {
		return
	}
	ground := groundOf(&here.place)
	for _, side := range sides[:4] {
		for low := 2; low >= 0; low-- { // up, level and down
			s.digAside(id, &here, ground.Offset(side[0], low, side[1]))
		}
	}
	s.digDown(id, &here, ground)
}

// digAside is the step to the column beside, in which all has to be free from the lowest cell on. How high the bot
// comes out follows from what is under that: it can be lower than a block. When nothing is there, the bot falls.
func (s *search) digAside(id int32, here *arrival, lowest geom.Cell) {
	d, p := s.digging, &here.place
	defer d.forget()
	to, level := lowest, p.FloorY
	height := heightOf(d.space.state(lowest.X, lowest.Y-1, lowest.Z), false)
	falls := math.IsNaN(height)
	if falls {
		if lowest.Y > groundOf(p).Y+1 { // to come down again it does not have to go up
			return
		}
	} else {
		floorY := float64(lowest.Y-1) + height
		if height < 1 {
			to.Y--
		}
		if geom.Gt(floorY-p.FloorY, p.maxRise) {
			return
		}
		level = max(level, floorY)
	}
	if known := s.idOf(to); known > 0 && s.at(known).isClosed {
		return
	}
	head := func(floorY float64) int { return geom.Floor(floorY + geom.PlayerHeight - geom.Tolerance) }
	price := 0.0
	clearDown := func(c geom.Cell, top, bottom int) bool {
		for c.Y = top; c.Y >= bottom; c.Y-- {
			ticks, ok := d.clear(p.Cell, c)
			if price += ticks / TicksPerBlock; !ok {
				return false
			}
		}
		return true
	}
	if clearDown(p.Cell, head(level), head(p.FloorY)+1) && clearDown(lowest, head(level), lowest.Y) {
		s.comeAfterWork(id, here, to, price, falls)
	}
}

// digDown is the step to where the bot comes down when what is under its feet has gone.
func (s *search) digDown(id int32, here *arrival, ground geom.Cell) {
	d, to, price := s.digging, here.place.Cell, 0.0
	defer d.forget()
	for ; ground.Y >= to.Y-1; ground.Y-- { // under something low there is another floor
		ticks, ok := d.clear(to, ground)
		if price += ticks / TicksPerBlock; !ok {
			return
		}
		if now := d.look(to); !now.CanStand {
			s.comeAfterWork(id, here, to.Offset(0, -1, 0), price, true)
			return
		}
	}
}

// forget what was dug for a step.
func (d *digging) forget() {
	for _, c := range d.taken {
		delete(d.dug, c)
	}
	d.taken = d.taken[:0]
}

// comeAfterWork to the cell, or to the floor under it when the bot falls.
func (s *search) comeAfterWork(id int32, here *arrival, to geom.Cell, price float64, falls bool) {
	d := s.digging
	if len(d.taken) == 0 { // the usual steps have it
		return
	}
	now, there := *here, d.look(to)
	now.place = d.look(here.place.Cell)
	for fallen := 0; falls && !there.IsReachable() && fallen < d.space.depth; fallen++ {
		to.Y--
		there = d.look(to)
	}
	isDown := to.X == here.place.Cell.X && to.Z == here.place.Cell.Z
	if !isDown && !now.place.CanStand || !d.space.CanGo(&now.place, &there) || s.query.Return != Anyhow && !s.leadsBack(id) {
		return
	}
	before, made := len(d.changes), here.made
	for _, c := range d.taken {
		d.changes = append(d.changes, change{c, d.dug[c], made})
		made = int32(len(d.changes) - 1)
	}
	if !s.takeStep(id, d.space, &now, &there, price, made) {
		d.changes = d.changes[:before]
	}
}

// leadsBack is whether the bot can still go back all the way from the place after it has dug what it tries.
func (s *search) leadsBack(id int32) bool {
	for s.records[id].from > 0 {
		from := s.records[id].from
		if !s.digging.leadsBack(s.digging.at(from).place.Cell, s.digging.at(id).place.Cell, s.digging.taken) {
			return false
		}
		id = from
	}
	return true
}

// workOn the way to the place.
func (s *search) workOn(id int32) (work []Work) {
	d := s.digging
	steps := 0
	for ; s.records[id].from > 0; id = s.records[id].from {
		here, before := d.at(id), d.at(s.records[id].from)
		w := Work{At: steps, Hurt: here.hurt - before.hurt}
		for made := here.made; made != before.made; made = d.changes[made].before {
			w.Dig = append(w.Dig, d.changes[made].cell)
		}
		if slices.Reverse(w.Dig); len(w.Dig) > 0 || w.Hurt > 0 {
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
	space     *Space             // of the view, without hands
	small     map[geom.Cell]bool // places from which it does not get far
	hasLooked bool               // for the places around; before that it does not know any
	near      map[geom.Cell]bool // the parts in which it has looked
	higher    []geom.Cell        // the lowest ones above them
	areas     map[geom.Cell]*area
	order     []*area // the same, always in the same order
	rock      float64 // blocks of a way, for one block to dig
}

// area has the other places in 8 x 8 x 8 blocks.
type area struct {
	places    []geom.Cell
	low, high geom.Cell
	isLarge   bool // from a place in it the bot gets far. Before somebody has asked for it, nobody knows
}

func newOutside(ctx context.Context, view *grid.View, q *Query, pocket *Reach) *outside {
	o := &outside{ctx: ctx, start: q.Start, size: q.Out, view: view, pocket: pocket, space: NewSpace(view),
		small: map[geom.Cell]bool{}, near: map[geom.Cell]bool{}, areas: map[geom.Cell]*area{}, rock: q.Hands.Rock / TicksPerBlock}
	if chunk := view.Chunk(grid.ColumnOf(q.Start.X, q.Start.Z)); chunk != nil {
		o.top = chunk.MinY + 16*len(chunk.Sections)
	}
	o.leaveOut(pocket)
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
				if c := (geom.Cell{X: x, Y: y, Z: z}); !o.small[c] && o.space.reachable(c) != nil {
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
	reach := Flood(o.ctx, o.view, Query{Start: c, MaxCells: o.size, For: "whether it is a large place"})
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

// has is whether the bot is out at the cell. IsAnother says that it has just learned of another small place.
func (o *outside) has(c geom.Cell) (isOut, isAnother bool) {
	if o.isUp && !o.small[c] { // also where there is air above ground that it has not seen, such as under the open sky
		if state := o.view.At(c); c.Y >= o.start.Y+upAtOnce || state.IsKnown() && !isInTheWay(state) {
			return true, false
		}
	}
	if o.small[c] || o.space.reachable(c) == nil {
		return false, false
	}
	isOut = o.getsFar(c)
	return isOut, !isOut
}

// estimate is about what the way through rock to the nearest place outside costs. A level step digs two blocks and one
// of a stair three. It can be too much, when there is a way around. Other caves are no place to go to, so it looks
// whether the nearest place is a large one before it counts on it.
func (o *outside) estimate(c geom.Cell) float64 {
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

// through rock, so far aside and up or down.
func (o *outside) through(aside, up int) float64 {
	return float64(float64(max(aside, up))*(1+2*o.rock)) + float64(float64(up)*(o.rock+0.5))
}

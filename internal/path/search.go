package path

import (
	"context"
	"iter"
	"math"
	"slices"
	"time"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/logbook"
)

// The costs are in blocks of level ground.
const (
	CostClimb    = 0.5 // more, for going up
	CostWalkUp   = 0.1 // the same over stairs, without a jump
	CostFall     = 0.3
	CostWater    = 4  // rather this many blocks more on land than one in the water, where it is slow and has mobs under it
	CostFarmland = 20 // rather this many blocks around than to fall on a field
	costDiagonal = math.Sqrt2

	// UsualCells is where a search gives up when the query does not say anything else. The longest of the 242 ways of
	// cmd/evaluate-search needs 28500 cells, and a limit of 8000 finds no answer to 27 of them.
	UsualCells = 100000

	boxBits       = 3  // goals in the same 8 x 8 blocks are close together
	checkEvery    = 64 // cells between two looks at the context
	cellsNearGoal = 50 // that it looks at before it begins to look from the goals too
)

// Step from a cell to a neighbouring one.
type Step struct{ From, To geom.Cell }

// Return is what the bot wants to know about the way back.
type Return int

const (
	Anyhow     Return = iota // it does not come back
	ByAnyWay                 // the goal has to be one from which there is some way back; Among and Price do not matter on it
	ByEachStep               // the bot can take back each step: it does not go down where it cannot jump up again
)

// Query is what to search for. Nobody may change its slices until the search ends.
type Query struct {
	Start  geom.Cell
	Goals  []geom.Cell // the way leads to the one that is the easiest to get to
	Return Return
	Avoid  []Step      // that the bot must not take
	Among  []geom.Cell // the only cells to use besides the start, nil for all
	// Price is what a step costs more than usual, for example near mobs, and math.Inf(1) when the bot must not take it.
	// It cannot be less than 0. The search calls it from its own goroutine.
	Price    func(from, to *Place) float64
	Forbids  func(from, to *Place) string // why the price is infinite, for the debug log; nil when it never is
	MaxCells int                          // to look at, 0 for the usual limit
	NeedsAll bool                         // Reached has all cells that the bot can get to when there is no way; otherwise it can end sooner
	For      string                       // what the way is for, for the debug log
	// Hands let the bot dig on its way; nil when it only walks. Then ByAnyWay is as strict as ByEachStep, and there is
	// never NoWay but GaveUp, because the search has not tried everything. See change.go.
	Hands *Hands
	// Out makes a goal also of every place from which the bot can walk to at least so many cells. When the start is one,
	// it is not caught, and the way has only the start.
	Out int
	// WalkPrice is the Price for that question, of when the bot only walks. For example it does not dive where it only
	// goes somewhere, but it does to get out.
	WalkPrice func(from, to *Place) float64
}

type Outcome int

const (
	Found     Outcome = iota
	NoWay             // for certain, in the part of the world that the server has sent
	GaveUp            // at the limit
	Cancelled         // by the context
)

func (o Outcome) String() string {
	return [...]string{"found", "no way", "gave up", "cancelled"}[o]
}

type Result struct {
	Outcome Outcome
	Way     []geom.Cell // from the start to the goal, with both
	Back    []geom.Cell // the way back, when the query asks for one
	Work    []Work      // on the way there, in order; nil when the bot only has to walk
	Cost    float64     // of the way there
	Reached *Reach
	Pocket  int // the cells to which it can walk, when it wants to get out
}

// Reach is what a search has looked at. Like the search it is for one goroutine at a time.
type Reach struct {
	// IsWhole says that there is nothing more that the bot could get to. A search without NeedsAll can know that there is
	// no way before it has seen that. To find out whether the bot is caught in a small place, Flood with a low limit.
	IsWhole bool
	search  *search
}

func (r *Reach) Len() int { return len(r.search.closed) }

// IsClosed is whether there is nothing more that the bot could get to, also not in the part of the world that the server
// has not sent yet. Then it is caught, however large the place is.
func (r *Reach) IsClosed() bool {
	if !r.IsWhole {
		return false
	}
	view := r.search.space.view
	for place := range r.All() {
		c := place.Cell
		if !view.IsLoaded(c.X-1, c.Z) || !view.IsLoaded(c.X+1, c.Z) || !view.IsLoaded(c.X, c.Z-1) || !view.IsLoaded(c.X, c.Z+1) {
			return false
		}
	}
	return true
}

// Has is whether the bot can get to the cell, as far as the search has looked.
func (r *Reach) Has(c geom.Cell) bool {
	id := r.search.idOf(c)
	return id > 0 && r.search.at(id).isClosed
}

// All are the places with what the way there costs, in the order in which the search came to them. For a Flood these
// are the cheap ones first.
func (r *Reach) All() iter.Seq2[*Place, float64] {
	return func(yield func(*Place, float64) bool) {
		for _, id := range r.search.closed {
			if !yield(r.search.space.byID(id), r.search.records[id].cost) {
				return
			}
		}
	}
}

func (r *Reach) Cells() []geom.Cell {
	out := make([]geom.Cell, 0, r.Len())
	for place := range r.All() {
		out = append(out, place.Cell)
	}
	return out
}

// WayTo is nil when the search has not got to the cell.
func (r *Reach) WayTo(c geom.Cell) []geom.Cell {
	if !r.Has(c) {
		return nil
	}
	return r.search.wayTo(r.search.idOf(c))
}

// Find searches for the cheapest way (A*). After the first cells it also looks from the goals against the steps of the
// bot, a cell for each cell. So it soon knows that there is no way out of a small place, and none into one, such as a
// cave without an entrance.
func Find(ctx context.Context, view *grid.View, q Query) Result {
	asked, began := logbook.Tick(), time.Now()
	s := newSearch(ctx, view, q)
	outcome := s.run()
	result := Result{Outcome: outcome, Reached: &Reach{s.isWhole, s}}
	if outcome == Found {
		result.Way, result.Back, result.Cost = s.wayTo(s.goal), s.back, s.records[s.goal].cost
		if s.changing != nil {
			result.Work = s.workOn(s.goal)
		}
	}
	if s.outside != nil {
		result.Pocket = s.outside.pocket.Len()
	}
	if logbook.IsDebugging() {
		s.write(result, asked, began)
	}
	return result
}

// Flood looks at all that the bot can get to, the cheapest first, until the limit. The goals do not matter.
func Flood(ctx context.Context, view *grid.View, q Query) *Reach {
	q.Goals, q.Out, q.NeedsAll = nil, 0, true
	return Find(ctx, view, q).Reached
}

// WayBack searches for a way from the end of this one to its start. Mostly it is the same. The bot can fall three
// blocks but climb only about one, then it has to be another one. There is nothing to go back when the way is empty.
func WayBack(ctx context.Context, view *grid.View, way []geom.Cell, avoid []Step) ([]geom.Cell, Outcome) {
	result := wayBack(ctx, view, way, avoid, 0)
	return result.Way, result.Outcome
}

// wayBack has nothing in Reached when it is the same way.
func wayBack(ctx context.Context, view *grid.View, way []geom.Cell, avoid []Step, maxCells int) Result {
	if len(way) == 0 {
		return Result{Outcome: Found}
	}
	start, goal := way[len(way)-1], way[0]
	space := NewSpaceFrom(view, start)
	back := slices.Clone(way)
	slices.Reverse(back)
	isSame := true
	for i := 1; i < len(back) && isSame; i++ {
		isSame = space.CanGo(space.At(back[i-1]), space.At(back[i])) && !slices.Contains(avoid, Step{back[i-1], back[i]})
	}
	if !isSame {
		return Find(ctx, view, Query{Start: start, Goals: []geom.Cell{goal}, Avoid: avoid, MaxCells: maxCells, For: "the way back"})
	}
	return Result{Outcome: Found, Way: back}
}

// record is what a search knows about a place.
type record struct {
	cost     float64
	from     int32 // the place before it
	isKnown  bool
	isClosed bool
	isGoal   bool
	isAmong  bool
	leads    bool // to a goal; by what the search has seen from there
}

type search struct {
	ctx     context.Context
	space   *Space
	query   Query
	avoid   map[Step]bool
	limit   int
	records []record // by the number of the place
	closed  []int32
	waiting queue
	pushed  int32 // entries so far
	boxes   []box
	groups  map[[2]int]int // of the boxes, by the 8 x 8 blocks
	goals   int            // that are left
	goal    int32
	back    []geom.Cell

	leading    []int32 // places from which the bot gets to a goal, still to look at
	isLeading  bool    // as long as no place is known that also the bot gets to
	isWhole    bool    // it has looked at everything
	isUnsure   bool    // about the way back from some goal
	steps      []*Place
	stepsBack  []*Place
	usedByBack int

	changing *changing // nil without hands
	outside  *outside  // nil when it does not have to get out
}

type box struct{ minX, maxX, minZ, maxZ int }

func newSearch(ctx context.Context, view *grid.View, q Query) *search {
	s := &search{ctx: ctx, space: NewSpace(view), query: q, limit: q.MaxCells}
	if s.limit <= 0 {
		s.limit = UsualCells
	}
	if q.Hands != nil {
		s.space.unseen, s.space.depth = stone, MaxFall+q.Hands.Hurt
		if q.MaxCells <= 0 {
			s.limit = usualDug
		}
		if q.Return == ByAnyWay {
			s.query.Return = ByEachStep
		}
	}
	if s.space.from(q.Start); q.Hands != nil {
		s.changing = newChanging(view, q.Hands, s.space.start)
	}
	if len(q.Avoid) > 0 {
		s.avoid = map[Step]bool{}
		for _, step := range q.Avoid {
			s.avoid[step] = true
		}
	}
	for _, c := range q.Among {
		if id := s.idOf(c); id > 0 {
			s.at(id).isAmong = true
		}
	}
	s.groups = map[[2]int]int{}
	for _, c := range q.Goals {
		id := s.idOf(c)
		if id == 0 && s.changing != nil { // in rock. It gets its number when the bot can come there
			s.goals++
			s.addBox(c)
			continue
		}
		if id == 0 || s.at(id).isGoal || q.Among != nil && !s.at(id).isAmong && c != q.Start {
			continue
		}
		s.at(id).isGoal, s.at(id).leads = true, true
		s.goals++
		s.leading = append(s.leading, id)
		s.addBox(c)
	}
	s.isLeading = s.goals > 0 && s.changing == nil // the look from the goals knows only the world as it is
	return s
}

// addBox for a goal, or make that bigger in which it is.
func (s *search) addBox(c geom.Cell) {
	key := [2]int{c.X >> boxBits, c.Z >> boxBits}
	n, ok := s.groups[key]
	if !ok {
		n = len(s.boxes)
		s.groups[key], s.boxes = n, append(s.boxes, box{c.X, c.X, c.Z, c.Z})
	}
	b := &s.boxes[n]
	*b = box{min(b.minX, c.X), max(b.maxX, c.X), min(b.minZ, c.Z), max(b.maxZ, c.Z)}
}

// idOf is the number of the place, 0 when no way leads there.
func (s *search) idOf(c geom.Cell) int32 {
	if c == s.space.start.Cell {
		return s.space.start.id
	}
	if p := s.space.reachable(c); p != nil {
		return p.id
	}
	if s.changing != nil {
		return s.changing.inRock[c]
	}
	return 0
}

func (s *search) at(id int32) *record {
	for int(id) >= len(s.records) {
		s.records = append(s.records, make([]record, max(partSize, len(s.records)))...)
	}
	return &s.records[id]
}

func (s *search) run() Outcome {
	start := s.space.start
	*s.at(start.id) = record{isKnown: true, isGoal: s.at(start.id).isGoal, leads: s.at(start.id).leads}
	if s.query.Out > 0 {
		pocket := Flood(s.ctx, s.space.view, Query{Start: start.Cell, MaxCells: s.query.Out, Price: s.query.WalkPrice, For: "whether the bot is caught"})
		if pocket.Len() >= s.query.Out {
			return s.arrive(start.id)
		}
		if s.ctx.Err() != nil {
			return Cancelled
		}
		if s.changing != nil {
			s.outside = newOutside(s.ctx, s.space.view, &s.query, pocket)
			if s.query.MaxCells <= 0 { // the way out can begin at every side of it
				s.limit += pocket.Len()
			}
		}
	}
	s.waiting.push(entry{s.estimate(start.Cell), 0, start.id})
	s.pushed = 1
	for len(s.waiting) > 0 {
		if s.outside != nil && !s.outside.hasLooked && len(s.closed) >= cellsWithoutGuess {
			s.outside.lookAround()
			s.estimateAnew()
		}
		if !s.hasGoals() && !s.query.NeedsAll {
			return s.end()
		}
		id := s.waiting.pop().id
		if s.at(id).isClosed {
			continue
		}
		if len(s.closed)%checkEvery == 0 && s.ctx.Err() != nil {
			return Cancelled
		}
		if s.at(id).isGoal {
			if outcome := s.arrive(id); outcome == Found || outcome == Cancelled {
				return outcome
			}
			if !s.hasGoals() && !s.query.NeedsAll {
				return s.end()
			}
		}
		if s.outside != nil {
			isOut, isAnother := s.outside.has(s.space.byID(id).Cell)
			if isOut {
				return s.arrive(id)
			}
			if isAnother && s.outside.hasLooked {
				s.estimateAnew()
			}
		}
		if len(s.closed)+s.usedByBack >= s.limit {
			return GaveUp
		}
		s.at(id).isClosed = true
		s.closed = append(s.closed, id)
		s.goOnFrom(id)
		if s.isLeading && !s.query.NeedsAll && len(s.closed) > cellsNearGoal && !s.lookFromGoals() {
			return s.end()
		}
	}
	s.isWhole = s.changing == nil
	return s.end()
}

// hasGoals is whether there is still something to look for, as far as the search knows.
func (s *search) hasGoals() bool { return s.goals > 0 || s.outside != nil && !s.outside.isGone() }

// goOnFrom the place, by all steps that the bot can take there.
func (s *search) goOnFrom(id int32) {
	if s.changing != nil {
		s.goOnWithHands(id)
		return
	}
	here := s.space.byID(id)
	s.steps = s.space.appendNext(s.steps[:0], here)
	for _, to := range s.steps {
		if !s.at(to.id).isClosed {
			s.comeTo(to, id, s.price(s.space, here, to))
		}
	}
}

// comeTo a place that is not closed. It returns whether this is the best way there so far.
func (s *search) comeTo(to *Place, from int32, price float64) bool {
	known, total := s.at(to.id), s.records[from].cost+price
	if math.IsInf(price, 1) || known.isKnown && total >= known.cost {
		return false
	}
	known.cost, known.from, known.isKnown = total, from, true
	s.waiting.push(entry{total + s.estimate(to.Cell), s.pushed, to.id})
	s.pushed++
	return true
}

// estimateAnew what is waiting, when some of the places outside are none any more.
func (s *search) estimateAnew() {
	waiting := s.waiting
	s.waiting = make(queue, 0, len(waiting))
	for _, e := range waiting {
		if !s.at(e.id).isClosed {
			e.least = s.at(e.id).cost + s.estimate(s.space.byID(e.id).Cell)
			s.waiting.push(e)
		}
	}
}

func (s *search) end() Outcome {
	if s.outside != nil && s.ctx.Err() != nil { // then it has left out what it could not look at
		return Cancelled
	}
	if s.isUnsure || s.changing != nil {
		return GaveUp
	}
	return NoWay
}

// price of a step in that space, infinite when the bot must not take it.
func (s *search) price(space *Space, from, to *Place) float64 {
	q := &s.query
	if q.Among != nil && !s.at(to.id).isAmong || s.avoid[Step{from.Cell, to.Cell}] ||
		q.Return == ByEachStep && !space.CanGo(to, from) {
		return math.Inf(1)
	}
	price := space.Cost(from, to)
	if q.Price != nil {
		price += q.Price(from, to)
	}
	return price
}

// Cost of a step that the bot can take, without what the query adds.
func (s *Space) Cost(from, to *Place) (cost float64) {
	if from.Cell.X != to.Cell.X && from.Cell.Z != to.Cell.Z {
		cost = costDiagonal
	} else if from.Cell.X != to.Cell.X || from.Cell.Z != to.Cell.Z {
		cost = 1
	}
	if to.Cell.Y > from.Cell.Y {
		if isWalkedUp(s.state(to.Cell.X, to.Cell.Y-1, to.Cell.Z)) {
			cost += CostWalkUp
		} else {
			cost += CostClimb
		}
	} else if to.Cell.Y < from.Cell.Y {
		cost += CostFall
	}
	if to.Block.IsWater {
		cost += CostWater
	}
	if SpoilsFarmland(from, to) {
		cost += CostFarmland
	}
	return cost
}

// isWalkedUp is whether nobody has to jump onto the block, because a lower part of it goes before the top, as with stairs.
func isWalkedUp(state *blocks.State) bool {
	return !state.IsFull && len(state.Collision) > 1 && state.Height == 1 &&
		slices.ContainsFunc(state.Collision, func(b geom.Box) bool { return b.MaxY <= StepHeight })
}

// LeastCost from one cell to another: on the straight way, when nothing is there but the slope.
func LeastCost(from, to geom.Cell) float64 {
	dx, dz := math.Abs(float64(to.X-from.X)), math.Abs(float64(to.Z-from.Z))
	return float64((costDiagonal-1)*min(dx, dz)) + max(dx, dz) +
		CostClimb*float64(max(0, to.Y-from.Y)) + CostFall*float64(max(0, from.Y-to.Y))
}

// estimate is what the way from the cell to a goal costs at least: that to the nearest box with goals in it. There can
// be a hundred goals, but most of them are close together.
func (s *search) estimate(c geom.Cell) float64 {
	if s.outside != nil && s.goals == 0 {
		return s.outside.estimate(c)
	}
	if len(s.boxes) == 0 {
		return 0
	}
	nearest := math.Inf(1)
	for i := range s.boxes {
		b := &s.boxes[i]
		dx, dz := max(b.minX-c.X, c.X-b.maxX, 0), max(b.minZ-c.Z, c.Z-b.maxZ, 0)
		nearest = min(nearest, float64((costDiagonal-1)*float64(min(dx, dz)))+float64(max(dx, dz)))
	}
	return nearest
}

// lookFromGoals looks at one more place that leads to a goal. It returns false when there are no more, and the search
// has met none of them: then no way leads to the goals.
func (s *search) lookFromGoals() bool {
	if len(s.leading) == 0 {
		return false
	}
	to := s.space.byID(s.leading[0])
	s.leading = s.leading[1:]
	s.stepsBack = s.space.appendBefore(s.stepsBack[:0], to)
	for _, from := range s.stepsBack {
		known := s.at(from.id)
		if known.leads || math.IsInf(s.price(s.space, from, to), 1) {
			continue
		}
		known.leads = true
		if known.isKnown { // there is a way. The latest one is that after the start, so it cannot be missed
			s.isLeading = false
			return true
		}
		s.leading = append(s.leading, from.id)
	}
	return true
}

// arrive returns Found when the bot can have this goal, with the way back when it needs one.
func (s *search) arrive(id int32) Outcome {
	s.goal = id
	switch s.query.Return {
	case ByEachStep:
		s.back = s.wayTo(id)
		slices.Reverse(s.back)
	case ByAnyWay:
		left := s.limit - len(s.closed) - s.usedByBack
		if left <= 0 {
			return GaveUp
		}
		result := wayBack(s.ctx, s.space.view, s.wayTo(id), s.query.Avoid, left)
		if result.Outcome != Found {
			s.isUnsure = s.isUnsure || result.Outcome == GaveUp
			s.usedByBack += result.Reached.Len()
			s.at(id).isGoal = false
			s.goals--
			if result.Outcome == NoWay { // from where it could have got to, there is none either
				for c := range result.Reached.All() {
					if other := s.idOf(c.Cell); other > 0 && s.at(other).isGoal {
						s.at(other).isGoal = false
						s.goals--
					}
				}
			}
			return result.Outcome
		}
		s.back = result.Way
	}
	return Found
}

func (s *search) wayTo(id int32) (way []geom.Cell) {
	for ; id > 0; id = s.records[id].from {
		way = append(way, s.space.byID(id).Cell)
	}
	slices.Reverse(way)
	return way
}

// entry of the queue. Among equal ones the first that has come goes first, so the same query has always the same way.
type entry struct {
	least float64 // that a way over this place costs
	order int32
	id    int32
}

func (e entry) before(o entry) bool {
	return e.least < o.least || e.least == o.least && e.order < o.order
}

// queue is a heap. That of the standard library needs an allocation for each entry.
type queue []entry

func (q *queue) push(e entry) {
	*q = append(*q, e)
	h, i := *q, len(*q)-1
	for i > 0 {
		parent := (i - 1) / 2
		if !e.before(h[parent]) {
			break
		}
		h[i], i = h[parent], parent
	}
	h[i] = e
}

func (q *queue) pop() entry {
	h := *q
	first, last := h[0], h[len(h)-1]
	h = h[:len(h)-1]
	*q = h
	for i := 0; len(h) > 0; {
		child := 2*i + 1
		if child+1 < len(h) && h[child+1].before(h[child]) {
			child++
		}
		if child >= len(h) || !h[child].before(last) {
			h[i] = last
			break
		}
		h[i], i = h[child], child
	}
	return first
}

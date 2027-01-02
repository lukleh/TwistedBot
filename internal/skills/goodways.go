package skills

import (
	"context"
	"math"
	"slices"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Good ways. Where the bot will walk again it makes the way easy to walk, and does not wait until it has walked there often:
// what a way is for says how often it will go there. Who has made the way does not matter. It gets better a piece at a time
// as the bot comes along it:
//
//   - steps of ground get stair blocks and room over the head, see stairs.go;
//   - where the way is much longer than the straight one, over water, a bump or around something, the search looks for a better
//     one on which the bot may dig and lay, with the work shared out among the walks to come.
//
// It takes only ground, and nothing that touches what somebody has built. Walls and rooms of earth or stone stay too.
//
// One more block of room over the lower cell of a step: with 3 the head of who runs down hits the edge before it, with 4 the
// bot flies over some of the steps, see running.go. 16 steps down then take 69 ticks and not 137, and up 155 and not 147: a
// jump that hits the ceiling is over sooner.

// How many walks are still to come. 30 is what it counts on, and not the mean: in 70 hours of logs the bot came again over steps
// between its home and a place of its own 5 times up to 64 blocks from the home and 3 times up to 128, and over the busiest
// ones 62 and 36 times. It makes them good all the same, because the user wants that wherever it walks; a stair that it does
// not need again has cost 2 seconds. Farther away than wayToMine it digs a new mine and does not go back to the old one.
const (
	walksNearHome  = 30 // up to wayToMine from its home
	walksElsewhere = 10 // farther away, or while it has no home yet: it may soon go to another one

	savedByRoom = (137.0 - 69 + 147 - 155) / 2 / 16 // ticks on each walk
	roomToRun   = 3                                 // blocks above the feet on the lower cell, the one that has to go
	ticksAtStep = 10                                // to stop there and go on

	mostEffort    = 400  // ticks of work on one trip, that somebody is not held up for long who wants to get there
	mostPiece     = 48   // cells of a way that it makes better at once
	leastWaste    = 2    // blocks more than straight on, for which the bot thinks about it
	betterBy      = 1    // blocks of a better way
	cellsToBetter = 2000 // to look at for one
	mostPieces    = 200  // that it remembers
	triedFor      = 6000 // ticks
)

var waysLog = logbook.Log("WAYS")

// walksToCome over that place, both directions together, when it is on a way that the bot knows that it will go again. In an
// order it may be the way of a player, and the bot does not stop to build.
func walksToCome(b *bot.Bot, at geom.Cell) float64 {
	mine := placesOf(b).home
	switch {
	case !isAlone(b):
		return 0
	case mine != nil && mine.Dimension == b.Dimension.Name && at.Distance(mine.Entrance) <= wayToMine:
		return walksNearHome
	}
	return walksElsewhere
}

// goesThereAgain: to that place, because it is in its home, or has a chest, a furnace or a bed that it remembers.
func goesThereAgain(b *bot.Bot, cell geom.Cell) bool {
	known := placesOf(b)
	if h := known.home; h != nil && h.Dimension == b.Dimension.Name && (cell == h.Entrance || h.isPartOf(cell)) {
		return true
	}
	return known.things[knownPlace{b.Dimension.Name, cell}] != nil
}

// mayBuildNow where it would stand for that: not at night under the open sky.
func mayBuildNow(b *bot.Bot, at []geom.Cell) bool {
	return !isTimeToGoIn(b) || !slices.ContainsFunc(at, func(c geom.Cell) bool { return !isUnderGround(&b.Grid.View, c) })
}

// paysRoom over the lower cell of a step, for the walks to come.
func paysRoom(b *bot.Bot, s *soil, low geom.Cell) bool {
	state := s.At(low.Offset(0, roomToRun, 0))
	return state.IsFull && walksToCome(b, low)*savedByRoom > ticksOnGround(b, state)+ticksAround && mayDigRoom(b, s, low)
}

// mayDigRoom only where a roof stays over it, so that the mine is as closed as before and nobody walks on the block.
func mayDigRoom(b *bot.Bot, s *soil, low geom.Cell) bool {
	cell := low.Offset(0, roomToRun, 0)
	roof := s.At(cell.Offset(0, 1, 0))
	return s.At(cell).IsFull && (roof.IsFull || roof == blocks.Unseen) && isDroppedWith(b, s.At(cell)) && s.mayClear(cell) &&
		isUnderGround(s.View, low)
}

// digRoomToRun over the lower cell of a step, from the higher one. Without it the way is as it was, so it is no failure when
// the bot does not see the block from there. With is a tool other than the quickest one, or nil.
func digRoomToRun(j *bot.Job, with *inHand, low geom.Cell) {
	b, cell := j.Bot, low.Offset(0, roomToRun, 0)
	_, point, ok := aimAt(&b.Grid.View, b.Body.Eyes(), cell, nil)
	if !ok {
		return
	}
	digWith(j, with, cell, point, func() bool { return mayDigRoom(b, soilOf(b, &b.Grid.View, "cobblestone"), low) })
	if why := shutsOutWhatFlows(j, cell); why != "" {
		routine.Fail(routine.Blocked, "%s", why)
	}
}

// ---- along a way

// betterWays is what the bot remembers about its ways until it is started again. Then it finds it out anew as it walks.
type betterWays struct {
	lacking map[geom.Cell]stepUp // steps where a stair would pay, and the bot had none
	tried   map[[2]geom.Cell]int // ends of pieces that it cannot make better, until that tick
	// makesFrom is the tick from which on it makes stair blocks again where it digs, after that has failed.
	makesFrom int
}

// chore is some work on one step of a way, for which the bot stands in the cell with that index.
type chore struct {
	stepUp
	at      int
	isStair bool
	ticks   float64
}

// choresOn a way that it goes again: as many as the bot has the time for now, in the order in which it comes along them.
func (t *Trip) choresOn(b *bot.Bot, way []geom.Cell) (chores []chore) {
	if !t.GoesAgain || len(way) == 0 || t.effort >= mostEffort || walksToCome(b, way[0]) == 0 {
		return nil
	}
	s, view, known := soilOf(b, &b.Grid.View, "cobblestone"), &b.Grid.View, bot.State[betterWays](b)
	effort, stairs := float64(t.effort), b.Inventory.Counts()[stairBlock]
	for i := 1; i < len(way); i++ {
		f, ok := stepUpOf(way[i-1], way[i])
		if !ok || !mayBuildNow(b, way[i-1:i+1]) {
			continue
		}
		low, high := i-1, i
		if way[i] == f.low {
			low, high = i, i-1
		}
		var here []chore
		walks := walksToCome(b, f.low)
		if room := s.At(f.low.Offset(0, roomToRun, 0)); paysRoom(b, s, f.low) {
			if ticks := ticksOnGround(b, room) + ticksAround + ticksAtStep; walks*savedByRoom > ticks {
				here = append(here, chore{f, high, false, ticks})
			}
		}
		if paysStair(walks, math.Inf(1), ticksAtStep) && mayLayStair(b, s, f) && f.isConfined(view) {
			if stairs--; stairs < 0 {
				known.lacks(f)
			} else {
				here = append(here, chore{f, low, true, ticksForStair + ticksAtStep})
			}
		}
		slices.SortFunc(here, func(a, b chore) int { return a.at - b.at })
		for _, c := range here {
			if effort += c.ticks; effort <= mostEffort {
				chores = append(chores, c)
			}
		}
	}
	slices.SortStableFunc(chores, func(a, b chore) int { return a.at - b.at })
	return chores
}

func (k *betterWays) lacks(f stepUp) {
	if k.lacking == nil {
		k.lacking = map[geom.Cell]stepUp{}
	}
	if len(k.lacking) < stairsAtOnce {
		k.lacking[f.block()] = f
	}
}

// stairsLacking on its ways, for the planner.
func stairsLacking(b *bot.Bot) int {
	known := bot.State[betterWays](b)
	for cell := range known.lacking {
		if state := b.Grid.At(cell); state.IsKnown() && !state.IsFull {
			delete(known.lacking, cell)
		}
	}
	return len(known.lacking)
}

// does the chore, when the bot stands where it has to. It returns whether that has worked. The way is as it was otherwise.
func (t *Trip) does(j *bot.Job, way []geom.Cell, c chore) bool {
	b, from, interruptions := j.Bot, j.Ticks, j.Interruptions
	if standsOn(b) != (spot{way[c.at], true}) {
		return false
	}
	failed := routine.Try(func() {
		if c.isStair {
			layStair(j, c.stepUp)
		} else {
			standStill(j)
			digRoomToRun(j, nil, c.low)
		}
	})
	t.effort += j.Ticks - from
	if failed != nil && j.Interruptions > interruptions {
		panic(failed)
	}
	if failed != nil {
		waysLog.Msg("the step to %v stays as it is: %s", c.high, failed.Detail)
	}
	return failed == nil
}

// ---- a better way between two places

// betters the worst piece of the way, when a few seconds of work are enough. It returns whether it has changed something, and
// then the way has to be looked for again.
func (t *Trip) betters(j *bot.Job, way []geom.Cell) bool {
	b := j.Bot
	if !t.GoesAgain || t.effort >= mostEffort || walksToCome(b, way[0]) == 0 || housingOf(b).isClosedIn(b) {
		return false
	}
	view, trade, known := b.Grid.Freeze(), tradeOf(b), bot.State[betterWays](b)
	cost := costsAlong(view, way, t.price)
	from, to := worstPiece(way, cost, func(a, c geom.Cell) bool { return known.tried[[2]geom.Cell{a, c}] > b.Ticks })
	if to == 0 || !mayBuildNow(b, way[from:to+1]) {
		return false
	}
	remembers := func() {
		if known.tried == nil || len(known.tried) >= mostPieces {
			known.tried = map[[2]geom.Cell]int{}
		}
		known.tried[[2]geom.Cell{way[from], way[to]}] = b.Ticks + triedFor
	}
	hands := func() *path.Hands { return handsForWays(b, trade, view, walksToCome(b, way[from])) }
	query := path.Query{Start: way[from], Goals: []geom.Cell{way[to]}, Return: path.ByEachStep, Hands: hands(), Price: t.price,
		MaxCells: cellsToBetter, For: "to make a way better"}
	effort := float64(t.effort)
	found := routine.Compute(j.Routine, func(ctx context.Context) path.Result {
		found := path.Find(ctx, view, query)
		if found.Outcome == path.Found && closesByWork(view, found.Work) { // a step cut into the edge keeps all ways
			query.Hands = onlyFromTheTop(view, query.Hands)
			found = path.Find(ctx, view, query)
		}
		if found.Outcome == path.Found && (len(found.Work) == 0 || found.Cost+betterBy > cost[to]-cost[from] ||
			effort+ticksOf(found.Work, query.Hands, view) > mostEffort || closesByWork(view, found.Work)) {
			found.Outcome = path.NoWay
		}
		return found
	}).Result()
	if found.Outcome != path.Found {
		remembers()
		return false
	}
	defer j.Doing("make the way from %v to %v better", way[from], way[to])()
	waysLog.Msg("a better way from %v to %v, %.0f blocks and not %.0f: through %s, with %d blocks of mine", way[from], way[to],
		found.Cost, cost[to]-cost[from], whatIsCut(view, found.Work), blocksToPut(found.Work))
	began, interruptions := j.Ticks, j.Interruptions
	failed := routine.Try(func() {
		if from > 0 {
			t.walk(j, way[:from+1])
		}
		began = j.Ticks
		(&Trip{Return: path.ByEachStep, MustWalk: t.MustWalk, opened: t.opened}).walkAndWork(j, hands, found.Way, found.Work)
	})
	t.effort += j.Ticks - began
	if failed != nil {
		remembers()
		if j.Interruptions > interruptions {
			panic(failed)
		}
		waysLog.Msg("the way stays as it is: %s", failed.Detail)
	}
	return true
}

// costsAlong a way, up to each of its cells.
func costsAlong(view *grid.View, way []geom.Cell, price func(from, to *path.Place) float64) []float64 {
	space, cost := path.NewSpaceFrom(view, way[0]), make([]float64, len(way))
	for i := 1; i < len(way); i++ {
		from, to := space.At(way[i-1]), space.At(way[i])
		cost[i] = cost[i-1] + space.Cost(from, to)
		if price != nil {
			cost[i] += price(from, to)
		}
	}
	return cost
}

// worstPiece of a way is that on which it loses the most against the straight one. To is 0 when none is worth a thought.
func worstPiece(way []geom.Cell, cost []float64, isTried func(from, to geom.Cell) bool) (from, to int) {
	const eachCell = 0.1 // so that the piece ends where the trouble does
	most := 0.0
	for i := range way {
		for k := i + 1; k < len(way) && k <= i+mostPiece; k++ {
			waste := cost[k] - cost[i] - path.LeastCost(way[i], way[k])
			if waste >= leastWaste && waste-eachCell*float64(k-i) > most && !isTried(way[i], way[k]) {
				from, to, most = i, k, waste-eachCell*float64(k-i)
			}
		}
	}
	return from, to
}

// handsForWays may dig only ground under the open sky, and only where nothing that is closed is opened. They lay also in a cave,
// but not near lava, and never in a home. What somebody has built, and what touches it, stays. What is a wall or closed it can
// only tell from the world as it was before the work: a hill that is half dug looks like both.
func handsForWays(b *bot.Bot, t *trade, before *grid.View, walks float64) *path.Hands {
	d := newDigger(b, t)
	h := d.hands(b, t)
	dig, put := h.Dig, h.MayPut
	_, count := toLay(b)
	h.Hurt, h.Walks, h.PutFor = 0, walks, ticksToLay+worthOfStone(float64(count)/2)
	isOfHome := func(cell geom.Cell) bool { return d.home != nil && d.home.isPartOf(cell) }
	h.Dig = func(view *grid.View, cell geom.Cell, how path.Stance) float64 {
		if isOfHome(cell) || !d.in(view).mayClear(cell) || d.isBesideBuilt(view, cell, false) || isOfAWall(before, cell) ||
			opensWhatIsClosed(before, cell) {
			return math.Inf(1)
		}
		return dig(view, cell, how)
	}
	if put != nil {
		h.MayPut = func(view *grid.View, cell geom.Cell) bool {
			return !isOfHome(cell) && !hasLavaNear(view, cell) && put(view, cell)
		}
	}
	return h
}

// onlyFromTheTop they dig, and not below another block.
func onlyFromTheTop(before *grid.View, hands *path.Hands) *path.Hands {
	h := *hands
	h.Dig = func(view *grid.View, cell geom.Cell, how path.Stance) float64 {
		if before.At(cell.Offset(0, 1, 0)).IsFull {
			return math.Inf(1)
		}
		return hands.Dig(view, cell, how)
	}
	return &h
}

// isOfAWall is whether the block stands 2 high or more with nothing on either side, also when it is of earth. Hills are not
// so thin, and nobody can see who has put it there.
func isOfAWall(view *grid.View, cell geom.Cell) bool {
	isThin := func(at, side geom.Cell) bool {
		return view.At(at).IsFull && !view.At(at.Add(side)).IsFull && !view.At(at.Sub(side)).IsFull
	}
	above, below := cell.Offset(0, 1, 0), cell.Offset(0, -1, 0)
	return slices.ContainsFunc([]geom.Cell{{X: 1}, {Z: 1}}, func(side geom.Cell) bool {
		return isThin(cell, side) && (isThin(above, side) || isThin(below, side))
	})
}

// opensWhatIsClosed is whether the block is a part of a cave or a mine, or a wall or the roof of a house. Who walks by cannot
// tell a house of earth from a hill by its blocks, but by the room in it.
func opensWhatIsClosed(view *grid.View, cell geom.Cell) bool {
	return isUnderGround(view, cell) || slices.ContainsFunc(touching[:], func(side geom.Cell) bool {
		beside := cell.Add(side)
		return !view.At(beside).IsFull && hasRoof(view, beside)
	})
}

func hasLavaNear(view *grid.View, cell geom.Cell) bool {
	for _, side := range touching {
		for at, n := cell.Add(side), 0; n < lavaBelow && len(view.At(at).Collision) == 0; at, n = at.Offset(0, -1, 0), n+1 {
			if view.At(at).IsLava {
				return true
			}
		}
	}
	return false
}

// ticksOf the work itself, for one time.
func ticksOf(work []path.Work, hands *path.Hands, view *grid.View) (ticks float64) {
	for _, w := range work {
		for _, cell := range w.Dig {
			ticks += min(hands.Dig(view, cell, path.Stance{}), mostDigTicks) // what is open only later counts as much as the slowest
		}
		ticks += float64(len(w.Put)) * ticksToLay
	}
	return ticks
}

// closesByWork is whether somebody cannot get any more from one cell beside the work to another one where he could before.
func closesByWork(view *grid.View, work []path.Work) bool {
	instead := map[geom.Cell]*blocks.State{}
	for _, w := range work {
		for _, cell := range w.Dig {
			instead[cell] = blocks.Air
		}
		for _, cell := range w.Put {
			instead[cell] = laidState
		}
	}
	before, after := path.NewSpace(view), path.NewSpace(view.With(instead))
	beside := map[geom.Cell]bool{}
	for cell := range instead {
		for dx := -1; dx <= 1; dx++ {
			for dy := -2; dy <= 1; dy++ {
				for dz := -1; dz <= 1; dz++ {
					was, is := before.At(cell.Offset(dx, dy, dz)), after.At(cell.Offset(dx, dy, dz))
					if was.IsReachable() && is.IsReachable() && was.FloorY == is.FloorY {
						beside[was.Cell] = true
					}
				}
			}
		}
	}
	good := map[geom.Cell]bool{} // from where all of them can be reached
	for start := range beside {
		if reachesAll(after, start, beside, good, cellsToBetter) {
			good[start] = true
			continue
		}
		for end := range beside { // only these few that have no way to all
			one := map[geom.Cell]bool{end: true}
			if !reachesAll(after, start, one, nil, cellsToBetter) && reachesAll(before, start, one, nil, mostDetour) {
				return true
			}
		}
	}
	return false
}

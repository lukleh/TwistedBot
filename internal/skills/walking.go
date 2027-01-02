// Package skills has what the bot can do, and the commands for it. A skill is a function that makes a bot.Order, and a
// part of one is a function that gets the job.
package skills

import (
	"context"
	"fmt"
	"math"
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/physics"
	"github.com/lukleh/TwistedBot/internal/routine"
)

var movingLog = logbook.Log("MOVING")

const (
	mostWalked       = 20000 // cells, the bot can follow somebody for days
	mostStepTicks    = 100   // after that the bot is stuck
	mostSqueezeTicks = 40
	cellsAhead       = 5   // where the bot looks
	nearCell         = 1.5 // blocks
	leapHeight       = 1.3 // blocks, a jump and a little more
	leastLeap        = 3   // the first one, from the speed of a run, is not the longest
	mostLeapTicks    = 20
	slow             = 0.02
	mostPush         = 3 // blocks in what is one tick for the job
	mostMoved        = 3 // searches for the same way
	mostChanged      = 5 // times in one trip that the blocks have changed before the bot
	eyeLevel         = 1.62

	mostLookouts    = 40 // on one way
	cellsToLookFrom = 20000
	mostExtra       = 40 // blocks, and this many times the distance to the goal
	extraPerBlock   = 3
	mostFall        = 3
	mostTurnTicks   = 40   // for two steps
	mostUpTicks     = 20   // to walk up one block, also when the bot stands still before
	mostWorked      = 8    // times in one trip
	cellsToWorkIn   = 3000 // to look at for a way with digging, which is slow. Those of a day needed up to 800

	mostDrivenOff   = 3 // times off the same way by a danger, without getting nearer to the goal
	mostForAnyOrder = 8 // the same for an order of the player
	nearerBy        = 1 // blocks, that count as getting nearer
)

// Trip is a way to somewhere. It remembers between which cells the bot could not get, for the next attempt.
type Trip struct {
	Goals         []geom.Cell // it goes to the one that is the easiest to get to
	Near          *geom.Vec   // somebody to go to: the bot stops a little before the end, but close to them
	Return        path.Return // for what the bot does on its own: not where it could not get back from
	GoesAgain     bool        // it knows the way and will need it again: when it lives alone, it mends and lights it
	CanLeave      bool        // the way to the work of a step, with nothing open behind the bot, see mayLeave
	StopsAtDanger bool        // fails when a danger has driven the bot off the way, otherwise it goes on from there
	MustWalk      func() bool // asked at each step: not to run now. Nil when it always may
	IsOver        func() bool // asked at each step: what it goes for is gone, so the trip ends where it is. Nil when it never is

	avoid  []path.Step
	looked []geom.Cell        // where it went to see more
	detour float64            // blocks that it may still walk for that
	effort int                // ticks of work to make the way better
	opened map[geom.Cell]bool // doors that it has not shut again yet. A way can end in one, and go on as another
	worked int                // times that it has asked for a way with digging
	begun  bool               // it has gone to where a known way begins. From there it was no help, when it asks again
	caught int                // so many cells are all that it could walk to by the last search, 0 when there can be more
	price  priceOfStep        // of the last search
	driven drivenOff
	moved  int // times one after the other that it was somewhere else when a search was done

	hasChanged bool // the last step has failed because the blocks are not those of the search any more
}

// drivenOff is how the trip gets on between dangers.
type drivenOff struct {
	goals   []geom.Cell
	nearest float64 // to a goal, that the bot has been
	before  float64 // the same when it had got nearer the last time
	times   int     // without getting nearer, and without a kill
}

// Go returns when the bot is there.
func (t *Trip) Go(j *bot.Job) {
	defer j.Doing("go to %s", oneOf(t.Goals))()
	j.LookAfterItself()
	t.mayLeave(j)
	t.looked, t.worked, t.begun, t.effort, t.opened = nil, 0, false, 0, nil
	if !slices.Equal(t.Goals, t.driven.goals) {
		t.driven = drivenOff{goals: slices.Clone(t.Goals), nearest: math.Inf(1), before: math.Inf(1)}
		t.walksAt(j.Bot.Body.Position) // a danger can come before the first step
	}
	changes := 0
	for hasGotOut := false; ; {
		t.hasChanged = false
		d := dangersOf(j.Bot)
		interruptions, fought, killed, start := j.Interruptions, d.fought, d.killed, standsOn(j.Bot)
		failed := routine.Try(func() { t.once(j) })
		if failed == nil {
			t.driven = drivenOff{}
			return
		}
		t.opened = nil // it may be far from there now, and does not go back for that
		// To where it gets farther than now. Of a treetop, a pit or a cave.
		if failed.Reason == routine.NoPath && !hasGotOut && t.caught > 0 && !staysInHut(j.Bot) &&
			getOutOf(j, t.caught+mostPocket, priceOfDangers) {
			hasGotOut = true
			continue
		}
		// A tree has grown there, or somebody has built. Another search sees that.
		if t.hasChanged && j.Interruptions == interruptions && changes < mostChanged {
			changes++
			movingLog.Msg("another way: %s", failed.Detail)
			continue
		}
		if j.Interruptions == interruptions || t.StopsAtDanger ||
			failed.Reason == routine.NoPath && start == standsOn(j.Bot) { // another search would find the same
			panic(failed)
		}
		if d.killed > killed { // that danger is gone, and the next one is another
			t.driven.times = 0
		}
		if j.Interruptions-interruptions > d.fought-fought { // who has won is not driven off
			t.countDrivenOff(j, failed)
		}
		movingLog.Msg("on the way again after a danger: %s", failed.Detail)
		t.avoid = nil
		j.Tick()
		j.LookAfterItself() // the danger can have hurt it, and the way can be long
		t.mayLeave(j)
	}
}

func (t *Trip) mayLeave(j *bot.Job) {
	if t.CanLeave {
		mayLeave(j)
	}
}

// countDrivenOff fails when it has happened too often. The same danger is still there then, and would be the next time.
func (t *Trip) countDrivenOff(j *bot.Job, failed *routine.Failed) {
	d, most := &t.driven, mostForAnyOrder
	if isAlone(j.Bot) { // it has other things to do
		most = mostDrivenOff
	}
	d.times++
	isNearer := d.nearest <= d.before-nearerBy
	if isNearer {
		d.times = 1
	}
	d.describe(most, failed)
	if isNearer { // not each time, or many small steps would never count
		d.before = d.nearest
	}
	if d.times >= most {
		routine.Fail(routine.Danger, "a danger has driven me off %d times on the way to %s, and I get no nearer than %.0f blocks",
			d.times, oneOf(t.Goals), d.nearest)
	}
}

// walksAt is called before each step.
func (t *Trip) walksAt(at geom.Vec) {
	for _, goal := range t.driven.goals {
		t.driven.nearest = min(t.driven.nearest, middle(goal).Distance(at))
	}
}

func oneOf(goals []geom.Cell) string {
	if len(goals) == 1 {
		return goals[0].String()
	}
	return "one of " + plural(len(goals), "cell")
}

// spot is the cell that carries the bot, if there is one.
type spot struct {
	cell  geom.Cell
	found bool
}

func standsOn(b *bot.Bot) spot {
	cell, ok := b.Grid.StandingOn(b.Body.Box())
	return spot{cell, ok}
}

// isMostlyIn is whether the bot stands with its middle in the cell, also when a higher block beside it carries it, such as the
// lower half of a stair: it is in the cell all the same, and reaches the same blocks from there.
func isMostlyIn(b *bot.Bot, cell geom.Cell) bool {
	here := standsOn(b)
	return here.found && (here.cell == cell || feetOf(b) == cell)
}

// lands is the cell that carries the bot, if need be after a jump or a fall.
func lands(j *bot.Job) geom.Cell {
	var here spot
	j.Until(func() bool { here = standsOn(j.Bot); return here.found }, fallTicks, routine.Moved, "in the air")
	return here.cell
}

func (t *Trip) once(j *bot.Job) {
	if t.isOver() {
		return
	}
	lands(j)
	getFree(j)
	start := lands(j)
	query := path.Query{Start: start, Goals: t.Goals, Avoid: t.avoids(j.Bot), Return: t.Return}
	query.Price, query.Forbids = priceOfDangers(j.Bot, j.Bot.Grid.Freeze())
	t.price = query.Price
	result := Search(j, query)
	t.caught = 0
	if n := result.Reached.Len(); result.Outcome != path.Found && result.Reached.IsClosed() {
		t.caught = n
	} else if n < mostPocket { // the search has ended at the goals before it knew
		t.caught = 1
	}
	if result.Outcome != path.Found {
		way, cost := t.wayToLook(j, start)
		if result.Outcome == path.NoWay && t.worked < mostWorked && !staysInHut(j.Bot) && t.isGoalLoaded(j.Bot) {
			// Nobody gets there from here on foot, as far as it has seen. A few blocks can be all that is in the way, and
			// that is nearer than to look at every corner of a cave.
			t.worked++
			if t.GoesAgain && mends(j, t.Goals) || t.getToKnownWay(j, start, result.Reached) ||
				getOutBy(j, path.Query{Goals: t.Goals, Return: t.Return, MaxCells: cellsToWorkIn}, priceOfDangers, false, cost) {
				t.avoid = nil
				t.once(j)
				return
			}
		}
		if way != nil {
			movingLog.Msg("I do not see a way to %s, I look from %v", oneOf(t.Goals), way[len(way)-1])
			t.walk(j, way)
			t.avoid = nil
			j.Bot.LookAround(j)
			t.once(j)
			return
		}
		t.avoid = nil
		routine.Fail(routine.NoPath, "no path from %v to %s: %v after %d cells", start, oneOf(t.Goals), result.Outcome,
			result.Reached.Len())
	}
	if standsOn(j.Bot) != (spot{start, true}) { // it still slid, after a run, or something has pushed it
		if t.moved++; t.moved > mostMoved {
			t.moved = 0
			routine.Fail(routine.Moved, "the bot has moved during the search")
		}
		t.once(j)
		return
	}
	t.moved = 0
	way := result.Way
	if t.Near != nil {
		way = path.Shorten(way, *t.Near)
	}
	if t.betters(j, way) {
		t.avoid = nil
		t.once(j)
		return
	}
	t.walk(j, way)
	t.avoid = nil
}

// wayToLook leads to where the bot can see something new on the way to its goals, as a player goes to a corner or to a
// door and looks behind it. Nil when there is nothing like that, then there is no way for certain. The cost is that to go
// there and on to the goal, if nothing is in the way, and without a place to look from the most that it would walk. It does not
// count where the bot has died: or it would not look for the way out of there.
func (t *Trip) wayToLook(j *bot.Job, from geom.Cell) (way []geom.Cell, cost float64) {
	distance := distanceToNearest(from, t.Goals)
	if len(t.looked) >= mostLookouts || !t.isGoalLoaded(j.Bot) { // farther away it takes waypoints
		return nil, mostExtra + extraPerBlock*distance
	}
	defer j.Doing("look for a way to %s", oneOf(t.Goals))()
	if len(t.looked) == 0 { // for all of them together: else each step away from the goal would allow the next one
		t.detour = mostExtra + extraPerBlock*distance
	}
	view, query, looked := j.Bot.Grid.Freeze(), path.Query{Start: from, Avoid: t.avoids(j.Bot), Return: t.Return, MaxCells: cellsToLookFrom}, t.looked
	query.Price, query.Forbids = priceOfDangers(j.Bot, view)
	t.price = query.Price
	goals, detour, perils := t.Goals, t.detour, perilsOf(j.Bot, view)
	cost = mostExtra + extraPerBlock*distance
	query.For = "to look for a way to " + oneOf(goals)
	way = routine.Compute(j.Routine, func(ctx context.Context) (chosen []geom.Cell) {
		var l lookedFor
		defer func() { l.describe(from, goals, looked, chosen) }()
		if l.beside, l.couldHide = path.CouldHide(ctx, view, goals); !l.couldHide {
			return nil
		}
		if t.Return != path.Anyhow { // it wants to come back from there too
			query.Return = path.ByEachStep
		}
		reach := path.Flood(ctx, view, query)
		best, least := []geom.Cell(nil), math.Inf(1)
		l.reached, l.most = reach.Len(), detour
		defer func() { l.best = least }()
		for place, cost := range reach.All() {
			total := cost + distanceToNearest(place.Cell, goals)
			if total >= least || !path.LeadsToUnseen(view, place.Cell, -mostFall, 1) ||
				slices.ContainsFunc(looked, func(c geom.Cell) bool { return c.Distance(place.Cell) < 1.5 }) {
				continue
			}
			best, least = reach.WayTo(place.Cell), total
			l.places++
		}
		if least -= perils.priceOf(best); least > detour {
			return nil
		}
		cost = least
		return best
	}).Result()
	if way != nil {
		t.looked = append(t.looked, way[len(way)-1])
		t.detour -= float64(len(way))
	}
	return way, cost
}

// getToKnownWay digs to where a way begins that the bot has walked before and that leads to the goal, such as its stairs
// above a cave into which it has fallen. Only for a goal that is too far away to dig there, and once in a trip: from there the
// search is the same again, and the next beginning would be another one, or the one before.
func (t *Trip) getToKnownWay(j *bot.Job, from geom.Cell, reached *path.Reach) bool {
	if t.begun || distanceToNearest(from, t.Goals) <= nearTrail {
		return false
	}
	trails, view := placesOf(j.Bot).trailsOf(j.Bot), &j.Bot.Grid.View
	canWalkTo := map[int]bool{}
	for _, n := range trails.near(from, nearTrail) {
		canWalkTo[n] = slices.ContainsFunc(cellsAround(view, trails.points[n], aroundPlace), reached.Has)
	}
	route := trails.route(from, t.Goals[0], closedEnds{first: canWalkTo})
	if len(route) == 0 {
		return false
	}
	begin := trails.points[route[0]]
	query := path.Query{Goals: cellsAround(view, begin, aroundPlace), Return: t.Return, MaxCells: cellsToWorkIn}
	if len(query.Goals) == 0 || !getOutBy(j, query, priceOfDangers, false, mostExtra+extraPerBlock*from.Distance(begin)) {
		return false
	}
	t.begun = true
	movingLog.Msg("I am at %v again, from where I know the way to %s", begin, oneOf(t.Goals))
	return true
}

func (t *Trip) isGoalLoaded(b *bot.Bot) bool {
	return slices.ContainsFunc(t.Goals, func(c geom.Cell) bool { return b.Grid.IsLoaded(c.X, c.Z) })
}

func distanceToNearest(from geom.Cell, goals []geom.Cell) float64 {
	nearest := math.Inf(1)
	for _, goal := range goals {
		nearest = min(nearest, from.Distance(goal))
	}
	return nearest
}

// Search for a way, on another thread, in the world as it is now. When the query has no Price, it keeps away from
// monsters and from water that is too deep.
func Search(j *bot.Job, query path.Query) path.Result {
	defer j.Doing("search a way to %s", oneOf(query.Goals))()
	view := j.Bot.Grid.Freeze()
	if query.Price == nil {
		query.Price, query.Forbids = priceOfDangers(j.Bot, view)
	}
	if query.For == "" && logbook.IsDebugging() {
		query.For = j.Activity()
	}
	result := routine.Compute(j.Routine, func(ctx context.Context) path.Result { return path.Find(ctx, view, query) }).Result()
	sceneWithoutWay(j, &query, result)
	return result
}

// ---- out of a cell where it does not fit

// getFree: all ways go through the middle of the cells. When the bot has got to a cell with something in its middle or
// over it, such as a vine with cocoa above, it first goes to a neighbouring one in a straight line.
func getFree(j *bot.Job) {
	b := j.Bot
	start := standsOn(b)
	if !start.found {
		return
	}
	for _, place := range path.PlacesToGetFree(&b.Grid.View, start.cell, b.Body.Position) {
		if !comesTo(&b.Grid.View, b.Body, place) {
			continue
		}
		movingLog.Msg("get out of the cell %v to %v", start.cell, place.Cell)
		for range mostSqueezeTicks {
			if isIn(&b.Grid.View, &b.Body, place) {
				return
			}
			b.GoTowards(place.Middle().X, place.Middle().Z, false)
			j.Tick()
		}
		return
	}
}

// isIn: not only above or below it, a fall from there could hurt.
func isIn(view *grid.View, body *physics.Body, place *path.Place) bool {
	cell, ok := view.StandingOn(body.Box())
	return ok && cell == place.Cell && place.IsUnderAllOf(body.Box())
}

// comesTo is whether the body gets to the place in a straight line, and touches nothing on the way that harms it. What it touches
// already does not count: from the tip of a dripstone it would never get down.
func comesTo(view *grid.View, body physics.Body, place *path.Place) bool {
	touched := func() []grid.Block { return view.BlocksIn(body.Box().ExtendTo(0, -0.01, 0)) } // also under it
	before := map[geom.Cell]bool{}
	for _, block := range touched() {
		before[block.Cell] = true
	}
	for range mostSqueezeTicks {
		if isIn(view, &body, place) {
			return true
		}
		body.Tick(view, physics.Keys{Direction: body.SteerTo(view, place.Middle().X, place.Middle().Z, false)})
		for _, block := range touched() {
			if block.State.IsHarmful && !before[block.Cell] {
				return false
			}
		}
	}
	return false
}

// ---- along a way

func middle(c geom.Cell) geom.Vec { return c.Vec().Offset(0.5, 0, 0.5) }

func (t *Trip) stuck(j *bot.Job, from, to geom.Cell, format string, args ...any) {
	t.avoid = append(t.avoid, path.Step{From: from, To: to})
	if logbook.IsDebugging() {
		j.Bot.Scene("stuck", fmt.Sprintf(format, args...), to)
	}
	routine.Fail(routine.Stuck, format, args...)
}

// failed is for a step that looked possible and was not. Not when the blocks have changed: the next search sees that itself.
func (t *Trip) failed(j *bot.Job, from, to geom.Cell, format string, args ...any) {
	bot.State[failedSteps](j.Bot).add(path.Step{From: from, To: to}, j.Bot.Ticks)
	t.stuck(j, from, to, format, args...)
}

func (t *Trip) walk(j *bot.Job, way []geom.Cell) {
	if j.IsAtWork() && leavesTheGroundAtNight(j.Bot, way) {
		routine.Fail(routine.Refused, "the way to %v leads over the open ground, and it is night", way[len(way)-1])
	}
	if walked := j.Walked(); len(walked) > mostWalked {
		clear(walked)
	}
	if t.opened == nil {
		t.opened = map[geom.Cell]bool{}
	}
	chores := t.choresOn(j.Bot, way)
	for i := 0; ; {
		if len(t.opened) == 0 && t.isOver() { // first it shuts the door
			return
		}
		for len(chores) > 0 && chores[0].at < i {
			if c := chores[0]; c.at < i-1 || !t.does(j, way, c) { // or it is somewhere else
				chores = nil
			} else {
				chores = chores[1:]
			}
		}
		if i == len(way) {
			break
		}
		if len(t.opened) == 0 {
			t.mayLeave(j)
		}
		if len(t.avoid) == 0 && len(t.opened) == 0 { // or it would run away from the door
			clear := way
			if len(chores) > 0 {
				clear = way[:max(i, chores[0].at)+1]
			}
			if next := t.walkStraight(j, clear, i); next > i {
				i = next
				continue
			}
			if next := t.runDown(j, clear, i); next > i {
				i = next
				continue
			}
		}
		// The first step only gets the bot to the middle of the block it stands on.
		s := stride{from: way[max(0, i-1)], to: way[i], ahead: ahead(way, i), sprints: t.mayRun(j.Bot)}
		if i+1 < len(way) {
			s.after = &way[i+1]
		}
		for _, cell := range []geom.Cell{s.from, s.to} {
			for j.Bot.Grid.At(cell).IsClosedDoor { // again when the bot had to shut it on a danger meanwhile
				standStill(j)
				t.waitAtDoor(j, cell)
				// Not from another place: the way there could lead through the same door.
				if _, ok := onBlock(cell)(&j.Bot.Grid.View, j.Bot.Body.Eyes()); !ok {
					t.stuck(j, s.from, s.to, "I do not reach the door at %v from %v", cell, s.from)
				}
				setOpen(j, cell, true)
				t.opened[cell] = true
			}
		}
		if !t.step(j, s) {
			continue
		}
		for cell := range t.opened { // behind it, so that nothing comes after it
			if cell == s.to {
				continue
			}
			delete(t.opened, cell)
			if failed := routine.Try(func() { setOpen(j, cell, false) }); failed != nil {
				movingLog.Msg("%s", failed.Detail) // it does not matter much
			}
		}
		i++
		t.passes(j, s.from, s.to)
	}
}

// passes the cell after the other one.
func (t *Trip) passes(j *bot.Job, from, to geom.Cell) {
	j.Walked()[to] = true
	if t.GoesAgain && from != to && isAlone(j.Bot) { // in an order it may be the way of a player
		lightsTheWay(j, digStep{from, to}, true)
	}
}

// mayRun is whether the bot has enough in its stomach to run where it need not. To run makes hungry, to walk does not. It
// eats as soon as it has less, so without food it walks, and can still flee.
func (t *Trip) mayRun(b *bot.Bot) bool {
	return b.Status.Food >= healsFrom && (t.MustWalk == nil || !t.MustWalk())
}

// ahead is the cell to look at on the way to this one. The next cells are in turn straight ahead and at an angle.
func ahead(way []geom.Cell, i int) geom.Cell { return way[min(max(0, i+cellsAhead), len(way)-1)] }

func lookAhead(b *bot.Bot, cell geom.Cell) { b.LookTowards(middle(cell).Offset(0, eyeLevel, 0)) }

// walkStraight over open ground at a cell further along, instead of from the middle of one to that of the next, as long
// as nothing is near and it costs no more than the way of the search. It returns the index of the next cell to go to.
// That is left to a step of its own, which knows whether the bot has to stop there.
func (t *Trip) walkStraight(j *bot.Job, way []geom.Cell, i int) int {
	b := j.Bot
	if middle(way[i]).Distance(b.Body.Position) > mostPush { // something has driven it off the way
		return i
	}
	floorY := b.Body.Position.Y
	isOpen := func(space *path.Space, k int, near float64) bool {
		at := b.Body.Position
		at.Y = floorY // also in a leap
		return space.IsOpenWay(at, way[k], near)
	}
	goal, ticks, leaps := i, 0, false
	for {
		if b.Body.OnGround {
			floorY, leaps = b.Body.Position.Y, false
			if t.isOver() {
				return len(way)
			}
		}
		space, before := path.NewSpace(&b.Grid.View), goal
		for goal+1 < len(way) && isOpen(space, goal+1, path.Around) &&
			!isDearer(space, t.price, b.Body.Position, middle(way[goal]), middle(way[goal+1])) {
			goal++
		}
		if goal == before && goal == i { // nothing to gain
			return i
		}
		ticks++
		if goal != before {
			ticks = 0
		}
		target := middle(way[goal])
		direction := geom.Vec2{X: target.X - b.Body.Position.X, Z: target.Z - b.Body.Position.Z}
		if direction.Size() < nearCell && b.Body.OnGround {
			return goal
		}
		// It has drifted, or there is a change. In a leap it may be over something, what counts is where it comes down.
		if goal == before && !leaps && !isOpen(space, goal, path.Touched) {
			nearest := i
			for k := i; k <= goal; k++ {
				if middle(way[k]).Distance(b.Body.Position) < middle(way[nearest]).Distance(b.Body.Position) {
					nearest = k
				}
			}
			if !isOpen(space, nearest, path.Touched) {
				routine.Fail(routine.Blocked, "the way from %v to %v is not open any more", b.Body.Position, way[goal])
			}
			return nearest
		}
		if ticks > mostStepTicks {
			k := max(i, 1)
			t.failed(j, way[k-1], way[k], "stuck on the way to %v at %v", way[goal], b.Body.Position)
		}
		t.walksAt(b.Body.Position)
		lookAhead(b, ahead(way, goal-cellsAhead))
		keys := physics.Keys{Direction: direction.Normalized(), Sprint: t.mayRun(b)}
		if landing, ok := leapTo(&b.Grid.View, b.Body, target); keys.Sprint && ok && space.IsOpenWay(landing, way[goal], path.Touched) {
			b.LookAlong(geom.Vec{X: direction.X, Z: direction.Z})
			keys.Jump, keys.Leap, leaps = true, true, true
		}
		b.Press(keys)
		position := b.Body.Position
		j.Tick()
		if b.Body.Position.Distance(position) > mostPush { // what goes before the job has run meanwhile
			routine.Fail(routine.Stuck, "driven from %v to %v on the way to %v", position, b.Body.Position, way[goal])
		}
		if here := standsOn(b); here.found {
			j.Walked()[here.cell] = true
		}
		t.mayLeave(j)
	}
}

// leapTo is where the body, which sprints on an open way to the target, comes down when it jumps now. Not ok when that is
// not well before the target and as high as here, or when there is a wall. A ceiling would cut the jump, which makes hungry,
// and a field is spoilt by who comes down on it. After a bend it drifts to the side, so look at the way from there too.
func leapTo(view *grid.View, body physics.Body, target geom.Vec) (landing geom.Vec, ok bool) {
	to := func() geom.Vec2 { return geom.Vec2{X: target.X - body.Position.X, Z: target.Z - body.Position.Z} }
	if to().Size() < leastLeap+nearCell || !body.OnGround || !body.IsSprinting ||
		!view.IsFree(body.Box().ExtendTo(0, leapHeight, 0)) {
		return landing, false
	}
	floorY, keys := body.Position.Y, physics.Keys{Sprint: true, Jump: true, Leap: true}
	body.Yaw, _ = geom.Vec{X: to().X, Z: to().Z}.Angles()
	for range mostLeapTicks {
		if to().Size() < nearCell {
			return landing, false
		}
		keys.Direction = to().Normalized()
		body.Tick(view, keys)
		keys.Jump = false
		if body.HitsWall {
			return landing, false
		}
		if body.OnGround {
			return body.Position, geom.Eq(body.Position.Y, floorY) && !path.IsField(body.Ground(view)) && to().Size() > nearCell
		}
	}
	return landing, false
}

func (t *Trip) isOver() bool { return t.IsOver != nil && t.IsOver() }

// step is false when the door there has closed before the bot.
func (t *Trip) step(j *bot.Job, s stride) bool {
	b := j.Bot
	interruptions := j.Interruptions
	for range s.mostTicks() {
		if j.Interruptions > interruptions && s.isOff(&b.Grid.View, b.Body.Position) {
			routine.Fail(routine.Stuck, "driven from the step from %v to %v to %v", s.from, s.to, b.Body.Position)
		}
		interruptions = j.Interruptions
		keys, isThere, ok := s.keys(&b.Grid.View, &b.Body)
		if isThere {
			return true
		}
		if s.from != s.to && b.Grid.At(s.to).IsClosedDoor {
			return false
		}
		if !ok {
			break
		}
		t.walksAt(b.Body.Position)
		b.Press(keys)
		lookAhead(b, s.ahead)
		j.Tick()
	}
	if why := s.whyNot(&b.Grid.View); why != path.Allowed { // it has not seen it, or somebody has changed it
		t.hasChanged = true
		t.stuck(j, s.from, s.to, "cannot go from %v to %v: %v", s.from, s.to, why)
	}
	t.failed(j, s.from, s.to, "stuck on the way from %v to %v at %v", s.from, s.to, b.Body.Position)
	return false
}

// stride is one step of a way, from the middle of a cell to a neighbouring one.
type stride struct {
	from, to geom.Cell
	after    *geom.Cell // the next one, nil at the end
	ahead    geom.Cell  // where the bot looks
	sprints  bool
	isTrial  bool // with a copy of the body, to see where its speed carries it
}

// mostTicks it may take. In water the bot sinks slowly.
func (s stride) mostTicks() int { return mostStepTicks + path.TicksToSink*max(0, s.from.Y-s.to.Y) }

// isOff is whether the bot is somewhere that the step does not lead through. There the search knows nothing of what is before
// it: a creeper had driven it 10 blocks down a shaft, and it pressed on towards the step above it, into lava, four times.
func (s stride) isOff(view *grid.View, at geom.Vec) bool {
	const aside, below, above = 1, 0.6, 1.5 // blocks; above is a jump
	space := path.NewSpaceFrom(view, s.from)
	from, to := space.At(s.from), space.At(s.to)
	if at.Y < min(from.FloorY, to.FloorY)-below || at.Y > max(from.FloorY, to.FloorY)+above {
		return true
	}
	start, way := from.Middle(), to.Middle().Sub(from.Middle())
	part := 0.0
	if length := way.X*way.X + way.Z*way.Z; length > 0 {
		part = min(1, max(0, ((at.X-start.X)*way.X+(at.Z-start.Z)*way.Z)/length))
	}
	return math.Hypot(at.X-start.X-part*way.X, at.Z-start.Z-part*way.Z) > aside
}

// isPossible is whether the blocks still let the bot go there.
func (s stride) isPossible(view *grid.View) bool { return s.whyNot(view) == path.Allowed }

func (s stride) whyNot(view *grid.View) path.Refusal {
	if s.from == s.to {
		return path.Allowed
	}
	space := path.NewSpaceFrom(view, s.from)
	return space.WhyNot(space.At(s.from), space.At(s.to))
}

// goesDown here or right after it. Who runs there jumps over what is narrow below, or falls into what is beside it.
func (s stride) goesDown(space *path.Space, from, to *path.Place) bool {
	return to.FloorY < from.FloorY || s.after != nil && space.At(*s.after).FloorY < to.FloorY
}

// stillSlides is how far above the height at which it leaves a ladder the bot keeps in the middle. Nearer it goes up and
// down a little while it crosses over, and must not turn back.
const stillSlides = 0.25

// keys for the next tick. Not ok when the bot is too far from there, or when the blocks do not let it go there any more.
func (s stride) keys(view *grid.View, body *physics.Body) (keys physics.Keys, isThere, ok bool) {
	space := path.NewSpaceFrom(view, s.from)
	from, to := space.At(s.from), space.At(s.to)
	if s.from != s.to && !space.CanGo(from, to) {
		return keys, false, false
	}
	target := to.Middle()
	away := geom.Vec2{X: target.X - body.Position.X, Z: target.Z - body.Position.Z}
	if max(math.Abs(away.X), math.Abs(away.Z)) > mostPush {
		return keys, false, false
	}
	stops := s.hasToStop(space, view, body, from, to)
	if to.IsUnderAllOf(body.Box()) && to.Carries(body.Position.Y) &&
		(!stops || away.Size() < 0.1 && math.Hypot(body.Velocity.X, body.Velocity.Z) < slow) {
		return keys, true, true
	}

	rise := to.FloorY - body.Position.Y
	isOnLadder := body.OnLadder(view)
	isUnder := func(p *path.Place) bool { return p.IsUnderAllOf(body.Box()) }
	if from.CanHold && to.Hangs() && !body.OnGround && s.isLevel(from, to) {
		return keysAcross(view, body, from, to), false, true
	}
	switch {
	case isOnLadder || body.InWater(view):
		if geom.Gt(rise, 0) {
			keys.Jump = true
		} else if isOnLadder && !body.OnGround {
			if !geom.Eq(rise, 0) {
				// Whoever touches a wall while on a ladder climbs up, so the bot keeps in the middle of the column. It
				// leaves for another one only below the ceiling that may be over the way there. Up to a higher place it is
				// over its floor now, and goes on: it would only come down again. So it does to one at the same height: under a
				// vine at the shore each jump out of the water brought it up. But when something is in the way up here, as
				// leaves over a low place, it comes down first.
				if to.IsUnder(body.Position.X, body.Position.Z) {
					keys.Direction = body.SteerTo(view, target.X, target.Z, false)
				} else if geom.Lte(body.Position.Y, from.FloorY) ||
					(geom.Gt(to.FloorY, from.FloorY) || to.CanStand && geom.Eq(to.FloorY, from.FloorY)) &&
						view.IsFree(body.Box().ExtendTo(away.X, 0, away.Z)) {
					keys.Direction = s.direction(space, view, body, from, to, stops)
				} else if from.IsUnder(body.Position.X, body.Position.Z) && body.Position.Y > from.FloorY+stillSlides {
					// It may have come here with speed, and would drift out.
					keys.Direction = body.SteerTo(view, from.Middle().X, from.Middle().Z, false)
				}
				return keys, false, true
			}
			keys.Sneak = true
		}
	case body.OnGround && geom.Gt(rise, 0) && (isUnder(from) || isUnder(to) || body.HitsWall) && !canStepUp(view, body, to, rise):
		keys.Jump = true
	}
	keys.Direction = s.direction(space, view, body, from, to, stops)
	keys.Sprint = s.sprints && !stops && !from.IsSlippery && !to.IsSlippery && !space.IsDangerBehind(from, to) &&
		!s.goesDown(space, from, to)
	return keys, false, true
}

func (s stride) isLevel(from, to *path.Place) bool {
	return s.from != s.to && geom.Eq(from.FloorY, to.FloorY)
}

// keysAcross is from what holds the bot to what hangs beside it, such as the next vine. It slides down all the time, and below
// the lower end of that one there is only air. So it climbs while it goes over.
func keysAcross(view *grid.View, body *physics.Body, from, to *path.Place) (keys physics.Keys) {
	const enough, good, low = 0.2, 0.5, 0.3 // blocks above the lower end: to set out, to climb to, and to keep over there
	const mostAside = 0.15                  // it may have come with speed, and would drift out at the side
	above, target := body.Position.Y-to.FloorY, to.Middle()
	if to.IsUnder(body.Position.X, body.Position.Z) {
		keys.Jump = above < low // it climbs. To sneak does not hold it while it still touches water
	} else {
		keys.Jump = above < good
		aside := math.Abs(body.Position.X - from.Middle().X)
		if from.Cell.X != to.Cell.X {
			aside = math.Abs(body.Position.Z - from.Middle().Z)
		}
		// Too low, or it has come out at the top and falls.
		if above < enough || aside > mostAside || !body.OnLadder(view) && !body.InWater(view) {
			target = from.Middle()
		}
	}
	keys.Direction = body.SteerTo(view, target.X, target.Z, false)
	return keys
}

func (s stride) turn() geom.Vec2 {
	return geom.Vec2{X: float64(s.to.X - s.from.X), Z: float64(s.to.Z - s.from.Z)}
}

func (s stride) direction(space *path.Space, view *grid.View, body *physics.Body, from, to *path.Place, stops bool) geom.Vec2 {
	x, z := to.Middle().X, to.Middle().Z
	isOnIce := from.IsSlippery || to.IsSlippery
	// Only then the bot may slide over the target with speed: along a level way that does not turn there.
	goesOn := s.after != nil && to.FloorY == from.FloorY &&
		(geom.Vec2{X: float64(s.after.X - s.to.X), Z: float64(s.after.Z - s.to.Z)}) == s.turn()
	switch {
	case stops || space.IsDangerBehind(from, to) || isOnIce && !goesOn:
		return body.SteerTo(view, x, z, false)
	case isOnIce: // do not slide to the side
		return body.SteerTo(view, x+s.turn().X, z+s.turn().Z, false)
	}
	away := geom.Vec2{X: x - body.Position.X, Z: z - body.Position.Z}
	if body.HitsWall && body.InWater(view) { // against what is beside the way, a current can hold it there: first to the side
		switch turn := s.turn(); {
		case turn.Z == 0 && math.Abs(away.Z) > edgeOfWay:
			away.X = 0
		case turn.X == 0 && math.Abs(away.X) > edgeOfWay:
			away.Z = 0
		}
	}
	return away.Normalized()
}

// edgeOfWay is how far beside the middle of a cell a body can be that touches nothing beside it.
const edgeOfWay = 0.5 - geom.PlayerRadius

// hasToStop is whether the bot could miss the next cell when it arrives with speed.
func (s stride) hasToStop(space *path.Space, view *grid.View, body *physics.Body, from, to *path.Place) bool {
	if to.CanHold {
		return false
	}
	if s.after == nil {
		return to.IsSlippery
	}
	after := space.At(*s.after)
	turn := geom.Vec2{X: float64(s.after.X - s.to.X), Z: float64(s.after.Z - s.to.Z)}
	rises := after.FloorY-to.FloorY > path.StepHeight
	if to.IsSlippery && turn != s.turn() {
		return true
	}
	if (rises || turn != s.turn()) && space.IsDangerBehind(to, after) {
		return true
	}
	return turn.X != 0 && turn.Z != 0 && rises || turn != s.turn() && s.isCarriedIntoHarm(view, *body)
}

// isCarriedIntoHarm is whether the body touches something harmful, or falls deep, when it takes this step and the next one with
// all its speed. It tries that with a copy: around a corner the speed carries it on as before, and in a jump it cannot hold.
func (s stride) isCarriedIntoHarm(view *grid.View, body physics.Body) bool {
	isHurt := func() bool { return harmAt(view, body.Box(), true) > 0 || harmOf(body.Ground(view), true) > 0 }
	if s.isTrial || isHurt() { // or it would take its time in the fire
		return false
	}
	lowest := body.Position.Y - mostFall - 1
	s.isTrial = true
	for range mostTurnTicks {
		keys, isThere, ok := s.keys(view, &body)
		switch {
		case !ok || isThere && s.after == nil:
			return false
		case isThere:
			s.from, s.to, s.after = s.to, *s.after, nil
			continue
		}
		keys.Sprint = keys.Sprint && body.CanSprint(view, keys, healsFrom)
		if body.Tick(view, keys); isHurt() || body.Position.Y < lowest {
			return true
		}
	}
	return false
}

// walksUp is whether the body gets there without a jump, by steps that are low enough each, as over stairs. It tries that
// with a copy, for what is in the way depends on the shapes of the blocks and on the side from which it comes.
func walksUp(view *grid.View, body physics.Body, to *path.Place) bool {
	for range mostUpTicks {
		away := geom.Vec2{X: to.Middle().X - body.Position.X, Z: to.Middle().Z - body.Position.Z}
		body.Tick(view, physics.Keys{Direction: away.Normalized()})
		switch {
		case geom.Gte(body.Position.Y, to.FloorY):
			return true
		case body.HitsWall || !body.OnGround:
			return false
		}
	}
	return false
}

// canStepUp is whether it is enough to walk: each step is low and there is floor all the way.
func canStepUp(view *grid.View, body *physics.Body, to *path.Place, rise float64) bool {
	if !to.CanStand {
		return false
	}
	if rise > path.StepHeight {
		return rise <= 2*path.StepHeight && walksUp(view, *body, to)
	}
	x, z := to.Middle().X-body.Position.X, to.Middle().Z-body.Position.Z
	count := max(1, math.Ceil(math.Hypot(x, z)/0.05))
	for i := 0.0; i <= count; i++ {
		box := body.Box().Offset(x*i/count, 0, z*i/count)
		if !view.IsFree(box) {
			return true
		}
		if view.IsFree(box.Offset(0, -0.01, 0)) {
			return false
		}
	}
	return true
}

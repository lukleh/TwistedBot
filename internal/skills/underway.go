package skills

import (
	"fmt"
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// What goes on without the bot, such as smelting: a step starts it and ends, the planner counts on what will come of it,
// and another step gets it from there. Meanwhile the bot does something else nearby.

const (
	keepsRunning  = 48 // blocks; nearer than that the server surely keeps the place running
	mostGameSteps = 100
	arrivalMargin = 20  // ticks; the server says the time of the game once in a second
	mostFetches   = 3   // that fail
	mostWaiting   = 200 // ticks; then the bot looks again whether there is something to do meanwhile
	nearWay       = 32  // blocks; a farther place is reached over the ways that the bot remembers
)

// started is one thing that is under way.
type started struct {
	what      string // for the log, such as "iron_ingot"
	dimension string
	cell      geom.Cell
	isThere   func(name string) bool // whether the block there is still the one
	gives     []plan.Amount
	ready     int // tick of the game time
	fetch     func(*bot.Job, *started)
	failed    int
}

func (s *started) String() string { return fmt.Sprintf("%s at %v", s.what, s.cell) }

type underWay struct {
	all   []*started
	watch bool
	last  int // game time
}

// underWayOf the bot is kept with its places, so that a furnace is not forgotten when the bot is started again.
func underWayOf(b *bot.Bot) *underWay { return &placesOf(b).underWay }

func (u *underWay) add(b *bot.Bot, s *started) {
	s.dimension = b.Dimension.Name
	u.all = append(u.all, s)
	livingLog.Msg("%v is under way for %d s", s, (s.ready-b.GameTime)/20)
	if !u.watch {
		u.last = b.GameTime
		u.begin(b)
	}
}

func (u *underWay) begin(b *bot.Bot) {
	u.watch = true
	b.EachTick(func() { u.look(b) })
}

func (u *underWay) forget(s *started) {
	u.all = slices.DeleteFunc(u.all, func(other *started) bool { return other == s })
}

// look what has become of all: nothing goes on where the bot is not near, and what is gone is forgotten.
func (u *underWay) look(b *bot.Bot) {
	if b.GameTime == 0 { // it has just been started again, and the server has not said it yet
		return
	}
	passed := b.GameTime - u.last // also the time in which the bot was not there
	u.last = b.GameTime
	for _, s := range slices.Clone(u.all) {
		if s.dimension != b.Dimension.Name || !b.Grid.IsLoaded(s.cell.X, s.cell.Z) || !s.isNear(b) || passed > mostGameSteps {
			s.ready += max(0, passed)
			continue
		}
		if state := b.Grid.At(s.cell); state.IsKnown() && !s.isThere(state.Name) {
			livingLog.Msg("%v is gone, there is %s", s, state.Name)
			u.forget(s)
		}
	}
}

func (s *started) isNear(b *bot.Bot) bool {
	return s.cell.Vec().Distance(b.Body.Position) <= keepsRunning
}

// isInside is whether the bot gets there now without going under the open sky. From one place under the ground to another it
// tries. At night it turns round when the way leads over the open ground.
func (s *started) isInside(b *bot.Bot) bool {
	if mine, ok := homeOf(b); ok && mine.furnace() == s.cell {
		return isInHome(b)
	}
	return isUnderGround(&b.Grid.View, feetOf(b)) && isUnderGround(&b.Grid.View, s.cell) && s.cell.Vec().Distance(b.Body.Position) <= wayToMine
}

// startedAt is what is under way in the furnace there, or nil.
func startedAt(b *bot.Bot, cell geom.Cell) *started {
	for _, s := range underWayOf(b).all {
		if s.cell == cell && s.dimension == b.Dimension.Name {
			return s
		}
	}
	return nil
}

// isInUse is whether something is in there, also what is ready.
func isInUse(b *bot.Bot, cell geom.Cell) bool { return startedAt(b, cell) != nil || isBusyAt(b, cell) }

// isBusyAt is whether something there is not ready yet.
func isBusyAt(b *bot.Bot, cell geom.Cell) bool {
	s, t := startedAt(b, cell), placesOf(b).at(b, cell)
	return s != nil && s.ready > b.GameTime || t != nil && t.burns > b.GameTime
}

// hasToStay is whether something goes on only as long as the bot is near.
func hasToStay(b *bot.Bot) bool {
	return slices.ContainsFunc(underWayOf(b).all, func(s *started) bool {
		return s.dimension == b.Dimension.Name && s.isNear(b) && s.ready > b.GameTime && !s.isLeftOut(b)
	})
}

// arrivals are what the planner can count on, in this dimension.
func arrivals(b *bot.Bot) (out []arriving) {
	for _, s := range underWayOf(b).all {
		if s.dimension != b.Dimension.Name || s.isLeftOut(b) {
			continue
		}
		way, gives := ticksToWalk(b, s.cell), slices.Clone(s.gives)
		if float64(way) <= ticksForNew+worthOf(b, aFurnace) { // then it is free again, and sooner there than a new one
			gives = append(gives, plan.Amount{Item: aFurnace, Count: 1})
		}
		_, isHere := onBlock(s.cell)(&b.Grid.View, b.Body.Eyes())
		out = append(out, arriving{key: "fetch " + s.String(), gives: gives, way: way, isIn: s.isInside(b),
			isHere: isHere, wait: max(0, s.ready-b.GameTime-way), fetch: func(count int) bot.Order {
				return bot.Order{Skill: "fetch", Title: "fetch " + s.String(), Run: func(j *bot.Job) { s.get(j, count) }}
			}})
	}
	return append(out, grownAt(b)...)
}

// readyNear is what the bot can take with it before it goes away.
func readyNear(all []arriving) (near []arriving) {
	for _, a := range all {
		if a.wait <= 0 && !a.isLittle && a.way <= nearHome*ticksForBlock {
			near = append(near, a)
		}
	}
	return near
}

// readyFor so many of it, 0 for all: one piece is done after the other.
func (s *started) readyFor(count int) int {
	if all := s.gives[0].Count; 0 < count && count < all {
		return s.ready - (all-count)*smeltingTicks
	}
	return s.ready
}

// get goes there and takes so many, 0 for all, and what else is ready. When they are not ready the bot waits a little, but
// not until then: the planner is asked again.
func (s *started) get(j *bot.Job, count int) {
	defer j.Doing("fetch %v", s)()
	b := j.Bot
	isThere := false
	failed := routine.Try(func() {
		if s.cell.Vec().Distance(b.Body.Position) > nearWay {
			goFar(j, s.cell)
		}
		isThere = true
		until := b.Ticks + mostWaiting
		func() {
			defer j.WaitingFor(mostWaiting, "%v, ready in %d ticks", s, s.readyFor(count)-b.GameTime)()
			for s.readyFor(count) > b.GameTime && b.Ticks < until && slices.Contains(underWayOf(b).all, s) {
				j.LookAfterItself()
				j.Tick()
			}
		}()
		if !slices.Contains(underWayOf(b).all, s) {
			routine.Fail(routine.NotFound, "%v is gone", s)
		}
		if s.readyFor(count) > b.GameTime {
			livingLog.Msg("%v is not ready yet", s)
			return
		}
		s.fetch(j, s)
	})
	if failed == nil {
		return
	}
	if !isThere && j.IsAtWork() && isTimeToGoIn(b) { // by day the way is open
		panic(failed)
	}
	if s.failed++; s.failed >= mostFetches {
		livingLog.Msg("I give up %v", s)
		underWayOf(b).forget(s)
	}
	panic(failed)
}

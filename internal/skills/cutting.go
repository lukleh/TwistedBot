package skills

import (
	"cmp"
	"context"
	"maps"
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Trees as a source: the bot goes where it reaches a log, and cuts from there what it can, the nearest log first.

const (
	firstLogs     = 32 // for which it looks for a way at once, twice as many after each time without one
	mostBefore    = 6  // blocks before the one that it wants
	mostLooks     = 3  // when something changes while it looks
	lookAgainTick = 40
	softLanding   = path.MaxFall
)

type trees struct {
	b        *bot.Bot
	what     string
	states   map[int]bool // of the wanted logs
	all      map[int]bool // of any
	logs     []geom.Cell  // of the trees that it has found
	lying    map[string]int
	useless  map[geom.Cell]bool // places from which it turned out that the bot reaches nothing
	trip     *Trip
	batch    int
	lookedAt int // tick
}

func newTrees(b *bot.Bot, what string) (wanted, source) {
	return logsWanted(b, what), &trees{b: b, what: what, states: logStates(b, what), all: logStates(b, "logs"),
		useless: map[geom.Cell]bool{}, trip: &Trip{Return: path.ByAnyWay}, batch: firstLogs, lookedAt: -lookAgainTick}
}

// hasRoomForLog that is there now. The item has the name of the block.
func (t *trees) hasRoomForLog(cell geom.Cell) bool {
	return hasRoomFor(t.b, protocol.ItemNamed(t.b.Grid.At(cell).Name), t.lying)
}

// left are the logs that the bot could try to cut now, the nearest first.
func (t *trees) left() (out []geom.Cell) {
	eyes, tried := t.b.Body.Eyes(), givenUpBy(t.b).cells
	t.logs = slices.DeleteFunc(t.logs, func(cell geom.Cell) bool { return !isTreeLog(t.b, cell) })
	fits := map[int]bool{} // by the block
	for _, cell := range t.logs {
		if t.b.Ticks < tried[cell] {
			continue
		}
		id := t.b.Grid.At(cell).BlockID
		has, ok := fits[id]
		if !ok {
			has = t.hasRoomForLog(cell)
			fits[id] = has
		}
		if has {
			out = append(out, cell)
		}
	}
	slices.SortStableFunc(out, func(a, b geom.Cell) int {
		return cmp.Compare(middleOf(a).Distance(eyes), middleOf(b).Distance(eyes))
	})
	return out
}

func middleOf(cell geom.Cell) geom.Vec { return cell.Vec().Offset(0.5, 0.5, 0.5) }

// look for trees all around.
func (t *trees) look(j *bot.Job) {
	defer j.Doing("look for trees")()
	rememberTrees(t.b, grownHere(t.b, t.all))
	for range mostLooks {
		since, stop := watchChanges(t.b.Grid)
		found := func() []grownTree {
			defer stop()
			view, known := t.b.Grid.Freeze(), grid.Places[int]{}
			maps.Copy(known, knownLogs(t.b))
			return routine.Compute(j.Routine, func(ctx context.Context) []grownTree {
				return findTrees(ctx, view, t.states, t.all, known)
			}).Result()
		}()
		count := len(found)
		found = slices.DeleteFunc(found, func(tree grownTree) bool { return since.has(tree.logs) })
		rememberTrees(t.b, found)
		t.logs = nil
		walls := ownWalls(t.b)
		for _, tree := range found {
			if !tree.holdsUp(&t.b.Grid.View, walls) && !leavesOut(t.b, "the trees there", tree.logs[0]) {
				t.logs = append(t.logs, tree.logs...)
			}
		}
		if len(found) == count {
			break
		}
	}
	t.lookedAt = t.b.Ticks
}

func (t *trees) nearest(j *bot.Job, lying map[string]int) (at geom.Vec, ok bool) {
	t.lying = lying
	left := t.left()
	if len(left) == 0 && t.b.Ticks-t.lookedAt >= lookAgainTick { // one can have grown, or have come into sight
		t.look(j)
		left = t.left()
	}
	if len(left) == 0 {
		return at, false
	}
	return middleOf(left[0]), true
}

func (t *trees) pickUp(j *bot.Job, drop *bot.Entity) { pickUp(j, drop, nil) }

func (t *trees) moved() {
	clear(givenUpBy(t.b).cells)
	clear(t.useless)
	t.batch, t.lookedAt = firstLogs, t.b.Ticks-lookAgainTick
}

func (t *trees) whyNoMore() (routine.Reason, string) {
	hasNoRoom, isOutOfReach := false, false
	for _, cell := range t.logs {
		if t.b.Ticks < givenUpBy(t.b).cells[cell] {
			isOutOfReach = true
		} else {
			hasNoRoom = true
		}
	}
	switch {
	case hasNoRoom:
		return routine.Refused, "no room for the other " + t.what + " that I see"
	case isOutOfReach:
		return routine.NoPath, "cannot get to the other " + t.what + " that I see, or not back"
	}
	return routine.NotFound, "see no more trees with " + t.what
}

// ---- cutting

// saw is what the bot may break to get to a log, as values for other threads: logs of trees for which there is room,
// and leaves. Nothing that holds something.
type saw struct {
	logs    map[geom.Cell]bool
	hanging []hanging
}

func (s saw) mayBreak(view *grid.View, cell geom.Cell) bool {
	return (s.logs[cell] || isGrownLeaf(view.At(cell))) && !isHeldBy(view, s.hanging, cell)
}

// aim at the log or at what is before it, for somebody who stands in the cell. Not at what they stand on.
func (s saw) aim(view *grid.View, eyes geom.Vec, stands, log geom.Cell) (hit grid.Block, point geom.Vec, ok bool) {
	hit, point, ok = aimAt(view, eyes, log, func(block grid.Block) bool { return s.mayBreak(view, block.Cell) })
	return hit, point, ok && hit.Cell != stands.Offset(0, -1, 0)
}

// staysWithoutLeaves is whether nobody who stands there falls deep when the leaves under them have gone. That is what
// they do when the trunk is cut.
func staysWithoutLeaves(view *grid.View, cell geom.Cell) bool {
	for depth := range softLanding + 1 {
		state := view.At(cell.Offset(0, -depth-1, 0))
		if len(state.Collision) > 0 && !isGrownLeaf(state) {
			return true
		}
	}
	return false
}

// places from which the bot reaches one of the logs, and the logs that it reaches from none.
func (s saw) places(ctx context.Context, view *grid.View, logs []geom.Cell, useless map[geom.Cell]bool) (places, hidden []geom.Cell) {
	isKnown := map[geom.Cell]bool{}
	for _, log := range logs {
		isHidden := true
		if !isHeldBy(view, s.hanging, log) {
			for _, place := range placesAround(ctx, view, log) {
				if useless[place.Cell] {
					continue
				}
				if _, _, ok := s.aim(view, place.Middle().Offset(0, eyeLevel, 0), place.Cell, log); !ok ||
					!staysWithoutLeaves(view, place.Cell) {
					continue
				}
				isHidden = false
				if !isKnown[place.Cell] {
					isKnown[place.Cell] = true
					places = append(places, place.Cell)
				}
			}
		}
		if isHidden {
			hidden = append(hidden, log)
		}
	}
	return places, hidden
}

func (t *trees) saw(left []geom.Cell) saw {
	s := saw{map[geom.Cell]bool{}, hangingAround(t.b)}
	for _, cell := range left {
		s.logs[cell] = true
	}
	return s
}

// here is the log to cut from where the bot stands, if there is one.
func (t *trees) here(left []geom.Cell) (log geom.Cell, ok bool) {
	b := t.b
	stands := standsOn(b)
	if !stands.found || !b.Body.OnGround || !staysWithoutLeaves(&b.Grid.View, stands.cell) {
		return log, false
	}
	s, eyes := t.saw(left), b.Body.Eyes()
	for _, log := range left {
		if distanceToBlock(eyes, log) > reachDistance || isHeldBy(&b.Grid.View, s.hanging, log) {
			continue
		}
		if _, _, ok := s.aim(&b.Grid.View, eyes, stands.cell, log); ok {
			return log, true
		}
	}
	return log, false
}

func (t *trees) get(j *bot.Job) (falls int, ok bool) {
	standStill(j)
	log, isHere := t.here(t.left())
	if !isHere {
		if !t.goToLogs(j) {
			return 0, false
		}
		standStill(j)
		if log, isHere = t.here(t.left()); !isHere { // it does not stand exactly in the middle, or something has changed
			if stands := standsOn(t.b); stands.found {
				t.useless[stands.cell] = true
			}
			routine.Fail(routine.Moved, "cannot reach a log from here")
		}
	}
	return t.cut(j, log), true
}

// goToLogs, the easiest to get to of the nearest ones. False when there is no way to any of them.
func (t *trees) goToLogs(j *bot.Job) bool {
	takeSaplings(j)
	left := t.left()
	if len(left) == 0 {
		return false
	}
	s, view, useless := t.saw(left), t.b.Grid.Freeze(), map[geom.Cell]bool{}
	for cell := range t.useless {
		useless[cell] = true
	}
	some := left[:min(t.batch, len(left))]
	type found struct{ places, hidden []geom.Cell }
	result := routine.Compute(j.Routine, func(ctx context.Context) found {
		places, hidden := s.places(ctx, view, some, useless)
		return found{places, hidden}
	}).Result()
	if len(result.places) > 0 {
		t.trip.Goals = result.places
		failed := routine.Try(func() { t.trip.Go(j) })
		if failed == nil {
			t.batch = firstLogs
			return true
		}
		if failed.Reason != routine.NoPath {
			panic(failed)
		}
		collectingLog.Msg("%s", failed.Detail)
	}
	for _, log := range some {
		givenUpBy(t.b).cells[log] = t.b.Ticks + givenUpTicks
	}
	t.batch *= 2
	return false
}

// cut the log, with the leaves before it. When there is another log before it, only that one. It returns how many logs
// fall.
func (t *trees) cut(j *bot.Job, log geom.Cell) int {
	b, walls := t.b, ownWalls(t.b)
	for range mostBefore + 1 {
		stands, s := standsOn(b), t.saw(t.left())
		if !stands.found || !s.logs[log] {
			return 0 // it has gone meanwhile
		}
		hit, point, ok := s.aim(&b.Grid.View, b.Body.Eyes(), stands.cell, log)
		if !ok {
			break
		}
		isLog := s.logs[hit.Cell]
		dig(j, hit.Cell, point, func() bool { // the same has to hold in every tick
			stands := standsOn(b)
			return stands.found && hit.Cell != stands.cell.Offset(0, -1, 0) && !holdsSomething(b, hit.Cell) && !walls[hit.Cell] &&
				(isLog && isTreeLog(b, hit.Cell) && t.hasRoomForLog(hit.Cell) || !isLog && isGrownLeaf(b.Grid.At(hit.Cell)))
		})
		if isLog {
			return 1
		}
	}
	routine.Fail(routine.Blocked, "something is before the log at %v", log)
	return 0
}

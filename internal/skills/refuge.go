package skills

import (
	"context"
	"fmt"
	"math"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/path"
)

// Where to run to, and which ways to avoid because of monsters or because there is no air.

const (
	refugeCells   = 4000 // that it looks at; a zombie follows over 35 blocks
	farForNothing = 200  // blocks of way that are as bad as to stand at a mob
	beyondSafe    = 8    // blocks; they come after it, so the bot runs on until it is far enough
	tooNearMob    = 3    // blocks, not to run past it
	straightAt    = 0.7  // of the distance to a mob is left on a way that goes 45 degrees beside it
	costOfDoor    = 15   // blocks; to open it takes time
	hiddenEnough  = 8    // blocks from an archer that does not see the bot
)

// lurker is a mob as a search on another thread needs it.
type lurker struct {
	name    string
	kind    *mobKind
	at      geom.Vec
	flights int
}

func lurkersOf(foes []foe) (out []lurker) {
	for _, f := range foes {
		out = append(out, lurker{name: f.Name, kind: f.kind, at: f.Position()})
	}
	return out
}

func (l *lurker) String() string { return fmt.Sprintf("%s at %v", l.name, l.at) }

// seesCell is whether somebody who stands there would be seen.
func (l *lurker) seesCell(view *grid.View, place *path.Place) bool {
	eyes := l.at.Offset(0, l.kind.height*0.85, 0)
	_, isHidden := view.Ray(eyes, place.Middle().Offset(0, 1.3, 0).Sub(eyes), 1, true)
	return !isHidden
}

// fears are 0 where it is safe and 1 at a mob, for each place that somebody has asked for.
type fears struct {
	view  *grid.View
	foes  []lurker
	known map[geom.Cell]float64
}

func (f *fears) at(place *path.Place) float64 {
	fear, ok := f.known[place.Cell]
	if ok {
		return fear
	}
	for i := range f.foes {
		foe := &f.foes[i]
		distance := place.Middle().Distance(foe.at)
		if foe.kind.shoots && !foe.seesCell(f.view, place) { // behind a corner is better than far away
			fear += 0.5 * max(0, 1-distance/hiddenEnough)
			continue
		}
		fear += max(0, 1-distance/(foe.kind.safe+beyondSafe))
		if foe.kind.shoots {
			fear += 0.3
		}
	}
	f.known[place.Cell] = fear
	return fear
}

// refuge is the way to the place that is the safest from all of them, not one that leads near them. The body is where
// the bot is when it is in the first cell now, or nil.
func refuge(ctx context.Context, view *grid.View, start geom.Cell, body *geom.Vec, foes []lurker) []geom.Cell {
	fears := &fears{view, foes, map[geom.Cell]float64{}}
	inTheWay := func(from, to *path.Place) *lurker {
		at := from.Middle()
		if from.Cell == start && body != nil {
			at = *body
		}
		for i := range foes {
			if leadsPast(&foes[i], at, to.Middle()) {
				return &foes[i]
			}
		}
		return nil
	}
	query := path.Query{Start: start, MaxCells: refugeCells, For: "to run from the mobs"}
	query.Forbids = func(from, to *path.Place) string { return "it leads past the " + inTheWay(from, to).String() }
	query.Price = func(from, to *path.Place) float64 {
		if inTheWay(from, to) != nil {
			return math.Inf(1)
		}
		price := 10*max(0, fears.at(to)-fears.at(from)) + 0.5*fears.at(to)
		if to.Block.IsClosedDoor {
			price += costOfDoor
		}
		return price
	}
	reach := path.Flood(ctx, view, query)
	best, least := start, math.Inf(1)
	for place, cost := range reach.All() {
		if bad := fears.at(place) + cost/farForNothing; bad < least { // near enough is better than far
			best, least = place.Cell, bad
		}
	}
	way := reach.WayTo(best)
	if logbook.IsDebugging() {
		space := path.NewSpaceFrom(view, start)
		logbook.Debug("refuge").Cell("from", start).Num("fear_there", fears.at(space.At(start))).Cell("to", best).
			Num("fear", fears.at(space.At(best))).Int("length", len(way)).Int("cells", reach.Len()).End()
	}
	return way
}

// leadsPast is whether the straight way ends nearer to a mob that is already near, or goes through it: less than 45
// degrees beside it. Who is right beside a mob may go on past it, or the bot could not leave a place between two.
func leadsPast(l *lurker, from, to geom.Vec) bool {
	if to.Distance(l.at) < min(tooNearMob, from.Distance(l.at)) {
		return true
	}
	if l.at.Y <= min(from.Y, to.Y)-l.kind.height || l.at.Y >= max(from.Y, to.Y)+geom.PlayerHeight {
		return false // it is above or below the way
	}
	way, toMob := geom.Vec2{X: to.X - from.X, Z: to.Z - from.Z}, geom.Vec2{X: l.at.X - from.X, Z: l.at.Z - from.Z}
	part := 0.0
	if size := way.X*way.X + way.Z*way.Z; size > 0 {
		part = max(0, min(1, (way.X*toMob.X+way.Z*toMob.Z)/size))
	}
	nearest := toMob.Sub(geom.Vec2{X: way.X * part, Z: way.Z * part}).Size()
	return nearest < min(tooNearMob, straightAt*toMob.Size())
}

// asAnAnimal is the price of a way for animals and monsters: they open no doors.
func asAnAnimal(_, to *path.Place) float64 {
	if to.Block.IsClosedDoor {
		return math.Inf(1)
	}
	return 0
}

// because is for a price with one rule only.
func because(why string) func(from, to *path.Place) string {
	return func(_, _ *path.Place) string { return why }
}

const noAnimalOpens = "no animal opens a closed door"

// ---- all other ways

const (
	watchedRadius = 40 // blocks around the bot, for the mobs that make a way worse
	costOfMob     = 8  // blocks of way rather than one step right beside it
	costOfCreeper = 16 // the same
	costOfArrows  = 2  // a step where an archer sees the bot
	costOfHarm    = 8  // a step with lava or the like at its side, which the bot touches when it drifts
	costOfHarmUp  = 24 // the same when it jumps, because in the air it cannot hold
	mostToAir     = 5  // blocks to swim to the air: it sinks a block in 40 ticks, and has air for 300
	farFromAir    = 1000
	mostToCount   = 100 // blocks of water
)

// priceOfDangers is what a step costs more because of monsters, deep water, what hurts at its side, what the bot has
// thrown away and where it has died. Search uses it for every way that the bot goes. The mobs are where they are now; the view is that in
// which the search looks. Forbids says why it is infinite.
func priceOfDangers(b *bot.Bot, view *grid.View) (price func(from, to *path.Place) float64, forbids func(from, to *path.Place) string) {
	d, mobs := dangersOf(b), []lurker(nil)
	for _, e := range b.Entities.All() {
		kind := mobKinds[e.Type]
		if kind == nil || isDying(e) || !isMortal(b) || e.Position().Distance(b.Body.Position) > watchedRadius ||
			isCalm(b, e, kind) {
			continue
		}
		known := d.about(e)
		l := lurker{name: e.Name, kind: kind, at: e.Position()}
		if known.flightsUntil > b.Ticks {
			l.flights = known.flights
		}
		mobs = append(mobs, l)
	}
	known := map[geom.Cell]int{}
	air := func(cell geom.Cell) int {
		far, ok := known[cell]
		if !ok {
			far = toAir(view, cell)
			known[cell] = far
		}
		return far
	}
	forbids = func(_, to *path.Place) string {
		if far := air(to.Cell); far != farFromAir {
			return fmt.Sprintf("from there it is %d blocks to the air, and %d are too many", far, mostToAir+1)
		}
		return "it knows of no air near that water"
	}
	littered, mortal, hot, perils := cellsOfLitter(b, view), isMortal(b), isHot(b), perilsOf(b, view)
	return func(from, to *path.Place) float64 {
		price := 0.0
		if littered[to.Cell] {
			price = costOfLitter
		}
		if perils.has(to.Cell) {
			price += costOfPeril
		}
		if mortal && hasHarmBeside(view, from, to, hot) {
			if to.FloorY > from.FloorY+path.StepHeight+geom.Tolerance || from.Cell.Distance(to.Cell) >= 2 {
				price += costOfHarmUp
			} else {
				price += costOfHarm
			}
		}
		// It would have to turn back for air before it gets anywhere. It may always go nearer to the air, and when it
		// knows of none it has to look for some.
		if to.Block.IsWater {
			if far, before := air(to.Cell), air(from.Cell); far > mostToAir && far >= before && before != farFromAir {
				return math.Inf(1)
			}
		}
		for i := range mobs {
			m := &mobs[i]
			distance := m.at.Distance(to.Middle())
			if distance > m.kind.notice {
				continue
			}
			switch {
			case m.kind.shoots:
				if m.seesCell(view, to) {
					price += costOfArrows * float64(1+m.flights)
				}
			case m.kind.explodes:
				price += costOfCreeper * (1 - distance/m.kind.notice)
			default:
				price += costOfMob * (1 - distance/m.kind.notice)
			}
		}
		return price
	}, forbids
}

// hasHarmBeside is whether something around the cell hurts who leaves its middle a little, at any height that the body
// has on the way there.
func hasHarmBeside(view *grid.View, from, to *path.Place, hot bool) bool {
	top := max(from.Cell.Y, to.Cell.Y) + 2
	for x := to.Cell.X - 1; x <= to.Cell.X+1; x++ {
		for z := to.Cell.Z - 1; z <= to.Cell.Z+1; z++ {
			for y := to.Cell.Y; y < top; y++ {
				if state := view.State(x, y, z); state.IsHarmful && harmOf(state, hot) > 0 {
					return true
				}
			}
		}
	}
	return false
}

// toAir is how far the bot has to swim from the cell until it can breathe, in blocks: up, or to the side under the ceiling
// of a cave. 0 when its head is not in the water, and farFromAir when it knows of no air.
func toAir(view *grid.View, cell geom.Cell) int {
	head := cell.Offset(0, 1, 0)
	if !view.At(head).IsWater {
		return 0
	}
	if way := wayToAir(view, head); way != nil {
		return len(way)
	}
	return farFromAir
}

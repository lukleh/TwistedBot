package skills

import (
	"cmp"
	"context"
	"maps"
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

// Going where the bot has not been, to see what is there.

var exploringLog = logbook.Log("EXPLORING")

const (
	cellsOfLeg   = 5000 // that it looks at: about 35 blocks to each side
	leastGain    = 8    // blocks from all places where it has been
	fallTicks    = 100
	exploreEach  = 8 // cells of the way, to remember where it has been
	mostLegs     = 5 // when a danger moves the bot or the place is flooded
	chunksInView = 5 // to each side, a little more than how far away the bot notices an animal
	partOfChunk  = 5 // of 16 places in it

	afterNoWayUp = 6000 // ticks, until it tries again
)

// explored is where the bot has been and what it has seen, by the dimension.
type explored struct {
	places map[string][]geom.Cell
	seen   map[string]map[grid.Column]bool // chunks of which it has seen the ground, or the trees on it

	noWayUpUntil int // tick
}

func exploredBy(b *bot.Bot) *explored {
	e := bot.State[explored](b)
	if e.places == nil {
		e.places, e.seen = map[string][]geom.Cell{}, map[string]map[grid.Column]bool{}
	}
	return e
}

func Explore() bot.Order { return bot.Order{Skill: "explore", Title: "explore", Run: explore} }

// explore goes one leg, to where the bot sees the most that it has not seen yet, and there to the place that is the
// farthest from all where it has been. From there it can come back, unless it has been everywhere else: then it also
// jumps down from a ledge or a treetop. When there is only water left, it swims, one leg after another until it comes to
// land. New land is under the open sky, and so it goes there first when it is in a cave or a mine.
func explore(j *bot.Job) {
	defer j.Doing("explore")()
	b, dimension := j.Bot, j.Bot.Dimension.Name
	j.LookAfterItself()
	known, hasGotOut := exploredBy(b), false
	known.goUp(j)
	for range mostLegs {
		lands(j)
		mayLeave(j)
		getFree(j)
		start := lands(j)
		q := newLeg(b, start, known.places[dimension], known.seen[dimension])
		q.mayGetOut = isAlone(b) && !hasGotOut
		found := routine.Compute(j.Routine, func(ctx context.Context) leg { return q.find(ctx) }).Result()
		if standsOn(b) != (spot{start, true}) {
			exploringLog.Msg("moved during the search")
			continue
		}
		known.seen[dimension] = found.seen
		if found.isAgain {
			known.places[dimension] = nil
		}
		if found.isCaught {
			hasGotOut = true
			j.LookAfterItself()
			getOutOf(j, found.size+mostPocket, func(_ *bot.Bot, view *grid.View) (price func(from, to *path.Place) float64, forbids func(from, to *path.Place) string) {
				return (&legSearch{view: view}).priceOfDepth, nil
			})
			continue
		}
		if len(found.way) == 0 {
			routine.Fail(routine.NoPath, "there is nowhere to go from here")
		}
		goal, interruptions := found.way[len(found.way)-1], j.Interruptions
		exploringLog.Msg("explore from %v to %v", start, goal)
		failed := func() *routine.Failed {
			defer func() { // also when it did not get there, so that it goes to another side the next time
				for i := 0; i < len(found.way); i += exploreEach {
					known.places[dimension] = append(known.places[dimension], found.way[i])
				}
				known.places[dimension] = append(known.places[dimension], goal)
				// What it does not see from there is behind a hill, and it would come here for it again and again.
				for _, column := range columnsAround(&b.Grid.View, goal) {
					found.seen[column] = true
				}
			}()
			return routine.Try(func() { (&Trip{CanLeave: true}).walk(j, found.way) })
		}()
		switch {
		case failed != nil && j.Interruptions == interruptions:
			panic(failed)
		case failed != nil:
			exploringLog.Msg("a danger came: %s", failed.Detail)
		case isLand(path.NewSpace(&b.Grid.View).At(goal)):
			return
		default:
			exploringLog.Msg("on from here, I am in the water")
		}
	}
	routine.Fail(routine.Stuck, "too much has changed on the way")
}

// goUp to where the bot was last under the open sky. When there is no way any more it explores from where it is.
func (e *explored) goUp(j *bot.Job) {
	b := j.Bot
	cell, ok := placesOf(b).open[b.Dimension.Name]
	if !ok || !isAlone(b) || e.noWayUpUntil > b.Ticks || !isUnderGround(&b.Grid.View, lands(j)) {
		return
	}
	exploringLog.Msg("up first, to %v", cell)
	if failed := routine.Try(func() { goFar(j, cell) }); failed != nil {
		exploringLog.Msg("%s", failed.Detail)
		e.noWayUpUntil = b.Ticks + afterNoWayUp
	}
}

func isLand(p *path.Place) bool { return p.CanStand && !p.Block.IsWater }

// leg is where to go.
type leg struct {
	way      []geom.Cell
	seen     map[grid.Column]bool
	isAgain  bool // it has been everywhere, so it goes where it was the longest ago
	isCaught bool // it has been everywhere here, and no way leads out
	size     int  // cells of that place
}

// newLeg is the question, with copies of all that another thread needs.
func newLeg(b *bot.Bot, start geom.Cell, places []geom.Cell, seen map[grid.Column]bool) *legSearch {
	view := b.Grid.Freeze()
	q := &legSearch{view: view, start: start, places: slices.Clone(places), seen: maps.Clone(seen), perils: perilsOf(b, view)}
	if q.seen == nil {
		q.seen = map[grid.Column]bool{}
	}
	return q
}

type legSearch struct {
	view      *grid.View
	start     geom.Cell
	places    []geom.Cell   // where it has been
	around    []grid.Column // what it would see from where it starts, if nothing was in the way
	seen      map[grid.Column]bool
	mayGetOut bool
	perils    perils

	news map[grid.Column][2]float64
	edge []grid.Column // of what it has seen
}

// terrain is what the bot gets to without the steps that lead to where it has died.
type terrain struct {
	perils          perils
	andBack, anyhow *path.Reach // nil before they are needed
}

// find a leg to where it has not been, if it can without going to where it has died. It goes there before it goes around
// again where it has been everywhere, because the only way out can lead through there.
func (q *legSearch) find(ctx context.Context) leg {
	loaded := q.view.Columns()
	q.around = columnsAround(q.view, q.start)
	look := func() {
		for _, c := range loaded {
			q.seen[c] = q.seen[c] || hasSeen(q.view, c)
		}
		maps.DeleteFunc(q.seen, func(_ grid.Column, is bool) bool { return !is })
	}
	look()
	all := &terrain{}
	terrains := []*terrain{all}
	if len(q.perils.deaths) > 0 {
		terrains = []*terrain{{perils: q.perils}, all}
	}
	out := leg{seen: q.seen}
	for _, isAgain := range []bool{false, true} {
		if isAgain {
			q.places, out.isAgain, q.news = nil, true, nil
			clear(q.seen)
			look()
		}
		for _, g := range terrains {
			if out.way = q.wayOn(ctx, g); out.way != nil {
				return out
			}
		}
		if q.mayGetOut && all.anyhow.IsWhole {
			out.isCaught, out.size = true, all.anyhow.Len()
			return out
		}
	}
	return out
}

// wayOn to the best place on that ground: from where it can come back, else any, else in the water.
func (q *legSearch) wayOn(ctx context.Context, g *terrain) []geom.Cell {
	q.perils = g.perils
	flood := func(how path.Return) *path.Reach {
		return path.Flood(ctx, q.view, path.Query{Start: q.start, Return: how, Price: q.priceOfDepth,
			Forbids: because("there is nothing to see under water, and it does not explore where it has died"), MaxCells: cellsOfLeg, For: "where to explore"})
	}
	if g.andBack == nil {
		g.andBack = flood(path.ByEachStep)
	}
	if way := q.farthest(g.andBack, false); way != nil {
		return way
	}
	if g.anyhow == nil {
		g.anyhow = flood(path.Anyhow)
	}
	if way := q.farthest(g.anyhow, false); way != nil {
		return way
	}
	return q.farthest(g.andBack, true)
}

// columnsAround are those that the bot would see from the cell, if nothing was in the way.
func columnsAround(view *grid.View, cell geom.Cell) []grid.Column {
	here := grid.ColumnOf(cell.X, cell.Z)
	return slices.DeleteFunc(view.Columns(), func(c grid.Column) bool {
		return math.Hypot(float64(c.X-here.X), float64(c.Z-here.Z)) > chunksInView
	})
}

// hasSeen is whether the bot has seen a good part of the surface of the chunk: animals are where there is ground.
func hasSeen(view *grid.View, column grid.Column) bool {
	chunk, count := view.Chunk(column), 0
	top := chunk.MinY + 16*len(chunk.Sections)
	for x := 2; x < 16; x += 4 {
		for z := 2; z < 16; z += 4 {
			for y := top - 1; y >= chunk.MinY; y-- {
				if state := view.State(16*column.X+x, y, 16*column.Z+z); state != blocks.Unseen && !state.IsAir {
					count++
					break
				}
			}
		}
	}
	return count >= partOfChunk
}

func (q *legSearch) isDeep(p *path.Place) bool {
	return p.Block.IsWater && q.view.At(p.Cell.Offset(0, 1, 0)).IsWater
}

// priceOfDepth: there is nothing to see under water, and the sea has thousands of cells. Nor where the bot has died.
func (q *legSearch) priceOfDepth(from, to *path.Place) float64 {
	if q.isDeep(to) && !q.isDeep(from) || q.perils.leadsIn(from.Cell, to.Cell) {
		return math.Inf(1)
	}
	return 0
}

// farthest is the way to the best cell. On open ground many places are equally far. The bot goes on outwards then: it
// sees farther than one leg, so in a circle it would see the same again.
func (q *legSearch) farthest(reach *path.Reach, swims bool) []geom.Cell {
	known := append([]geom.Cell{q.start}, q.places...)
	away := func(a, b geom.Cell) float64 { return math.Hypot(float64(a.X-b.X), float64(a.Z-b.Z)) }
	var middleX, middleZ float64
	for _, p := range known {
		middleX, middleZ = middleX+float64(p.X)/float64(len(known)), middleZ+float64(p.Z)/float64(len(known))
	}
	var best *geom.Cell
	var most [4]float64
	for place := range reach.All() {
		onLand := isLand(place)
		if !onLand && !(swims && place.Block.IsWater) || q.perils.has(place.Cell) {
			continue
		}
		gain := math.Inf(1)
		for _, p := range known {
			gain = min(gain, away(place.Cell, p))
		}
		if gain < leastGain {
			continue
		}
		new, nearness := q.newFrom(place.Cell)
		worth := [4]float64{0, new, nearness, gain + math.Hypot(float64(place.Cell.X)-middleX, float64(place.Cell.Z)-middleZ)}
		if onLand {
			worth[0] = 1
		}
		if best == nil || slices.Compare(worth[:], most[:]) > 0 {
			best, most = &place.Cell, worth
		}
	}
	if best == nil {
		return nil
	}
	return reach.WayTo(*best)
}

// newFrom is how many chunks the bot would see there for the first time, and how near it comes to others. It looks for
// trees and animals in all that it sees from there, which is more than one leg. So places where it has not been
// can still be old to it: in a desert it had walked for four minutes in a circle. Between two places that are a chunk
// apart it takes a part of both, so a step over the border of a chunk is not worth more than others.
func (q *legSearch) newFrom(cell geom.Cell) (new, nearness float64) {
	x, z := float64(cell.X-q.start.X)/16, float64(cell.Z-q.start.Z)/16
	lowX, lowZ := geom.Floor(x), geom.Floor(z)
	for _, toX := range []int{lowX, lowX + 1} {
		for _, toZ := range []int{lowZ, lowZ + 1} {
			part := (1 - math.Abs(x-float64(toX))) * (1 - math.Abs(z-float64(toZ)))
			after := q.newAfter(grid.Column{X: toX, Z: toZ})
			new, nearness = new+float64(part*after[0]), nearness+float64(part*after[1])
		}
	}
	return math.Round(new*10) / 10, math.Round(nearness*10) / 10
}

// newAfter it has gone so many chunks from here.
func (q *legSearch) newAfter(way grid.Column) [2]float64 {
	if out, ok := q.news[way]; ok {
		return out
	}
	if q.news == nil {
		q.news, q.edge = map[grid.Column][2]float64{}, edgeOf(q.seen)
	}
	new := 0
	for _, c := range q.around {
		if !q.seen[grid.Column{X: c.X + way.X, Z: c.Z + way.Z}] {
			new++
		}
	}
	here, nearest := grid.ColumnOf(q.start.X, q.start.Z), math.Inf(1)
	for _, c := range q.edge {
		nearest = min(nearest, math.Hypot(float64(here.X+way.X-c.X), float64(here.Z+way.Z-c.Z)))
	}
	if math.IsInf(nearest, 1) {
		nearest = 0
	}
	q.news[way] = [2]float64{float64(new), -nearest}
	return q.news[way]
}

// edgeOf are the chunks beside those.
func edgeOf(seen map[grid.Column]bool) (out []grid.Column) {
	found := map[grid.Column]bool{}
	for c := range seen {
		for _, side := range sidesOfCell {
			if beside := (grid.Column{X: c.X + side.X, Z: c.Z + side.Z}); !seen[beside] {
				found[beside] = true
			}
		}
	}
	return slices.SortedFunc(maps.Keys(found), func(a, b grid.Column) int {
		return cmp.Or(cmp.Compare(a.X, b.X), cmp.Compare(a.Z, b.Z))
	})
}

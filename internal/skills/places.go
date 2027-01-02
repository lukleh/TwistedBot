package skills

import (
	"cmp"
	"math"
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/routine"
)

var placesLog = logbook.Log("PLACES")

const (
	// whereDied is the name of the last place where the bot has lost things.
	whereDied = "where I died"

	lookEvery    = 10 // ticks
	justNow      = 40 // ticks
	mostMines    = 20
	legPoints    = 8 // points of a trail that it goes at once, when the server shows it so far
	aroundPlace  = 2 // blocks
	loadingTicks = 100
	cellsToSee   = 20000 // for a way to a goal to which it knows one over its trails
	mostBroken   = 10    // parts of the trails that it finds broken on one way
	mendsAhead   = 3     // points of a trail, to one of which it mends the way
)

// knownPlace is in a dimension.
type knownPlace struct {
	Dimension string
	Cell      geom.Cell
}

// places are what the bot remembers, also when it is started again.
type places struct {
	home    *home
	broken  map[geom.Cell]bool       // the cells of the home where something is missing
	things  map[knownPlace]*landmark // by each cell of them
	respawn *knownPlace              // the bed where it comes back after a death

	named  map[string]knownPlace
	trails map[string]*trails     // by the dimension
	mines  map[string][]geom.Cell // the ends of the stairs that it has dug, by the dimension
	levels map[string][]*level    // the level tunnels that it has dug, by the dimension
	laid   map[string][]geom.Cell // blocks that it has placed on its ways, the oldest first, by the dimension
	made   map[string][]madeBlock // the same for other blocks that it has placed or changed, see sparing.go
	open   map[string]geom.Cell   // where it was last under the open sky, by the dimension

	underWay underWay
	field    *ownField
	isToSave bool // now, and not only with the next regular time

	watched *grid.Grid
	unwatch func()

	losses      []*loss         // the last one is the newest
	deaths      []death         // under the ground, see perils.go
	leftOut     map[string]bool // what it has said about them
	hadThings   bool
	hadThingsAt int // tick
}

func placesOf(b *bot.Bot) *places { return bot.State[places](b) }

// remember the place by a name, in this dimension.
func (p *places) remember(b *bot.Bot, name string, cell geom.Cell) {
	if p.named == nil {
		p.named = map[string]knownPlace{}
	}
	p.named[name] = knownPlace{b.Dimension.Name, cell}
	placesLog.Msg("%s is at %v", name, cell)
}

// find it, when it is in this dimension.
func (p *places) find(b *bot.Bot, name string) (cell geom.Cell, ok bool) {
	at, ok := p.named[name]
	return at.Cell, ok && at.Dimension == b.Dimension.Name
}

func (p *places) forget(name string) { delete(p.named, name) }

func (p *places) trailsOf(b *bot.Bot) *trails {
	t := p.trails[b.Dimension.Name]
	if t == nil {
		if p.trails == nil {
			p.trails = map[string]*trails{}
		}
		t = &trails{}
		p.trails[b.Dimension.Name] = t
	}
	t.perils = perilsOf(b, &b.Grid.View)
	return t
}

// ---- its mines

// dugStairs: the end of a mine takes the place of the one from which the bot has dug on.
func (p *places) dugStairs(b *bot.Bot, from, to geom.Cell) {
	if p.mines == nil {
		p.mines = map[string][]geom.Cell{}
	}
	p.forgetMine(b, from)
	mines := append(p.mines[b.Dimension.Name], to)
	p.mines[b.Dimension.Name] = mines[max(0, len(mines)-mostMines):]
}

func (p *places) forgetMine(b *bot.Bot, mine geom.Cell) {
	if mines, ok := p.mines[b.Dimension.Name]; ok {
		p.mines[b.Dimension.Name] = slices.DeleteFunc(mines, func(c geom.Cell) bool { return c == mine })
	}
}

// mineNear is the nearest one up to so many blocks away, of those to which the bot goes.
func (p *places) mineNear(b *bot.Bot, most float64) (mine geom.Cell, ok bool) {
	distance := func(c geom.Cell) float64 { return middle(c).Distance(b.Body.Position) }
	mines := slices.DeleteFunc(slices.Clone(p.mines[b.Dimension.Name]), func(c geom.Cell) bool {
		return distance(c) <= most && leavesOut(b, "my mine at "+c.String(), c)
	})
	if len(mines) == 0 {
		return mine, false
	}
	mine = slices.MinFunc(mines, func(a, c geom.Cell) int { return cmp.Compare(distance(a), distance(c)) })
	return mine, distance(mine) <= most
}

// ---- what it notices on its own

func (p *places) look(b *bot.Bot) {
	p.watch(b)
	here := standsOn(b)
	if here.found { // at each tick: while it runs it jumps, and can be in the air each time when it looks only now and then
		p.trailsOf(b).step(here.cell)
	}
	if b.Ticks%lookEvery != 0 {
		return
	}
	if here.found {
		if p.open[b.Dimension.Name] != here.cell && !isUnderGround(&b.Grid.View, here.cell) {
			if p.open == nil {
				p.open = map[string]geom.Cell{}
			}
			p.open[b.Dimension.Name] = here.cell
		}
	}
	p.countLosses(b, lookEvery)
	if isWorthFetching(b) {
		p.hadThings, p.hadThingsAt = true, b.Ticks
	}
}

// died: the server takes the things out of the inventory before it says that the bot is dead. Nothing is remembered when
// it dies again on the way to them, without any.
func (p *places) died(b *bot.Bot) {
	here := b.Body.Position.Cell()
	deaths := p.diesAgainAt(b, here)
	p.diedAt(b, here)
	if p.hadThings && b.Ticks-p.hadThingsAt <= justNow {
		p.remember(b, whereDied, here)
		p.lose(b, here, deaths)
	}
	p.hadThings = false
}

// ---- going there

func GoToPlace(name string) bot.Order {
	return bot.Order{Skill: "go to place", Args: map[string]any{"name": name}, Title: "go to " + name,
		Run: func(j *bot.Job) {
			cell, ok := placesOf(j.Bot).find(j.Bot, name)
			if !ok {
				routine.Fail(routine.NotFound, "I do not know where %s is", name)
			}
			goFar(j, cell)
		}}
}

// goFar goes to the place, or beside it. Straight there when it sees a way, otherwise over the trails. It is for
// places to which the bot comes again, so it makes the way better where that pays.
func goFar(j *bot.Job, cell geom.Cell) { goFarFor(j, cell, true) }

// goFarFor also a place to which it does not come again.
func goFarFor(j *bot.Job, cell geom.Cell, goesAgain bool) {
	defer j.Doing("go far to %v", cell)()
	b, trails := j.Bot, placesOf(j.Bot).trailsOf(j.Bot)
	isKnown := len(trails.route(b.Body.Position.Cell(), cell, closedEnds{})) > 0
	if b.Grid.IsLoaded(cell.X, cell.Z) && (!isKnown || seesWayBeside(j, cell)) && goBeside(j, cell, goesAgain) {
		return
	}
	closed := closedEnds{map[int]bool{}, map[int]bool{}}
	for range mostBroken {
		route := trails.route(b.Body.Position.Cell(), cell, closed)
		if len(route) == 0 {
			routine.Fail(routine.NoPath, "I do not know a way there")
		}
		placesLog.Msg("over %d points and %.0f blocks to %v", len(route), trails.lengthOf(route), cell)
		if !goBeside(j, trails.points[route[0]], goesAgain) {
			closed.first[route[0]] = true
			continue
		}
		clear(closed.first) // it is somewhere else now
		switch done := followTrail(j, trails, route, goesAgain); {
		case done < len(route)-1:
			trails.forget(route[done], route[done+1])
		case goBeside(j, cell, goesAgain) || mends(j, cellsNearIt(j, cell)):
			return
		default:
			closed.last[route[done]] = true
		}
	}
	routine.Fail(routine.NoPath, "too much has changed on the way that I know")
}

// seesWayBeside the cell, for somebody who only walks. That is one search. A trip that finds no way also digs and looks around
// for one, which is for where the bot knows none: the way that it knows can lead through what the server does not show.
func seesWayBeside(j *bot.Job, cell geom.Cell) bool {
	query := path.Query{Start: lands(j), Goals: cellsNearIt(j, cell), MaxCells: cellsToSee}
	return len(query.Goals) > 0 && Search(j, query).Outcome == path.Found
}

// followTrail from its first point. It returns the index of the last one that it got to.
func followTrail(j *bot.Job, t *trails, route []int, goesAgain bool) (done int) {
	for done < len(route)-1 {
		far := min(done+legPoints, len(route)-1)
		for ; far > done+1; far-- {
			if c := t.points[route[far]]; j.Bot.Grid.IsLoaded(c.X, c.Z) {
				break
			}
		}
		switch {
		case far > done+1 && goBeside(j, t.points[route[far]], goesAgain):
			done = far
		case goBeside(j, t.points[route[done+1]], goesAgain):
			done++
		default:
			next := slices.IndexFunc(route[done+1:min(done+1+mendsAhead, len(route))],
				func(point int) bool { return mends(j, cellsNearIt(j, t.points[point])) })
			if next < 0 {
				return done
			}
			done += 1 + next
		}
	}
	return done
}

// cellsNearIt are those that the bot can get to, when the server shows them.
func cellsNearIt(j *bot.Job, cell geom.Cell) []geom.Cell {
	if !j.Bot.Grid.IsLoaded(cell.X, cell.Z) {
		return nil
	}
	return cellsAround(&j.Bot.Grid.View, cell, aroundPlace)
}

// mends the way to one of the cells, which the bot has walked before and which is broken now, such as its stairs after a
// creeper. It lays and digs what is missing, by the rules for getting out of a pit, but so that the bot can go there and
// back from now on. It returns whether the bot is there.
func mends(j *bot.Job, goals []geom.Cell) bool {
	b := j.Bot
	if _, count := toLay(b); count == 0 || !isAlone(b) || len(goals) == 0 {
		return false
	}
	defer j.Doing("mend the way to %s", oneOf(goals))()
	getOutBy(j, path.Query{Goals: goals, Return: path.ByEachStep}, priceOfDangers, false, math.Inf(1))
	bot.State[caughtAt](b).until = 0 // it can still get out to somewhere else
	here := standsOn(b)
	return here.found && slices.Contains(goals, here.cell)
}

// goBeside is whether it has got there. Blocks may have changed at the place itself.
func goBeside(j *bot.Job, cell geom.Cell, goesAgain bool) bool {
	b := j.Bot
	j.Until(func() bool { return b.Grid.IsLoaded(cell.X, cell.Z) }, loadingTicks, routine.NoPath, "it is too far")
	goals := cellsAround(&b.Grid.View, cell, aroundPlace)
	if len(goals) == 0 {
		return false
	}
	failed := routine.Try(func() { (&Trip{Goals: goals, GoesAgain: goesAgain, CanLeave: true}).Go(j) })
	if failed != nil && failed.Reason != routine.NoPath && failed.Reason != routine.Stuck {
		panic(failed)
	}
	if failed != nil {
		placesLog.Msg("%s", failed.Detail)
	}
	return failed == nil
}

// cellsAround the cell that a way can lead to.
func cellsAround(view *grid.View, cell geom.Cell, reach int) (out []geom.Cell) {
	space := path.NewSpace(view)
	for dx := -reach; dx <= reach; dx++ {
		for dz := -reach; dz <= reach; dz++ {
			for dy := -reach; dy <= reach; dy++ {
				if at := cell.Offset(dx, dy, dz); space.At(at).IsReachable() {
					out = append(out, at)
				}
			}
		}
	}
	return out
}

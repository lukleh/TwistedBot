package skills

import (
	"cmp"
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
	// whereDied is the name of the place where the things of the bot lie.
	whereDied = "where I died"

	lookEvery    = 10 // ticks
	justNow      = 40 // ticks
	mostMines    = 20
	legPoints    = 8 // points of a trail that it goes at once, when the server shows it so far
	aroundPlace  = 2 // blocks
	loadingTicks = 100
	mostBroken   = 10 // parts of the trails that it finds broken on one way
	thingsNear   = 6  // blocks
)

// knownPlace is in a dimension.
type knownPlace struct {
	Dimension string
	Cell      geom.Cell
}

// places are what the bot remembers, also when it is started again.
type places struct {
	home  *home
	chest map[string]int // how many of each it has put into the chest at home; nil without a chest

	named  map[string]knownPlace
	trails map[string]*trails     // by the dimension
	mines  map[string][]geom.Cell // the ends of the stairs that it has dug, by the dimension
	laid   map[string][]geom.Cell // blocks that it has placed on its ways, the oldest first, by the dimension

	underWay underWay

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

// mineNear is the nearest one up to so many blocks away.
func (p *places) mineNear(b *bot.Bot, most float64) (mine geom.Cell, ok bool) {
	distance := func(c geom.Cell) float64 { return middle(c).Distance(b.Body.Position) }
	mines := p.mines[b.Dimension.Name]
	if len(mines) == 0 {
		return mine, false
	}
	mine = slices.MinFunc(mines, func(a, c geom.Cell) int { return cmp.Compare(distance(a), distance(c)) })
	return mine, distance(mine) <= most
}

// ---- what it notices on its own

func (p *places) look(b *bot.Bot) {
	if b.Ticks%lookEvery != 0 {
		return
	}
	if here := standsOn(b); here.found {
		p.trailsOf(b).step(here.cell)
	}
	if len(b.Inventory.Occupied()) > 0 {
		p.hadThings, p.hadThingsAt = true, b.Ticks
	}
}

// died: the server takes the things out of the inventory before it says that the bot is dead. Nothing is remembered when
// it dies again on the way to them, without any.
func (p *places) died(b *bot.Bot) {
	if p.hadThings && b.Ticks-p.hadThingsAt <= justNow {
		p.remember(b, whereDied, b.Body.Position.Cell())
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

// goFar goes to the place, or beside it. Straight there when the server shows the place, otherwise over the trails.
func goFar(j *bot.Job, cell geom.Cell) {
	defer j.Doing("go far to %v", cell)()
	b, trails := j.Bot, placesOf(j.Bot).trailsOf(j.Bot)
	if b.Grid.IsLoaded(cell.X, cell.Z) && goBeside(j, cell) {
		return
	}
	closed := closedEnds{map[int]bool{}, map[int]bool{}}
	for range mostBroken {
		route := trails.route(b.Body.Position.Cell(), cell, closed)
		if len(route) == 0 {
			routine.Fail(routine.NoPath, "I do not know a way there")
		}
		placesLog.Msg("over %d points and %.0f blocks to %v", len(route), trails.lengthOf(route), cell)
		if !goBeside(j, trails.points[route[0]]) {
			closed.first[route[0]] = true
			continue
		}
		clear(closed.first) // it is somewhere else now
		switch done := followTrail(j, trails, route); {
		case done < len(route)-1:
			trails.forget(route[done], route[done+1])
		case goBeside(j, cell):
			return
		default:
			closed.last[route[done]] = true
		}
	}
	routine.Fail(routine.NoPath, "too much has changed on the way that I know")
}

// followTrail from its first point. It returns the index of the last one that it got to.
func followTrail(j *bot.Job, t *trails, route []int) (done int) {
	for done < len(route)-1 {
		far := min(done+legPoints, len(route)-1)
		for ; far > done+1; far-- {
			if c := t.points[route[far]]; j.Bot.Grid.IsLoaded(c.X, c.Z) {
				break
			}
		}
		switch {
		case far > done+1 && goBeside(j, t.points[route[far]]):
			done = far
		case goBeside(j, t.points[route[done+1]]):
			done++
		default:
			return done
		}
	}
	return done
}

// goBeside is whether it has got there. Blocks may have changed at the place itself.
func goBeside(j *bot.Job, cell geom.Cell) bool {
	b := j.Bot
	j.Until(func() bool { return b.Grid.IsLoaded(cell.X, cell.Z) }, loadingTicks, routine.NoPath, "it is too far")
	goals := cellsAround(&b.Grid.View, cell, aroundPlace)
	if len(goals) == 0 {
		return false
	}
	failed := routine.Try(func() { (&Trip{Goals: goals}).Go(j) })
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

// fetchThings from where the bot has died. It tries once: what has killed it can still be there.
func fetchThings(j *bot.Job) {
	defer j.Doing("fetch my things")()
	b, known := j.Bot, placesOf(j.Bot)
	cell, ok := known.find(b, whereDied)
	if !ok {
		routine.Fail(routine.NotFound, "I have lost nothing here")
	}
	known.forget(whereDied)
	goFar(j, cell)
	tried := map[int]bool{}
	for {
		var next *bot.Entity
		for _, entity := range b.Entities.Near(b.Body.Position, 2*thingsNear) { // the nearest to the bot first
			if _, isItem := entity.Item(); isItem && entity.Name == "item" && !tried[entity.ID] &&
				entity.Position().Distance(cell.Vec()) <= thingsNear {
				next = entity
				break
			}
		}
		if next == nil {
			break
		}
		tried[next.ID] = true
		if failed := routine.Try(func() { pickUp(j, next, nil) }); failed != nil {
			placesLog.Msg("%s", failed.Detail)
		}
	}
	if len(tried) == 0 {
		routine.Fail(routine.NotFound, "my things are not there any more")
	}
	placesLog.Msg("I have been at %d of my things", len(tried))
}

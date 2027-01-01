package skills

import (
	"math"
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/logbook"
)

// Where the bot has died. For some time it wants nothing from there, whatever that is: with what killed it once it died
// 11 times in one cave, 6 of them on its way to the same iron. Each further death there makes the time twice as long.
//
// Everybody who chooses a place to go to asks leavesOut, or perils on another thread. Ways are only more expensive there,
// so the bot always gets out, and home. What is under the open sky above a cave is not in it.

const (
	avoidedFor   = dayTicks      // after the first death
	avoidedMost  = 8 * dayTicks  // after the fourth one
	diedLongAgo  = 16 * dayTicks // such a death does not count any more
	samePeril    = 32            // blocks from a death to what is at the same place; a cave is that large
	costOfPeril  = 2             // blocks of way for a step there, so a way around it can be three times as long
	rightThere   = 8             // blocks; the bot takes what is its own when it is so near to it
	groundAround = 8             // blocks to each side
)

type death struct {
	at   knownPlace
	when int // game time
}

// diedAt: only under the ground that says something about the place. Under the open sky it was the night or somebody who
// came by, and the bot would not get wood any more around the place where it comes back to life.
func (p *places) diedAt(b *bot.Bot, cell geom.Cell) {
	if !isBelowGround(&b.Grid.View, cell) {
		return
	}
	// A new slice, because a search on another thread can have the old one.
	deaths := slices.DeleteFunc(slices.Clone(p.deaths), func(d death) bool { return b.GameTime-d.when >= diedLongAgo })
	p.deaths, p.leftOut = append(deaths, death{knownPlace{b.Dimension.Name, cell}, b.GameTime}), nil
}

// isBelowGround is also so at the bottom of a shaft, where there is only the sky above the bot.
func isBelowGround(view *grid.View, cell geom.Cell) bool {
	return isUnderGround(view, cell) || !slices.ContainsFunc(sidesOfCell[:], func(side geom.Cell) bool {
		return !isUnderGround(view, cell.Offset(groundAround*side.X, 0, groundAround*side.Z))
	})
}

// perils are the places to avoid now, as another thread can use them. The zero value has none.
type perils struct {
	deaths    []death
	dimension string
	now       int
	home      *home
	view      *grid.View
}

// perilsOf the bot, in the world as the view has it. An order of the player goes before them.
func perilsOf(b *bot.Bot, view *grid.View) perils {
	known := placesOf(b)
	if len(known.deaths) == 0 || !isAlone(b) {
		return perils{}
	}
	return perils{known.deaths, b.Dimension.Name, b.GameTime, known.home, view}
}

// around the cell: how many deaths, for how many ticks the bot still does not go there, and how near the nearest was. All
// are 0 when it may go. Its home is never such a place, and nothing that the bot sees under the open sky.
func (p perils) around(cell geom.Cell) (deaths, ticks int, nearest float64) {
	last := 0
	nearest = math.Inf(1)
	for _, d := range p.deaths {
		away := d.at.Cell.Distance(cell)
		if d.at.Dimension != p.dimension || away > samePeril || p.now-d.when >= diedLongAgo {
			continue
		}
		if p.now > 0 && d.when > p.now { // that was in an older world with the same address
			continue
		}
		if deaths == 0 || d.when > last {
			last = d.when
		}
		deaths++
		nearest = min(nearest, away)
	}
	if deaths == 0 || p.home != nil && p.home.Dimension == p.dimension && p.home.isPartOf(cell) {
		return 0, 0, 0
	}
	if ticks = last + min(avoidedFor<<min(deaths-1, 8), avoidedMost) - p.now; ticks <= 0 || p.isOpen(cell) {
		return 0, 0, 0
	}
	return deaths, ticks, nearest
}

// isOpen is not so for what the server does not show now: that is as the bot has left it, and it cannot look.
func (p perils) isOpen(cell geom.Cell) bool {
	return p.view.IsLoaded(cell.X, cell.Z) && !isBelowGround(p.view, cell)
}

func (p perils) has(cell geom.Cell) bool {
	deaths, _, _ := p.around(cell)
	return deaths > 0
}

// leadsIn is whether the step leads to such a place, or nearer to where the bot has died in it.
func (p perils) leadsIn(from, to geom.Cell) bool {
	deaths, _, after := p.around(to)
	if deaths == 0 {
		return false
	}
	deaths, _, before := p.around(from)
	return deaths == 0 || after < before
}

// leavesOut what is there, because the bot has died around it. Not what it reaches with a few steps.
func (p perils) leavesOut(from, cell geom.Cell) bool {
	return from.Distance(cell) > rightThere && p.has(cell)
}

// priceOf a way is the part of its price that is only for these places.
func (p perils) priceOf(way []geom.Cell) (price float64) {
	for _, cell := range way[min(1, len(way)):] {
		if p.has(cell) {
			price += costOfPeril
		}
	}
	return price
}

// leavesOut also says it.
func leavesOut(b *bot.Bot, what string, cell geom.Cell) bool {
	if !perilsOf(b, &b.Grid.View).leavesOut(feetOf(b), cell) {
		return false
	}
	placesOf(b).sayLeftOut(b, what, cell)
	return true
}

// sayLeftOut once after each death, because the bot asks for the same things all the time.
func (p *places) sayLeftOut(b *bot.Bot, what string, cell geom.Cell) {
	if p.leftOut[what] {
		return
	}
	if p.leftOut == nil {
		p.leftOut = map[string]bool{}
	}
	p.leftOut[what] = true
	deaths, ticks, _ := perilsOf(b, &b.Grid.View).around(cell)
	placesLog.Msg("I leave out %s: I have died around %v, deaths: %d, for %d s more", what, cell, deaths, ticks/20)
	logbook.Debug("left_out").Text("what", what).Cell("cell", cell).Int("deaths", deaths).Int("for_ticks", ticks).End()
}

// isLeftOut is whether the bot does not go for what is under way there.
func (s *started) isLeftOut(b *bot.Bot) bool { return leavesOut(b, "fetch "+s.String(), s.cell) }

// isLeftOut is not so for the first try after the first death there: its things are what a death costs.
func (l *loss) isLeftOut(b *bot.Bot) bool {
	deaths, _, _ := perilsOf(b, &b.Grid.View).around(l.at.Cell)
	return (deaths > 1 || l.tries > 0) && leavesOut(b, "my things at "+l.at.Cell.String(), l.at.Cell)
}

// wasSeenAt is the cell where the bot has seen it last.
func wasSeenAt(e *bot.Entity) geom.Cell {
	at, _ := e.LastSeen()
	return at.Cell()
}

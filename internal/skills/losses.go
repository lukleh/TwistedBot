package skills

import (
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// What the bot has lost when it died. Things on the ground are gone after five minutes, but only the time counts in which
// somebody is near enough for the server to have the place loaded. So the bot goes at once, or not at all.

const (
	lostFor     = 6000 // ticks that things lie on the ground
	lossTries   = 2    // what has killed it can still be there
	mostOfLoss  = 5    // deaths that it knows
	thingsNear  = 10   // blocks; the server throws them up to 7 far on level ground
	ticksToLoss = 7    // for a block of the way, which is not straight
)

// loss is what lies at one place.
type loss struct {
	at     knownPlace
	loaded int // ticks that the bot has seen the place since then
	tries  int
}

func (p *places) lose(b *bot.Bot, cell geom.Cell) {
	p.losses = append(p.losses, &loss{at: knownPlace{b.Dimension.Name, cell}})
	p.losses = p.losses[max(0, len(p.losses)-mostOfLoss):]
}

// isWorthFetching is whether it has more than earth, stones and planks, which are everywhere.
func isWorthFetching(b *bot.Bot) bool {
	for name := range b.Inventory.Counts() {
		if !isEarthOrStone(name) && !isBuildingMaterial(name) {
			return true
		}
	}
	return false
}

func (p *places) countLosses(b *bot.Bot, ticks int) {
	for _, l := range p.losses {
		if l.at.Dimension == b.Dimension.Name && b.Grid.IsLoaded(l.at.Cell.X, l.at.Cell.Z) {
			l.loaded += ticks
		}
	}
}

// lossToFetch is the last one that it can get to in time. It forgets the others.
func (p *places) lossToFetch(b *bot.Bot) *loss {
	p.losses = slices.DeleteFunc(p.losses, func(l *loss) bool {
		if l.at.Dimension != b.Dimension.Name {
			return false
		}
		way := int(middle(l.at.Cell).Distance(b.Body.Position) * ticksToLoss)
		isLate := l.tries >= lossTries || l.loaded+way > lostFor
		if isLate {
			placesLog.Msg("I give up my things at %v", l.at.Cell)
		}
		return isLate
	})
	for _, l := range slices.Backward(p.losses) {
		if l.at.Dimension == b.Dimension.Name {
			return l
		}
	}
	return nil
}

// fetchThings from where the bot has died, when it can be there in time.
func fetchThings(j *bot.Job) {
	b, known := j.Bot, placesOf(j.Bot)
	lost := known.lossToFetch(b)
	if lost == nil {
		return
	}
	defer j.Doing("fetch my things")()
	lost.tries++
	goFar(j, lost.at.Cell)
	tried := map[int]bool{}
	for {
		var next *bot.Entity
		for _, entity := range b.Entities.Near(b.Body.Position, 2*thingsNear) { // the nearest to the bot first
			if _, isItem := entity.Item(); isItem && entity.Name == "item" && !tried[entity.ID] &&
				entity.Position().Distance(lost.at.Cell.Vec()) <= thingsNear {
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
	known.losses = slices.DeleteFunc(known.losses, func(l *loss) bool { return l == lost })
	if len(tried) == 0 {
		routine.Fail(routine.NotFound, "my things are not there any more")
	}
	placesLog.Msg("I have been at %d of my things", len(tried))
}

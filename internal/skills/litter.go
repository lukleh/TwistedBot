package skills

import (
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
)

// What the bot has thrown away on purpose lies on the ground, and the server gives it back to whoever comes within a
// block. So the bot walks around it, and does not go for it, until it is gone.

const (
	litterTicks  = 6000 // after which the server takes away what lies on the ground (ItemEntity.tick)
	litterNear   = 2.0  // blocks; it does not land just where the bot expects it
	litterWide   = 0.8  // blocks to each side; the stacks do not lie in one place, and the bot cuts corners
	costOfLitter = 60.0 // ticks for each step; rather a way around, but never no way at all
)

type litter struct{ all []litterAt }

type litterAt struct {
	dimension string
	at        geom.Vec
	until     int // tick
}

func litterOf(b *bot.Bot) *litter { return bot.State[litter](b) }

func (l *litter) add(b *bot.Bot, at geom.Vec) {
	l.all = append(l.here(b), litterAt{b.Dimension.Name, at, b.Ticks + litterTicks})
}

// here is what still lies in this dimension.
func (l *litter) here(b *bot.Bot) []litterAt {
	l.all = slices.DeleteFunc(l.all, func(one litterAt) bool { return one.until <= b.Ticks || one.dimension != b.Dimension.Name })
	return l.all
}

// isLitter is whether something at that place is what the bot has thrown there.
func isLitter(b *bot.Bot, at geom.Vec) bool {
	return slices.ContainsFunc(litterOf(b).here(b), func(one litterAt) bool { return one.at.Distance(at) <= litterNear })
}

// cellsOfLitter are those where the bot would take it up again.
func cellsOfLitter(b *bot.Bot, view *grid.View) map[geom.Cell]bool {
	cells := map[geom.Cell]bool{}
	for _, one := range litterOf(b).here(b) {
		for _, side := range []geom.Vec{{X: 1, Z: 1}, {X: 1, Z: -1}, {X: -1, Z: 1}, {X: -1, Z: -1}} {
			for _, cell := range cellsToPickUpFrom(view, one.at.Offset(litterWide*side.X, 0, litterWide*side.Z)) {
				cells[cell] = true
			}
		}
	}
	return cells
}

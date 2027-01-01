package skills

import (
	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Good ways. Where the bot will walk again it makes the way easy to walk, and does not wait until it has walked there often:
// what a way is for says how often it will go there.
//
// One more block of room over the lower cell of a step: with 3 the head of who runs down hits the edge before it, with 4 the
// bot flies over some of the steps, see running.go. 16 steps down then take 69 ticks and not 137, and up 155 and not 147: a
// jump that hits the ceiling is over sooner.

const (
	walksNearHome  = 30 // that are still to come, on a way around its home: to the mine, the chest and the furnace
	walksElsewhere = 10 // to a mine far away, or while it has no home yet: it may soon go to another one

	savedByRoom = (137.0 - 69 + 147 - 155) / 2 / 16 // ticks on each walk
	roomToRun   = 3                                 // blocks above the feet on the lower cell, the one that has to go
)

// walksToCome over that place, both directions together, when it is on a way that the bot knows that it will go again. In an
// order it may be the way of a player, and the bot does not stop to build.
func walksToCome(b *bot.Bot, at geom.Cell) float64 {
	mine := placesOf(b).home
	switch {
	case !isAlone(b):
		return 0
	case mine != nil && mine.Dimension == b.Dimension.Name && at.Distance(mine.Entrance) <= nearHome:
		return walksNearHome
	}
	return walksElsewhere
}

// paysRoom over the lower cell of a step, for the walks to come.
func paysRoom(b *bot.Bot, s *soil, low geom.Cell) bool {
	state := s.At(low.Offset(0, roomToRun, 0))
	return state.IsFull && walksToCome(b, low)*savedByRoom > ticksOnGround(b, state)+ticksAround && mayDigRoom(b, s, low)
}

// mayDigRoom only where a roof stays over it, so that the mine is as closed as before and nobody walks on the block.
func mayDigRoom(b *bot.Bot, s *soil, low geom.Cell) bool {
	cell := low.Offset(0, roomToRun, 0)
	roof := s.At(cell.Offset(0, 1, 0))
	return s.At(cell).IsFull && (roof.IsFull || roof == blocks.Unseen) && isDroppedWith(b, s.At(cell)) && s.mayClear(cell) &&
		isUnderGround(s.View, low)
}

// digRoomToRun over the lower cell of a step, from the higher one. Without it the way is as it was, so it is no failure when
// the bot does not see the block from there.
func digRoomToRun(j *bot.Job, low geom.Cell) {
	b, cell := j.Bot, low.Offset(0, roomToRun, 0)
	_, point, ok := aimAt(&b.Grid.View, b.Body.Eyes(), cell, nil)
	if !ok {
		return
	}
	dig(j, cell, point, func() bool { return mayDigRoom(b, soilOf(b, &b.Grid.View, "cobblestone"), low) })
	if why := shutsOutWhatFlows(j, cell); why != "" {
		routine.Fail(routine.Blocked, "%s", why)
	}
}

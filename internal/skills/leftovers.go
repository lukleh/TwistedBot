package skills

import (
	"context"
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// What still lies around when the bot has enough, and what lies up on leaves. The bot is there already, so it takes it
// along when that is quicker than to get the same again another time.

const (
	ticksForDiamond = 1200
	ticksToComeBack = 200 // to such a place, another time; it is also why a little more than equal is fine
	ticksForLeaf    = 15  // with the hand, and until what lay on it has fallen
)

// worthOfDrop: so many of the item is about how many ticks the bot needs to get them again. Zero for what it does not miss.
func worthOfDrop(b *bot.Bot, item string, count int) float64 {
	each := 0
	switch {
	case slices.Contains(logNames, item):
		each = ticksForLog
	case item == "diamond":
		each = ticksForDiamond
	case slices.Contains(stones, item):
		if (wanted{isItem: func(s protocol.Stack) bool { return slices.Contains(stones, s.Name()) }}).held(b) < stockOfStone {
			each = ticksOfMining("cobblestone")
		}
	case isCaught(item):
		each = ticksForAnimal
	default:
		each = ticksOfMining(item)
	}
	return float64(each * count)
}

func ticksOfMining(item string) int {
	for _, m := range miningTimes {
		if m.item == item {
			return m.ticks
		}
	}
	return 0
}

// mostTicksFor is how long the bot may take to fetch it, with the way back.
func mostTicksFor(b *bot.Bot, stack protocol.Stack) float64 {
	worth := worthOfDrop(b, stack.Name(), stack.Count)
	if worth == 0 {
		return 0
	}
	return worth + ticksToComeBack
}

// takeLeftovers that lie near and are worth it, the nearest first. What does not work is left there.
func takeLeftovers(j *bot.Job, from source) {
	b := j.Bot
	defer j.Doing("take along what lies here")()
	for {
		next := slices.IndexFunc(b.Entities.Near(b.Body.Position, nearDrops), func(e *bot.Entity) bool {
			stack, ok := e.Item()
			if !ok || e.Name != "item" || isLitter(b, e.Position()) || !hasRoomFor(b, stack.Item, nil) {
				return false
			}
			is, _ := isGivenUp(b, e)
			return !is && worthOfDrop(b, stack.Name(), stack.Count) > 0
		})
		if next < 0 {
			return
		}
		drop := b.Entities.Near(b.Body.Position, nearDrops)[next]
		failed := routine.Try(func() {
			stack, _ := drop.Item()
			if cells := cellsToPickUpFrom(&b.Grid.View, drop.Position()); len(cells) > 0 {
				way := Search(j, path.Query{Start: lands(j), Goals: cells, Return: path.ByAnyWay, MaxCells: cellsNear})
				if way.Outcome == path.GaveUp || 2*ticksForBlock*way.Cost > mostTicksFor(b, stack) {
					routine.Fail(routine.NoPath, "%v lies too far away for what it is worth", stack)
				}
			}
			from.pickUp(j, drop)
		})
		if failed != nil {
			giveUpDrop(b, drop, failed)
			if failed.Reason == routine.Danger {
				panic(failed)
			}
			collectingLog.Msg("I leave it there: %s", failed.Detail)
		}
	}
}

// breakLeafUnder what lies on leaves, so that it falls down. False when it lies on something else, when the bot does not
// get to where it reaches them, or when that takes longer than it may.
func breakLeafUnder(j *bot.Job, drop *bot.Entity, mostTicks float64) bool {
	b := j.Bot
	leaf := drop.Position().Offset(0, -0.1, 0).Cell()
	if !isAlone(b) || !isGrownLeaf(b.Grid.At(leaf)) {
		return false
	}
	s, view := saw{map[geom.Cell]bool{}, hangingAround(b)}, b.Grid.Freeze()
	places := routine.Compute(j.Routine, func(ctx context.Context) []geom.Cell {
		places, _ := s.places(ctx, view, []geom.Cell{leaf}, nil)
		return places
	}).Result()
	if len(places) == 0 {
		return false
	}
	way := Search(j, path.Query{Start: lands(j), Goals: places, Return: path.ByAnyWay, MaxCells: cellsNear})
	if way.Outcome != path.Found || 2*ticksForBlock*way.Cost+ticksForLeaf > mostTicks {
		return false
	}
	(&Trip{Goals: places, Return: path.ByAnyWay}).Go(j)
	standStill(j)
	for range mostBefore + 1 { // with the leaves before it
		stands := standsOn(b)
		if !stands.found || !isGrownLeaf(b.Grid.At(leaf)) {
			break
		}
		hit, point, ok := s.aim(&b.Grid.View, b.Body.Eyes(), stands.cell, leaf)
		if !ok {
			return false
		}
		dig(j, hit.Cell, point, func() bool {
			stands := standsOn(b)
			return stands.found && hit.Cell != stands.cell.Offset(0, -1, 0) && isGrownLeaf(b.Grid.At(hit.Cell)) && !holdsSomething(b, hit.Cell)
		})
	}
	return !isGrownLeaf(b.Grid.At(leaf))
}

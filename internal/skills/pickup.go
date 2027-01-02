package skills

import (
	"cmp"
	"math"
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/routine"
)

const (
	mostPickUpTicks = 60  // things cannot be picked up at once
	mostSilence     = 25  // ticks in which the server says where something that falls is, at the latest
	mostChaseTicks  = 600 // for something that does not stop moving, such as in a stream
	movedAway       = 0.2 // blocks; what lies in water moves a little all the time
	looksFrom       = 3   // blocks: from so near it sees where the thing lies
	placesToSee     = 4
)

// pickUp goes near enough, and again when it turns out that the thing is elsewhere. Done when it is not there any more,
// whoever has it. What lies on leaves falls down when they are broken. Choose can leave out some of the cells to go to, or is nil.
//
// The server says only about once a second where something flies, so the last known place can be far from it.
func pickUp(j *bot.Job, drop *bot.Entity, choose func([]geom.Cell) []geom.Cell) {
	b := j.Bot
	stack, _ := drop.Item()
	defer j.Doing("pick up %v", stack)()
	began, place, waited := b.Ticks, drop.Position(), 0
	var cells, goals []geom.Cell
	isChosen, hasPath, isThere, hasLooked := false, true, false, false
	isGone := func() bool { return b.Entities.Get(drop.ID) != drop }
	for !isGone() {
		if drop.Position().Distance(place) > movedAway {
			place, waited = drop.Position(), 0
		}
		if now := cellsToPickUpFrom(&b.Grid.View, drop.Position()); !isChosen || !slices.Equal(now, cells) {
			isChosen, cells, goals, hasPath, isThere = true, now, now, true, false
			if choose != nil {
				goals = choose(now)
			}
		}
		here, canWait := standsOn(b), len(goals) > 0 && hasPath
		switch {
		case b.Ticks > began+mostChaseTicks:
			routine.Fail(routine.Refused, "%v does not stop moving", stack)
		case canWait && !(isThere && here.found && slices.Contains(goals, here.cell)):
			isThere = true // in the middle of the cell, beside it can be too far
			failed := routine.Try(func() { (&Trip{Goals: goals, Return: path.ByAnyWay, IsOver: isGone}).Go(j) })
			if failed != nil && failed.Reason != routine.NoPath {
				panic(failed)
			}
			hasPath = failed == nil
		case !canWait && waited >= mostSilence && !hasLooked && !knowsPlace(&b.Grid.View, place.Cell()):
			hasLooked, waited = true, 0
			goesToSee(j, place, choose)
		case !canWait && waited >= mostSilence:
			if stack, _ := drop.Item(); breakLeafUnder(j, drop, mostTicksFor(b, stack)-float64(b.Ticks-began)) {
				waited = 0
				continue
			}
			routine.Fail(routine.NoPath, "cannot get to %v", stack)
		case waited >= mostPickUpTicks:
			routine.Fail(routine.Refused, "cannot pick up %v", stack)
		default:
			done := j.WaitingFor(mostPickUpTicks, "%v to get to the bot, or to say where it is", stack)
			j.Tick()
			done()
			waited++
		}
	}
}

// knowsPlace is whether the bot has seen all that it takes to stand there: over a rock it can see the air and not the floor.
func knowsPlace(view *grid.View, cell geom.Cell) bool {
	return view.At(cell.Offset(0, -1, 0)).IsKnown() && view.At(cell).IsKnown() && view.At(cell.Offset(0, 1, 0)).IsKnown()
}

// goesToSee where something has fallen, behind a rock for example: to the nearest place to it that the bot knows. There it sees whether
// there is a way on. Once a diamond lay two blocks from it, behind the ore that it had just dug, and it went away without it.
func goesToSee(j *bot.Job, position geom.Vec, choose func([]geom.Cell) []geom.Cell) {
	b := j.Bot
	space, cells := path.NewSpace(&b.Grid.View), []geom.Cell{}
	away := func(cell geom.Cell) float64 { return middle(cell).Distance(position) }
	for x := -looksFrom; x <= looksFrom; x++ {
		for y := -looksFrom; y <= looksFrom; y++ {
			for z := -looksFrom; z <= looksFrom; z++ {
				cell := position.Cell().Offset(x, y, z)
				if space.At(cell).CanStand && away(cell) < away(feetOf(b)) {
					cells = append(cells, cell)
				}
			}
		}
	}
	slices.SortFunc(cells, func(a, b geom.Cell) int { return cmp.Compare(away(a), away(b)) })
	for _, cell := range cells[:min(len(cells), placesToSee)] {
		goals := []geom.Cell{cell}
		if choose != nil {
			goals = choose(goals)
		}
		if len(goals) == 0 {
			continue
		}
		failed := routine.Try(func() { (&Trip{Goals: goals, Return: path.ByAnyWay}).Go(j) })
		if failed == nil {
			return
		} else if failed.Reason != routine.NoPath {
			panic(failed)
		}
	}
}

// cellsToPickUpFrom: a player gets what is one block from its sides, half a block under the feet or above the head.
func cellsToPickUpFrom(view *grid.View, position geom.Vec) (cells []geom.Cell) {
	space, cell := path.NewSpace(view), position.Cell()
	for x := -1; x <= 1; x++ {
		for y := -2; y <= 1; y++ {
			for z := -1; z <= 1; z++ {
				place := space.At(cell.Offset(x, y, z))
				at := place.Middle()
				side, height := max(math.Abs(at.X-position.X), math.Abs(at.Z-position.Z)), position.Y-place.FloorY
				if place.CanStand && side < 1.2 && height > -0.4 && height < 2.2 {
					cells = append(cells, place.Cell)
				}
			}
		}
	}
	return cells
}

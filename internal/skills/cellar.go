package skills

import (
	"slices"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Down through the floor of its hut. In there the bot has only its hands, but a few blocks deeper the night changes nothing
// any more. So when it could work there it digs down, and the hut stays above as a lid. In the morning it comes up beside
// it and takes it along.

const (
	mostDown    = 6 // blocks that it digs down at once
	besideHatch = 2 // blocks around the hut, where it comes up
)

// goesUnderGround when it is not there yet, from its closed hut. It returns whether the bot is there.
func goesUnderGround(j *bot.Job) bool {
	b, h := j.Bot, housingOf(j.Bot)
	isThere := func() bool { return isUnderGround(&b.Grid.View, feetOf(b)) }
	if !h.isClosedIn(b) {
		return isThere()
	}
	defer j.Doing("dig down from my hut")()
	hasDug := false
	failed := routine.Try(func() {
		for range mostDown {
			here, ground := lands(j), soilOf(b, &b.Grid.View, "")
			if ground.isDeepEnough(here) {
				return
			}
			if no := ground.whyNotDeeper(here); !no.isAllowed() {
				shelterLog.Msg("I do not dig down from %v, because of %s at %v: %v", here, ground.At(no.at).Name, no.at, no)
				return
			}
			floor := here.Offset(0, -1, 0)
			h.hut.plan = h.hut.plan.deeper(floor) // it is closed all the time
			digFromHere(j, floor, func() bool { return ground.whyNotDown(floor).isAllowed() })
			hasDug = true
			land(j)
		}
	})
	if failed != nil {
		shelterLog.Msg("I do not get down from my hut: %s", failed.Detail)
	}
	if hasDug && isThere() {
		shelterLog.Msg("under the ground at %v, my hut is the lid", feetOf(b))
		if h.lid == nil {
			h.lid, h.hut = h.hut, nil
		} else { // it was closed in again on the way down
			h.forgetHut()
		}
	}
	return isThere()
}

// deeper is the same building with a cell more in its floor.
func (p *blueprint) deeper(floor geom.Cell) *blueprint {
	out := *p
	out.inside = append(slices.Clone(p.inside), floor)
	out.parts = slices.DeleteFunc(slices.Clone(p.parts), func(p part) bool { return p.cell == floor })
	return &out
}

// isDeepEnough to work there: under the ground, and a step beside the cell touches nothing that somebody has built, such
// as the walls of the hut above.
func (s *soil) isDeepEnough(cell geom.Cell) bool {
	return isUnderGround(s.View, cell) && !slices.ContainsFunc(sidesOfCell[:], func(side geom.Cell) bool {
		return !s.isByNature(s.At(cell.Add(side).Offset(0, 2, 0)))
	})
}

// whyNotDown is why the bot must not dig away the block on which it stands. It comes down on the one below.
func (s *soil) whyNotDown(floor geom.Cell) noDig {
	if no := s.whyNoFloor(floor.Offset(0, -1, 0)); !no.isAllowed() {
		return no
	}
	return s.whyNotClear(floor)
}

// whyNotDeeper is why it is no use to begin: something that it sees already would stop the bot before it is under the
// ground. Behind what it does not see it looks when it is there.
func (s *soil) whyNotDeeper(from geom.Cell) noDig {
	here := from
	for range mostDown {
		floor := here.Offset(0, -1, 0)
		if here != from && (s.At(floor) == blocks.Unseen || s.isDeepEnough(here)) {
			return noDig{}
		}
		if no := s.whyNotDown(floor); !no.isAllowed() {
			if here != from && isUnderGround(s.View, here) { // there it can use its table
				return noDig{}
			}
			return no
		}
		s, here = s.in(s.without(floor)), floor
	}
	if isUnderGround(s.View, here) {
		return noDig{}
	}
	return noDig{why: "it would not be under the ground there", at: here}
}

// comeOut from under the hut, and take that along. When it does not get there, the hut stays, and the bot gets out as
// from any other closed place.
func comeOut(j *bot.Job) {
	b, h := j.Bot, housingOf(j.Bot)
	defer j.Doing("come out from under my hut")()
	lid := h.lid
	h.lid, h.hut = nil, lid // from here on it is a hut like any other
	defer h.use()()
	isBelow := func(cell geom.Cell) bool { return isUnderGround(&b.Grid.View, cell) }
	around := func(cell geom.Cell, isBad func(geom.Cell) bool) []geom.Cell {
		return slices.DeleteFunc(cellsAround(&b.Grid.View, cell, besideHatch), isBad)
	}
	top, bottom := lid.plan.inside[0], lid.plan.inside[len(lid.plan.inside)-1]
	failed := routine.Try(func() {
		if isBelow(feetOf(b)) { // back to where it has come down; the floor there can be gone, and the trip can also dig a way out
			if failed := routine.Try(func() {
				(&Trip{Goals: around(bottom, func(c geom.Cell) bool { return !isBelow(c) })}).Go(j)
			}); failed != nil {
				shelterLog.Msg("not back to %v: %s", bottom, failed.Detail)
			}
		}
		if isBelow(feetOf(b)) {
			getOutBy(j, path.Query{Goals: around(top, func(c geom.Cell) bool { return isBelow(c) || lid.plan.isInterior(c) })})
		}
		if isBelow(feetOf(b)) { // with an order it does not dig so
			digOut(j)
		}
		openHut(j)
	})
	if failed != nil {
		shelterLog.Msg("I leave my hut: %s", failed.Detail)
		if h.hut == lid {
			h.forgetHut()
		}
	}
}

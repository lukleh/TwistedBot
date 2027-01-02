package skills

import (
	"context"
	"math"
	"slices"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Down through the floor of its hut. In there the bot has only its hands, but a few blocks deeper the night changes nothing
// any more. So when it could work there it digs down, and the hut stays above as a lid. In the morning it comes up beside
// it and takes it along.

const (
	mostDown    = 6 // blocks that it digs down at once
	besideHatch = 2 // blocks around the hut, where it comes up
	downBelow   = 3 // blocks that it has to go down on flat ground
)

// hutToDigDown is a hut at a place from which the bot can dig down, when there is one. Beside a house it cannot, and there a
// hut takes the fewest blocks.
func hutToDigDown(b *bot.Bot) design {
	d, ground, bad := hutDesign, soilOf(b, &b.Grid.View, ""), housingOf(b).badGround
	d.whyBad = func(view *grid.View, plan *blueprint) noDig {
		cell, walls := plan.inside[0], map[geom.Cell]*blocks.State{}
		if bad != nil && bad.Distance(cell) <= besideHatch {
			return noDig{why: "it has looked there", at: *bad}
		}
		for _, part := range plan.parts {
			if !view.At(part.cell).IsFull {
				walls[part.cell] = part.of.state(part.facing, false)
			}
		}
		return ground.in(view.With(walls)).whyNotDeeper(cell)
	}
	return d
}

// canWorkBelow is whether there is something to do under the ground, and a place near from which the bot can get there.
func canWorkBelow(j *bot.Job) bool {
	b := j.Bot
	if amountOf(b, hutStuff) < blocksForHut || !hasWork(j, func(f *facts) {
		f.hasLid, f.isShutIn, f.isInHome, f.isInMine = true, false, false, true
	}) {
		return false
	}
	what := hutToDigDown(b)
	sites := findSites(j, what, 1)
	return len(sites) > 0 && what.whyBad(&b.Grid.View, sites[0]).isAllowed()
}

// goesUnderGround when it is not there yet, from its closed hut. It returns whether the bot is there. Its hut is a roof only
// as long as it stands, so that counts only when it stays as the lid.
func goesUnderGround(j *bot.Job) bool {
	b, h := j.Bot, housingOf(j.Bot)
	isBad := h.badGround != nil && h.badGround.Distance(feetOf(b)) <= besideHatch
	if isThere := isUnderGround(h.withoutHut(b), feetOf(b)); isThere || !h.isClosedIn(b) || isBad {
		return isThere
	}
	defer j.Doing("dig down from my hut")()
	top, hasDug := h.hut.plan.inside[0], false
	failed := routine.Try(func() {
		for range mostDown {
			here, ground := lands(j), soilOf(b, &b.Grid.View, "")
			if hasDug && ground.isDeepEnough(here) {
				return
			}
			no := ground.whyNotDeeper(here)
			if no.isAllowed() && !comesUpAgain(j, top) {
				no = noDig{why: "it would not get out again", at: here}
			}
			if !no.isAllowed() {
				shelterLog.Msg("I do not dig down from %v, because of %s at %v: %v", here, ground.At(no.at).Name, no.at, no)
				return
			}
			if here.Y+1 < top.Y { // its head is below the walls
				if !h.digsStair(j, here) {
					return
				}
			} else {
				if here != top && !h.looksDeeper(j, here) {
					return
				}
				h.digsFloor(j, here)
			}
			hasDug = true
		}
	})
	if failed != nil {
		shelterLog.Msg("I do not get down from my hut: %s", failed.Detail)
	}
	isThere := hasDug && isUnderGround(&b.Grid.View, feetOf(b))
	if isThere {
		shelterLog.Msg("under the ground at %v, my hut is the lid", feetOf(b))
		if h.lid == nil {
			h.lid, h.hut = h.hut, nil
		} else { // it was closed in again on the way down
			h.forgetHut()
		}
	}
	return isThere
}

// withoutHut is the world as it is when the bot has taken its hut away.
func (h *housing) withoutHut(b *bot.Bot) *grid.View {
	gone := map[geom.Cell]*blocks.State{}
	if h.hut != nil {
		for _, own := range h.hut.blocks {
			gone[own.cell] = blocks.Air
		}
	}
	return b.Grid.With(gone)
}

// digsFloor away on which the bot stands. It does not see what is below that. Only the first two blocks go like this: as long
// as the walls of the hut are beside its head it cannot step aside.
func (h *housing) digsFloor(j *bot.Job, here geom.Cell) {
	floor := here.Offset(0, -1, 0)
	h.hut.plan = h.hut.plan.deeper(floor) // it is closed all the time
	digFromHere(j, floor, func() bool { return soilOf(j.Bot, &j.Bot.Grid.View, "").whyNotDown(floor).isAllowed() })
	land(j)
}

// looksDeeper digs a hole beside the bot, as deep as its floor. There it sees what is under that, such as a cave or lava. It
// returns whether the bot can go down.
func (h *housing) looksDeeper(j *bot.Job, here geom.Cell) bool {
	b := j.Bot
	var last noDig
sides:
	for _, side := range stairDirections {
		hole := here.Add(side).Offset(0, -1, 0)
		for _, cell := range []geom.Cell{hole.Offset(0, 1, 0), hole} { // it sees the second one when the first has gone
			whyNot := func() noDig { return h.soilBelow(b).whyNotClear(cell) }
			if last = whyNot(); !last.isAllowed() {
				continue sides
			}
			h.hut.plan = h.hut.plan.deeper(hole)
			digFromHere(j, cell, func() bool { return whyNot().isAllowed() })
		}
		return h.hasFloor(b, hole)
	}
	shelterLog.Msg("I cannot look deeper from %v, because of %s at %v: %v", here, b.Grid.At(last.at).Name, last.at, last)
	return false
}

// digsStair one block down, where the bot sees the floor before it steps on it. It returns whether the bot is there.
func (h *housing) digsStair(j *bot.Job, here geom.Cell) bool {
	b, last := j.Bot, noDig{}
	for _, side := range stairDirections {
		step := digStep{here, here.Add(side).Offset(0, -1, 0)}
		dug, no := h.soilBelow(b).toDig(step)
		if last = no; !no.isAllowed() {
			continue
		}
		h.hut.plan = h.hut.plan.deeper(step.to.Offset(0, 1, 0)).deeper(step.to)
		for _, cell := range dug {
			digFromHere(j, cell, func() bool { return h.soilBelow(b).whyNotClear(cell).isAllowed() })
		}
		if !h.hasFloor(b, step.to) {
			return false
		}
		(&Trip{Goals: []geom.Cell{step.to}}).Go(j)
		return true
	}
	shelterLog.Msg("I go no deeper from %v, because of %s at %v: %v", here, b.Grid.At(last.at).Name, last.at, last)
	return false
}

// hasFloor is whether the bot sees a good one there. When not, it does not dig near there any more.
func (h *housing) hasFloor(b *bot.Bot, cell geom.Cell) bool {
	ground, under := h.soilBelow(b), cell.Offset(0, -1, 0)
	no := ground.whyNoFloor(under)
	if no.isAllowed() && ground.At(under) == blocks.Unseen {
		no = noDig{why: "the bot does not see it", at: under}
	}
	if no.isAllowed() {
		no = ground.whyUnsafe(cell)
	}
	if !no.isAllowed() {
		h.badGround = &cell
		shelterLog.Msg("I go no deeper, because of %s at %v: %v", ground.At(no.at).Name, no.at, no)
	}
	return no.isAllowed()
}

// soilBelow the hut, whose blocks count as stone: the bot may dig right beside them.
func (h *housing) soilBelow(b *bot.Bot) *soil {
	instead := map[geom.Cell]*blocks.State{}
	for _, own := range h.hut.blocks {
		instead[own.cell] = stone
	}
	return soilOf(b, b.Grid.With(instead), "")
}

// comesUpAgain is whether the bot would find a way out from under its hut, by the search that it uses for that in the
// morning. Sand on the ground around can forbid it to dig there.
func comesUpAgain(j *bot.Job, top geom.Cell) bool {
	b, h := j.Bot, housingOf(j.Bot)
	trade := tradeOf(b)
	query := path.Query{Goals: besideHut(b, h.hut.plan), Hands: handsOf(b, trade), For: "to come up again"}
	bottom := lands(j)
	var shaft []geom.Cell
	for bottom.Y > top.Y-downBelow {
		bottom.Y--
		shaft = append(shaft, bottom)
	}
	query.Start = bottom
	view := soilOf(b, b.Grid.Freeze(), "").without(shaft...)
	return routine.Compute(j.Routine, func(ctx context.Context) path.Result {
		return path.Find(ctx, view, query)
	}).Result().Outcome == path.Found
}

// besideHut are the cells in the open where the bot comes up.
func besideHut(b *bot.Bot, plan *blueprint) []geom.Cell {
	return slices.DeleteFunc(cellsAround(&b.Grid.View, plan.inside[0], besideHatch), func(c geom.Cell) bool {
		return isUnderGround(&b.Grid.View, c) || plan.isInterior(c)
	})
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

// comeOut from under the hut, and take that along when nobody waits for the bot. For an order the hut stays: it is not in the
// way, and to take it takes half a minute. The bot has dug itself in there, so it also digs itself out when it has an order.
// When it does not get there, the hut stays too.
func comeOut(j *bot.Job) {
	b, h := j.Bot, housingOf(j.Bot)
	defer j.Doing("come out from under my hut")()
	lid := h.lid
	h.lid, h.hut = nil, lid // from here on it is a hut like any other
	defer h.use()()
	isBelow := func(cell geom.Cell) bool { return isUnderGround(&b.Grid.View, cell) }
	bottom := lid.plan.inside[len(lid.plan.inside)-1]
	failed := routine.Try(func() {
		if isBelow(feetOf(b)) { // back to where it has come down; the floor there can be gone, and the trip can also dig a way out
			if failed := routine.Try(func() {
				goals := cellsAround(&b.Grid.View, bottom, besideHatch)
				(&Trip{Goals: slices.DeleteFunc(goals, func(c geom.Cell) bool { return !isBelow(c) })}).Go(j)
			}); failed != nil {
				shelterLog.Msg("not back to %v: %s", bottom, failed.Detail)
			}
		}
		if isBelow(feetOf(b)) {
			*bot.State[caughtAt](b) = caughtAt{} // the trip can have tried it here without digging
			getOutBy(j, path.Query{Goals: besideHut(b, lid.plan)}, priceOfDangers, true, math.Inf(1))
		}
		if isBelow(feetOf(b)) {
			routine.Fail(routine.Blocked, "I do not get up beside it")
		}
		if !isAlone(b) {
			shelterLog.Msg("my hut stays, because of the order")
			h.forgetHut()
			return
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

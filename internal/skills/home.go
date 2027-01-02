package skills

import (
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// The house of the bot. It stays where it is, with a door, light, a crafting table and a furnace, and the bot comes back to
// it to sleep and to make things. The bed comes in when it has one. A house that it could not finish it goes on with later.

var homeLog = logbook.Log("HOME")

const (
	blocksForHome   = 41 // 26 in the walls, 12 in the roof and some that hold the roof or are a part of the ground
	torchesInHome   = 3
	ticksForPart    = 20
	homeAttempts    = 4    // when a danger comes
	ticksPerBlock   = 7    // on the way, which is not straight
	mostTicksHome   = 3000 // farther away it lives as if it had none
	mostTicksBack   = 8000 // about what a new one costs, with its chests, the field and the way to a mine
	mostWayToRepair = 2400 // on the way to its old home, before it builds a new one
	mostWayToOld    = 48   // blocks, to go on with the one that it has begun
	lateForBuilding = 9500 // of the day; it takes about a minute and a half
	seesHome        = 32   // blocks, near enough for one search
	homeName        = "home"
	repairKey       = "repair my home"
	mostRepairs     = 3 // in vain, before it builds a new one
	spareTicks      = 600
)

// homeOf the bot when it is whole, in this dimension and not too far to live there.
func homeOf(b *bot.Bot) (h home, ok bool) {
	mine := placesOf(b).home
	if mine == nil || mine.Dimension != b.Dimension.Name || ticksTo(b, *mine) > mostTicksHome {
		return h, false
	}
	return *mine, placesOf(b).brokenHome(b) == nil && homePlan(*mine).isWhole(&b.Grid.View)
}

// wayBackHome in ticks, when it has a home farther away than homeOf allows and that is worth the way. Otherwise 0.
func wayBackHome(b *bot.Bot) int {
	mine := placesOf(b).home
	if mine == nil || mine.Dimension != b.Dimension.Name || placesOf(b).brokenHome(b) != nil {
		return 0
	}
	if ticks := ticksTo(b, *mine); ticks > mostTicksHome && ticks <= mostTicksBack {
		return int(ticks)
	}
	return 0
}

// brokenHome is what is missing in its home, nil for nothing. From far away the bot does not see it, and then it knows it
// from the last time.
func (p *places) brokenHome(b *bot.Bot) map[geom.Cell]bool {
	if p.home == nil || p.home.Dimension != b.Dimension.Name {
		return nil
	}
	plan, view := homePlan(*p.home), &b.Grid.View
	for _, part := range plan.parts {
		switch {
		case part.isExtra || part.isOutside: // also when it was missing for an older version
			delete(p.broken, part.cell)
		case !view.At(part.cell).IsKnown():
		case part.isThere(view) || plan.isCovered(view, part.cell):
			delete(p.broken, part.cell)
		default:
			if p.broken == nil {
				p.broken = map[geom.Cell]bool{}
			}
			p.broken[part.cell] = true
		}
	}
	if len(p.broken) == 0 {
		return nil
	}
	return p.broken
}

func ticksTo(b *bot.Bot, h home) float64 {
	return h.Entrance.Vec().Distance(b.Body.Position) * ticksPerBlock
}

// goHome into the house, and close the door.
func goHome(j *bot.Job, h home) {
	defer j.Doing("go home")()
	b := j.Bot
	isInside := func() bool {
		here := standsOn(b)
		return here.found && slices.Contains(homePlan(h).inside, here.cell)
	}
	if !isInside() {
		if h.Entrance.Vec().Distance(b.Body.Position) > seesHome {
			goFar(j, h.Entrance)
		}
		if !isInside() {
			standIn(j, h.Entrance)
		}
	}
	if b.Grid.At(h.door()).Property("open") == "true" {
		setOpen(j, h.door(), false)
	}
}

// ---- building it

// BuildHome is an order for buildHome.
func BuildHome() bot.Order {
	return bot.Order{Skill: "build my home", Title: "build my home", Run: buildHome}
}

// buildHome at the best site near, with all that belongs into it. The bot has to have blocksForHome of the material, a
// door, a crafting table, a furnace and torchesInHome torches. A bed comes in when it has one. Where it has stood before, or
// has begun one, only what is missing there.
func buildHome(j *bot.Job) {
	b, h := j.Bot, housingOf(j.Bot)
	if begun := h.unfinished; begun != nil && (begun.dimension != b.Dimension.Name || begun.isTooFar(b, mostWayToOld)) {
		h.forgetUnfinished()
	}
	if h.unfinished == nil {
		if old := placesOf(b).home; old != nil && old.Dimension == b.Dimension.Name {
			if begun := newBuilding(b, homePlan(*old)); begun.isTooFar(b, mostSiteWay) {
				begun.forget()
			} else {
				h.unfinished = begun
			}
		}
	}
	var reason *routine.Failed
	if h.unfinished != nil {
		if reason = tryHome(j, rulesFor(b).forRepair()); reason == nil || reason.Reason == routine.Missing {
			endHome(j, reason)
			return
		}
	}
	for _, site := range findSites(j, homeDesign, buildAttempts) {
		h.unfinished = newBuilding(b, site)
		if reason = tryHome(j, rulesFor(b)); reason == nil || reason.Reason == routine.Missing {
			break
		}
	}
	if reason == nil && h.unfinished == nil {
		routine.Fail(routine.NotFound, "there is no level ground for my home")
	}
	endHome(j, reason)
}

// repairHome goes back to the home that it has had and puts in what is missing, as far as it can. When that does not work
// again and again, the planner builds a new one.
func repairHome(j *bot.Job) {
	b, h, old := j.Bot, housingOf(j.Bot), placesOf(j.Bot).home
	if old == nil {
		routine.Fail(routine.NotFound, "I have no home to repair")
	}
	if ticksTo(b, *old) > seesHome*ticksPerBlock {
		goFar(j, old.Entrance)
	}
	if h.unfinished != nil {
		h.forgetUnfinished()
	}
	h.unfinished = newBuilding(b, homePlan(*old))
	failed := tryHome(j, rulesFor(b).forRepair())
	if failed != nil && h.unfinished != nil {
		h.forgetUnfinished()
	}
	endHome(j, failed)
}

// toRepair is all that is missing in the home that it has had, when that is not too far and at least half of it stands.
func toRepair(b *bot.Bot) (missing plan.Way) {
	old := placesOf(b).home
	if old == nil || old.Dimension != b.Dimension.Name || ticksTo(b, *old) > mostWayToRepair {
		return nil
	}
	parts, broken, count := homePlan(*old).parts, placesOf(b).brokenHome(b), 0
	for _, of := range []*stuff{homeStuff, doorStuff, tableStuff, furnaceStuff} {
		gone := 0
		for _, part := range parts {
			if part.of == of && broken[part.cell] {
				gone++
			}
		}
		if gone > 0 {
			missing = append(missing, plan.Have{Items: of.items, Count: gone})
		}
		count += gone
	}
	if count > len(parts)/2 {
		return nil
	}
	ticks := int(ticksTo(b, *old)) + (count+1)*ticksForPart
	return append(missing, simpleStep(repairKey, ticks, repairHome))
}

// tryHome at the site that is chosen. When it cannot stand there, nothing is left of it. When only something is missing
// it stays, and the bot comes back to it. After a danger it goes on with what is there.
func tryHome(j *bot.Job, rules buildingRules) (failed *routine.Failed) {
	h := housingOf(j.Bot)
	for range homeAttempts {
		interruptions := j.Interruptions
		failed = routine.Try(func() { j.LookAfterItself(); h.unfinished.build(j, rules) })
		if failed == nil || failed.Reason == routine.Missing || j.Interruptions == interruptions {
			break
		}
		homeLog.Msg("on with my home after a danger: %s", failed.Detail)
		j.Tick()
	}
	if failed != nil {
		homeLog.Msg("no home at %v: %s", h.unfinished.plan.inside[0], failed.Detail)
		if failed.Reason != routine.Missing {
			if !rules.fromOutside { // what it has mended stays
				h.unfinished.takeAwayAll(j)
			}
			h.forgetUnfinished()
		}
	}
	return failed
}

func endHome(j *bot.Job, failed *routine.Failed) {
	if failed != nil {
		panic(failed)
	}
	b, h := j.Bot, housingOf(j.Bot)
	plan := h.unfinished.plan
	inside, places := plan.inside, placesOf(b)
	built := home{b.Dimension.Name, inside[0], inside[3].Sub(inside[0])} // the fourth one is the next from the door
	h.forgetUnfinished()
	old := places.home
	named, hasName := places.find(b, homeName)
	if !hasName || old != nil && named == old.Entrance { // not by a player
		places.remember(b, homeName, built.Entrance)
	}
	places.home, places.broken = &built, nil
	for _, cell := range built.furniture() {
		places.hasPlaced(b, cell)
	}
	homeLog.Msg("my home is at %v", built.Entrance)
	for _, p := range plan.parts {
		if p.isOutside && !p.isThere(&b.Grid.View) && itemFor(b, p.of) != "" {
			if failed := routine.Try(func() { place(j, itemFor(b, p.of), p.cell) }); failed != nil {
				homeLog.Msg("%s", failed.Detail)
			}
		}
	}
}

// hasBedIn is whether its bed stands in the home. From far away the bot knows that from the last time.
func hasBedIn(b *bot.Bot, h home) bool {
	if state := b.Grid.At(h.bed()); h.Dimension == b.Dimension.Name && state.IsKnown() {
		return isBed(state.Name)
	}
	t := placesOf(b).things[knownPlace{h.Dimension, h.bed().Add(h.Inwards)}]
	return t != nil && t.kind == aBed
}

// hasPlaceForBed is whether the bot can put one into its home. From far away it takes the place for free.
func hasPlaceForBed(b *bot.Bot, h home) bool {
	replaces, rules := replaceableBlocks(b), (*buildingRules)(nil)
	for _, cell := range []geom.Cell{h.bed(), h.bed().Add(h.Inwards)} {
		state := b.Grid.At(cell)
		if !state.IsKnown() || replaces.isFor(state, "") {
			continue
		}
		if rules == nil {
			repair := rulesFor(b).forRepair()
			rules = &repair
		}
		if _, ok := rules.wants(state); !ok {
			return false
		}
	}
	return true
}

// putBedIn the place that is free for it in its home.
func putBedIn(j *bot.Job) {
	b := j.Bot
	mine, ok := homeOf(b)
	if !ok {
		routine.Fail(routine.NotFound, "I have no home for my bed")
	}
	goHome(j, mine)
	inside := newBuilding(b, homePlan(mine))
	defer inside.forget()
	inside.build(j, rulesFor(b).forRepair())
	if !isBed(b.Grid.At(mine.bed()).Name) {
		routine.Fail(routine.Blocked, "I cannot place my bed at %v", mine.bed())
	}
	placesOf(b).hasPlaced(b, mine.bed().Add(mine.Inwards))
	homeLog.Msg("my bed is in my home, at %v", mine.bed())
}

func (h *housing) forgetUnfinished() {
	h.unfinished.forget()
	h.unfinished = nil
}

func (h *building) isTooFar(b *bot.Bot, most float64) bool {
	return h.plan.inside[0].Vec().Distance(b.Body.Position) > most
}

// isInTimeToRepair is whether what is missing would be there before the evening, with some time for what comes between. A
// few blocks take seconds, and then the bot has its bed again for this night.
func isInTimeToRepair(b *bot.Bot, repair plan.Way) bool {
	now, ok := timeOfDay(b)
	if !ok || isEvening(b) || len(repair) == 0 {
		return false
	}
	step := repair[len(repair)-1].(plan.Step)
	return now >= lightTicks || now+step.Ticks+spareTicks < duskTicks
}

// isTooLateToBuild is whether the home would not be ready before the night.
func isTooLateToBuild(b *bot.Bot) bool {
	now, ok := timeOfDay(b)
	return !ok || isEvening(b) || now > lateForBuilding
}

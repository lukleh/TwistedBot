package skills

import (
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// A hut for the night: blocks around the bot, or around it and its bed. Nothing gets to it there and nothing sees it. In
// the morning, or before it does something else, the bot takes the blocks with it again.

var shelterLog = logbook.Log("SHELTER")

const (
	blocksForRoom = 20 // for a closed room with a bed in it: 16 in the walls, 3 in the roof and one that holds it
	blocksForHut  = 10
	beforeOrders  = -2 // but after every danger, also for the commander
	retryTicks    = 200
	shelterSkill  = "take shelter"
)

// housing is what the bot knows of its buildings, besides its home, which is one of its places.
type housing struct {
	hut        *building  // around it, or what is left of one
	isInUse    bool       // something runs that looks after the hut
	unfinished *building  // the home that it was building
	lid        *building  // the hut from which it has dug down for the night, see cellar.go
	badGround  *geom.Cell // where it has looked for that, and there was a cave or lava below

	// meanwhile is what the bot does while it waits for the morning, closed in. It is called again and again in a hut or
	// room, does one small thing and leaves the bot inside. Nothing by default. When it fails, it is tried again later.
	meanwhile        func(*bot.Job)
	meanwhileRetryAt int

	restedAt  int // tick at which it was in a bed
	placedBed *placedThing
	badBeds   map[geom.Cell]int // until which tick
	light     lightWatch
	shutIn    shutInWatch

	healRetryAt    int
	roomRetryAt    int // in the inventory
	respawnRetryAt int
}

type placedThing struct {
	dimension string
	cell      geom.Cell
}

func housingOf(b *bot.Bot) *housing { return bot.State[housing](b) }

// use the hut until the returned function is called, which happens also when the job is stopped.
func (h *housing) use() (done func()) {
	before := h.isInUse
	h.isInUse = true
	return func() { h.isInUse = before }
}

// TakeShelter for the night, right here. When it is done the bot is closed in.
func TakeShelter() bot.Order {
	return bot.Order{Skill: shelterSkill, Title: shelterSkill, Run: func(j *bot.Job) { takeShelter(j, hutDesign) }}
}

// takeShelter in a building of the design. When a danger has come meanwhile, it looks for a place again where it is then:
// on the way back through the dark others would only drive it away again.
func takeShelter(j *bot.Job, what design) *blueprint {
	b, h := j.Bot, housingOf(j.Bot)
	defer h.use()()
	var reason *routine.Failed
	tried := map[geom.Cell]bool{}
	for len(tried) < buildAttempts {
		j.LookAfterItself()
		interruptions := j.Interruptions
		var plan *blueprint
		for _, site := range findSites(j, what, buildAttempts) {
			if !tried[site.inside[0]] {
				plan = site
				break
			}
		}
		if plan == nil {
			break
		}
		if h.hut != nil && h.hut.isOver(b) {
			h.forgetHut()
		}
		if h.hut == nil {
			h.hut = newBuilding(b, plan)
		} else { // one that did not open is still its own
			h.hut.plan = plan
		}
		failed := routine.Try(func() {
			h.hut.build(j, rulesFor(b))
			standIn(j, plan.inside[0])
		})
		if bed, ok := plan.bed(); ok && isBed(b.Grid.At(bed).Name) {
			h.placedBed = &placedThing{b.Dimension.Name, bed}
		}
		if failed == nil {
			shelterLog.Msg("closed in at %v", plan.inside[0])
			return plan
		}
		shelterLog.Msg("%s", failed.Detail)
		reason = failed
		openHut(j)
		if failed.Reason == routine.Missing {
			break
		}
		if j.Interruptions == interruptions {
			tried[plan.inside[0]] = true
		}
		j.Tick()
	}
	if reason != nil {
		panic(reason)
	}
	routine.Fail(routine.NotFound, "there is no place for my hut")
	return nil
}

// bed is where the foot of the one in the plan is.
func (p *blueprint) bed() (foot geom.Cell, ok bool) {
	for _, part := range p.parts {
		if part.of == bedStuff {
			return part.cell, true
		}
	}
	return foot, false
}

func (h *housing) forgetHut() {
	h.hut.forget()
	h.hut = nil
}

// isClosedIn is whether the bot is in its hut, and sees no opening.
func (h *housing) isClosedIn(b *bot.Bot) bool {
	here := b.Body.Position.Offset(0, geom.Tolerance, 0).Cell()
	return h.hut != nil && h.hut.plan.isInterior(here) && h.hut.plan.isClosed(&b.Grid.View)
}

// ---- opening it again

// isHutWanted is while something runs that looks after it, or the order for which it was built. Otherwise until the
// morning, as long as it is closed; who lives alone goes on with one that is not.
func (h *housing) isHutWanted(b *bot.Bot) bool {
	order, hasOrder := b.Jobs.Command()
	if h.isInUse || hasOrder && order.Skill == h.hut.skill && !isAlone(b) {
		return true
	}
	if hasOrder && !isAlone(b) {
		return false
	}
	if _, isKnown := timeOfDay(b); !isKnown { // right after a new connection
		return true
	}
	return isEvening(b) && (isAlone(b) || h.isClosedIn(b))
}

// staysInHut is whether the bot has closed itself in and wants to be there. What it does meanwhile must not dig it out.
func staysInHut(b *bot.Bot) bool {
	h := housingOf(b)
	return h.isClosedIn(b) && h.isHutWanted(b)
}

// hutInTheWay is an alarm: in the morning, before every other order, and when the hut is not closed, whatever the reason.
func hutInTheWay(b *bot.Bot) *bot.Order {
	h := housingOf(b)
	if h.hut == nil {
		return nil
	}
	h.hut.look(b)
	if h.isHutWanted(b) || h.hut.retryAt > b.Ticks {
		return nil
	}
	return &bot.Order{Skill: "open my hut", Title: "open my hut", Run: openHut}
}

// openHut and take its blocks with it. Without a pickaxe stone takes long and gives nothing, so that stays, and the bot
// only digs its way out.
func openHut(j *bot.Job) {
	b, h := j.Bot, housingOf(j.Bot)
	if h.hut == nil {
		return
	}
	wasClosed := h.isClosedIn(b)
	stays := h.hut.leaveWhatGivesNothing(b)
	if wasClosed && len(stays) > 0 && h.hut.takeAwayAll(j) && h.isClosedIn(b) {
		if failed := routine.Try(func() { digOut(j) }); failed != nil { // there is water behind the walls, or no floor
			h.hut.blocks = stays
		}
	}
	if !h.hut.takeAwayAll(j) {
		h.hut.skill, h.hut.retryAt = "", b.Ticks+retryTicks
		routine.Fail(routine.Refused, "I cannot open my hut")
	}
	isStillClosed := wasClosed && h.isClosedIn(b)
	h.forgetHut()
	if isStillClosed {
		digOut(j)
	}
}

// ---- waiting inside

// passTime closed in, for so many ticks or until it is over. What for is only for the debug log.
func passTime(j *bot.Job, ticks int, whatFor string, isOver func() bool) {
	defer j.Doing("wait closed in")()
	defer j.WaitingFor(ticks, "%s", whatFor)()
	b, h := j.Bot, housingOf(j.Bot)
	for end := b.Ticks + ticks; b.Ticks < end && !isOver(); {
		j.LookAfterItself()
		h.doesSomething(j)
		j.Tick()
	}
}

// doesSomething of what can be done in there.
func (h *housing) doesSomething(j *bot.Job) bool {
	if h.meanwhile == nil || h.meanwhileRetryAt > j.Bot.Ticks {
		return false
	}
	failed := routine.Try(func() { h.meanwhile(j) })
	if failed != nil {
		shelterLog.Msg("nothing to do in here: %s", failed.Detail)
		h.meanwhileRetryAt = j.Bot.Ticks + retryTicks
	}
	return failed == nil
}

// stayInHut until the morning, or until it can go on with its work under the ground. When it is not there yet it digs down
// for that. What has opened the hut, such as a creeper, does not leave it open.
func stayInHut(j *bot.Job) {
	b, h := j.Bot, housingOf(j.Bot)
	defer h.use()()
	next, canWork := b.Ticks+lookForWork, false
	isOver := func() bool {
		if isDark(b) && !canWork && b.Ticks >= next {
			next = b.Ticks + lookForWork
			canWork = hasWork(j, func(f *facts) {
				f.hasLid = f.hasLid || !f.isInMine
				f.isShutIn, f.isInMine = false, true
			}) && goesUnderGround(j)
		}
		return canWork || !isDark(b)
	}
	for !isOver() {
		if h.isClosedIn(b) {
			passTime(j, dayTicks, "the morning, as long as the hut is closed", func() bool { return isOver() || !h.isClosedIn(b) })
		} else {
			what := hutDesign
			if !isUnderGround(&b.Grid.View, feetOf(b)) {
				what = hutToDigDown(b)
			}
			takeShelter(j, what)
		}
	}
	openHut(j)
}

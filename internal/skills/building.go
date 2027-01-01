package skills

import (
	"context"
	"math"
	"slices"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Building what a blueprint says, whatever it is. The next step always comes from the world as it is, so the bot goes on
// after any interruption, and what is right already it leaves.

var buildingLog = logbook.Log("BUILDING")

const (
	buildAttempts = 3
	jumpTicks     = 30  // a jump has 12
	slowInJump    = 0.1 // blocks in a tick
	middleTicks   = 20
	nearMiddle    = 0.05
	farFromIt     = 8  // blocks; a hut that the bot is not in any more, for example after it has died, stays there
	dropTicks     = 15 // until what a block drops can be picked up
	dropsNear     = 4  // blocks
)

// ownBlock is one that the bot has placed.
type ownBlock struct {
	cell geom.Cell
	name string
}

// sentBlock is a click without an answer.
type sentBlock struct {
	ownBlock
	number, tick int
}

// building is one that stands or is under way, with the blocks that the bot has placed for it, and only those. A block
// is not its own any more as soon as it changes, also when somebody has placed the same again. When the server sends the
// blocks again, as after a new connection, those that are the same as before are still its own.
type building struct {
	plan      *blueprint
	dimension string
	skill     string // of the order for which it was built
	blocks    []ownBlock
	retryAt   int // tick, when it could not be taken away

	sent      []sentBlock
	grid      *grid.Grid
	unobserve func()
}

func newBuilding(b *bot.Bot, plan *blueprint) *building {
	h := &building{plan: plan, dimension: b.Dimension.Name}
	h.watch(b.Grid)
	if order, ok := b.Jobs.Command(); ok {
		h.skill = order.Skill
	}
	return h
}

func (h *building) watch(g *grid.Grid) { h.grid, h.unobserve = g, g.Observe(h) }

// forget it: what stands there stays.
func (h *building) forget() { h.unobserve() }

func (h *building) BlockChanged(cell geom.Cell) {
	state := h.grid.At(cell)
	h.blocks = slices.DeleteFunc(h.blocks, func(own ownBlock) bool { return own.cell == cell && !own.isIt(state) })
}

func (h *building) ColumnReplaced(grid.Column) {} // look compares it

// isIt also when grass has grown over the earth.
func (o ownBlock) isIt(state *blocks.State) bool {
	return state.Name == o.name || state.Name == wallName(o.name) || o.name == "dirt" && state.Name == "grass_block"
}

func (h *building) owns(cell geom.Cell) bool {
	return slices.ContainsFunc(h.blocks, func(own ownBlock) bool { return own.cell == cell })
}

// look compares it with the world. It returns whether everything is known.
func (h *building) look(b *bot.Bot) bool {
	if h.isOver(b) {
		return true
	}
	if h.grid != b.Grid { // the answers to the last clicks are lost
		h.unobserve()
		h.watch(b.Grid)
		for _, sent := range h.sent {
			h.blocks = append(h.blocks, sent.ownBlock)
		}
		h.sent = nil
	}
	h.sent = slices.DeleteFunc(h.sent, func(sent sentBlock) bool {
		isAnswered := b.Acknowledged >= sent.number // the changed blocks have come before
		if isAnswered && sent.isIt(b.Grid.At(sent.cell)) {
			h.blocks = append(h.blocks, sent.ownBlock)
		}
		return isAnswered || b.Ticks-sent.tick > mostAnswerTicks
	})
	isAll := len(h.sent) == 0
	h.blocks = slices.DeleteFunc(h.blocks, func(own ownBlock) bool {
		state := b.Grid.At(own.cell)
		isAll = isAll && state.IsKnown()
		return state.IsKnown() && !own.isIt(state)
	})
	return isAll
}

// isOver when there is nothing left of it, or the bot is elsewhere.
func (h *building) isOver(b *bot.Bot) bool {
	isNear := func(cell geom.Cell) bool { return cell.Vec().Distance(b.Body.Position) <= farFromIt }
	return h.dimension != b.Dimension.Name ||
		!slices.ContainsFunc(h.blocks, func(own ownBlock) bool { return isNear(own.cell) }) &&
			!slices.ContainsFunc(h.sent, func(sent sentBlock) bool { return isNear(sent.cell) })
}

// ---- building it

// build until all of it is there. When the bot does not have enough it does not begin.
func (h *building) build(j *bot.Job, rules buildingRules) {
	defer j.Doing("build my %s at %v", h.plan.name, h.plan.inside[0])()
	defer unfinished(j.Bot)()
	b, plan := j.Bot, *h.plan
	has := func(p part) bool { return itemFor(b, p.of) != "" }
	plan.parts = slices.DeleteFunc(slices.Clone(plan.parts), func(p part) bool { return p.isExtra && !has(p) })
	for _, p := range plan.parts {
		if !p.isExtra && !p.isHelp && !p.isThere(&b.Grid.View) && !has(p) {
			routine.Fail(routine.Missing, "I have no %s for my %s", p.of.name, plan.name)
		}
	}
	view := b.Grid.Freeze()
	type outlook struct {
		needs int
		left  *part
	}
	ahead := routine.Compute(j.Routine, func(ctx context.Context) outlook {
		if rules.fromOutside { // a roof that is gone needs something again that holds its first block
			plan.settle(ctx, view, rules)
		}
		_, needs, left := plan.finished(ctx, view, rules)
		return outlook{needs, left}
	}).Result()
	if ahead.left != nil && !rules.fromOutside { // of an old home it mends what it can
		routine.Fail(routine.Blocked, "there is no way to place the %s of my %s at %v", ahead.left.of.name, plan.name, ahead.left.cell)
	}
	if have := amountOf(b, plan.parts[0].of); have < ahead.needs {
		routine.Fail(routine.Missing, "I need %d blocks for my %s, such as planks, and have %d", ahead.needs, plan.name, have)
	}
	for {
		here := standsOn(b)
		step, left := plan.next(&b.Grid.View, rules, here.cell)
		switch {
		case left != nil:
			routine.Fail(routine.Blocked, "I cannot place the %s of my %s at %v", left.of.name, plan.name, left.cell)
		case step == nil:
			return
		}
		failed := routine.Try(func() {
			standIn(j, step.from)
			if step.clear != nil {
				h.clear(j, *step.clear)
			} else {
				h.put(j, step)
			}
		})
		if failed != nil {
			if !step.part.isExtra {
				panic(failed)
			}
			buildingLog.Msg("%s", failed.Detail)
			plan.parts = slices.DeleteFunc(plan.parts, func(p part) bool { return p.cell == step.part.cell })
		}
	}
}

// itemFor the part, the best one that the bot has, or "".
func itemFor(b *bot.Bot, of *stuff) string {
	counts := b.Inventory.Counts()
	for _, name := range of.items {
		if counts[name] > 0 {
			return name
		}
	}
	return ""
}

// amountOf is how many of it the bot has.
func amountOf(b *bot.Bot, of *stuff) (count int) {
	counts := b.Inventory.Counts()
	for _, name := range of.items {
		count += counts[name]
	}
	return count
}

// standIn the middle of the cell: the server places nothing into the bot, and the plan was made for what it sees from there.
func standIn(j *bot.Job, cell geom.Cell) {
	b := j.Bot
	isThere := func() bool {
		return standsOn(b) == spot{cell, true} && path.NewSpaceFrom(&b.Grid.View, cell).At(cell).IsUnderAllOf(b.Body.Box())
	}
	for range buildAttempts {
		if !isThere() {
			(&Trip{Goals: []geom.Cell{cell}, StopsAtDanger: true, GoesAgain: goesThereAgain(b, cell)}).Go(j)
		}
		standStill(j)
		if isThere() {
			toMiddle(j, cell)
			return
		}
	}
	routine.Fail(routine.Moved, "I cannot stand still at %v", cell)
}

// toMiddle of the cell in which the bot is. Good enough is good enough, so this does not fail.
func toMiddle(j *bot.Job, cell geom.Cell) {
	b := j.Bot
	for range middleTicks {
		way := middle(cell).Sub(b.Body.Position)
		if math.Hypot(way.X, way.Z) < nearMiddle {
			break
		}
		keys := b.Body.Hold(&b.Grid.View)
		keys.Direction = b.Body.Steer(&b.Grid.View, geom.Vec2{X: way.X / 2, Z: way.Z / 2}, false)
		b.Press(keys)
		j.Tick()
	}
	standStill(j)
}

func (h *building) clear(j *bot.Job, cell geom.Cell) {
	chosen, ok := onBlock(cell)(&j.Bot.Grid.View, j.Bot.Body.Eyes())
	if !ok {
		routine.Fail(routine.Moved, "I do not see the block at %v", cell)
	}
	dig(j, cell, chosen.point, always)
}

// put one part from where the bot is. It sees the top of a wall only when it jumps.
func (h *building) put(j *bot.Job, step *buildingStep) {
	described(j, "place", step.part.cell, step.part.of.name, func() { h.putOne(j, step) })
}

func (h *building) putOne(j *bot.Job, step *buildingStep) {
	b, cell := j.Bot, step.part.cell
	defer j.Doing("place the %s at %v", step.part.of.name, cell)()
	replaces, detail, item := replaceableBlocks(b), "", ""
	for range buildAttempts {
		item = itemFor(b, step.part.of)
		if item == "" {
			routine.Fail(routine.Missing, "I have no more %s for my %s", step.part.of.name, h.plan.name)
		}
		look := step.part.finder(item, replaces)
		find := func(view *grid.View, eyes geom.Vec) (touch, bool) {
			if held := b.Inventory.Held(); held.IsEmpty() || held.Name() != item { // the server has changed it meanwhile
				return touch{}, false
			}
			return look(view, eyes)
		}
		failed := routine.Try(func() {
			hold(j, item)
			if step.jumps {
				jumpUntil(j, find)
			}
			clickThen(j, find, !step.jumps, func(number int) {
				h.sent = append(h.sent, sentBlock{ownBlock{cell, item}, number, b.Ticks})
			})
		})
		h.look(b)
		if step.part.isThere(&b.Grid.View) {
			j.Until(func() bool { return b.Body.OnGround }, jumpTicks, routine.Moved, "nothing to stand on")
			return
		}
		if failed != nil {
			detail = ", " + failed.Detail
		}
		j.Wait(pauseTicks)
	}
	routine.Fail(routine.Blocked, "cannot place %s at %v%s", item, cell, detail)
}

// jumpUntil the bot is at the top of a jump and sees it. There it moves so slowly that it still looks at the same point
// a tick later.
func jumpUntil(j *bot.Job, find finder) {
	b := j.Bot
	j.Until(func() bool { return b.Body.OnGround }, jumpTicks, routine.Moved, "nothing to stand on")
	for range jumpTicks {
		if math.Abs(b.Body.Velocity.Y) < slowInJump {
			if _, ok := find(&b.Grid.View, b.Body.Eyes()); ok {
				return
			}
		}
		keys := b.Body.Hold(&b.Grid.View)
		keys.Jump = true
		b.Press(keys)
		j.Tick()
	}
	routine.Fail(routine.Blocked, "I do not see over the wall")
}

// ---- taking it away again

// takeAwayAll of its blocks, the last one first, and with it. It returns whether nothing of it is left.
func (h *building) takeAwayAll(j *bot.Job) bool {
	b := j.Bot
	defer j.OnlyStaying()() // it does not go to bed on the way
	for range mostAnswerTicks + 1 {
		if h.look(b) {
			break
		}
		j.Tick()
	}
	if h.isOver(b) {
		return true
	}
	for _, own := range slices.Backward(slices.Clone(h.blocks)) {
		h.takeOne(j, own.cell)
	}
	h.pickUp(j)
	return h.isOver(b)
}

// leaveWhatGivesNothing when the bot digs it with what it has. It is not a part of the building any more.
func (h *building) leaveWhatGivesNothing(b *bot.Bot) (left []ownBlock) {
	tools := append(itemsCarried(b), protocol.Stack{}) // and the hand
	h.look(b)
	h.blocks = slices.DeleteFunc(h.blocks, func(own ownBlock) bool {
		givesSomething := slices.ContainsFunc(tools, func(tool protocol.Stack) bool {
			_, drops := toolFor(b, b.Grid.At(own.cell), tool)
			return drops
		})
		if !givesSomething {
			left = append(left, own)
		}
		return !givesSomething
	})
	return left
}

// takeOne from where the bot is, or, when something has pushed it out, from where it can reach the block.
func (h *building) takeOne(j *bot.Job, cell geom.Cell) {
	b, find := j.Bot, onBlock(cell)
	for range buildAttempts {
		if !h.owns(cell) {
			return
		}
		failed := routine.Try(func() {
			reach(j, cell, find, cell.Offset(0, 1, 0))
			if chosen, ok := find(&b.Grid.View, b.Body.Eyes()); ok {
				dig(j, cell, chosen.point, func() bool { return h.owns(cell) })
			}
		})
		if failed != nil {
			buildingLog.Msg("%s", failed.Detail)
			j.Wait(pauseTicks)
		}
	}
}

func (h *building) pickUp(j *bot.Job) {
	j.Wait(dropTicks)
	middle := middle(h.plan.inside[len(h.plan.inside)/2])
	for _, drop := range j.Bot.Entities.Near(middle, dropsNear) {
		if item, ok := drop.Item(); ok && drop.Name == "item" && h.isOfIt(item) {
			if failed := routine.Try(func() { pickUp(j, drop, nil) }); failed != nil {
				buildingLog.Msg("%s", failed.Detail)
			}
		}
	}
}

func (h *building) isOfIt(item protocol.Stack) bool {
	return slices.ContainsFunc(h.plan.parts, func(p part) bool { return slices.Contains(p.of.items, item.Name()) })
}

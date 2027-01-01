package skills

import (
	"math"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/physics"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// The rules are those of the official game: Player.getDestroySpeed, BlockState.getDestroyProgress, and
// MultiPlayerGameMode of the client for the order of what is sent.

var diggingLog = logbook.Log("DIGGING")

const (
	mostDigTicks     = 1200 // what takes longer is not worth it
	digAnswerTicks   = 40
	slowerAfloat     = 5 // times, without ground under the feet
	clearlyBetter    = 1.001
	ticksWithDrops   = 30.0
	ticksWithNothing = 100.0
)

// toolFor is the speed of the item with the block, and whether the block drops something.
func toolFor(b *bot.Bot, state *blocks.State, item protocol.Stack) (speed float64, drops bool) {
	speed, drops = 1, !state.NeedsTool
	if item.IsEmpty() {
		return speed, drops
	}
	tool, ok := item.Tool()
	if !ok {
		return speed, drops
	}
	speed = tool.Speed
	hasSpeed, hasDrops := false, false
	for _, rule := range tool.Rules {
		applies := rule.Blocks.Tag != "" && b.IsInTag("block", rule.Blocks.Tag, state.BlockID)
		for _, number := range rule.Blocks.Numbers {
			applies = applies || number == state.BlockID
		}
		if !applies {
			continue
		}
		if rule.Speed != nil && !hasSpeed {
			speed, hasSpeed = *rule.Speed, true
		}
		if rule.IsRight != nil && !hasDrops {
			drops, hasDrops = drops || *rule.IsRight, true
		}
	}
	return speed, drops
}

// digProgress in one tick. The block breaks when the sum is 1. Zero when it cannot be broken.
func digProgress(b *bot.Bot, state *blocks.State, item protocol.Stack) float64 {
	if state.Hardness < 0 {
		return 0
	}
	if state.Hardness == 0 {
		return math.Inf(1)
	}
	speed, drops := digSpeed(b, state, item)
	if b.Grid.At(b.Body.Eyes().Cell()).IsWater {
		speed *= b.Body.Attributes.SubmergedMiningSpeed
	}
	if !b.Body.OnGround {
		speed /= slowerAfloat
	}
	return partInATick(state, speed, drops)
}

// ticksOnGround to dig the block with the best tool the bot has, when it stands on the ground and not under water. Not
// rounded, so that it can be multiplied for when the bot is slower.
func ticksOnGround(b *bot.Bot, state *blocks.State) float64 {
	if state.Hardness <= 0 {
		return map[bool]float64{true: 0, false: math.Inf(1)}[state.Hardness == 0]
	}
	most := 0.0
	for _, slot := range append(b.Inventory.Occupied(), -1) {
		item := protocol.Stack{}
		if slot >= 0 {
			item = b.Inventory.Slots[slot]
		}
		speed, drops := digSpeed(b, state, item)
		most = max(most, partInATick(state, speed, drops))
	}
	return 1 / most
}

// digSpeed with the item, wherever the bot is. Drops is whether something comes out of the block.
func digSpeed(b *bot.Bot, state *blocks.State, item protocol.Stack) (speed float64, drops bool) {
	attributes := b.Body.Attributes
	speed, drops = toolFor(b, state, item)
	if speed > 1 {
		speed += attributes.MiningEfficiency
	}
	haste := 0
	for _, name := range []string{"haste", "conduit_power"} {
		if strength, ok := b.Status.Effects[name]; ok {
			haste = max(haste, strength+1)
		}
	}
	speed *= 1 + float64(haste)*0.2
	if strength, ok := b.Status.Effects["mining_fatigue"]; ok {
		speed *= math.Pow(0.3, float64(strength+1))
	}
	return speed * attributes.BlockBreakSpeed, drops
}

// partInATick of the block that breaks at this speed.
func partInATick(state *blocks.State, speed float64, drops bool) float64 {
	if drops {
		return speed / state.Hardness / ticksWithDrops
	}
	return speed / state.Hardness / ticksWithNothing
}

// bestTool is the item from the inventory that breaks the block the fastest; empty when the hand is as good.
func bestTool(b *bot.Bot, state *blocks.State) (name string) {
	best := digProgress(b, state, protocol.Stack{})
	for _, slot := range b.Inventory.Occupied() {
		item := b.Inventory.Slots[slot]
		if progress := digProgress(b, state, item); progress > best*clearlyBetter {
			best, name = progress, item.Name()
		}
	}
	return name
}

// ticksToDig with what the bot holds. Zero when the first click is enough.
func ticksToDig(b *bot.Bot, state *blocks.State) float64 {
	progress := digProgress(b, state, b.Inventory.Held())
	if progress >= 1 {
		return 0
	}
	return math.Ceil(1 / progress)
}

// looksAt is whether the block is the first one where the bot looks. The official client digs no other.
func looksAt(b *bot.Bot, cell geom.Cell) bool {
	hit, ok := b.Grid.Ray(b.Body.Eyes(), geom.Direction(b.Body.Yaw, b.Body.Pitch), reachDistance+0.001, false)
	return ok && hit.Cell == cell
}

// dig looks at the point and breaks the block with the best tool the bot has.
//
// Done when the server says that the block is not there. It asks in every tick whether it may go on, because anything can
// change while it turns, takes a tool and digs.
func dig(j *bot.Job, cell geom.Cell, point geom.Vec, mayGoOn func() bool) {
	digWith(j, nil, cell, point, mayGoOn)
}

// digWith a tool that is not just the fastest one, for what falls out of the block.
func digWith(j *bot.Job, tool *inHand, cell geom.Cell, point geom.Vec, mayGoOn func() bool) {
	j.Until(func() bool { return j.Bot.Body.OnGround }, mostLandingTicks, routine.Moved, "nothing to stand on")
	described(j, "dig", cell, "", func() { digAt(j, tool, cell, point, mayGoOn, nil) })
}

// digFrom where the bot is, also in the water. Stay says with which keys it keeps its place there: then its head goes up
// and down, and it aims again in each tick. Without it stands on the ground.
func digFrom(j *bot.Job, cell geom.Cell, point geom.Vec, mayGoOn func() bool, stay func() physics.Keys) {
	described(j, "dig", cell, "", func() { digAt(j, nil, cell, point, mayGoOn, stay) })
}

func digAt(j *bot.Job, with *inHand, cell geom.Cell, point geom.Vec, mayGoOn func() bool, stay func() physics.Keys) {
	b := j.Bot
	state := b.Grid.At(cell)
	defer j.Doing("dig %s at %v", state.Name, cell)()
	tick := func() {
		if stay != nil {
			b.Press(stay())
		}
		j.Tick()
		if stay == nil {
			return
		}
		if _, now, ok := aimAt(&b.Grid.View, b.Body.Eyes(), cell, nil); ok {
			b.LookAt(now)
		}
	}
	if with != nil {
		holdThe(j, *with)
	} else if tool := bestTool(b, state); tool != "" {
		hold(j, tool)
	}
	ticks := ticksToDig(b, state)
	if ticks > mostDigTicks {
		routine.Fail(routine.Missing, "cannot break %s", state.Name)
	}
	b.LookAt(point)
	tick() // the server has to know where the bot looks

	// Another state is not enough, leaves change it when a log beside them has gone.
	isBroken := func() bool {
		now := b.Grid.At(cell)
		return now.BlockID != state.BlockID && now.ID >= 0
	}
	check := func() {
		switch {
		case !mayGoOn():
			routine.Fail(routine.Blocked, "I must not break %s at %v any more", state.Name, cell)
		case distanceToBlock(b.Body.Eyes(), cell) > reachDistance:
			routine.Fail(routine.Moved, "too far from %s at %v", state.Name, cell)
		case !looksAt(b, cell):
			routine.Fail(routine.Moved, "I do not see %s at %v any more", state.Name, cell)
		}
	}
	if isBroken() {
		routine.Fail(routine.Moved, "%s at %v is not there any more", state.Name, cell)
	}
	check()
	game, face, isDigging := b.Game, faceOf(b.Body.Eyes(), cell), true
	defer func() {
		if isDigging {
			game.Dig(protocol.DigAbort, cell, face, b.NextSequence())
		}
	}()
	b.Breaks(cell)
	game.Dig(protocol.DigStart, cell, face, b.NextSequence())
	game.Punch()
	if ticks > 0 {
		for progress, dug := 0.0, 0; progress < 1; dug++ {
			if dug > mostDigTicks { // it has got slower
				routine.Fail(routine.Missing, "cannot break %s", state.Name)
			}
			tick()
			if isBroken() { // by somebody else
				isDigging = !b.Grid.At(cell).IsAir
				return
			}
			check()
			progress += digProgress(b, state, b.Inventory.Held())
			game.Punch()
		}
		game.Dig(protocol.DigStop, cell, face, b.NextSequence())
	}
	isDigging = false
	if stay == nil {
		j.Until(isBroken, digAnswerTicks, routine.Refused, "the server did not let me break %s", state.Name)
		j.Wait(pauseTicks)
		return
	}
	for waited := 0; !isBroken(); waited++ {
		if waited == digAnswerTicks {
			routine.Fail(routine.Refused, "the server did not let me break %s", state.Name)
		}
		tick()
	}
	for range pauseTicks {
		tick()
	}
}

func always() bool { return true }

// Break the block, from wherever the bot reaches it. Who wants what falls out of it gets a tool that is right for that,
// and a failure when the bot has none.
func Break(cell geom.Cell, wantsDrop bool) bot.Order {
	return bot.Order{Skill: "break", Args: map[string]any{"coords": cell, "drop": wantsDrop}, Title: "break the block at " + cell.String(),
		Run: func(j *bot.Job) { breakBlock(j, cell, wantsDrop) }}
}

func breakBlock(j *bot.Job, cell geom.Cell, wantsDrop bool) {
	b := j.Bot
	find := onBlock(cell)
	again(j, func() {
		state := b.Grid.At(cell)
		if state.IsAir {
			routine.Fail(routine.NotFound, "there is no block at %v", cell)
		}
		toolToBreak(b, cell, wantsDrop) // before it goes there
		reach(j, cell, find, cell.Offset(0, 1, 0))
		chosen, ok := find(&b.Grid.View, b.Body.Eyes())
		if !ok {
			routine.Fail(routine.Moved, "it cannot be reached from here any more")
		}
		tool := toolToBreak(b, cell, wantsDrop)
		if comes := leavesBehind(b, cell, holdThe(j, *tool)); comes != "" {
			diggingLog.Msg("when I break %s at %v, there comes %s", state.Name, cell, comes)
		}
		digWith(j, tool, cell, chosen.point, always)
	})
}

// toolToBreak the block with. Rather one with which nothing bad comes out of it.
func toolToBreak(b *bot.Bot, cell geom.Cell, wantsDrop bool) *inHand {
	state := b.Grid.At(cell)
	isRight := func(stack protocol.Stack) bool { return !wantsDrop || len(dropsOf(b, state, stack)) > 0 }
	tool, ok := fastest(b, state, isRight)
	switch {
	case wantsDrop && len(digWays()[state.Name]) == 0:
		routine.Fail(routine.Refused, "nothing falls out of %s", state.Name)
	case !ok && state.Hardness < 0:
		routine.Fail(routine.Missing, "cannot break %s", state.Name)
	case !ok:
		routine.Fail(routine.Missing, "nothing falls out of %s with what I have", state.Name)
	}
	isCalm := func(stack protocol.Stack) bool { return isRight(stack) && leavesBehind(b, cell, stack) == "" }
	if calm, ok := fastest(b, state, isCalm); ok {
		tool = calm
	}
	return &tool
}

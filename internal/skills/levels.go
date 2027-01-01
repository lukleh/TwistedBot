package skills

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Level tunnels: how the bot looks for ore that lies under the ground. It digs one wide and two high, at a height where
// the ore is common, and looks at the walls. What it sees there it gets like any other ore, see ground.go, and the steps
// are those of tunnel.go. It goes to the height over its own stairs, or digs some,
// down or up.
//
// A tunnel ends only when the rock lets it go no farther: what is ahead is as good as anywhere else, and no way leads there
// but this one. After some steps without ore the planner says whether the bot digs on. The bot remembers them all, and
// begins the next one where it has not seen the rock yet.

const (
	mostInVain     = 64  // steps without ore, then the planner decides again
	stepsOfLevel   = 16  // that it plans at once
	leastOfLevel   = 4   // steps
	besideOld      = 4   // from one tunnel to the next: with 3 it sees all the rock, but gets 10 to 15 % less for each step
	mostSeen       = 0.3 // part of the rock around a new one that it has seen before
	mostLevels     = 100 // that it remembers
	worthTheWay    = 8   // for so many of the ore it goes to another height
	sameRock       = 48  // blocks to the side, in which an old tunnel says how much ore there is
	triedStarts    = 40
	mostToLevel    = 120  // steps of stairs, one after another
	sureOf         = 20.  // blocks of ore, as if it had found so many already as often as the numbers say
	ticksWithBlock = 8    // for each block: to turn, to look what is there, and until the server has answered
	ticksForWear   = 3    // for each block: a pickaxe of stone or iron costs 300 to 800 ticks and digs 131 or 250 blocks
	ticksForLava   = 2000 // guess: the tunnel ends there and another one begins, and some of it kills
	stoneSpeed     = 4    // of a stone pickaxe
	leastUses      = 48
	manyUses       = 500 // two new pickaxes of iron
	atTheHeight    = 2   // blocks from it
	mostTriesThere = 3
	leastTorches   = 8
	deepRock       = 4  // below it is mostly deepslate
	mostToCover    = 8  // blocks, from the open ground down to rock on all sides
	underTheSea    = 20 // the bot digs up no higher: it does not see what is over it, and water or sand would come down
)

// level is a tunnel that the bot has dug.
type level struct {
	item     string
	from, to geom.Cell
	steps    int
	ore      int // that it has got from there
	isEnded  bool
}

func (l *level) direction() geom.Cell {
	return geom.Cell{X: cmp.Compare(l.to.X, l.from.X), Z: cmp.Compare(l.to.Z, l.from.Z)}
}

// isNear is whether the cell is in the tunnel or closer than so many blocks.
func (l *level) isNear(c geom.Cell, blocks int) bool {
	return min(l.from.X, l.to.X)-blocks < c.X && c.X < max(l.from.X, l.to.X)+blocks &&
		min(l.from.Z, l.to.Z)-blocks < c.Z && c.Z < max(l.from.Z, l.to.Z)+blocks && abs(c.Y-l.from.Y) < blocks
}

// dugLevel: a tunnel that goes on in the same direction stays one.
func (p *places) dugLevel(b *bot.Bot, item string, step digStep) *level {
	all := p.levels[b.Dimension.Name]
	for _, l := range all {
		if !l.isEnded && l.item == item && l.to == step.from && l.direction() == step.direction() {
			l.to = step.to
			l.steps++
			return l
		}
	}
	if p.levels == nil {
		p.levels = map[string][]*level{}
	}
	made := &level{item: item, from: step.from, to: step.to, steps: 1}
	all = append(all, made)
	p.levels[b.Dimension.Name] = all[max(0, len(all)-mostLevels):]
	return made
}

// ---- how long it takes

// rockWork is how long the bot needs with the tools that it has, in ticks.
type rockWork struct{ soft, hard float64 } // for a block

func rockWorkOf(b *bot.Bot) rockWork {
	ticks := func(rock *blocks.State) float64 {
		// It makes a stone pickaxe when it has none that gets the ore.
		best := min(ticksOnGround(b, rock), 1/partInATick(rock, stoneSpeed, true))
		return math.Ceil(best) + ticksWithBlock + ticksForWear
	}
	return rockWork{ticks(stone), ticks(deepslate)}
}

func (w rockWork) block(y int) float64 {
	if y < deepRock {
		return w.hard
	}
	return w.soft
}

func (w rockWork) level(y int) float64 { return 2*w.block(y) + ticksForBlock }
func (w rockWork) stair(y int) float64 { return 3*w.block(y) + ticksForBlock }

// ticksForOre is how long it digs for one block of ore at this height. Infinite where there is none.
func (w rockWork) ticksForOre(item string, y int) float64 {
	return (w.level(y) + lavaAt(y)*ticksForLava) / oreInStep(item, y)
}

// poorer is how many times less ore there is around than the numbers say, by what the tunnels there have given. It takes
// many of them in vain to say so: between two veins of iron there are 70 steps at the best height.
func poorer(item string, at geom.Cell, old []level) float64 {
	expected, found := sureOf, sureOf
	for _, l := range old {
		if l.item == item && l.isNear(geom.Cell{X: at.X, Y: l.from.Y, Z: at.Z}, sameRock) {
			expected += float64(l.steps) * oreInStep(item, l.from.Y)
			found += float64(l.ore)
		}
	}
	return expected / found
}

// lookingBelow is what the planner knows of it: the ticks until the bot is at the best height, and for each block of ore
// there.
type lookingBelow struct {
	start, each int
	needsNew    bool // pickaxe: those that the bot has do not last
	blocks      int  // to dig on the way there, and for as much of the ore as is worth it
	uses        int  // of all its pickaxes that get the ore
	way         int  // blocks to dig on the way there
	others      int  // uses of its pickaxes that get only the rock on the way
}

// lookBelow chooses the height, between the lowest and the highest one. Not ok where there is none of the ore.
func lookBelow(item string, from geom.Cell, lowest, highest int, work rockWork, old []level) (best lookingBelow, height int, ok bool) {
	least, less := math.Inf(1), poorer(item, from, old)
	try := func(y int, way float64) {
		each := less * work.ticksForOre(item, y)
		if way+worthTheWay*each < least {
			least, best, height = way+worthTheWay*each, lookingBelow{start: int(way), each: int(each)}, y
		}
	}
	way := 0.0
	for y := from.Y; y >= lowest; y-- {
		try(y, way)
		way += work.stair(y - 1)
	}
	way = 0
	for y := from.Y + 1; y <= highest; y++ { // over its own stairs it is less, but they can be far or flooded
		way += work.stair(y)
		try(y, way)
	}
	return best, height, !math.IsInf(least, 1)
}

// looksBelow for each ore that the planner asks for.
func looksBelow(b *bot.Bot) map[string]lookingBelow {
	if b.Dimension.Name != overworld {
		return nil
	}
	out, from := map[string]lookingBelow{}, feetOf(b)
	work, old := rockWorkOf(b), placesOf(b).levelsHere(b)
	for _, m := range miningTimes {
		if !minedOf(m.item).isOre() {
			continue
		}
		if found, _, ok := lookBelow(m.item, from, lowestLevel(b), highestLevel(b), work, old); ok {
			uses, has := usesLeftFor(b, m.item)
			found.needsNew, found.uses, found.others = has && uses < leastUses, uses, usesLeftBeside(b, m.item)
			found.way = int(float64(found.start) / work.hard)
			found.blocks = int(float64(found.start+worthTheWay*found.each) / work.hard)
			out[m.item] = found
		}
	}
	return out
}

func lowestLevel(b *bot.Bot) int { return b.Dimension.MinY + aboveTheBottom + 1 }

// highestLevel to which the bot digs up for a tunnel: there is rock on all sides, as far as it knows. In the worlds of our
// test servers the ground under the sea and its lakes is at 22 or lower in 3 of 1000 places, at 30 in 10, and at 40 in 150.
func highestLevel(b *bot.Bot) int {
	if open, ok := placesOf(b).open[b.Dimension.Name]; ok {
		return min(open.Y-mostToCover, underTheSea)
	}
	return underTheSea
}

// usesLeftFor the ore, of all tools that get it. Has is whether there is one.
func usesLeftFor(b *bot.Bot, item string) (uses int, has bool) {
	ores := minedOf(item).from
	ore := firstState(ores[len(ores)-1])
	for _, slot := range b.Inventory.Occupied() {
		tool := b.Inventory.Slots[slot]
		if _, drops := toolFor(b, ore, tool); !drops {
			continue
		}
		has = true
		if tool.MaxDamage() == 0 || tool.IsUnbreakable() {
			return math.MaxInt, true
		}
		uses += usesLeft(tool)
	}
	return uses, has
}

// isLesser is whether the tool gets the rock, but not the ore.
func isLesser(b *bot.Bot, item string, tool protocol.Stack) bool {
	ores := minedOf(item).from
	_, getsOre := toolFor(b, firstState(ores[len(ores)-1]), tool)
	_, getsRock := toolFor(b, deepslate, tool)
	return getsRock && !getsOre
}

// usesLeftBeside those for the ore: of the lesser pickaxes.
func usesLeftBeside(b *bot.Bot, item string) (uses int) {
	for _, slot := range b.Inventory.Occupied() {
		if tool := b.Inventory.Slots[slot]; isLesser(b, item, tool) {
			uses += usesLeft(tool)
		}
	}
	return uses
}

// spares is the lesser pickaxe for the rock, so that the one for the ore lasts: nil when the bot has none, when the block needs no
// pickaxe, or when those for the ore last for long, as one of diamond does. In ticks a block costs about the same with stone as with
// iron, of which the bot has to find three more for each 250 blocks, but the iron is there when it is needed deep down.
func (g *groundSource) spares(state *blocks.State) *inHand {
	if uses, _ := usesLeftFor(g.bot, g.item); !g.looks || !needsIron(g.item) || !state.NeedsTool || uses > manyUses {
		return nil
	}
	speed := func(tool protocol.Stack) float64 { s, _ := digSpeed(g.bot, state, tool); return s }
	lesser := inHand{name: "my other pickaxe", isRight: func(tool protocol.Stack) bool {
		_, drops := toolFor(g.bot, state, tool)
		return drops && isLesser(g.bot, g.item, tool)
	}, isBetter: func(a, b protocol.Stack) bool { return speed(a) > speed(b) }}
	if !lesser.has(g.bot.Inventory) {
		return nil
	}
	return &lesser
}

// ---- where to dig

// levelSearch is what the look for the next tunnel needs on its thread.
type levelSearch struct {
	item string
	old  []level
	work rockWork
	bad  map[digStep]bool

	highest int
	height  int   // that the stairs have to get to
	goesUp  *bool // the stairs that it digs already, nil when there are none
	perils  perils
}

// toHeight are the stairs without what goes past it.
func (q *levelSearch) toHeight(steps []digStep) []digStep {
	if q == nil {
		return steps
	}
	end := slices.IndexFunc(steps, func(s digStep) bool { return s.to.Y == q.height })
	return steps[:cmp.Or(end+1, len(steps))]
}

// next is where a tunnel goes on or begins. Stairs is 1 when it is better to dig some up first, -1 when down: that costs less
// until the bot has what it looks for.
func (q *levelSearch) next(l *look, reached stands) (plan *groundPlan, stairs int) {
	from := l.start
	if l.bottom != nil {
		from = *l.bottom
	}
	if isUnderGround(l.soil.View, l.start) {
		l.mine = nil // it is in one
	}
	type start struct {
		cell, side geom.Cell
		ticks      float64
		same       int // number of the old one that goes on here, or -1
	}
	var starts []start
	less := poorer(q.item, from, q.old)
	for _, cell := range reached.inOrderOfCost {
		ticks := reached.of[cell].cost*ticksForBlock + worthTheWay*less*q.work.ticksForOre(q.item, cell.Y)
		if math.IsInf(ticks, 1) {
			continue
		}
		for _, side := range stairDirections {
			to, same := cell.Add(side), slices.IndexFunc(q.old, func(o level) bool {
				return !o.isEnded && o.to == cell && o.direction() == side
			})
			// An old one also goes on over a hole.
			if l.soil.At(to).IsFull || l.soil.At(to.Offset(0, 1, 0)).IsFull || same >= 0 && l.soil.lacksFloor(digStep{cell, to}) {
				starts = append(starts, start{cell, side, ticks, same})
			}
		}
	}
	slices.SortStableFunc(starts, func(a, b start) int {
		return cmp.Or(cmp.Compare(a.ticks, b.ticks), cmp.Compare(b.same, a.same)) // rather on than around a corner
	})
	least := math.Inf(1)
	tried := 0
	for _, s := range starts {
		if tried == triedStarts {
			break
		}
		if s.same < 0 && !q.isNew(l.soil, s.cell, s.side) || !isUnderGround(l.soil.View, s.cell) {
			continue
		}
		tried++
		steps := q.line(l.soil, s.cell, s.side)
		if len(steps) >= leastOfLevel || s.same >= 0 && len(steps) > 0 {
			plan, least = &groundPlan{steps: steps, way: reached.of[s.cell].cost, isLevel: true}, s.ticks
			break
		}
	}
	if l.down == nil {
		return plan, 0
	}
	there, height, ok := lookBelow(q.item, from, l.soil.lowest+1, q.highest, q.work, q.old)
	q.height = height
	switch {
	case !ok || float64(there.start+worthTheWay*there.each) >= least:
		return plan, 0
	case height > from.Y:
		return plan, 1
	case height < from.Y || plan == nil:
		return plan, -1
	}
	return plan, 0
}

// isNew is whether most of the rock around a tunnel from there has not been seen, and no other one is beside it.
func (q *levelSearch) isNew(s *soil, from, side geom.Cell) bool {
	seen, all, across := 0, 0, geom.Cell{X: side.Z, Z: side.X}
	for _, old := range q.old {
		if old.isEnded && old.to == from && old.direction() == side {
			return false // it was given up
		}
	}
	at := from
	for n := 1; n <= stepsOfLevel; n++ {
		if at = at.Add(side); n < besideOld { // here it leaves another one
			continue
		}
		if slices.ContainsFunc(q.old, func(o level) bool { return o.isNear(at, besideOld) }) {
			return false
		}
		for up := range 2 {
			for _, wall := range []geom.Cell{at.Add(across), at.Sub(across)} {
				if all++; s.At(wall.Offset(0, up, 0)) != blocks.Unseen {
					seen++
				}
			}
		}
	}
	return float64(seen) <= mostSeen*float64(all)
}

// line of level steps, as far as the bot may dig them.
func (q *levelSearch) line(s *soil, from, side geom.Cell) (out []digStep) {
	for range stepsOfLevel {
		step := digStep{from, from.Add(side)}
		dug, no := s.toDig(step)
		if !no.isAllowed() || q.bad[step] || len(dug) > 0 && closesAWay(s.View, dug) || !isUnderGround(s.View, step.to) || q.perils.has(step.to) {
			break
		}
		if len(dug) > 0 || s.lacksFloor(step) {
			s = s.in(s.after(step, dug))
		}
		out, from = append(out, step), step.to
	}
	return out
}

// ---- doing it

func (p *places) levelsHere(b *bot.Bot) []level {
	var out []level
	for _, l := range p.levels[b.Dimension.Name] {
		out = append(out, *l)
	}
	return out
}

// endLevel that leads to the cell: the rock lets it go no farther, or there is nothing in it.
func (p *places) endLevel(b *bot.Bot, to geom.Cell, why string) {
	for _, l := range p.levels[b.Dimension.Name] {
		if !l.isEnded && l.to == to {
			l.isEnded = true
			miningLog.Msg("my tunnel for %s from %v to %v ends, %s: %d steps, %d ore", l.item, l.from, l.to, why, l.steps, l.ore)
		}
	}
}

// triesInVain are the orders in a row that have dug no tunnel and have not come closer to one.
type triesInVain struct{ count int }

// lookUnderGround digs until it has so many more, or has dug for long and found nothing. That is no failure: the bot knows
// more of the rock now, and the planner says what comes next. For ore that lies deep also anything else that stops it is none, such as
// gravel or a broken pickaxe: for the time that the step is refused it would go up again, for other things. But only when it has
// come closer to the height, or has dug there. Otherwise it would begin the same again and again. Down at the height it tries a few
// times more, because it has seen something new each time: once it went up 130 blocks from a bed of gravel, with seven diamonds.
func lookUnderGround(item string, more int) bot.Order {
	return bot.Order{Skill: "look under the ground", Title: fmt.Sprintf("look for %d %s under the ground", more, inWords(item)),
		Run: func(j *bot.Job) {
			b := j.Bot
			w, from := newGround(b, item)
			ground := from.(*groundSource)
			ground.looks = true
			_, height, _ := lookBelow(item, feetOf(b), lowestLevel(b), highestLevel(b), rockWorkOf(b), placesOf(b).levelsHere(b))
			away := func() int { return abs(feetOf(b).Y - height) }
			before := away()
			failed := routine.Try(func() { collect(j, w, w.held(b)+more, from) })
			// It is one way to look for it, so the other one, over the land, begins to wait anew.
			livingOf(b).searchFor(b, "get more "+item).looked = b.Ticks
			inVain, isOn := bot.State[triesInVain](b), ground.gains > 0 || away() < before
			if inVain.count++; failed == nil || isOn {
				inVain.count = 0
			}
			triesAgain := failed != nil && failed.Reason == routine.Blocked && away() <= atTheHeight && inVain.count < mostTriesThere
			if failed != nil && !(failed.Reason == routine.NotFound && ground.vain > 0) && !(needsIron(item) && (isOn || triesAgain)) {
				panic(failed)
			}
			if failed != nil {
				miningLog.Msg("%s", failed.Detail)
			}
		}}
}

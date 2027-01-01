package skills

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/know"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// What the bot does with using.go: taking and pouring what is in a bucket, cooking on a campfire, and the ways of package know
// that are a use on a block. Which item does what with which block stands there, from the data of the game, and not here.

var makingLog = logbook.Log("MAKING")

const (
	mostTicksToChange = 60  // until water has made obsidian of lava, or a composter is ready
	mostBlocksTried   = 8   // blocks that it tries
	farthestTarget    = 48  // blocks
	mostUsesOnBlock   = 200 // a composter takes about 20 plants
	cookingTicks      = 600 // on a campfire
	placesOnFire      = 4
	lateForFood       = 100
)

// orFail is for who has no use for an Outcome that did not work.
func (o *Outcome) orFail(what string, cell geom.Cell) {
	if !o.Worked {
		routine.Fail(routine.Refused, "%s at %v has not done what I wanted, I had %v and have %v", what, cell, o.Before, o.After)
	}
}

// ---- buckets and bottles

// isTaken along the look: what a bucket gets out of the world. All other blocks that fill one take a click.
func isTaken(state *blocks.State) bool { return state.IsSource() || state.Name == "powder_snow" }

func Fill(item string, cell geom.Cell) bot.Order {
	return bot.Order{Skill: "fill", Args: map[string]any{"item_name": item, "coords": cell}, Title: "fill " + item + " at " + cell.String(),
		Run: func(j *bot.Job) { scoop(j, itemNamed(item), cell).orFail(item, cell) }}
}

// scoop: fill a bucket or a bottle from a source, from powder snow, from a block with water in it or from a cauldron.
func scoop(j *bot.Job, item inHand, cell geom.Cell) *Outcome {
	gets := func(o *Outcome) bool {
		_, isOther := o.at(cell)
		for _, count := range o.Got {
			isOther = isOther || count > 0
		}
		return o.isUsed() && isOther
	}
	if isTaken(j.Bot.Grid.At(cell)) {
		return useAlong(j, item, cell, toTake(cell), false, gets)
	}
	return useOn(j, item, cell, anySide, nil, false, gets)
}

func Pour(item string, cell geom.Cell) bot.Order {
	return bot.Order{Skill: "pour", Args: map[string]any{"item_name": item, "coords": cell}, Title: "pour " + item + " at " + cell.String(),
		Run: func(j *bot.Job) { pour(j, item, cell) }}
}

// pour what is in the bucket so that it gets into the cell: into the air, a block that can hold water, or a cauldron.
func pour(j *bot.Job, item string, cell geom.Cell) {
	state, isWater := j.Bot.Grid.At(cell), item != "lava_bucket"
	isThere := func(s *blocks.State) bool { return s.IsSource() && s.IsWater == isWater }
	switch {
	case strings.HasSuffix(state.Name, "cauldron"):
		useOn(j, itemNamed(item), cell, anySide, nil, false, becomes(cell, func(*blocks.State) bool { return true })).orFail(item, cell)
	case item == "powder_snow_bucket": // this one is a block
		place(j, item, cell)
	case isThere(state):
		routine.Fail(routine.Blocked, "there is %s at %v already", state.Fluid, cell)
	default:
		useAlong(j, itemNamed(item), cell, toPour(cell, isWater, false), false, becomes(cell, isThere)).orFail(item, cell)
	}
}

func Quench(cell geom.Cell) bot.Order {
	return bot.Order{Skill: "quench", Args: map[string]any{"coords": cell}, Title: "make obsidian of the lava at " + cell.String(),
		Run: func(j *bot.Job) { quench(j, cell) }}
}

// quench makes obsidian of a source of lava. Water that is poured into it only takes its place, so it has to come from beside
// or from above. The bot takes the water back. [LiquidBlock.shouldSpreadLiquid]
func quench(j *bot.Job, lava geom.Cell) {
	defer j.Doing("make obsidian of the lava at %v", lava)()
	b := j.Bot
	if state := b.Grid.At(lava); !state.IsLava || !state.IsSource() {
		routine.Fail(routine.NotFound, "there is no source of lava at %v, but %s", lava, state.Name)
	}
	const water = "water_bucket"
	itemNamed(water).orMissing(b.Inventory)
	var failed *routine.Failed
	for _, side := range touching[:] {
		cell := lava.Add(side)
		if side.Y == 0 && b.Grid.At(cell).IsFull { // in a pool in the ground it flows in over the edge
			cell.Y++
		}
		if state := b.Grid.At(cell); side.Y < 0 || !state.IsAir {
			continue
		}
		if failed = routine.Try(func() { pour(j, water, cell) }); failed == nil {
			failed = routine.Try(func() {
				j.Until(func() bool { return b.Grid.At(lava).Name == "obsidian" }, mostTicksToChange, routine.Refused,
					"the water has not made obsidian of the lava at %v", lava)
			})
			if scoop(j, itemNamed("bucket"), cell); failed == nil {
				return
			}
		}
		if failed.Reason != routine.NoPath {
			break
		}
	}
	if failed != nil {
		panic(failed)
	}
	routine.Fail(routine.NoPath, "there is no place for water beside the lava at %v", lava)
}

// ---- cooking on a campfire

// cookedOnFire are the things that a campfire makes, and what each is made of.
var cookedOnFire = sync.OnceValue(func() map[string][]string {
	all := map[string][]string{}
	for _, w := range know.For(named("block:campfire")) {
		if w.Action.String() == "cook on fire" {
			for _, t := range w.Needs[0].Of {
				all[nameOf(w.Gives[0].Thing)] = append(all[nameOf(w.Gives[0].Thing)], nameOf(t))
			}
		}
	}
	return all
})

func isLitFire(state *blocks.State) bool {
	return blocks.Campfires[state.Name] && state.Property("lit") == "true"
}

// CookOnFire so many, on the nearest campfire that burns.
func CookOnFire(result string, count int) bot.Order {
	return bot.Order{Skill: "cook on fire", Args: map[string]any{"item_name": result, "count": count}, Title: "cook " + result + " on a campfire",
		Run: func(j *bot.Job) {
			if cookedOnFire()[result] == nil {
				routine.Fail(routine.NotFound, "nothing becomes %s on a campfire", result)
			}
			raw := itemNamed(cookedOnFire()[result]...)
			raw.orMissing(j.Bot.Inventory)
			onNearest(j, "a campfire that burns", isLitFire, func(cell geom.Cell) {
				for count > 0 {
					count -= cookOnFire(j, raw, result, min(count, placesOnFire), cell)
				}
			})
		}}
}

// cookOnFire what has place on it, and pick it up when it falls off. It returns how many. One that is out takes the food too,
// and never cooks it.
func cookOnFire(j *bot.Job, raw inHand, result string, count int, cell geom.Cell) (placed int) {
	defer j.Doing("cook %s on the campfire at %v", result, cell)()
	b := j.Bot
	burns := func() {
		if state := b.Grid.At(cell); !isLitFire(state) {
			routine.Fail(routine.NotFound, "no campfire burns at %v, there is %s", cell, state)
		}
	}
	for ; placed < count; placed++ {
		burns()
		out := use{item: raw, cell: cell, find: onSide(cell, anySide), worked: (*Outcome).isUsed}.try(j)
		if !out.Worked {
			break
		}
	}
	if placed == 0 {
		routine.Fail(routine.Refused, "there is no place on the campfire at %v", cell)
	}
	defer j.WaitingFor(cookingTicks, "%d %s on the campfire at %v", placed, result, cell)()
	had, ends := b.Inventory.Counts()[result], b.Ticks+cookingTicks+lateForFood
	for ; b.Inventory.Counts()[result] < had+placed; j.Tick() {
		for _, e := range b.Entities.Near(cell.Vec().Offset(0.5, 0.5, 0.5), entitiesNear) {
			if stack, ok := e.Item(); ok && stack.Name() == result {
				pickUp(j, e, nil)
			}
		}
		if burns(); b.Ticks > ends {
			routine.Fail(routine.Refused, "the campfire at %v has not given me %s", cell, result)
		}
	}
	return placed
}

// ---- the ways of package know

// making is a way of package know as a use on a block.
type making struct {
	item  inHand
	on    []string // blocks, such as "wheat" and "composter{level=8}"
	gives string   // "item:water_bucket" or "block:farmland"
}

// isState is whether the block is the one with the name, which can have properties as in "wheat{age=7}".
func isState(state *blocks.State, name string) bool {
	name, text, _ := strings.Cut(strings.TrimSuffix(name, "}"), "{")
	if state.Name != name {
		return false
	}
	for property := range strings.SplitSeq(text, ",") {
		if property, value, _ := strings.Cut(property, "="); property != "" && state.Property(property) != value {
			return false
		}
	}
	return true
}

// firstStates of the blocks by their names, those without water if there are some.
var firstStates = sync.OnceValue(func() map[string]*blocks.State {
	all := map[string]*blocks.State{}
	for i := range gamedata.Blocks {
		state := blocks.Of(gamedata.Blocks[i].FirstState)
		if state.Values("waterlogged") != nil {
			state = state.With("waterlogged", "false")
		}
		all[state.Name] = state
	}
	return all
})

// makingBy is how the bot does this way. Not ok for what needs more than an item and one block that it gets to from the land.
func makingBy(w *know.Way) (m making, ok bool) {
	if w.Action.String() != "use on block" {
		return m, false
	}
	m.gives = w.Gives[0].Thing.String()
	m.item = noItem
	items, isSpent, several, stays := []string(nil), false, false, false
	for i := range w.Needs {
		n := &w.Needs[i]
		switch kind, _, _ := strings.Cut(n.Of[0].String(), ":"); kind {
		case "item":
			if items != nil {
				return m, false
			}
			for _, t := range n.Of {
				if name := nameOf(t); !strings.Contains(name, "{") || name == waterInBottle {
					items = append(items, name)
				}
			}
			if len(items) == 0 {
				return m, false
			}
			m.item, isSpent, several = itemNamed(items...), !n.Stays, n.Count > 1
		case "block":
			if m.on != nil || n.Count != 1 {
				return m, false
			}
			for _, t := range n.Of {
				m.on = append(m.on, nameOf(t))
			}
			stays = n.Stays
		default:
			if n.Of[0].String() != "other:hand" {
				return m, false
			}
		}
	}
	if kind, name, _ := strings.Cut(m.gives, ":"); kind != "block" && kind != "item" || slices.Contains(m.on, name) && kind == "item" && !isSpent {
		return m, false // it does not give itself by the click: the egg of the dragon jumps away and has to fall on a torch
	}
	if several && stays {
		return m, false // the next one would have to be on what has come of the first
	}
	if w.Itself > 0 && m.on == nil { // it spreads from one that is there
		m.on = []string{nameOf(w.Gives[0].Thing)}
	} else if w.Itself > 0 {
		return m, false
	}
	if w.Itself > 0 && firstStates()[m.on[0]].Values("waterlogged") != nil {
		return m, false // most of these spread only under water
	}
	return m, len(m.on) > 0 && !slices.ContainsFunc(m.on, func(name string) bool { return !m.reaches(name) })
}

// reaches is whether the thing does something with such a block, and the bot gets to that without diving.
func (m making) reaches(name string) bool {
	plain, _, _ := strings.Cut(name, "{")
	state := firstStates()[plain]
	return state != nil && (isTaken(state) && m.isVessel() || len(state.Outline) > 0 && state.FluidAmount == 0) || m.isQuenching(name)
}

func (m making) isVessel() bool {
	return m.item.name == "bucket" || m.item.name == "glass_bottle"
}

func (m making) isQuenching(on string) bool {
	return on == "lava" && m.item.name == "water_bucket" && m.gives == "block:obsidian"
}

// usedBlocks are the campfires and all blocks on which the bot uses something: it looks for them, and places its own ones.
var usedBlocks = sync.OnceValue(func() map[string]bool {
	all := map[string]bool{"campfire": true, "soul_campfire": true}
	for _, name := range know.Things() {
		for _, w := range know.To(named(name)) {
			if m, ok := makingBy(w); ok {
				for _, on := range m.on {
					plain, _, _ := strings.Cut(on, "{")
					all[plain] = true
				}
			}
		}
	}
	return all
})

// onNearest does it with the nearest such block that the bot knows of, or with the next one when it does not get there.
func onNearest(j *bot.Job, what string, isRight func(*blocks.State) bool, do func(cell geom.Cell)) {
	var failed *routine.Failed
	for _, cell := range nearestBlocks(j, isRight) {
		if failed = routine.Try(func() { do(cell) }); failed == nil {
			return
		}
		makingLog.Msg("%s", failed.Detail)
		if failed.Reason != routine.NoPath && failed.Reason != routine.Refused { // that one only, such as a plant under a roof
			break
		}
	}
	if failed != nil {
		panic(failed)
	}
	routine.Fail(routine.NotFound, "I do not see %s", what)
}

func nearestBlocks(j *bot.Job, isRight func(*blocks.State) bool) []geom.Cell {
	view, here, wanted := j.Bot.Grid.Freeze(), j.Bot.Body.Position, map[int]bool{}
	for id := range gamedata.StateCount {
		if isRight(blocks.Of(id)) {
			wanted[id] = true
		}
	}
	return routine.Compute(j.Routine, func(ctx context.Context) (found []geom.Cell) {
		for _, column := range view.Columns() {
			away := max(math.Abs(float64(column.X*16+8)-here.X), math.Abs(float64(column.Z*16+8)-here.Z))
			if away > farthestTarget+8 || ctx.Err() != nil {
				continue
			}
			for _, cell := range view.Chunk(column).Find(wanted) {
				if cell.Vec().Distance(here) <= farthestTarget {
					found = append(found, cell)
				}
			}
		}
		slices.SortStableFunc(found, func(a, b geom.Cell) int {
			return cmp.Compare(a.Vec().Distance(here), b.Vec().Distance(here))
		})
		return found[:min(len(found), mostBlocksTried)]
	}).Result()
}

// wantedState is whether a block is one on which the item does this.
func (m making) wantedState(state *blocks.State) bool {
	return slices.ContainsFunc(m.on, func(name string) bool { return isState(state, name) }) &&
		(state.FluidAmount == 0 || state.IsSource())
}

func makeBy(w *know.Way, count int) bot.Order {
	m, _ := makingBy(w)
	return bot.Order{Skill: "make", Args: map[string]any{"thing": m.gives, "count": count}, Title: "make " + m.gives,
		Run: func(j *bot.Job) { m.make(j, count) }}
}

// make so many, at the nearest blocks that are right for it.
func (m making) make(j *bot.Job, count int) {
	defer j.Doing("make %d %s with %s", count, m.gives, m.item.name)()
	for count > 0 {
		m.item.orMissing(j.Bot.Inventory)
		onNearest(j, strings.Join(m.on, " or "), m.wantedState, func(cell geom.Cell) { count -= m.makeAt(j, cell) })
	}
}

// makeAt uses the item on the block until it has come of it, and returns how many.
func (m making) makeAt(j *bot.Job, cell geom.Cell) int {
	b := j.Bot
	if m.isQuenching(b.Grid.At(cell).Name) {
		quench(j, cell)
		return 1
	}
	kind, name, _ := strings.Cut(m.gives, ":")
	isMade := func(state *blocks.State) bool { return kind == "block" && isState(state, name) }
	plain, _, _ := strings.Cut(name, "{")
	isAlong := m.isVessel() && isTaken(b.Grid.At(cell))
	u := use{item: m.item, cell: cell, find: onSide(cell, anySide), along: isAlong, worked: func(o *Outcome) bool {
		return kind == "item" && o.Got[plain] > 0 || slices.ContainsFunc(o.Changed, func(c Change) bool { return isMade(c.After) })
	}}
	if isAlong {
		u.find = toTake(cell)
	}
	for range mostUsesOnBlock {
		out, had := u.try(j), b.Inventory.Counts()[plain]
		if out.Worked {
			return max(1, out.Got[plain])
		}
		for _, e := range out.Came {
			if stack, ok := e.Item(); ok && kind == "item" && stack.Name() == plain {
				pickUp(j, e, nil)
			}
		}
		if got := b.Inventory.Counts()[plain] - had; kind == "item" && got > 0 {
			return got
		}
		if !out.isUsed() { // some need a moment before they are ready
			j.Until(func() bool { return isMade(b.Grid.At(cell)) }, mostTicksToChange, routine.Refused,
				"%s does nothing with %s at %v", m.item.name, b.Grid.At(cell).Name, cell)
			return 1
		}
	}
	routine.Fail(routine.Refused, "so much %s and no %s", m.item.name, name)
	return 0
}

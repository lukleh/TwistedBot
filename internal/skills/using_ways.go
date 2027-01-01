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
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/know"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// What the bot does with using.go: taking and pouring what is in a bucket, cooking on a campfire, and the ways of package know
// that are a use on a block. Which item does what with which block stands there, from the data of the game, and not here.

var makingLog = logbook.Log("MAKING")

const (
	mostTicksToChange = 60  // until water has made obsidian of lava, or a composter is ready
	mostBlocksTried   = 8   // that it goes to
	mostBlocksAsked   = 500 // whether the bot could use them from somewhere
	farthestTarget    = 48  // blocks
	mostUsesInVain    = 30  // one after the other. The smallest chance, for a plant in a composter, is 3 of 10
	cookingTicks      = 600 // on a campfire
	sooner            = 100 // ticks, that it can be by the clock of the bot
	placesOnFire      = 4
	lateForFood       = 100
	waterFlows        = 8 // blocks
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

// orNoRoom fails when there is no room for the item that comes of it: it would fall on the ground. So many at most leave the
// hand before, and make room when they were the last.
func (t inHand) orNoRoom(v *bot.Inventory, result string, leave int) {
	item := protocol.ItemNamed(result)
	for _, stack := range v.Slots[bot.MainSlot:bot.OffhandSlot] {
		if stack.IsEmpty() || stack.Item == item && stack.Count < stack.MaxStack() {
			return
		}
	}
	if slot, ok := v.Best(t.isRight, t.isBetter); !ok || v.Slots[slot].Count > leave {
		routine.Fail(routine.Refused, "I have no room for what comes of %s", t.name)
	}
}

// scoop: fill a bucket or a bottle from a source, from powder snow, from a block with water in it or from a cauldron.
func scoop(j *bot.Job, item inHand, cell geom.Cell) *Outcome {
	item.orMissing(j.Bot.Inventory)
	item.orNoRoom(j.Bot.Inventory, "water_bucket", 1) // all that is filled takes a place of its own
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
// or from above. The bot takes the water back. It returns how many there are now: the water gets to others too.
// [LiquidBlock.shouldSpreadLiquid]
func quench(j *bot.Job, lava geom.Cell) (made int) {
	defer j.Doing("make obsidian of the lava at %v", lava)()
	defer unfinished(j.Bot)() // the water has to come back into the bucket
	b := j.Bot
	if state := b.Grid.At(lava); !state.IsLava || !state.IsSource() {
		routine.Fail(routine.NotFound, "there is no source of lava at %v, but %s", lava, state.Name)
	}
	const water = "water_bucket"
	itemNamed(water).orMissing(b.Inventory)
	before := b.Grid.Freeze()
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
				return countAround(lava, waterFlows, func(c geom.Cell) bool {
					isMade := before.At(c).IsLava && b.Grid.At(c).Name == "obsidian"
					if isMade {
						placesOf(b).hasMade(b, c)
					}
					return isMade
				})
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
	return 0
}

func countAround(cell geom.Cell, most int, isRight func(geom.Cell) bool) (count int) {
	for x := -most; x <= most; x++ {
		for y := -most; y <= most; y++ {
			for z := -most; z <= most; z++ {
				if isRight(cell.Offset(x, y, z)) {
					count++
				}
			}
		}
	}
	return count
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
			find := func(_ *blocks.State, cell geom.Cell) finder { return onCampfire(raw, cell).finder() }
			onNearest(j, "a campfire that burns", blocksWanted{isRight: isLitFire, find: find}, func(cell geom.Cell) { // whose ever it is
				for count > 0 {
					raw.orMissing(j.Bot.Inventory)
					raw.orNoRoom(j.Bot.Inventory, result, count)
					count -= cookOnFire(j, raw, result, min(count, placesOnFire), cell)
				}
			})
		}}
}

// onCampfire is to put one on the campfire. One that is out takes the food too, and never cooks it.
func onCampfire(raw inHand, cell geom.Cell) use {
	return use{item: raw, cell: cell, find: onSide(cell, anySide), on: isLitFire, worked: (*Outcome).isUsed}
}

// cookOnFire what has place on it and what the bot has of it, and pick it up when it falls off. It returns how many. What
// somebody else has put there falls off sooner, and is not for the bot. Only when its own does not come, that has got into one
// stack with the other.
func cookOnFire(j *bot.Job, raw inHand, result string, count int, cell geom.Cell) (placed int) {
	defer j.Doing("cook %s on the campfire at %v", result, cell)()
	b, ready := j.Bot, 0
	for ; placed < count && raw.has(b.Inventory) && onCampfire(raw, cell).try(j).Worked; placed++ {
		if placed == 0 {
			ready = b.Ticks + cookingTicks
		}
	}
	if placed == 0 {
		routine.Fail(routine.Refused, "there is no place on the campfire at %v", cell)
	}
	defer j.WaitingFor(cookingTicks, "%d %s on the campfire at %v", placed, result, cell)()
	had, others, ends := 0, map[int]bool{}, b.Ticks+cookingTicks+lateForFood
	for ; b.Ticks < ready-sooner || b.Inventory.Counts()[result] < had+placed; j.Tick() {
		for _, e := range b.Entities.Near(cell.Vec().Offset(0.5, 0.5, 0.5), entitiesNear) {
			if stack, ok := e.Item(); !ok || stack.Name() != result {
				continue
			} else if b.Ticks < ready-sooner {
				others[e.ID] = true
			} else if !others[e.ID] || b.Ticks > ends-lateForFood/2 {
				pickUp(j, e, nil)
			}
		}
		if b.Ticks < ready-sooner {
			had = b.Inventory.Counts()[result]
		}
		if state := b.Grid.At(cell); !isLitFire(state) {
			routine.Fail(routine.NotFound, "no campfire burns at %v any more, there is %s", cell, state)
		} else if b.Ticks > ends {
			routine.Fail(routine.Refused, "the campfire at %v has not given me %s", cell, result)
		}
	}
	return placed
}

// ---- the ways of package know

// underAir are made only of a block with air above it: not even grass can be there. The bot can see such a block well, and
// the server refuses the use. [HoeItem.onlyIfAirAbove, ShovelItem.useOn, BaseFireBlock.canBePlacedAt]
var underAir = []string{"block:farmland", "block:dirt", "block:dirt_path", "block:fire", "block:soul_fire"}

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
			m.item, isSpent, several = itemNamed(items...).cheapest(), !n.Stays, n.Count > 1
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

// onNearest does it with the nearest such block that the bot could use from somewhere, or with the next one when it does not
// get there.
func onNearest(j *bot.Job, what string, want blocksWanted, do func(cell geom.Cell)) {
	var failed *routine.Failed
	found := nearestBlocks(j, want)
	for _, cell := range found.near {
		if failed = routine.Try(func() { do(cell) }); failed == nil {
			return
		}
		makingLog.Msg("%s", failed.Detail)
		if !slices.Contains([]routine.Reason{routine.NoPath, routine.Refused, routine.NotFound}, failed.Reason) {
			break // that one is no better, such as when the bot has nothing more to use
		}
	}
	if failed != nil {
		panic(failed)
	}
	switch {
	case found.isAny:
		routine.Fail(routine.NoPath, "there is no place from which I could use %s", what)
	case found.isSpared:
		routine.Fail(routine.NotFound, "I see %s only where somebody has built", what)
	}
	routine.Fail(routine.NotFound, "I do not see %s", what)
}

// blocksWanted are those that the bot looks for. What is nil is not asked.
type blocksWanted struct {
	isRight func(*blocks.State) bool
	find    func(*blocks.State, geom.Cell) finder // how it clicks on one of them
	far     float64                               // not beyond that, 0 for farthestTarget
	spares  func(*grid.View, geom.Cell) bool      // what it leaves to others, see sparing.go
	may     func(*grid.View, geom.Cell) bool      // what else has to be right, asked last
}

type blocksFound struct {
	near     []geom.Cell // the nearest first
	isAny    bool        // there are some, also when the bot gets to none
	isSpared bool        // there are some that it leaves to others
}

// nearestBlocks are some of them that the bot can use.
func nearestBlocks(j *bot.Job, want blocksWanted) blocksFound {
	view, here, wanted := j.Bot.Grid.Freeze(), j.Bot.Body.Position, map[int]bool{}
	far := cmp.Or(want.far, farthestTarget)
	for id := range gamedata.StateCount {
		if want.isRight(blocks.Of(id)) {
			wanted[id] = true
		}
	}
	return routine.Compute(j.Routine, func(ctx context.Context) (out blocksFound) {
		var found []geom.Cell
		for _, column := range view.Columns() {
			away := max(math.Abs(float64(column.X*16+8)-here.X), math.Abs(float64(column.Z*16+8)-here.Z))
			if away > far+8 || ctx.Err() != nil {
				continue
			}
			for _, cell := range view.Chunk(column).Find(wanted) {
				if cell.Vec().Distance(here) > far {
					continue
				}
				if isOpen(view, cell) {
					found = append(found, cell)
				} else {
					out.isAny = true
				}
			}
		}
		slices.SortStableFunc(found, func(a, b geom.Cell) int {
			return cmp.Compare(a.Vec().Distance(here), b.Vec().Distance(here))
		})
		asked := 0
		for _, cell := range found {
			if want.spares != nil && want.spares(view, cell) {
				out.isSpared = true
				continue
			}
			out.isAny = true
			if asked++; asked > mostBlocksAsked || len(out.near) == mostBlocksTried || ctx.Err() != nil {
				break
			}
			if (want.find == nil || canUse(ctx, view, cell, want.find(view.At(cell), cell))) && (want.may == nil || want.may(view, cell)) {
				out.near = append(out.near, cell)
			}
		}
		return out
	}).Result()
}

// isOpen is whether the block has a side that is not covered. Most blocks of the ground have none.
func isOpen(view *grid.View, cell geom.Cell) bool {
	return slices.ContainsFunc(normals[:], func(side geom.Cell) bool { return !view.At(cell.Add(side)).IsFull })
}

// canUse is whether there is a place to stand from which the finder finds something.
func canUse(ctx context.Context, view *grid.View, cell geom.Cell, find finder) bool {
	return slices.ContainsFunc(placesAround(ctx, view, cell), func(place *path.Place) bool {
		_, ok := find(view, place.Middle().Offset(0, eyeLevel, 0))
		return ok
	})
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
	find := func(state *blocks.State, cell geom.Cell) finder { return m.use(state, cell).finder() }
	if slices.ContainsFunc(m.on, m.isQuenching) {
		find = nil
	}
	for count > 0 {
		m.item.orMissing(j.Bot.Inventory)
		if item, ok := strings.CutPrefix(m.gives, "item:"); ok {
			leave := 0
			if m.isVessel() {
				leave = 1
			}
			plain, _, _ := strings.Cut(item, "{")
			m.item.orNoRoom(j.Bot.Inventory, plain, leave)
		}
		want := blocksWanted{isRight: m.wantedState, find: find, spares: sparingOf(j.Bot).spares}
		onNearest(j, strings.Join(m.on, " or "), want, func(cell geom.Cell) { count -= m.makeAt(j, cell) })
	}
}

// use of the item on such a block.
func (m making) use(state *blocks.State, cell geom.Cell) use {
	u := use{item: m.item, cell: cell, on: m.wantedState, find: onSide(cell, anySide)}
	if m.isVessel() && isTaken(state) {
		u.along, u.find = true, toTake(cell)
	} else if m.gives == "block:fire" || m.gives == "block:soul_fire" { // which one it is the block under it says
		u.find = onSide(cell, protocol.Up)
	}
	if slices.Contains(underAir, m.gives) {
		find, above := u.find, cell.Offset(0, 1, 0)
		u.find = func(view *grid.View, eyes geom.Vec) (touch, bool) {
			if !view.At(above).IsAir {
				return touch{}, false
			}
			return find(view, eyes)
		}
	}
	u.sneaks = !m.item.mayBeEmpty && needsSneaking(m.item.name, state)
	return u
}

// makeAt uses the item on the block until it has come of it, and returns how many.
func (m making) makeAt(j *bot.Job, cell geom.Cell) int {
	b := j.Bot
	if m.isQuenching(b.Grid.At(cell).Name) {
		return quench(j, cell)
	}
	kind, name, _ := strings.Cut(m.gives, ":")
	isMade := func(state *blocks.State) bool { return kind == "block" && isState(state, name) }
	defer func() { // also when the job ends in the middle of it
		if isMade(b.Grid.At(cell)) {
			placesOf(b).hasMade(b, cell)
		}
	}()
	plain, _, _ := strings.Cut(name, "{")
	u := m.use(b.Grid.At(cell), cell)
	u.worked = func(o *Outcome) bool {
		return kind == "item" && o.Got[plain] > 0 || slices.ContainsFunc(o.Changed, func(c Change) bool { return isMade(c.After) })
	}
	for inVain := 0; inVain < mostUsesInVain; inVain++ {
		out, had := u.try(j), b.Inventory.Counts()[plain]
		if out.Worked {
			for _, c := range out.Changed {
				if isMade(c.After) {
					placesOf(b).hasMade(b, c.Cell)
				}
			}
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
				"%s does not make %s of %s at %v", m.item.name, name, b.Grid.At(cell).Name, cell)
			return 1
		}
		if _, ok := out.at(cell); ok {
			inVain = 0
		}
	}
	routine.Fail(routine.Refused, "so much %s and no %s", m.item.name, name)
	return 0
}

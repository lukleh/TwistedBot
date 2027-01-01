package skills

import (
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Using what the bot holds: on a block, or along its look. What a thing does where is not here, only how to use it and how to
// see what has come of it.
//
// The server answers a use that it refuses too, so the answer says nothing. But all that the use has done comes before the
// answer, and this is what an Outcome has. What the world does by itself comes later, such as water that flows.

const (
	mostAlong    = reachDistance - 0.01 // the server ends the look at 4.5 blocks from the eyes
	changesNear  = 8                    // blocks; other changes have nothing to do with the use
	entitiesNear = 3
	anySide      = protocol.Face(-1)
)

// Outcome of one use.
type Outcome struct {
	Worked        bool // as who has asked wanted it. Otherwise something else has come of it, such as bone meal without luck
	Changed       []Change
	Before, After protocol.Stack // in the hand, with their data: a tool differs only in its wear
	Got           map[string]int // how many more there are of each item in the bag, below 0 for what is used up
	Came          []*bot.Entity  // near the block
	Window        *bot.Window    // that it has opened, or nil
	beside        geom.Cell      // on the side that was clicked: what does not get into the block comes there
}

// Change of a block near the one that was used.
type Change struct {
	Cell          geom.Cell
	Before, After *blocks.State
}

// isUsed is whether the item has gone, or is not as it was. More of the same have only been picked up in the meantime.
func (o *Outcome) isUsed() bool {
	return o.Before != o.After && !(o.Before.Item == o.After.Item && o.After.Count > o.Before.Count)
}

// isAnything is whether something has come of it at all. Elsewhere something can change by itself, and water or lava that
// flows comes by itself everywhere.
func (o *Outcome) isAnything(cell geom.Cell) bool {
	if _, ok := o.at(cell); ok || o.isUsed() || len(o.Came) > 0 || o.Window != nil {
		return true
	}
	c, ok := o.at(o.beside)
	return ok && (c.After.FluidAmount == 0 || c.After.IsSource())
}

// at is how the block in the cell has changed, not ok when it is as it was.
func (o *Outcome) at(cell geom.Cell) (c Change, ok bool) {
	i := slices.IndexFunc(o.Changed, func(c Change) bool { return c.Cell == cell })
	if i < 0 {
		return c, false
	}
	return o.Changed[i], true
}

// becomes is for a use that makes this of the block.
func becomes(cell geom.Cell, isRight func(*blocks.State) bool) func(*Outcome) bool {
	return func(o *Outcome) bool { c, ok := o.at(cell); return ok && isRight(c.After) }
}

// use is all that there is to say about one.
type use struct {
	item   inHand
	cell   geom.Cell
	find   finder
	along  bool // the look, and not a click on the block
	sneaks bool
	on     func(*blocks.State) bool // what the block still has to be right before the click, nil for anything
	worked func(*Outcome) bool      // nil when everything that comes of it is right
}

// finder of where to click, with all that has to be so right before it.
func (u use) finder() finder {
	return func(view *grid.View, eyes geom.Vec) (touch, bool) {
		if u.on != nil && !u.on(view.At(u.cell)) {
			return touch{}, false
		}
		found, ok := u.find(view, eyes)
		if ok && u.harms(found.cell.Add(normals[found.face]), eyes) {
			return touch{}, false
		}
		return found, ok
	}
}

// harms is whether the bot with its eyes there would stand in the fire that comes into the cell, or where the lava from it
// gets to first: beside it and below.
func (u use) harms(cell geom.Cell, eyes geom.Vec) bool {
	harm := geom.CellBox(cell)
	switch {
	case u.along && u.item.name == "lava_bucket":
		harm = harm.Expand(1, 0, 1)
		harm.MinY -= 2 * reachDistance
	case u.item.name != "flint_and_steel" && u.item.name != "fire_charge":
		return false
	}
	height := eyeLevel
	if u.sneaks {
		height = crouchingEyes
	}
	return geom.PlayerBox(eyes.Offset(0, -height, 0)).Collides(harm)
}

// try it once. It fails when the bot has no such item or does not get there, and not when nothing comes of it.
func (u use) try(j *bot.Job) (out *Outcome) {
	u.item.orMissing(j.Bot.Inventory)
	find := u.finder()
	if u.sneaks {
		find = whenSneaking(find)
	}
	if failed := routine.Try(func() {
		again(j, func() {
			reach(j, u.cell, find)
			holdThe(j, u.item)
			out = u.once(j)
		})
	}); failed != nil {
		if state := j.Bot.Grid.At(u.cell); u.on != nil && !u.on(state) && (failed.Reason == routine.NoPath || failed.Reason == routine.Moved) {
			routine.Fail(routine.NotFound, "what I wanted is not at %v any more, there is %s", u.cell, state)
		}
		panic(failed)
	}
	if u.worked == nil {
		out.Worked = out.isAnything(u.cell)
	} else {
		out.Worked = u.worked(out)
	}
	return out
}

// do it once, and fail also when the server refuses it. What was used up in vain is no failure: that is in the Outcome.
func (u use) do(j *bot.Job) *Outcome {
	out := u.try(j)
	if !out.Worked && !out.isUsed() && len(out.Came) == 0 && out.Window == nil {
		routine.Fail(routine.Refused, "the server did not let me use %s at %v", u.item.name, u.cell)
	}
	return out
}

// watcher of the blocks that change.
type watcher struct{ cells []geom.Cell }

func (w *watcher) BlockChanged(cell geom.Cell) { w.cells = append(w.cells, cell) }
func (w *watcher) ColumnReplaced(grid.Column)  {}

func (u use) once(j *bot.Job) *Outcome {
	b := j.Bot
	out, seen, known := &Outcome{}, &watcher{}, map[int]bool{}
	var before *grid.View
	var counts map[string]int
	stop, window := func() {}, b.Inventory.Window
	defer func() { stop() }()
	lookThen(j, u.finder(), u.sneaks, func(now touch, number int) {
		out.beside = now.cell.Add(normals[now.face])
		before, counts, out.Before = b.Grid.Freeze(), b.Inventory.Counts(), b.Inventory.Held()
		stop = b.Grid.Observe(seen)
		for _, e := range b.Entities.All() {
			known[e.ID] = true
		}
		if u.along {
			b.Game.UseItem(number, b.Body.Yaw, b.Body.Pitch)
		} else {
			b.Game.UseItemOn(now.cell, now.face, now.point.Sub(now.cell.Vec()), number)
			b.Game.Punch()
		}
	})
	slices.SortFunc(seen.cells, func(a, b geom.Cell) int {
		if a == b {
			return 0
		} else if a.Less(b) {
			return -1
		}
		return 1
	})
	for _, cell := range slices.Compact(seen.cells) {
		if c := (Change{cell, before.At(cell), b.Grid.At(cell)}); c.Before != c.After && cell.Distance(u.cell) <= changesNear {
			out.Changed = append(out.Changed, c)
		}
	}
	out.After, out.Got = b.Inventory.Held(), moreThan(counts, b.Inventory.Counts())
	for _, e := range b.Entities.Near(u.cell.Vec().Offset(0.5, 0.5, 0.5), entitiesNear) {
		if !known[e.ID] {
			out.Came = append(out.Came, e)
		}
	}
	if b.Inventory.Window != window {
		out.Window = b.Inventory.Window
	}
	return out
}

// ---- where to look

// lookingAt finds where to look so that what the bot looks at is right. Cell is the one that it looks at or through.
func lookingAt(cell geom.Cell, stopsAtSources bool, isRight func(view *grid.View, hit grid.Hit) bool, points ...geom.Vec) finder {
	if len(points) == 0 {
		points = grid.Aims[:]
	}
	return func(view *grid.View, eyes geom.Vec) (touch, bool) {
		if grid.Distance(eyes, cell) > reachDistance {
			return touch{}, false
		}
		for _, point := range points {
			hit, ok := view.Hit(eyes, cell.Vec().Add(point).Sub(eyes).Normalized(), mostAlong, stopsAtSources)
			if ok && isRight(view, hit) {
				return touch{hit.Cell, faceTowards(hit.Side), hit.Point}, true
			}
		}
		return touch{}, false
	}
}

func faceTowards(side geom.Cell) protocol.Face { return protocol.Face(slices.Index(normals[:], side)) }

// onSide of the block, and through a point of it when one is given, counted from its corner. The side is the one that the bot
// sees there: what is put beside the block gets to the cell on this side.
func onSide(cell geom.Cell, side protocol.Face, points ...geom.Vec) finder {
	return lookingAt(cell, false, func(_ *grid.View, hit grid.Hit) bool {
		return hit.Cell == cell && (side == anySide || hit.Side == normals[side])
	}, points...)
}

// toTake is for what a bucket or a bottle can take in the cell.
func toTake(cell geom.Cell) finder {
	return lookingAt(cell, true, func(_ *grid.View, hit grid.Hit) bool { return hit.Cell == cell })
}

// toPour is to look so that it gets into this cell: into what holds water, or beside a block. [BucketItem.use]
func toPour(cell geom.Cell, isWater, sneaks bool) finder {
	return lookingAt(cell, false, func(view *grid.View, hit grid.Hit) bool {
		if isWater && !sneaks && holdsWater(hit.State) {
			return hit.Cell == cell
		}
		return hit.Cell.Add(hit.Side) == cell
	}, append(slices.Clone(grid.Aims[:]), geom.Vec{X: 0.5, Y: -0.5, Z: 0.5})...) // and on a slab below
}

// holdsWater is whether water from a bucket gets into the block itself, also when there is some already.
func holdsWater(state *blocks.State) bool {
	return state.Property("waterlogged") != "" && state.Property("type") != "double"
}

// ---- actions

func UseOn(item string, cell geom.Cell) bot.Order {
	return bot.Order{Skill: "use on", Args: map[string]any{"item_name": item, "coords": cell}, Title: "use " + item + " on the block at " + cell.String(),
		Run: func(j *bot.Job) {
			useOn(j, itemNamed(item).cheapest(), cell, anySide, nil, needsSneaking(item, j.Bot.Grid.At(cell)), nil)
		}}
}

// needsSneaking is whether the click would do something else than use the item there: a chest or a door opens, or the shield
// in the other hand gets it.
func needsSneaking(item string, state *blocks.State) bool {
	return hasWindow(state.Name) || state.Property("open") != "" || leavesToShield(item)
}

// leavesToShield is whether the tool does nothing to a block while there is a shield in the other hand, unless the bot sneaks:
// an axe, a hoe and a shovel. [BlockTransformer.playerHasBlockingItemUseIntent]
func leavesToShield(item string) bool {
	return strings.HasSuffix(item, "_axe") || strings.HasSuffix(item, "_hoe") || strings.HasSuffix(item, "_shovel")
}

func SetState(cell geom.Cell, property, value string) bot.Order {
	return bot.Order{Skill: "set state", Args: map[string]any{"coords": cell, "property": property, "value": value},
		Title: "set " + property + " of the block at " + cell.String() + " to " + value,
		Run:   func(j *bot.Job) { setState(j, cell, property, value, noItem) }}
}

// useOn is a click on the block with the item. Side can be anySide, and the points to click at are counted from the corner of
// the block; none for any. Worked is nil when everything that comes of it is right.
func useOn(j *bot.Job, item inHand, cell geom.Cell, side protocol.Face, points []geom.Vec, sneaks bool, worked func(*Outcome) bool) *Outcome {
	defer j.Doing("use %s on the block at %v", item.name, cell)()
	sneaks = sneaks || leavesToShield(item.name)
	return use{item: item, cell: cell, find: onSide(cell, side, points...), sneaks: sneaks, worked: worked}.do(j)
}

// useAlong is to use the item while the bot looks at what the finder says, such as a bucket: the server itself finds out what
// that is, and does not ask for a block.
func useAlong(j *bot.Job, item inHand, cell geom.Cell, find finder, sneaks bool, worked func(*Outcome) bool) *Outcome {
	defer j.Doing("use %s along the look at %v", item.name, cell)()
	return use{item: item, cell: cell, find: find, along: true, sneaks: sneaks, worked: worked}.do(j)
}

// setState clicks until the block has the value, such as a door, a lever or a repeater. Each click has to change it.
func setState(j *bot.Job, cell geom.Cell, property, value string, hand inHand) {
	defer j.Doing("set %s of the block at %v to %s", property, cell, value)()
	b, find := j.Bot, onBlock(cell)
	values := b.Grid.At(cell).Values(property)
	if !slices.Contains(values, value) {
		routine.Fail(routine.NotFound, "%s at %v has no %s %s", b.Grid.At(cell).Name, cell, property, value)
	}
	is := func() string { return b.Grid.At(cell).Property(property) }
	for range values {
		isChanged := false
		again(j, func() {
			was := is()
			if was == value {
				return
			}
			if was == "" {
				routine.Fail(routine.NotFound, "the block at %v is not there any more", cell)
			}
			reach(j, cell, find)
			holdThe(j, hand)
			use{cell: cell, find: find, on: func(state *blocks.State) bool {
				return state.Property(property) == was // or somebody else has done it, and a click would undo it
			}}.once(j)
			isChanged = is() != was
		})
		if is() == value {
			return
		}
		if !isChanged {
			break
		}
	}
	routine.Fail(routine.Refused, "%s at %v does not get %s %s", b.Grid.At(cell).Name, cell, property, value)
}

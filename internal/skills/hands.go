package skills

import (
	"context"
	"math"
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// The rules are those of the official game: ServerPlayerGameMode.useItemOn and MultiPlayerGameMode of the client.

var usingLog = logbook.Log("USING")

const (
	reachDistance    = 4.5 // from the eyes to the nearest point of the block
	mostAttempts     = 5
	mostAnswerTicks  = 100
	mostLandingTicks = 20
	mostAims         = 3
	pauseTicks       = 5 // between two clicks, or after one that has not worked
	still            = 0.003
)

// Points of a block to aim at: the middle, and near the middle of each side.
var aims = [...]geom.Vec{{X: 0.5, Y: 0.5, Z: 0.5}, {X: 0.5, Y: 0.05, Z: 0.5}, {X: 0.5, Y: 0.95, Z: 0.5},
	{X: 0.5, Y: 0.5, Z: 0.05}, {X: 0.5, Y: 0.5, Z: 0.95}, {X: 0.05, Y: 0.5, Z: 0.5}, {X: 0.95, Y: 0.5, Z: 0.5}}

// touch is a place on a block to click on.
type touch struct {
	cell  geom.Cell
	face  protocol.Face
	point geom.Vec
}

// finder says what to click on from where the eyes are. The world can change while the bot walks and turns, so it is
// asked again right before the click, and also on other threads.
type finder func(view *grid.View, eyes geom.Vec) (touch, bool)

// onBlock is to use the block, or to dig it.
func onBlock(cell geom.Cell) finder {
	return func(view *grid.View, eyes geom.Vec) (touch, bool) {
		hit, point, ok := aimAt(view, eyes, cell, nil)
		return touch{hit.Cell, faceOf(eyes, cell), point}, ok
	}
}

// aimAt is where to look to hit the block, or what the bot may break before it: the block that is hit and the point.
// False when it is too far, or something else is in the way.
func aimAt(view *grid.View, eyes geom.Vec, cell geom.Cell, mayBreak func(grid.Block) bool) (hit grid.Block, point geom.Vec, ok bool) {
	if distanceToBlock(eyes, cell) > reachDistance {
		return hit, point, false
	}
	for _, aim := range aims {
		at := cell.Vec().Add(aim)
		way := at.Sub(eyes)
		block, isHit := view.Ray(eyes, way, min(1, reachDistance/way.Size()), false)
		if !isHit {
			continue
		}
		if block.Cell == cell {
			return block, at, true
		}
		if !ok && mayBreak != nil && mayBreak(block) {
			hit, point, ok = block, at, true
		}
	}
	return hit, point, ok
}

func distanceToBlock(point geom.Vec, cell geom.Cell) float64 {
	low := cell.Vec()
	outside := func(p, low float64) float64 { return max(low-p, 0, p-low-1) }
	return geom.Vec{X: outside(point.X, low.X), Y: outside(point.Y, low.Y), Z: outside(point.Z, low.Z)}.Size()
}

// faceOf the block that the bot sees the most of.
func faceOf(eyes geom.Vec, cell geom.Cell) protocol.Face {
	way := eyes.Sub(cell.Vec().Offset(0.5, 0.5, 0.5))
	choose := func(value float64, more, less protocol.Face) protocol.Face {
		if value > 0 {
			return more
		}
		return less
	}
	switch max(math.Abs(way.X), math.Abs(way.Y), math.Abs(way.Z)) {
	case math.Abs(way.Y):
		return choose(way.Y, protocol.Up, protocol.Down)
	case math.Abs(way.Z):
		return choose(way.Z, protocol.South, protocol.North)
	}
	return choose(way.X, protocol.East, protocol.West)
}

// placesAround are those to stand in from which the block is near enough. Not in water, where the bot swims up and down.
func placesAround(ctx context.Context, view *grid.View, cell geom.Cell) (out []*path.Place) {
	space := path.NewSpace(view)
	radius := int(math.Ceil(reachDistance))
	for x := -radius; x <= radius && ctx.Err() == nil; x++ {
		for z := -radius; z <= radius; z++ {
			for y := -radius - 2; y < radius; y++ {
				at := cell.Offset(x, y, z)
				if x == 0 && z == 0 && y > 0 || distanceToBlock(middle(at).Offset(0, eyeLevel, 0), cell) > reachDistance+1 {
					continue
				}
				if place := space.At(at); place.CanStand && !place.CanHold {
					out = append(out, place)
				}
			}
		}
	}
	return out
}

// standStill: after walking the bot still slides, and would look beside the point that it has chosen. Not on ice for ever.
func standStill(j *bot.Job) {
	for range mostLandingTicks {
		if body := &j.Bot.Body; body.OnGround && math.Hypot(body.Velocity.X, body.Velocity.Z) < still {
			return
		}
		j.Tick()
	}
}

// reach goes where the finder finds something. Not to the cells to keep out of, neither with the head.
func reach(j *bot.Job, cell geom.Cell, find finder, keepOut ...geom.Cell) {
	defer j.Doing("get to where I reach %v", cell)()
	b := j.Bot
	trip, useless := &Trip{}, map[geom.Cell]bool{}
	for range mostAttempts {
		standStill(j)
		isInTheWay := func(cell geom.Cell) bool { return b.Body.Box().Collides(geom.CellBox(cell)) }
		if _, ok := find(&b.Grid.View, b.Body.Eyes()); ok && !slices.ContainsFunc(keepOut, isInTheWay) {
			return
		}
		if here := standsOn(b); here.found {
			useless[here.cell] = true
		}
		view := b.Grid.Freeze()
		cells := routine.Compute(j.Routine, func(ctx context.Context) (cells []geom.Cell) {
			for _, place := range placesAround(ctx, view, cell) {
				if _, ok := find(view, place.Middle().Offset(0, eyeLevel, 0)); ok {
					cells = append(cells, place.Cell)
				}
			}
			return cells
		}).Result()
		trip.Goals = nil
		for _, c := range cells {
			if !useless[c] && !slices.Contains(keepOut, c) && !slices.Contains(keepOut, c.Offset(0, 1, 0)) {
				trip.Goals = append(trip.Goals, c)
			}
		}
		if len(trip.Goals) == 0 {
			routine.Fail(routine.NoPath, "there is no place from which I could reach %v", cell)
		}
		if failed := routine.Try(func() { trip.Go(j) }); failed != nil {
			if failed.Reason == routine.NoPath {
				routine.Fail(routine.NoPath, "cannot get to %v", cell)
			}
			usingLog.Msg("%s", failed.Detail)
			j.Wait(pauseTicks)
		}
	}
	routine.Fail(routine.Stuck, "cannot get to %v", cell)
}

// click is done when the server says that it has done it, whatever that was. The changed blocks have come before.
func click(j *bot.Job, find finder, sneaks bool) { clickThen(j, find, sneaks, func(int) {}) }

// clickThen says the number of the click as soon as it is sent, for who has to know about it also when the job ends
// before the answer.
func clickThen(j *bot.Job, find finder, sneaks bool, onSent func(number int)) {
	b := j.Bot
	chosen, ok := touch{}, false
	if sneaks { // from as low as its eyes will be when it clicks
		chosen, ok = whenSneaking(find)(&b.Grid.View, b.Body.Eyes())
	}
	if !ok {
		chosen, ok = find(&b.Grid.View, b.Body.Eyes())
	}
	if !ok {
		routine.Fail(routine.Moved, "it cannot be reached from here any more")
	}
	hold := func() {
		keys := b.Body.Hold(&b.Grid.View)
		keys.Sneak = keys.Sneak || sneaks
		b.Press(keys)
	}
	var now touch
	for look := 1; ; look++ {
		b.LookAt(chosen.point)
		hold()
		j.Tick() // the server has to know where the bot looks
		now, ok = find(&b.Grid.View, b.Body.Eyes())
		if ok && now.cell == chosen.cell && now.face == chosen.face {
			break
		}
		if !ok || look == mostAims {
			routine.Fail(routine.Moved, "something has changed before the click")
		}
		chosen = now // from where the eyes are now, another side is the one to click on
	}
	hold()
	number := b.NextSequence()
	b.Game.UseItemOn(now.cell, now.face, now.point.Sub(now.cell.Vec()), number)
	b.Game.Punch()
	onSent(number)
	was := b.Grid.At(now.cell)
	j.Until(func() bool { return b.Acknowledged >= number }, mostAnswerTicks, routine.Refused, "the server does not answer")
	if logbook.IsDebugging() {
		logbook.Debug("click").Cell("cell", now.cell).Text("was", was.String()).Text("now", b.Grid.At(now.cell).String()).
			Text("with", b.Inventory.Held().String()).Bool("sneaks", sneaks).End()
	}
}

// whenSneaking is what it finds with its eyes as low as they are then, asked before it sneaks.
func whenSneaking(find finder) finder {
	return func(view *grid.View, eyes geom.Vec) (touch, bool) {
		return find(view, eyes.Offset(0, crouchingEyes-eyeLevel, 0))
	}
}

// again when the bot or a block has moved in the meantime.
func again(j *bot.Job, act func()) {
	for attempt := 1; ; attempt++ {
		failed := routine.Try(act)
		if failed == nil {
			return
		}
		if failed.Reason != routine.Moved || attempt == mostAttempts {
			panic(failed)
		}
		usingLog.Msg("%s", failed.Detail)
		j.Wait(pauseTicks)
	}
}

// setOpen a door, a gate or a trapdoor. They take the click whatever the bot holds.
func setOpen(j *bot.Job, cell geom.Cell, isOpen bool) {
	verb, wanted := "close", "false"
	if isOpen {
		verb, wanted = "open", "true"
	}
	defer j.Doing("%s the door at %v", verb, cell)()
	b := j.Bot
	isDone := func(view *grid.View) bool {
		state := view.At(cell)
		is := state.Property("open")
		if is == "" || state.Name == "barrel" {
			routine.Fail(routine.NotFound, "there is no door at %v, but %s", cell, state.Name)
		}
		return is == wanted
	}
	find := onBlock(cell)
	again(j, func() {
		if isDone(&b.Grid.View) {
			return
		}
		if name := b.Grid.At(cell).Name; name == "iron_door" || name == "iron_trapdoor" {
			routine.Fail(routine.Refused, "the door at %v does not %s by hand", cell, verb)
		}
		reach(j, cell, find)
		click(j, func(view *grid.View, eyes geom.Vec) (touch, bool) {
			if isDone(view) { // by somebody else, a click would undo it
				return touch{}, false
			}
			return find(view, eyes)
		}, false)
		if !isDone(&b.Grid.View) {
			routine.Fail(routine.Refused, "the door at %v does not %s", cell, verb)
		}
	})
	j.Wait(pauseTicks)
}

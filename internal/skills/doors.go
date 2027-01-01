package skills

import (
	"context"
	"math"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Shutting a door on a danger. An open door, gate or trapdoor through which a mob comes is closed when nobody has a way to
// the bot then. Which side is the safe one follows from the ways and the shapes of the blocks, whoever has built it.

const (
	doorRadius    = 6    // blocks to each side, in which it looks for one
	doorHeight    = 3    // the same up and down
	doorLookTicks = 5    // between two looks
	ticksToShut   = 8    // to stand still, look at it and click
	cellsToDoor   = 48   // that the bot looks at for a place to shut it from
	cellsToRoom   = 1000 // in which a mob has to have no way for certain
	firstHold     = 200  // ticks that it waits behind a door that it has shut on a danger, twice as long each time
	longestHold   = 1200
	remembersDoor = 2400 // ticks, then the next time is the first one again
	mostAtDoor    = 600  // ticks that it waits at any door with a danger behind it, when it is not in a hurry
	refusedDoor   = 100  // ticks, for one that did not close
)

// Zombies only break wooden doors, on hard, and then there is a way again. [Zombie.DOOR_BREAKING_PREDICATE, BreakDoorGoal]
// Vindicators open doors in a raid, piglins always. [AbstractIllager.RaiderOpenDoorGoal, AbstractPiglin.applyOpenDoorsAbility]
// Nobody opens gates and trapdoors.
var (
	opensDoors  = map[string]bool{"vindicator": true, "piglin": true, "piglin_brute": true}
	passesWalls = map[string]bool{"enderman": true, "vex": true}
)

// latch is a door that the bot has shut on a danger, or opened.
type latch struct {
	cell         geom.Cell
	dimension    string
	at           int   // tick
	isShut       bool  // on those
	on           []int // the numbers of the mobs, the last time, without those that are gone
	isFeared     bool  // whether the bot could not beat them
	times        int   // that it was shut on the same ones
	refusedUntil int
}

type latches struct{ all []*latch }

// latchesOf the bot that are here and not too old.
func latchesOf(b *bot.Bot) []*latch {
	l := bot.State[latches](b)
	l.all = slices.DeleteFunc(l.all, func(d *latch) bool {
		return d.dimension != b.Dimension.Name || b.Ticks-d.at > remembersDoor
	})
	return l.all
}

// latchOf the door, nil when the bot has done nothing with it, or long ago.
func latchOf(b *bot.Bot, cell geom.Cell) *latch {
	for _, d := range latchesOf(b) {
		if d.cell == cell {
			return d
		}
	}
	return nil
}

func addLatch(b *bot.Bot, cell geom.Cell) *latch {
	d := latchOf(b, cell)
	if d == nil {
		d = &latch{cell: cell, dimension: b.Dimension.Name}
		l := bot.State[latches](b)
		l.all = append(l.all, d)
	}
	d.at = b.Ticks
	return d
}

// shutOn the danger that comes.
func (d *latch) shutOn(coming []foe, isFeared bool) {
	if !d.isOn(coming) {
		d.times = 0
	}
	d.isShut, d.on, d.isFeared, d.times = true, nil, isFeared, d.times+1
	for _, f := range coming {
		d.on = append(d.on, f.ID)
	}
}

func (d *latch) isOn(foes []foe) bool {
	return slices.ContainsFunc(foes, func(f foe) bool { return slices.Contains(d.on, f.ID) })
}

// isHeld is whether it was shut a short time ago. Nil is a door on which the bot has shut nobody.
func (d *latch) isHeld(b *bot.Bot) bool {
	return d != nil && d.isShut && b.Ticks-d.at < min(longestHold, firstHold<<min(d.times-1, 8))
}

// hides is whether somebody whom the bot fears may still be behind it. It does not see through a door, and has forgotten
// them after some seconds.
func (d *latch) hides(b *bot.Bot) bool {
	return d.isHeld(b) && d.isFeared && slices.ContainsFunc(d.on, func(id int) bool { return b.Entities.Get(id) == nil })
}

// forgetAtDoors who is dead or gone from the world around.
func forgetAtDoors(b *bot.Bot, ids []int) {
	for _, d := range latchesOf(b) {
		d.on = slices.DeleteFunc(d.on, func(id int) bool { return slices.Contains(ids, id) })
	}
}

// ---- what is a door, and who comes through it

// opensByHand is whether it is a door, a gate or a trapdoor that the bot can open and close.
func opensByHand(s *blocks.State) bool {
	return s.Property("open") != "" && !strings.HasPrefix(s.Name, "iron_") &&
		(strings.HasSuffix(s.Name, "_door") || strings.HasSuffix(s.Name, "_fence_gate") || strings.HasSuffix(s.Name, "_trapdoor"))
}

// doorCells are the two of a door, and the one of a gate or a trapdoor.
func doorCells(view *grid.View, cell geom.Cell) []geom.Cell {
	if above := cell.Offset(0, 1, 0); isDoor(view.At(cell)) && view.At(above).Name == view.At(cell).Name {
		return []geom.Cell{cell, above}
	}
	return []geom.Cell{cell}
}

// withDoor is the view as it would be with the door open or closed.
func withDoor(view *grid.View, cell geom.Cell, isOpen bool) *grid.View {
	instead := map[geom.Cell]*blocks.State{}
	for _, c := range doorCells(view, cell) {
		instead[c] = view.At(c).With("open", choice(isOpen, "true", "false"))
	}
	return view.With(instead)
}

// openDoorsNear the bot, each by its lower cell.
func openDoorsNear(b *bot.Bot) (doors []geom.Cell) {
	at := b.Body.Position.Cell()
	for x := -doorRadius; x <= doorRadius; x++ {
		for z := -doorRadius; z <= doorRadius; z++ {
			for y := -doorHeight; y <= doorHeight; y++ {
				cell := at.Offset(x, y, z)
				state := b.Grid.At(cell)
				if state.Property("open") == "true" && opensByHand(state) && !(isDoor(state) && state.Property("half") == "upper") {
					doors = append(doors, cell)
				}
			}
		}
	}
	return doors
}

// canCome is whether the mob has a way to the cell, or could have one. Who is small, climbs or flies gets through more
// than the search for a way knows, so for them the place has to be closed on all sides.
func canCome(view *grid.View, f foe, to geom.Cell) bool {
	switch {
	case passesWalls[f.Name]:
		return true
	case f.kind.height < 1 || f.kind == &strangerKind || climbsWalls(f.Entity) || f.Data["baby"] == true:
		air, isAll := airWithin(view, to, mostShutIn, isTight)
		return !isAll || air[f.Position().Cell()]
	}
	start, ok := under(view, f)
	return !ok || wayOfMob(view, f, start, to, cellsToRoom) != path.NoWay
}

// comes is whether the mob has a way to the cell for certain. What is in a cave below has none, or a long one.
func comes(view *grid.View, f foe, to geom.Cell) bool {
	start, ok := under(view, f)
	return ok && wayOfMob(view, f, start, to, comingCells) == path.Found
}

// under is the cell in which it stands, or to which it comes down after a step or a jump.
func under(view *grid.View, f foe) (cell geom.Cell, ok bool) {
	if cell, ok = cellOfMob(view, f.Entity, f.kind); ok {
		return cell, ok
	}
	at := f.Position()
	top := math.Floor(at.Y * 2) // in half blocks: the top of a block or a slab
	for half := top; !ok && half > top-4; half-- {
		at.Y = half / 2
		cell, ok = view.StandingOn(geom.BodyBox(at, f.kind.height, f.kind.width/2))
	}
	return cell, ok
}

func wayOfMob(view *grid.View, f foe, start, to geom.Cell, limit int) path.Outcome {
	query := path.Query{Start: start, Goals: []geom.Cell{to}, MaxCells: limit, For: "whether " + f.Name + " could come to the bot"}
	if !opensDoors[f.Name] {
		query.Price, query.Forbids = asAnAnimal, because(noAnimalOpens)
	}
	return path.Find(context.Background(), view, query).Outcome
}

// isTight is whether not even somebody small gets through.
func isTight(s *blocks.State) bool {
	return s.IsFull || s.Property("open") == "false" && (strings.HasSuffix(s.Name, "_door") || strings.HasSuffix(s.Name, "_trapdoor"))
}

// getsTo is whether the mob can harm somebody who stands in the cell: it comes there, or it shoots from where it is.
func getsTo(view *grid.View, f foe, cell geom.Cell) bool {
	return shootsAt(view, f, cell) || canCome(view, f, cell)
}

func shootsAt(view *grid.View, f foe, cell geom.Cell) bool {
	shooter := lurker{kind: f.kind, at: f.Position()}
	return f.kind.shoots && shooter.seesCell(view, path.NewSpace(view).At(cell))
}

// ticksToCell is how soon the mob can be in the cell at most, straight ahead.
func ticksToCell(f foe, cell geom.Cell) float64 {
	return max(0, distanceToBlock(f.Position(), cell)-f.kind.width/2) / f.kind.pace(f.Entity)
}

// ---- shutting it

// shutting is what the bot could do: go there and close the door.
type shutting struct {
	door geom.Cell
	way  []geom.Cell // empty when it can do it from where it is
}

// shutOut closes the door through which they would come, when there is one. False when nothing was done. That goes
// before fighting too, but the bot does not run to a door from who it can beat, and does not hide from them behind one
// that it has opened itself or shut before.
func (c *combat) shutOut(foes []foe) bool {
	j, b := c.j, c.j.Bot
	if c.shutAgain > b.Ticks {
		return false
	}
	c.shutAgain = b.Ticks + doorLookTicks
	doors := openDoorsNear(b)
	here := standsOn(b)
	if len(doors) == 0 || !here.found {
		return false
	}
	coming := slices.DeleteFunc(slices.Clone(foes), func(f foe) bool { return !getsTo(&b.Grid.View, f, here.cell) })
	if len(coming) == 0 {
		return false
	}
	chosen, why := chooseDoor(b, here.cell, doors, coming)
	if why != "" {
		if why != c.leftOpen {
			dangerLog.Msg("%s", why)
		}
		c.leftOpen = why
		return false
	}
	c.dropWay("it shuts a door")
	if len(chosen.way) > 0 {
		isLate := false
		isThere := runAlong(j, chosen.way, true, func() bool {
			isLate = isLateFor(chosen.door, coming, ticksToShut)
			return isLate
		})
		if !isThere || isLate || !canShut(b, chosen.door, b.Body.Box(), b.Body.Eyes()) {
			return true
		}
	}
	if failed := routine.Try(func() { setOpen(j, chosen.door, false) }); failed != nil {
		dangerLog.Msg("%s", failed.Detail)
		addLatch(b, chosen.door).refusedUntil = b.Ticks + refusedDoor
		return true
	}
	addLatch(b, chosen.door).shutOn(coming, !canWin(b, coming) || hasOwnCreeper(b, coming))
	dangerLog.Msg("I have shut the door at %v on the %s", chosen.door, coming[0].Name)
	if here = standsOn(b); !here.found {
		return true
	}
	for _, f := range foes {
		if b.Entities.Get(f.ID) == f.Entity && !getsTo(&b.Grid.View, f, here.cell) {
			known := c.d.of(f.Entity)
			known.shutOutUntil, known.shutOutBy = b.Ticks+harmlessTicks, chosen.door
		}
	}
	return true
}

// isShutOut is whether a door that the bot has shut on it still keeps it out.
func (a *acquaintance) isShutOut(b *bot.Bot) bool {
	return a.shutOutUntil > b.Ticks && b.Grid.At(a.shutOutBy).Property("open") == "false"
}

// canShut is whether the bot reaches the door from there and is not in it.
func canShut(b *bot.Bot, door geom.Cell, body geom.Box, eyes geom.Vec) bool {
	for _, cell := range doorCells(&b.Grid.View, door) {
		if body.Collides(geom.CellBox(cell)) {
			return false
		}
	}
	_, ok := onBlock(door)(&b.Grid.View, eyes)
	return ok
}

func isLateFor(door geom.Cell, coming []foe, ticks float64) bool {
	return slices.ContainsFunc(coming, func(f foe) bool { return ticksToCell(f, door) < ticks })
}

// chooseDoor and the place behind it that is the nearest one. The reason is why the bot leaves all of them open.
func chooseDoor(b *bot.Bot, start geom.Cell, doors []geom.Cell, coming []foe) (chosen shutting, why string) {
	view, foes := &b.Grid.View, lurkersOf(coming)
	wins := canWin(b, coming) && !hasOwnCreeper(b, coming)
	closed := map[geom.Cell]*grid.View{}
	why = "no door is worth shutting: they would come all the same"
	doors = slices.DeleteFunc(doors, func(door geom.Cell) bool {
		no := ""
		d := latchOf(b, door)
		closed[door] = withDoor(view, door, false)
		switch {
		case d != nil && d.refusedUntil > b.Ticks:
			no = "it did not close"
		case wins && d != nil:
			no = "the bot can beat who is there"
		case isSomebodyIn(b, door):
			no = "somebody stands in it"
		case isLateFor(door, coming, ticksToShut):
			no = "they are there before it is shut"
		case isCommanderLeftOut(b, closed[door], coming):
			no = b.Commander.Name + " needs help outside"
		}
		if no != "" {
			why = "I leave the door at " + door.String() + " open: " + no
		}
		return no != ""
	})
	if len(doors) == 0 {
		return chosen, why
	}
	leads := func(from, to *path.Place) bool {
		return slices.ContainsFunc(foes, func(l lurker) bool { return leadsPast(&l, from.Middle(), to.Middle()) })
	}
	reach := path.Flood(context.Background(), view, path.Query{Start: start, MaxCells: cellsToDoor, For: "to shut a door",
		Price: func(from, to *path.Place) float64 {
			if to.Block.IsClosedDoor || leads(from, to) {
				return math.Inf(1)
			}
			return 0
		}, Forbids: because("it leads past a mob or through a closed door")})
	try := func(place *path.Place, body geom.Box, eyes geom.Vec, ticks float64) (door geom.Cell, ok bool) {
		for _, door := range doors {
			if canShut(b, door, body, eyes) && !isLateFor(door, coming, ticks+ticksToShut) &&
				!slices.ContainsFunc(coming, func(f foe) bool { return getsTo(closed[door], f, place.Cell) }) {
				return door, true
			}
		}
		return door, false
	}
	for place, cost := range reach.All() {
		if place.Cell == start {
			if door, ok := try(place, b.Body.Box(), b.Body.Eyes(), 0); ok {
				return shutting{door: door}, ""
			}
		}
		if wins {
			return chosen, "I shut no door: the bot can beat who is there"
		}
		if !place.CanStand || place.CanHold {
			continue
		}
		at := place.Middle()
		if door, ok := try(place, geom.BodyBox(at, geom.PlayerHeight, geom.PlayerRadius), at.Offset(0, eyeLevel, 0), (cost+1)/sprintPace); ok {
			return shutting{door, reach.WayTo(place.Cell)}, ""
		}
	}
	return chosen, why
}

// isSomebodyIn the door: it would shut them in its middle.
func isSomebodyIn(b *bot.Bot, door geom.Cell) bool {
	cells := doorCells(&b.Grid.View, door)
	return slices.ContainsFunc(b.Entities.All(), func(e *bot.Entity) bool {
		body := e.Box()
		return isAlive[e.Type] && slices.ContainsFunc(cells, func(c geom.Cell) bool { return body.Collides(geom.CellBox(c)) })
	})
}

// isCommanderLeftOut is whether they would be outside with a monster that goes for them, and the bot would help. Its own
// life comes first.
func isCommanderLeftOut(b *bot.Bot, closed *grid.View, coming []foe) bool {
	commander := b.Commander.Entity()
	if commander == nil || !isStrong(b) || hasOwnCreeper(b, coming) {
		return false
	}
	_, cell, ok := placeOf(b, commander)
	return slices.ContainsFunc(b.Entities.All(), func(e *bot.Entity) bool {
		f, isDanger, _ := judgeForCommander(b, commander, e)
		return isDanger && e.Position().Distance(commander.Position()) <= f.kind.notice && (!ok || getsTo(closed, f, cell))
	})
}

// isStrong enough to go out for the commander, whether or not it would win from where it stands: there is no room to
// fight in a door.
func isStrong(b *bot.Bot) bool {
	return healthOf(b) > wellHealth && bestWeapon(itemsCarried(b)).name != ""
}

// isNearerToCommander than to the bot. A creeper goes for the nearest one, but never for who plays in creative.
func isNearerToCommander(b *bot.Bot, f foe) bool {
	return isNearCommander(b, f.Entity) &&
		f.Position().Distance(b.Commander.Entity().Position()) < f.Position().Distance(b.Body.Position)
}

// hasOwnCreeper is whether one of them goes for the bot. One that is near the commander too is a matter for both: the bot
// stands between them when it fights.
func hasOwnCreeper(b *bot.Bot, foes []foe) bool {
	return slices.ContainsFunc(foes, func(f foe) bool {
		return f.kind.explodes && !isNearerToCommander(b, f) &&
			(!isNearCommander(b, f.Entity) || f.Position().Distance(b.Commander.Entity().Position()) > f.kind.notice)
	})
}

// ---- opening it again

// waitAtDoor before the bot opens it, as long as a danger is right behind it. Who goes to somebody only waits for one on
// which it has just had to shut the door. Not for ever: then it has to try it.
func (t *Trip) waitAtDoor(j *bot.Job, door geom.Cell) {
	since, what := j.Bot.Ticks, ""
	defer j.WaitingFor(longestHold, "%s to go away from the door at %v", routine.Changing(func() string { return what }), door)()
	for {
		if what = holdsShut(j.Bot, door, since, t.Near != nil); what == "" {
			return
		}
		if j.Bot.Ticks == since {
			dangerLog.Msg("I wait for the %s to go away from the door at %v", what, door)
		}
		j.Wait(doorLookTicks)
	}
}

// holdsShut is what the bot waits for, empty when it can open the door. Since is when it has begun to wait.
func holdsShut(b *bot.Bot, door geom.Cell, since int, isUrgent bool) string {
	d := latchOf(b, door)
	if d.hides(b) {
		return "danger"
	}
	waits := !isUrgent && b.Ticks-since < mostAtDoor
	if !d.isHeld(b) && !waits {
		return ""
	}
	if foes := dangersBehind(b, door); len(foes) > 0 && (waits || d.isOn(foes)) {
		return foes[0].Name
	}
	return ""
}

// isBarred is whether the bot does not open the door for the commander either, because its own life comes first.
func isBarred(b *bot.Bot, door geom.Cell) bool {
	return latchOf(b, door).hides(b) || len(dangersBehind(b, door)) > 0
}

// dangersBehind are those who would get to the bot if the door was open, as far as it knows, and do not now. None when it
// can beat them, and a creeper that is at the commander does not keep it in.
func dangersBehind(b *bot.Bot, door geom.Cell) (found []foe) {
	here := standsOn(b)
	if !here.found || !isMortal(b) {
		return nil
	}
	var open *grid.View
	for _, e := range b.Entities.All() {
		kind, at := mobKinds[e.Type], e.Position()
		if kind == nil || isDying(e) || isCalm(b, e, kind) && dangersOf(b).about(e).hasHitUntil <= b.Ticks ||
			distanceToBlock(at, door) > kind.notice {
			continue
		}
		if open == nil {
			open = withDoor(&b.Grid.View, door, true)
		}
		f := foe{Entity: e, kind: kind, distance: at.Distance(b.Body.Position)}
		if kind.explodes && isNearerToCommander(b, f) && isStrong(b) {
			continue
		}
		if (shootsAt(open, f, here.cell) || comes(open, f, here.cell)) && !getsTo(&b.Grid.View, f, here.cell) {
			found = append(found, f)
		}
	}
	if hasCreeper := slices.ContainsFunc(found, func(f foe) bool { return f.kind.explodes }); !hasCreeper && canWin(b, found) {
		return nil
	}
	return found
}

// shutGate is one that the bot has shut and through which it finds no way, because its ways lead only through doors.
func shutGate(b *bot.Bot) *latch {
	for _, d := range latchesOf(b) {
		state := b.Grid.At(d.cell)
		if d.isShut && !state.IsClosedDoor && opensByHand(state) && state.Property("open") == "false" &&
			d.cell.Vec().Distance(b.Body.Position) <= 2*doorRadius {
			return d
		}
	}
	return nil
}

// openGateAgain is a need: the bot leaves it as it was, when the danger is gone. With an order it has to get out some time.
func openGateAgain(b *bot.Bot) func(*bot.Job) {
	d := shutGate(b)
	if d == nil {
		return nil
	}
	since := b.Ticks
	if _, hasOrder := b.Jobs.Command(); hasOrder {
		since = d.at
	}
	if holdsShut(b, d.cell, since, false) != "" {
		return nil
	}
	return func(j *bot.Job) { setOpen(j, d.cell, true) }
}

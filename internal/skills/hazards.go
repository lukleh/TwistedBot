package skills

import (
	"fmt"
	"math"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/physics"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Getting out of fire and lava, putting out the flames and coming up for air.
//
// Recorded on the official server: after fire and lava the bot burns on, 1 of 20 health every 20 ticks, for 15 seconds
// after lava and 8 after fire, or until it gets into water. It holds its breath for 300 ticks, then drowning takes 2
// every 20 ticks.

var hazardsLog = logbook.Log("HAZARDS")

const (
	onFire          = 1  // bit of the flags
	foreseenBurning = 60 // ticks; lava kills in 50
	safeTicks       = 3  // out of it, on the ground
	keptTicks       = 5  // then it looks again
	mostHazardTicks = 600
	waterNear       = 8  // blocks
	mostWayToWater  = 20 // steps
	hazardPatience  = 100
	waysOut         = 8
	shore           = 10 // blocks

	airUnknown    = 200 // ticks, when it knows of no air
	airReserve    = 40
	ticksToSwim   = 10 // a block
	mostWaterSeen = 3000
)

// hazards is what the bot remembers of them.
type hazards struct {
	here         geom.Cell // the cell of the bot in the last tick, and where lava was beside it, a bit for each place
	lava         uint8
	isKnown      bool
	comesFrom    []geom.Cell // the cells beside the bot into which lava came last
	noWaterUntil int
	noAirUntil   int
}

func hazardsOf(b *bot.Bot) *hazards { return bot.State[hazards](b) }

func findHazard(b *bot.Bot) *bot.Order {
	if !isMortal(b) {
		return nil
	}
	h, hot := hazardsOf(b), isHot(b)
	isComing := h.isLavaComing(b)
	switch {
	case harmAt(&b.Grid.View, b.Body.Box(), hot) > 0 || isComing && hot:
		return &bot.Order{Skill: "get out", Title: "get out of here", Run: getOutOfHarm}
	case h.noAirUntil <= b.Ticks && isShortOfAir(b):
		return &bot.Order{Skill: "come up", Title: "come up for air", Run: comeUp}
	case h.noWaterUntil <= b.Ticks && isBurning(b):
		return &bot.Order{Skill: "put out the flames", Title: "put out the flames", Run: putOutFlames}
	}
	return nil
}

func isBurning(b *bot.Bot) bool {
	flags, _ := b.Status.Data["shared_flags"].(int)
	return flags&onFire != 0 && isHot(b)
}

// isLavaComing: it has just come beside the bot, which stands there. The next step of it is to the bot, in 30 ticks.
// Lava that was there before does not matter, or digging beside a lake would never end.
func (h *hazards) isLavaComing(b *bot.Bot) bool {
	here, lava, came := b.Body.Position.Cell(), uint8(0), []geom.Cell(nil)
	for i, side := range sidesOfCell {
		for up := range 2 {
			if cell, place := here.Add(side).Offset(0, up, 0), uint8(1)<<(2*i+up); b.Grid.At(cell).IsLava {
				if lava |= place; h.lava&place == 0 {
					came = append(came, cell)
				}
			}
		}
	}
	isNew := h.isKnown && h.here == here && len(came) > 0
	if isNew {
		h.comesFrom = came
	}
	h.here, h.lava, h.isKnown = here, lava, true
	return isNew
}

// ---- out of it

// wayOut are the keys that the bot holds.
type wayOut struct {
	keys physics.Keys
	hurt float64 // health
	fall float64 // the part of it that a fall costs
}

// bestWayOut costs the least health, by the physics. Not ok when none is foreseen that the bot survives.
func bestWayOut(b *bot.Bot) (best wayOut, ok bool) {
	best.hurt = healthOf(b) + 1 // it can heal a little on the way
	view, hot := &b.Grid.View, isHot(b)
	for _, jumps := range [2]bool{false, true} {
		for i := range waysOut {
			angle := float64(i) * 2 * math.Pi / waysOut
			keys := physics.Keys{Direction: geom.Vec2{X: math.Cos(angle), Z: math.Sin(angle)}, Jump: jumps}
			if hurt, fall := foreseeHarm(view, b.Body, keys, hot, best.hurt); hurt < best.hurt {
				best, ok = wayOut{keys, hurt, fall}, true
			}
		}
	}
	return best, ok
}

// foreseeHarm is how much health it costs to go there until the bot is out of it, infinite when that is not less than
// enough. A fall costs what it does on the server; one into water costs nothing.
func foreseeHarm(view *grid.View, body physics.Body, keys physics.Keys, hot bool, enough float64) (hurt, fall float64) {
	out, burns := 0, 0.0
	for range foreseenBurning {
		fallen, y := body.FallDistance, body.Position.Y
		body.Tick(view, keys)
		if body.OnGround {
			lost := max(0, math.Ceil(fallen+max(0, y-body.Position.Y)-safeFallHeight-geom.Tolerance))
			hurt, fall = hurt+lost, fall+lost
		}
		harm := harmAt(view, body.Box(), hot)
		hurt += harm + 0.001 // of two ways the shorter one
		switch {
		case harm >= lavaHarm:
			burns = 1
		case harm > 0:
			burns = max(burns, 0.5)
		}
		if hurt >= enough {
			return math.Inf(1), 0
		}
		if out++; harm > 0 {
			out = 0
		}
		water, _ := physics.Fluids(view, body.Box())
		if water > 0 {
			burns = 0
		}
		if out >= safeTicks && (body.OnGround || water > 0) {
			return hurt + burns, fall
		}
	}
	return math.Inf(1), 0
}

// towardsShore is for when it is too far to foresee: straight to the nearest place where one can stand.
func towardsShore(b *bot.Bot) physics.Keys {
	here, view := b.Body.Position.Cell(), &b.Grid.View
	nearest, least := geom.Cell{}, math.Inf(1)
	for x := -shore; x <= shore; x++ {
		for z := -shore; z <= shore; z++ {
			for y := -1; y <= 2; y++ {
				cell := here.Offset(x, y, z)
				at, above := view.At(cell), view.At(cell.Offset(0, 1, 0))
				if !view.At(cell.Offset(0, -1, 0)).IsFull || len(at.Collision)+len(above.Collision) > 0 ||
					at.IsHarmful || above.IsHarmful {
					continue
				}
				if distance := cell.Distance(here); distance < least {
					nearest, least = cell, distance
				}
			}
		}
	}
	keys := physics.Keys{Jump: true}
	if !math.IsInf(least, 1) {
		to := middle(nearest)
		keys.Direction = geom.Vec2{X: to.X - b.Body.Position.X, Z: to.Z - b.Body.Position.Z}.Normalized()
	}
	return keys
}

func getOutOfHarm(j *bot.Job) {
	getUp(j.Bot)
	b := j.Bot
	touches := func() bool { return harmAt(&b.Grid.View, b.Body.Box(), isHot(b)) > 0 }
	isCarried := func() bool {
		water, _ := physics.Fluids(&b.Grid.View, b.Body.Box())
		return b.Body.OnGround || water > 0
	}
	if !touches() {
		leaveTheLava(j)
		return
	}
	for ticks := 0; ticks < mostHazardTicks; {
		keys := towardsShore(b)
		best, ok := bestWayOut(b)
		water, lava := physics.Fluids(&b.Grid.View, b.Body.Box())
		canStay := b.Body.OnGround && water+lava == 0 // not when it bobs above the lava
		switch {
		case canStay && (!ok || best.fall > 0) && hitTheFire(j): // what stays after the blow is better than the fall
			keys = physics.Keys{}
		case ok:
			keys = best.keys
		case canStay:
			keys = physics.Keys{}
		}
		for range keptTicks {
			b.Press(keys)
			j.Tick()
			if ticks++; !touches() && isCarried() {
				return
			}
		}
	}
	routine.Fail(routine.Stuck, "cannot get out of here")
}

// hitTheFire: it goes out with one blow. For when there is an abyss on every side. False when nothing there does.
func hitTheFire(j *bot.Job) bool {
	b := j.Bot
	for _, block := range b.Grid.BlocksIn(b.Body.Box()) {
		if harmOf(block.State, isHot(b)) == 0 || block.State.Hardness != 0 {
			continue
		}
		if _, point, ok := aimAt(&b.Grid.View, b.Body.Eyes(), block.Cell, nil); ok {
			dig(j, block.Cell, point, always)
			return true
		}
	}
	return false
}

// leaveTheLava for the nearest cell that has none around. Under the ground it would only follow the bot and fill what it
// has dug, so there a block goes where it comes in. So it is also when there is no way.
func leaveTheLava(j *bot.Job) {
	view, here := &j.Bot.Grid.View, standsOn(j.Bot)
	if !here.found {
		return
	}
	if isUnderGround(view, here.cell) && shutsLavaOut(j) {
		return
	}
	var cells []geom.Cell
	for x := -6; x <= 6; x++ {
		for y := -1; y <= 1; y++ {
			for z := -6; z <= 6; z++ {
				cell := here.cell.Offset(x, y, z)
				if len(view.At(cell.Offset(0, -1, 0)).Collision) > 0 && !hasNear(view, cell, func(s *blocks.State) bool { return s.IsLava }) {
					cells = append(cells, cell)
				}
			}
		}
	}
	result := Search(j, path.Query{Start: here.cell, Goals: cells})
	if result.Outcome != path.Found {
		if shutsLavaOut(j) {
			return
		}
		routine.Fail(routine.NoPath, "lava comes and I have nowhere to go")
	}
	runAlong(j, result.Way, true, func() bool { return harmAt(view, j.Bot.Body.Box(), true) > 0 })
}

// lavaStuff does not burn.
var lavaStuff = wallStuff([]string{"cobblestone", "cobbled_deepslate", "netherrack", "dirt"})

// shutsLavaOut with a block in each cell beside the bot into which it has just come. False when it cannot.
func shutsLavaOut(j *bot.Job) bool {
	b := j.Bot
	for _, cell := range hazardsOf(b).comesFrom {
		if !b.Grid.At(cell).IsLava {
			continue
		}
		item := itemFor(b, lavaStuff)
		if item == "" {
			return false
		}
		if failed := routine.Try(func() { place(j, item, cell) }); failed != nil {
			hazardsLog.Msg("I do not shut the lava out at %v: %s", cell, failed.Detail)
			return false
		}
		hazardsLog.Msg("I have shut the lava out at %v with %s", cell, item)
	}
	return true
}

// shutsOutWhatFlows from a place that the bot could not see before it has dug the block: lava in a tunnel goes the same way as
// the bot, and quicker. A block goes back where the other one was. It says what it has found, nothing when all is dry.
func shutsOutWhatFlows(j *bot.Job, dug geom.Cell) string {
	b := j.Bot
	name, at := "", dug
	for _, side := range [...]geom.Cell{{}, {Y: 1}, {X: 1}, {X: -1}, {Z: 1}, {Z: -1}} { // from below nothing comes
		if state := b.Grid.At(dug.Add(side)); state.FluidAmount > 0 {
			name, at = state.Name, dug.Add(side)
			break
		}
	}
	if name == "" {
		return ""
	}
	item := itemFor(b, lavaStuff)
	if item == "" {
		return fmt.Sprintf("%s flows in at %v and I have nothing to shut it out", name, at)
	}
	if failed := routine.Try(func() { place(j, item, dug) }); failed != nil {
		return fmt.Sprintf("%s flows in at %v and I do not shut it out: %s", name, at, failed.Detail)
	}
	placesOf(b).hasLaid(b, dug) // else it takes it for one of a player, and lays nothing beside it to come out
	return fmt.Sprintf("there was %s at %v, I have shut it out with %s", name, at, item)
}

func hasNear(view *grid.View, cell geom.Cell, is func(*blocks.State) bool) bool {
	for x := -2; x <= 2; x++ {
		for z := -2; z <= 2; z++ {
			for up := range 2 {
				if is(view.At(cell.Offset(x, up, z))) {
					return true
				}
			}
		}
	}
	return false
}

// ---- the flames

func putOutFlames(j *bot.Job) {
	getUp(j.Bot)
	b := j.Bot
	here := lands(j)
	var cells []geom.Cell
	for x := -waterNear; x <= waterNear; x++ {
		for y := -3; y < 3; y++ {
			for z := -waterNear; z <= waterNear; z++ {
				if cell := here.Offset(x, y, z); b.Grid.At(cell).IsWater {
					cells = append(cells, cell)
				}
			}
		}
	}
	way := []geom.Cell(nil)
	if len(cells) > 0 {
		way = Search(j, path.Query{Start: here, Goals: cells}).Way
	}
	if len(way) == 0 || len(way) > mostWayToWater {
		hazardsLog.Msg("there is no water near")
		hazardsOf(b).noWaterUntil = b.Ticks + hazardPatience
		return
	}
	runAlong(j, way, true, func() bool { return !isBurning(b) })
	j.Until(func() bool { return !isBurning(b) }, 20, routine.Refused, "I still burn")
}

// ---- air

// effectsForWater are those with which the bot needs no air.
var effectsForWater = []string{"water_breathing", "conduit_power"}

func isUnderWater(b *bot.Bot) bool { return b.Grid.At(b.Body.Eyes().Cell()).IsWater }

// isShortOfAir is whether the bot has to go up now to come there in time. Near the air that is late, so what it does in
// shallow water is not interrupted; deep down it is early.
func isShortOfAir(b *bot.Bot) bool {
	if !isUnderWater(b) {
		return false
	}
	for _, effect := range effectsForWater {
		if _, ok := b.Status.Effects[effect]; ok {
			return false
		}
	}
	needs := airUnknown
	if way := wayToAir(&b.Grid.View, b.Body.Eyes().Cell()); way != nil {
		needs = airReserve + ticksToSwim*len(way)
	}
	return b.Status.Air() < needs
}

// wayToAir are the cells of water from the head to the nearest one with air. Nil when there is none.
func wayToAir(view *grid.View, start geom.Cell) []geom.Cell {
	from, waiting := map[geom.Cell]geom.Cell{start: start}, []geom.Cell{start}
	for i := 0; i < len(waiting) && len(from) < mostWaterSeen; i++ {
		cell := waiting[i]
		for _, side := range [...]geom.Cell{{Y: 1}, {X: 1}, {X: -1}, {Z: 1}, {Z: -1}, {Y: -1}} {
			there := cell.Add(side)
			state := view.At(there)
			if _, ok := from[there]; ok || len(state.Collision) > 0 || state.IsHarmful {
				continue
			}
			from[there] = cell
			if !state.IsWater {
				way := []geom.Cell{there}
				for from[way[0]] != start {
					way = append([]geom.Cell{from[way[0]]}, way...)
				}
				return way
			}
			if len(view.At(there.Offset(0, -1, 0)).Collision) == 0 { // there is room for the legs
				waiting = append(waiting, there)
			}
		}
	}
	return nil
}

func comeUp(j *bot.Job) {
	getUp(j.Bot)
	b := j.Bot
	way := wayToAir(&b.Grid.View, b.Body.Eyes().Cell())
	if way == nil {
		hazardsOf(b).noAirUntil = b.Ticks + hazardPatience
		routine.Fail(routine.NoPath, "there is no way to the air")
	}
	for range mostHazardTicks {
		if !isUnderWater(b) || len(way) == 0 {
			return
		}
		head, target := b.Body.Eyes(), way[0].Vec().Offset(0.5, 0.5, 0.5)
		across := math.Hypot(target.X-head.X, target.Z-head.Z)
		if across < 0.2 && math.Abs(target.Y-head.Y) < 0.4 && len(way) > 1 {
			way = way[1:]
			continue
		}
		b.Press(physics.Keys{Direction: b.Body.SteerTo(&b.Grid.View, target.X, target.Z, false), Jump: target.Y > head.Y-0.1})
		j.Tick()
	}
}

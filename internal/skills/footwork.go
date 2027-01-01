package skills

import (
	"fmt"
	"math"
	"slices"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/physics"
)

// The next step among monsters. The physics says where the bot would be with some keys in the next half of a second, the
// mobs are thought to go straight for it, and the keys with which it loses the least are the ones to press. So edges,
// walls, fire and arrows need no rules of their own.

const (
	foreseenTicks  = 14
	foreseenLater  = 40   // more, to know how a fall ends
	directions     = 16   // in which the bot can step
	mostFoes       = 12   // the nearest ones
	swordReach     = 3    // blocks, from the eyes to the body of the mob [Attributes.ENTITY_INTERACTION_RANGE]
	clawReach      = 0.83 // from the sides of its body to those of the bot [Mob.DEFAULT_ATTACK_REACH]
	safeFallHeight = 3
	fuseTicks      = 30  // of a creeper
	swellFrom      = 3   // blocks: it begins there [SwellGoal]
	swellEnds      = 7   // and ends there
	creeperKeepOff = 3.2 // it can be hit from there, and does not swell yet
	explosionEnds  = 6
	arrowSpeed     = 1.6  // blocks in a tick
	arrowMisses    = 0.8  // blocks beside where it was aimed at
	drawTicks      = 20   // to draw the bow
	arrowWidth     = 0.3  // it also hits who is so near to it [ProjectileUtil.getEntityHitResult]
	knockedBack    = 1.5  // blocks, by a blow of the bot [LivingEntity.knockback]
	aStep          = 0.01 // better none than one that is not worth it
)

// around are the directions, and no step at all as the first of them.
var around = func() (out [directions + 1]geom.Vec2) {
	for i := range directions {
		angle := float64(i) * 2 * math.Pi / directions
		out[i+1] = geom.Vec2{X: math.Cos(angle), Z: math.Sin(angle)}
	}
	return out
}()

// ghost is a mob as the bot foresees it.
type ghost struct {
	kind     *mobKind
	at       geom.Vec
	pace     float64
	swelling int
	isSwell  bool
	hits     bool // it has got to the bot already
	shootsIn int  // ticks, -1 for not soon
	aim      geom.Vec
	arrives  int
	isStruck bool // the bot has hit it
}

// outlook is what the bot knows when it chooses a step.
type outlook struct {
	view      *grid.View
	food      int
	isHot     bool // fire and lava hurt it
	foes      []ghost
	arrows    []arrow
	target    int // among the foes that the bot wants to hit, -1 for none
	readyIn   int // ticks until the next blow has its full strength
	flees     bool
	commander *geom.Vec // whom the bot does not want to draw the mobs to
	shields   bool      // it wants to stand between the commander and the target, to throw that back from there
}

// press is what the bot does in the next ticks, as a function of where it is then.
type press func(body *physics.Body) physics.Keys

// step ahead by one tick, as Bot.Tick does it.
func (o *outlook) step(body *physics.Body, keys physics.Keys) {
	if keys.Sprint && !body.CanSprint(o.view, keys, o.food) {
		keys.Sprint = false
	}
	body.Tick(o.view, keys)
}

// cost of what the bot would do: the health that it expects to lose, and a little for each thing that it does not like.
func (o *outlook) cost(body physics.Body, next press) (harm, unease float64) {
	var enough [mostFoes]ghost
	foes := append(enough[:0], o.foes...)
	fallen := 0.0
	fly := slices.Clone(o.arrows)
	tick := func(keys physics.Keys) {
		before := body.FallDistance
		y := body.Position.Y
		o.step(&body, keys)
		if body.OnGround {
			harm += max(0, before+max(0, y-body.Position.Y)-safeFallHeight)
		}
		fallen = body.FallDistance
		harm += 5 * harmAt(o.view, body.Box(), o.isHot) // there it goes on
	}
	for t := range foreseenTicks {
		keys := next(&body)
		if o.target >= 0 && foes[o.target].isStruck { // then it steps back
			keys.Direction, keys.Sprint = geom.Vec2{X: -keys.Direction.X, Z: -keys.Direction.Z}, false
		}
		tick(keys)
		for i := range fly {
			if fly[i].hitsNow(body.Box()) {
				harm += 4
				fly[i].at.Y = math.Inf(-1)
			}
			fly[i] = fly[i].next()
		}
		for i := range foes {
			h, u := o.meet(&foes[i], &body, t, i == o.target)
			harm, unease = harm+h, unease+u
		}
		if o.commander != nil && o.shields {
			toBot, toFoe := body.Position.Sub(*o.commander), foes[o.target].at.Sub(*o.commander)
			toBot, toFoe = toBot.Normalized(), toFoe.Normalized()
			unease += 0.15 * (1 - float64(toBot.X*toFoe.X) - float64(toBot.Z*toFoe.Z))
		} else if o.commander != nil {
			unease += 0.1 * max(0, 2.5-body.Position.Distance(*o.commander))
		}
		if harm > 40 {
			return harm, unease
		}
	}
	for t := 0; t < foreseenLater && !body.OnGround && fallen > 1; t++ {
		tick(physics.Keys{})
		if water, lava := physics.Fluids(o.view, body.Box()); water > 0 || lava > 0 {
			break
		}
	}
	if !body.OnGround && fallen > safeFallHeight { // it does not see where that ends
		harm += 40
	}
	if o.flees {
		for i := range foes {
			f := &foes[i]
			if f.pace == 0 && !sees(o.view, body.Eyes(), f.at, f.kind) { // cover is better than to be further away
				continue
			}
			unease += 6 * max(0, 1-f.at.Distance(body.Position)/(f.kind.notice+4))
		}
		if body.InWater(o.view) {
			unease += 2
		}
	}
	return harm, unease
}

// meet is one tick with a mob, which goes for the bot.
func (o *outlook) meet(f *ghost, body *physics.Body, t int, isTarget bool) (harm, unease float64) {
	way := body.Position.Sub(f.at)
	distance, across := way.Size(), math.Hypot(way.X, way.Z)
	if apart := across - f.kind.width/2 - geom.PlayerRadius; !f.isSwell && apart > 0 {
		part := min(f.pace, apart) / across
		f.at.X, f.at.Z = f.at.X+way.X*part, f.at.Z+way.Z*part
	}
	gap := max(math.Abs(way.X), math.Abs(way.Z)) - f.kind.width/2 - geom.PlayerRadius
	isLevel := way.Y < f.kind.height && way.Y > -geom.PlayerHeight
	if gap < -0.1 && isLevel { // through its body, where it pushes the bot back
		harm += 1
	}
	switch {
	case f.kind.explodes:
		if f.isSwell = f.isSwell && distance <= swellEnds || distance < swellFrom; f.isSwell {
			f.swelling++
			unease += 0.6 * max(0, swellEnds+0.5-distance)
		} else {
			f.swelling = max(0, f.swelling-1)
			unease += 2 * max(0, creeperKeepOff-distance)
		}
		if f.swelling == fuseTicks {
			harm += f.kind.damage * max(0, 1-distance/explosionEnds)
		}
	case f.kind.shoots:
		// It draws its bow behind a wall too, but shoots only when it sees the bot. [RangedBowAttackGoal.tick]
		// It aims at where the bot is then, and takes no account of where the bot goes.
		if t == f.shootsIn && sees(o.view, body.Eyes(), f.at, f.kind) {
			f.aim, f.arrives = body.Position, t+int(distance/arrowSpeed)
		}
		if t == f.arrives && t > 0 {
			line := geom.Vec2{X: f.aim.X - f.at.X, Z: f.aim.Z - f.at.Z}.Normalized()
			beside := math.Abs((body.Position.X-f.aim.X)*line.Z - (body.Position.Z-f.aim.Z)*line.X)
			harm += f.kind.damage * max(0, 1-beside/arrowMisses)
		}
	case gap < clawReach && isLevel:
		if !f.hits { // the first one comes at once
			f.hits = true
			harm += f.kind.damage / 2
		}
		harm += f.kind.damage / mobAttackTicks
	default:
		unease += 0.05 * f.kind.damage * max(0, clawReach+1-gap)
	}
	if isTarget && !f.isStruck && t >= o.readyIn {
		if far := distanceToBody(body.Eyes(), f.at, f.kind) - swordReach; far > 0 {
			unease += 0.3 * (far + 0.1)
		} else if across > 0 {
			f.isStruck = true
			f.at.X, f.at.Z = f.at.X-way.X/across*knockedBack, f.at.Z-way.Z/across*knockedBack
		}
	}
	return harm, unease
}

// hitsNow is whether it goes through the body in this tick.
func (a arrow) hitsNow(body geom.Box) bool {
	return body.Expand(arrowWidth, arrowWidth, arrowWidth).Hits(a.at, a.velocity) &&
		a.at.Distance(geom.Vec{X: body.MiddleX(), Y: (body.MinY + body.MaxY) / 2, Z: body.MiddleZ()}) <= a.velocity.Size()+1
}

// bestStep in a straight line, with what it costs.
func (o *outlook) bestStep(body physics.Body, sprints bool) (best press, harm, unease float64) {
	least := math.Inf(1)
	for i, way := range around {
		keys := physics.Keys{Direction: way, Sprint: sprints && i > 0}
		next := func(body *physics.Body) physics.Keys {
			keys := keys
			keys.Jump = body.InWater(o.view)
			return keys
		}
		h, u := o.cost(body, next)
		if i > 0 {
			u += aStep
		}
		if h+u < least {
			best, harm, unease, least = next, h, u, h+u
		}
	}
	return best, harm, unease
}

// ---- what hurts who touches it

var burnsWho = map[string]float64{"fire": 0.1, "soul_fire": 0.2, "campfire": 0.1, "soul_campfire": 0.2}
var pricksWho = map[string]float64{"cactus": 0.1, "sweet_berry_bush": 0.1, "wither_rose": 0.05}

const lavaHarm = 0.4

// harmOf a block: health in a tick. Lava takes 4 of 20 health every 10 ticks, fire 1, as recorded on the server.
func harmOf(state *blocks.State, isHot bool) float64 {
	switch {
	case !state.IsHarmful:
		return 0
	case state.IsLava:
		if isHot {
			return lavaHarm
		}
		return 0
	case isHot && burnsWho[state.Name] > 0:
		return burnsWho[state.Name]
	}
	return pricksWho[state.Name]
}

// harmAt is what the body touches there that hurts the most.
func harmAt(view *grid.View, body geom.Box, isHot bool) (worst float64) {
	x0, x1 := geom.Span(body.MinX, body.MaxX)
	y0, y1 := geom.Span(body.MinY, body.MaxY)
	z0, z1 := geom.Span(body.MinZ, body.MaxZ)
	for x := x0; x < x1; x++ {
		for y := y0; y < y1; y++ {
			for z := z0; z < z1; z++ {
				if state := view.State(x, y, z); state.IsHarmful {
					worst = max(worst, harmOf(state, isHot))
				}
			}
		}
	}
	return worst
}

// ---- along a way

// runner goes along a way. It is a value: a copy of it can go ahead to see where it leads.
type runner struct {
	way     []geom.Cell
	next    int
	ticks   int // since the last cell
	sprints bool
}

// isAtEnd is whether there is nowhere more to go.
func (r *runner) isAtEnd() bool { return r.next >= len(r.way) }

// newRunner for a way that begins where the bot is.
func newRunner(view *grid.View, body *physics.Body, way []geom.Cell, sprints bool) *runner {
	r := &runner{way: way, sprints: sprints}
	if len(way) > 1 && way[0].Y == way[1].Y && path.NewSpace(view).IsOpenWay(body.Position, way[1], path.Touched) {
		r.next = 1 // not to the middle of its own cell first, that can be a step towards a mob
	}
	return r
}

// keys for this tick. Not ok when the way is closed or the bot is stuck or off it. At the end the bot stands.
func (r *runner) keys(view *grid.View, body *physics.Body) (keys physics.Keys, ok bool) {
	for !r.isAtEnd() {
		s := stride{from: r.way[max(0, r.next-1)], to: r.way[r.next], ahead: ahead(r.way, r.next), sprints: r.sprints}
		if r.next+1 < len(r.way) {
			s.after = &r.way[r.next+1]
		}
		if !s.isPossible(view) {
			return body.Hold(view), false
		}
		keys, isThere, ok := s.keys(view, body)
		if !isThere {
			r.ticks++
			return keys, ok && r.ticks < mostStepTicks
		}
		r.next, r.ticks = r.next+1, 0
	}
	return body.Hold(view), true
}

// whyNot after keys were not ok, for the debug log.
func (r *runner) whyNot(view *grid.View, body *physics.Body) string {
	if r.isAtEnd() {
		return "it is at the end"
	}
	from, to := r.way[max(0, r.next-1)], r.way[r.next]
	space := path.NewSpaceFrom(view, from)
	switch why := space.WhyNot(space.At(from), space.At(to)); {
	case from != to && why != path.Allowed:
		return fmt.Sprintf("no step from %v to %v any more: %v", from, to, why)
	case r.ticks >= mostStepTicks:
		return fmt.Sprintf("it does not get from %v to %v in %d ticks", from, to, mostStepTicks)
	}
	return fmt.Sprintf("at %v it would be too far from the step from %v to %v", body.Position, from, to)
}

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
	loadTicks      = 25   // to load a crossbow
	holdsLoaded    = 20   // ticks: it does not shoot sooner after that [RangedCrossbowAttackGoal, CrossbowAttack]
	shootsWithin   = 20   // ticks, and then it shoots in one of these, all the same
	shootsOnSight  = 10   // ticks: who has held it for longer waits until they see the bot, and shoots in one of these then
	dodgesFrom     = 10   // blocks: from there on it gets out of the way of every arrow
	hitsAnyway     = 0.7  // of the arrows from right beside it, whatever it does; 32 of 48 in the logs of a night
	arrowWidth     = 0.3  // it also hits who is so near to it [ProjectileUtil.getEntityHitResult]
	knockedBack    = 1.5  // blocks, by a blow of the bot [LivingEntity.knockback]
	aStep          = 0.01 // better none than one that is not worth it

	raisingTicks = 5    // before the shield blocks anything, as recorded on the server
	raisedSooner = 3    // ticks: the server hears of it later than the bot does it, and an arrow may come sooner than foreseen
	arrivesLater = 2    // ticks: so late an arrow was still blocked or not in live fights, when the bot thought that it was past
	behindShield = 0.2  // of the speed, as the game slows down a player who holds one up
	besideShield = 0.05 // of the cosine: it blocks up to 90 degrees to each side, and the bot does not count on the last of them
	oneSide      = 0.8  // of the cosine: with the middle of what comes farther aside than this, a part of it may come past the shield
	shieldIsUp   = 0.02 // for each tick: it is down when it is of no use

	// For each tick in which the bot could hit, and only holds its shield. So much more with each tick that it has held back
	// already, because a mob that is not hit never goes away.
	blowWaits, blowWaitsMore = 0.1, 0.03

	// For each block and tick that the bot is too far away to hit. Who has a shield takes the time to raise it on the way.
	farFromTarget, farBehindShield = 0.3, 0.1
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
	shootsIn int  // ticks, or as soon as it sees the bot after that; -1 for not soon
	within   int  // so many ticks from then on, nobody knows in which; 0 is the same as 1
	due      float64
	coming   [foreseenTicks]shotAhead // by the tick in which they arrive
	isStruck bool                     // the bot has hit it
	isSeen   bool                     // now, and not only when it has moved on
}

// shotAhead is a shot that the bot foresees, with the chance that it comes in that tick, and where the bot was when it was aimed.
type shotAhead struct {
	chance float64
	aim    geom.Vec
}

// stance is what the hands do in the next ticks. The empty one has the shield and the bow down.
type stance struct {
	raises bool
	from   int       // tick, until then the shield is down
	facing geom.Vec2 // to where the bot holds it
	waits  bool      // it does not lower the shield for a blow
	draws  bool      // the bow, and shoots as soon as that is full. Until then there is no shield
}

// outcome is what something would cost: the health that the bot expects to lose, and a little for each thing that it does
// not like. What a shield could block has more: in which tick it comes first and from where, and from where most of it comes.
type outcome struct {
	harm, unease float64
	away         float64 // what being too far away to hit costs, a part of the unease
	blockable    bool
	first        int
	from, most   geom.Vec2
}

func (o outcome) sum() float64 { return o.harm + o.unease }

// standing is the same for who does not have to go anywhere to hit: how far away it is says which step is the best one, and
// not how much it loses.
func (o outcome) standing() float64 { return o.sum() - o.away }

// comes from there.
func (o *outcome) comes(t int, from geom.Vec2, harm float64) {
	if from = from.Normalized(); !o.blockable {
		o.blockable, o.first, o.from = true, t, from
	}
	o.most.X, o.most.Z = o.most.X+from.X*harm, o.most.Z+from.Z*harm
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
	hasShield bool      // in the other hand, and it can use it
	raised    int       // ticks since it has raised the shield, 0 when that is down
	heldBack  int       // ticks since its last blow in which it could have hit, and held its shield
	shot      float64   // what an arrow is worth now, 0 when it has none or nobody to shoot at
	blowDoes  float64   // the part of what an arrow does, at most 1
	drawn     int       // ticks since it has drawn the bow, 0 when it is not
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

// cost of what the bot would do with its feet and hands.
func (o *outlook) cost(body physics.Body, next press, hands stance) (out outcome) {
	var enough [mostFoes]ghost
	foes := append(enough[:0], o.foes...)
	fallen := 0.0
	fly := slices.Clone(o.arrows)
	tick := func(keys physics.Keys) {
		before := body.FallDistance
		y := body.Position.Y
		o.step(&body, keys)
		if body.OnGround {
			out.harm += max(0, before+max(0, y-body.Position.Y)-safeFallHeight)
		}
		fallen = body.FallDistance
		out.harm += 5 * harmAt(o.view, body.Box(), o.isHot) // there it goes on
	}
	raised, late, struck := o.raised, 0, -1
	if o.hasShield { // it stays up until the arrow is there on the server too
		late = arrivesLater
	}
	blow := func(t int, from geom.Vec2, harm float64) {
		if from.X*hands.facing.X+from.Z*hands.facing.Z > besideShield*from.Size() {
			harm *= getsThrough(raised)
		}
		if harm <= 0 {
			return
		}
		out.harm += harm
		out.comes(t, from, harm)
	}
	for t := range foreseenTicks {
		keys := next(&body)
		if o.target >= 0 && foes[o.target].isStruck && !o.flees { // then it steps back
			keys.Direction, keys.Sprint = geom.Vec2{X: -keys.Direction.X, Z: -keys.Direction.Z}, false
		}
		draws := hands.draws && t < o.shootsIn()
		if draws {
			keys = slowedDown(keys)
		}
		if hands.raises && t >= hands.from {
			raised++
			out.unease += shieldIsUp
			keys = slowedDown(keys)
		} else {
			raised = 0
		}
		if o.hitsIn(t, foes, &body) && !hands.waits && !hands.draws { // it lowers the shield first, and an arrow can come just then
			raised = 0
		}
		tick(keys)
		for i := range fly {
			if fly[i].hitsNow(body.Box(), late) {
				blow(t, geom.Vec2{X: -fly[i].velocity.X, Z: -fly[i].velocity.Z}, 4)
				fly[i].at.Y = math.Inf(-1)
			}
			fly[i] = fly[i].next()
		}
		for i := range foes {
			f := &foes[i]
			h, other, u := o.meet(f, &body, t)
			if f.kind.passesShield {
				h, other = 0, other+h
			}
			blow(t, geom.Vec2{X: f.at.X - body.Position.X, Z: f.at.Z - body.Position.Z}, h)
			out.harm, out.unease = out.harm+other, out.unease+u
			if i == o.target && !f.isStruck && t >= o.readyIn && !hands.draws {
				u, away := o.strike(f, &body, hands.waits)
				if out.unease, out.away = out.unease+u+away, out.away+away; f.isStruck {
					struck = t
				}
			}
		}
		if o.commander != nil && o.shields {
			toBot, toFoe := body.Position.Sub(*o.commander), foes[o.target].at.Sub(*o.commander)
			toBot, toFoe = toBot.Normalized(), toFoe.Normalized()
			out.unease += 0.15 * (1 - float64(toBot.X*toFoe.X) - float64(toBot.Z*toFoe.Z))
		} else if o.commander != nil {
			out.unease += 0.1 * max(0, 2.5-body.Position.Distance(*o.commander))
		}
		if out.harm > 40 {
			return out
		}
	}
	if o.shot > 0 {
		out.unease += o.shot * o.hurtsIn(foes, &body, hands, struck) / fullDraw
		if !hands.draws {
			out.unease += o.shot * (1 - o.blowDoes)
		}
	}
	for t := 0; t < foreseenLater && !body.OnGround && fallen > 1; t++ {
		tick(physics.Keys{})
		if water, lava := physics.Fluids(o.view, body.Box()); water > 0 || lava > 0 {
			break
		}
	}
	if !body.OnGround && fallen > safeFallHeight { // it does not see where that ends
		out.harm += 40
	}
	if o.flees {
		for i := range foes {
			f := &foes[i]
			if f.pace == 0 && !sees(o.view, body.Eyes(), f.at, f.kind) { // cover is better than to be further away
				continue
			}
			out.unease += 6 * max(0, 1-f.at.Distance(body.Position)/(f.kind.notice+4))
		}
		if body.InWater(o.view) {
			out.unease += 2
		}
	}
	return out
}

// hurtsIn so many ticks it does something to one of them: with an arrow, or with a blow. Struck is when it has hit in the time
// that it foresees, or -1. Later it goes on towards the target.
func (o *outlook) hurtsIn(foes []ghost, body *physics.Body, hands stance, struck int) float64 {
	switch {
	case hands.draws:
		return float64(o.shootsIn())
	case struck >= 0:
		return float64(struck)
	case o.target < 0:
		return longestWait
	}
	f := &foes[o.target]
	far := max(0, distanceToBody(body.Eyes(), f.at, f.kind)-swordReach)
	return min(longestWait, max(foreseenTicks, float64(o.readyIn))+far/sprintPace)
}

// shootsIn so many ticks, when it goes on with the bow.
func (o *outlook) shootsIn() int { return max(0, fullDraw-o.drawn) }

// getsThrough is the part of a blow that the bot expects to get from the front, so many ticks after it has raised its shield.
// The ticks are not exact, so sooner is better, and it does not give up the shield just before it blocks.
func getsThrough(raised int) float64 {
	if raised <= raisingTicks {
		return 1 - 0.02*float64(raised)
	}
	return max(0, 1-float64(raised-raisingTicks)/(raisedSooner+1))
}

// slowedDown are the keys of who holds up a shield or draws a bow.
func slowedDown(keys physics.Keys) physics.Keys {
	keys.Direction = geom.Vec2{X: keys.Direction.X * behindShield, Z: keys.Direction.Z * behindShield}
	keys.Sprint = false
	return keys
}

// hitsIn is whether the blow comes in that tick.
func (o *outlook) hitsIn(t int, foes []ghost, body *physics.Body) bool {
	return o.target >= 0 && t >= o.readyIn && !foes[o.target].isStruck &&
		distanceToBody(body.Eyes(), foes[o.target].at, foes[o.target].kind) <= swordReach
}

// strike the mob when it is near enough, which throws it back. It returns what the bot does not like when it does not,
// because it waits or because it is too far away.
func (o *outlook) strike(f *ghost, body *physics.Body, waits bool) (unease, away float64) {
	way := body.Position.Sub(f.at)
	if far := distanceToBody(body.Eyes(), f.at, f.kind) - swordReach; far > 0 {
		if o.hasShield {
			return 0, farBehindShield * (far + 0.1)
		}
		return 0, farFromTarget * (far + 0.1)
	}
	if waits {
		return blowWaits + blowWaitsMore*float64(o.heldBack), 0
	}
	if across := math.Hypot(way.X, way.Z); across > 0 {
		f.isStruck = true
		f.at.X, f.at.Z = f.at.X-way.X/across*knockedBack, f.at.Z-way.Z/across*knockedBack
	}
	return 0, 0
}

// meet is one tick with a mob, which goes for the bot. What it does to the bot, and what the bot loses by being where it is.
func (o *outlook) meet(f *ghost, body *physics.Body, t int) (harm, touches, unease float64) {
	way := body.Position.Sub(f.at)
	distance, across := way.Size(), math.Hypot(way.X, way.Z)
	if apart := across - f.kind.width/2 - geom.PlayerRadius; !f.isSwell && apart > 0 {
		part := min(f.pace, apart) / across
		f.at.X, f.at.Z = f.at.X+way.X*part, f.at.Z+way.Z*part
	}
	gap := max(math.Abs(way.X), math.Abs(way.Z)) - f.kind.width/2 - geom.PlayerRadius
	isLevel := way.Y < f.kind.height && way.Y > -geom.PlayerHeight
	if gap < -0.1 && isLevel { // through its body, where it pushes the bot back
		touches = 1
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
		if within := max(1, f.within); 0 <= f.shootsIn && f.shootsIn <= t {
			if t < f.shootsIn+within {
				f.due += 1 / float64(within)
			}
			if f.due > 0 && sees(o.view, body.Eyes(), f.at, f.kind) {
				if at := max(1, t+int(distance/arrowSpeed)); at < foreseenTicks {
					f.coming[at] = shotAhead{f.coming[at].chance + f.due, body.Position}
				}
				f.due = 0
			} else if f.isSeen && t == f.shootsIn { // the bot may not be behind that in time
				harm += f.due * f.kind.damage * o.hitsAnyway(distance)
			}
		}
		if s := f.coming[t]; s.chance > 0 {
			line := geom.Vec2{X: s.aim.X - f.at.X, Z: s.aim.Z - f.at.Z}.Normalized()
			beside := math.Abs((body.Position.X-s.aim.X)*line.Z - (body.Position.Z-s.aim.Z)*line.X)
			harm += s.chance * f.kind.damage * max(o.hitsAnyway(distance), 1-beside/arrowMisses)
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
	return harm, touches, unease
}

// hitsAnyway is the part of the arrows from there that the bot does not get away from although it thinks so. Without a shield
// it cannot do anything about them, so they do not count.
func (o *outlook) hitsAnyway(distance float64) float64 {
	if !o.hasShield {
		return 0
	}
	return hitsAnyway * max(0, 1-distance/dodgesFrom)
}

// hitsNow is whether it goes through the body in this tick, or has done that in the last ones, when it can come so late.
func (a arrow) hitsNow(body geom.Box, late int) bool {
	back := float64(min(late, a.age))
	from := a.at.Sub(a.velocity.Mul(back))
	return body.Expand(arrowWidth, arrowWidth, arrowWidth).Hits(from, a.velocity) &&
		from.Distance(geom.Vec{X: body.MiddleX(), Y: (body.MinY + body.MaxY) / 2, Z: body.MiddleZ()}) <= (back+1)*a.velocity.Size()+1
}

// bestStep in a straight line, with what it costs. Every is how many of the directions it leaves out.
func (o *outlook) bestStep(body physics.Body, sprints bool, hands stance, every int) (best press, least outcome) {
	least.unease = math.Inf(1)
	for i := 0; i < len(around); i++ {
		if i > 0 && (i-1)%every != 0 {
			continue
		}
		keys := physics.Keys{Direction: around[i], Sprint: sprints && i > 0}
		next := func(body *physics.Body) physics.Keys {
			keys := keys
			keys.Jump = body.InWater(o.view)
			return keys
		}
		cost := o.cost(body, next, hands)
		if i > 0 {
			cost.unease += aStep
		}
		if cost.sum() < least.sum() {
			best, least = next, cost
		}
	}
	return best, least
}

// shots are the stances with the bow: to draw it, and to raise the shield right after that for what comes then.
func (o *outlook) shots(down outcome) (all []stance) {
	if o.shot <= 0 {
		return nil
	}
	all = append(all, stance{draws: true})
	if ready := o.shootsIn(); o.hasShield && down.blockable && ready < foreseenTicks {
		all = append(all, stance{draws: true, raises: true, from: ready, facing: down.from})
	}
	return all
}

// stances with the shield up that are worth a thought, when this is what comes with the shield down: from now on, or so late
// that it just blocks that. Until then the bot goes on as if it had none. Nothing when a shield would block nothing.
func (o *outlook) stances(down outcome) (all []stance) {
	if !o.hasShield || !down.blockable {
		return nil
	}
	sides, most := []geom.Vec2{down.from}, down.most.Normalized()
	if most.X*down.from.X+most.Z*down.from.Z < oneSide && most != (geom.Vec2{}) { // between two of them
		sides = append(sides, most)
	}
	begins := []int{0}
	if late := down.first - raisingTicks - raisedSooner; late > 0 {
		begins = append(begins, late)
	}
	for _, side := range sides {
		for _, from := range begins {
			all = append(all, stance{raises: true, from: from, facing: side})
			if o.target >= 0 {
				all = append(all, stance{raises: true, from: from, facing: side, waits: true})
			}
		}
	}
	return all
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

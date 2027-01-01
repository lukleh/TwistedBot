package physics

import (
	"math"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
)

const (
	tooHungryToSprint = 6
	ordinaryFriction  = 0.6 // the body slides on blocks that have more
	harmlessFall      = 3
	mostSlideTicks    = 40
)

// CanSprint is whether it is good to sprint with these keys. The server does not check it. Not in water, where the body
// would swim, and not in a jump, which it makes longer, unless it leaps.
func (b *Body) CanSprint(view *grid.View, keys Keys, food int) bool {
	return food > tooHungryToSprint && (!keys.Jump || keys.Leap) && !keys.Sneak && (b.OnGround || b.IsSprinting) && !b.InWater(view)
}

// Hold are the keys to stay where it is: on a ladder, above the water, and without sliding away on ice.
func (b *Body) Hold(view *grid.View) Keys {
	switch {
	case b.InWater(view):
		return Keys{Jump: true}
	case !b.OnGround:
		// With the ground right below it lets go. To sneak takes away all of the fall, so it would never stand there, and
		// what needs the ground, such as to dig, would wait for ever.
		return Keys{Sneak: b.OnLadder(view) && view.IsFree(b.Box().Offset(0, -climbMax, 0))}
	case b.Ground(view).Friction > ordinaryFriction:
		return Keys{Direction: b.Steer(view, geom.Vec2{}, false)}
	}
	return Keys{}
}

// Settle are the keys for when nobody steers, as after a job that has ended in a jump or in the run: those of Hold, and when
// the speed would carry the body over a deep edge or into something that hurts, the first that keep it from there. Who
// sneaks does not go over an edge, but that holds only from the tick after the landing on.
func (b *Body) Settle(view *grid.View) Keys {
	hold := b.Hold(view)
	if hold.Jump || hold.Sneak || b.OnLadder(view) || along(b.Velocity) == 0 || !b.slidesIntoHarm(view, false, false) {
		return hold
	}
	for _, way := range [...]struct{ sneaks, brakes bool }{{true, false}, {false, true}, {true, true}} {
		if !b.slidesIntoHarm(view, way.sneaks, way.brakes) {
			return b.settling(view, way.sneaks, way.brakes)
		}
	}
	return hold
}

func (b *Body) settling(view *grid.View, sneaks, brakes bool) Keys {
	keys := b.Hold(view)
	if sneaks {
		keys.Sneak = true
	}
	if brakes {
		keys.Direction = b.Steer(view, geom.Vec2{}, false)
	}
	return keys
}

// slidesIntoHarm is whether a copy of the body falls too deep or touches something that hurts before it comes to rest.
// What it touches already does not count, no keys help against that.
func (b *Body) slidesIntoHarm(view *grid.View, sneaks, brakes bool) bool {
	body := *b
	isHurt := func() bool {
		for _, block := range view.BlocksIn(body.Box().ExtendTo(0, -0.01, 0)) { // also under it
			if block.State.IsHarmful {
				return true
			}
		}
		return false
	}
	if isHurt() {
		return false
	}
	for range mostSlideTicks {
		body.Tick(view, body.settling(view, sneaks, brakes))
		if body.FallDistance > harmlessFall || isHurt() {
			return true
		}
		if body.OnGround && along(body.Velocity) == 0 { // a slow one can still go over the edge
			return false
		}
	}
	return false
}

// acceleration is how much the keys can change the velocity in one tick.
func (b *Body) acceleration(view *grid.View, sprints bool) float64 {
	if water, lava := Fluids(view, b.Box()); water > 0 || lava > 0 {
		return accelerationLiquid
	}
	return b.accelerationInAir(b.frictionBelow(view), sprints)
}

// Steer is the direction to press so that the velocity in the next tick gets as close to the given one as possible.
func (b *Body) Steer(view *grid.View, velocity geom.Vec2, sprints bool) geom.Vec2 {
	acceleration := b.acceleration(view, sprints) * inputFactor
	if acceleration <= 0 {
		return geom.Vec2{}
	}
	direction := geom.Vec2{X: (velocity.X - b.Velocity.X) / acceleration, Z: (velocity.Z - b.Velocity.Z) / acceleration}
	if direction.Size() > 1 {
		return direction.Normalized()
	}
	return direction
}

// SteerTo is the direction to press to get to the place and stop there.
func (b *Body) SteerTo(view *grid.View, x, z float64, sprints bool) geom.Vec2 {
	acceleration := b.acceleration(view, sprints)
	// from which it is possible to brake in the distance, with some of the strength left for the other axis
	speed := func(distance float64) float64 {
		size := math.Abs(distance)
		return math.Copysign(min(size, math.Sqrt(size*acceleration)), distance)
	}
	return b.Steer(view, geom.Vec2{X: speed(x - b.Position.X), Z: speed(z - b.Position.Z)}, sprints)
}

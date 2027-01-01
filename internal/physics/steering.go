package physics

import (
	"math"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
)

const (
	tooHungryToSprint = 6
	ordinaryFriction  = 0.6 // the body slides on blocks that have more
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

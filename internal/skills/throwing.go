package skills

import (
	"math"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
)

// Where something lands that the bot throws. By LivingEntity.createItemStackToDrop and ItemEntity.tick of the official
// game.

const (
	belowEyes       = 0.3 // the hand
	throwSpeed      = 0.3
	throwRise       = 0.1
	itemGravity     = 0.04
	itemDrag        = 0.98
	waterDrag       = 0.99 // besides that of the air
	floatsAt        = 0.8  // of the highest block of water
	slides          = 0.6  // of the speed is left on the ground in each tick
	slidesFor       = 1.43 // times the last speed, until it lies
	landsNear       = 1.3  // from the middle of the player, to each side; they pick it up from there
	mostFlightTicks = 60
	lowestPitch     = -30
	pitchStep       = 5
)

// pushes that the server gives to what is thrown: up to 0.02 to a side and 0.1 up or down. The ends are rare.
var pushes = func() []geom.Vec {
	out := []geom.Vec{{}}
	for _, x := range []float64{-0.014, 0.014} {
		for _, y := range []float64{-0.07, 0.07} {
			for _, z := range []float64{-0.014, 0.014} {
				out = append(out, geom.Vec{X: x, Y: y, Z: z})
			}
		}
	}
	return out
}()

func handOf(eyes geom.Vec) geom.Vec { return eyes.Offset(0, -belowEyes, 0) }

// thrownAt is the speed to the front and up.
func thrownAt(pitch float64) (speed, rise float64) {
	return throwSpeed * math.Cos(geom.Radians(pitch)), throwRise - throwSpeed*math.Sin(geom.Radians(pitch))
}

// thrownDistance is how far something gets when it falls from the height, without the push.
func thrownDistance(pitch, height float64) (distance float64) {
	speed, rise := thrownAt(pitch)
	for height > 0 || rise > 0 {
		rise -= itemGravity
		height += rise
		distance += speed
		speed, rise = speed*itemDrag, rise*itemDrag
	}
	return distance + speed*slidesFor
}

// throwingPitch so that it falls at the feet of the target. When the bot looks at their eyes, it flies over them.
func throwingPitch(eyes, target geom.Vec) (best float64) {
	distance, height := math.Hypot(target.X-eyes.X, target.Z-eyes.Z), handOf(eyes).Y-target.Y
	least := math.Inf(1)
	for pitch := float64(lowestPitch); pitch < 90; pitch += pitchStep {
		if off := math.Abs(thrownDistance(pitch, height) - distance); off < least {
			best, least = pitch, off
		}
	}
	return best
}

// throwComesTo is whether something thrown to them lands where they can pick it up, and not before a step or a wall, in a
// hole or on the other side of an edge. All have to, whatever push they get.
func throwComesTo(view *grid.View, eyes, target geom.Vec) bool {
	way := target.Sub(eyes)
	distance := math.Hypot(way.X, way.Z)
	if distance == 0 {
		return true
	}
	speed, rise := thrownAt(throwingPitch(eyes, target))
	for _, push := range pushes {
		velocity := geom.Vec{X: way.X * speed / distance, Y: rise, Z: way.Z * speed / distance}.Add(push)
		off := landing(view, handOf(eyes), velocity).Sub(target)
		if max(math.Abs(off.X), math.Abs(off.Z)) >= landsNear || off.Y <= -0.4 || off.Y >= 1.8 {
			return false
		}
	}
	return true
}

// landing: what it hits stops it on that axis. In water it floats to the top and on to the bank.
func landing(view *grid.View, at, velocity geom.Vec) geom.Vec {
	isFree := func(x, y, z float64) bool {
		return view.IsFree(geom.BodyBox(geom.Vec{X: x, Y: y, Z: z}, 0.25, 0.125))
	}
	for range mostFlightTicks {
		cell, isFloating := at.Cell(), false
		for view.At(cell).IsWater {
			isFloating, at.Y, velocity.Y = true, float64(cell.Y)+floatsAt, itemGravity
			cell = cell.Offset(0, 1, 0)
		}
		velocity.Y -= itemGravity
		isLying := false
		if isFree(at.X, at.Y+velocity.Y, at.Z) {
			at.Y += velocity.Y
		} else {
			isLying, velocity.Y = velocity.Y < 0, 0
		}
		if isFree(at.X+velocity.X, at.Y, at.Z) {
			at.X += velocity.X
		} else {
			velocity.X = 0
		}
		if isFree(at.X, at.Y, at.Z+velocity.Z) {
			at.Z += velocity.Z
		} else {
			velocity.Z = 0
		}
		drag := itemDrag
		if isLying {
			drag *= slides
		} else if isFloating {
			drag *= waterDrag
		}
		velocity = geom.Vec{X: velocity.X * drag, Y: velocity.Y * itemDrag, Z: velocity.Z * drag}
		if (isLying || isFloating) && max(math.Abs(velocity.X), math.Abs(velocity.Z)) < 0.01 {
			break
		}
	}
	return at
}

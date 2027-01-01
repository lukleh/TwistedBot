package physics

import (
	"math"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
)

// Many of the numbers are floats in the official code, so they are rounded to one.
const (
	inputFactor         = float64(float32(0.98))
	dragVertical        = float64(float32(0.98))
	dragAir             = float64(float32(0.91))
	dragWater           = float64(float32(0.8))
	dragWaterEfficient  = float64(float32(0.54600006))
	gripFactor          = float64(float32(0.21600002))
	dragLava            = 0.5
	accelerationLiquid  = float64(float32(0.02))
	accelerationAir     = float64(float32(0.02))
	accelerationAirFast = float64(float32(0.025999999))
	sprinting           = float64(float32(0.3)) // is added to the speed [LivingEntity.SPEED_MODIFIER_SPRINTING]
	jumpInLiquid        = float64(float32(0.04))
	jumpOutOfLiquid     = float64(float32(0.3))
	outOfLiquid         = float64(float32(0.6)) // how high the edge may be
	leap                = 0.2                   // is added to the speed by a jump from a sprint, to where it looks
	jumpDelay           = 10                    // ticks between jumps when the key is held
	climbUp             = 0.2
	climbMax            = float64(float32(0.15))
	minSpeed            = 0.003
	speedOnHoney        = 0.05
	fastest             = 100.0 // along an axis, ours: the server can send any velocity, and a tick has to end
)

// tick is a body while it moves.
type tick struct {
	*Body
	view *grid.View
	keys Keys
}

// Tick moves the body in the world with the keys pressed. [Player.tick, LivingEntity.aiStep]
func (b *Body) Tick(view *grid.View, keys Keys) {
	t := tick{b, view, keys}
	var enough [enoughFluids]fluid
	fluids := appendFluids(enough[:0], view, b.Box())
	water, lava := depths(fluids)
	if len(fluids) > 0 {
		b.Velocity = b.Velocity.Add(current(view, fluids, b.Velocity))
	}
	if b.jumpDelay > 0 {
		b.jumpDelay--
	}
	v := &b.Velocity
	if along(*v) < 9e-6 {
		v.X, v.Z = 0, 0
	}
	if math.Abs(v.Y) < minSpeed {
		v.Y = 0
	}
	t.jump(max(water, lava))
	start := b.Position
	var movement geom.Vec
	switch {
	case water > 0:
		movement = t.travelInWater()
	case lava > 0:
		movement = t.travelInLava(lava)
	default:
		movement = t.travelInAir()
	}
	t.applyEffectsFromBlocks(start, movement, lava > 0)
	b.IsSprinting = keys.Sprint
	b.scale = b.Attributes.Scale // not before the movement [LivingEntity.refreshDirtyAttributes]
	t.updatePose()
}

// ---- travelling

// input is the pressed direction as the official code gets it. [LivingEntity.applyInput, Entity.getInputVector]
func (t tick) input() geom.Vec2 {
	factor := 1.0
	if t.keys.Sneak {
		factor = t.Attributes.SneakingSpeed
	}
	x := f32(f32(t.keys.Direction.X*factor) * inputFactor)
	z := f32(f32(t.keys.Direction.Z*factor) * inputFactor)
	sizeSquared := float64(x*x) + float64(z*z)
	if sizeSquared < 1e-7 {
		return geom.Vec2{}
	}
	if sizeSquared > 1 {
		size := math.Sqrt(sizeSquared)
		return geom.Vec2{X: x / size, Z: z / size}
	}
	return geom.Vec2{X: x, Z: z}
}

// accelerate [Entity.moveRelative]
func (t tick) accelerate(acceleration float64) {
	direction := t.input()
	t.Velocity.X += float64(direction.X * acceleration)
	t.Velocity.Z += float64(direction.Z * acceleration)
}

// slowDown the velocity by a factor along the ground.
func (t tick) slowDown(factor float64) {
	t.Velocity.X = float64(t.Velocity.X * factor)
	t.Velocity.Z = float64(t.Velocity.Z * factor)
}

// jump [LivingEntity.jumpInLiquid, LivingEntity.jumpFromGround]
func (t tick) jump(depth float64) {
	switch {
	case !t.keys.Jump:
		t.jumpDelay = 0
	case depth > 0 && (!t.OnGround || depth > t.shallow()):
		t.Velocity.Y += jumpInLiquid
	case t.OnGround && t.jumpDelay == 0:
		factor := t.blockAtFeet(t.view).JumpFactor
		if factor == 1 {
			factor = t.Ground(t.view).JumpFactor
		}
		if power := f32(f32(t.Attributes.JumpStrength) * factor); power > nothing {
			t.Velocity.Y = max(power, t.Velocity.Y)
			if t.keys.Sprint {
				angle := float64(t.Yaw * math.Pi / 180)
				t.Velocity.X -= float64(math.Sin(angle) * leap)
				t.Velocity.Z += float64(math.Cos(angle) * leap)
			}
		}
		t.jumpDelay = jumpDelay
	}
}

// shallow is how deep a fluid may be so that the body still jumps from the ground. [Entity.getFluidJumpThreshold]
func (b *Body) shallow() float64 {
	if b.scaled(eyes[b.Pose]) >= shallowLiquid {
		return shallowLiquid
	}
	return 0
}

// modified [LivingEntity.computeModifiedFriction]
func modified(friction, modifier float64) float64 {
	return max(0, min(1, f32(1-f32(f32(1-f32(friction))*f32(modifier)))))
}

func (b *Body) frictionBelow(view *grid.View) float64 {
	return modified(b.Ground(view).Friction, b.Attributes.FrictionModifier)
}

// accelerationInAir is that on the ground too, when nothing else is around. [LivingEntity.getFrictionInfluencedSpeed]
func (b *Body) accelerationInAir(friction float64, sprints bool) float64 {
	if !b.OnGround {
		if sprints {
			return accelerationAirFast
		}
		return accelerationAir
	}
	speed := b.Attributes.MovementSpeed
	if sprints {
		speed *= 1 + sprinting
	}
	speed = f32(speed)
	if friction = f32(friction); friction > 0.6 {
		return f32(speed * f32(gripFactor/f32(f32(friction*friction)*friction)))
	}
	return speed
}

// travelInAir [LivingEntity.travelInAir]
func (t tick) travelInAir() (movement geom.Vec) {
	friction := 1.0
	if t.OnGround {
		friction = t.frictionBelow(t.view)
	}
	t.accelerate(t.accelerationInAir(friction, t.keys.Sprint))
	if t.OnLadder(t.view) {
		t.holdLadder()
	}
	movement = t.move()
	v := &t.Velocity
	if (t.HitsWall || t.keys.Jump) && t.OnLadder(t.view) {
		v.Y = climbUp
	}
	modifier := t.Attributes.AirDragModifier
	v.Y = float64((v.Y - t.Attributes.Gravity) * modified(dragVertical, modifier))
	t.slowDown(f32(friction * modified(dragAir, modifier)))
	return movement
}

// holdLadder [LivingEntity.handleOnClimbable]
func (t tick) holdLadder() {
	t.FallDistance = 0
	v := &t.Velocity
	v.X = max(-climbMax, min(climbMax, v.X))
	v.Z = max(-climbMax, min(climbMax, v.Z))
	v.Y = max(-climbMax, v.Y)
	if v.Y < 0 && t.keys.Sneak && t.blockAtFeet(t.view).Name != "scaffolding" {
		v.Y = 0
	}
}

// travelInWater [LivingEntity.travelInWater]
func (t tick) travelInWater() (movement geom.Vec) {
	isFalling, startY := t.Velocity.Y <= 0, t.Position.Y
	drag, acceleration := dragWater, accelerationLiquid
	efficiency := f32(t.Attributes.WaterMovementEfficiency)
	if !t.OnGround {
		efficiency = float64(efficiency * 0.5)
	}
	if efficiency > 0 {
		drag = f32(drag + f32(f32(dragWaterEfficient-drag)*efficiency))
		speed := f32(t.Attributes.MovementSpeed)
		acceleration = f32(acceleration + f32(f32(speed-acceleration)*efficiency))
	}
	t.accelerate(acceleration)
	movement = t.move()
	v := &t.Velocity
	if t.HitsWall && t.OnLadder(t.view) {
		v.Y = climbUp
	}
	t.slowDown(drag)
	v.Y = sink(float64(v.Y*dragWater), t.Attributes.Gravity, isFalling)
	t.jumpOut(startY)
	return movement
}

// travelInLava [LivingEntity.travelInLava]
func (t tick) travelInLava(depth float64) (movement geom.Vec) {
	isFalling, startY := t.Velocity.Y <= 0, t.Position.Y
	t.accelerate(accelerationLiquid)
	movement = t.move()
	v, gravity := &t.Velocity, t.Attributes.Gravity
	t.slowDown(dragLava)
	if depth > t.shallow() {
		v.Y = float64(v.Y * dragLava)
	} else {
		v.Y = sink(float64(v.Y*dragWater), gravity, isFalling)
	}
	v.Y -= float64(gravity / 4)
	t.jumpOut(startY)
	return movement
}

// jumpOut of a fluid, over its edge. [LivingEntity.jumpOutOfFluid]
func (t tick) jumpOut(startY float64) {
	if !t.keys.Jump || !t.HitsWall {
		return
	}
	v := &t.Velocity
	box := t.Box().Offset(v.X, v.Y+outOfLiquid-t.Position.Y+startY, v.Z)
	if !t.solids().isFree(box) {
		return
	}
	isDry := true
	cellsIn(box).each(t.view, func(_ geom.Cell, state *blocks.State) {
		isDry = isDry && !state.IsWater && !state.IsLava
	})
	if isDry {
		v.Y = jumpOutOfLiquid
	}
}

// ---- collisions

func (t tick) solids() solids { return solids{t.view, t.Position.Y, t.keys.Sneak} }

// move the body and return the movement that it wanted. [Entity.move]
func (t tick) move() (wanted geom.Vec) {
	v := &t.Velocity
	v.X, v.Y, v.Z = max(-fastest, min(fastest, v.X)), max(-fastest, min(fastest, v.Y)), max(-fastest, min(fastest, v.Z))
	wanted = *v
	if t.isStuck {
		wanted = geom.Vec{
			X: float64(v.X * t.stuck.Ground), Y: float64(v.Y * t.stuck.Vertical), Z: float64(v.Z * t.stuck.Ground)}
		*v, t.isStuck = geom.Vec{}, false
	}
	if t.keys.Sneak {
		wanted = t.backOffFromEdge(wanted)
	}
	done := t.solids().collide(t.Box(), wanted, f32(t.Attributes.StepHeight), t.OnGround)
	// a wall stops the last bit of a movement at once
	if size := done.SizeSquared(); size > 1e-7 || wanted.SizeSquared()-size < 1e-7 {
		t.Position = t.Position.Add(done)
	}
	blockedX := math.Abs(wanted.X-done.X) >= nothing
	blockedZ := math.Abs(wanted.Z-done.Z) >= nothing
	blockedY := wanted.Y != done.Y
	t.HitsWall = blockedX || blockedZ
	t.OnGround = blockedY && wanted.Y < 0
	t.findSupporting(done)
	t.bounce(blockedX, blockedY, blockedZ, done.Y)
	t.slowDown(t.speedFactor())
	return wanted
}

// bounce stops in the blocked directions, or gives some of the speed back.
// [Entity.restituteMovementAfterCollisions]
func (t tick) bounce(blockedX, blockedY, blockedZ bool, movedY float64) {
	v, bounciness := &t.Velocity, t.Attributes.Bounciness
	if t.keys.Sneak {
		bounciness = 0
	}
	if blockedX {
		v.X = float64(v.X * -bounciness)
	}
	if blockedZ {
		v.Z = float64(v.Z * -bounciness)
	}
	if !blockedY {
		return
	}
	gravity := t.Attributes.Gravity
	if t.OnGround {
		name := t.below(t.view, belowFeet).Name
		if t.keys.Sneak || -v.Y <= gravity || name == "honey_block" {
			bounciness = 0
		} else {
			bounciness = max(bounciness, bouncinessOf(name))
		}
	}
	if bounciness <= 0 || v.Y == 0 {
		v.Y = 0
		return
	}
	part := movedY / v.Y // of the tick, until it hit the block
	drag := modified(dragVertical, t.Attributes.AirDragModifier)
	v.Y = float64(float64((float64(part*gravity)-v.Y)*(1+float64(part*(drag-1)))) * bounciness)
}

// bouncinessOf is how much of the speed of a fall a block gives back. [Block.getBounceRestitution]
func bouncinessOf(name string) float64 {
	switch {
	case name == "slime_block":
		return 1
	case name == "shelf_mushroom" || strings.HasSuffix(name, "_bed") && name != "straw_bed":
		return 0.75
	}
	return 0
}

// findSupporting [Entity.checkSupportingBlock]
func (t tick) findSupporting(done geom.Vec) {
	if !t.OnGround {
		t.hasSupporting, t.lostSupport = false, false
		return
	}
	box := t.Box()
	box.MinY, box.MaxY = box.MinY-1e-6, box.MinY
	t.supporting, t.hasSupporting = t.solids().supporting(box, t.Position)
	if !t.hasSupporting && !t.lostSupport { // it has just gone over the edge, the block is where it was before
		t.supporting, t.hasSupporting = t.solids().supporting(box.Offset(-done.X, 0, -done.Z), t.Position)
	}
	t.lostSupport = !t.hasSupporting
}

// backOffFromEdge shortens the movement, because a sneaking player does not fall off. [Player.maybeBackOffFromEdge]
func (t tick) backOffFromEdge(wanted geom.Vec) geom.Vec {
	x, z, stepHeight := wanted.X, wanted.Z, f32(t.Attributes.StepHeight)
	if wanted.Y > 0 {
		return wanted
	}
	if !t.OnGround && (t.FallDistance >= stepHeight || t.canFall(0, 0, stepHeight-t.FallDistance)) {
		return wanted
	}
	for x != 0 && t.canFall(x, 0, stepHeight) {
		x = shorter(x)
	}
	for z != 0 && t.canFall(0, z, stepHeight) {
		z = shorter(z)
	}
	for x != 0 && z != 0 && t.canFall(x, z, stepHeight) {
		x, z = shorter(x), shorter(z)
	}
	return geom.Vec{X: x, Y: wanted.Y, Z: z}
}

func shorter(d float64) float64 {
	if math.Abs(d) <= 0.05 {
		return 0
	}
	return d - math.Copysign(0.05, d)
}

// canFall [Player.canFallAtLeast]
func (t tick) canFall(dx, dz, height float64) bool {
	const e = epsilon
	b := t.Box()
	return t.solids().isFree(geom.Box{MinX: b.MinX + e + dx, MinY: b.MinY - height - e, MinZ: b.MinZ + e + dz,
		MaxX: b.MaxX - e + dx, MaxY: b.MinY, MaxZ: b.MaxZ - e + dz})
}

// updatePose: stand, crouch, or lie down when there is no room for more. [Player.updatePlayerPose]
func (t tick) updatePose() {
	wanted := Standing
	if t.keys.Sneak {
		wanted = Crouching
	}
	switch {
	case t.hasRoom(wanted):
		t.Pose = wanted
	case !t.hasRoom(Lying):
	case t.hasRoom(Crouching):
		t.Pose = Crouching
	default:
		t.Pose = Lying
	}
}

func (t tick) hasRoom(pose Pose) bool {
	return t.solids().isFree(shrunk(geom.BodyBox(t.Position, t.scaled(heights[pose]), t.Radius()), epsilon))
}

// ---- what the blocks do

// speedFactor [LivingEntity.getBlockSpeedFactor]
func (t tick) speedFactor() float64 {
	feet := t.blockAtFeet(t.view)
	factor := feet.SpeedFactor
	if factor == 1 && feet.Name != "water" && feet.Name != "bubble_column" {
		factor = t.Ground(t.view).SpeedFactor
	}
	if factor == 1 {
		return 1
	}
	factor = f32(factor)
	return f32(factor + f32(f32(t.Attributes.MovementEfficiency)*f32(1-factor)))
}

// applyEffectsFromBlocks [Entity.applyEffectsFromBlocks]
func (t tick) applyEffectsFromBlocks(start, movement geom.Vec, isInLava bool) {
	v := &t.Velocity
	if t.OnGround && math.Abs(v.Y) < 0.1 && !t.keys.Sneak && t.below(t.view, belowFeet).Name == "slime_block" {
		t.slowDown(0.4 + float64(math.Abs(v.Y)*0.2)) // [SlimeBlock.stepOn]
	}
	multiplier := 1.0
	if isInLava {
		multiplier = 0.5
	}
	t.eachTouched(start, movement, func(cell geom.Cell, state *blocks.State, lowest float64) {
		if state.IsWater && lowest < float64(cell.Y)+surface(t.view, cell, state) {
			multiplier = 0
		}
		switch {
		case state.Name == "honey_block":
			t.slideDownHoney(cell)
		case state.StuckSpeed != nil && (state.Name != "powder_snow" || t.blockAtFeet(t.view) == state):
			t.stuck, t.isStuck = *state.StuckSpeed, true
			t.FallDistance = 0
		case state.Name == "bubble_column" && t.Position.Y-1 < float64(cell.Y) &&
			float64(cell.Y) < t.Position.Y+t.Height():
			t.riseInBubbles(cell, state)
		}
	})
	// the blocks have ended the fall before this tick is added [Entity.updateFallDistanceAndCheckFallDamage]
	if t.OnGround {
		t.FallDistance = 0
	} else {
		t.FallDistance = float64((t.FallDistance + max(0, start.Y-t.Position.Y)) * multiplier)
	}
}

// eachTouched are the blocks that the body went through, each once, and how low it was there.
// [Entity.checkInsideBlocks]
func (t tick) eachTouched(start, movement geom.Vec, do func(cell geom.Cell, state *blocks.State, lowest float64)) {
	box := shrunk(t.Box(), nothing)
	back := axesOf(start.Sub(t.Position))
	if back == (axes{}) {
		cellsIn(box).each(t.view, func(cell geom.Cell, state *blocks.State) { do(cell, state, box.MinY) })
		return
	}
	var ways [3]cells
	count := 0
	for _, axis := range axisOrder(movement) {
		if back[axis] == 0 {
			continue
		}
		from := box.Offset(back[0], back[1], back[2])
		back[axis] = 0
		to := box.Offset(back[0], back[1], back[2])
		way := geom.Box{
			MinX: min(from.MinX, to.MinX), MinY: min(from.MinY, to.MinY), MinZ: min(from.MinZ, to.MinZ),
			MaxX: max(from.MaxX, to.MaxX), MaxY: max(from.MaxY, to.MaxY), MaxZ: max(from.MaxZ, to.MaxZ)}
		before := ways[:count]
		cellsIn(way).each(t.view, func(cell geom.Cell, state *blocks.State) {
			for _, other := range before {
				if other.has(cell) {
					return
				}
			}
			do(cell, state, way.MinY)
		})
		ways[count] = cellsIn(way)
		count++
	}
}

// slideDownHoney: honey on the side holds who falls along it. [HoneyBlock.entityInside]
func (t tick) slideDownHoney(cell geom.Cell) {
	v := &t.Velocity
	falling := v.Y/dragVertical + 0.08
	if t.OnGround || t.Position.Y > float64(cell.Y)+0.9375-1e-7 || falling >= -0.08 {
		return
	}
	middle := cell.Vec().Offset(0.5, 0, 0.5)
	if max(math.Abs(middle.X-t.Position.X), math.Abs(middle.Z-t.Position.Z))+1e-7 <= 0.4375+t.Radius() {
		return
	}
	if falling < -0.13 {
		t.slowDown(-speedOnHoney / falling)
	}
	v.Y = float64((-speedOnHoney - 0.08) * dragVertical)
	t.FallDistance = 0
}

// riseInBubbles [BubbleColumnBlock.entityInside], but the official code leaves out some columns at the edge.
func (t tick) riseInBubbles(cell geom.Cell, state *blocks.State) {
	v := &t.Velocity
	over := t.view.At(cell.Offset(0, 1, 0))
	atTop := len(over.Collision) == 0 && over.Fluid == "empty"
	goesDown := state.Property("drag") == "true"
	switch {
	case goesDown && atTop:
		v.Y = max(-0.9, v.Y-0.03)
	case goesDown:
		v.Y = max(-0.3, v.Y-0.03)
	case atTop:
		v.Y = min(1.8, v.Y+0.1)
	default:
		v.Y = min(0.7, v.Y+0.06)
	}
	if !atTop {
		t.FallDistance = 0
	}
}

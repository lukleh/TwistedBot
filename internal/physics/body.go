// Package physics moves the body of the bot, one tick at a time, exactly the way Minecraft 26.4.1 does it.
//
// The names in brackets are the methods of the official server that the code follows. The server repeats the
// collisions and sends the bot back when they differ, so those have to be exact. The official code has some numbers in
// floats, and the same ones are rounded here, so the results are equal to the last digits. tools/physics_reference
// records what the official code does, and the tests compare with it. A product is always written as float64(x*y), or
// Go may round it together with a sum that comes later, also in another function. So is a division by a power of 2,
// which Go turns into a product. A test looks for that.
//
// Left out, because the bot avoids them or never does them: swimming, sprinting in water, gliding, potion effects, walking
// on powder snow, flying, going up and down in scaffolding, and being inside a block.
// The edges of powder snow and of bubble columns are not exact. The size of the body follows its attribute here, but
// the search for a path knows only the normal one.
package physics

import (
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
)

// Keys that are pressed for one tick.
type Keys struct {
	Direction           geom.Vec2 // in the world, not from where the bot looks; not longer than 1
	Jump, Sneak, Sprint bool
	Leap                bool // jumps from a sprint on purpose, for who has looked where it comes down. See CanSprint
}

// Pose changes the height of the body. [Avatar.POSES]
type Pose uint8

const (
	Standing Pose = iota
	Crouching
	Lying // where it does not fit even crouched
)

// Of a player of the normal size
var (
	heights = [...]float64{Standing: geom.PlayerHeight, Crouching: 1.5, Lying: 0.6000000238418579}
	eyes    = [...]float64{Standing: 1.62, Crouching: 1.27, Lying: 0.4}
)

// Body of the bot. It is a plain value: a copy of it can go ahead in the same world or in another one, to find out what
// some keys would do. It comes from New, an empty one has no size.
type Body struct {
	Position   geom.Vec // the middle of the feet
	Velocity   geom.Vec // blocks in a tick
	Yaw, Pitch float64  // degrees, they do not matter for the movement, but for the jump from a sprint
	Attributes Attributes

	// What the last tick has found
	Pose         Pose
	OnGround     bool
	HitsWall     bool
	IsSprinting  bool
	FallDistance float64

	scale         float64 // that it has now, the attribute counts from the end of the next tick
	jumpDelay     int     // ticks, when the key is held
	stuck         blocks.Stuck
	isStuck       bool      // in a cobweb and such, which slows down the next move
	supporting    geom.Cell // the block that carries the body
	hasSupporting bool
	lostSupport   bool // on the ground, but no such block was found in the last move
}

// New is a body that stands there and has the attributes of a player without anything.
func New(position geom.Vec) Body {
	return Body{Position: position, Attributes: DefaultAttributes(), scale: 1}
}

func f32(v float64) float64 { return float64(float32(v)) }

// scaled is a size that a body of the normal size has.
func (b *Body) scaled(size float64) float64 { return f32(f32(size) * f32(b.scale)) }

func (b *Body) Height() float64 { return b.scaled(heights[b.Pose]) }
func (b *Body) Radius() float64 { return float64(b.scaled(2*geom.PlayerRadius) / 2) }
func (b *Body) Box() geom.Box   { return geom.BodyBox(b.Position, b.Height(), b.Radius()) }

// Eyes are where the server takes them from, for what the bot looks at and reaches.
func (b *Body) Eyes() geom.Vec { return b.Position.Offset(0, b.scaled(eyes[b.Pose]), 0) }

// ---- blocks around

func (b *Body) blockAtFeet(view *grid.View) *blocks.State { return view.At(b.Position.Cell()) }

const (
	belowFeet     = float64(float32(0.2))      // where the block is that one steps on [Entity.getOnPosLegacy]
	belowMovement = float64(float32(0.500001)) // and the one that slows down [Entity.getBlockPosBelowThatAffectsMyMovement]
)

// Ground is the block that carries the body and changes how it moves. At an edge it is not the one under its middle.
func (b *Body) Ground(view *grid.View) *blocks.State { return b.below(view, belowMovement) }

// below [Entity.getOnPos]
func (b *Body) below(view *grid.View, distance float64) *blocks.State {
	cell := b.Position.Offset(0, -distance, 0).Cell()
	if b.hasSupporting {
		if state := view.At(b.supporting); state.Height > 1 { // fences and walls
			return state
		}
		cell.X, cell.Z = b.supporting.X, b.supporting.Z
	}
	return view.At(cell)
}

// OnLadder is whether it holds on to something that one climbs on. [LivingEntity.onClimbable]
func (b *Body) OnLadder(view *grid.View) bool {
	cell := b.Position.Cell()
	state := view.At(cell)
	if state.IsClimbable {
		return true
	}
	if strings.HasSuffix(state.Name, "_trapdoor") && state.Property("open") == "true" {
		below := view.At(cell.Offset(0, -1, 0))
		return below.Name == "ladder" && below.Property("facing") == state.Property("facing")
	}
	return false
}

func (b *Body) InWater(view *grid.View) bool {
	water, _ := Fluids(view, b.Box())
	return water > 0
}

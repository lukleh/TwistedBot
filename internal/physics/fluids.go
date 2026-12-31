package physics

import (
	"math"
	"regexp"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
)

const (
	shallowLiquid = 0.4
	currentWater  = 0.014
	currentLava   = 0.0023333333333333335
	currentMin    = 0.0045000000000000005
	fullFluid     = float64(float32(8.0 / 9))
	nothing       = float64(float32(1e-5))
)

// cells from low to high, with both.
type cells struct{ low, high geom.Cell }

// cellsIn are those that the box reaches into, or that it touches from below.
func cellsIn(b geom.Box) cells {
	return cells{geom.Vec{X: b.MinX, Y: b.MinY, Z: b.MinZ}.Cell(), geom.Vec{X: b.MaxX, Y: b.MaxY, Z: b.MaxZ}.Cell()}
}

func (c cells) has(o geom.Cell) bool {
	return c.low.X <= o.X && o.X <= c.high.X && c.low.Y <= o.Y && o.Y <= c.high.Y && c.low.Z <= o.Z && o.Z <= c.high.Z
}

func (c cells) each(view *grid.View, do func(geom.Cell, *blocks.State)) {
	for x := c.low.X; x <= c.high.X; x++ {
		for y := c.low.Y; y <= c.high.Y; y++ {
			for z := c.low.Z; z <= c.high.Z; z++ {
				do(geom.Cell{X: x, Y: y, Z: z}, view.State(x, y, z))
			}
		}
	}
}

// fluid that a body touches.
type fluid struct {
	cell  geom.Cell
	state *blocks.State
	depth float64 // from its surface to the feet
}

const enoughFluids = 12 // for a body of the normal size without a slice on the heap

func appendFluids(found []fluid, view *grid.View, body geom.Box) []fluid {
	box := shrunk(body, 0.001)
	cellsIn(box).each(view, func(cell geom.Cell, state *blocks.State) {
		if state.IsWater || state.IsLava {
			if top := float64(cell.Y) + surface(view, cell, state); top >= box.MinY {
				found = append(found, fluid{cell, state, top - body.MinY})
			}
		}
	})
	return found
}

// surface is how much of the block the fluid fills. [FlowingFluid.getHeight]
func surface(view *grid.View, cell geom.Cell, state *blocks.State) float64 {
	above := view.At(cell.Offset(0, 1, 0))
	if state.IsWater && above.IsWater || !state.IsWater && above.IsLava {
		return 1
	}
	return f32(state.FluidHeight)
}

// Fluids is how deep a body is in water and in lava. [EntityFluidInteraction.update]
func Fluids(view *grid.View, body geom.Box) (water, lava float64) {
	var enough [enoughFluids]fluid
	return depths(appendFluids(enough[:0], view, body))
}

func depths(fluids []fluid) (water, lava float64) {
	for _, f := range fluids {
		if f.state.IsWater {
			water = max(water, f.depth)
		} else {
			lava = max(lava, f.depth)
		}
	}
	return water, lava
}

// current is how much the fluids push who has this velocity. [EntityFluidInteraction.applyCurrentsTo]
func current(view *grid.View, fluids []fluid, velocity geom.Vec) geom.Vec {
	push := currentOf(view, fluids, true, currentWater).Add(currentOf(view, fluids, false, currentLava))
	x, z := velocity.X+push.X, velocity.Z+push.Z
	if size := push.Size(); float64(x*x)+float64(z*z) < 9e-6 && nothing < size && size < currentMin {
		push = scale(unit(push), currentMin)
	}
	return push
}

func currentOf(view *grid.View, fluids []fluid, isWater bool, strength float64) geom.Vec {
	count, deepest, total := 0, 0.0, geom.Vec{}
	for _, f := range fluids {
		if f.state.IsWater != isWater {
			continue
		}
		deepest = max(deepest, f.depth)
		flow := flow(view, f.cell, f.state)
		if deepest < shallowLiquid {
			flow = scale(flow, deepest)
		}
		total = total.Add(flow)
		count++
	}
	if total.SizeSquared() < nothing {
		return geom.Vec{}
	}
	return scale(scale(total, 1/float64(count)), strength)
}

// scale is Vec.Mul with a result that a sum after it cannot be rounded together with.
func scale(v geom.Vec, m float64) geom.Vec {
	return geom.Vec{X: float64(v.X * m), Y: float64(v.Y * m), Z: float64(v.Z * m)}
}

// unit has the size 1, or 0 when it was nearly that. [Vec3.normalize]
func unit(v geom.Vec) geom.Vec {
	size := v.Size()
	if size < nothing {
		return geom.Vec{}
	}
	return geom.Vec{X: v.X / size, Y: v.Y / size, Z: v.Z / size}
}

var sides = [...]geom.Cell{{Z: -1}, {X: 1}, {Z: 1}, {X: -1}}

// flow is the direction in which a fluid flows. [FlowingFluid.getFlow]
func flow(view *grid.View, cell geom.Cell, state *blocks.State) geom.Vec {
	own, out := f32(state.FluidHeight), geom.Vec{}
	for _, d := range sides {
		side := view.At(cell.Add(d))
		if side.Fluid != "empty" && side.IsWater != state.IsWater {
			continue
		}
		difference := 0.0
		if side.FluidHeight > 0 {
			difference = f32(own - f32(side.FluidHeight))
		} else if !stopsFlow(side) {
			below := view.At(cell.Add(d).Offset(0, -1, 0))
			if below.FluidHeight > 0 && below.IsWater == state.IsWater {
				difference = f32(own - f32(f32(below.FluidHeight)-fullFluid))
			}
		}
		out.X += float64(float64(d.X) * difference)
		out.Z += float64(float64(d.Z) * difference)
	}
	out = unit(out)
	if state.IsFallingFluid && isAtWall(view, cell, state) {
		out.Y = -6
		return unit(out)
	}
	return out
}

func isAtWall(view *grid.View, cell geom.Cell, fluid *blocks.State) bool {
	for _, d := range sides {
		for up := range 2 {
			if isWall(view.At(cell.Add(d).Offset(0, up, 0)), d, fluid) {
				return true
			}
		}
	}
	return false
}

// isWall [FlowingFluid.isSolidFace]
func isWall(state *blocks.State, side geom.Cell, fluid *blocks.State) bool {
	if state.IsWater && fluid.IsWater || state.IsLava && fluid.IsLava {
		return false
	}
	return state.Name != "ice" && state.Name != "frosted_ice" && state.Name != "brittle_ice" &&
		hasFullSide(state, side.X, side.Z)
}

// Fluids flow over the edge above the first ones, although they have a collision shape, and not over the others,
// although they have none. From the tag blocks_fluid_flow, which the generated data do not have.
var (
	flownOver = regexp.MustCompile(`^(azalea|flowering_azalea|big_dripleaf|(.+_)?candle|.+_carpet|chorus_.+|cocoa|` +
		`comparator|repeater|.*copper_golem_statue|.+_(head|skull)|end_rod|flower_pot|potted_.+|heavy_core|ice_crystal|` +
		`ladder|lily_pad|pitcher_crop|scaffolding|sea_pickle|shelf_mushroom|snow)$`)
	flowStoppedBy = regexp.MustCompile(`^(.+_(fence_gate|pressure_plate|wall|banner)|dead_.+_coral(_fan|_wall_fan)?|` +
		`moving_piston|sculk_vein)$`)
	edges = edgesOfBlocks()
)

type edge uint8

const (
	byShape edge = iota
	flows
	stops
)

func edgesOfBlocks() []edge {
	out := make([]edge, len(gamedata.Blocks))
	for i, block := range gamedata.Blocks {
		switch {
		case gamedata.Signs[block.Name] || flowStoppedBy.MatchString(block.Name):
			out[i] = stops
		case block.Name != "piston_head" && flownOver.MatchString(block.Name):
			out[i] = flows
		}
	}
	return out
}

func stopsFlow(state *blocks.State) bool {
	if state.BlockID < 0 || edges[state.BlockID] == byShape { // not sent, or not seen
		return len(state.Collision) > 0
	}
	return edges[state.BlockID] == stops
}

// sink [LivingEntity.getFluidFallingAdjustedMovement]
func sink(speed, gravity float64, isFalling bool) float64 {
	if gravity == 0 {
		return speed
	}
	pull := float64(gravity / 16) // Go makes a product of it
	if isFalling && math.Abs(speed-0.005) >= 0.003 && math.Abs(speed-pull) < 0.003 {
		return -0.003
	}
	return speed - pull
}

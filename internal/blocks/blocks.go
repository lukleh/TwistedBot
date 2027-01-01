// Package blocks has the block states, built from the generated data. A state is a block with all its properties, such
// as an open door. The states never change, so all threads can read them.
package blocks

import (
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
)

func names(all ...string) map[string]bool {
	out := map[string]bool{}
	for _, name := range all {
		out[name] = true
	}
	return out
}

var (
	Fire      = names("fire", "soul_fire")
	Campfires = names("campfire", "soul_campfire")
	Portals   = names("nether_portal", "end_portal", "end_gateway")

	// Harmful are those that the bot must neither stand on nor move through. Lava is recognised by its fluid.
	Harmful = names("fire", "soul_fire", "campfire", "soul_campfire", "nether_portal", "end_portal", "end_gateway",
		"cactus", "magma_block", "sweet_berry_bush", "wither_rose", "pointed_dripstone", "lava_cauldron",
		// not harmful, but the bot would get stuck or leave the dimension
		"cobweb", "powder_snow", "bubble_column",
		// shifted from the middle of their block by a distance that depends on the place, which the shapes do not have
		"bamboo", "sulfur_spike")

	// Besides glass, leaves and all that has no collision. Of a fence or a stair one sees what is beside its shape.
	seeThrough = names("ice", "frosted_ice", "barrier", "slime_block", "honey_block", "spawner", "trial_spawner",
		"scaffolding", "ladder", "iron_bars", "beacon", "lily_pad")

	// StuckSpeed is how much a block slows down whoever moves through it; from Entity.makeStuckInBlock.
	StuckSpeed = map[string]Stuck{
		"cobweb": {0.25, 0.05000000074505806}, "sweet_berry_bush": {0.800000011920929, 0.75},
		"powder_snow": {0.8999999761581421, 1.5},
	}
)

// Stuck are the factors along the ground and up or down.
type Stuck struct{ Ground, Vertical float64 }

type State struct {
	ID          int // -1 where the server has not sent anything
	Name        string
	Block       *gamedata.Block
	BlockID     int // in the registry of blocks, tags have these
	Hardness    float64
	NeedsTool   bool // to drop something
	Collision   []geom.Box
	Outline     []geom.Box
	Passage     []geom.Box // what is in the way of somebody who opens doors
	Height      float64    // of the collision
	Fluid       string
	FluidAmount int
	FluidHeight float64
	Friction    float64
	SpeedFactor float64
	JumpFactor  float64
	StuckSpeed  *Stuck

	IsFull, IsAir, IsWater, IsLava, IsFallingFluid, IsSign, IsClimbable, IsHarmful bool
	IsClosedDoor                                                                   bool // that opens by hand
	IsSeeThrough                                                                   bool // one sees what is behind it
}

const fullFluid = 8

// UnseenID stands for Unseen where the grid keeps the numbers of the states.
var UnseenID = gamedata.StateCount

var (
	states = build()
	Air    = &states[0]
	// Unknown is where the server has not sent anything. Nothing stops the bot there, and it must not go there.
	Unknown = &State{ID: -1, Name: "unknown", BlockID: -1, Hardness: -1, Fluid: "empty", Friction: Air.Friction,
		SpeedFactor: Air.SpeedFactor, JumpFactor: Air.JumpFactor, IsHarmful: true}
	// Unseen is where the bot has not looked yet. As far as it knows, there can be stone or an abyss: it neither goes
	// there nor sees through it.
	Unseen = &states[UnseenID]
)

// IsKnown is whether the bot has seen what is there. What it remembers of the other places still holds.
func (s *State) IsKnown() bool { return s != Unknown && s != Unseen }

// IsSource is whether a bucket can take its water or lava: what flows has less of it, or falls.
func (s *State) IsSource() bool { return s.FluidAmount == fullFluid && !s.IsFallingFluid }

// Of is the state with this number, which has to be lower than gamedata.StateCount.
func Of(id int) *State { return &states[id] }

func build() []State {
	out := make([]State, gamedata.StateCount+1)
	for number := range gamedata.Blocks {
		block := &gamedata.Blocks[number]
		end := gamedata.StateCount
		if number+1 < len(gamedata.Blocks) {
			end = gamedata.Blocks[number+1].FirstState
		}
		for id := block.FirstState; id < end; id++ {
			out[id] = newState(id, number, block)
		}
	}
	for id := range gamedata.StateCount {
		s := &out[id]
		s.Passage = s.Collision
		if s.IsClosedDoor {
			s.Passage = out[s.with("open", "true")].Collision
		}
	}
	cube := []geom.Box{{MaxX: 1, MaxY: 1, MaxZ: 1}}
	out[UnseenID] = State{ID: -1, Name: "unseen", BlockID: -1, Hardness: -1, Fluid: "empty", Friction: out[0].Friction,
		SpeedFactor: out[0].SpeedFactor, JumpFactor: out[0].JumpFactor, IsHarmful: true,
		Collision: cube, Outline: cube, Passage: cube, Height: 1}
	return out
}

func newState(id, number int, block *gamedata.Block) State {
	offset := id - block.FirstState
	fluid := gamedata.Fluids[block.Fluid.Of(offset)]
	s := State{
		ID: id, Name: block.Name, Block: block, BlockID: number, Hardness: block.Hardness, NeedsTool: block.NeedsTool,
		Collision: gamedata.Shapes[block.Collision.Of(offset)], Outline: gamedata.Shapes[block.Outline.Of(offset)],
		Fluid: fluid.Name, FluidAmount: fluid.Amount, FluidHeight: fluid.Height,
		Friction: block.Friction, SpeedFactor: block.SpeedFactor, JumpFactor: block.JumpFactor,
		IsAir:   block.Name == "air" || block.Name == "cave_air" || block.Name == "void_air",
		IsWater: strings.HasSuffix(fluid.Name, "water"), IsLava: strings.HasSuffix(fluid.Name, "lava"),
		IsSign: gamedata.Signs[block.Name], IsClimbable: gamedata.Climbable[block.Name],
	}
	for _, box := range s.Collision {
		s.Height = max(s.Height, box.MaxY)
	}
	s.IsFull = slices.Equal(s.Collision, []geom.Box{{MaxX: 1, MaxY: 1, MaxZ: 1}})
	if s.Name == "water" || s.Name == "lava" {
		level := s.Property("level")
		s.IsFallingFluid = len(level) > 1 || level >= "8"
	}
	s.IsClosedDoor = strings.HasSuffix(s.Name, "_door") && s.Name != "iron_door" && s.Property("open") == "false"
	s.IsHarmful = s.IsLava || Harmful[s.Name]
	s.IsSeeThrough = !s.IsLava && s.Name != "powder_snow" && (len(s.Collision) == 0 || seeThrough[s.Name] ||
		strings.HasSuffix(s.Name, "glass") || strings.HasSuffix(s.Name, "glass_pane") || strings.HasSuffix(s.Name, "_leaves"))
	if stuck, ok := StuckSpeed[s.Name]; ok {
		s.StuckSpeed = &stuck
	}
	return s
}

// place of a property: how many states one step of its value is, and its values. The last property changes the fastest.
func (s *State) place(name string) (step int, values []string) {
	if s.Block == nil {
		return 0, nil
	}
	step = 1
	for _, property := range slices.Backward(s.Block.Properties) {
		if property.Name == name {
			return step, property.Values
		}
		step *= len(property.Values)
	}
	return 0, nil
}

// Property is the value of one, "" when the block does not have it.
func (s *State) Property(name string) string {
	step, values := s.place(name)
	if values == nil {
		return ""
	}
	return values[(s.ID-s.Block.FirstState)/step%len(values)]
}

// Values that the property can have, nil when the block does not have it.
func (s *State) Values(name string) []string {
	_, values := s.place(name)
	return values
}

// with is the number of the state in which only this property is different.
func (s *State) with(name, value string) int {
	step, values := s.place(name)
	return s.ID + (slices.Index(values, value)-slices.Index(values, s.Property(name)))*step
}

// With is the state in which only this property is different.
func (s *State) With(name, value string) *State { return Of(s.with(name, value)) }

func (s *State) String() string {
	if s.Block == nil || len(s.Block.Properties) == 0 {
		return s.Name
	}
	var texts []string
	for _, property := range s.Block.Properties {
		texts = append(texts, property.Name+"="+s.Property(property.Name))
	}
	slices.Sort(texts)
	return s.Name + "[" + strings.Join(texts, ",") + "]"
}

package physics

import "math"

// Attributes are the numbers of a player that items, effects and commands change. The server sends them.
type Attributes struct {
	MovementSpeed, Gravity, JumpStrength, StepHeight, SneakingSpeed, MovementEfficiency, WaterMovementEfficiency,
	AirDragModifier, FrictionModifier, Bounciness, Scale float64

	// These do not move the body, but they come in the same packet.
	MiningEfficiency, BlockBreakSpeed, SubmergedMiningSpeed float64
}

// DefaultAttributes are those of a player without anything. [Player.createAttributes]
func DefaultAttributes() Attributes {
	return Attributes{
		MovementSpeed: float64(float32(0.1)), Gravity: 0.08, JumpStrength: float64(float32(0.42)), StepHeight: 0.6,
		SneakingSpeed: 0.3, AirDragModifier: 1, FrictionModifier: 1, Scale: 1, BlockBreakSpeed: 1,
		SubmergedMiningSpeed: 0.2,
	}
}

// ranged gives the attribute with this name and what the server limits its value to, nil for one that the bot does
// not use. [Attributes]
func (a *Attributes) ranged(name string) (value *float64, low, high float64) {
	switch name {
	case "movement_speed":
		return &a.MovementSpeed, 0, 1024
	case "gravity":
		return &a.Gravity, -1, 1
	case "jump_strength":
		return &a.JumpStrength, 0, 32
	case "step_height":
		return &a.StepHeight, 0, 10
	case "sneaking_speed":
		return &a.SneakingSpeed, 0, 1
	case "movement_efficiency":
		return &a.MovementEfficiency, 0, 1
	case "water_movement_efficiency":
		return &a.WaterMovementEfficiency, 0, 1
	case "air_drag_modifier":
		return &a.AirDragModifier, 0, 2048
	case "friction_modifier":
		return &a.FrictionModifier, 0, 2048
	case "bounciness":
		return &a.Bounciness, 0, 1
	case "scale":
		return &a.Scale, 0.0625, 16
	case "mining_efficiency":
		return &a.MiningEfficiency, 0, 1024
	case "block_break_speed":
		return &a.BlockBreakSpeed, 0, 1024
	case "submerged_mining_speed":
		return &a.SubmergedMiningSpeed, 0, 20
	}
	return nil, 0, 0
}

// Operation is how a modifier changes an attribute, with the number that it has in packets.
type Operation int

const (
	AddValue Operation = iota
	AddMultipliedBase
	AddMultipliedTotal
)

type Modifier struct {
	ID        string
	Amount    float64
	Operation Operation
}

const sprintingID = "sprinting" // names are without "minecraft:"

// Update sets an attribute, by its name in the registry, as the server has sent it. It is false for one that the bot
// does not use. The server sends the speed of who sprints with the sprint in it. That is left out, because the body
// adds it when it sprints. [AttributeInstance.calculateValue]
func (a *Attributes) Update(name string, base float64, modifiers []Modifier) bool {
	attribute, low, high := a.ranged(name)
	if attribute == nil {
		return false
	}
	for _, m := range modifiers {
		if m.Operation == AddValue {
			base += m.Amount
		}
	}
	total := base
	for _, m := range modifiers {
		if m.Operation == AddMultipliedBase {
			total += float64(base * m.Amount)
		}
	}
	for _, m := range modifiers {
		if m.Operation == AddMultipliedTotal && m.ID != sprintingID {
			total = float64(total * (1 + m.Amount))
		}
	}
	if math.IsNaN(total) { // [RangedAttribute.sanitizeValue]
		total = low
	}
	*attribute = min(high, max(low, total))
	return true
}

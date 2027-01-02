package skills

import "math"

// How common each ore is at each height, for who digs to look for it.
//
// The numbers were read out of the server jar of 26.4.1: from data/minecraft/worldgen/placed_feature/ore_*.json how many
// veins begin in a chunk and at which heights, from worldgen/feature/ore_*.json how big they are. How many blocks a vein
// of a size has was counted in 267 chunks that this server had made, where the share of ore at each height is what these
// numbers say, but for air. A tunnel through 2450 chunks, one wide and two high, showed per step about as much ore as
// oreInStep says: 0.09 iron at y 14, 0.04 diamonds at y -58, 0.2 coal at y 40. Only of iron there was more deep down, 0.03
// at y -58 and not 0.01: there are a few very big veins, which are not in these files.
//
// Emerald is not here: it is only in mountains, and the bot does not ask where it is.

// veins are one kind of them in a chunk. In the middle of the heights is the most, or everywhere as much.
type veins struct {
	inChunk    float64
	low, high  int
	isInMiddle bool
	blocks     float64 // of ore in one
}

var veinsOf = map[string][]veins{
	"coal":         {{20, 0, 192, true, 19}, {30, 136, 319, false, 19}},
	"raw_copper":   {{16, -16, 112, true, 9.5}},
	"raw_iron":     {{90, 80, 384, true, 6}, {10, -24, 56, true, 6}, {10, -64, 72, false, 2.6}},
	"raw_gold":     {{4, -64, 32, true, 6.3}, {0.5, -64, -48, false, 6.3}},
	"redstone":     {{4, -64, 15, false, 5}, {8, -96, -32, true, 5}},
	"diamond":      {{7, -144, 16, true, 2.6}, {4, -144, 16, true, 5}, {1. / 9, -144, 16, true, 9}, {2, -64, -4, false, 5}},
	"lapis_lazuli": {{2, -32, 32, true, 4.6}, {4, -64, 64, false, 4.6}},
}

const (
	blocksOfLayer = 256 // of a chunk
	worthMore     = 1.25
	lowestRock    = -64

	// Caves below this height are full of lava. In 1180 chunks of the official server a level tunnel came to lava once in 220
	// steps with its floor at -54 to -58, and once in 2000 at -53 and above.
	lavaLakes  = -54
	lavaInStep = 0.0045
)

// at is how many of them begin at the height.
func (v veins) at(y int) float64 {
	if y < v.low || y > v.high {
		return 0
	}
	if !v.isInMiddle {
		return v.inChunk / float64(v.high-v.low+1)
	}
	half := float64(v.high-v.low) / 2
	return v.inChunk * (1 - math.Abs(float64(y-v.low)-half)/half) / half
}

// oreInStep is how much ore a level tunnel, one wide and two high, comes upon with each step at this height of its floor: of
// each vein that its walls show it gets all. A vein is about a cube, so it touches the tunnel and the blocks around it, 3
// wide and 4 high, when it begins in a place that is so much wider and higher as the vein is.
func oreInStep(item string, y int) (ore float64) {
	for _, v := range veinsOf[item] {
		side := math.Cbrt(v.blocks)
		ore += v.at(y) * v.blocks / blocksOfLayer * (2 + side) * (3 + side)
	}
	return ore
}

// lavaAt is how often a level tunnel comes to lava with each step. What there is above the lakes is not worth a number.
func lavaAt(y int) float64 {
	if y <= lavaLakes {
		return lavaInStep
	}
	return 0
}

// leadsToMore is whether there is clearly more of it below the height. It is true for what has no height here.
func leadsToMore(item string, y int) bool {
	if len(veinsOf[item]) == 0 {
		return true
	}
	here := oreInStep(item, y)
	for below := lowestRock; below < y; below++ {
		if oreInStep(item, below) > here*worthMore {
			return true
		}
	}
	return false
}

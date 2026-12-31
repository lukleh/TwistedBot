// Package testworld makes a small world for tests: y 0 is the ground, the feet of the bot are at y 1.
package testworld

import (
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
)

// Flat has a ground of stone for 2 chunks in each direction from the origin.
func Flat() *grid.Grid { return New(2, "stone") }

// New has a ground of the block, none when it is "".
func New(radius int, ground string) *grid.Grid {
	g := grid.New()
	for x := -radius; x < radius; x++ {
		for z := -radius; z < radius; z++ {
			air := []*grid.Section{grid.SingleSection(0), grid.SingleSection(0), grid.SingleSection(0), grid.SingleSection(0)}
			g.Load(&grid.Chunk{Column: grid.Column{X: x, Z: z}, MinY: -16, Sections: air})
		}
	}
	if ground != "" {
		n := 16 * radius
		Fill(g, geom.Cell{X: -n, Z: -n}, geom.Cell{X: n - 1, Z: n - 1}, ground)
	}
	return g
}

// State is the number of the first state of a block that has the properties, such as "oak_door[open=true]". Dry, unless
// asked for. It panics when there is none.
func State(text string) int {
	name, rest, _ := strings.Cut(strings.TrimSuffix(text, "]"), "[")
	wanted := map[string]string{}
	for pair := range strings.SplitSeq(rest, ",") {
		if key, value, ok := strings.Cut(pair, "="); ok {
			wanted[key] = value
		}
	}
	for i := range gamedata.Blocks {
		if gamedata.Blocks[i].Name != name {
			continue
		}
		for _, property := range gamedata.Blocks[i].Properties {
			if _, ok := wanted["waterlogged"]; property.Name == "waterlogged" && !ok {
				wanted["waterlogged"] = "false"
			}
		}
		for id := gamedata.Blocks[i].FirstState; id < gamedata.StateCount && blocks.Of(id).Name == name; id++ {
			if has(blocks.Of(id), wanted) {
				return id
			}
		}
	}
	panic("no state " + text)
}

func has(state *blocks.State, wanted map[string]string) bool {
	for key, value := range wanted {
		if state.Property(key) != value {
			return false
		}
	}
	return true
}

// Fill puts the block to all cells from start to end, with both.
func Fill(g *grid.Grid, start, end geom.Cell, block string) {
	state := State(block)
	for x := start.X; x <= end.X; x++ {
		for y := start.Y; y <= end.Y; y++ {
			for z := start.Z; z <= end.Z; z++ {
				g.Change(geom.Cell{X: x, Y: y, Z: z}, state)
			}
		}
	}
}

// Put is Fill for one cell.
func Put(g *grid.Grid, cell geom.Cell, block string) { Fill(g, cell, cell, block) }

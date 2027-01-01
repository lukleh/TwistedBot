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
			g.Load(&grid.Chunk{X: x, Z: z, MinY: -16, Sections: air})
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

// Scene is a world of drawn layers, the lowest one first, as cmd/debuglog writes them out of a live run. Each layer has a
// line for each z and a letter for each x, both from the lowest cell on. The names say which block a letter is. A dot is
// air, and a question mark is what the bot has not seen, like all that is around the drawing.
func Scene(low geom.Cell, names map[rune]string, layers ...string) *grid.Grid {
	states := map[rune]int{'.': 0, '?': blocks.UnseenID}
	for letter, name := range names {
		states[letter] = State(name)
	}
	g := grid.New()
	first, minY := grid.ColumnOf(low.X, low.Z), low.Y>>4<<4
	put := func(x, y, z int, letter rune) {
		state, ok := states[letter]
		if !ok {
			panic("no name for the letter " + string(letter))
		}
		column := grid.ColumnOf(x, z)
		if !g.IsLoaded(x, z) {
			sections := make([]*grid.Section, (low.Y+len(layers)-minY)>>4+1)
			for i := range sections {
				sections[i] = grid.SingleSection(blocks.UnseenID)
			}
			g.Load(&grid.Chunk{Column: column, MinY: minY, Sections: sections})
		}
		g.Change(geom.Cell{X: x, Y: y, Z: z}, state)
	}
	for up, layer := range layers {
		for far, row := range strings.Split(strings.Trim(layer, "\n"), "\n") {
			for right, letter := range []rune(row) {
				put(low.X+right, low.Y+up, low.Z+far, letter)
			}
		}
	}
	if !g.IsLoaded(first.X<<4, first.Z<<4) {
		panic("nothing is drawn")
	}
	return g
}

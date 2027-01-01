// Command replay moves the body of the bot through the arenas of tools/physics_reference, as Referee.java does it with a
// player of the official server. It reads the same lines and writes the same "A" and "T". Besides, it reads
// "W x y z state": a block that has changed in the official server after the line before, which the physics cannot know.
//
// With the word "states" it writes what the bot knows about each state of a block, for the generator of the arenas.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/physics"
)

const sections = 8 // of 16 blocks from y 0, below there is only air

func main() {
	out := bufio.NewWriter(os.Stdout)
	var err error
	if len(os.Args) == 2 && os.Args[1] == "states" {
		err = writeStates(out)
	} else {
		err = replay(os.Stdin, out)
	}
	if err == nil {
		err = out.Flush()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type state struct {
	Name        string            `json:"name"`
	Text        string            `json:"text"` // the name with the properties
	Properties  map[string]string `json:"properties"`
	Collision   [][6]float64      `json:"collision"`
	FluidHeight float64           `json:"fluid_height"`
	Friction    float64           `json:"friction"`
	SpeedFactor float64           `json:"speed_factor"`
	JumpFactor  float64           `json:"jump_factor"`
	IsAir       bool              `json:"is_air"`
	IsWater     bool              `json:"is_water"`
	IsFalling   bool              `json:"is_falling_fluid"`
	IsClimbable bool              `json:"is_climbable"`
	IsHarmful   bool              `json:"is_harmful"`
}

func writeStates(out io.Writer) error {
	all := make([]state, gamedata.StateCount)
	for id := range all {
		s := blocks.Of(id)
		all[id] = state{Name: s.Name, Text: s.String(), Properties: map[string]string{}, Collision: [][6]float64{},
			FluidHeight: s.FluidHeight, Friction: s.Friction, SpeedFactor: s.SpeedFactor, JumpFactor: s.JumpFactor,
			IsAir: s.IsAir, IsWater: s.IsWater, IsFalling: s.IsFallingFluid, IsClimbable: s.IsClimbable,
			IsHarmful: s.IsHarmful}
		for _, property := range s.Block.Properties {
			all[id].Properties[property.Name] = s.Property(property.Name)
		}
		for _, b := range s.Collision {
			all[id].Collision = append(all[id].Collision, [6]float64{b.MinX, b.MinY, b.MinZ, b.MaxX, b.MaxY, b.MaxZ})
		}
	}
	return json.NewEncoder(out).Encode(map[string]any{"version": gamedata.Version, "states": all})
}

func replay(in io.Reader, out io.Writer) error {
	var world *grid.Grid // from the first "S" on
	var body physics.Body
	type block struct {
		cell  geom.Cell
		state int
	}
	var given []block
	attributes := map[string]float64{}
	lines := bufio.NewScanner(in)
	for number := 1; lines.Scan(); number++ {
		words := strings.Fields(lines.Text())
		kind, words := words[0], words[1:]
		name := ""
		if kind == "P" {
			name, words = words[0], words[1:]
		}
		values := make([]float64, len(words))
		for i, word := range words {
			value, err := strconv.ParseFloat(word, 64)
			if err != nil {
				return fmt.Errorf("line %d: %w", number, err)
			}
			values[i] = value
		}
		switch kind {
		case "A":
			world, given = nil, nil
			clear(attributes)
			fmt.Fprintln(out, "A")
		case "B", "W":
			b := block{geom.Cell{X: int(values[0]), Y: int(values[1]), Z: int(values[2])}, int(values[3])}
			if kind == "B" {
				given = append(given, b)
			} else {
				world.Change(b.cell, b.state)
			}
		case "P":
			attributes[name] = values[0]
		case "S":
			body = physics.New(geom.Vec{X: values[0], Y: values[1], Z: values[2]})
			for name, value := range attributes {
				if !body.Attributes.Update(name, value, nil) {
					return fmt.Errorf("line %d: the bot does not know the attribute %s", number, name)
				}
			}
			world = emptyWorld(body.Position)
			for _, b := range given {
				world.Change(b.cell, b.state)
			}
		case "V":
			body.Velocity = geom.Vec{X: values[0], Y: values[1], Z: values[2]}
		case "K":
			body.Tick(&world.View, physics.Keys{Direction: geom.Vec2{X: values[0], Z: values[1]},
				Jump: values[2] == 1, Sneak: values[3] == 1, Sprint: values[4] == 1})
			onGround := 0
			if body.OnGround {
				onGround = 1
			}
			p, v := body.Position, body.Velocity
			fmt.Fprintln(out, "T", p.X, p.Y, p.Z, v.X, v.Y, v.Z, onGround)
		default:
			return fmt.Errorf("line %d: unknown %s", number, kind)
		}
	}
	return lines.Err()
}

// emptyWorld has 5x5 chunks of air around the point.
func emptyWorld(around geom.Vec) *grid.Grid {
	g, middle := grid.New(), grid.ColumnOf(geom.Floor(around.X), geom.Floor(around.Z))
	for x := middle.X - 2; x <= middle.X+2; x++ {
		for z := middle.Z - 2; z <= middle.Z+2; z++ {
			chunk := &grid.Chunk{Column: grid.Column{X: x, Z: z}}
			for range sections {
				chunk.Sections = append(chunk.Sections, grid.SingleSection(0))
			}
			g.Load(chunk)
		}
	}
	return g
}

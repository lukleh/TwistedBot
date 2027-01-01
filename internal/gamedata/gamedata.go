// Package gamedata has the facts about the supported Minecraft version, generated from the official server (see
// tools/minecraft_data).
package gamedata

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/twistedbot/data"
)

// Block of the registry. Its states are all the combinations of its properties.
type Block struct {
	Name        string     `json:"name"`
	FirstState  int        `json:"first_state"`
	Properties  []Property `json:"properties"`
	Friction    float64    `json:"friction"`
	SpeedFactor float64    `json:"speed_factor"`
	JumpFactor  float64    `json:"jump_factor"`
	Hardness    float64    `json:"hardness"` // -1 for what cannot be broken
	NeedsTool   bool       `json:"needs_tool"`
	Collision   PerState   `json:"collision"` // index to Shapes
	Outline     PerState   `json:"outline"`
	Fluid       PerState   `json:"fluid"` // index to Fluids
}

type Property struct {
	Name   string
	Values []string
}

func (p *Property) UnmarshalJSON(text []byte) error {
	return json.Unmarshal(text, &[]any{&p.Name, &p.Values})
}

// PerState is one number for all the states of a block, or one for each.
type PerState []int

func (p *PerState) UnmarshalJSON(text []byte) error {
	if text[0] == '[' {
		return json.Unmarshal(text, (*[]int)(p))
	}
	*p = make([]int, 1)
	return json.Unmarshal(text, &(*p)[0])
}

func (p PerState) Of(offset int) int {
	if len(p) == 1 {
		return p[0]
	}
	return p[offset]
}

type Fluid struct {
	Name   string // empty, water or lava
	Amount int
	Height float64
}

func (f *Fluid) UnmarshalJSON(text []byte) error {
	return json.Unmarshal(text, &[]any{&f.Name, &f.Amount, &f.Height})
}

// Recipe of the crafting table. Width is 0 when the order does not matter.
type Recipe struct {
	Item  string
	Count int
	Width int
	Slots []int // indexes to Ingredients, -1 for an empty place
}

func (r *Recipe) UnmarshalJSON(text []byte) error {
	var slots []*int
	if err := json.Unmarshal(text, &[]any{&r.Item, &r.Count, &r.Width, &slots}); err != nil {
		return err
	}
	for _, slot := range slots {
		if slot == nil {
			r.Slots = append(r.Slots, -1)
		} else {
			r.Slots = append(r.Slots, *slot)
		}
	}
	return nil
}

type file struct {
	Version           string                                 `json:"version"`
	Protocol          int                                    `json:"protocol"`
	Packets           map[string]map[string]map[string]int32 `json:"packets"`
	Blocks            []Block                                `json:"blocks"`
	StateCount        int                                    `json:"state_count"`
	Shapes            [][][6]float64                         `json:"shapes"`
	Fluids            []Fluid                                `json:"fluids"`
	Climbable         []string                               `json:"climbable"`
	Signs             []string                               `json:"signs"`
	Items             []string                               `json:"items"`
	Ingredients       [][]string                             `json:"ingredients"`
	Recipes           []Recipe                               `json:"recipes"`
	Entities          []string                               `json:"entities"`
	Components        []string                               `json:"components"`
	Attributes        []string                               `json:"attributes"`
	Effects           []string                               `json:"effects"`
	Menus             []string                               `json:"menus"`
	Particles         []string                               `json:"particles"`
	ParticlesWithData []string                               `json:"particles_with_data"`
	ComponentValues   []string                               `json:"component_values"`
	ItemComponents    [][]int                                `json:"item_components"`
	EntityValueKinds  []string                               `json:"entity_value_kinds"`
	EntityFields      [][]string                             `json:"entity_fields"`
}

var loaded = load()

var (
	Version           = loaded.Version
	Protocol          = loaded.Protocol
	PacketIDs         = loaded.Packets // state -> "clientbound" or "serverbound" -> name -> id
	PacketNames       = names(loaded.Packets)
	Blocks            = loaded.Blocks
	StateCount        = loaded.StateCount
	Shapes            = shapes(loaded.Shapes)
	Fluids            = loaded.Fluids
	Climbable         = set(loaded.Climbable)
	Signs             = set(loaded.Signs)
	Items             = loaded.Items
	ItemIDs           = numbers(loaded.Items)
	Ingredients       = loaded.Ingredients
	Recipes           = loaded.Recipes
	Entities          = loaded.Entities
	EntityIDs         = numbers(loaded.Entities)
	Components        = loaded.Components
	Attributes        = loaded.Attributes
	Effects           = loaded.Effects
	Menus             = loaded.Menus
	Particles         = loaded.Particles
	ParticlesWithData = set(loaded.ParticlesWithData)
	ComponentValues   = loaded.ComponentValues // in hex, as on the wire
	ItemComponents    = loaded.ItemComponents  // for each item indexes of what it has from the start
	EntityValueKinds  = loaded.EntityValueKinds
	EntityFields      = loaded.EntityFields
	Bodies            = bodies() // by the name of the kind
)

// Body is how wide and how high an entity is when it is grown.
type Body struct{ Width, Height float64 }

func bodies() map[string]Body {
	var sizes map[string][2]float64
	if err := json.Unmarshal(data.Bodies, &sizes); err != nil {
		panic(fmt.Sprintf("the data of the game in the program is broken: %v", err))
	}
	out := make(map[string]Body, len(sizes))
	for name, size := range sizes {
		out[name] = Body{size[0], size[1]}
	}
	return out
}

func load() (f file) {
	packed, err := gzip.NewReader(bytes.NewReader(data.Minecraft))
	if err == nil {
		err = json.NewDecoder(packed).Decode(&f)
	}
	if err != nil {
		panic(fmt.Sprintf("the data of the game in the program is broken: %v", err))
	}
	return f
}

func set(names []string) map[string]bool {
	out := make(map[string]bool, len(names))
	for _, name := range names {
		out[name] = true
	}
	return out
}

func numbers(names []string) map[string]int {
	out := make(map[string]int, len(names))
	for i, name := range names {
		out[name] = i
	}
	return out
}

func names(ids map[string]map[string]map[string]int32) map[string]map[string]map[int32]string {
	out := map[string]map[string]map[int32]string{}
	for state, sides := range ids {
		out[state] = map[string]map[int32]string{}
		for side, packets := range sides {
			out[state][side] = make(map[int32]string, len(packets))
			for name, id := range packets {
				out[state][side][id] = name
			}
		}
	}
	return out
}

func shapes(all [][][6]float64) [][]geom.Box {
	out := make([][]geom.Box, len(all))
	for i, boxes := range all {
		for _, b := range boxes {
			out[i] = append(out[i], geom.Box{MinX: b[0], MinY: b[1], MinZ: b[2], MaxX: b[3], MaxY: b[4], MaxZ: b[5]})
		}
	}
	return out
}

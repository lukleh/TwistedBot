package physics

import (
	"compress/gzip"
	"encoding/json"
	"math"
	"os"
	"strconv"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
)

// The paths come from the official server, see tools/physics_reference/run.py, which writes them with --save.
const recordings = "../../tests/unit/physics_cases.json.gz"

type recordedCase struct {
	Kind       string
	Names      []string // of the block states, their numbers change with every version
	Start      [3]float64
	Keys       []recordedKeys
	Attributes map[string]float64
	Blocks     layers
	Velocities []velocityAt
	Changes    []changesAt
	Path       [3][]int64 // each number is the difference from the one before
	OnGround   []int      `json:"on_ground"`
}

type recordedKeys struct {
	Keys  Keys
	Ticks int
}

func (k *recordedKeys) UnmarshalJSON(text []byte) error {
	key := &k.Keys
	return json.Unmarshal(text,
		&[]any{&[]any{&key.Direction.X, &key.Direction.Z, &key.Jump, &key.Sneak, &key.Sprint}, &k.Ticks})
}

// velocityAt is what the server gives before a tick, as after a hit.
type velocityAt struct {
	Tick     int
	Velocity [3]float64
}

func (v *velocityAt) UnmarshalJSON(text []byte) error {
	return json.Unmarshal(text, &[]any{&v.Tick, &v.Velocity})
}

// changesAt are blocks that have changed after a tick, or before the first one when it is -1.
type changesAt struct {
	Tick   int
	Blocks [][4]int // coordinates and the index of the name
}

func (c *changesAt) UnmarshalJSON(text []byte) error {
	return json.Unmarshal(text, &[]any{&c.Tick, &c.Blocks})
}

// layers are pictures from the lowest corner up: a row for each x, a letter for each block, and dots for air.
type layers struct {
	Corner [3]int
	Rows   []string
}

func (l *layers) UnmarshalJSON(text []byte) error {
	return json.Unmarshal(text, &[]any{&l.Corner, &l.Rows})
}

func (l *layers) each(do func(cell geom.Cell, index int)) {
	for y, rows := range l.Rows {
		x, z := 0, 0
		for _, letter := range rows {
			switch {
			case letter == '/':
				x, z = x+1, 0
				continue
			case 'a' <= letter && letter <= 'z':
				do(geom.Cell{X: l.Corner[0] + x, Y: l.Corner[1] + y, Z: l.Corner[2] + z}, int(letter-'a'))
			case 'A' <= letter && letter <= 'Z':
				do(geom.Cell{X: l.Corner[0] + x, Y: l.Corner[1] + y, Z: l.Corner[2] + z}, int(letter-'A')+26)
			case '0' <= letter && letter <= '9':
				do(geom.Cell{X: l.Corner[0] + x, Y: l.Corner[1] + y, Z: l.Corner[2] + z}, int(letter-'0')+52)
			}
			z++
		}
	}
}

// emptyWorld has 5x5 chunks of air around the point, from y 0 to 127.
func emptyWorld(around geom.Vec) *grid.Grid {
	g, middle := grid.New(), grid.ColumnOf(geom.Floor(around.X), geom.Floor(around.Z))
	for x := middle.X - 2; x <= middle.X+2; x++ {
		for z := middle.Z - 2; z <= middle.Z+2; z++ {
			chunk := &grid.Chunk{Column: grid.Column{X: x, Z: z}}
			for range 8 {
				chunk.Sections = append(chunk.Sections, grid.SingleSection(0))
			}
			g.Load(chunk)
		}
	}
	return g
}

func (a *Attributes) set(t testing.TB, name string, value float64) {
	t.Helper()
	if !a.Update(name, value, nil) {
		t.Fatalf("no attribute %s", name)
	}
}

func TestSamePathsAsTheOfficialCode(t *testing.T) {
	file, err := os.Open(recordings)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var saved struct {
		Version string
		Digits  int
		Cases   []recordedCase
	}
	unpacked, err := gzip.NewReader(file)
	if err == nil {
		err = json.NewDecoder(unpacked).Decode(&saved)
	}
	if err != nil {
		t.Fatal(err)
	}
	if saved.Version != gamedata.Version {
		t.Fatalf("the cases are from %s, the data from %s", saved.Version, gamedata.Version)
	}
	if len(saved.Cases) != 361 {
		t.Errorf("%d cases instead of 361", len(saved.Cases))
	}
	states := map[string]int{}
	for id := range gamedata.StateCount {
		states[blocks.Of(id).String()] = id
	}
	unit := math.Pow10(saved.Digits)
	for number, c := range saved.Cases {
		t.Run(strconv.Itoa(number)+" "+c.Kind, func(t *testing.T) { c.replay(t, states, unit) })
	}
}

func (c *recordedCase) replay(t *testing.T, states map[string]int, unit float64) {
	ids := make([]int, len(c.Names))
	for i, name := range c.Names {
		id, ok := states[name]
		if !ok {
			t.Fatalf("no state %s", name)
		}
		ids[i] = id
	}
	body := New(geom.Vec{X: c.Start[0], Y: c.Start[1], Z: c.Start[2]})
	for name, value := range c.Attributes {
		body.Attributes.set(t, name, value)
	}
	g := emptyWorld(body.Position)
	c.Blocks.each(func(cell geom.Cell, index int) { g.Change(cell, ids[index]) })
	change := func(tick int) {
		for _, changes := range c.Changes {
			if changes.Tick == tick {
				for _, b := range changes.Blocks {
					g.Change(geom.Cell{X: b[0], Y: b[1], Z: b[2]}, ids[b[3]])
				}
			}
		}
	}
	change(-1)
	var official [3]int64
	for i := range official {
		official[i] = int64(math.RoundToEven(c.Start[i] * unit))
	}
	tick := 0
	for _, keys := range c.Keys {
		for range keys.Ticks {
			for _, v := range c.Velocities {
				if v.Tick == tick {
					body.Velocity = geom.Vec{X: v.Velocity[0], Y: v.Velocity[1], Z: v.Velocity[2]}
				}
			}
			body.Tick(&g.View, keys.Keys)
			for i := range official {
				official[i] += c.Path[i][tick]
			}
			want := geom.Vec{
				X: float64(official[0]) / unit, Y: float64(official[1]) / unit, Z: float64(official[2]) / unit}
			if away := body.Position.Distance(want); !(away <= 2/unit) || body.OnGround != (c.OnGround[tick] == 1) {
				t.Fatalf("tick %d: at %v, on the ground: %v; official %v, %v",
					tick, body.Position, body.OnGround, want, c.OnGround[tick] == 1)
			}
			change(tick)
			tick++
		}
	}
	if tick != len(c.OnGround) {
		t.Errorf("%d ticks instead of %d", tick, len(c.OnGround))
	}
}

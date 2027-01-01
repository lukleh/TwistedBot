// Package know says what there is in the game and how to get it: all ways to each item, block, mob, effect, enchantment and
// place, what each way needs and gives, and what a thing is good for.
//
// These are the rules of the game, as a player knows them, made from the official server (see tools/minecraft_data).
// Nothing here knows this world, the bot or its goals, so whoever decides can ask. What the asker knows about its own
// world, it says in Now.
//
// A thing is a name such as "item:iron_pickaxe", with a property where the id is not enough: "block:wheat{age=7}". To have
// an item is to have it in the bag. A block is in reach, a mob in front of the bot, an effect on it, and a place is one
// that it can get to. The data are read only, and read when somebody asks for the first time.
package know

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/lukleh/TwistedBot/twistedbot/data"
)

// Thing is the number of a name.
type Thing int32

// Action is what the bot has to do for a way.
type Action uint8

// Need is any of these things, so many for each run.
type Need struct {
	Of    []Thing
	Count float64
	Stays bool      // a tool, a station or a place: it is there afterwards, and one is enough for all runs
	Share bool      // it stays, but each run takes the part Count of it: a structure has only so many chests
	Work  []float64 // beside Of: the ticks for one run with this one, which wears out by one use then
}

// Gift is what comes of a way.
type Gift struct {
	Thing  Thing
	Mean   float64 // the expected number
	Chance float64 // of getting any
}

// Way is one way to get something. Several runs are done one after another.
type Way struct {
	Action Action
	Gives  []Gift
	Needs  []Need
	Once   float64 // ticks to find the first one, not again for the next ones
	Ticks  float64 // at work, for each run
	Wait   float64 // for each run, while the bot can do something else
	Grows  float64 // the same, but all runs do it at the same time: plants, copper, animals
	Danger float64 // health that it is expected to cost, for each run, without armour
	Itself float64 // so many of Gives[0] have to be there first and stay, such as for breeding
	When   []Condition
	Source string // the file of the game, or the class and method
}

// Condition is told, but the search does not use it. When the bot has to do something for it, it is a Need.
type Condition struct {
	// height: of the feet; where most of it is. light: of the place where a mob comes. biome: in one of these. on: these
	// blocks are under a mob that comes. moon: it has one of these phases. one chunk of: so many. mobs: these monsters
	// wait there. villager of: only those of this land trade it. one of: it is one of these, nobody knows which.
	// under water, under the sky: as it says.
	Kind      string
	Low, High float64
	Names     []string
}

func (c *Condition) UnmarshalJSON(text []byte) error {
	return json.Unmarshal(text, &[]any{&c.Kind, &c.Low, &c.High, &c.Names})
}

// Facts are what is known about a thing beside the ways: what it is good for. Zero is for what does not apply.
type Facts struct {
	Stack      int      `json:"stack,omitempty"`
	Durability int      `json:"durability,omitempty"` // uses, 0 for what does not wear out
	Fuel       int      `json:"fuel,omitempty"`       // ticks of burning
	Compost    float64  `json:"compost,omitempty"`    // chance to fill the composter by a layer
	Food       int      `json:"food,omitempty"`       // what it fills
	Saturation float64  `json:"saturation,omitempty"`
	Armour     float64  `json:"armour,omitempty"`
	Damage     float64  `json:"damage,omitempty"` // of one blow, by who holds it or by the mob
	Health     float64  `json:"health,omitempty"`
	Hostile    bool     `json:"hostile,omitempty"`
	Light      int      `json:"light,omitempty"`
	Hardness   float64  `json:"hardness,omitempty"` // below 0 nobody can break it
	Effects    []Effect `json:"effects,omitempty"`  // for who eats, drinks or is hit by it
	Highest    int      `json:"highest,omitempty"`  // level of an enchantment. Two of the same at an anvil give one more
	Weight     int      `json:"weight,omitempty"`   // how often the enchantment is drawn, against the others
	Says       string   `json:"says,omitempty"`     // what an effect or an enchantment does
}

// Effect that something gives, for so many ticks.
type Effect struct {
	Name  string `json:"name"`
	Level int    `json:"level"`
	Ticks int    `json:"ticks"`
}

type use struct {
	way  int32
	need int32
}

// road is one gift of a way: a way that gives three things is a road to each of them.
type road struct {
	way   int32
	gives Thing
	mean  float64
}

type library struct {
	version string
	names   []string
	numbers map[string]Thing
	actions []string
	sets    [][]Thing
	ways    []Way
	setOf   [][]int32 // for each way, the number of the set of each need
	facts   map[string]Facts
	none    map[string]string // why it cannot be had
	to      [][]int32         // for each thing, the ways that give it
	in      [][]int32         // for each thing, the sets in which it is
	uses    [][]use           // for each set, where it is needed
	roads   []road
	first   []int32   // for each way, its first road; the others follow
	roadsTo [][]int32 // for each thing
	lasts   []float64 // for each thing, how often it can be used; 0 for what does not wear out
	search  map[Action]bool
}

var books = sync.OnceValue(func() *library { return read(data.Know) })

type file struct {
	Version string            `json:"version,omitempty"`
	Things  []string          `json:"things,omitempty"`
	Actions []string          `json:"actions,omitempty"`
	Sources []string          `json:"sources,omitempty"`
	Sets    [][]Thing         `json:"sets,omitempty"`
	Ways    []row             `json:"ways,omitempty"`
	Facts   map[string]Facts  `json:"facts,omitempty"`
	None    map[string]string `json:"none,omitempty"`
}

// row is a way as it is in the file, with numbers instead of names.
type row struct {
	way    Way
	sets   []int32
	source int
}

func (r *row) UnmarshalJSON(text []byte) error {
	var gives [][3]float64
	var needs []needRow
	w := &r.way
	if err := json.Unmarshal(text, &[]any{&w.Action, &gives, &needs, &w.Once, &w.Ticks, &w.Wait, &w.Grows, &w.Danger, &w.Itself,
		&w.When, &r.source}); err != nil {
		return err
	}
	for _, g := range gives {
		w.Gives = append(w.Gives, Gift{Thing(g[0]), g[1], g[2]})
	}
	for _, n := range needs {
		w.Needs = append(w.Needs, Need{Count: n.count, Stays: n.stays > 0, Share: n.stays == 2, Work: n.work})
		r.sets = append(r.sets, n.set)
	}
	return nil
}

type needRow struct {
	set   int32
	count float64
	stays int
	work  []float64
}

func (n *needRow) UnmarshalJSON(text []byte) error {
	return json.Unmarshal(text, &[]any{&n.set, &n.count, &n.stays, &n.work})
}

func read(packed []byte) *library {
	var f file
	unpacked, err := gzip.NewReader(bytes.NewReader(packed))
	if err == nil {
		err = json.NewDecoder(unpacked).Decode(&f)
	}
	if err != nil {
		panic(fmt.Sprintf("what is known about the game is broken in the program: %v", err))
	}
	return newLibrary(&f)
}

func newLibrary(f *file) *library {
	l := &library{version: f.Version, names: f.Things, numbers: make(map[string]Thing, len(f.Things)), actions: f.Actions,
		sets: f.Sets, ways: make([]Way, len(f.Ways)), setOf: make([][]int32, len(f.Ways)), facts: f.Facts, none: f.None,
		roadsTo: make([][]int32, len(f.Things)), lasts: make([]float64, len(f.Things)), search: map[Action]bool{},
		to: make([][]int32, len(f.Things)), in: make([][]int32, len(f.Things)), uses: make([][]use, len(f.Sets))}
	for i, name := range f.Things {
		l.numbers[name] = Thing(i)
		plain, _, _ := strings.Cut(name, "{") // a pickaxe with silk touch lasts as long as another one
		l.lasts[i] = float64(f.Facts[plain].Durability)
	}
	for i, action := range f.Actions {
		l.search[Action(i)] = slices.Contains([]string{"find", "mine", "follow eyes"}, action)
	}
	for i, set := range f.Sets {
		for _, t := range set {
			l.in[t] = append(l.in[t], int32(i))
		}
	}
	for i, r := range f.Ways {
		r.way.Source = f.Sources[r.source]
		for k, set := range r.sets {
			r.way.Needs[k].Of = f.Sets[set]
			l.uses[set] = append(l.uses[set], use{int32(i), int32(k)})
		}
		l.first = append(l.first, int32(len(l.roads)))
		for _, g := range r.way.Gives {
			l.to[g.Thing] = append(l.to[g.Thing], int32(i))
			l.roadsTo[g.Thing] = append(l.roadsTo[g.Thing], int32(len(l.roads)))
			l.roads = append(l.roads, road{int32(i), g.Thing, g.Mean})
		}
		l.ways[i], l.setOf[i] = r.way, r.sets
	}
	return l
}

// Named is the thing with that name, not ok when there is none.
func Named(name string) (Thing, bool) {
	t, ok := books().numbers[name]
	return t, ok
}

// Things are the names of all, in no order that means something.
func Things() []string { return books().names }

// Version of the game.
func Version() string { return books().version }

func (t Thing) String() string  { return books().names[t] }
func (a Action) String() string { return books().actions[a] }

// Actions are the names of all of them.
func Actions() []string { return books().actions }

// To are all ways to get it.
func To(t Thing) []*Way {
	l := books()
	out := make([]*Way, len(l.to[t]))
	for i, w := range l.to[t] {
		out[i] = &l.ways[w]
	}
	return out
}

// For are all ways that need it: what it is good for, beside its facts.
func For(t Thing) []*Way {
	l := books()
	var out []*Way
	seen := map[int32]bool{}
	for _, set := range l.in[t] {
		for _, u := range l.uses[set] {
			if !seen[u.way] {
				seen[u.way] = true
				out = append(out, &l.ways[u.way])
			}
		}
	}
	return out
}

// FactsOf says what else is known about it.
func FactsOf(t Thing) Facts {
	l := books()
	return l.facts[l.names[t]]
}

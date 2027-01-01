package path_test

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// recorded is what the bot in Python, which was before this one, said about random ground. Its steps were proven on the
// official server. What has made the file is gone with it, so the cases cannot be made again.
type recorded struct {
	Blocks [][4]int
	Start  [3]int
	Places []recordedPlace
}

type recordedPlace struct {
	cell   [3]int
	floor  float64
	flags  int
	next   [][4]int // the fourth: 1 for a danger behind, 2 for a field that it spoils
	before [][3]int
}

func (p *recordedPlace) UnmarshalJSON(text []byte) error {
	return json.Unmarshal(text, &[]any{&p.cell, &p.floor, &p.flags, &p.next, &p.before})
}

func cellOf(c [3]int) geom.Cell { return geom.Cell{X: c[0], Y: c[1], Z: c[2]} }

func bit(value int, conditions ...bool) (out int) {
	for _, condition := range conditions {
		if condition {
			out += value
		}
		value *= 2
	}
	return out
}

// losesItsHold is the other one: from one vine or ladder to another over a corner, with no floor in either. Or to one that
// hangs a block higher and to the side: above its own it falls before it is over there, see
// TestGetsFromWhatItHoldsToWhatHangsHigher, which tries them all, and test_goes_up_before_it_goes_over_to_another_vine.
func losesItsHold(space *path.Space, from, to geom.Cell) bool {
	hangs := func(p *path.Place) bool { return p.CanHold && !p.CanStand && !p.Block.IsWater }
	a, b := space.At(from), space.At(to)
	isHigher := to.Y > from.Y && (from.X != to.X || from.Z != to.Z) && a.CanHold && !a.CanStand && hangs(b)
	return isHigher || from.X != to.X && from.Z != to.Z && hangs(a) && hangs(b)
}

// fallsIntoADoor: the Python bot took such a step, and could not open the door from there.
func fallsIntoADoor(space *path.Space, from, to geom.Cell) bool {
	return space.At(to).Block.IsClosedDoor && space.At(from).FloorY-space.At(to).FloorY > 1
}

func TestStepsAreThoseOfThePythonBot(t *testing.T) {
	file, err := os.Open("testdata/steps.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	unpacked, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	var worlds []recorded
	if err := json.NewDecoder(unpacked).Decode(&worlds); err != nil {
		t.Fatal(err)
	}
	steps := 0
	for n, world := range worlds {
		g := testworld.New(1, "")
		for _, b := range world.Blocks {
			g.Change(geom.Cell{X: b[0], Y: b[1], Z: b[2]}, b[3])
		}
		start := cellOf(world.Start)
		space, reachable := path.NewSpaceFrom(&g.View, start), 0
		for _, want := range world.Places {
			place := space.At(cellOf(want.cell))
			if place.IsReachable() {
				reachable++
			}
			flags := bit(1, place.CanBe, place.CanStand, place.CanHold, place.IsSlippery)
			if place.FloorY != want.floor || flags != want.flags {
				t.Fatalf("world %d, start %v: %+v instead of %v %v", n, start, place, want.floor, want.flags)
			}
			var next [][4]int
			for _, to := range space.Next(place) {
				next = append(next, [4]int{to.Cell.X, to.Cell.Y, to.Cell.Z,
					bit(1, space.IsDangerBehind(place, to), path.SpoilsFarmland(place, to))})
			}
			want.next = slices.DeleteFunc(want.next, func(to [4]int) bool {
				return fallsIntoADoor(space, place.Cell, cell(to[0], to[1], to[2])) || losesItsHold(space, place.Cell, cell(to[0], to[1], to[2]))
			})
			if !slices.Equal(next, want.next) {
				t.Fatalf("world %d, start %v: from %v to %v instead of %v", n, start, place.Cell, next, want.next)
			}
			var before [][3]int
			if place.IsReachable() {
				for _, from := range space.Before(place) {
					before = append(before, [3]int{from.Cell.X, from.Cell.Y, from.Cell.Z})
				}
			}
			want.before = slices.DeleteFunc(want.before, func(from [3]int) bool {
				return fallsIntoADoor(space, cell(from[0], from[1], from[2]), place.Cell) || losesItsHold(space, cell(from[0], from[1], from[2]), place.Cell)
			})
			if !slices.Equal(before, want.before) {
				t.Fatalf("world %d, start %v: to %v from %v instead of %v", n, start, place.Cell, before, want.before)
			}
			steps += len(next)
		}
		count := 0
		for x := -5; x <= 5; x++ {
			for z := -5; z <= 5; z++ {
				for y := -3; y < 9; y++ {
					if space.At(geom.Cell{X: x, Y: y, Z: z}).IsReachable() {
						count++
					}
				}
			}
		}
		if count != reachable {
			t.Fatalf("world %d: %d places instead of %d", n, count, reachable)
		}
	}
	if steps < 1000 {
		t.Error("these worlds show nothing")
	}
}

// ---- the ground for the tests

type part struct {
	from, to geom.Cell
	block    string
}

func cell(x, y, z int) geom.Cell { return geom.Cell{X: x, Y: y, Z: z} }

func fill(x0, y0, z0, x1, y1, z1 int, block string) part {
	return part{cell(x0, y0, z0), cell(x1, y1, z1), block}
}

func put(x, y, z int, block string) part { return fill(x, y, z, x, y, z, block) }

func ground(radius int, parts ...part) *grid.Grid { return on("stone", radius, parts...) }

func on(floor string, radius int, parts ...part) *grid.Grid {
	g := testworld.New(radius, floor)
	for _, p := range parts {
		testworld.Fill(g, p.from, p.to, p.block)
	}
	return g
}

// corridor has only one way from x 0 to x 6, through z 0.
func corridor(parts ...part) *grid.Grid {
	return ground(2, append([]part{fill(-2, 1, -1, 8, 5, -1, "stone"), fill(-2, 1, 1, 8, 5, 1, "stone"),
		fill(-2, 1, 0, -2, 5, 0, "stone"), fill(8, 1, 0, 8, 5, 0, "stone")}, parts...)...)
}

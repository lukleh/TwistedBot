package path_test

import (
	"math"
	"slices"
	"testing"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

func TestCellOfVehicle(t *testing.T) {
	g := ground(1, fill(6, -16, 0, 6, 0, 0, "air"), fill(8, -2, -3, 11, 0, 3, "air"), put(13, 0, 0, "water"),
		put(14, 1, 0, "powered_rail[shape=ascending_east]"))
	for _, c := range []struct {
		at   geom.Vec
		want geom.Cell
		ok   bool
	}{
		{geom.Vec{X: 3.5, Y: 1, Z: 0.5}, cell(3, 1, 0), true},
		{geom.Vec{X: 3.5, Y: 2.6, Z: 0.5}, geom.Cell{}, false}, // in a jump
		{geom.Vec{X: 9.5, Y: 1.4, Z: 0.5}, geom.Cell{}, false}, // in a jump over a trench
		{geom.Vec{X: 3.5, Y: 1.0625, Z: 0.5}, cell(3, 1, 0), true},
		{geom.Vec{X: 14.99, Y: 2.05, Z: 0.5}, cell(14, 1, 0), true}, // a minecart at the top of a slope
		{geom.Vec{X: 13.5, Y: 0.5, Z: 0.5}, cell(13, 0, 0), true},   // a boat on water
	} {
		if got, ok := path.CellOfVehicle(&g.View, c.at); ok != c.ok || ok && got != c.want {
			t.Errorf("%v: %v %v", c.at, got, ok)
		}
	}
	// the middle is over a deep hole, the legs beside it
	got, ok := path.CellOfVehicle(&g.View, geom.Vec{X: 6.5, Y: 1, Z: 0.5})
	if !ok || got.Y != 1 || max(got.X-6, 6-got.X, got.Z, -got.Z) != 1 {
		t.Error(got, ok)
	}
}

func TestCellsBelow(t *testing.T) {
	g := ground(1, put(2, 2, 0, "oak_wall_sign[facing=north]"))
	if c, ok := path.CellBelow(&g.View, geom.Vec{X: 4.5, Y: 40.2, Z: 0.5}); !ok || c != cell(4, 1, 0) {
		t.Error(c, ok)
	}
	if c, ok := path.CellBelow(&g.View, geom.Vec{X: 4.5, Y: 90, Z: 0.5}); ok {
		t.Error("too high:", c)
	}
	if c := path.CellAtSign(&g.View, cell(2, 2, 0)); c != cell(2, 1, 0) {
		t.Error(c)
	}
}

// From a jungle: the bot hung on the vine, and there was no way from there.
func TestPlacesToGetFree(t *testing.T) {
	g := ground(1, fill(1, 1, 0, 1, 6, 0, "jungle_log"), put(0, 1, 0, "vine[east=true]"),
		put(0, 2, 0, "cocoa[facing=east,age=1]"), put(0, 1, 1, "vine[north=true]"))
	body := geom.Vec{X: 0.2625, Y: 1.921, Z: 0.5012}
	places := path.PlacesToGetFree(&g.View, cell(0, 1, 0), body)
	if len(places) == 0 || places[0].Cell != cell(-1, 1, 0) {
		t.Fatal(places)
	}
	for i, place := range places {
		if !place.IsReachable() || i > 0 && horizontal(place, body) < horizontal(places[i-1], body) {
			t.Error(place.Cell)
		}
	}
	testworld.Put(g, cell(-1, 0, 0), "air")
	testworld.Put(g, cell(-1, -1, 0), "stone")
	if places := path.PlacesToGetFree(&g.View, cell(0, 1, 0), body); len(places) == 0 || places[0].Cell != cell(-1, 0, 0) {
		t.Error("it can also go down:", places)
	}
	if places := path.PlacesToGetFree(&g.View, cell(-1, 0, 0), geom.Vec{X: -0.5, Y: 1, Z: 0.5}); places != nil {
		t.Error("it is free:", places)
	}
}

func horizontal(p *path.Place, body geom.Vec) float64 {
	return geom.Vec2{X: p.Middle().X - body.X, Z: p.Middle().Z - body.Z}.Size()
}

func TestStopsNearSomebody(t *testing.T) {
	var way []geom.Cell
	for i := range 7 {
		way = append(way, cell(i, 1, i))
	}
	for _, c := range []struct {
		near geom.Vec
		less int
	}{
		{geom.Vec{X: 6.5, Y: 1, Z: 6.5}, 2}, {geom.Vec{X: 6.7, Y: 1, Z: 6.7}, 1},
		{geom.Vec{X: 7.5, Y: 1, Z: 7}, 1}, {geom.Vec{X: 8, Y: 1, Z: 8}, 0}, // to a rider beside the last cell
	} {
		if got := path.Shorten(way, c.near); !slices.Equal(got, way[:len(way)-c.less]) {
			t.Errorf("%v: %v", c.near, got)
		}
	}
	if got := path.Shorten([]geom.Cell{here, cell(1, 1, 0)}, geom.Vec{X: 1.5, Y: 1, Z: 0.5}); len(got) != 0 {
		t.Error("it is near already:", got)
	}
}

func TestOpenWay(t *testing.T) {
	from := geom.Vec{X: 0.5, Y: 1, Z: 0.5}
	for name, block := range map[string]part{
		"nothing": put(0, 9, 9, "air"), "hole": fill(4, -1, 0, 4, 0, 0, "air"), "wall": put(4, 1, 0, "stone"),
		"lava": put(4, 0, 0, "lava"), "step": put(4, 1, 0, "stone_slab"), "water": put(4, 0, 0, "water"),
		"ice": put(4, 0, 0, "ice"), "door": put(4, 1, 0, "oak_door[open=true]"),
	} {
		g := ground(2, block)
		space := path.NewSpace(&g.View)
		if space.IsOpenWay(from, cell(8, 1, 0), path.Around) != (name == "nothing") {
			t.Error(name)
		}
		if !space.IsOpenWay(from, cell(2, 1, 0), path.Around) {
			t.Error(name, "is farther than that")
		}
	}
	g := ground(2)
	if path.NewSpace(&g.View).IsOpenWay(from, cell(12, 1, 0), path.Around) {
		t.Error("too far")
	}
	if path.NewSpace(&g.View).IsOpenWay(geom.Vec{X: math.NaN(), Y: 1, Z: 0.5}, cell(2, 1, 0), path.Around) {
		t.Error("nobody knows from where")
	}
	testworld.Put(g, cell(2, 1, 1), "stone") // beside the way
	space := path.NewSpace(&g.View)
	if space.IsOpenWay(from, cell(4, 1, 0), path.Around) || !space.IsOpenWay(from, cell(4, 1, 0), path.Touched) {
		t.Error("the bot goes past it, but not straight from cell to cell")
	}
}

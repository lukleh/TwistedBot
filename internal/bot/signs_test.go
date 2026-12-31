package bot

import (
	"testing"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

func TestSigns(t *testing.T) {
	g := testworld.Flat()
	var signs Signs
	put := func(x int, lines ...string) geom.Cell {
		cell := geom.Cell{X: x, Y: 1}
		testworld.Put(g, cell, "oak_sign")
		signs.update(cell, [4]string(append(lines, "", "", "", "")[:4]))
		return cell
	}
	put(1, "Waypoint", "2", "Tour", "shop")
	put(2, "waypoint", "-1,5", "tour")
	first := put(3, "waypoint", " My  Home ")
	put(4, "waypoint", "7")
	put(5, "hello", "shop")
	second := put(6, "waypoint", "my home")
	order := ""
	for _, sign := range signs.InGroup(g, "tour") {
		order += sign.Cell.String()
	}
	if order != "<2 1 0><1 1 0>" {
		t.Error(order)
	}
	for name, want := range map[string]geom.Cell{"shop": {X: 1, Y: 1}, "tour 2": {X: 1, Y: 1}, "tour -1.5": {X: 2, Y: 1},
		"7": {X: 4, Y: 1}, "my home": second} {
		if sign, ok := signs.Find(g, name); !ok || sign.Cell != want {
			t.Error(name, sign, ok)
		}
	}
	put(3, "waypoint", "my home") // it is the same, that does not make it newer
	if sign, _ := signs.Find(g, "my home"); sign.Cell != second {
		t.Error(sign)
	}
	testworld.Put(g, second, "stone")
	if sign, _ := signs.Find(g, "my home"); sign.Cell != first {
		t.Error("the newer one is broken", sign)
	}
	for _, name := range []string{"", "tour", "tour 3", "nothing"} {
		if sign, ok := signs.Find(g, name); ok {
			t.Error(name, sign)
		}
	}
	far := geom.Cell{X: 5000}
	signs.update(far, [4]string{"waypoint", "far"})
	if _, ok := signs.Find(g, "far"); !ok {
		t.Error("it is not loaded, so it is believed to be there")
	}
}

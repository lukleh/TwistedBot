package blocks

import (
	"testing"

	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
)

func find(t *testing.T, name string, wanted map[string]string) *State {
	t.Helper()
	for id := range gamedata.StateCount {
		s, fits := Of(id), true
		for key, value := range wanted {
			fits = fits && s.Property(key) == value
		}
		if s.Name == name && fits {
			return s
		}
	}
	t.Fatalf("no %s %v", name, wanted)
	return nil
}

func TestData(t *testing.T) {
	if gamedata.Version != "26.4.1" || gamedata.Protocol != 779 || Air.Name != "air" || !Air.IsAir {
		t.Error(gamedata.Version, gamedata.Protocol, Air)
	}
	stairs := find(t, "oak_stairs", map[string]string{"facing": "north", "half": "bottom", "shape": "straight", "waterlogged": "false"})
	want := map[geom.Box]bool{{MaxX: 1, MaxY: 0.5, MaxZ: 1}: true, {MinY: 0.5, MaxX: 1, MaxY: 1, MaxZ: 0.5}: true}
	if len(stairs.Collision) != 2 || !want[stairs.Collision[0]] || !want[stairs.Collision[1]] || stairs.IsFull {
		t.Error(stairs, stairs.Collision)
	}
}

func TestDoors(t *testing.T) {
	closed := find(t, "oak_door", map[string]string{"open": "false", "facing": "north", "half": "lower"})
	open := find(t, "oak_door", map[string]string{"open": "true", "facing": "north", "half": "lower", "hinge": closed.Property("hinge"),
		"powered": closed.Property("powered")})
	if !closed.IsClosedDoor || open.IsClosedDoor || closed.Passage[0] != open.Collision[0] || closed.Collision[0] == open.Collision[0] {
		t.Error(closed.Collision, closed.Passage, open.Collision)
	}
	if iron := find(t, "iron_door", map[string]string{"open": "false"}); iron.IsClosedDoor {
		t.Error("it does not open by hand")
	}
}

func TestFluids(t *testing.T) {
	for level, falls := range map[string]bool{"0": false, "7": false, "8": true, "15": true} {
		if s := find(t, "water", map[string]string{"level": level}); s.IsFallingFluid != falls || !s.IsWater || s.IsHarmful {
			t.Error(s, s.IsFallingFluid)
		}
	}
	if !find(t, "lava", nil).IsHarmful || !find(t, "oak_fence", map[string]string{"waterlogged": "true"}).IsWater {
		t.Error("lava burns, and a fence can be in water")
	}
}

// A block with another name in a new version would be harmless without a warning.
func TestNames(t *testing.T) {
	known := map[string]bool{}
	for _, block := range gamedata.Blocks {
		known[block.Name] = true
	}
	for _, names := range []map[string]bool{Harmful, Campfires, Fire, Portals} {
		for name := range names {
			if !known[name] {
				t.Error("there is no", name)
			}
		}
	}
	for name := range StuckSpeed {
		if !known[name] {
			t.Error("there is no", name)
		}
	}
}

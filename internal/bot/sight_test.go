package bot

import (
	"testing"
	"time"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// joins a world as the server sends it, and looks around.
func (s *server) joins(at geom.Vec, build func(put func(x, y, z int, block string))) {
	world := testworld.Flat()
	build(func(x, y, z int, block string) { testworld.Put(world, geom.Cell{X: x, Y: y, Z: z}, block) })
	for _, column := range world.Columns() {
		s.apply(protocol.LevelChunk{Chunk: world.Chunk(column)})
	}
	s.apply(protocol.PlayerPosition{Position: at})
	s.looksAround()
}

func (s *server) looksAround() {
	for end := s.Looks() + 3; s.Looks() < end; time.Sleep(time.Millisecond) {
		s.Tick()
	}
}

func height() (y int) {
	world := testworld.Flat()
	for y = 100; world.At(geom.Cell{X: 8, Y: y - 1, Z: 8}).IsAir; y-- {
	}
	return y
}

func TestKnowsOnlyWhatItHasSeen(t *testing.T) {
	y := height()
	s := withServer(t)
	s.joins(geom.Vec{X: 8.5, Y: float64(y), Z: 8.5}, func(put func(x, y, z int, block string)) {
		put(8, y-3, 11, "diamond_ore")
		put(9, y-1, 11, "iron_ore")
	})
	ore, wall := geom.Cell{X: 8, Y: y - 3, Z: 11}, geom.Cell{X: 8, Y: y - 2, Z: 11}
	if s.Grid.At(geom.Cell{X: 9, Y: y - 1, Z: 11}).Name != "iron_ore" || s.Grid.At(ore) != blocks.Unseen {
		t.Fatal(s.Grid.At(geom.Cell{X: 9, Y: y - 1, Z: 11}).Name, s.Grid.At(ore).Name)
	}
	if s.Body.Position.Y != float64(y) {
		t.Error("the body has not been stopped by the ground", s.Body.Position)
	}
	// a hole opens in the ground; it shows the block below, and only from close by the ore under that
	s.apply(protocol.BlocksChanged{Changes: []protocol.BlockChange{{Cell: wall.Offset(0, 1, 0), State: 0}}})
	if s.Grid.At(wall.Offset(0, 1, 0)) != blocks.Air || s.Grid.At(ore) != blocks.Unseen {
		t.Error("after the first block", s.Grid.At(ore).Name)
	}
	s.apply(protocol.PlayerPosition{Position: geom.Vec{X: 8.5, Y: float64(y), Z: 10.6}})
	s.apply(protocol.BlocksChanged{Changes: []protocol.BlockChange{{Cell: wall, State: 0}}})
	if s.Grid.At(ore).Name != "diamond_ore" {
		t.Error("after the second block", s.Grid.At(ore).Name)
	}
}

// A change behind its back is news only when it looks there again.
func TestDoesNotNoticeWhatIsHidden(t *testing.T) {
	y := height()
	s := withServer(t)
	s.joins(geom.Vec{X: 8.5, Y: float64(y), Z: 8.5}, func(func(x, y, z int, block string)) {})
	below, floor := geom.Cell{X: 8, Y: y - 3, Z: 9}, geom.Cell{X: 8, Y: y - 1, Z: 10}
	s.apply(protocol.BlocksChanged{Changes: []protocol.BlockChange{{Cell: below, State: 0}, {Cell: floor, State: 0}}})
	if s.Grid.At(below) != blocks.Unseen || s.Grid.At(floor) != blocks.Air {
		t.Error(s.Grid.At(below).Name, s.Grid.At(floor).Name)
	}
}

func TestSeesNoMobBehindAWall(t *testing.T) {
	y := height()
	s := withServer(t)
	s.joins(geom.Vec{X: 8.5, Y: float64(y), Z: 8.5}, func(put func(x, y, z int, block string)) {
		for x := 0; x < 16; x++ {
			for up := range 4 {
				put(x, y+up, 11, "stone")
			}
		}
	})
	zombie := entityType("zombie")
	s.Apply(protocol.AddEntity{Entity: 60, Type: zombie, Position: geom.Vec{X: 8.5, Y: float64(y), Z: 14.5}},
		protocol.AddEntity{Entity: 61, Type: zombie, Position: geom.Vec{X: 8.5, Y: float64(y), Z: 4.5}})
	s.looksAround()
	if s.Entities.Get(60) != nil || s.Entities.Get(61) == nil || s.Commander.Entity() == nil {
		t.Error("sees", s.Entities.Get(60), s.Entities.Get(61), s.Commander.Entity())
	}
	s.apply(protocol.DamageEvent{Entity: 1, Attacker: 60})
	if s.Entities.Get(60) == nil {
		t.Error("it does not know who has hit it")
	}
	for range rememberMob + 10 {
		s.Tick()
	}
	if s.Entities.Get(60) != nil {
		t.Error("it still knows where the hidden one is")
	}
}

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
		for x := range 16 {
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

// Behind the wall a field has come where it has seen stone. It has to know that before it steps there, without
// waiting for the next look.
func TestSeesWhereItIsAboutToStep(t *testing.T) {
	y := height()
	s := withServer(t)
	s.joins(geom.Vec{X: 8.5, Y: float64(y), Z: 8.5}, func(put func(x, y, z int, block string)) {})
	field := geom.Cell{X: 8, Y: y - 1, Z: 12}
	var wall []protocol.BlockChange
	for x := range 16 {
		for up := range 4 {
			wall = append(wall, protocol.BlockChange{Cell: geom.Cell{X: x, Y: y + up, Z: 10}, State: testworld.State("stone")})
		}
	}
	s.apply(protocol.BlocksChanged{Changes: wall})
	s.apply(protocol.BlocksChanged{Changes: []protocol.BlockChange{{Cell: field, State: testworld.State("lava")}}})
	if s.Grid.At(field).IsLava {
		t.Fatal("it sees through the wall")
	}
	s.apply(protocol.PlayerPosition{Position: geom.Vec{X: 8.5, Y: float64(y), Z: 11.31}})
	s.lookAround()
	if !s.Grid.At(field).IsLava {
		t.Error(s.Grid.At(field).Name)
	}
}

// The server sends the text of a sign behind a wall, where the bot has seen only air. It knows the sign when it gets
// there, and one that is gone it does not remember when the place is out of range.
func TestKnowsASignOnceItSeesIt(t *testing.T) {
	y := height()
	s := withServer(t)
	s.joins(geom.Vec{X: 8.5, Y: float64(y), Z: 8.5}, func(put func(x, y, z int, block string)) {})
	stone, sign := testworld.State("stone"), testworld.State("oak_sign")
	cell := geom.Cell{X: 8, Y: y, Z: 13}
	var wall []protocol.BlockChange
	for x := range 16 {
		for up := range 4 {
			wall = append(wall, protocol.BlockChange{Cell: geom.Cell{X: x, Y: y + up, Z: 10}, State: stone})
		}
	}
	s.apply(protocol.BlocksChanged{Changes: wall})
	s.apply(protocol.BlocksChanged{Changes: []protocol.BlockChange{{Cell: cell, State: sign}}})
	s.apply(protocol.SignChanged{Cell: cell, Lines: [4]string{"waypoint", "back"}})
	if _, ok := s.Signs.At(s.Grid, cell); ok {
		t.Error("it knows what is behind the wall")
	}
	s.apply(protocol.PlayerPosition{Position: geom.Vec{X: 8.5, Y: float64(y), Z: 11.5}})
	s.looksAround()
	if _, ok := s.Signs.At(s.Grid, cell); !ok {
		t.Error("it does not know the sign that it sees")
	}
	s.apply(protocol.BlocksChanged{Changes: []protocol.BlockChange{{Cell: cell, State: 0}}})
	if _, ok := s.Signs.At(s.Grid, cell); ok {
		t.Error("the sign is gone")
	}
	s.apply(protocol.ForgetLevelChunk{Column: struct{ X, Z int }{0, 0}})
	if _, ok := s.Signs.At(s.Grid, cell); ok {
		t.Error("the sign is still gone")
	}
}

// A mob walks on, but what lies there lies there. The bot knows it only once it has seen it.
func TestRemembersWhatLiesThere(t *testing.T) {
	y := height()
	s := withServer(t)
	s.joins(geom.Vec{X: 8.5, Y: float64(y), Z: 8.5}, func(func(x, y, z int, block string)) {})
	add := func(id int, name string) {
		s.Apply(protocol.AddEntity{Entity: id, Type: entityType(name), Position: geom.Vec{X: float64(id-66) + 0.5, Y: float64(y), Z: 12.5}})
	}
	add(70, "item")
	add(72, "zombie")
	s.looksAround()
	var wall []protocol.BlockChange
	for x := range 16 {
		for up := range 4 {
			wall = append(wall, protocol.BlockChange{Cell: geom.Cell{X: x, Y: y + up, Z: 10}, State: testworld.State("stone")})
		}
	}
	s.apply(protocol.BlocksChanged{Changes: wall})
	add(74, "item")
	for range rememberMob + 10 {
		s.Tick()
	}
	if s.Entities.Get(70) == nil || s.Entities.Get(72) != nil || s.Entities.Get(74) != nil {
		t.Error(s.Entities.Get(70), s.Entities.Get(72), s.Entities.Get(74))
	}
	s.Apply(protocol.RemoveEntities{Entities: []int{70}})
	if s.Entities.Get(70) != nil {
		t.Error("somebody has taken it")
	}
}

// A log that falls behind the trunk: whoever has cut it knows that it lies there.
func TestKnowsWhatFallsOutOfTheBlockThatItBreaks(t *testing.T) {
	y := height()
	s := withServer(t)
	s.joins(geom.Vec{X: 8.5, Y: float64(y), Z: 8.5}, func(put func(x, y, z int, block string)) {
		for x := range 16 {
			for up := range 4 {
				put(x, y+up, 11, "stone")
			}
		}
	})
	s.looksAround()
	s.Breaks(geom.Cell{X: 8, Y: y + 2, Z: 13})
	add := func(id int, name string, x float64) {
		s.Apply(protocol.AddEntity{Entity: id, Type: entityType(name), Position: geom.Vec{X: x, Y: float64(y) + 2.4, Z: 13.4}})
	}
	add(70, "item", 8.6)
	add(71, "item", 10.6) // that somebody else has thrown there
	add(72, "zombie", 8.6)
	lies := geom.Vec{X: 8.6, Y: float64(y), Z: 13.4}
	s.Apply(protocol.EntityPositionSync{Entity: 70, Position: lies})
	wait := func() {
		for range rememberMob + 10 {
			s.Tick()
		}
	}
	wait()
	if it := s.Entities.Get(70); it == nil || it.Position() != lies || s.Entities.Get(71) != nil || s.Entities.Get(72) != nil {
		t.Error(s.Entities.Get(70), s.Entities.Get(71), s.Entities.Get(72))
	}
	s.Apply(protocol.EntityPositionSync{Entity: 70, Position: lies.Offset(4, 0, 0)}) // a current carries it away
	wait()
	if s.Entities.Get(70) != nil {
		t.Error("it knows where that is, and has not seen it")
	}
}

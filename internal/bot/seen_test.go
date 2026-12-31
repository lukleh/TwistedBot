package bot

import (
	"bytes"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// A bot that is started again knows what the one before has seen, and no more, also when it stands somewhere else now.
func TestRemembersWhatItHasSeen(t *testing.T) {
	y := height()
	build := func(put func(x, y, z int, block string)) {
		put(9, y-1, 11, "iron_ore")
		put(8, y-3, 11, "diamond_ore")
		put(5, y, 12, "oak_sign")
		for x := range 16 {
			for up := range 3 {
				put(x, y+up, 14, "stone")
			}
		}
		put(5, y, 15, "oak_sign")
	}
	seenSign, hiddenSign := geom.Cell{X: 5, Y: y, Z: 12}, geom.Cell{X: 5, Y: y, Z: 15}
	before := withServer(t)
	before.joins(geom.Vec{X: 8.5, Y: float64(y), Z: 8.5}, build)
	before.Apply(protocol.SignChanged{Cell: seenSign, Lines: [4]string{"waypoint", "camp"}},
		protocol.SignChanged{Cell: hiddenSign, Lines: [4]string{"waypoint", "hidden"}})
	text, err := before.Seen()()
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := before.Seen()(); !bytes.Equal(text, again) {
		t.Error("the text differs when nothing is new")
	}

	after := withServer(t)
	if columns, err := after.Remember(text); err != nil || columns == 0 {
		t.Fatal(columns, err)
	}
	if _, ok := after.Signs.Find(after.Grid, "camp"); !ok {
		t.Error("it has forgotten the sign")
	}
	if _, ok := after.Signs.Find(after.Grid, "hidden"); ok {
		t.Error("it knows a sign that it has not seen")
	}
	world := testworld.Flat()
	build(func(x, y, z int, block string) { testworld.Put(world, geom.Cell{X: x, Y: y, Z: z}, block) })
	for _, column := range world.Columns() {
		after.apply(protocol.LevelChunk{Chunk: world.Chunk(column)})
	}
	if name := after.Grid.At(geom.Cell{X: 9, Y: y - 1, Z: 11}).Name; name != "iron_ore" {
		t.Error("it has forgotten the ore that it saw:", name)
	}
	if after.Grid.At(geom.Cell{X: 8, Y: y - 3, Z: 11}) != blocks.Unseen {
		t.Error("it knows ore that it has never seen")
	}
	// what it remembers of a place out of range goes into the next file too
	after.apply(protocol.ForgetLevelChunk{Column: struct{ X, Z int }{0, 0}})
	text, _ = after.Seen()()
	third := withServer(t)
	third.Remember(text)
	third.apply(protocol.LevelChunk{Chunk: world.Chunk(world.Columns()[0])})
	if _, ok := third.Signs.Find(third.Grid, "camp"); !ok {
		t.Error("the third one has forgotten the sign")
	}
}

func TestDamagedFileOfWhatItHasSeen(t *testing.T) {
	s := withServer(t)
	s.joins(geom.Vec{X: 8.5, Y: float64(height()), Z: 8.5}, func(func(x, y, z int, block string)) {})
	text, _ := s.Seen()()
	broken := bytes.Clone(text)
	broken[len(broken)/2] ^= 0xff
	for name, bad := range map[string][]byte{"empty": nil, "cut": text[:len(text)/2], "changed": broken, "other": []byte("{}")} {
		b := New("Boss")
		if _, err := b.Remember(bad); err == nil || len(b.seen) != 0 && len(b.seen["overworld"]) != 0 {
			t.Error(name, err)
		}
	}
}

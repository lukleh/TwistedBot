package main

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/testworld"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// The numbers are from Python 3.14: random.Random("1 forest").
func TestRandomIsThatOfPython(t *testing.T) {
	r := newRandom("1 forest")
	if got := []int{r.bits(32), r.bits(32), r.bits(32)}; !slices.Equal(got, []int{3103698249, 3789837451, 777981745}) {
		t.Error(got)
	}
	numbers := make([]int, 1000)
	for i := range numbers {
		numbers[i] = i
	}
	if got := sample(r, numbers[:10], 4); !slices.Equal(got, []int{7, 4, 0, 3}) {
		t.Error(got)
	}
	if got := sample(r, numbers, 4); !slices.Equal(got, []int{304, 873, 647, 854}) {
		t.Error(got)
	}
	if got := choice(r, numbers[:77]); got != 3 {
		t.Error(got)
	}
	r = newRandom("1 forest")
	for range 1300 {
		r.bits(32)
	}
	if got := r.bits(17); got != 65693 {
		t.Error(got)
	}
}

func TestStateOf(t *testing.T) {
	for want, entry := range map[string]any{
		"stone":                 "minecraft:stone",
		"oak_log[axis=y]":       map[string]any{"": "minecraft:oak_log"},
		"oak_fence[north=true]": map[string]any{"id": "minecraft:oak_fence", "properties": properties("north=true")},
		"ladder[facing=west]": map[string]any{"id": "minecraft:ladder",
			"properties": map[string]any{"facing": "west", "waterlogged": "false"}},
	} {
		if want == "oak_fence[north=true]" {
			want = "oak_fence[north=true,east=false,south=false,west=false]"
		}
		if got, err := stateOf(entry); err != nil || got != testworld.State(want) {
			t.Errorf("%v: %v %v", entry, blocks.Of(got), err)
		}
	}
	for _, entry := range []any{"minecraft:no_such_block", 7,
		map[string]any{"id": "minecraft:ladder", "properties": map[string]any{"facing": "up", "waterlogged": "false"}},
		map[string]any{"id": "minecraft:ladder", "properties": map[string]any{"facing": "west"}}} {
		if _, err := stateOf(entry); err == nil {
			t.Error("this is wrong:", entry)
		}
	}
}

func properties(changed string) map[string]any {
	out := map[string]any{"north": "false", "east": "false", "south": "false", "west": "false", "waterlogged": "false"}
	name, value, _ := strings.Cut(changed, "=")
	out[name] = value
	return out
}

// text of an NBT string.
func text(w *wire.Writer, s string) *wire.Writer { return w.U16(uint16(len(s))).Bytes([]byte(s)...) }

func named(w *wire.Writer, tag byte, name string) *wire.Writer { return text(w.Bytes(tag), name) }

// save writes a world with one chunk at 0 0: a section of stone, one of air with stone at x 3, y 5, z 7, and none
// between them. The format is that of the wiki, "Region file format" and "Chunk format".
func save(t *testing.T, status string) string {
	w := wire.Write()
	named(w, 10, "")
	text(named(w, 8, "status"), status)
	named(w, 3, "yPos").I32(-1)
	named(w, 9, "sections").Bytes(10).I32(2)

	named(w, 1, "Y").Bytes(0xff)
	named(w, 10, "block_states")
	text(named(w, 9, "palette").Bytes(8).I32(1), "minecraft:stone")
	w.Bytes(0, 0)

	named(w, 1, "Y").Bytes(1)
	named(w, 10, "block_states")
	text(text(named(w, 9, "palette").Bytes(8).I32(2), "minecraft:air"), "minecraft:stone")
	named(w, 12, "data").I32(256)
	const index = 5<<8 | 7<<4 | 3
	for i := range 256 {
		long := int64(0)
		if i == index/16 {
			long = 1 << (index % 16 * 4)
		}
		w.I64(long)
	}
	w.Bytes(0, 0, 0)

	var packed bytes.Buffer
	z := zlib.NewWriter(&packed)
	z.Write(w.Done())
	z.Close()
	region := make([]byte, 8192+5)
	region[2], region[3] = 2, 1 // at the third block of 4096 bytes, one long
	binary.BigEndian.PutUint32(region[8192:], uint32(packed.Len()+1))
	region[8196] = 2
	world := t.TempDir()
	folder := filepath.Join(world, "dimensions/minecraft/overworld/region")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "r.0.0.mca"), append(region, packed.Bytes()...), 0o644); err != nil {
		t.Fatal(err)
	}
	return world
}

func TestReadsASavedWorld(t *testing.T) {
	g, err := readGrid(save(t, "minecraft:full"), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	stone := 0
	for y := -20; y < 40; y++ {
		for x := range 16 {
			for z := range 16 {
				if g.State(x, y, z).Name == "stone" {
					stone++
				}
			}
		}
	}
	if stone != 4097 || g.At(geom.Cell{X: 3, Y: 21, Z: 7}).Name != "stone" || g.IsLoaded(16, 0) || g.IsLoaded(-1, 0) {
		t.Error(stone, g.Columns())
	}
	if _, err := readGrid(save(t, "minecraft:features"), 0, 0); err == nil {
		t.Error("the server would not send that chunk")
	}
}

func TestTable(t *testing.T) {
	short, long := 10.0, 12.0
	now := []result{
		{Kind: "near", Seconds: 1, Best: &short, Cost: &long, Outcome: "found", Cells: 7},
		{Kind: "near", Seconds: 3, Best: &short, Outcome: "no way"},
		{Kind: "closed", Seconds: 2, Outcome: "no way"},
		{Kind: "closed", Seconds: 2, Outcome: "gave up"},
	}
	want := []string{"way     right  longer  median  95%    most   cells",
		"near    1/2    20.0%   2.0000  3.000  3.000  7",
		"closed  1/2    -       2.0000  2.000  2.000  -",
		"all     2/4    20.0%   2.0000  3.000  3.000  7"}
	if got := table(now, nil); got != strings.Join(want, "\n") {
		t.Error("\n" + got)
	}
	before := []result{{Kind: "closed", Seconds: 2.5}} // an old one, which does not say that it gave up
	if got := strings.Join(strings.Fields(table(now, before)), " "); !strings.Contains(got, "closed 1/1 > 1/2 - 2.5000 > 2.0000") {
		t.Error("\n" + got)
	}
}

// A place in the sea has nowhere to start from, and on a small island there are not 500 cells.
func TestPlacesWithLittleGround(t *testing.T) {
	sea := testworld.New(1, "water")
	if tasks := tasksOf(sea, newTruth(sea), spot{"sea", 0, 0}); len(tasks) != 0 {
		t.Error(tasks)
	}
	island := testworld.New(1, "")
	testworld.Fill(island, geom.Cell{X: -8, Z: -8}, geom.Cell{X: 7, Z: 7}, "stone")
	for _, task := range tasksOf(island, newTruth(island), spot{"island", 0, 0}) {
		if island.At(task.start.Offset(0, -1, 0)).Name != "stone" || task.best == nil {
			t.Errorf("%+v", task)
		}
	}
}

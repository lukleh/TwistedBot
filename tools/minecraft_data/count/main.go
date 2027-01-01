// Count reads worlds that the official server has made, and writes how often each block is there by nature.
//
//	go run ./tools/minecraft_data/count DIRECTORY... > tools/minecraft_data/knowledge/counted.json
//
// Each directory is a world with its own seed: the one with level.dat in it. Worlds that are flat, or in which somebody
// plays, do not belong here. For each dimension there is for each block: how many are in a chunk, how many of them touch
// air, how many are in the best 16 layers, where these begin, from where to where nine of ten are, and in which part of
// the chunks there is one that touches air. These are numbers of the game, and say nothing about a single world.
package main

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/bits"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	chunksOfWorld = 800 // of each world, picked by chance, so that a large one does not count more
	height        = 384
	air           = 0
	outside       = 1
)

var lowest = map[string]int{"overworld": -64, "the_nether": 0, "the_end": 0}

type total struct {
	all, open int
	chunks    int // with an open one
	layers    [height / 16]int
}

type dimension struct {
	Chunks int                   `json:"chunks"`
	Worlds int                   `json:"worlds"`
	Blocks map[string][7]float64 `json:"blocks"` // in the order of the comment above
}

func main() {
	if err := run(os.Stdout, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(out io.Writer, worlds []string) error {
	if len(worlds) == 0 {
		return errors.New("usage: count DIRECTORY...")
	}
	result := map[string]dimension{}
	for name, low := range lowest {
		found, d := map[string]*total{}, dimension{Blocks: map[string][7]float64{}}
		for _, world := range worlds {
			chunks, err := chunksIn(filepath.Join(world, "dimensions/minecraft", name, "region"))
			if err != nil {
				return err
			}
			got := 0
			for _, c := range chunks {
				if got == chunksOfWorld {
					break
				}
				data, err := read(c)
				if err != nil {
					return fmt.Errorf("%s, chunk %d: %w", c.file, c.index, err)
				}
				if data["status"] == "minecraft:full" {
					if err := add(found, data, low); err != nil {
						return fmt.Errorf("%s, chunk %d: %w", c.file, c.index, err)
					}
					got++
				}
			}
			if d.Chunks += got; got > 0 {
				d.Worlds++
			}
		}
		for block, t := range found {
			share := func(n int) float64 { return round(float64(n) / float64(d.Chunks)) }
			best := slices.Index(t.layers[:], slices.Max(t.layers[:]))
			bottom, top := t.most()
			d.Blocks[block] = [7]float64{share(t.all), share(t.open), share(t.layers[best]), float64(low + 16*best),
				float64(low + 16*bottom), float64(low + 16*top), share(t.chunks)}
		}
		result[name] = d
	}
	return write(out, result)
}

// most says between which layers nine of ten are, without one of twenty at each end.
func (t *total) most() (bottom, top int) {
	top = len(t.layers)
	for below := t.layers[0]; below*20 < t.all; below += t.layers[bottom] {
		bottom++
	}
	for above := t.layers[top-1]; above*20 < t.all; above += t.layers[top-1] {
		top--
	}
	return bottom, top
}

// write it with one block in each line, so that a change can be read.
func write(out io.Writer, result map[string]dimension) error {
	text, err := json.Marshal(result)
	if err != nil {
		return err
	}
	lines := strings.NewReplacer(`{"chunks"`, "{\n\"chunks\"", `"blocks":{`, "\"blocks\":{\n", "],", "],\n").Replace(string(text))
	_, err = fmt.Fprintln(out, lines)
	return err
}

// round keeps three digits that count.
func round(v float64) float64 {
	if v == 0 {
		return 0
	}
	scale := math.Pow(10, 2-math.Floor(math.Log10(v)))
	return math.Round(v*scale) / scale
}

type chunk struct {
	file  string
	index int
}

func chunksIn(dir string) (out []chunk, err error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.mca"))
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		head := make([]byte, 4096)
		if err := readAt(file, head, 0); err != nil {
			return nil, err
		}
		for i := range 1024 {
			if binary.BigEndian.Uint32(head[i*4:]) != 0 {
				out = append(out, chunk{file, i})
			}
		}
	}
	rand.New(rand.NewPCG(1, 1)).Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out, nil
}

func readAt(file string, into []byte, at int64) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.ReadAt(into, at)
	return err
}

func read(c chunk) (map[string]any, error) {
	var head [5]byte
	if err := readAt(c.file, head[:4], int64(c.index*4)); err != nil {
		return nil, err
	}
	at := int64(binary.BigEndian.Uint32(head[:4])>>8) * 4096
	if err := readAt(c.file, head[:], at); err != nil {
		return nil, err
	}
	if head[4] != 2 {
		return nil, fmt.Errorf("compression %d is not zlib", head[4])
	}
	packed := make([]byte, binary.BigEndian.Uint32(head[:4])-1)
	if err := readAt(c.file, packed, at+5); err != nil {
		return nil, err
	}
	z, err := zlib.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(z)
	if err != nil {
		return nil, err
	}
	r := reader{raw}
	r.take(1)
	r.text()
	return r.value(compound).(map[string]any), nil
}

// add the blocks of one chunk.
func add(found map[string]*total, data map[string]any, low int) error {
	var grid [height + 2][18][18]int32 // with one more on each side, so that every block has six neighbours
	for y := range grid {
		for x := range grid[y] {
			for z := range grid[y][x] {
				grid[y][x][z] = outside
			}
		}
	}
	names := []string{"", ""}
	ids := map[string]int32{"air": air, "cave_air": air, "void_air": air}
	for _, s := range data["sections"].([]any) {
		section := s.(map[string]any)
		states, ok := section["block_states"].(map[string]any)
		bottom := section["Y"].(int)*16 - low
		if !ok || bottom < 0 || bottom >= height {
			continue
		}
		var palette []int32
		for _, p := range states["palette"].([]any) {
			name, isText := p.(string)
			if state, ok := p.(map[string]any); ok { // a state, or a text between states, which has an empty name
				if name, isText = state["id"].(string); !isText {
					name, isText = state[""].(string)
				}
			}
			if !isText {
				return fmt.Errorf("this is no block: %v", p)
			}
			name = strings.TrimPrefix(name, "minecraft:")
			id, known := ids[name]
			if !known {
				id = int32(len(names))
				ids[name] = id
				names = append(names, name)
			}
			palette = append(palette, id)
		}
		packed, _ := states["data"].([]uint64)
		size := max(4, bits.Len(uint(len(palette)-1)))
		for i := range 4096 {
			which := uint64(0)
			if len(palette) > 1 {
				which = packed[i/(64/size)] >> (i % (64 / size) * size) & (1<<size - 1)
			}
			grid[bottom+i>>8+1][i>>4&15+1][i&15+1] = palette[which]
		}
	}
	seen := map[string]bool{}
	for y := 1; y <= height; y++ {
		for x := 1; x <= 16; x++ {
			for z := 1; z <= 16; z++ {
				id := grid[y][x][z]
				if id == air || id == outside {
					continue
				}
				t := found[names[id]]
				if t == nil {
					t = &total{}
					found[names[id]] = t
				}
				t.all++
				t.layers[(y-1)/16]++
				if grid[y+1][x][z] == air || grid[y-1][x][z] == air || grid[y][x+1][z] == air || grid[y][x-1][z] == air ||
					grid[y][x][z+1] == air || grid[y][x][z-1] == air {
					t.open++
					if name := names[id]; !seen[name] {
						seen[name] = true
						t.chunks++
					}
				}
			}
		}
	}
	return nil
}

// reader takes the binary format of the game apart.
type reader struct{ rest []byte }

const compound = 10

func (r *reader) take(n int) []byte {
	out := r.rest[:n]
	r.rest = r.rest[n:]
	return out
}

func (r *reader) number() int { return int(int32(binary.BigEndian.Uint32(r.take(4)))) }

func (r *reader) text() string { return string(r.take(int(binary.BigEndian.Uint16(r.take(2))))) }

func (r *reader) value(kind byte) any {
	switch kind {
	case 1:
		return int(int8(r.take(1)[0]))
	case 2:
		return int(int16(binary.BigEndian.Uint16(r.take(2))))
	case 3:
		return r.number()
	case 4, 6:
		return r.take(8)
	case 5:
		return r.take(4)
	case 7:
		return r.take(r.number())
	case 8:
		return r.text()
	case 9:
		of := r.take(1)[0]
		out := make([]any, r.number())
		for i := range out {
			out[i] = r.value(of)
		}
		return out
	case compound:
		out := map[string]any{}
		for {
			of := r.take(1)[0]
			if of == 0 {
				return out
			}
			name := r.text()
			out[name] = r.value(of)
		}
	case 11:
		return r.take(4 * r.number())
	case 12:
		out := make([]uint64, r.number())
		for i := range out {
			out[i] = binary.BigEndian.Uint64(r.take(8))
		}
		return out
	}
	panic(fmt.Sprintf("no such kind of value: %d", kind))
}

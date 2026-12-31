package main

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math/bits"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// usual are what the properties of a block are when they are not saved.
var usual = []string{"false", "y", "north", "lower", "bottom"}

// readGrid has the saved chunks around the place, in the order of their coordinates.
func readGrid(world string, x, z int) (*grid.Grid, error) {
	folder := filepath.Join(world, "dimensions/minecraft/overworld/region")
	if _, err := os.Stat(folder); err != nil {
		folder = filepath.Join(world, "region")
	}
	g, regions := grid.New(), map[[2]int][]byte{}
	for cx := x>>4 - radius; cx <= x>>4+radius; cx++ {
		for cz := z>>4 - radius; cz <= z>>4+radius; cz++ {
			key := [2]int{cx >> 5, cz >> 5}
			region, ok := regions[key]
			if !ok {
				var err error
				region, err = os.ReadFile(filepath.Join(folder, fmt.Sprintf("r.%d.%d.mca", key[0], key[1])))
				if err != nil && !errors.Is(err, fs.ErrNotExist) {
					return nil, err
				}
				regions[key] = region
			}
			chunk, err := readChunk(region, cx, cz)
			if err != nil {
				return nil, fmt.Errorf("chunk %d %d: %w", cx, cz, err)
			}
			if chunk != nil {
				g.Load(chunk)
			}
		}
	}
	if len(g.Columns()) == 0 {
		return nil, fmt.Errorf("there is no ground around %d %d in %s", x, z, folder)
	}
	return g, nil
}

// readChunk returns nil when the server would not send the chunk either. A file has 32 x 32 of them, with a table at
// the beginning.
func readChunk(region []byte, x, z int) (*grid.Chunk, error) {
	if len(region) == 0 {
		return nil, nil
	}
	r := wire.NewReader(region)
	r.Bytes(4 * (x&31 + z&31*32))
	offset := int(r.U8())<<16 | int(r.U16())
	if r.Err() != nil || offset == 0 {
		return nil, r.Err()
	}
	r = wire.NewReader(region)
	r.Bytes(offset * 4096)
	size, kind := r.I32(), r.U8()
	if kind != 2 {
		return nil, fmt.Errorf("it is packed in the unknown way %d", kind)
	}
	unpacked, err := zlib.NewReader(bytes.NewReader(r.Bytes(int(size) - 1)))
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(unpacked)
	if err != nil {
		return nil, err
	}
	name := int(binary.BigEndian.Uint16(data[1:])) // over the network the outermost tag has none
	r = wire.NewReader(append([]byte{data[0]}, data[3+name:]...))
	saved, _ := r.NBT().(map[string]any)
	if r.Err() != nil || saved["status"] != "minecraft:full" {
		return nil, r.Err()
	}
	parts := map[int]map[string]any{}
	for _, part := range saved["sections"].([]any) {
		part := part.(map[string]any)
		if states, ok := part["block_states"].(map[string]any); ok {
			parts[int(part["Y"].(int8))] = states
		}
	}
	low, high := int(saved["yPos"].(int32)), slices.Max(slices.Collect(maps.Keys(parts)))
	chunk := &grid.Chunk{Column: grid.Column{X: x, Z: z}, MinY: 16 * low}
	for y := low; y <= high; y++ {
		section := grid.SingleSection(blocks.Air.ID)
		if parts[y] != nil {
			if section, err = readSection(parts[y]); err != nil {
				return nil, err
			}
		}
		chunk.Sections = append(chunk.Sections, section)
	}
	return chunk, nil
}

// readSection packs it as the server sends it.
func readSection(saved map[string]any) (*grid.Section, error) {
	var palette []int
	for _, entry := range saved["palette"].([]any) {
		state, err := stateOf(entry)
		if err != nil {
			return nil, err
		}
		palette = append(palette, state)
	}
	longs, ok := saved["data"].([]int64)
	if !ok {
		return grid.SingleSection(palette[0]), nil
	}
	size := max(4, bits.Len(uint(len(palette)-1)))
	if size > 8 { // the server sends the numbers of the states then
		return nil, fmt.Errorf("a section with %d kinds of blocks", len(palette))
	}
	w := wire.Write().Bytes(byte(size)).VarInt(len(palette))
	for _, state := range palette {
		w.VarInt(state)
	}
	for _, long := range longs {
		w.I64(long)
	}
	r := wire.NewReader(w.Done())
	section := grid.ReadSection(r)
	return section, r.End()
}

// stateOf an entry of the palette. It is only the name when that is the usual state of the block, and in a list with
// others that is packed once more.
func stateOf(entry any) (int, error) {
	var properties map[string]any
	name, ok := entry.(string)
	if saved, isMap := entry.(map[string]any); isMap {
		if name, ok = saved["id"].(string); ok {
			properties, _ = saved["properties"].(map[string]any)
		} else {
			name, ok = saved[""].(string)
		}
	}
	name = strings.TrimPrefix(name, "minecraft:")
	n := slices.IndexFunc(gamedata.Blocks, func(b gamedata.Block) bool { return b.Name == name })
	if !ok || n < 0 {
		return 0, fmt.Errorf("unknown block %v", entry)
	}
	block, offset := &gamedata.Blocks[n], 0
	for _, property := range block.Properties { // the last one changes the fastest
		value, isSaved := properties[property.Name].(string)
		if properties == nil {
			value, isSaved = usualOf(property.Values), true
		}
		i := slices.Index(property.Values, value)
		if !isSaved || i < 0 {
			return 0, fmt.Errorf("unknown %s of %v", property.Name, entry)
		}
		offset = offset*len(property.Values) + i
	}
	return block.FirstState + offset, nil
}

func usualOf(values []string) string {
	for _, value := range usual {
		if slices.Contains(values, value) {
			return value
		}
	}
	return values[0]
}

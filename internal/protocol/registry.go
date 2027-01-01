package protocol

import (
	"slices"

	"github.com/lukleh/TwistedBot/internal/wire"
)

// Registries whose content depends on the server, by the name without "minecraft:". Numbers in packets are indexes.
type Registries map[string][]Entry

type Entry struct {
	Name string // without "minecraft:"
	Data any    // see wire.Reader.NBT
}

// The others are not needed yet.
var neededRegistries = []string{"dimension_type", "chat_type", "world_clock", "damage_type", "enchantment",
	"worldgen/biome", "instrument"}

// Name in the registry, empty when the server has not sent it.
func (r Registries) Name(registry string, number int) string {
	if entries := r[registry]; number >= 0 && number < len(entries) {
		return entries[number].Name
	}
	return ""
}

// entry returns nothing when the server has not sent it.
func (r *reader) entry(registry string, number int) (string, any) {
	entries := r.registries[registry]
	if number < 0 || number >= len(entries) {
		return "", nil
	}
	return entries[number].Name, entries[number].Data
}

// Tags are groups of blocks, items and so on, for example which blocks an axe is good for. Registry -> tag -> numbers in
// order, all names without "minecraft:".
type Tags map[string]map[string][]int

func (t Tags) Has(registry, tag string, number int) bool {
	_, found := slices.BinarySearch(t[registry][tag], number)
	return found
}

func readTags(r *reader) Tags {
	out := Tags{}
	for count := r.Count(); count > 0 && r.Err() == nil; count-- {
		tags := map[string][]int{}
		out[plain(r.String())] = tags
		for count := r.Count(); count > 0 && r.Err() == nil; count-- {
			name := plain(r.String())
			numbers := wire.List(r.Reader, r.VarInt)
			slices.Sort(numbers)
			tags[name] = numbers
		}
	}
	return out
}

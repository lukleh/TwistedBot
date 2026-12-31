package plan

import (
	"slices"
	"sync"

	"github.com/lukleh/TwistedBot/internal/gamedata"
)

const (
	Table = "crafting_table"
	small = 2 // places in a row of the inventory
	large = 3 // of a crafting table
)

// Recipe is one way to make an item.
type Recipe struct {
	Each   int // how many come from one time
	Places []Place
}

// Place in the window: the number of its slot, and the items of which one has to be there.
type Place struct {
	Slot  int
	Items []string
}

var recipesOf = sync.OnceValue(func() map[string][]*gamedata.Recipe {
	out := map[string][]*gamedata.Recipe{}
	for i := range gamedata.Recipes {
		recipe := &gamedata.Recipes[i]
		out[recipe.Item] = append(out[recipe.Item], recipe)
	}
	return out
})

// Recipes for the item that can be made at a crafting table, or without one.
func Recipes(item string, hasTable bool) (out []Recipe) {
	size := small
	if hasTable {
		size = large
	}
	for _, recipe := range recipesOf()[item] {
		if !fits(recipe, size) {
			continue
		}
		columns := recipe.Width
		if columns == 0 { // without an order they fill one row after another
			columns = size
		}
		found := Recipe{Each: recipe.Count}
		for i, ingredient := range recipe.Slots {
			if ingredient >= 0 {
				found.Places = append(found.Places, Place{1 + i/columns*size + i%columns, gamedata.Ingredients[ingredient]})
			}
		}
		out = append(out, found)
	}
	return out
}

func fits(recipe *gamedata.Recipe, size int) bool {
	columns := recipe.Width
	if columns == 0 {
		columns = size
	}
	return columns <= size && (len(recipe.Slots)+columns-1)/columns <= size
}

// ---- the same for the search, by the numbers of the items

type need struct {
	items []int32
	count int
	stays bool
}

type making struct {
	each       int
	needs      []need
	needsTable bool
}

// makings of each item. Those that need the same are one, for which a table is not needed if one of them goes without.
var makings = sync.OnceValue(func() [][]making {
	ingredients := make([][]int32, len(gamedata.Ingredients))
	for i, names := range gamedata.Ingredients {
		ingredients[i] = numbersOf(names)
	}
	out := make([][]making, len(gamedata.Items))
	for i := range gamedata.Recipes {
		recipe := &gamedata.Recipes[i]
		found := making{each: recipe.Count, needsTable: !fits(recipe, small)}
		slots := slices.Clone(recipe.Slots)
		slices.Sort(slots)
		for k, ingredient := range slots {
			switch {
			case ingredient < 0:
			case k > 0 && slots[k-1] == ingredient:
				found.needs[len(found.needs)-1].count++
			default:
				found.needs = append(found.needs, need{items: ingredients[ingredient], count: 1})
			}
		}
		item := gamedata.ItemIDs[recipe.Item]
		if same := slices.IndexFunc(out[item], found.isLike); same >= 0 {
			out[item][same].needsTable = out[item][same].needsTable && found.needsTable
		} else {
			out[item] = append(out[item], found)
		}
	}
	return out
})

func (m making) isLike(other making) bool {
	return m.each == other.each && slices.EqualFunc(m.needs, other.needs, func(a, b need) bool {
		return a.count == b.count && slices.Equal(a.items, b.items)
	})
}

func numbersOf(names []string) []int32 {
	out := make([]int32, len(names))
	for i, name := range names {
		out[i] = numberOf(name)
	}
	return out
}

func numberOf(name string) int32 {
	number, ok := gamedata.ItemIDs[name]
	if !ok {
		panic("no item " + name)
	}
	return int32(number)
}

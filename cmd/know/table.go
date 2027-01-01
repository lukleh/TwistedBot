package main

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/know"
)

// goals whose plans a person reads after each change of the data. A wrong rule makes a way too, and only reading finds it.
var goals = []string{
	"wooden_pickaxe", "torch", "furnace", "white_bed", "iron_pickaxe", "bucket", "shield", "bow", "arrow", "bread",
	"cooked_beef", "diamond_pickaxe", "enchanting_table", "brewing_stand", "blaze_rod", "ender_pearl", "ender_eye",
	"end_crystal", "netherite_pickaxe", "elytra", "trident", "totem_of_undying", "beacon", "conduit", "golden_apple",
	"bookshelf", "anvil", "lead", "name_tag", "saddle", "sponge", "honey_bottle", "cake", "white_concrete", "slime_ball",
	"redstone_torch",
}

const introduction = `# What is known about the game

How everything in Minecraft %s can be had, from empty hands. Made by ` + "`go run ./cmd/know -write`" + `; do not edit it here.

This is the game, and not what the bot can do: that stands under Actions. ` + "`go run ./cmd/know plan cake`" + ` prints the plan for anything, ` + "`all`" + ` for everything.

| | there is a way | none in survival | missing |
|---|---:|---:|---:|
`

const leftOut = `
## Left out

These are no things of their own, only looks or content, so the table above does not count them: patterns of banners,
trims of armour, what is on a map that somebody draws, which sound a goat horn has, stars and flight of fireworks,
pictures of paintings, colours of leather, and the kinds of cats, cows, pigs, wolves and villagers that give nothing else.

These are ways to the same thing in another state, and the plans do not know them: two worn tools that are put together in
the window or in a grindstone, a map that is made wider with paper, a compass that is bound to a lodestone, and how many
layers of snow lie on each other.
`

type count struct{ can, none, missing int }

// table is the text of KNOWLEDGE.md.
func table() string {
	var out strings.Builder
	fmt.Fprintf(&out, introduction, know.Version())
	can := know.Obtainable(nil)
	kinds, none, missing := map[string]*count{}, map[string][]string{}, []string{}
	for _, name := range slices.Sorted(slices.Values(know.Things())) {
		t, _ := know.Named(name)
		kind, _, _ := strings.Cut(name, ":")
		if strings.Contains(name, "{") {
			kind += ", special ones"
		}
		if kinds[kind] == nil {
			kinds[kind] = &count{}
		}
		switch reason := know.Why(t); {
		case can(t):
			kinds[kind].can++
		case reason != "":
			kinds[kind].none++
			none[reason] = append(none[reason], "`"+name+"`")
		default:
			kinds[kind].missing++
			missing = append(missing, "`"+name+"`")
		}
	}
	for _, kind := range slices.Sorted(maps.Keys(kinds)) {
		c := kinds[kind]
		fmt.Fprintf(&out, "| %s | %d | %d | %d |\n", kind, c.can, c.none, c.missing)
	}
	if len(missing) > 0 {
		fmt.Fprintf(&out, "\n## Missing\n\n%s\n", strings.Join(missing, ", "))
	}
	if len(none) > 0 {
		out.WriteString("\n## Not to be had in survival\n\n")
		for _, reason := range slices.Sorted(maps.Keys(none)) {
			fmt.Fprintf(&out, "- %s: %s\n", reason, strings.Join(none[reason], ", "))
		}
	}
	out.WriteString(actionsTable())
	out.WriteString(leftOut)
	out.WriteString("\n## Plans\n\nTicks are guesses: twenty are a second. Looking for something is the most of it.\n")
	for _, name := range goals {
		t, _ := know.Named("item:" + name)
		plan, _ := know.Find(context.Background(), nil, []know.Need{{Of: []know.Thing{t}, Count: 1}})
		if !can(t) {
			fmt.Fprintf(&out, "\n### %s\n\nMissing.\n", name)
			continue
		}
		fmt.Fprintf(&out, "\n### %s: %.0f ticks\n\n%s", name, plan.Ticks, plan)
	}
	return out.String()
}

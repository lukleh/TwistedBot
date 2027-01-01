package main

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/lukleh/TwistedBot/internal/know"
	"github.com/lukleh/TwistedBot/internal/skills"
)

const aboutActions = `
## Actions

What there is to do in the game, and for how many of the ways with it the bot has code (` + "`internal/skills/abilities.go`" + `).
With all that, from empty hands, the bot can get %d of the %d items that can be had. The other table is what to write next: each
time the action that opens the most items, when all those above it are done for the whole game.

| action | ways | the bot can do |
|---|---:|---:|
`

// actionsTable says what the bot can do, and what each action that it does not have would open.
func actionsTable() string {
	var out strings.Builder
	ways, able := map[string]int{}, map[string]int{}
	seen := map[*know.Way]bool{}
	for i := range know.Things() {
		for _, w := range know.To(know.Thing(i)) {
			if !seen[w] {
				seen[w] = true
				ways[w.Action.String()]++
				if skills.Can(w) {
					able[w.Action.String()]++
				}
			}
		}
	}
	has := map[string]bool{}
	now := itemsWith(has)
	fmt.Fprintf(&out, aboutActions, now, itemsWith(nil))
	for _, name := range know.Actions() {
		fmt.Fprintf(&out, "| %s | %d | %d |\n", name, ways[name], able[name])
	}
	out.WriteString("\n| next action | items that can be had then | more |\n|---|---:|---:|\n")
	for {
		left := slices.DeleteFunc(slices.Clone(know.Actions()), func(name string) bool { return has[name] || able[name] == ways[name] })
		counts := make([]int, len(left))
		var all sync.WaitGroup
		for i, name := range left {
			with := map[string]bool{name: true}
			for other := range has {
				with[other] = true
			}
			all.Go(func() { counts[i] = itemsWith(with) })
		}
		all.Wait()
		if len(left) == 0 || slices.Max(counts) == now {
			if len(left) > 0 {
				fmt.Fprintf(&out, "\nThese open no more items: %s.\n", strings.Join(left, ", "))
			}
			return out.String()
		}
		best := slices.Index(counts, slices.Max(counts))
		has[left[best]] = true
		fmt.Fprintf(&out, "| %s | %d | %d |\n", left[best], counts[best], counts[best]-now)
		now = counts[best]
	}
}

// itemsWith is how many items the bot could get if it had these actions too, nil for all of them.
func itemsWith(more map[string]bool) (count int) {
	can := know.Obtainable(&know.Now{Can: func(w *know.Way) bool { return more == nil || more[w.Action.String()] || skills.Can(w) }})
	for i, name := range know.Things() {
		if strings.HasPrefix(name, "item:") && !strings.Contains(name, "{") && can(know.Thing(i)) {
			count++
		}
	}
	return count
}

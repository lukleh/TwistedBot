package skills

import (
	"context"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/know"
	"github.com/lukleh/TwistedBot/internal/plan"
)

// The planner does not ask know yet. These tests ask both, so that nothing gets worse when it does.

// goalsAsWishes are the goals that are things to have.
var goalsAsWishes = []struct {
	goal  string
	items []plan.Have
}{
	{"hut", []plan.Have{{Items: plankNames, Count: planksForHut}}},
	{"tools", []plan.Have{plan.Tool(itemsEnding("_sword")...), plan.Tool(itemsEnding("_axe")...)}},
	{"stone tools", []plan.Have{toolOf("pickaxe", stoneOrBetter), toolOf("sword", stoneOrBetter), toolOf("axe", stoneOrBetter)}},
	{"torches", []plan.Have{{Items: []string{"torch"}, Count: wantedTorches, Stays: true}}},
	{"iron tools", []plan.Have{toolOf("pickaxe", ironOrBetter), toolOf("sword", ironOrBetter), toolOf("axe", ironOrBetter)}},
	{"chestplate", []plan.Have{toolOf("chestplate", ironOrBetter)}},
	{"boots", []plan.Have{toolOf("boots", ironOrBetter)}},
}

func wishes(t *testing.T, items []plan.Have) (wish []know.Need) {
	t.Helper()
	for _, h := range items {
		n := know.Need{Count: float64(h.Count), Stays: h.Stays}
		for _, item := range h.Items {
			n.Of = append(n.Of, wishFor(t, "item:"+item, 1)[0].Of...)
		}
		wish = append(wish, n)
	}
	return wish
}

func (l *life) now() *know.Now {
	now := &know.Now{Has: map[know.Thing]float64{}, Can: Can}
	for item, count := range l.has {
		now.Has[wishFor(l.t, "item:"+item, 1)[0].Of[0]] = float64(count)
	}
	return now
}

// nextByKnow is the first step of the plan that the bot does, nil when it has all.
func (l *life) nextByKnow(items []plan.Have) *plan.Step {
	l.t.Helper()
	wish, now := wishes(l.t, items), l.now()
	made, cannot := know.Find(context.Background(), now, wish)
	if len(cannot) > 0 {
		l.t.Fatalf("with %v no way to %v", l.has, cannot)
	}
	if err := made.Check(now, wish); err != nil {
		l.t.Fatalf("with %v: %v", l.has, err)
	}
	for i := range made.Steps {
		if !Can(made.Steps[i].Way) {
			l.t.Fatalf("the bot cannot %v", &made.Steps[i])
		}
	}
	for i := range made.Steps {
		if step, ok := stepOf(&made.Steps[i]); ok {
			return &step
		}
	}
	if len(made.Steps) > 0 && slices.ContainsFunc(made.Steps, func(s know.Step) bool { return s.Way.Action.String() != "none" }) {
		l.t.Fatalf("nothing to do in\n%v", made)
	}
	return nil
}

func randomBag(random *rand.Rand) itemCounts {
	has := itemCounts{}
	names := []string{"oak_log", "birch_log", "oak_planks", "birch_planks", "stick", "crafting_table", "cobblestone", "coal", "raw_iron",
		"iron_ingot", "furnace", "wooden_pickaxe", "stone_pickaxe", "wooden_axe", "stone_sword", "torch", "dirt", "charcoal"}
	for range random.IntN(6) {
		name := names[random.IntN(len(names))]
		has[name] = 1 + random.IntN(12)
		if strings.Contains(name, "_pickaxe") || strings.HasSuffix(name, "_axe") || strings.HasSuffix(name, "_sword") {
			has[name] = 1
		}
	}
	return has
}

// The game does what a step says.
func (l *life) doAsTheGame(step plan.Step) {
	l.t.Helper()
	item, isSmelting := strings.CutPrefix(step.Key, "smelt at my furnace ")
	if !isSmelting {
		l.do(step)
		return
	}
	l.done = append(l.done, step.String())
	from := slices.MaxFunc(smelted()[item], func(a, b string) int { return l.has[a] - l.has[b] })
	if l.has["furnace"] == 0 || l.has[from] < step.Count {
		l.t.Fatalf("with %v it cannot smelt %v", l.has, step)
	}
	fuel := 0
	for _, f := range fuels() {
		for _, name := range f.names {
			for l.has[name] > 0 && fuel < step.Count*smeltingTicks && (name != from) {
				l.has[name]--
				fuel += f.ticks
			}
		}
	}
	if fuel < step.Count*smeltingTicks {
		l.t.Fatalf("with %v there is no fuel for %v", l.has, step)
	}
	l.has[from] -= step.Count
	l.has[item] += step.Count
	maps.DeleteFunc(l.has, func(_ string, count int) bool { return count == 0 })
}

// Wherever the planner of now finds a way, know finds one too, of steps that the bot can do. Who does always the first
// one, and then plans again, gets there.
func TestKnowGetsThereToo(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 4))
	same, asked := 0, 0
	differ := map[string]int{}
	for range 10 {
		bag := randomBag(random)
		for _, g := range goalsAsWishes {
			l := newLife(t, bag)
			old, by := l.plan(g.goal), l.nextByKnow(g.items)
			if len(old.NoWay) > 0 {
				continue
			}
			asked++
			key := ""
			if by != nil {
				key = by.Key
			}
			if first, ok := old.Next(); !ok && key == "" || ok && kindOfStep(first.Key) == kindOfStep(key) {
				same++
			} else {
				differ[g.goal+": "+kindOfStep(first.Key)+" / "+kindOfStep(key)]++
			}
			steps := 0
			for ; by != nil && steps < 60; by = l.nextByKnow(g.items) {
				l.doAsTheGame(*by)
				steps++
			}
			if by != nil {
				t.Fatalf("%s with %v never ends: %q", g.goal, bag, l.done)
			}
		}
	}
	// Where they differ both do the same work in another order, or know takes another stone that is as near.
	if asked < 60 || same*10 < asked*6 {
		t.Errorf("only %d of %d first steps are the same", same, asked)
	}
	t.Logf("%d of %d first steps are the same", same, asked)
	for _, what := range slices.Sorted(maps.Keys(differ)) {
		t.Logf("%3d %s", differ[what], what)
	}
}

// kindOfStep without the kind of the tree.
func kindOfStep(key string) string {
	for _, log := range logNames {
		key = strings.ReplaceAll(key, log, "logs")
	}
	return key
}

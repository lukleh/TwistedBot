package know

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/gamedata"
)

func thing(t testing.TB, name string) Thing {
	t.Helper()
	found, ok := Named(name)
	if !ok {
		t.Fatalf("there is no %s", name)
	}
	return found
}

// waysBy are those to the thing by this action.
func waysBy(t testing.TB, name, action string) (out []*Way) {
	t.Helper()
	for _, w := range To(thing(t, name)) {
		if w.Action.String() == action {
			out = append(out, w)
		}
	}
	return out
}

func gift(w *Way, name string) Gift {
	for _, g := range w.Gives {
		if g.Thing.String() == name {
			return g
		}
	}
	return Gift{}
}

func needs(w *Way, name string) *Need {
	for i, n := range w.Needs {
		for _, t := range n.Of {
			if t.String() == name {
				return &w.Needs[i]
			}
		}
	}
	return nil
}

func TestSameVersion(t *testing.T) {
	if Version() != gamedata.Version {
		t.Errorf("this is about %s and the rest about %s", Version(), gamedata.Version)
	}
}

// Every item of the game has a name here.
func TestItemsAreNamed(t *testing.T) {
	for _, item := range gamedata.Items {
		thing(t, "item:"+item)
	}
}

// The recipes were read twice, by two programs. They have to say the same.
func TestRecipesAreTheSame(t *testing.T) {
	for _, recipe := range gamedata.Recipes {
		want := map[string]float64{}
		itself, slots, rows := 0.0, 0, 0
		for i, ingredient := range recipe.Slots {
			if ingredient < 0 {
				continue
			}
			slots++
			if recipe.Width > 0 {
				rows = i/recipe.Width + 1
			}
			names := slices.Clone(gamedata.Ingredients[ingredient])
			if len(names) == 1 && names[0] == recipe.Item {
				itself++
				continue
			}
			names = slices.DeleteFunc(names, func(n string) bool { return n == recipe.Item })
			want[strings.Join(names, " ")]++
		}
		small := recipe.Width == 0 && slots <= 4 || recipe.Width > 0 && recipe.Width <= 2 && rows <= 2
		if !slices.ContainsFunc(waysBy(t, "item:"+recipe.Item, "craft"), func(w *Way) bool {
			got, table := map[string]float64{}, false
			for _, n := range w.Needs {
				if n.Stays {
					table = n.Of[0].String() == "block:crafting_table"
					continue
				}
				var names []string
				for _, x := range n.Of {
					names = append(names, strings.TrimPrefix(x.String(), "item:"))
				}
				slices.Sort(names)
				got[strings.Join(names, " ")] += n.Count
			}
			return maps.Equal(got, want) && w.Itself == itself && w.Gives[0].Mean == float64(recipe.Count)-itself && table != small
		}) {
			t.Errorf("no way for the recipe of %s from %v", recipe.Item, want)
		}
	}
}

// A piece takes 200 ticks in a furnace. A smoker and a blast furnace need half of it, and for the same number of pieces
// just as much coal: that is eight for each piece of it.
func TestOvens(t *testing.T) {
	for _, c := range []struct {
		item, oven string
		wait       float64
	}{{"item:iron_ingot", "furnace", 200}, {"item:iron_ingot", "blast_furnace", 100}, {"item:cooked_beef", "furnace", 200},
		{"item:cooked_beef", "smoker", 100}} {
		found := 0
		for _, w := range waysBy(t, c.item, "smelt") {
			if needs(w, "block:"+c.oven) == nil {
				continue
			}
			found++
			if heat := needs(w, "other:heat"); w.Wait != c.wait || heat == nil || heat.Count != 200 {
				t.Errorf("%s in a %s waits %v and needs %v of heat", c.item, c.oven, w.Wait, heat)
			}
		}
		if found == 0 {
			t.Errorf("no way to %s in a %s", c.item, c.oven)
		}
	}
	if w := waysBy(t, "item:cooked_beef", "cook on fire"); len(w) != 1 || w[0].Wait != 150 {
		t.Errorf("four pieces cook on a campfire at once, in 600 ticks, not %v", w)
	}
}

func TestFacts(t *testing.T) {
	for name, want := range map[string]Facts{
		"item:coal":         {Stack: 64, Fuel: 1600},
		"item:lava_bucket":  {Stack: 1, Fuel: 20000},
		"item:bread":        {Stack: 64, Food: 5, Saturation: 6, Compost: 0.85},
		"item:iron_pickaxe": {Stack: 1, Durability: 250, Damage: 4},
	} {
		if got := FactsOf(thing(t, name)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, it is %+v", name, got, want)
		}
	}
}

// What is left when something is used up: three buckets of a cake, the bowl of a stew, the bucket of lava in a furnace.
func TestWhatIsLeft(t *testing.T) {
	if w := waysBy(t, "item:cake", "craft"); gift(w[0], "item:bucket").Mean != 3 {
		t.Errorf("a cake leaves %v", w[0].Gives)
	}
	if len(waysBy(t, "item:bowl", "eat")) == 0 {
		t.Error("a stew leaves no bowl")
	}
	if w := waysBy(t, "item:bucket", "smelt"); len(w) != 1 || gift(w[0], "other:heat").Mean != 20000 {
		t.Error("lava that burns leaves no bucket")
	}
}

// A template or a map is copied: the first one stays.
func TestCopies(t *testing.T) {
	for _, name := range []string{"item:netherite_upgrade_smithing_template", "item:filled_map", "item:written_book"} {
		w := waysBy(t, name, "craft")
		if len(w) != 1 || w[0].Itself != 1 || w[0].Gives[0].Mean != 1 {
			t.Errorf("%s is not copied: %v", name, w)
		}
	}
}

func TestUses(t *testing.T) {
	uses := map[string]bool{}
	for _, w := range For(thing(t, "item:stick")) {
		uses[w.Source] = true
	}
	for _, source := range []string{"recipe/torch", "recipe/iron_pickaxe", "component cooking_fuel of stick"} {
		if !uses[source] {
			t.Errorf("a stick is not good for %s", source)
		}
	}
}

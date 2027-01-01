package know

import (
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/gamedata"
)

func inside(name string) string {
	_, what, _ := strings.Cut(name, "{")
	return strings.TrimSuffix(what, "}")
}

// Luck is the one potion that nobody can brew. All others can be drunk, thrown, left as a cloud and put on arrows.
func TestPotions(t *testing.T) {
	for _, form := range []string{"potion", "splash_potion", "lingering_potion"} {
		n := 0
		for _, name := range Things() {
			if !strings.HasPrefix(name, "item:"+form+"{") {
				continue
			}
			ways := To(thing(t, name))
			if inside(name) == "luck" {
				if len(ways) != 0 {
					t.Errorf("%s: %v", name, ways)
				}
				continue
			}
			if n++; len(ways) == 0 {
				t.Errorf("no way to %s", name)
			}
		}
		if n != 47 {
			t.Errorf("%d kinds of %s", n, form)
		}
	}
	for _, c := range []struct {
		name, by string
		from     []string
	}{
		{"item:potion{awkward}", "brew", []string{"item:potion{water}", "item:nether_wart", "item:blaze_powder", "block:brewing_stand"}},
		{"item:potion{fire_resistance}", "brew", []string{"item:potion{awkward}", "item:magma_cream"}},
		{"item:potion{strong_healing}", "brew", []string{"item:potion{healing}", "item:glowstone_dust"}},
		{"item:splash_potion{weakness}", "brew", []string{"item:potion{weakness}", "item:gunpowder"}},
		{"item:tipped_arrow{poison}", "craft", []string{"item:lingering_potion{poison}", "item:arrow"}},
		{"item:tipped_arrow{poison}", "kill", []string{"mob:bogged"}},
		{"effect:strength", "drink", []string{"item:potion{long_strength}"}},
		{"effect:absorption", "eat", []string{"item:golden_apple"}},
	} {
		if !slices.ContainsFunc(waysBy(t, c.name, c.by), func(w *Way) bool {
			return !slices.ContainsFunc(c.from, func(name string) bool { return !slices.Contains(from(w), name) })
		}) {
			t.Errorf("%s: no way to %s it from %v", c.name, c.by, c.from)
		}
	}
	if got := FactsOf(thing(t, "item:potion{long_fire_resistance}")).Effects; len(got) != 1 || got[0] != (Effect{"fire_resistance", 1, 9600}) {
		t.Errorf("eight minutes: %v", got)
	}
}

// Seven enchantments never come from the table.
func TestEnchantments(t *testing.T) {
	var not []string
	n := 0
	for _, name := range Things() {
		id, is := strings.CutPrefix(name, "enchantment:")
		if !is {
			continue
		}
		n++
		if len(waysBy(t, "item:enchanted_book{"+id+"}", "enchant")) == 0 {
			not = append(not, id)
			others := To(thing(t, "item:enchanted_book{"+id+"}"))
			if !slices.ContainsFunc(others, func(w *Way) bool {
				return slices.Contains([]string{"open", "trade", "barter", "fish"}, w.Action.String())
			}) {
				t.Errorf("%s: %v", id, others)
			}
		}
		if len(waysBy(t, name, "none")) == 0 || FactsOf(thing(t, name)).Says == "" {
			t.Errorf("%s has no way or no sentence", name)
		}
	}
	slices.Sort(not)
	want := []string{"binding_curse", "frost_walker", "mending", "soul_speed", "swift_sneak", "vanishing_curse", "wind_burst"}
	if n != 43 || !slices.Equal(not, want) {
		t.Errorf("%d enchantments, and not from the table are %v", n, not)
	}
	if got := FactsOf(thing(t, "enchantment:sharpness")).Highest; got != 5 {
		t.Errorf("the highest sharpness is %d", got)
	}
	if _, ok := Named("item:diamond_sword{fortune}"); ok {
		t.Error("fortune is for tools")
	}
	enchant := waysBy(t, "item:diamond_pickaxe{fortune}", "enchant")[0]
	if !slices.Contains(from(enchant), "block:bookshelf") || !slices.Contains(from(enchant), "item:lapis_lazuli") {
		t.Errorf("it needs shelves and lapis: %v", enchant)
	}
	silk := waysBy(t, "item:diamond_pickaxe{silk_touch}", "enchant")[0].Gives[0].Mean
	efficiency := waysBy(t, "item:diamond_pickaxe{efficiency}", "enchant")[0].Gives[0].Mean
	if silk < 0.02 || silk*5 > efficiency { // their weights are 1 and 10
		t.Errorf("silk touch comes with %v and efficiency with %v", silk, efficiency)
	}
}

func TestTrades(t *testing.T) {
	for _, c := range []struct{ name, whom, price string }{
		{"item:bread", "mob:villager{farmer}", "item:emerald"},
		{"item:emerald", "mob:villager{farmer}", "item:carrot"},
		{"item:emerald", "mob:villager{fletcher}", "item:stick"},
		{"item:enchanted_book{mending}", "mob:villager{librarian}", "item:book"},
		{"item:ender_pearl", "mob:villager{cleric,level=4}", "item:emerald"},
		{"item:nautilus_shell", "mob:wandering_trader", "item:emerald"},
	} {
		if !slices.ContainsFunc(waysBy(t, c.name, "trade"), func(w *Way) bool {
			return slices.Contains(from(w), c.whom) && slices.Contains(from(w), c.price)
		}) {
			t.Errorf("%s has no %s for %s", c.whom, c.name, c.price)
		}
	}
	if ways := waysBy(t, "mob:villager{farmer}", "wait"); len(ways) != 1 || !slices.Contains(from(ways[0]), "block:composter") {
		t.Errorf("a composter makes a farmer: %v", ways)
	}
}

func TestMoreFacts(t *testing.T) {
	for _, c := range []struct {
		name string
		got  func(Facts) float64
		want float64
	}{
		{"item:iron_chestplate", func(f Facts) float64 { return f.Armour }, 6},
		{"item:diamond_sword", func(f Facts) float64 { return f.Damage }, 7},
		{"block:torch", func(f Facts) float64 { return float64(f.Light) }, 14},
		{"block:obsidian", func(f Facts) float64 { return f.Hardness }, 50},
		{"mob:zombie", func(f Facts) float64 { return f.Health }, 20},
	} {
		if got := c.got(FactsOf(thing(t, c.name))); got != c.want {
			t.Errorf("%s: %v, not %v", c.name, got, c.want)
		}
	}
	if !FactsOf(thing(t, "mob:zombie")).Hostile || FactsOf(thing(t, "mob:cow")).Hostile {
		t.Error("a zombie attacks and a cow does not")
	}
	for _, name := range Things() {
		if strings.HasPrefix(name, "effect:") && FactsOf(thing(t, name)).Says == "" {
			t.Errorf("%s has no sentence", name)
		}
	}
	for _, name := range gamedata.Items {
		if FactsOf(thing(t, "item:"+name)).Stack == 0 {
			t.Errorf("nobody knows how many %s are in a stack", name)
		}
	}
}

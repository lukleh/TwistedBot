package know

import (
	"context"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

func need(t testing.TB, count float64, names ...string) Need {
	t.Helper()
	n := Need{Count: count}
	for _, name := range names {
		if !strings.Contains(name, ":") {
			name = "item:" + name
		}
		n.Of = append(n.Of, thing(t, name))
	}
	return n
}

// find a plan that works on paper.
func find(t testing.TB, now *Now, wish ...Need) *Plan {
	t.Helper()
	plan, cannot := Find(context.Background(), now, wish)
	if plan == nil || len(cannot) > 0 {
		t.Fatalf("no way to %v", cannot)
	}
	if err := plan.Check(now, wish); err != nil {
		t.Fatalf("%v: %v\n%s", wish, err, plan)
	}
	return plan
}

func makes(p *Plan, name string) *Step {
	for i := range p.Steps {
		if p.Steps[i].Gives.String() == name {
			return &p.Steps[i]
		}
	}
	return nil
}

func usesTool(p *Plan, gives string) string {
	if s := makes(p, gives); s != nil {
		for i, n := range s.Way.Needs {
			if n.Work != nil {
				return s.Picks[i].Thing.String()
			}
		}
	}
	return ""
}

func TestPlanFromNothing(t *testing.T) {
	plan := find(t, &Now{}, need(t, 1, "wooden_pickaxe"))
	for _, name := range []string{"item:stick", "block:crafting_table", "item:wooden_pickaxe"} {
		if makes(plan, name) == nil {
			t.Errorf("a wooden pickaxe without %s:\n%s", name, plan)
		}
	}
	if last := plan.Steps[len(plan.Steps)-1]; last.Gives.String() != "item:wooden_pickaxe" || len(last.After) != 3 {
		t.Errorf("the last step should need table, sticks and planks: %v", last)
	}
	for i, s := range plan.Steps {
		for _, before := range s.After {
			if before >= i {
				t.Errorf("step %d comes after step %d", i, before)
			}
		}
	}
}

func TestThereAlready(t *testing.T) {
	now := &Now{Has: map[Thing]float64{thing(t, "item:bread"): 3}}
	if plan := find(t, now, need(t, 2, "bread")); len(plan.Steps) != 0 || plan.Ticks != 0 {
		t.Errorf("it has bread, and wants to do %s", plan)
	}
	if plan := find(t, now, need(t, 5, "bread")); makes(plan, "item:bread") == nil || makes(plan, "item:bread").Count != 2 {
		t.Errorf("two are missing: %s", plan)
	}
}

func TestNoWay(t *testing.T) {
	bedrock := need(t, 1, "bedrock")
	plan, cannot := Find(context.Background(), nil, []Need{bedrock, need(t, 1, "stick")})
	if len(cannot) != 1 || cannot[0].Of[0] != bedrock.Of[0] || plan == nil || makes(plan, "item:stick") == nil {
		t.Errorf("no way to %v, and the plan is %v", cannot, plan)
	}
	now := &Now{Can: func(w *Way) bool { return w.Action.String() != "craft" }}
	if _, cannot := Find(context.Background(), now, []Need{need(t, 1, "beacon")}); len(cannot) != 1 {
		t.Error("a beacon without crafting")
	}
}

// Nobody wrote down which tool is worth it. It follows from the time and the wear.
func TestToolByNumber(t *testing.T) {
	few, many := find(t, &Now{}, need(t, 8, "cobblestone")), find(t, &Now{}, need(t, 1000, "cobblestone"))
	if got := usesTool(few, "item:cobblestone"); got != "item:wooden_pickaxe" {
		t.Errorf("8 cobblestone with %s\n%s", got, few)
	}
	got := usesTool(many, "item:cobblestone")
	if got == "item:wooden_pickaxe" || got == "" {
		t.Errorf("1000 cobblestone with %s\n%s", got, many)
	}
	pick := makes(many, "item:cobblestone").Picks[1]
	if each := float64(FactsOf(pick.Thing).Durability); pick.Count*each < 1000 {
		t.Errorf("%v of %s do not last for 1000", pick.Count, pick.Thing)
	}
}

// A worn pickaxe does not last, and a new one has to be made.
func TestWornTool(t *testing.T) {
	pickaxe := thing(t, "item:stone_pickaxe")
	now := &Now{Has: map[Thing]float64{pickaxe: 1}}
	now.Can = func(w *Way) bool { // so it has only this one, and only digs
		return slices.Contains([]string{"none", "mine", "dig"}, w.Action.String())
	}
	wish := []Need{need(t, 20, "cobblestone")}
	if _, cannot := Find(context.Background(), now, wish); len(cannot) > 0 {
		t.Fatal("a new stone pickaxe lasts for 131 blocks")
	}
	now.Uses = map[Thing]float64{pickaxe: 5}
	if plan, cannot := Find(context.Background(), now, wish); len(cannot) == 0 {
		t.Errorf("five uses are left, and it digs 20 blocks:\n%s", plan)
	}
}

// What is kept is not used up: with planks for a table only, the table must not burn, and so on.
func TestKeepsItsTools(t *testing.T) {
	now := &Now{Has: map[Thing]float64{thing(t, "item:wooden_pickaxe"): 1, thing(t, "block:furnace"): 1, thing(t, "item:raw_iron"): 3},
		Can: func(w *Way) bool { return w.Action.String() == "smelt" }}
	wish := []Need{need(t, 1, "iron_ingot"), {Of: []Thing{thing(t, "item:wooden_pickaxe")}, Count: 1, Stays: true}}
	if plan, cannot := Find(context.Background(), now, wish); len(cannot) == 0 {
		t.Errorf("it burns the pickaxe that it should have in the end:\n%s", plan)
	}
	wish = wish[:1]
	if _, cannot := Find(context.Background(), now, wish); len(cannot) > 0 {
		t.Error("it may burn a pickaxe that nobody needs")
	}
}

// The first template has to be found. The others are copies, but not when there is none.
func TestDoubling(t *testing.T) {
	template := thing(t, "item:netherite_upgrade_smithing_template")
	plan := find(t, &Now{}, need(t, 5, "netherite_upgrade_smithing_template"))
	ways := map[string]float64{}
	for _, s := range plan.Steps {
		if s.Gives == template {
			ways[s.Way.Action.String()] += s.Count
		}
	}
	if ways["craft"] != 4 || ways["open"] < 1 {
		t.Errorf("one from a chest and four copies, not %v", ways)
	}
	plan = find(t, &Now{Has: map[Thing]float64{template: 1}}, need(t, 2, "netherite_upgrade_smithing_template"))
	if s := makes(plan, template.String()); s.Way.Itself != 1 {
		t.Errorf("it has one to copy: %s", plan)
	}
}

func TestSeen(t *testing.T) {
	wish := need(t, 1, "brewing_stand")
	far := find(t, &Now{}, wish)
	near := find(t, &Now{Seen: map[Thing]float64{thing(t, "place:village_plains"): 300}}, wish)
	if near.Ticks > 1000 || far.Ticks < 10*near.Ticks {
		t.Errorf("the village is 300 ticks away: %v, and without it %v", near.Ticks, far.Ticks)
	}
}

func TestStores(t *testing.T) {
	iron := thing(t, "item:iron_ingot")
	chest := func(ticks float64) *Now {
		return &Now{Stores: []Store{{Name: "chest", Ticks: ticks, Has: map[Thing]float64{iron: 8}}}}
	}
	if plan := find(t, chest(100), need(t, 1, "bucket")); len(plan.Takes) != 1 || plan.Takes[0].Count != 3 {
		t.Errorf("the iron is in the chest: %v\n%s", plan.Takes, plan)
	}
	if plan := find(t, chest(1e6), need(t, 1, "bucket")); len(plan.Takes) != 0 {
		t.Errorf("the chest is too far away: %v", plan.Takes)
	}
}

// One wish at a time, for all things. No plan may take what is not there.
func TestAllThings(t *testing.T) {
	const parts = 4
	for part := range parts {
		t.Run("", func(t *testing.T) {
			t.Parallel()
			can, planned := Obtainable(nil), 0
			for i := part; i < len(Things()); i += parts {
				wish := []Need{{Of: []Thing{Thing(i)}, Count: 1}}
				plan := Quick(nil, wish)
				if (plan != nil) != can(Thing(i)) {
					t.Errorf("%s: plan %v, price %v", Thing(i), plan != nil, can(Thing(i)))
				}
				if plan != nil {
					planned++
					if err := plan.Check(&Now{}, wish); err != nil {
						t.Errorf("%s: %v", Thing(i), err)
					}
				}
			}
			if planned*parts < 1500 {
				t.Errorf("only %d plans", planned)
			}
			if n := broken.Load(); n != 0 {
				t.Errorf("%d plans did not work on paper", n)
			}
		})
	}
}

func TestRandomBagsAndStores(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(1, 2))
	var items []Thing
	can := Obtainable(nil)
	for i, name := range Things() {
		if strings.HasPrefix(name, "item:") && can(Thing(i)) {
			items = append(items, Thing(i))
		}
	}
	some := func(most int) map[Thing]float64 {
		out := map[Thing]float64{}
		for range r.IntN(most) {
			out[items[r.IntN(len(items))]] = float64(1 + r.IntN(20))
		}
		return out
	}
	for i := range 300 {
		now := &Now{Has: some(30)}
		for range r.IntN(3) {
			now.Stores = append(now.Stores, Store{Name: "chest", Ticks: float64(r.IntN(2000)), Has: some(60)})
		}
		wish := []Need{{Of: []Thing{items[r.IntN(len(items))]}, Count: float64(1 + r.IntN(20))}, {Of: []Thing{items[r.IntN(len(items))]}, Count: 1}}
		if plan := Quick(now, wish); plan == nil {
			t.Errorf("case %d: no plan for %v", i, wish)
		} else if err := plan.Check(now, wish); err != nil {
			t.Errorf("case %d: %v: %v", i, wish, err)
		}
	}
	if n := broken.Load(); n != 0 {
		t.Errorf("%d plans did not work on paper", n)
	}
}

func BenchmarkFind(b *testing.B) {
	wish := []Need{need(b, 1, "enchanting_table")}
	for b.Loop() {
		Find(context.Background(), &Now{}, wish)
	}
}

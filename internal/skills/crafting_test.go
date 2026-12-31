package skills

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// craftServer does what CraftingMenu and InventoryMenu do. Slot 0 is the result, then come the places for crafting.
type craftServer struct {
	*game
	table    geom.Cell
	size     int // places in a row
	number   int // of the open window, 0 for the inventory
	places   []protocol.Stack
	shared   []protocol.Stack
	cursor   protocol.Stack
	onGround map[string]int
	latency  int // ticks
	queue    [][]protocol.Event
	clicked  int
	closesAt int // the click after which the table is gone
}

func things(name string, count int) protocol.Stack {
	return protocol.Stack{Item: protocol.ItemNamed(name), Count: count}
}

func startCrafting(t *testing.T, latency int, has ...protocol.Stack) *craftServer {
	world := testworld.Flat()
	s := &craftServer{game: start(t, world, ground(world, 2, 2)), size: 2, places: make([]protocol.Stack, 10),
		shared: make([]protocol.Stack, 36), onGround: map[string]int{}, latency: latency, table: ground(world, 4, 2)}
	testworld.Put(world, s.table, plan.Table)
	copy(s.shared, has)
	s.Game = protocol.NewGame(s.hear, func(event protocol.Event, err error) { t.Errorf("%T: %v", event, err) })
	s.queue = make([][]protocol.Event, latency)
	s.sendContent()
	return s
}

func (s *craftServer) hear(name string, body []byte) {
	r := wire.NewReader(body)
	switch name {
	case "use_item_on":
		s.Acknowledged++
		if r.VarInt(); r.Position() == s.table {
			s.number, s.size = s.number+1, 3
			s.send(protocol.OpenScreen{Window: s.number, Menu: "crafting"})
			s.sendContent()
		}
	case "container_close":
		if number := r.VarInt(); number == s.window() {
			s.close()
			s.sendContent()
		}
	case "container_click":
		number, _, slot, button, mode := r.VarInt(), r.VarInt(), int(r.I16()), int(r.I8()), r.VarInt()
		if number != s.window() {
			return
		}
		if slot >= 0 && mode != bot.Clone {
			s.click(slot, button, mode)
		}
		s.sendContent()
		if s.clicked++; s.clicked == s.closesAt {
			number := s.number
			s.close()
			s.send(protocol.ContainerClose{Window: number})
			s.sendContent() // what has changed comes for the inventory from then on
		}
	}
}

func (s *craftServer) window() int {
	if s.size == 2 {
		return 0
	}
	return s.number
}

func (s *craftServer) send(events ...protocol.Event) {
	if len(s.queue) <= s.latency {
		s.queue = append(s.queue, nil)
	}
	s.queue[len(s.queue)-1] = append(s.queue[len(s.queue)-1], events...)
}

func (s *craftServer) tick() {
	for len(s.queue) <= s.latency {
		s.queue = append(s.queue, nil)
	}
	now := s.queue[0]
	s.queue = append(s.queue[1:], nil)
	s.Apply(now...)
	s.Tick()
}

func (s *craftServer) own() int { return s.size*s.size + 1 }

func (s *craftServer) sendContent() {
	var slots []protocol.Stack
	if s.window() == 0 {
		slots = append(slices.Clone(s.places[:5]), make([]protocol.Stack, 4)...)
		slots = append(append(slots, s.shared...), protocol.Stack{})
	} else {
		slots = append(slices.Clone(s.places), s.shared...)
	}
	s.send(protocol.ContainerSetContent{Window: s.window(), Slots: slots, Carried: s.cursor})
}

func (s *craftServer) close() {
	for slot := 1; slot < s.own(); slot++ {
		s.putBack(s.places[slot])
	}
	s.putBack(s.cursor)
	s.places, s.cursor, s.size = make([]protocol.Stack, 10), protocol.Stack{}, 2
}

// putBack what has room, first where the same is. The rest falls to the ground.
func (s *craftServer) putBack(stack protocol.Stack) {
	for _, isEmpty := range []bool{false, true} {
		for i, other := range s.shared {
			if stack.Count > 0 && other.IsEmpty() == isEmpty && (isEmpty || other.Item == stack.Item) {
				n := min(stack.Count, stack.MaxStack()-other.Count)
				s.shared[i] = protocol.Stack{Item: stack.Item, Count: other.Count + n}
				stack.Count -= n
			}
		}
	}
	if stack.Count > 0 {
		s.onGround[stack.Name()] += stack.Count
	}
}

func (s *craftServer) click(slot, button, mode int) {
	at := s.at(slot)
	switch {
	case mode == bot.QuickMove && slot == 0:
		for made := s.places[0]; !made.IsEmpty() && s.places[0].Item == made.Item; s.places[0] = s.made() {
			s.putBack(made)
			for place := 1; place < s.own(); place++ {
				s.useOne(place)
			}
		}
	case mode == bot.QuickMove:
		stack := *at
		*at = protocol.Stack{}
		s.putBack(stack)
	case s.cursor.IsEmpty():
		s.cursor, *at = *at, protocol.Stack{}
	case at.IsEmpty() || at.Item == s.cursor.Item:
		n := s.cursor.Count
		if button == 1 {
			n = 1
		}
		n = min(n, s.cursor.MaxStack()-at.Count)
		*at = protocol.Stack{Item: s.cursor.Item, Count: at.Count + n}
		s.cursor.Count -= n
	default:
		*at, s.cursor = s.cursor, *at
	}
	s.places[0] = s.made()
}

func (s *craftServer) at(slot int) *protocol.Stack {
	if slot < s.own() {
		return &s.places[slot]
	}
	if s.window() == 0 {
		return &s.shared[slot-9]
	}
	return &s.shared[slot-10]
}

func (s *craftServer) useOne(place int) {
	at := &s.places[place]
	if at.IsEmpty() {
		return
	}
	left := map[string]string{"milk_bucket": "bucket", "honey_bottle": "glass_bottle"}[at.Name()]
	at.Count--
	switch {
	case left == "":
	case at.Count == 0:
		*at = things(left, 1)
	default:
		s.putBack(things(left, 1))
	}
}

// made by ShapedRecipePattern.matches and ShapelessRecipe.matches, for the smallest rectangle with everything.
func (s *craftServer) made() protocol.Stack {
	there := map[[2]int]string{}
	top, left := 9, 9
	for slot := 1; slot < s.own(); slot++ {
		if !s.places[slot].IsEmpty() {
			row, column := (slot-1)/s.size, (slot-1)%s.size
			there[[2]int{row, column}] = s.places[slot].Name()
			top, left = min(top, row), min(left, column)
		}
	}
	var names []string
	for _, at := range slices.SortedFunc(maps.Keys(there), func(a, b [2]int) int { return slices.Compare(a[:], b[:]) }) {
		names = append(names, there[at])
	}
	for _, recipe := range gamedata.Recipes {
		if recipe.Width == 0 {
			if len(names) > 0 && len(names) == len(recipe.Slots) && matches(recipe.Slots, names) {
				return things(recipe.Item, recipe.Count)
			}
			continue
		}
		count, isRight := 0, true
		for i, ingredient := range recipe.Slots {
			name, isThere := there[[2]int{top + i/recipe.Width, left + i%recipe.Width}]
			if ingredient >= 0 {
				count++
				isRight = isRight && isThere && slices.Contains(gamedata.Ingredients[ingredient], name)
			} else {
				isRight = isRight && !isThere
			}
		}
		if isRight && count == len(there) {
			return things(recipe.Item, recipe.Count)
		}
	}
	return protocol.Stack{}
}

func matches(ingredients []int, names []string) bool {
	if len(names) == 0 {
		return true
	}
	return slices.ContainsFunc(ingredients, func(i int) bool {
		at := slices.Index(ingredients, i)
		return slices.Contains(gamedata.Ingredients[i], names[0]) && matches(slices.Delete(slices.Clone(ingredients), at, at+1), names[1:])
	})
}

// craft runs the order to its end. Nothing may be left in the window, and what the bot knows has to be what is true.
func (s *craftServer) craft(item string, count int, atTable bool) (bot.Outcome, map[string]int) {
	s.t.Helper()
	var table *geom.Cell
	if atTable {
		table = &s.table
	}
	s.Jobs.Give(Craft(item, count, table))
	at := -1
	for range 6000 {
		s.tick()
		if at = slices.IndexFunc(s.Jobs.History(), func(o bot.Outcome) bool { return o.Skill == "craft" }); at >= 0 {
			break
		}
	}
	if at < 0 {
		s.t.Fatal("it does not end")
	}
	for range 12 {
		s.tick()
	}
	held := map[string]int{}
	for _, stack := range s.shared {
		if !stack.IsEmpty() {
			held[stack.Name()] += stack.Count
		}
	}
	if len(s.onGround) > 0 || !s.cursor.IsEmpty() || slices.ContainsFunc(s.places, func(p protocol.Stack) bool { return !p.IsEmpty() }) {
		s.t.Errorf("on the ground %v, on the cursor %v, in the window %v", s.onGround, s.cursor, s.places)
	}
	if knows := s.Inventory.Counts(); !maps.Equal(knows, held) {
		s.t.Errorf("it thinks that it has %v and has %v", knows, held)
	}
	return s.Jobs.History()[at], held
}

func stacks(counts map[string]int) (out []protocol.Stack) {
	for _, name := range slices.Sorted(maps.Keys(counts)) {
		for count := counts[name]; count > 0; count -= 64 {
			out = append(out, things(name, min(64, count)))
		}
	}
	return out
}

func TestCrafts(t *testing.T) {
	type counts = map[string]int
	for _, test := range []struct {
		item      string
		count     int
		atTable   bool
		has, left counts
	}{
		{"oak_planks", 1, false, counts{"oak_log": 3}, counts{"oak_log": 2, "oak_planks": 4}},
		{"oak_planks", 12, false, counts{"oak_log": 3}, counts{"oak_planks": 12}},
		{"stick", 4, false, counts{"birch_planks": 5}, counts{"birch_planks": 3, "stick": 4}},
		{"stick", 8, false, counts{"birch_planks": 2, "oak_planks": 2}, counts{"stick": 8}},
		{"stick", 4, false, counts{"birch_planks": 1, "oak_planks": 1}, counts{"stick": 4}},
		{plan.Table, 1, false, counts{"birch_planks": 1, "oak_planks": 1, "spruce_planks": 2}, counts{plan.Table: 1}},
		{"furnace", 1, true, counts{"cobblestone": 9}, counts{"cobblestone": 1, "furnace": 1}},
		{"furnace", 2, true, counts{"cobblestone": 9, "blackstone": 7}, counts{"furnace": 2}},
		{"stone_pickaxe", 1, true, counts{"cobblestone": 4, "stick": 5}, counts{"cobblestone": 1, "stick": 3, "stone_pickaxe": 1}},
		{"torch", 70, true, counts{"coal": 40, "stick": 40}, counts{"coal": 22, "stick": 22, "torch": 72}},
		{"oak_planks", 300, true, counts{"oak_log": 80}, counts{"oak_log": 5, "oak_planks": 300}},
	} {
		for _, latency := range []int{0, 3} {
			s := startCrafting(t, latency, stacks(test.has)...)
			if outcome, held := s.craft(test.item, test.count, test.atTable); outcome.Reason != "" || !maps.Equal(held, test.left) {
				t.Errorf("%s with %d ticks: %v %s, it has %v", test.item, latency, outcome.Reason, outcome.Detail, held)
			}
		}
	}
}

func TestWhatStaysInThePlacesComesBack(t *testing.T) {
	bucket := things("milk_bucket", 1)
	s := startCrafting(t, 0, bucket, bucket, bucket, bucket, bucket, bucket, things("sugar", 4), things("wheat", 6),
		things("egg", 2))
	if outcome, held := s.craft("cake", 2, true); outcome.Reason != "" || !maps.Equal(held, map[string]int{"cake": 2, "bucket": 6}) {
		t.Error(outcome, held)
	}
}

func fullBut(free int, last protocol.Stack) (out []protocol.Stack) {
	for range 35 - free {
		out = append(out, things("dirt", 64))
	}
	return append(out, last)
}

// When the last log is used, its place is enough for the planks. The empty bottles need room too.
func TestNothingFallsToTheGround(t *testing.T) {
	for _, test := range []struct {
		free, has int
		from, to  string
		isMade    bool
	}{
		{1, 2, "oak_log", "oak_planks", true}, {0, 2, "oak_log", "oak_planks", false}, {0, 1, "oak_log", "oak_planks", true},
		{0, 4, "honey_bottle", "honey_block", false}, {1, 4, "honey_bottle", "honey_block", true},
	} {
		s := startCrafting(t, 0, fullBut(test.free, things(test.from, test.has))...)
		outcome, held := s.craft(test.to, 1, false)
		if (outcome.Reason == "") != test.isMade || (held[test.to] > 0) != test.isMade ||
			!test.isMade && (held[test.from] != test.has || !strings.Contains(outcome.Detail, "no room")) {
			t.Error(test, outcome.Reason, outcome.Detail, held)
		}
	}
}

func TestSaysHowManyItMade(t *testing.T) {
	s := startCrafting(t, 0, things("cobblestone", 20))
	outcome, held := s.craft("furnace", 3, true)
	if outcome.Reason != routine.Missing || !strings.Contains(outcome.Detail, "I made only 2") || held["furnace"] != 2 {
		t.Error(outcome.Reason, outcome.Detail, held)
	}
}

func TestCraftsNothingWithoutARecipeOrATable(t *testing.T) {
	for _, test := range []struct {
		item    string
		atTable bool
		reason  routine.Reason
		says    string
	}{
		{"bedrock", true, routine.NotFound, "no recipe"}, {"furnace", false, routine.NotFound, "I need a crafting table"},
		{"stick", true, routine.Missing, "do not have what stick"},
	} {
		s := startCrafting(t, 0, things("cobblestone", 20))
		if outcome, _ := s.craft(test.item, 1, test.atTable); outcome.Reason != test.reason || !strings.Contains(outcome.Detail, test.says) {
			t.Error(test, outcome.Reason, outcome.Detail)
		}
	}
	s := startCrafting(t, 0, things("cobblestone", 20))
	testworld.Put(s.Grid, s.table, "stone")
	if outcome, _ := s.craft("furnace", 1, true); outcome.Reason != routine.NotFound || !strings.Contains(outcome.Detail, "but stone") {
		t.Error(outcome.Reason, outcome.Detail)
	}
}

func TestKeepsWhatHasANameOrAnEnchantment(t *testing.T) {
	named := protocol.Stack{Item: protocol.ItemNamed("oak_planks").With("damage", []byte{7}), Count: 10}
	s := startCrafting(t, 0, named, things("oak_planks", 1))
	if outcome, held := s.craft("stick", 4, false); outcome.Reason != routine.Missing || held["oak_planks"] != 11 {
		t.Error(outcome.Reason, held)
	}
}

// Whenever the table goes away, nothing is lost, and the bot says what it has made.
func TestTableThatIsGoneMeanwhile(t *testing.T) {
	for _, latency := range []int{0, 1, 3} {
		for at := 1; at < 40; at++ {
			s := startCrafting(t, latency, things("cobblestone", 64))
			s.closesAt = at
			outcome, held := s.craft("furnace", 5, true)
			if held["cobblestone"]+8*held["furnace"] != 64 || (outcome.Reason == "") != (held["furnace"] == 5) ||
				outcome.Reason != "" && held["furnace"] > 0 && !strings.Contains(outcome.Detail, "I made only") {
				t.Error(latency, at, outcome.Reason, outcome.Detail, held)
			}
		}
	}
}

// With exactly what it needs, by the rules of the server.
func TestEveryRecipe(t *testing.T) {
	s := startCrafting(t, 0)
	for i := range gamedata.Recipes {
		item := gamedata.Recipes[i].Item
		for _, hasTable := range []bool{false, true} {
			for _, recipe := range plan.Recipes(item, hasTable) {
				s.places, s.size = make([]protocol.Stack, 10), 2
				if hasTable {
					s.size = 3
				}
				for _, place := range recipe.Places {
					s.places[place.Slot] = things(place.Items[0], 1)
				}
				if made := s.made(); made.IsEmpty() {
					t.Error("nothing comes from", item, recipe)
				}
			}
		}
		if len(plan.Recipes(item, true)) == 0 {
			t.Error("no recipe for", item)
		}
	}
}

func TestCommandToCraft(t *testing.T) {
	for line, want := range map[string]string{"5 stick": "craft 5 stick", "1 stone pickaxe at 3 1 0": "craft 1 stone_pickaxe",
		"stick": "craft how many of what?", "0 stick": "craft how many of what?", "": "craft how many of what?",
		"1 nonsense": "unknown item nonsense", "1 stick at 3 1": "where?", "9999 stick": "craft how many of what?"} {
		order, problem := debugOrder("craft", strings.Fields(line))
		if got := problem + order.Title; !strings.HasPrefix(got, want) {
			t.Errorf("%q: %q", line, got)
		}
	}
}

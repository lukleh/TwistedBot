package plan

import (
	"context"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
)

// price of what comes from the world, in ticks for one.
type price map[string]int

func toy(prices price, goals ...[]Way) *Planner[price] {
	p := New[price](func(string, int, bool) bot.Order { return bot.Order{} })
	var gathers []string
	for item := range prices {
		gathers = append(gathers, item)
	}
	p.Source(gathers, func(w price, _ *Draft, item string, count int) []Way {
		if ticks, ok := w[item]; ok {
			return []Way{{Step{Key: "get " + item, Count: count, Gives: []Amount{{item, count}}, Ticks: ticks * count,
				Leaves: true, Adds: true}}}
		}
		return nil
	})
	for i, ways := range goals {
		p.Goal(string(rune('a'+i)), func(price) []Way { return ways })
	}
	return p
}

func TestPlans(t *testing.T) {
	has := func(item string, count int) []Way { return []Way{{Have{Items: []string{item}, Count: count}}} }
	either := []Way{{Have{Items: []string{"oak_log", "birch_log"}, Count: 2}}}
	for _, test := range []struct {
		name   string
		prices price
		has    map[string]int
		goals  [][]Way
		want   string
	}{
		{"the cheaper of two", price{"oak_log": 9, "birch_log": 5}, nil, [][]Way{either}, "get birch_log 2; 10 ticks"},
		{"only the rest", price{"oak_log": 9, "birch_log": 5}, map[string]int{"birch_log": 1}, [][]Way{either},
			"get birch_log 1; 5 ticks"},
		{"what it has", price{"oak_log": 9}, map[string]int{"oak_log": 2}, [][]Way{either}, "nothing to do; 0 ticks"},
		{"what comes from another thing", price{"oak_log": 10}, nil, [][]Way{has("oak_planks", 5)},
			"get oak_log 2, craft oak_planks 5; 40 ticks"},
		{"what is left of another goal", price{"oak_log": 10}, nil, [][]Way{has("oak_planks", 5), has("oak_planks", 3)},
			"get oak_log 2, craft oak_planks 5; 40 ticks"}, // two logs make eight, and three are left
		{"no way", price{"oak_log": 10}, nil, [][]Way{has("diamond", 1), has("oak_log", 1)},
			"get oak_log 1; 10 ticks; no way now to a"},
	} {
		made := toy(test.prices, test.goals...).Make(context.Background(), test.prices,
			Question{Has: test.has, Together: len(test.goals)})
		if got := made.String(); got != test.want {
			t.Errorf("%s: %s", test.name, got)
		}
	}
}

// The same step in another number is not a new idea.
func TestLeavesOutWhatWasRefused(t *testing.T) {
	prices := price{"oak_log": 9, "birch_log": 5}
	p := toy(prices, []Way{{Have{Items: []string{"oak_log", "birch_log"}, Count: 2}}})
	made := p.Make(context.Background(), prices, Question{Refused: map[string]bool{"get birch_log": true}})
	if step, _ := made.Next(); step.String() != "get oak_log 2" {
		t.Error(made)
	}
	made = p.Make(context.Background(), prices, Question{Refused: map[string]bool{"get birch_log": true, "get oak_log": true}})
	if step, ok := made.Next(); ok || len(made.NoWay) != 1 {
		t.Error(step, made)
	}
}

// A plugin with a mistake does not stop the bot.
func TestMethodThatPanics(t *testing.T) {
	prices := price{"oak_log": 9}
	p := toy(prices, []Way{{Have{Items: []string{"oak_log"}, Count: 1}}})
	p.GoalBefore("a", "wrong", func(price) []Way { panic("oh") })
	made := p.Make(context.Background(), prices, Question{})
	if step, _ := made.Next(); step.Key != "get oak_log" || len(made.Bugs) != 1 {
		t.Error(made, made.Bugs)
	}
}

// Of two woods one is not here. The price falls with the time, is low in the middle of a search and doubles after each.
func TestPriceOfASearch(t *testing.T) {
	prices := price{"oak_log": 100, "birch_log": 1000}
	p := New[price](func(string, int, bool) bot.Order { return bot.Order{} })
	p.LooksWith(Step{Key: "look"})
	p.Source([]string{"oak_log", "birch_log"}, func(w price, _ *Draft, item string, count int) []Way {
		if w[item] == 0 {
			return nil
		}
		return []Way{{Step{Key: "get " + item, Gives: []Amount{{item, count}}, Ticks: w[item], Unseen: item == "oak_log", Elsewhere: 400}}}
	})
	p.Goal("wood", func(price) []Way { return []Way{{Have{Items: []string{"oak_log", "birch_log"}, Count: 1}}} })
	for _, test := range []struct {
		about Search
		want  string
	}{
		{Search{}, "look for get oak_log; 500 ticks"}, {Search{Rested: 300}, "look for get oak_log; 200 ticks"},
		{Search{Failed: 1}, "look for get oak_log; 150 ticks"}, {Search{Failed: legsToLook - 1}, "look for get oak_log; 150 ticks"},
		{Search{Failed: legsToLook, Rested: 100}, "look for get oak_log; 800 ticks"},
		{Search{Failed: 2 * legsToLook}, "get birch_log; 1000 ticks"},
		{Search{Failed: 2 * legsToLook, Rested: 800}, "look for get oak_log; 900 ticks"},
		{Search{Failed: 9 * legsToLook, Rested: 99999}, "look for get oak_log; 150 ticks"},
	} {
		made := p.Make(context.Background(), prices, Question{Searches: map[string]Search{"get oak_log": test.about}})
		if made.String() != test.want {
			t.Errorf("%v: %v", test, made)
		}
		step, _ := made.Next()
		if looks := step.Key == "look"; looks != (len(step.LooksFor) == 1) || looks != strings.HasPrefix(test.want, "look") {
			t.Errorf("%v: %v for %q", test, step, step.LooksFor)
		}
	}
}

// steps are a planner with one goal for each way.
func steps(ways ...Way) *Planner[price] {
	p := New[price](func(string, int, bool) bot.Order { return bot.Order{} })
	p.LooksWith(Step{Key: "look", Leaves: true})
	for _, way := range ways {
		p.Goal(way[0].(Step).Key, func(price) []Way { return []Way{way} })
	}
	return p
}

// What takes longer than the price waits for the search, also when it is more important than what takes less. What can be
// done only after a search does not count, and is looked for on the same way.
func TestDoesWhatIsShortBeforeItLooks(t *testing.T) {
	bed := Way{Step{Key: "wool", Ticks: 100, Unseen: true, Elsewhere: 400}}
	long, short := Way{Step{Key: "long", Ticks: 500}}, Way{Step{Key: "short", Ticks: 300}}
	meal := Way{Step{Key: "meat", Ticks: 300, Unseen: true, Elsewhere: 400}, Step{Key: "cook", Ticks: 300}}
	for _, test := range []struct {
		ways []Way
		want string
	}{
		{[]Way{bed, long, short}, "short"}, {[]Way{long, bed, short}, "long"}, {[]Way{bed, long}, "look for wool"},
		{[]Way{bed, meal}, "look for wool,meat"},
	} {
		step, _ := steps(test.ways...).Make(context.Background(), nil, Question{Together: 1}).Next()
		got := step.String()
		if len(step.LooksFor) > 0 {
			got += " for " + strings.Join(step.LooksFor, ",")
		}
		if got != test.want {
			t.Errorf("%q instead of %q", got, test.want)
		}
	}
}

// What the bot can finish right here in a moment goes before what takes long, whatever goal it is for. But not when it needs
// what the other goal needs too, something of it, or a search, and not before what is urgent.
func TestFinishesWhatIsQuickFirst(t *testing.T) {
	long := func(part ...Part) Way { return append(part, Step{Key: "long", Ticks: 500}) }
	quick, slow := Way{Step{Key: "quick", Ticks: 150}}, Way{Step{Key: "slow", Ticks: 250}}
	iron := func(count int) Part { return Have{Items: []string{"iron_ingot"}, Count: count} }
	pickaxe := Way{iron(3), Step{Key: "pickaxe", Ticks: 60}}
	table := Have{Items: []string{"crafting_table"}, Count: 1}
	for name, test := range map[string]struct {
		ways []Way
		q    Question
		want string
	}{
		"quick":                  {[]Way{long(), quick}, Question{}, "quick; 150 ticks"},
		"after one that is not":  {[]Way{long(), slow, quick}, Question{}, "quick; 150 ticks"},
		"none":                   {[]Way{long(), slow}, Question{}, "long; 500 ticks"},
		"it begins with a short": {[]Way{{Step{Key: "short", Ticks: 50}, Step{Key: "long", Ticks: 500}}, quick}, Question{}, "short, long; 550 ticks"},
		"both are short, it is shorter": {[]Way{{Step{Key: "logs", Ticks: 160}}, pickaxe}, Question{Has: map[string]int{"iron_ingot": 3}},
			"pickaxe; 60 ticks"},
		"urgent":             {[]Way{{Step{Key: "meat", Ticks: 500, Urgent: true}}, quick}, Question{}, "meat; 500 ticks"},
		"it has the iron":    {[]Way{long(iron(1)), pickaxe}, Question{Has: map[string]int{"iron_ingot": 4}}, "pickaxe; 60 ticks"},
		"the other needs it": {[]Way{long(iron(1)), pickaxe}, Question{Has: map[string]int{"iron_ingot": 3}}, "long; 500 ticks"},
		"one between them needs it": {[]Way{long(), {iron(3), Step{Key: "sword", Ticks: 300}}, pickaxe},
			Question{Has: map[string]int{"iron_ingot": 5}}, "long; 500 ticks"},
		"there is enough for one between them": {[]Way{long(), {iron(3), Step{Key: "sword", Ticks: 300}}, pickaxe},
			Question{Has: map[string]int{"iron_ingot": 6}}, "pickaxe; 60 ticks"},
		"one between them has no way anyway": {[]Way{long(), {iron(9), Step{Key: "sword", Ticks: 300}}, pickaxe},
			Question{Has: map[string]int{"iron_ingot": 5}}, "pickaxe; 60 ticks"},
		"it comes of the other": {[]Way{{Step{Key: "long", Ticks: 500, Gives: []Amount{{"iron_ingot", 3}}}}, pickaxe}, Question{},
			"long; 500 ticks"},
		"with a tool that the other needs": {[]Way{long(table), {Tool("crafting_table"), Step{Key: "pickaxe", Ticks: 60}}},
			Question{Has: map[string]int{"crafting_table": 1}}, "pickaxe; 60 ticks"},
		"refused":          {[]Way{long(), quick}, Question{Refused: map[string]bool{"quick": true}}, "long; 500 ticks"},
		"to look for":      {[]Way{long(), {Step{Key: "wool", Ticks: 9, Unseen: true, Elsewhere: 80}}}, Question{}, "long; 500 ticks"},
		"to wait for":      {[]Way{long(), {Step{Key: "iron", Ticks: 9, Wait: 900}}}, Question{}, "long; 500 ticks"},
		"too many of them": {[]Way{long(), {Step{Key: "one", Ticks: 150}, Step{Key: "two", Ticks: 150}}}, Question{}, "long; 500 ticks"},
	} {
		p := steps()
		for i, way := range test.ways {
			p.Goal(string(rune('a'+i)), func(price) []Way { return []Way{way} })
		}
		test.q.Together = 1
		if got := p.Make(context.Background(), nil, test.q).String(); !strings.HasPrefix(got, test.want) {
			t.Errorf("%s: %s", name, got)
		}
	}
}

// What comes of a step that has not begun cannot be fetched. The bot waits for what is under way instead.
func TestDoesNotFetchWhatHasNotBegun(t *testing.T) {
	run := func(int) bot.Order { return bot.Order{} }
	iron := Way{Step{Key: "ore", Ticks: 9, Unseen: true, Elsewhere: 400}, Step{Key: "smelt", Ticks: 9, Do: run}, Step{Key: "later", Wait: 200}}
	q := Question{Together: 1, Stays: true}
	if step, ok := steps(iron).Make(context.Background(), nil, q).Next(); ok {
		t.Error(step)
	}
	fetch := Way{Step{Key: "fetch", Wait: 900, Do: run}}
	if step, _ := steps(iron, fetch).Make(context.Background(), nil, q).Next(); step.Key != "fetch" {
		t.Error(step)
	}
}

// Going away stops what is under way, but it goes on when the bot comes back. So what is urgent does not wait for it.
func TestLeavesWhatIsUnderWayOnlyWhenItIsUrgent(t *testing.T) {
	for _, isUrgent := range []bool{false, true} {
		meat := Way{Step{Key: "meat", Ticks: 9, Unseen: true, Elsewhere: 100, Urgent: isUrgent}}
		long := Way{Step{Key: "long", Ticks: 999}}
		step, _ := steps(meat, long).Make(context.Background(), nil, Question{Together: 1, Stays: true}).Next()
		if want := map[bool]string{false: "long", true: "look"}[isUrgent]; step.Key != want {
			t.Errorf("%v instead of %s", step, want)
		}
	}
}

// It stood beside its furnace for a day, while that made the iron for its stock.
func TestLeavesWhatIsUnderWayForAStock(t *testing.T) {
	iron := Way{Step{Key: "iron", Ticks: 9, Wait: 900, Do: func(int) bot.Order { return bot.Order{} }}}
	for _, isEndless := range []bool{false, true} {
		p, want := toy(nil), "iron"
		if isEndless {
			p.EndlessGoal("stock", func(price) []Way { return []Way{iron} })
			want = "explore"
		} else {
			p.Goal("pickaxe", func(price) []Way { return []Way{iron} })
		}
		p.EndlessGoal("new land", func(price) []Way { return []Way{{Step{Key: "explore", Ticks: 9, Leaves: true}}} })
		if step, _ := p.Make(context.Background(), nil, Question{Together: 1, Stays: true}).Next(); step.Key != want {
			t.Errorf("%v instead of %s", step, want)
		}
	}
}

// At night what is under the open sky waits for the morning. The rest goes on, also when it takes longer or is for a goal
// that is less important.
func TestDoesAtNightWhatIsInside(t *testing.T) {
	step := func(key string, ticks int, isInside bool) Step { return Step{Key: key, Ticks: ticks, Inside: isInside} }
	unseen := Step{Key: "sheep", Ticks: 5, Inside: true, Unseen: true, Elsewhere: 50}
	smelting := Step{Key: "fetch", Ticks: 5, Inside: true, Wait: 500, Do: func(int) bot.Order { return bot.Order{} }}
	for _, test := range []struct {
		name       string
		goals      [][]Way
		day, night string
	}{
		{"the next goal", [][]Way{{{step("cut", 9, false)}}, {{step("dig", 90, true)}}}, "cut", "dig"},
		{"another way", [][]Way{{{step("cut", 9, false)}, {step("take out", 90, true)}}}, "cut", "take out"},
		{"what needs it", [][]Way{{{step("cut", 9, false), step("saw", 9, true)}}}, "cut", ""},
		{"a search", [][]Way{{{unseen}}}, "look", ""},
		{"only to wait", [][]Way{{{smelting}}}, "fetch", ""},
	} {
		p := toy(nil, test.goals...)
		p.LooksWith(Step{Key: "look", Leaves: true})
		for dark, want := range map[int]string{0: test.day, 5000: test.night} {
			if next, _ := p.Make(context.Background(), nil, Question{Dark: dark}).Next(); next.Key != want {
				t.Errorf("%s: %q instead of %q", test.name, next.Key, want)
			}
		}
	}
}

// Each way of an endless goal is a part of it. The quickest one waits for the morning, and the bot takes another one.
func TestTakesOfAnEndlessGoalWhatItCanBegin(t *testing.T) {
	ways := []Way{{Step{Key: "cut", Ticks: 9}}, {Step{Key: "dig", Ticks: 9000, Inside: true}}, {Step{Key: "saw", Ticks: 9500, Inside: true}}}
	for _, order := range [][]Way{ways, {ways[2], ways[1], ways[0]}} {
		p := toy(nil)
		p.EndlessGoal("more", func(price) []Way { return order })
		for dark, want := range map[int]string{0: "cut", 500: "dig"} {
			if next, _ := p.Make(context.Background(), nil, Question{Dark: dark}).Next(); next.Key != want {
				t.Errorf("%q instead of %q", next.Key, want)
			}
		}
	}
}

// Of the rest nothing would come before the morning, and no goal needs it then.
func TestBeginsNothingForAStockAtNightThatItCannotEnd(t *testing.T) {
	p := toy(nil)
	p.EndlessGoal("more", func(price) []Way {
		return []Way{{Step{Key: "saw", Ticks: 9, Inside: true}, Step{Key: "build", Ticks: 9}}}
	})
	for dark, want := range map[int]string{0: "saw", 500: ""} {
		if next, _ := p.Make(context.Background(), nil, Question{Dark: dark}).Next(); next.Key != want {
			t.Errorf("%q instead of %q", next.Key, want)
		}
	}
}

// What an endless goal looks for waits for the other endless ones as long as the price says, and after each search in vain
// that is longer. What a goal with an end needs does not wait for them.
func TestLooksForAStockInBetween(t *testing.T) {
	meat := Step{Key: "meat", Ticks: 9, Unseen: true, Elsewhere: 400}
	for _, test := range []struct {
		isEndless bool
		about     Search
		want      string
	}{
		{true, Search{}, "look"}, {true, Search{Failed: 7}, "look"}, {true, Search{Failed: 8}, "dig"},
		{true, Search{Failed: 8, Rested: 500}, "look"}, {true, Search{Failed: 16, Rested: 500}, "dig"}, {false, Search{Failed: 8}, "look"},
	} {
		p := toy(nil)
		p.LooksWith(Step{Key: "look", Leaves: true})
		if test.isEndless {
			p.EndlessGoal("meat", func(price) []Way { return []Way{{meat}} })
		} else {
			p.Goal("meat", func(price) []Way { return []Way{{meat}} })
		}
		p.EndlessGoal("more", func(price) []Way { return []Way{{Step{Key: "dig", Ticks: 500}}} })
		next, _ := p.Make(context.Background(), nil, Question{Searches: map[string]Search{"meat": test.about}}).Next()
		if next.Key != test.want {
			t.Errorf("%v: %q", test, next.Key)
		}
	}
}

// It makes a second pickaxe, which has to wait for a table. It digs with the one that it has meanwhile. The same when it is
// the new one that it would have to use.
func TestDigsWithTheOldToolWhileTheNewOneWaits(t *testing.T) {
	for has, want := range map[int]string{1: "dig", 0: ""} {
		p := toy(nil)
		p.Goal("spare", func(price) []Way {
			return []Way{{Step{Key: "make", Ticks: 9, Gives: []Amount{{"iron_pickaxe", 1}}}}}
		})
		p.Goal("coal", func(price) []Way { return []Way{{Tool("iron_pickaxe"), Step{Key: "dig", Ticks: 9, Inside: true}}} })
		next, _ := p.Make(context.Background(), nil, Question{Dark: 500, Has: map[string]int{"iron_pickaxe": has}}).Next()
		if next.Key != want {
			t.Errorf("with %d: %q instead of %q", has, next.Key, want)
		}
	}
}

// It makes new ones when there are some, and only by a recipe: to get them from a source, such as a chest, is no more of them.
func TestMakesMore(t *testing.T) {
	more := []Way{{More{Item: "stick", Count: 4}}}
	p := toy(price{"stick": 1, "oak_planks": 9}, more)
	made := p.Make(context.Background(), price{"stick": 1, "oak_planks": 9}, Question{Has: map[string]int{"stick": 64, "oak_planks": 1}})
	if got := made.String(); got != "get oak_planks 1, craft stick 4; 29 ticks" {
		t.Error(got)
	}
	if got := toy(nil, []Way{{More{Item: "cobblestone", Count: 4}}}).Make(context.Background(), nil, Question{}); len(got.NoWay) != 1 {
		t.Error("nothing makes it", got)
	}
}

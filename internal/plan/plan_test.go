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

// Of two woods one is not here. Its price doubles with each way in vain and falls with the time after it.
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
		about   Search
		refused string
		want    string
	}{
		{Search{}, "", "look for get oak_log; 500 ticks"}, {Search{Failed: 1}, "", "look for get oak_log; 900 ticks"},
		{Search{Failed: 2}, "", "get birch_log; 1000 ticks"}, {Search{Failed: 2, Rested: 800}, "", "look for get oak_log; 900 ticks"},
		{Search{Failed: 9, Rested: 9999}, "", "look for get oak_log; 200 ticks"}, {Search{}, "look", "get birch_log; 1000 ticks"},
	} {
		made := p.Make(context.Background(), prices, Question{Searches: map[string]Search{"get oak_log": test.about},
			Refused: map[string]bool{test.refused: true}})
		if made.String() != test.want {
			t.Errorf("%v: %v", test, made)
		}
		step, _ := made.Next()
		if looks := step.Key == "look"; looks != (len(step.LooksFor) == 1) || looks != strings.HasPrefix(test.want, "look") {
			t.Errorf("%v: %v for %q", test, step, step.LooksFor)
		}
	}
}

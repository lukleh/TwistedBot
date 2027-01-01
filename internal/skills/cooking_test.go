package skills

import (
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/plan"
)

// canCook has all for it.
func canCook(t *testing.T, more itemCounts) *life {
	return newLife(t, withItems(forIron, itemCounts{"beef": 0, "furnace": 1}, more))
}

func (l *life) cooks(wait int) {
	l.underWay = []arriving{{key: "fetch cooked_beef at <9 64 0>", gives: []plan.Amount{{Item: "cooked_beef", Count: 5},
		{Item: "furnace", Count: 1}}, way: 50, wait: wait, fetch: func(int) bot.Order { return bot.Order{} }}}
}

// What fills more comes from the game: raw beef fills 3 and cooked 8, a potato 1 and 5, bread nothing more.
func TestCooksWhatFillsMore(t *testing.T) {
	for _, c := range []struct {
		raw   string
		count int
		next  string
	}{
		{"beef", 5, "smelt at my furnace cooked_beef 5"}, {"mutton", 5, "smelt at my furnace cooked_mutton 5"},
		{"chicken", 5, "smelt at my furnace cooked_chicken 5"}, {"potato", 7, "smelt at my furnace baked_potato 7"},
		{"cod", 11, "smelt at my furnace cooked_cod 8"}, // for one coal
		{"beef", 1, "get more meat 3"},                  // not for one piece
		{"bread", 4, "get more meat 3"}, {"cooked_beef", 2, "get more meat 3"},
	} {
		l := canCook(t, itemCounts{c.raw: c.count})
		l.wants(nextOf(l.plan("food")), c.next)
	}
}

func TestKeepsEnoughRawWhileItCooks(t *testing.T) {
	l := canCook(t, itemCounts{"beef": 5})
	l.stomach = 12
	l.wants(nextOf(l.plan("food")), "smelt at my furnace cooked_beef 3")
	l.stomach = 8 // that is all to eat
	l.wants(nextOf(l.plan("food")), "get more meat 3")
}

func TestHuntsWhenItCannotCook(t *testing.T) {
	for because, change := range map[string]func(*life){
		"no furnace": func(l *life) { l.has["furnace"] = 0 },
		"no fuel": func(l *life) {
			l.has["coal"], l.has["oak_log"], l.has["oak_planks"] = 0, 0, 0
			l.refused["get more coal"], l.refused["get more logs"] = true, true
		},
		"home is far":     func(l *life) { l.livesAt(40 * ticksWayHome) },
		"it is burning":   func(l *life) { l.livesAt(0); l.isBurning = true },
		"it did not work": func(l *life) { l.refused["smelt at my furnace cooked_beef"] = true },
	} {
		l := canCook(t, itemCounts{"beef": 5})
		change(l)
		if got := nextOf(l.plan("food")); got != "get more meat 3" {
			t.Errorf("%s: %q", because, got)
		}
	}
	l := canCook(t, itemCounts{"beef": 5, "furnace": 0})
	l.livesAt(10 * ticksWayHome)
	l.wants(nextOf(l.plan("food")), "smelt at my furnace cooked_beef 5")
}

// No animals in sight and nothing to burn: it always has something to do, and cooks in the end.
func TestGetsFuelWhenThereAreNoAnimals(t *testing.T) {
	l := canCook(t, itemCounts{"beef": 5, "coal": 0, "oak_log": 0, "oak_planks": 0})
	l.seesMeat = false
	for range 9 {
		step, ok := l.plan("food").Next()
		if !ok || step.Key == "explore" {
			t.Fatalf("%q, then %v", l.done, step)
		}
		if step.Key == "smelt at my furnace cooked_beef" {
			return
		}
		l.do(step)
	}
	t.Errorf("it never cooks: %q", l.done)
}

func TestIronGoesToTheFurnaceFirst(t *testing.T) {
	l := canCook(t, itemCounts{"beef": 15, "raw_iron": 3})
	got := textsOf(l.plan("food", "stock", "iron pickaxe"))
	if slices.Contains(got, "smelt at my furnace cooked_beef 8") || !slices.Contains(got, "smelt at my furnace iron_ingot 3") {
		t.Errorf("%q", got)
	}
	for _, kind := range append([]string{"pickaxe", "sword", "axe"}, armors...) {
		l.has["iron_"+kind] = 1
	}
	l.wants(nextOf(l.plan("food", "stock")), "smelt at my furnace cooked_beef 8") // nobody needs it now
}

// The iron came when the furnace was full of meat. It has stone for another furnace, and does not wait.
func TestMeatDoesNotHoldUpIron(t *testing.T) {
	l := canCook(t, itemCounts{"beef": 5, "raw_iron": 3, "furnace": 0})
	l.cooks(1500)
	for range 2 {
		l.do(mustNext(l.ask(plan.Question{Together: len(basicGoals), Stays: true, Goals: []string{"food", "iron pickaxe"}})))
	}
	if want := []string{"craft at my table furnace 1", "smelt at my furnace iron_ingot 3"}; !slices.Equal(l.done, want) {
		t.Errorf("%q", l.done)
	}
}

func TestWorksWhileItsMeatCooks(t *testing.T) {
	l := canCook(t, nil) // it has a second furnace
	l.cooks(1500)
	made := l.ask(plan.Question{Together: len(basicGoals), Stays: true})
	next := nextOf(made)
	if !strings.HasPrefix(next, "get more raw_iron") || slices.Contains(textsOf(made), "get more meat 3") {
		t.Errorf("%q of %q", next, textsOf(made))
	}
	l.stomach = 12 // it gets that sooner than an animal
	if got := nextOf(l.ask(plan.Question{Together: len(basicGoals), Stays: true})); strings.Contains(got, "meat") {
		t.Error(got)
	}
	l.cooks(0)
	l.wants(nextOf(l.nextGoals()), "fetch cooked_beef at <9 64 0>")
}

// It had to run from its furnace, and is far away now. It does not go back for that, and cooks again.
func TestCooksAgainFarFromTheMeatThatItHasLeft(t *testing.T) {
	l := canCook(t, itemCounts{"beef": 5})
	l.cooks(1500)
	l.wants(nextOf(l.plan("food")), "fetch cooked_beef at <9 64 0>") // nothing else to do, so it waits for that
	l.underWay[0].way = 3000
	l.wants(nextOf(l.plan("food")), "smelt at my furnace cooked_beef 5")
}

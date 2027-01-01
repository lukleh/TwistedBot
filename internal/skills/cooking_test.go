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
		{"beef", 9, "smelt at my furnace cooked_beef 7"}, {"mutton", 9, "smelt at my furnace cooked_mutton 7"},
		{"chicken", 9, "smelt at my furnace cooked_chicken 8"}, {"potato", 9, "smelt at my furnace baked_potato 5"},
		{"cod", 11, "smelt at my furnace cooked_cod 8"}, // for one coal
		{"beef", 1, "get more meat 3"},                  // not for one piece
		{"bread", 4, "get more meat 3"}, {"cooked_beef", 2, "get more meat 3"},
	} {
		l := canCook(t, itemCounts{c.raw: c.count})
		l.wants(nextOf(l.plan("stock")), c.next)
	}
}

// A zombie takes up to 4.5 health with each hit, and for each point of health the body needs 1.5 of food. So what it can
// eat has to fill 6 more than the 18 from which it heals.
func TestKeepsEnoughToGetWellWhileItCooks(t *testing.T) {
	for _, c := range []struct {
		stomach, beef, cooked int
		next                  string
	}{
		{20, 5, 0, "smelt at my furnace cooked_beef 3"},
		{18, 5, 0, "smelt at my furnace cooked_beef 3"},
		{18, 4, 0, "smelt at my furnace cooked_beef 2"},
		{18, 3, 0, "get more meat 6"},
		{12, 5, 0, "get more meat 6"},
		{18, 2, 1, "smelt at my furnace cooked_beef 2"}, // now it has that to eat
	} {
		l := canCook(t, itemCounts{"beef": c.beef, "cooked_beef": c.cooked})
		l.stomach = c.stomach
		l.wants(nextOf(l.plan("food", "stock")), c.next)
	}
}

// Raw chicken can make ill, so the bot eats it only when it starves. With 30 of them, a furnace and coal it was hungry and
// looked for new land.
func TestCooksWhatItDoesNotEatRaw(t *testing.T) {
	for _, stomach := range []int{20, 18, 12, 7} {
		l := canCook(t, itemCounts{"chicken": 30})
		l.stomach = stomach
		l.wants(nextOf(l.plan(basicGoals...)), "smelt at my furnace cooked_chicken 8")
	}
	l := canCook(t, itemCounts{"chicken": 30, "cooked_beef": 4}) // enough to eat, and it cooks for its stock
	l.wants(nextOf(l.plan("food")), "")
	l.wants(nextOf(l.plan("stock")), "smelt at my furnace cooked_chicken 8")
	for because, change := range map[string]func(*life){ // then they are better than nothing, and it hunts no more of them
		"no furnace":      func(l *life) { l.has["furnace"] = 0 },
		"it did not work": func(l *life) { l.refused["smelt at my furnace cooked_chicken"] = true },
		"it cooks":        func(l *life) { l.has["furnace"] = 0; l.cooks(1500) },
	} {
		l := canCook(t, itemCounts{"chicken": 30})
		l.stomach = 12
		change(l)
		if got := nextOf(l.plan("hunger", "food")); got != "" {
			t.Errorf("%s: %q", because, got)
		}
	}
}

// It is hurt and has nothing to eat, and did not get the animals here. What is in the furnace beside it is food too.
func TestHurtItTakesWhatIsInTheFurnace(t *testing.T) {
	for _, wait := range []int{0, 800} {
		l := canCook(t, nil)
		l.isWeak, l.stomach = true, 12
		l.cooks(wait)
		l.refused["get more meat"] = true
		question := plan.Question{Together: len(basicGoals), Stays: wait > 0, Goals: []string{"hunger"}}
		l.wants(nextOf(l.ask(question)), "fetch cooked_beef at <9 64 0>")
		l.underWay = nil
		question.Stays = false
		l.wants(nextOf(l.ask(question)), "explore")
	}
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
	l.wants(nextOf(l.plan("food")), "smelt at my furnace cooked_beef 3")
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

// Cooking takes the furnace for a while, and hunting takes the bot itself. So iron is in a furnace sooner with it.
func TestIronDoesNotWaitLongerForMeat(t *testing.T) {
	for _, c := range []struct{ beef, iron int }{{5, 3}, {8, 3}, {15, 3}, {5, 1}} {
		ticksToIron := func(cooks bool) int {
			l := canCook(t, itemCounts{"beef": c.beef, "raw_iron": c.iron})
			l.refused["smelt at my furnace cooked_beef"] = !cooks
			ticks := 0
			for range 40 {
				step := mustNext(l.ask(plan.Question{Together: len(basicGoals), Stays: len(l.underWay) > 0}))
				ticks += step.Ticks
				for i := range l.underWay {
					l.underWay[i].wait = max(0, l.underWay[i].wait-step.Ticks)
				}
				switch {
				case step.Key == "smelt at my furnace iron_ingot":
					return ticks
				case step.Key == "smelt at my furnace cooked_beef": // the furnace is in use meanwhile
					l.has["beef"] -= step.Count
					l.has["furnace"]--
					l.has["coal"]--
					l.cooks(step.Count * smeltingTicks)
					l.underWay[0].gives[0].Count = step.Count
				case strings.HasPrefix(step.Key, "fetch"):
					ticks += l.underWay[0].wait
					for _, g := range l.underWay[0].gives {
						l.has[g.Item] += g.Count
					}
					l.underWay = nil
				default:
					l.do(step)
				}
			}
			t.Fatalf("%v: no iron, it did %q", c, l.done)
			return 0
		}
		with, without := ticksToIron(true), ticksToIron(false)
		t.Logf("%v: %d ticks, %d without cooking", c, with, without)
		if with >= without {
			t.Errorf("%v: %d ticks, and %d without cooking", c, with, without)
		}
	}
}

// One piece of raw iron that is left over is no reason to eat all meat raw.
func TestCooksWithIronLeftOver(t *testing.T) {
	l := canCook(t, itemCounts{"beef": 8, "raw_iron": 1})
	l.refused["get more raw_iron"] = true
	l.wants(nextOf(l.plan("food", "stock", "boots")), "smelt at my furnace cooked_beef 6")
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

// It had to run from its furnace, and is far away now. It does not go back for that, also when it sees no animals, and cooks
// again.
func TestLeavesTheMeatThatIsFarAway(t *testing.T) {
	l := canCook(t, itemCounts{"beef": 5})
	l.cooks(1500)
	l.wants(nextOf(l.plan("food")), "fetch cooked_beef at <9 64 0>") // nothing else to do, so it waits for that
	l.underWay[0].way = 3000
	l.wants(nextOf(l.plan("food")), "smelt at my furnace cooked_beef 3")
	for _, wait := range []int{0, 1500} {
		l = canCook(t, nil)
		l.seesMeat = false
		l.cooks(wait)
		l.underWay[0].way = 3000
		if got := nextOf(l.ask(plan.Question{Together: len(basicGoals)})); got == "" || strings.HasPrefix(got, "fetch") {
			t.Errorf("%q", got)
		}
	}
}

package skills

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// aloneBot is a bot in the simulated world whose planner has only the goals of the test.
type aloneBot struct {
	*game
	did []string
}

func startAlone(t *testing.T) *aloneBot {
	world := testworld.New(4, "stone")
	a := &aloneBot{game: start(t, world, ground(world, 2, 2))}
	Living(a.Bot)
	a.gameTime(1000)
	livingOf(a.Bot).planner = plan.New[facts](func(string, int, bool) bot.Order { return bot.Order{} })
	return a
}

func (a *aloneBot) gameTime(ticks int) { a.Apply(protocol.SetTime{GameTime: int64(ticks)}) }

// goal that needs one step. Run returns why it does not work, or an empty reason.
func (a *aloneBot) goal(name string, isReached func() bool, run func() routine.Reason) {
	planner := livingOf(a.Bot).planner
	planner.Goal(name, func(f facts) []plan.Way {
		if isReached() {
			return []plan.Way{{}}
		}
		return []plan.Way{{simpleStep("do "+name, 10, func(j *bot.Job) {
			a.did = append(a.did, name)
			j.Tick()
			if reason := run(); reason != "" {
				routine.Fail(reason, "it does not work")
			}
		})}}
	})
}

func (a *aloneBot) lives(ticks int) {
	if _, ok := a.Jobs.Command(); !ok {
		a.Obey("live")
	}
	for range ticks {
		a.Tick()
		time.Sleep(200 * time.Microsecond) // plans are made on another thread, in real time
	}
}

func TestDoesItsGoalsOneAfterAnother(t *testing.T) {
	a := startAlone(t)
	reached := map[string]bool{}
	for _, name := range []string{"first", "second", "third"} {
		a.goal(name, func() bool { return reached[name] }, func() routine.Reason { reached[name] = true; return "" })
	}
	a.lives(300)
	if !slices.Equal(a.did, []string{"first", "second", "third"}) {
		t.Error(a.did)
	}
	if order, ok := a.Jobs.Command(); !ok || order.Skill != liveAlone {
		t.Error("it does not live any more")
	}
	reached["second"] = false // it has lost something
	a.did = nil
	a.lives(200)
	if !slices.Equal(a.did, []string{"second"}) {
		t.Error(a.did)
	}
}

// What does not work is tried again after 15 seconds, and more and more seldom. Meanwhile it does the rest.
func TestStepThatNeverWorks(t *testing.T) {
	a := startAlone(t)
	a.goal("broken", func() bool { return false }, func() routine.Reason { return routine.Refused })
	others := 0
	a.goal("other", func() bool { return false }, func() routine.Reason { others++; return "" })
	a.lives(refusedTicks * 8)
	tries := 0
	for _, name := range a.did {
		if name == "broken" {
			tries++
		}
	}
	if tries < 2 || tries > 4 || others < 30 {
		t.Error(tries, others)
	}
	l := livingOf(a.Bot)
	l.refuse(a.Bot, "far")
	l.refuse(a.Bot, "far")
	a.Body.Position.X += otherPlace + 1
	if l.refuse(a.Bot, "far"); l.refused["far"].ticks != refusedTicks {
		t.Error("in another place it is worth a new try", l.refused["far"])
	}
}

// It goes elsewhere for what it needs when the place is what is wrong, but not for a few more logs in its stock, and not
// away from what is under way.
func TestLooksElsewhere(t *testing.T) {
	step := plan.Step{Key: "get more logs", Elsewhere: true}
	for _, test := range []struct {
		name, goal string
		step       plan.Step
		reason     routine.Reason
		isUnderWay bool
		want       int
	}{
		{"needs it", "hut", step, routine.NotFound, false, 1}, {"no way", "hut", step, routine.NoPath, false, 1},
		{"another reason", "hut", step, routine.Refused, false, 0}, {"stock", "stock", step, routine.NotFound, false, 0},
		{"the same everywhere", "hut", plan.Step{Key: "get more logs"}, routine.NotFound, false, 0},
		{"has to stay", "hut", step, routine.NotFound, true, 0},
	} {
		a := startAlone(t)
		if test.isUnderWay {
			cell := ground(a.Grid, 5, 2)
			testworld.Put(a.Grid, cell, "furnace")
			a.hasStarted(cell, 600)
		}
		l := livingOf(a.Bot)
		a.Jobs.Give(bot.Order{Skill: "look", Run: func(j *bot.Job) {
			l.looksElsewhere(j, &plan.Plan{For: []string{test.goal}}, test.step, &routine.Failed{Reason: test.reason})
		}})
		for range 5 {
			a.Tick()
		}
		if got := l.searches[step.Key]; got != test.want {
			t.Errorf("%s: it has looked %d times", test.name, got)
		}
	}
}

func TestGoesOnToLiveAfterAnyNumberOfDeaths(t *testing.T) {
	if !Live().GoesOn {
		t.Error("it stops after three")
	}
}

// tools/evaluate/logs.py reads these lines.
func TestWritesWhatItDoesToTheLog(t *testing.T) {
	var log bytes.Buffer
	logbook.AddOutput(&log)
	a := startAlone(t)
	planner := livingOf(a.Bot).planner
	planner.Goal("wood", func(facts) []plan.Way {
		return []plan.Way{{plan.Step{Key: "get more nothing", Count: 6, Ticks: 9, Do: func(count int) bot.Order {
			return bot.Order{Run: func(j *bot.Job) { routine.Fail(routine.Refused, "no %d here", count) }}
		}}}}
	})
	a.lives(200)
	for _, wanted := range []string{`\[PLANNING\] plan: get more nothing 6; 9 ticks; 1 ways in`,
		`\[LIVING\] next: get more nothing 6, the first of 1 steps\n`, `\[LIVING\] get more nothing 6: no 6 here\n`} {
		if !regexp.MustCompile(wanted).MatchString(log.String()) {
			t.Errorf("no %s in %s", wanted, log.String())
		}
	}
}

// ---- what is under way

func (a *aloneBot) hasStarted(cell geom.Cell, ticks int) *started {
	s := &started{what: "iron_ingot", cell: cell, isThere: isFurnace, ready: a.GameTime + ticks,
		gives: []plan.Amount{{Item: "iron_ingot", Count: 3}, {Item: "furnace", Count: 1}},
		fetch: func(j *bot.Job, s *started) { a.did = append(a.did, "fetch"); underWayOf(a.Bot).forget(s) }}
	underWayOf(a.Bot).add(a.Bot, s)
	return s
}

// The server keeps only that running what is near somebody.
func TestNothingGoesOnWithoutTheBot(t *testing.T) {
	a := startAlone(t)
	cell := ground(a.Grid, 5, 2)
	testworld.Put(a.Grid, cell, "furnace")
	a.hasStarted(cell, 600)
	pass := func(ticks int) {
		for range ticks / 20 {
			a.gameTime(a.GameTime + 20)
			a.Tick()
		}
	}
	pass(200)
	if comes := arrivals(a.Bot); len(comes) != 1 || comes[0].wait+comes[0].way != 400 || !hasToStay(a.Bot) {
		t.Error(comes)
	}
	home := a.Body.Position
	a.Body.Position.X -= keepsRunning + 5
	pass(200)
	if s := underWayOf(a.Bot).all[0]; s.ready-a.GameTime != 400 || hasToStay(a.Bot) {
		t.Error("it went on", s.ready-a.GameTime)
	}
	a.Body.Position = home
	a.gameTime(a.GameTime + 5000) // the bot was not connected
	a.Tick()
	if s := underWayOf(a.Bot).all[0]; s.ready-a.GameTime != 400 {
		t.Error("it went on", s.ready-a.GameTime)
	}
	a.Grid.Change(cell, blocks.UnseenID) // the bot has forgotten what it has seen, and not what it has put there
	pass(20)
	if len(arrivals(a.Bot)) != 1 {
		t.Error("it does not count on a furnace that it does not see")
	}
	testworld.Put(a.Grid, cell, "air")
	pass(20)
	if len(arrivals(a.Bot)) > 0 {
		t.Error("it counts on a furnace that is gone")
	}
}

// It goes there when it is ready, and does something else before.
func TestFetchesItWhenItIsReady(t *testing.T) {
	a := startAlone(t)
	cell := ground(a.Grid, 5, 2)
	testworld.Put(a.Grid, cell, "furnace")
	planner := livingOf(a.Bot).planner
	planner.Source(nil, fetching)
	planner.Goal("iron", func(facts) []plan.Way { return []plan.Way{{plan.Tool("iron_ingot")}} })
	planner.Goal("other", func(facts) []plan.Way {
		return []plan.Way{{simpleStep("other", 10, func(j *bot.Job) { a.did = append(a.did, "other"); j.Wait(20) })}}
	})
	a.hasStarted(cell, 400)
	for range 30 {
		a.gameTime(a.GameTime + 20)
		a.lives(20)
	}
	at := slices.Index(a.did, "fetch")
	if at < 5 || at > 25 || slices.Contains(a.did[:at], "fetch") {
		t.Error(at, a.did)
	}
}

func TestChoosesWhatToSmeltAndWithWhat(t *testing.T) {
	for _, test := range []struct {
		has        []protocol.Stack
		result     string
		count      int
		item, fuel string
		most       int
	}{
		{[]protocol.Stack{things("raw_iron", 9), things("coal", 1), things("oak_planks", 9)}, "iron_ingot", 9, "raw_iron", "oak_planks", 9},
		{[]protocol.Stack{things("raw_iron", 9), things("coal", 2), things("oak_planks", 9)}, "iron_ingot", 9, "raw_iron", "coal", 9},
		{[]protocol.Stack{things("raw_iron", 9), things("coal", 1)}, "iron_ingot", 9, "raw_iron", "coal", 8},
		{[]protocol.Stack{things("raw_iron", 9)}, "iron_ingot", 9, "raw_iron", "", 0},
		{[]protocol.Stack{things("oak_log", 2), things("birch_log", 5), things("coal", 9)}, "charcoal", 4, "birch_log", "coal", 4},
		{[]protocol.Stack{things("coal", 9)}, "charcoal", 4, "", "", 0},
	} {
		a := startAlone(t)
		copy(a.Inventory.Slots[bot.MainSlot:], test.has)
		item, fuel, _, most := toSmelt(a.Inventory, smelted[test.result], test.count)
		if most != test.most || most > 0 && (item != test.item || fuel != test.fuel) {
			t.Error(test, item, fuel, most)
		}
	}
}

func TestFindsRoomForItsTable(t *testing.T) {
	a := startAlone(t)
	here := standsOn(a.Bot).cell
	cell, ok := roomForBlock(a.Bot)
	if !ok || cell.Distance(here) != 2 {
		t.Error(cell, here)
	}
	testworld.Fill(a.Grid, here.Offset(-4, 0, -4), here.Offset(4, 3, 4), "stone")
	testworld.Fill(a.Grid, here, here.Offset(0, 1, 0), "air")
	if cell, ok := roomForBlock(a.Bot); ok {
		t.Error("there is stone at", cell)
	}
}

func TestSaysWhatItLivesFor(t *testing.T) {
	names := strings.Join(newPlanner().Goals(), " ")
	if !strings.HasPrefix(names, "hut tools food bed fetch shelter stone tools") || !strings.HasSuffix(names,
		"chestplate leggings helmet boots more stock what comes new land") {
		t.Error(names)
	}
}

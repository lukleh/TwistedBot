package bot

import (
	"bufio"
	"compress/gzip"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// debugLines are the records of so many ticks.
func debugLines(t *testing.T, run func()) (lines []string) {
	t.Helper()
	name, err := logbook.OpenDebug(t.TempDir(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer logbook.CloseDebug()
	run()
	logbook.CloseDebug()
	file, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	unzipped, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	in := bufio.NewScanner(unzipped)
	in.Buffer(nil, 1<<24)
	for in.Scan() {
		lines = append(lines, in.Text())
	}
	return lines
}

func count(lines []string, wanted ...string) (n int) {
	for _, line := range lines {
		has := true
		for _, want := range wanted {
			has = has && strings.Contains(line, want)
		}
		if has {
			n++
		}
	}
	return n
}

// The third live case: it stands in one place, and the log says what it waits for.
func TestLogSaysWhatTheBotDoes(t *testing.T) {
	h := newHarness(t)
	h.Grid = testworld.Flat()
	h.Apply(protocol.PlayerPosition{Position: geom.Vec{X: 0.5, Y: 1, Z: 0.5}})
	lines := debugLines(t, func() {
		h.Jobs.Give(Order{Skill: "a", Title: "wait for rain", Run: func(j *Job) {
			defer j.Doing("look at the sky")()
			j.Wait(450)
			j.Bot.Inventory.Slots[MainSlot] = protocol.Stack{Item: protocol.ItemNamed("stick"), Count: 3}
			j.Wait(20)
		}})
		for range 500 {
			h.Tick()
		}
	})
	for what, c := range map[string]struct {
		least, most int
		wanted      []string
	}{
		"start":    {1, 1, []string{`"kind":"job"`, `"event":"start"`, `"title":"wait for rain"`}},
		"end":      {1, 1, []string{`"kind":"job"`, `"event":"end"`, `"title":"wait for rain"`}},
		"waiting":  {20, 30, []string{`"kind":"state"`, "look at the sky", `"waits":"450 ticks"`, "debug_test.go:"}},
		"items":    {1, 1, []string{`"kind":"items"`, "3 stick"}},
		"standing": {1, 1, []string{`"kind":"scene"`, `"why":"standing"`}},
	} {
		if n := count(lines, c.wanted...); n < c.least || n > c.most {
			t.Errorf("%s: %d in\n%s", what, n, strings.Join(lines, "\n"))
		}
	}
}

// A bot that dies every second must not fill the disk with the same picture.
func TestSceneOfTheSameThingComesOnce(t *testing.T) {
	h := newHarness(t)
	lines := debugLines(t, func() {
		for range 300 {
			h.Scene("stuck", "again")
			h.steps(1)
		}
	})
	if n := count(lines, `"kind":"scene"`); n != 1 {
		t.Error(n)
	}
}

// Something changes nearly each tick while it walks, and still everything has to come once in a second.
func TestWritesEverythingEachSecondWhileItWalks(t *testing.T) {
	h := newHarness(t)
	h.Grid = testworld.Flat()
	h.Apply(protocol.PlayerPosition{Position: geom.Vec{X: 0.5, Y: 1, Z: 0.5}})
	lines := debugLines(t, func() {
		for i := range 200 {
			h.Status.Food = i % 20
			h.Tick()
		}
	})
	if all, whole := count(lines, `"kind":"state"`), count(lines, `"kind":"state"`, `"worst_ms":`, `"near":[`); all < 190 || whole < 9 || whole > 11 {
		t.Error(all, whole)
	}
}

// Whatever begins has an end in the log, under the same name, also when something greater or the end of the bot stops it.
func TestLogSaysHowAlarmsEnd(t *testing.T) {
	h := newHarness(t)
	isDanger, isGreat := false, false
	h.Alarm("mobs", 1, func(*Bot) *Order {
		if !isDanger {
			return nil
		}
		order := h.work("defend", 5)
		return &order
	})
	h.Alarm("water", 2, func(*Bot) *Order {
		if !isGreat {
			return nil
		}
		isGreat = false
		order := h.work("swim", 5)
		return &order
	})
	lines := debugLines(t, func() {
		isDanger = true
		h.steps(1)
		isDanger = false
		h.steps(10) // it is done
		isDanger = true
		h.steps(2)
		isGreat = true
		h.steps(1) // a greater one
		isDanger = false
		h.steps(10)
		isDanger = true
		h.steps(2)
		h.Jobs.close("the bot has ended")
	})
	starts, ends := count(lines, `"event":"start"`, `"name":"mobs"`), count(lines, `"event":"end"`, `"name":"mobs"`, `"skill":"defend"`)
	if starts != 3 || ends != 3 || count(lines, `"result":"a greater danger: water"`) != 1 || count(lines, "the bot has ended") == 0 {
		t.Errorf("%d and %d in\n%s", starts, ends, strings.Join(lines, "\n"))
	}
}

// The second live case: it was dead, and nothing said of what.
func TestLogSaysWhoHurtTheBot(t *testing.T) {
	h := newHarness(t)
	h.Grid = testworld.Flat()
	h.Apply(protocol.PlayerPosition{Position: geom.Vec{X: 0.5, Y: 1, Z: 0.5}})
	lines := debugLines(t, func() {
		h.Apply(protocol.AddEntity{Entity: 60, Type: gamedata.EntityIDs["skeleton"], Position: geom.Vec{X: 6.5, Y: 1, Z: 0.5}})
		h.Apply(protocol.SetHealth{Health: 3, Food: 20})
		h.Apply(protocol.DamageEvent{Entity: h.ID, Kind: "arrow", Attacker: 60})
		h.Apply(protocol.SetHealth{Food: 20})
	})
	if count(lines, `"kind":"hurt"`, `"who":"the bot"`, `"how":"arrow"`, `"by":"skeleton 60 at`, `"known":true`) != 1 ||
		count(lines, `"kind":"scene"`, `"why":"death"`, "arrow by skeleton 60") != 1 {
		t.Error(strings.Join(lines, "\n"))
	}
}

func TestLogSaysWhatIsLeftOut(t *testing.T) {
	h := newHarness(t)
	lines := debugLines(t, func() {
		h.Scene("no way", "a wall", geom.Cell{X: 1})
		h.Scene("no way", "a wall", geom.Cell{X: 1})
		h.Scene("no way", "a fence", geom.Cell{X: 5})
	})
	if count(lines, `"kind":"scene"`) != 1 || count(lines, `"kind":"no_scene"`, "a wall", "at the same place") != 1 ||
		count(lines, `"kind":"no_scene"`, "a fence", "just now") != 1 {
		t.Error(strings.Join(lines, "\n"))
	}
}

// The third live case again: for how long it already does and waits, what for, and which tick was slow.
func TestLogSaysForHowLongItWaits(t *testing.T) {
	h := withServer(t)
	h.joins(geom.Vec{X: 8.5, Y: float64(height()), Z: 8.5}, func(func(x, y, z int, block string)) {})
	lines := debugLines(t, func() {
		h.Jobs.Give(Order{Skill: "a", Title: "look", Run: func(j *Job) {
			defer j.Doing("look at the sky")()
			j.WaitAfter(50, "no rain")
			time.Sleep(2 * slowTick)
			j.Bot.LookAround(j)
		}})
		for range 60 {
			h.Tick()
			time.Sleep(time.Millisecond) // the look is on another thread
		}
	})
	if count(lines, `"waits":"50 ticks, after: no rain"`, `"waited":`, `"doing_for":`) == 0 || count(lines, `looks around, the next one`) == 0 ||
		count(lines, `"kind":"slow"`, `"part":"job"`) == 0 || count(lines, `"worst_tick":`) == 0 {
		t.Error(strings.Join(lines, "\n"))
	}
}

// A bug in what only watches must not end the bot.
func TestABugInTheLogIsNoEnd(t *testing.T) {
	h := newHarness(t)
	h.Grid = testworld.Flat()
	debugLines(t, func() {
		jobs := h.Jobs
		h.Jobs = nil
		h.describe(time.Millisecond)
		h.Jobs = jobs
	})
	if !h.debugging.isBroken {
		t.Error("it says nothing of the bug")
	}
}

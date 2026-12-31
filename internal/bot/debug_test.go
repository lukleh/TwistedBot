package bot

import (
	"bufio"
	"compress/gzip"
	"os"
	"strings"
	"testing"
	"time"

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

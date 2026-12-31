package skills

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// What the debug log has to answer, see cmd/debuglog.

type entry struct {
	Kind, Event, Type, Name, Step, Why, Was, Now, Result, With, Doing, Waits, Code, Outcome string
	Mobs                                                                                    []any
	Refused                                                                                 []any
	Palette                                                                                 []string
	Next                                                                                    string
	Steps, Ways                                                                             []any
	Goal_places                                                                             []struct{ Why, Below string }
}

func openLog(t testing.TB) (entries func() []entry) {
	name, err := logbook.OpenDebug(t.TempDir(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(logbook.CloseDebug)
	return func() (out []entry) {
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
			var e entry
			if err := json.Unmarshal(in.Bytes(), &e); err != nil {
				t.Fatalf("%v: %s", err, in.Text())
			}
			out = append(out, e)
		}
		return out
	}
}

func ofKind(entries []entry, kind string) []entry {
	return slices.DeleteFunc(slices.Clone(entries), func(e entry) bool { return e.Kind != kind })
}

// whyOf the mob with the number, and whether it counts as a danger.
func (e entry) whyOf(id float64) (why string, isDanger bool) {
	for _, m := range e.Mobs {
		if m := m.(map[string]any); m["id"] == id {
			return m["why"].(string), m["danger"].(bool)
		}
	}
	return "", false
}

func TestLogSaysWhoIsADangerAndWhy(t *testing.T) {
	entries := openLog(t)
	f := newField(t)
	testworld.Fill(f.Grid, cellAt(-4, 1, -3), cellAt(-4, 4, 3), "stone")
	f.mob(20, "skeleton", 8.5, 0.5)
	f.mob(21, "zombie", -5.5, 0.5) // behind the wall
	f.mob(22, "cow", 3.5, 3.5)
	f.Status.Health = 8 // too little for a fight without a weapon
	f.run(5)
	f.Apply(protocol.RemoveEntities{Entities: []int{20}})
	f.run(5)
	all := entries()
	fights := ofKind(all, "fight")
	if len(fights) < 5 {
		t.Fatal(len(fights))
	}
	first, last := fights[0], fights[len(fights)-1]
	if why, isDanger := first.whyOf(20); !isDanger || why != "it is near and sees the bot" {
		t.Error(why, isDanger)
	}
	if why, isDanger := first.whyOf(21); isDanger || why != "something stands between it and the bot" {
		t.Error(why, isDanger)
	}
	if why, _ := first.whyOf(22); why != "" {
		t.Error("a cow:", why)
	}
	if !strings.HasPrefix(first.Step, "run") || last.Step != "ends: nobody counts as a danger any more" {
		t.Error(first.Step, last.Step)
	}
	if why, isDanger := last.whyOf(21); isDanger || why == "" {
		t.Error("at the end:", why)
	}
	alarms := slices.DeleteFunc(ofKind(all, "job"), func(e entry) bool { return e.Type != "alarm" })
	if len(alarms) != 2 || alarms[0].Event != "start" || alarms[1].Event != "end" {
		t.Error(alarms)
	}
}

// The mobs in the log are those that decide: whoever counts is one of the threats.
func TestJudgesAsTheThreats(t *testing.T) {
	for _, name := range []string{"zombie", "skeleton", "creeper", "spider", "enderman", "cow", "polar_bear"} {
		for _, distance := range []float64{2, 5.5, 6.5, 9, 14, 20} {
			f := newField(t)
			e := f.mob(20, name, 0.5+distance, 0.5)
			_, isDanger, why := judge(f.Bot, e, 0, nil)
			if isDanger != f.isDangerous(name) || isDanger && why == "" {
				t.Error(name, distance, isDanger, why)
			}
		}
	}
}

func TestLogSaysWhyThereIsNoWay(t *testing.T) {
	entries := openLog(t)
	world := testworld.Flat()
	testworld.Fill(world, cellAt(3, 0, -1), cellAt(5, 0, 1), "air") // the goal has nothing below it
	g := start(t, world, cellAt(0, 1, 0))
	g.ends(trip(cellAt(4, 1, 0)), 200)
	all := entries()
	var noWay []entry
	for _, e := range ofKind(all, "search") {
		if e.Outcome == "no way" {
			noWay = append(noWay, e)
		}
	}
	if len(noWay) == 0 || len(noWay[0].Goal_places) != 1 || noWay[0].Goal_places[0].Why != "nothing to stand on" || len(noWay[0].Refused) == 0 {
		t.Fatalf("%+v", noWay)
	}
	if looks := ofKind(all, "look"); len(looks) == 0 || !strings.Contains(looks[0].Why, "has been seen") {
		t.Error(looks)
	}
	scenes := ofKind(all, "scene")
	if len(scenes) != 1 || scenes[0].Why != "no way" || !slices.Contains(scenes[0].Palette, "stone") {
		t.Errorf("%+v", scenes)
	}
}

func TestLogSaysWhatItDugAndWhatItWaitsFor(t *testing.T) {
	entries := openLog(t)
	q := openQuarry(t, meadow(), geom.Cell{Y: 1}, "wooden_pickaxe")
	q.wants(q.gets("dirt", 2, 2000), "")
	all := entries()
	digs := ofKind(all, "dig")
	if len(digs) < 2 || !strings.HasPrefix(digs[0].Was, "grass_block") || digs[0].Now != "air" || digs[0].Result != "done" {
		t.Errorf("%+v", digs)
	}
	isDigging := func(e entry) bool {
		return strings.Contains(e.Doing, "dig grass_block at") && strings.Contains(e.Code, "digAt digging.go:")
	}
	waits := func(e entry) bool { return e.Waits == "5 ticks" }
	if states := ofKind(all, "state"); !slices.ContainsFunc(states, isDigging) || !slices.ContainsFunc(states, waits) {
		t.Errorf("%+v", states)
	}
}

// What a tick costs in a fight, without the debug log and with it. Most of it is the fight itself.
func BenchmarkFight(b *testing.B) {
	for _, isDebugging := range []bool{false, true} {
		name := "without log"
		if isDebugging {
			name = "with log"
		}
		b.Run(name, func(b *testing.B) {
			f := benchField(b, isDebugging)
			skeleton, zombie := f.mob(20, "skeleton", 8.5, 0.5), f.mob(21, "zombie", -4.5, 0.5)
			for b.Loop() { // they come after it, so it never ends
				at := f.Body.Position
				f.put(skeleton, at.Offset(5, 0, 0))
				f.put(zombie, at.Offset(-4, 0, 3))
				f.Tick()
			}
		})
	}
}

func BenchmarkNothingToDo(b *testing.B) {
	for _, isDebugging := range []bool{false, true} {
		name := "without log"
		if isDebugging {
			name = "with log"
		}
		b.Run(name, func(b *testing.B) {
			f := benchField(b, isDebugging)
			for b.Loop() {
				f.Tick()
			}
		})
	}
}

func benchField(b *testing.B, isDebugging bool) *field {
	if isDebugging {
		openLog(b)
	}
	return newField(&testing.T{})
}

// Why it does that first: the steps with their prices, the ways it has compared, and what is put off.
func TestLogSaysWhyThePlanIsAsItIs(t *testing.T) {
	entries := openLog(t)
	l := newLife(t, itemCounts{"oak_log": 3})
	l.refused["get logs"] = true
	question := plan.Question{Goals: []string{"tools"}, Together: 99, Refused: l.refused}
	made := l.ask(question)
	describePlan(made, question, time.Millisecond)
	plans := ofKind(entries(), "plan")
	if len(plans) != 1 || plans[0].Next != nextOf(made) || len(plans[0].Steps) != len(made.Steps()) || len(plans[0].Ways) == 0 ||
		len(plans[0].Refused) != 1 || plans[0].Refused[0] != "get logs" {
		t.Errorf("%+v\n%v", plans, made)
	}
}

// Who writes down what the bot does must not change it.
func TestTheSameWithAndWithoutALog(t *testing.T) {
	run := func(t *testing.T) (way []geom.Vec) {
		f := newField(t)
		testworld.Fill(f.Grid, cellAt(-4, 1, -3), cellAt(-4, 4, 3), "stone")
		skeleton, zombie := f.mob(20, "skeleton", 8.5, 0.5), f.mob(21, "zombie", -6.5, 0.5)
		for i := range 400 {
			if i == 100 {
				f.Status.Health = 8
			}
			f.chase(1, skeleton, zombie)
			way = append(way, f.Body.Position)
		}
		return way
	}
	without := run(t)
	openLog(t)
	with := run(t)
	for i := range without {
		if without[i] != with[i] {
			t.Fatalf("other than without the log from tick %d: %v and %v", i, without[i], with[i])
		}
	}
	if without[399] == without[0] {
		t.Error("it has not moved")
	}
}

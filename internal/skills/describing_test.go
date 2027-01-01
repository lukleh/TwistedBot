package skills

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// What the debug log has to answer, see cmd/debuglog.

type entry struct {
	Kind, Event, Type, Name, Step, Why, Chance, Was, Now, Result, With, Doing, Waits, Code, Outcome string
	Mobs                                                                                            []any
	Refused                                                                                         []any
	Palette                                                                                         []string
	Next                                                                                            string
	Steps, Ways                                                                                     []any
	Decides, What, Aside, Dropped                                                                   string
	Left_out                                                                                        []refusedInLog
	Goal_places                                                                                     []struct{ Why, Below string }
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

type refusedInLog struct {
	Why, Block string
}

// refusals of the log as texts.
func (e entry) refusals() (out []string) {
	for _, r := range e.Refused {
		if m, ok := r.(map[string]any); ok {
			out = append(out, fmt.Sprint(m["why"], ", ", m["block"], " at ", m["at"]))
		}
	}
	return out
}

// The first live case: why the bot does not dig there. Each rule with the block because of which.
func TestSaysWhyItMustNotDig(t *testing.T) {
	step := digStep{cellAt(0, 1, 0), cellAt(1, 0, 0)}
	for _, c := range []struct {
		block, want string
		at          geom.Cell
	}{
		{"stone", "", geom.Cell{}},
		{"water", "this would flow in", cellAt(2, 0, 0)},
		{"oak_planks", "this is beside it and not from nature", cellAt(2, 0, 0)},
		{"oak_planks", "the bot does not dig this away, or has no tool for it", cellAt(1, 0, 0)},
		{"gravel", "the floor could fall", cellAt(1, -1, 0)},
		{"oak_slab", "this is no whole block to stand on", cellAt(1, -1, 0)},
		{"snow[layers=5]", "there would be no step back: too high to jump", cellAt(0, 1, 0)},
	} {
		world := meadow()
		if c.want != "" {
			testworld.Put(world, c.at, c.block)
		}
		q := openQuarry(t, world, cellAt(0, 1, 0), "wooden_pickaxe")
		_, no := soilOf(q.Bot, &world.View, "cobblestone").toDig(step)
		if no.String() != c.want || no.at != c.at {
			t.Errorf("%s at %v: %q because of %v", c.block, c.at, no, no.at)
		}
	}
}

func TestLogSaysWhyItDoesNotDig(t *testing.T) {
	entries := openLog(t)
	world := meadow()
	for _, side := range sidesOfCell { // whatever it digs would let that in
		testworld.Put(world, side.Offset(0, -1, 0), "water")
		testworld.Put(world, side, "oak_planks")
	}
	q := openQuarry(t, world, cellAt(0, 1, 0), "wooden_pickaxe")
	q.gets("cobblestone", 1, 5000)
	all := entries()
	if grounds := ofKind(all, "ground"); len(grounds) == 0 || grounds[0].Decides == "" {
		t.Errorf("%+v", grounds)
	}
	plans := ofKind(all, "dig_plan")
	if len(plans) == 0 || plans[0].What != "stairs down" || !strings.Contains(fmt.Sprint(plans[0].Steps), "below:") || !slices.ContainsFunc(plans, func(e entry) bool {
		return slices.ContainsFunc(e.refusals(), func(text string) bool { return strings.Contains(text, "oak_planks at") })
	}) {
		t.Errorf("%+v", plans)
	}
}

// A block that the bot sees and could dig, but leaves where it is.
func TestLogSaysWhyItLeavesABlock(t *testing.T) {
	entries := openLog(t)
	world := meadow()
	testworld.Put(world, cellAt(2, 1, 0), "coal_ore")
	testworld.Put(world, cellAt(2, 1, 1), "crafting_table")
	q := openQuarry(t, world, cellAt(0, 1, 0), "wooden_pickaxe")
	q.gets("coal", 1, 20000)
	for _, e := range ofKind(entries(), "ground") {
		for _, left := range e.Left_out {
			if left.Why == "this is beside it and not from nature" && strings.HasPrefix(left.Block, "crafting_table") {
				return
			}
		}
	}
	t.Error("no word of the ore beside the table")
}

func TestLogSaysWhyThereIsNoWayThroughTheWalls(t *testing.T) {
	entries := openLog(t)
	world := testworld.Flat()
	testworld.Fill(world, cellAt(-2, 0, -2), cellAt(2, 4, 2), "obsidian")
	testworld.Fill(world, cellAt(0, 1, 0), cellAt(0, 2, 0), "air")
	b := newField(t).Bot
	if way := wayThroughWalls(t.Context(), &world.View, cellAt(0, 1, 0), diggableWalls(b)); way != nil {
		t.Error(way)
	}
	trade := tradeOf(b)
	d := digger{layer: layerOf(b, trade), isAlone: true, notes: newDigNotes()}
	query := path.Query{Start: cellAt(0, 1, 0), Out: mostPocket, Hands: d.hands(b, trade)}
	if found := d.wayOut(t.Context(), world.Freeze(), query); found.Outcome != path.GaveUp || found.Pocket != 1 {
		t.Error(found.Outcome, found.Pocket)
	}
	plans := ofKind(entries(), "dig_plan")
	if len(plans) != 2 {
		t.Fatalf("%+v", plans)
	}
	for _, p := range plans {
		if p.Result != "none" || !slices.ContainsFunc(p.refusals(), func(text string) bool {
			return strings.Contains(text, "obsidian at [1 1 0]") || strings.Contains(text, "obsidian at [1 2 0]")
		}) {
			t.Errorf("%+v", p)
		}
	}
}

// Between two fights the log says who is there and why he does not count, or a fight that begins and ends all the time
// cannot be explained.
func TestLogSaysWhyItDoesNotFight(t *testing.T) {
	entries := openLog(t)
	f := newField(t)
	testworld.Fill(f.Grid, cellAt(-4, 1, -3), cellAt(-4, 4, 3), "stone")
	f.mob(21, "zombie", -5.5, 0.5)
	f.run(50)
	all := entries()
	watches := ofKind(all, "watch")
	if len(ofKind(all, "fight")) != 0 || len(watches) < 2 || len(watches) > 5 { // once a second, not in each tick
		t.Fatalf("%d of %+v", len(watches), all)
	}
	if why, isDanger := watches[0].whyOf(21); isDanger || why != "something stands between it and the bot" {
		t.Error(why, isDanger)
	}
}

func TestLogSaysWhomItHits(t *testing.T) {
	entries := openLog(t)
	f := newField(t)
	f.mob(20, "zombie", 2, 0.5)
	f.run(40)
	if blows := ofKind(entries(), "blow"); len(blows) == 0 || blows[0].Name != "zombie" || blows[0].With == "" {
		t.Errorf("%+v", blows)
	}
}

// It runs, and then its way is closed.
func TestLogSaysWhyItLeavesItsWay(t *testing.T) {
	view := &testworld.Flat().View
	from, to := cellAt(0, 1, 0), cellAt(1, 1, 0)
	r := runner{way: []geom.Cell{from, to, cellAt(2, 1, 0)}, next: 1}
	body := newField(t).Body
	if why := r.whyNot(view, &body); !strings.Contains(why, "too far") {
		t.Error(why)
	}
	r.ticks = mostStepTicks
	if why := r.whyNot(view, &body); !strings.Contains(why, "does not get from <0 1 0> to <1 1 0> in") {
		t.Error(why)
	}
	world := testworld.Flat()
	testworld.Fill(world, to, to.Offset(0, 1, 0), "stone")
	if why := r.whyNot(&world.View, &body); why != "no step from <0 1 0> to <1 1 0> any more: no room for the body" {
		t.Error(why)
	}
}

// A click that the server answers has not always done something.
func TestLogSaysWhatAClickHasDone(t *testing.T) {
	entries := openLog(t)
	world := testworld.Flat()
	from := ground(world, 5, 2)
	testworld.Fill(world, from.Offset(-40, 0, 3), from.Offset(40, 3, 3), "stone")
	testworld.Put(world, from.Offset(0, 0, 3), door)
	testworld.Put(world, from.Offset(0, 1, 3), strings.Replace(door, "lower", "upper", 1))
	g := start(t, world, from)
	g.ends(trip(from.Offset(0, 0, 6)), 400)
	g.ends(bot.Order{Skill: "a", Title: "a", Run: func(j *bot.Job) { click(j, onBlock(from.Offset(0, -1, 7)), false) }}, 100)
	g.Game = protocol.NewGame(func(string, []byte) {}, func(protocol.Event, error) {}) // it says nothing any more
	g.ends(bot.Order{Skill: "a", Title: "a", Run: func(j *bot.Job) { click(j, onBlock(from.Offset(0, -1, 7)), false) }}, 300)
	var results []string
	for _, e := range ofKind(entries(), "click") {
		results = append(results, e.Result)
	}
	want := []string{"the block has changed", "the block has changed", "nothing has changed at the block", "no answer"}
	if !slices.Equal(results, want) {
		t.Error(results)
	}
}

// The third live case: it stands at a furnace, and the log says what is in it.
func TestLogSaysWhatTheFurnaceDoes(t *testing.T) {
	entries := openLog(t)
	world := testworld.Flat()
	g := start(t, world, ground(world, 2, 2))
	slots := make([]protocol.Stack, 39)
	slots[inputSlot], slots[fuelSlot], slots[resultSlot] = things("sand", 5), things("coal", 1), things("glass", 1)
	g.Apply(protocol.OpenScreen{Window: 1, Menu: "furnace"}, protocol.ContainerSetContent{Window: 1, Slots: slots},
		protocol.ContainerSetData{Window: 1, Index: burning, Value: 900}, protocol.ContainerSetData{Window: 1, Index: cooked, Value: 90},
		protocol.ContainerSetData{Window: 1, Index: toCook, Value: 200})
	g.Jobs.Give(bot.Order{Skill: "smelt", Title: "smelt", Run: func(j *bot.Job) {
		(&window{j, j.Bot.Inventory.Window, "the furnace", true}).smelt("sand", 6, "coal")
	}})
	for range 30 {
		g.Tick()
	}
	want := "1 of 6 results from sand at the furnace; in it 5x sand, fuel 1x coal, results 1x glass, it burns, the next one is done to 40%"
	if !slices.ContainsFunc(ofKind(entries(), "state"), func(e entry) bool { return strings.HasPrefix(e.Waits, want) }) {
		t.Error("nothing of the furnace")
	}
}

package main

import (
	"bytes"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

const killedFolder = "DEBUGLOG_TEST_FOLDER"

// TestMain is also the bot that TestKilledBot kills.
func TestMain(m *testing.M) {
	if folder := os.Getenv(killedFolder); folder != "" {
		name, err := logbook.OpenDebug(folder, time.Now())
		if err != nil {
			panic(err)
		}
		fmt.Println(name)
		for tick := range 10000 {
			logbook.SetTick(tick)
			logbook.Debug("state").Text("doing", fmt.Sprint("something ", tick*7919)).End()
			time.Sleep(5 * time.Millisecond)
		}
		return
	}
	os.Exit(m.Run())
}

// A bot that is killed with -9 has written nothing at the end, and loses no more than two seconds.
func TestKilledBot(t *testing.T) {
	command := exec.Command(os.Args[0])
	command.Env = append(os.Environ(), killedFolder+"="+t.TempDir())
	var said bytes.Buffer
	command.Stdout = &said
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3500 * time.Millisecond)
	command.Process.Kill()
	killed := time.Now()
	command.Wait()
	name := strings.TrimSpace(said.String())
	count, last := 0, (*record)(nil)
	if err := readAll([]string{name}, func(r *record) bool { count, last = count+1, r; return true }); err != nil {
		t.Fatal(err)
	}
	at, _ := time.ParseInLocation(timeFormat, last.text("t"), time.Local)
	if lost := killed.Sub(at); lost > 2*time.Second || count < 100 {
		t.Errorf("%d records, the last %v is lost", count, lost)
	}
}

// aRun is the log of a bot that has not found a way through a wall.
func aRun(t *testing.T) (file string) {
	t.Helper()
	file, err := logbook.OpenDebug(t.TempDir(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer logbook.CloseDebug()
	world := testworld.Flat()
	testworld.Fill(world, geom.Cell{X: 2, Y: 1, Z: -32}, geom.Cell{X: 2, Y: 5, Z: 31}, "oak_planks")
	testworld.Put(world, geom.Cell{X: 1, Y: 1, Z: 2}, "oak_stairs[facing=west,half=bottom,shape=straight]")
	b := bot.New("Boss")
	b.Apply(protocol.Login{Entity: 1, Dimension: protocol.Dimension{Name: "overworld", MinY: -64}})
	b.Grid = world
	b.Apply(protocol.PlayerPosition{Position: geom.Vec{X: 0.5, Y: 1, Z: 0.5}})
	goal := geom.Cell{X: 4, Y: 1}
	b.Jobs.Give(bot.Order{Skill: "go", Title: "go through the wall", Run: func(j *bot.Job) {
		defer j.Doing("search a way to %v", goal)()
		path.Find(t.Context(), &world.View, path.Query{Start: geom.Cell{Y: 1}, Goals: []geom.Cell{goal}, For: "a test"})
		j.Bot.Scene("no way", "a wall", goal)
		j.Wait(100)
	}})
	for range 60 {
		b.Tick()
	}
	return file
}

func output(t *testing.T, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	if err := run(args, &out); err != nil {
		t.Fatal(args, err)
	}
	return out.String()
}

func wantsIn(t *testing.T, text string, wanted ...string) {
	t.Helper()
	for _, want := range wanted {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
}

func TestShow(t *testing.T) {
	file := aRun(t)
	text := output(t, "show", "-kind", "job,search", file)
	wantsIn(t, text, `title="go through the wall"`, `for="a test"`, `outcome="no way"`)
	if strings.Contains(text, " state ") {
		t.Error("shows also other kinds")
	}
	if text := output(t, "show", "-ticks", "30-40", "-json", file); !strings.HasPrefix(text, `{"t":"`) || strings.Contains(text, `"tick":41,`) ||
		!strings.Contains(text, `"tick":40,`) {
		t.Error(text)
	}
	if text := output(t, "show", "-from", "2000-01-01 00:00:00", "-to", "2000-01-02 00:00:00", file); text != "" {
		t.Error(text)
	}
}

func TestExplain(t *testing.T) {
	file := aRun(t)
	text := output(t, "explain", "-at", time.Now().Format("15:04:05"), file)
	wantsIn(t, text, "order starts: go go through the wall", "search (a test) from <0 1 0> to <4 1 0>", "no way",
		"goal [4 1 0]: allowed; at the head air, at the feet air, below stone", "waits for: 100 ticks", "scene: no way, a wall")
	if err := run([]string{"explain", "-at", "2100-01-01 00:00:00", file}, &bytes.Buffer{}); err == nil {
		t.Error("explains what is not in the log")
	}
}

func TestScene(t *testing.T) {
	file := aRun(t)
	wantsIn(t, output(t, "scenes", file), "  1  ", "no way at <0 1 0>: a wall")
	text := output(t, "scene", "-number", "1", file)
	wantsIn(t, text, "goal X at <4 1 0>", " y 1\n", "........@.a.X........", "y 9 is all .", " oak_planks", "oak_stairs[facing=west,half=bottom,shape=straight,waterlogged=false]")
}

// The world of the test is the one of the scene, so the search has the same answer there.
func TestSceneBecomesATest(t *testing.T) {
	file := aRun(t)
	text := output(t, "test", "-number", "1", file)
	if _, err := parser.ParseFile(token.NewFileSet(), "scene_test.go", text, 0); err != nil {
		t.Fatal(err)
	}
	wantsIn(t, text, "testworld.Scene(geom.Cell{X: -8, Y: -7, Z: -8}", "start := geom.Cell{X: 0, Y: 1, Z: 0}", "goals := []geom.Cell{geom.Cell{X: 4, Y: 1, Z: 0}}",
		filepath.Base(file))
	s, err := findScene(settings{number: 1, files: []string{file}})
	if err != nil {
		t.Fatal(err)
	}
	b := &s.boxes[0]
	blocks := s.blocks(b, false)
	names, drawn := map[rune]string{}, []string{}
	letters := s.lettersFor(blocks)
	for name, letter := range letters {
		if letter != '.' && letter != '?' {
			names[letter] = name
		}
	}
	for y := b.Low[1]; y <= b.High[1]; y++ {
		drawn = append(drawn, strings.Join(layer(b, y, func(c geom.Cell) rune { return letters[blocks[c]] }), "\n"))
	}
	world := testworld.Scene(b.low(), names, drawn...)
	for c, name := range blocks {
		if got := world.At(c).String(); got != name {
			t.Fatalf("%s at %v instead of %s", got, c, name)
		}
	}
	for start, want := range map[geom.Cell]path.Outcome{{Y: 1}: path.NoWay, {X: 3, Y: 1}: path.Found} {
		if got := path.Find(t.Context(), &world.View, path.Query{Start: start, Goals: s.places}).Outcome; got != want {
			t.Error(start, got)
		}
	}
}

func TestTimesOfTheClock(t *testing.T) {
	begin := time.Date(2026, 12, 31, 23, 50, 0, 0, time.UTC)
	for text, want := range map[string]string{"23:55": "2026-12-31T23:55:00.000", "00:10:05": "2027-01-01T00:10:05.000",
		"2026-12-31 20:00:00": "2026-12-31T20:00:00.000"} {
		var m moment
		if err := m.Set(text); err != nil {
			t.Fatal(err)
		}
		if got := m.after(begin).Format(timeFormat); got != want {
			t.Errorf("%s: %s", text, got)
		}
	}
	if (&moment{}).Set("yesterday") == nil {
		t.Error("yesterday is no time")
	}
}

// written is a log with these lines, each with its second and the rest of the fields.
func written(t *testing.T, lines ...string) (file string) {
	t.Helper()
	file = filepath.Join(t.TempDir(), "log.jsonl")
	var text strings.Builder
	for _, line := range lines {
		second, rest, _ := strings.Cut(line, " ")
		fmt.Fprintf(&text, `{"t":"2026-12-31T10:00:%s.000","tick":%s,"kind":%s}`+"\n", second, strings.TrimLeft(second, "0"), rest)
	}
	if err := os.WriteFile(file, []byte(text.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// Scenes are written on another thread, and lost lines when there is room again. They must not end what is shown.
func TestReadsOnAfterALaterLine(t *testing.T) {
	file := written(t, `10 "text","from":"A","text":"one"`, `17 "text","from":"A","text":"too late"`,
		`11 "lost","count":7,"until":"2026-12-31T10:00:16.500","until_tick":16`, `12 "text","from":"A","text":"two"`, `40 "text","from":"A","text":"far"`)
	for _, text := range []string{output(t, "show", "-from", "10:00:10", "-to", "10:00:13", file), output(t, "explain", "-at", "10:00:11", "-around", "2s", file)} {
		wantsIn(t, text, "one", "two", "7")
		if strings.Contains(text, "too late") || strings.Contains(text, "far") {
			t.Error(text)
		}
	}
	wantsIn(t, output(t, "explain", "-at", "10:00:11", file), "7 lines of the log are lost from here until 10:00:16.500, tick 16")
}

func TestExplainsAPlanOfNothing(t *testing.T) {
	file := written(t, `10 "plan","for":[],"steps":[],"no_way":["get iron_ingot"]`)
	text := output(t, "explain", "-at", "10:00:10", file)
	wantsIn(t, text, "plan: no steps; knows no way to get iron_ingot")
}

// What the log has of the three live cases, in words.
func TestExplainsWhatIsNew(t *testing.T) {
	file := written(t,
		`10 "ground","for":["coal_ore"],"start":[0,1,0],"decides":"dig stairs","wanted_count":2,"reached":9,"left_out":[{"cell":[2,1,0],"why":"this would flow in","at":[3,1,0],"block":"water"}],"left_out_count":2`,
		`10 "dig_plan","what":"stairs down","start":[0,1,0],"result":"none","looked":4,"steps":[{"from":[0,1,0],"to":[1,1,0],"below":"unseen"}],"refused":[{"from":[0,1,0],"to":[1,0,0],"why":"the floor hurts","at":[1,-1,0],"block":"magma_block"}],"refused_count":1`,
		`11 "watch","mobs":[{"id":7,"name":"zombie","distance":5.5,"health":12,"seen":false,"danger":false,"why":"a wall"}]`,
		`11 "hurt","who":"the bot","how":"arrow","by":"skeleton 9","health":3`,
		`11 "blow","id":7,"name":"zombie","distance":2.1,"with":"1x stick","blow_ago":12`,
		`12 "fight","what":"defend","step":"run","can_win":false,"chance":"no weapon","aside":"it does not get on along the way","dropped":"no step","mobs":[]`,
		`12 "slow","ms":31,"parts":[{"part":"job","ms":30.5}],"collected":true`,
		`12 "click","cell":[1,1,1],"was":"oak_door","now":"oak_door","before":[0,1,1],"before_was":"air","before_now":"air","result":"no answer","ticks":40`,
		`12 "no_scene","why":"no way","detail":"a wall","because":"there was one just now","see_tick":9`,
		`13 "state","at":[0.5,1,0.5],"doing":"stand","doing_for":600,"waits":"the morning","waited":590,"waits_most":0,"hidden":["creeper 9.0"]`)
	wantsIn(t, output(t, "explain", "-at", "10:00:11", file), "looks from <0 1 0> for coal_ore in the ground: dig stairs",
		"not [2 1 0]: this would flow in, water at [3 1 0]", "and 1 more", "stairs down: none, 4 places looked at", "steps to [1 1 0] on unseen",
		"not from [0 1 0] to [1 0 0]: the floor hurts, magma_block at [1 -1 0]",
		"zombie 7, 5.5 blocks, not in sight, health 12: does not count, a wall", "the bot is hurt: arrow by skeleton 9, health 3 before",
		"hits zombie 7, 2.1 blocks away, with 1x stick", "cannot win, no weapon", "not along its way: it does not get on along the way",
		"does not follow its way any more: no step", "the tick took 31.0 ms: job 30.5, the garbage collection has run",
		"no answer after 40 ticks", "no scene of: no way, a wall; there was one just now, in tick 9", "doing: stand, for 30.0 s",
		"waits for: the morning, for 590 ticks already", "does not know of: creeper 9.0")
}

// The test asks as the bot did: here a step that it must not take, because it has failed there before.
func TestSceneKeepsTheQuestion(t *testing.T) {
	file, err := logbook.OpenDebug(t.TempDir(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer logbook.CloseDebug()
	world := testworld.Flat()
	testworld.Fill(world, geom.Cell{X: 1, Y: 1, Z: -32}, geom.Cell{X: 1, Y: 3, Z: 31}, "stone")
	testworld.Fill(world, geom.Cell{X: 1, Y: 1}, geom.Cell{X: 1, Y: 2}, "air") // the only way through
	b := bot.New("Boss")
	b.Grid = world
	b.Body.Position = geom.Vec{X: 0.5, Y: 1, Z: 0.5}
	start, goal := geom.Cell{Y: 1}, geom.Cell{X: 3, Y: 1}
	path.Find(t.Context(), &world.View, path.Query{Start: start, Goals: []geom.Cell{goal}, Return: path.ByEachStep,
		Avoid: []path.Step{{From: start, To: geom.Cell{X: 1, Y: 1}}}, MaxCells: 900})
	b.Scene("no way", "a gap", goal)
	b.Ticks += 100
	b.Scene("stuck", "in the open")
	logbook.CloseDebug()

	text := output(t, "test", "-number", "1", file)
	wantsIn(t, text, "Return: path.ByEachStep, MaxCells: 900, Avoid: []path.Step{{From: geom.Cell{X: 0, Y: 1, Z: 0}, To: geom.Cell{X: 1, Y: 1, Z: 0}}}")
	if strings.Contains(text, "It passes") {
		t.Error(text)
	}
	wantsIn(t, output(t, "test", "-number", "2", file), "// It passes: there is a way here")
}

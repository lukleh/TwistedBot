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

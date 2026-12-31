package logbook

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lukleh/TwistedBot/internal/geom"
)

var noon = time.Date(2026, 12, 31, 12, 0, 0, 0, time.Local)

func openHere(t *testing.T) (name string) {
	t.Helper()
	name, err := OpenDebug(t.TempDir(), noon)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(CloseDebug)
	return name
}

// linesOf the file without the first one, which is about the program.
func linesOf(t *testing.T, name string) (lines []string) {
	t.Helper()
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
	for in.Scan() {
		if !json.Valid(in.Bytes()) {
			t.Errorf("no JSON: %s", in.Text())
		}
		lines = append(lines, in.Text())
	}
	if len(lines) == 0 || !strings.Contains(lines[0], `"kind":"start"`) {
		t.Fatalf("no start in %q", lines)
	}
	return lines[1:]
}

func TestRecordsKeepTheirOrderAndAreJSON(t *testing.T) {
	name := openHere(t)
	SetTick(7)
	Debug("a").Text("z", "say \"<1 2>\"\n\\ \x01 š \xff").Num("y", 1.23456).Num("x", math.Inf(1)).Int("w", -3).Bool("v", true).
		Cell("u", geom.Cell{X: 1, Y: -2, Z: 3}).Point("s", geom.Vec{X: 0.5}).Texts("r", nil).Known("q", "").
		Each("p", 2, func(i int, r *Record) { r.Int("i", i).Ints("n", []int{i, i}) }).End()
	DebugLater("b", func(r *Record) { r.Int("x", 1) })
	DebugLater("c", func(r *Record) { panic("a bug") })
	Log("HERE").Msg("%d things", 2)
	CloseDebug()
	lines := linesOf(t, name)
	want := []string{`"tick":7,"kind":"a","z":"say \"<1 2>\"\n\\ \u0001 š ` + "\uFFFD" + `","y":1.235,"x":null,"w":-3,"v":true,` +
		`"u":[1,-2,3],"s":[0.5,0,0],"r":[],"p":[{"i":0,"n":[0,0]},{"i":1,"n":[1,1]}]}`,
		`"tick":7,"kind":"b","x":1}`, `"tick":7,"kind":"c","bug":"this record could not be made"}`,
		`"tick":7,"kind":"text","from":"HERE","text":"2 things"}`}
	if len(lines) != len(want) {
		t.Fatal(lines)
	}
	for i := range want {
		if _, rest, _ := strings.Cut(lines[i], `",`); rest != want[i] {
			t.Errorf("%s\ninstead of\n%s", rest, want[i])
		}
	}
}

// Without a debug log a record is nil, and nobody has to ask.
func TestNothingWithoutADebugLog(t *testing.T) {
	Debug("a").Int("x", 1).Each("y", 3, func(int, *Record) { t.Error("not needed") }).Texts("z", []string{"a"}).End()
	DebugLater("a", func(*Record) { t.Error("not needed") })
	if IsDebugging() {
		t.Error("there is one")
	}
	if allocations := testing.AllocsPerRun(100, func() { Debug("a").Int("x", 1).Text("y", "z").End() }); allocations > 0 {
		t.Error(allocations)
	}
}

// A disk that is too slow costs lines, but no time. How many is said where they are missing, not before the older ones
// that still wait.
func TestLostLinesAreCounted(t *testing.T) {
	w := &writer{folder: t.TempDir(), lines: make(chan line, 3)}
	if err := w.begin(noon); err != nil {
		t.Fatal(err)
	}
	add := func(from, to int) {
		for i := from; i <= to; i++ {
			SetTick(i)
			w.add(line{text: newRecord("a", time.Now(), i).text})
		}
	}
	take := func() {
		for len(w.lines) > 0 {
			if err := w.write(<-w.lines); err != nil {
				t.Fatal(err)
			}
		}
	}
	add(1, 5) // nobody takes them, so 4 and 5 are lost
	take()
	add(6, 9) // the record of the lost ones takes a place too, so 8 and 9 are lost
	take()
	if err := errors.Join(w.putLost(), w.putLost(), w.end()); err != nil {
		t.Fatal(err)
	}
	var got []string
	last := ""
	for _, text := range linesOf(t, w.file.Name()) {
		var r struct {
			T, Kind                 string
			Tick, Count, Until_tick int
		}
		if err := json.Unmarshal([]byte(text), &r); err != nil {
			t.Fatal(err)
		}
		if r.T < last {
			t.Error("goes back in time:", text)
		}
		last = r.T
		got = append(got, fmt.Sprint(r.Kind, r.Tick, " ", r.Count, " ", r.Until_tick))
	}
	if want := "a1 0 0|a2 0 0|a3 0 0|lost4 2 6|a6 0 0|a7 0 0|lost8 2 9"; strings.Join(got, "|") != want {
		t.Error(strings.Join(got, "|"))
	}
}

func TestAnotherBotInTheSameSecond(t *testing.T) {
	folder := t.TempDir()
	var names []string
	for range 2 {
		name, err := OpenDebug(folder, noon)
		if err != nil {
			t.Fatal(err)
		}
		CloseDebug()
		names = append(names, filepath.Base(name))
	}
	if strings.Join(names, " ") != "bot_debug.2026.12.31_12.00.00.jsonl.gz bot_debug.2026.12.31_12.00.01.jsonl.gz" {
		t.Error(names)
	}
}

// Only files of this program go, the oldest first, and none that somebody still writes.
func TestMakesRoom(t *testing.T) {
	inFile, inFolder := mostInFile, mostInFolder
	defer func() { mostInFile, mostInFolder = inFile, inFolder }()
	folder := t.TempDir()
	write := func(name, comment string, isOld bool) {
		var text bytes.Buffer
		zipped, _ := gzip.NewWriterLevel(&text, gzip.NoCompression)
		zipped.Comment = comment
		zipped.Write(make([]byte, 1000))
		zipped.Close()
		if err := os.WriteFile(filepath.Join(folder, name), text.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		if isOld {
			before := time.Now().Add(-time.Hour)
			os.Chtimes(filepath.Join(folder, name), before, before)
		}
	}
	write("bot_debug.2026.12.01_10.00.00.jsonl.gz", "", true) // has the name, but is not from here
	write("bot_debug.2026.12.02_10.00.00.jsonl.gz", debugComment, true)
	write("bot_debug.2026.12.03_10.00.00.jsonl.gz", debugComment, true)
	write("bot_debug.2026.12.04_10.00.00.jsonl.gz", debugComment, false)
	write("bot_debug.2026.12.05_10.00.00.jsonl.gz", debugComment, true)
	write("my_bot_debug.2026.12.02_10.00.00.jsonl.gz", debugComment, true)
	write("bot_debug.2026.12.02_10.00.00.jsonl.gz.bak", debugComment, true)
	write("bot_log.2026.12.02_10.00.00.txt", debugComment, true)
	os.Symlink(filepath.Join(folder, "bot_log.2026.12.02_10.00.00.txt"), filepath.Join(folder, "bot_debug.2026.12.01_11.00.00.jsonl.gz"))
	var said bytes.Buffer
	AddOutput(&said)
	mostInFile, mostInFolder = 100, 2500
	name, err := OpenDebug(folder, noon)
	if err != nil {
		t.Fatal(err)
	}
	CloseDebug()
	entries, _ := os.ReadDir(folder)
	var left []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "bot_debug") && entry.Name() != filepath.Base(name) {
			left = append(left, strings.TrimPrefix(entry.Name(), "bot_debug.2026.12."))
		}
	}
	if got := strings.Join(left, " "); got != "01_10.00.00.jsonl.gz 01_11.00.00.jsonl.gz 02_10.00.00.jsonl.gz.bak "+
		"04_10.00.00.jsonl.gz 05_10.00.00.jsonl.gz" {
		t.Error(got)
	}
	if text := said.String(); !strings.Contains(text, "deleted the oldest debug files") || !strings.Contains(text, "03_10.00.00.jsonl.gz") {
		t.Error(text)
	}
	if len(entries) != 8 { // of ten
		t.Error(entries)
	}
}

// A long run has more than one file, so that its beginning can go.
func TestNextFile(t *testing.T) {
	inFile := mostInFile
	defer func() { mostInFile = inFile }()
	mostInFile = 1
	folder := t.TempDir()
	if _, err := OpenDebug(folder, noon); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		Debug("a").End()
	}
	CloseDebug()
	entries, _ := os.ReadDir(folder)
	records := 0
	for _, entry := range entries {
		records += len(linesOf(t, filepath.Join(folder, entry.Name())))
	}
	if len(entries) != 4 || records != 3 {
		t.Error(len(entries), records)
	}
}

func BenchmarkRecord(b *testing.B) {
	if _, err := OpenDebug(b.TempDir(), noon); err != nil {
		b.Fatal(err)
	}
	defer CloseDebug()
	for b.Loop() {
		Debug("state").Point("at", geom.Vec{X: 1.5, Y: 64, Z: -3.123}).Num("health", 20).Text("doing", "live on my own: go").End()
	}
}

package logbook

import (
	"compress/gzip"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The debug log says why the bot did what it did, for who was not there: one JSON object on a line, zipped. What there is
// to know about it is in cmd/debuglog, which reads it.
//
// The tick only puts together its lines. Another goroutine zips and writes them, and when that is too slow, lines are
// lost and counted, but the tick never waits. What is written gets to the file at least four times in a second, so a bot
// that is killed leaves a file that can be read up to there.

const (
	waitingLines = 1 << 13
	flushEach    = time.Second / 4
	// The name of a file has the time when it was begun, and the comment in it says who has written it. Only files with
	// both are ever deleted.
	debugKind    = "bot_debug"
	debugEnd     = ".jsonl.gz"
	debugComment = "debug log of TwistedBot"
	stillInUse   = 10 * time.Minute // since the last change: another bot can be writing it
	fileTime     = "2006.01.02_15.04.05"
)

// Variables for the tests.
var (
	mostInFile   int64 = 100 << 20 // bytes, then the next file begins, so that the oldest hours can go
	mostInFolder int64 = 2 << 30
	debugFile          = regexp.MustCompile(`^bot_debug\.\d{4}\.\d\d\.\d\d_\d\d\.\d\d\.\d\d\.jsonl\.gz$`)
)

var (
	journal  atomic.Pointer[writer]
	tick     atomic.Int64
	debugLog = Log("LOGBOOK")
)

// IsDebugging is whether there is a debug log.
func IsDebugging() bool { return journal.Load() != nil }

// SetTick for all records from now on.
func SetTick(now int) { tick.Store(int64(now)) }

// Tick is the last one that was set.
func Tick() int { return int(tick.Load()) }

// Debug begins a record. It gets into the log with End.
func Debug(kind string) *Record {
	if !IsDebugging() {
		return nil
	}
	return newRecord(kind, time.Now(), Tick())
}

// End writes it.
func (r *Record) End() {
	if w := journal.Load(); r != nil && w != nil {
		w.add(line{text: r.text})
	}
}

// DebugLater is for a record that takes long to make: the function runs on the goroutine that writes, so it needs copies
// of all that can change. The time and the tick are those of now.
func DebugLater(kind string, fill func(*Record)) {
	if w := journal.Load(); w != nil {
		w.add(line{text: newRecord(kind, time.Now(), Tick()).text, fill: fill})
	}
}

type line struct {
	text []byte
	fill func(*Record)
}

type writer struct {
	folder string
	lines  chan line
	losing sync.Mutex
	lost   int
	lostAt []byte // the record of them, as it began with the first one
	quit   chan struct{}
	done   chan struct{}

	file    *os.File
	zipped  *gzip.Writer
	size    int64
	part    int
	isDirty bool
}

// MostDebugFiles is how much all debug files in one folder may take, as a text.
func MostDebugFiles() string { return megabytes(mostInFolder) }

// OpenDebug begins the debug log in the folder and returns the name of its file.
func OpenDebug(folder string, now time.Time) (string, error) {
	folder, err := filepath.Abs(folder)
	if err != nil {
		return "", err
	}
	w := &writer{folder: folder, lines: make(chan line, waitingLines), quit: make(chan struct{}), done: make(chan struct{})}
	if err := w.begin(now); err != nil {
		return "", err
	}
	name := w.file.Name()
	if !journal.CompareAndSwap(nil, w) {
		w.file.Close()
		os.Remove(name)
		return "", errors.New("there is a debug log already")
	}
	go w.run()
	return name, nil
}

// CloseDebug writes what is left and ends the debug log.
func CloseDebug() {
	if w := journal.Swap(nil); w != nil {
		close(w.quit)
		<-w.done
	}
}

// add the line, or lose it. What was lost is said by the next one that finds room, so it stands between those that came
// before and after.
func (w *writer) add(l line) {
	w.losing.Lock()
	defer w.losing.Unlock()
	hasRoom := func() bool { return len(w.lines) < cap(w.lines) } // it stays so, nobody else adds any now
	switch {
	case !hasRoom() && w.lost == 0:
		w.lost, w.lostAt = 1, newRecord("lost", time.Now(), Tick()).text
	case !hasRoom():
		w.lost++
	default:
		if w.lost > 0 {
			w.lines <- w.whatWasLost()
			if !hasRoom() {
				w.lost, w.lostAt = 1, newRecord("lost", time.Now(), Tick()).text
				return
			}
		}
		w.lines <- l
	}
}

// whatWasLost has the time of the first line that is missing, and says until when.
func (w *writer) whatWasLost() line {
	r := (&Record{w.lostAt}).Int("count", w.lost).Text("until", time.Now().Format(timeFormat)).Int("until_tick", Tick())
	w.lost = 0
	return line{text: r.text}
}

// putLost is for when no line comes after those that were lost.
func (w *writer) putLost() error {
	w.losing.Lock()
	defer w.losing.Unlock()
	if w.lost == 0 || len(w.lines) > 0 {
		return nil
	}
	return w.put(&Record{w.whatWasLost().text})
}

func (w *writer) run() {
	defer close(w.done)
	flush := time.NewTicker(flushEach)
	defer flush.Stop()
	var err error
	for err == nil {
		select {
		case l := <-w.lines:
			err = w.write(l)
		case <-flush.C:
			err = errors.Join(w.putLost(), w.flush())
		case <-w.quit:
			for len(w.lines) > 0 && err == nil {
				err = w.write(<-w.lines)
			}
			err = errors.Join(err, w.putLost(), w.end())
			if err != nil {
				debugLog.Msg("cannot write the end of the debug log: %v", err)
			}
			return
		}
	}
	journal.CompareAndSwap(w, nil) // the bot goes on without it
	w.file.Close()
	debugLog.Msg("the debug log ends here: %v", err)
}

func (w *writer) write(l line) error {
	r := &Record{l.text}
	if l.fill != nil && !fills(r, l.fill) {
		r = &Record{l.text}
		r.Text("bug", "this record could not be made")
	}
	if err := w.put(r); err != nil {
		return err
	}
	if w.size < mostInFile {
		return nil
	}
	if err := w.end(); err != nil {
		return err
	}
	return w.begin(time.Now())
}

// fills is false after a bug. It must not end the bot, which has nothing to do with it.
func fills(r *Record, fill func(*Record)) (ok bool) {
	defer func() {
		if p := recover(); p != nil {
			debugLog.Msg("bug in a record: %v\n%s", p, debug.Stack())
		}
	}()
	fill(r)
	return true
}

func (w *writer) put(r *Record) error {
	w.isDirty = true
	_, err := w.zipped.Write(append(r.text, "}\n"...))
	return err
}

func (w *writer) flush() error {
	if !w.isDirty {
		return nil
	}
	w.isDirty = false
	return w.zipped.Flush()
}

// Write counts what gets into the file.
func (w *writer) Write(text []byte) (int, error) {
	n, err := w.file.Write(text)
	w.size += int64(n)
	return n, err
}

func (w *writer) end() error { return errors.Join(w.zipped.Close(), w.file.Close()) }

// begin the next file, and make room for it.
func (w *writer) begin(now time.Time) error {
	for {
		name := filepath.Join(w.folder, debugKind+"."+now.Format(fileTime)+debugEnd)
		file, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(err, fs.ErrExist) { // another bot has begun one in the same second
			now = now.Add(time.Second)
			continue
		} else if err != nil {
			return err
		}
		w.file, w.size = file, 0
		break
	}
	w.zipped, _ = gzip.NewWriterLevel(w, gzip.BestSpeed)
	w.zipped.Comment = debugComment
	w.part++
	r := newRecord("start", time.Now(), Tick()).Int("part", w.part).Int("pid", os.Getpid()).Text("zone", time.Now().Format("-07:00"))
	if err := w.put(about(r)); err != nil {
		return err
	}
	if err := w.flush(); err != nil { // so that the comment is there
		return err
	}
	makeRoom(w.folder, filepath.Base(w.file.Name()))
	return nil
}

// about the program: which source it was built from.
func about(r *Record) *Record {
	r.Texts("arguments", os.Args)
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return r
	}
	for _, setting := range info.Settings {
		if name, ok := strings.CutPrefix(setting.Key, "vcs."); ok {
			r.Text("source_"+name, setting.Value)
		}
	}
	return r
}

// makeRoom deletes the oldest debug files until the rest of them is not too much, and says so.
func makeRoom(folder, current string) {
	entries, err := os.ReadDir(folder) // by the name, so the oldest one is the first
	if err != nil {
		debugLog.Msg("cannot look for old debug files: %v", err)
		return
	}
	type old struct {
		name  string
		size  int64
		isOld bool
	}
	var all []old
	total := int64(0)
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil || entry.Name() == current || !info.Mode().IsRegular() || !debugFile.MatchString(entry.Name()) ||
			!isOurs(filepath.Join(folder, entry.Name())) {
			continue
		}
		all = append(all, old{entry.Name(), info.Size(), time.Since(info.ModTime()) > stillInUse})
		total += info.Size()
	}
	var gone []string
	for _, file := range all {
		if total+mostInFile <= mostInFolder {
			break
		}
		if !file.isOld {
			continue
		}
		if err := os.Remove(filepath.Join(folder, file.name)); err != nil {
			debugLog.Msg("cannot delete an old debug file: %v", err)
			continue
		}
		total -= file.size
		gone = append(gone, file.name)
	}
	if len(gone) > 0 {
		debugLog.Msg("deleted the oldest debug files, all together may have %s: %s", MostDebugFiles(), strings.Join(gone, ", "))
	}
}

func megabytes(size int64) string { return fmt.Sprintf("%d MB", size>>20) }

// isOurs is whether this program has written the file, by the comment at its beginning.
func isOurs(name string) bool {
	file, err := os.Open(name)
	if err != nil {
		return false
	}
	defer file.Close()
	unzipped, err := gzip.NewReader(file)
	return err == nil && unzipped.Comment == debugComment
}

package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

const timeFormat = "2006-01-02T15:04:05.000"

// record is one line of the log.
type record struct {
	time   time.Time
	tick   int
	kind   string
	fields []field // all of them, in the order of the line
	line   []byte
}

type field struct {
	name  string
	value json.RawMessage
}

// get the field into the value. False when there is none, or it is something else.
func (r *record) get(name string, to any) bool {
	for _, f := range r.fields {
		if f.name == name {
			return json.Unmarshal(f.value, to) == nil
		}
	}
	return false
}

func (r *record) text(name string) (out string) { r.get(name, &out); return out }
func (r *record) num(name string) (out float64) { r.get(name, &out); return out }
func (r *record) int(name string) (out int)     { r.get(name, &out); return out }
func (r *record) is(name string) (out bool)     { r.get(name, &out); return out }
func (r *record) texts(name string) (out []string) {
	r.get(name, &out)
	return out
}

func parse(line []byte) (*record, error) {
	r := &record{line: bytes.Clone(line)}
	in := json.NewDecoder(bytes.NewReader(r.line))
	if token, err := in.Token(); err != nil || token != json.Delim('{') {
		return nil, fmt.Errorf("no object: %.60s", line)
	}
	for in.More() {
		name, err := in.Token()
		if err != nil {
			return nil, err
		}
		f := field{name: name.(string)} // the names in an object are always texts
		if err := in.Decode(&f.value); err != nil {
			return nil, err
		}
		r.fields = append(r.fields, f)
	}
	if _, err := in.Token(); err != nil {
		return nil, err
	}
	var err error
	r.time, err = time.Parse(timeFormat, r.text("t"))
	r.tick, r.kind = r.int("tick"), r.text("kind")
	return r, err
}

// slack is by how much a record can be older than one that is before it in the file: scenes and lost lines come later.
const slack = 10 * time.Second

// isOver is whether nothing up to the end can come any more.
func (r *record) isOver(end time.Time) bool { return r.time.After(end.Add(slack)) }

// readAll gives the records of the files to the function until it returns false. A file of a bot that was killed, or that
// still runs, ends in the middle; it is read up to there.
func readAll(names []string, each func(*record) bool) error {
	for _, name := range names {
		goesOn, err := read(name, each)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if !goesOn {
			break
		}
	}
	return nil
}

func read(name string, each func(*record) bool) (goesOn bool, err error) {
	file, err := os.Open(name)
	if err != nil {
		return false, err
	}
	defer file.Close()
	var in io.Reader = file
	if strings.HasSuffix(name, ".gz") {
		unzipped, err := gzip.NewReader(file)
		if err != nil {
			return false, err
		}
		in = unzipped
	}
	lines := bufio.NewReaderSize(in, 1<<16)
	for {
		line, err := lines.ReadBytes('\n')
		if err != nil { // what is left of the last line is worth nothing
			if errors.Is(err, io.ErrUnexpectedEOF) {
				fmt.Fprintf(os.Stderr, "%s has no end, the bot was killed or still runs\n", name)
				return true, nil
			}
			return err == io.EOF, ignoreEnd(err)
		}
		r, err := parse(line)
		if err != nil {
			return false, err
		}
		if !each(r) {
			return false, nil
		}
	}
}

func ignoreEnd(err error) error {
	if err == io.EOF {
		return nil
	}
	return err
}

// moment is what the user means with a time: that of the clock, or with the date.
type moment struct {
	at      time.Time
	isClock bool
}

func (m *moment) Set(text string) error {
	for _, layout := range []string{"15:04:05", "15:04"} { // also with parts of a second
		if at, err := time.Parse(layout, text); err == nil {
			*m = moment{at, true}
			return nil
		}
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
		if at, err := time.Parse(layout, text); err == nil {
			*m = moment{at, false}
			return nil
		}
	}
	return errors.New("a time is 21:21:36 or 2026-12-31T21:21:36")
}

func (m *moment) String() string {
	if m == nil || m.at.IsZero() {
		return ""
	}
	return m.at.Format(timeFormat)
}

// after the beginning of the log: the first time that the clock shows it.
func (m moment) after(begin time.Time) time.Time {
	if !m.isClock {
		return m.at
	}
	at := time.Date(begin.Year(), begin.Month(), begin.Day(), m.at.Hour(), m.at.Minute(), m.at.Second(), m.at.Nanosecond(), time.UTC)
	if at.Before(begin.Truncate(time.Second)) {
		at = at.AddDate(0, 0, 1)
	}
	return at
}

package bot

import (
	"bytes"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
)

// The lines are those that tools/evaluate/logs.py reads.
func TestStanding(t *testing.T) {
	var log bytes.Buffer
	logbook.AddOutput(&log)
	h := newHarness(t)
	h.Jobs.Give(Order{Skill: "a", Title: "bring 3 logs", Run: func(j *Job) {
		defer j.Doing("search a way to %v", geom.Cell{X: 1})()
		j.Wait(200)
		h.Body.Position = geom.Vec{X: 5}
		j.Wait(30)
	}})
	h.steps(230)
	var got []string
	for line := range strings.Lines(log.String()) {
		if _, text, ok := strings.Cut(line, "[STANDING] "); ok {
			got = append(got, strings.TrimSpace(text))
		}
	}
	if want := "for 2 s at <0 0 0>: bring 3 logs: search a way to <1 0 0>|goes on after 10 s"; strings.Join(got, "|") != want {
		t.Error(got)
	}
}

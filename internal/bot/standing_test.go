package bot

import (
	"bytes"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// standingLines are those that a run of the order writes.
func standingLines(h *harness, ticks int, order Order) (got []string) {
	var log bytes.Buffer
	logbook.AddOutput(&log)
	h.Jobs.Give(order)
	h.steps(ticks)
	for line := range strings.Lines(log.String()) {
		if _, text, ok := strings.Cut(line, "[STANDING] "); ok {
			got = append(got, strings.TrimSpace(text))
		}
	}
	return got
}

// The lines are those that tools/evaluate/logs.py reads.
func TestStanding(t *testing.T) {
	h := newHarness(t)
	got := standingLines(h, 230, Order{Skill: "a", Title: "bring 3 logs", Run: func(j *Job) {
		defer j.Doing("search a way to %v", geom.Cell{X: 1})()
		j.Wait(200)
		h.Body.Position = geom.Vec{X: 5}
		j.Wait(30)
	}})
	if want := "for 2 s at <0 0 0>: bring 3 logs: search a way to <1 0 0>|goes on after 10 s"; strings.Join(got, "|") != want {
		t.Error(got)
	}
}

// Who digs one block after another stands in one place, but gets on.
func TestDiggingIsNotStanding(t *testing.T) {
	h := newHarness(t)
	h.Grid = testworld.Flat()
	got := standingLines(h, 700, Order{Skill: "a", Title: "dig", Run: func(j *Job) {
		for x := range 4 {
			cell := geom.Cell{X: x}
			j.Bot.Game.Dig(protocol.DigStart, cell, protocol.Up, 1)
			for range 150 { // stone with the bare hand
				j.Bot.Game.Punch()
				j.Tick()
			}
			testworld.Put(h.Grid, cell, "air")
			j.Wait(5)
		}
	}})
	if len(got) > 0 {
		t.Error(got)
	}
}

// Somebody who works and nothing comes of it stands, though his hands move.
func TestWorkForNothingIsStanding(t *testing.T) {
	h := newHarness(t)
	h.Grid = testworld.Flat()
	got := standingLines(h, 500, Order{Skill: "a", Title: "dig", Run: func(j *Job) {
		for {
			j.Bot.Game.Dig(protocol.DigStart, geom.Cell{}, protocol.Up, 1)
			j.Tick()
		}
	}})
	if len(got) != 1 || got[0] != "for 20 s at <0 0 0>: dig" {
		t.Error(got)
	}
}

// What it carries has changed, for example because it crafts.
func TestCraftingIsNotStanding(t *testing.T) {
	h := newHarness(t)
	got := standingLines(h, 300, Order{Skill: "a", Title: "craft", Run: func(j *Job) {
		for i := range 10 {
			j.Bot.Inventory.Slots[MainSlot] = protocol.Stack{Item: protocol.ItemNamed("stick"), Count: i + 1}
			j.Wait(30)
		}
	}})
	if len(got) > 0 {
		t.Error(got)
	}
}

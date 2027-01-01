package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

type trial struct {
	name         string
	steps        []step
	ticks, times int
}

// step is one line of a trial.
type step struct {
	verb    string
	text    string // the rest of the line
	numbers []float64
	face    protocol.Face
	do      func(*recorder, step)
}

// acts says whether the bot does something, so that the time begins.
func (s step) acts() bool { return !slices.Contains([]string{"run", "look", "sneak", "wait"}, s.verb) }

func (s step) cell(r *recorder) geom.Cell {
	return r.origin.Offset(int(s.numbers[0]), int(s.numbers[1]), int(s.numbers[2]))
}

var faces = []string{protocol.Down: "down", protocol.Up: "up", protocol.North: "north", protocol.South: "south",
	protocol.West: "west", protocol.East: "east"}

var middles = []geom.Vec{protocol.Down: {X: 0.5, Z: 0.5}, protocol.Up: {X: 0.5, Y: 1, Z: 0.5},
	protocol.North: {X: 0.5, Y: 0.5}, protocol.South: {X: 0.5, Y: 0.5, Z: 1}, protocol.West: {Y: 0.5, Z: 0.5},
	protocol.East: {X: 1, Y: 0.5, Z: 0.5}}

const releaseItem protocol.DigAction = 6

// verbs are what a line can begin with, with how many numbers can follow.
var verbs = map[string]struct {
	numbers []int
	do      func(*recorder, step)
}{
	"run": {nil, func(r *recorder, s step) {
		o := r.origin
		r.do(fmt.Sprintf("execute as %s positioned %d %d %d run %s", r.name, o.X, o.Y, o.Z, s.text))
	}},
	"look": {[]int{3}, func(r *recorder, s step) {
		r.Bot.LookAt(r.origin.Vec().Offset(s.numbers[0], s.numbers[1], s.numbers[2]))
		r.tick(1) // the server has to know it
	}},
	"sneak": {[]int{0}, func(r *recorder, _ step) { r.sneaks = true; r.tick(2) }},
	"wait":  {[]int{1}, func(r *recorder, s step) { r.tick(int(s.numbers[0])) }},
	"click": {[]int{3, 6}, func(r *recorder, s step) {
		point := middles[s.face]
		if len(s.numbers) == 6 {
			point = geom.Vec{X: s.numbers[3], Y: s.numbers[4], Z: s.numbers[5]}
		}
		r.Bot.Game.UseItemOn(s.cell(r), s.face, point, r.Bot.NextSequence())
		r.Bot.Game.Punch()
	}},
	"use": {[]int{0}, func(r *recorder, _ step) {
		r.Bot.Game.UseItem(r.Bot.NextSequence(), r.Bot.Body.Yaw, r.Bot.Body.Pitch)
	}},
	"release": {[]int{0}, func(r *recorder, _ step) { r.Bot.Game.Dig(releaseItem, geom.Cell{}, protocol.Down, 0) }},
	"dig": {[]int{3}, func(r *recorder, s step) {
		r.Bot.Game.Dig(protocol.DigStart, s.cell(r), s.face, r.Bot.NextSequence())
		r.Bot.Game.Punch()
	}},
	"stop": {[]int{3}, func(r *recorder, s step) {
		r.Bot.Game.Dig(protocol.DigStop, s.cell(r), s.face, r.Bot.NextSequence())
	}},
	"hit": {nil, func(r *recorder, s step) {
		r.Bot.Game.Attack(r.nearest(s.text).ID)
		r.Bot.Game.Punch()
	}},
	"interact": {nil, func(r *recorder, s step) {
		e := r.nearest(s.text)
		r.Bot.Game.Interact(e.ID, protocol.MainHand, geom.Vec{Y: 0.5}, r.sneaks)
		r.Bot.Game.Punch()
	}},
	"mark": {[]int{0}, func(r *recorder, _ step) { r.Bot.Mark() }},
}

// nearest entity of the type.
func (r *recorder) nearest(name string) (found *bot.Entity) {
	away := func(e *bot.Entity) float64 { return e.Position().Distance(r.Bot.Body.Position) }
	for _, e := range r.Bot.Entities.All() {
		if e.Name == name && (found == nil || away(e) < away(found)) {
			found = e
		}
	}
	if found == nil {
		routine.Fail(routine.NotFound, "sees no %s", name)
	}
	return found
}

func parse(text string) (trials []trial, err error) {
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		fail := func(why string) error { return fmt.Errorf("line %d, %s: %s", i+1, line, why) }
		if name, ok := strings.CutPrefix(line, "== "); ok {
			trials = append(trials, trial{name: name, ticks: 40, times: 1})
			continue
		}
		if trials == nil {
			return nil, fail("no trial has begun")
		}
		t := &trials[len(trials)-1]
		verb, rest, _ := strings.Cut(line, " ")
		if verb == "ticks" || verb == "times" {
			count, err := strconv.Atoi(rest)
			if err != nil || count < 1 {
				return nil, fail("is no count")
			}
			if verb == "ticks" {
				t.ticks = count
			} else {
				t.times = count
			}
			continue
		}
		known, ok := verbs[verb]
		if !ok {
			return nil, fail("there is no " + verb)
		}
		s := step{verb: verb, text: rest, do: known.do}
		if known.numbers != nil {
			for _, word := range strings.Fields(rest) {
				if face := slices.Index(faces, word); face >= 0 {
					s.face = protocol.Face(face)
				} else if number, err := strconv.ParseFloat(word, 64); err == nil {
					s.numbers = append(s.numbers, number)
				} else {
					return nil, fail(word + " is no number")
				}
			}
			if !slices.Contains(known.numbers, len(s.numbers)) {
				return nil, fail("wrong count of numbers")
			}
		}
		t.steps = append(t.steps, s)
	}
	return trials, nil
}

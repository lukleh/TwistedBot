package bot

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// harness is a bot without a server.
type harness struct {
	*Bot
	t        *testing.T
	attempts bytes.Buffer
	did      []string
}

func newHarness(t *testing.T, plugins ...Plugin) *harness {
	h := &harness{Bot: New("Boss", plugins...), t: t}
	h.apply(protocol.Login{Entity: 1, Dimension: protocol.Dimension{Name: "overworld", MinY: -64}})
	h.Jobs.sleepUntil = 0
	h.commanderComes()
	h.Jobs.Attempts = &h.attempts
	return h
}

const bossID = 5

func (h *harness) commanderComes() {
	h.apply(protocol.PlayerInfoUpdate{Players: []protocol.PlayerInfo{{UUID: wire.UUID{1}, Name: "Boss", GameMode: 1}}})
	h.apply(protocol.AddEntity{Entity: bossID, UUID: wire.UUID{1}, Type: playerType, Position: geom.Vec{X: 5, Y: 64}})
}

func (h *harness) commanderLeaves() { h.apply(protocol.RemoveEntities{Entities: []int{bossID}}) }

func (h *harness) steps(ticks int) {
	for range ticks {
		h.Jobs.step()
		h.Ticks++
	}
}

func (h *harness) wants(what ...string) {
	h.t.Helper()
	if got := strings.Join(h.did, " "); got != strings.Join(what, " ") {
		h.t.Errorf("%q instead of %q", got, strings.Join(what, " "))
	}
	h.did = nil
}

func (h *harness) wantsOutcome(skill string, reason routine.Reason) {
	h.t.Helper()
	all := h.Jobs.History()
	if len(all) == 0 || all[len(all)-1].Skill != skill || all[len(all)-1].Reason != reason {
		h.t.Errorf("%v instead of %s %q", all, skill, reason)
	}
}

// works for so many ticks and writes down its begin and end.
func (h *harness) work(name string, ticks int) Order {
	return Order{Skill: name, Title: name, Run: func(j *Job) {
		h.did = append(h.did, name)
		defer func() { h.did = append(h.did, "/"+name) }()
		j.Wait(ticks)
	}}
}

func TestReplacedJobHasReallyEnded(t *testing.T) {
	h := newHarness(t)
	h.Jobs.Give(h.work("a", 100))
	h.steps(3)
	h.wants("a")
	h.Jobs.Give(h.work("b", 2))
	h.wants() // nothing happens between the ticks
	h.steps(1)
	h.wants("/a", "b")
	h.wantsOutcome("a", routine.Cancelled)
	h.steps(5)
	h.wants("/b")
	h.wantsOutcome("b", "")
	if _, ok := h.Jobs.Command(); ok || h.Jobs.job.order.Skill != "nothing" {
		t.Error("it is done")
	}
}

func TestStartsAgainElsewhere(t *testing.T) {
	h := newHarness(t)
	order := h.work("a", 100)
	order.NeedsCommander, order.Patience = true, 50
	h.Jobs.Give(order)
	h.steps(2)
	h.commanderLeaves()
	h.Jobs.restart()
	h.steps(arrivalTicks)
	h.wants("a", "/a")
	h.steps(30)
	h.wants() // it waits for the commander
	h.commanderComes()
	h.steps(1)
	h.wants("a")
	h.commanderLeaves()
	h.Jobs.restart()
	h.steps(arrivalTicks + 52)
	h.wants("/a")
	h.commanderComes()
	h.steps(2)
	h.wants()
	if _, ok := h.Jobs.Command(); ok {
		t.Error("its patience is over")
	}
}

func TestDoesNotDieAgainAndAgain(t *testing.T) {
	for between, gives := range map[int]bool{100: true, deathsTicks: false} {
		for _, goesOn := range []bool{false, true} {
			h := newHarness(t)
			order := h.work("a", 1e6)
			order.GoesOn = goesOn
			h.Jobs.Give(order)
			for range maxDeaths {
				h.steps(between)
				h.Jobs.onDeath()
				h.Jobs.onDeath() // the server says it again after a new connection
				h.Jobs.restart()
				h.Jobs.onAlive()
			}
			h.steps(between)
			if _, ok := h.Jobs.Command(); ok == (gives && !goesOn) {
				t.Error(between, goesOn, ok)
			}
			if gives && !goesOn {
				h.wantsOutcome("a", routine.Died)
			}
		}
	}
}

func TestLivesOnItsOwn(t *testing.T) {
	h := newHarness(t)
	h.Jobs.Default = func() Order { return h.work("live", 1000) }
	h.Status.GameMode = Creative
	h.steps(1)
	h.wants()
	h.Status.GameMode = Survival
	h.steps(1)
	h.wants("live")
	h.Jobs.Give(h.work("a", 3))
	h.steps(6)
	h.wants("/live", "a", "/a", "live")
	h.Jobs.Stop()
	h.steps(5)
	h.wants("/live") // told to wait
}

func TestAlarms(t *testing.T) {
	danger, greater := false, false
	h := newHarness(t)
	h.Alarm("small", 1, func(*Bot) *Order {
		if !danger {
			return nil
		}
		order := h.work("flee", 3)
		return &order
	})
	h.Alarm("great", 2, func(*Bot) *Order {
		if !greater {
			return nil
		}
		order := h.work("swim", 1)
		return &order
	})
	var interruptions int
	h.Jobs.Give(Order{Skill: "a", Title: "a", Run: func(j *Job) {
		for {
			interruptions = j.Interruptions
			j.Tick()
			h.did = append(h.did, "-")
		}
	}})
	h.steps(2)
	h.wants("-")
	danger = true
	h.steps(1)
	danger = false
	h.steps(1)
	h.wants("flee") // and the job waits
	greater = true
	h.steps(1)
	h.wants("/flee", "swim")
	greater = false
	h.steps(1)
	h.wants("/swim")
	h.steps(1)
	h.wants("-")
	if interruptions != 1 {
		t.Error(interruptions)
	}
	h.wantsOutcome("swim", "")
	danger = true
	h.steps(1)
	h.Jobs.Stop()
	danger = false
	h.steps(1)
	h.wants("flee", "/flee")
}

func TestNeeds(t *testing.T) {
	h := newHarness(t)
	hungry, tired, food := false, false, false
	h.Need("sleep", true, func(*Bot) func(*Job) {
		if !tired {
			return nil
		}
		return func(j *Job) { h.did = append(h.did, "sleep"); tired = false; j.Tick() }
	})
	h.Need("eat", false, func(*Bot) func(*Job) {
		if !hungry {
			return nil
		}
		return func(j *Job) {
			h.did = append(h.did, "eat")
			tired = true
			j.LookAfterItself() // it would walk to the food; it sleeps there, but does not eat inside of eating
			if !food {
				routine.Fail(routine.Missing, "no food")
			}
			hungry = false
		}
	})
	h.steps(2)
	h.wants()
	hungry = true
	h.steps(patience)
	h.wants("eat", "sleep") // no food, so it does not try again soon
	food = true
	h.steps(5)
	h.wants("eat", "sleep")
	h.steps(5)
	h.wants()
	h.wantsNoOutcome()
}

// A danger comes while it meets a need, and what it does there makes the need new. Before it went on without asking.
func TestAsksAgainAfterADanger(t *testing.T) {
	h := newHarness(t)
	danger, hurt := false, true
	h.Alarm("mobs", 1, func(*Bot) *Order {
		if !danger {
			return nil
		}
		danger = false
		return &Order{Skill: "fight", Title: "fight", Run: func(*Job) { h.did = append(h.did, "fight"); hurt = true }}
	})
	comes := true
	h.Need("well", false, func(*Bot) func(*Job) {
		if !hurt {
			return nil
		}
		return func(j *Job) {
			h.did = append(h.did, "heal")
			hurt = false
			danger, comes = comes, false
			j.Wait(3)
		}
	})
	h.Jobs.Give(Order{Skill: "go", Title: "go", Run: func(j *Job) {
		j.LookAfterItself()
		h.did = append(h.did, "go")
		j.Wait(50)
	}})
	h.steps(20)
	h.wants("heal", "fight", "heal", "go")
}

func (h *harness) wantsNoOutcome() {
	h.t.Helper()
	if len(h.Jobs.History()) != 0 {
		h.t.Error(h.Jobs.History())
	}
}

// The bot goes on when something in it is wrong. It neither ends nor does the same in every tick.
func TestBugs(t *testing.T) {
	h := newHarness(t)
	h.Jobs.Default = func() Order {
		return Order{Skill: "live", Title: "live", Run: func(j *Job) { h.did = append(h.did, "bug"); panic("oh") }}
	}
	h.steps(afterBug)
	h.wants("bug")
	h.wantsOutcome("live", routine.Bug)
	h.steps(1)
	h.wants("bug")

	h = newHarness(t)
	h.Alarm("wrong", 1, func(*Bot) *Order { h.did = append(h.did, "bug"); panic("oh") })
	h.Alarm("wrong later", 0, func(*Bot) *Order {
		return &Order{Skill: "x", Title: "x", Run: func(*Job) { h.did = append(h.did, "later"); panic("oh") }}
	})
	h.Jobs.Give(h.work("a", 10))
	h.steps(20)
	h.wants("bug", "later", "a", "/a")
}

func TestAttempts(t *testing.T) {
	h := newHarness(t)
	h.Jobs.Give(Order{Skill: "go", Args: map[string]any{"to": geom.Cell{X: 1, Y: 2, Z: 3}}, Title: "go", Run: func(j *Job) {
		j.Wait(2)
		h.Body.Position = geom.Vec{X: 1.26, Y: 64, Z: -3.5}
		j.Tick()
		routine.Fail(routine.Stuck, "a hole")
	}})
	h.steps(10)
	h.Jobs.Give(h.work("b", 5))
	h.Jobs.close("the end") // it has not started
	var got []map[string]any
	for line := range strings.Lines(h.attempts.String()) {
		var attempt map[string]any
		if err := json.Unmarshal([]byte(line), &attempt); err != nil {
			t.Fatal(err)
		}
		got = append(got, attempt)
	}
	if len(got) != 2 || got[0]["result"] != "stuck" || got[0]["detail"] != "a hole" || got[0]["ticks"] != 3.0 ||
		got[0]["position"].([]any)[0] != 1.3 || got[0]["dimension"] != "overworld" || got[1]["result"] != "cancelled" {
		t.Error(h.attempts.String())
	}
}

package skills

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// farm is a server that answers to a click on an entity with what the official one has answered, in the same order: see
// cmd/record/entities.txt. After a refused one there is nothing but the answer to the mark.
type farm struct {
	*recorded
	clicks  []int // on which entity
	answers map[int]func(n int) []protocol.Event
	isMute  bool // it does not answer to the mark
}

func onFarm(t *testing.T, hold protocol.Stack) *farm {
	f := &farm{recorded: using(t, "air", hold), answers: map[int]func(int) []protocol.Event{}}
	f.Game = protocol.NewGame(func(name string, body []byte) {
		r := wire.NewReader(body)
		switch name {
		case "player_input", "container_click":
			f.lot.hears(name, body)
		case "interact":
			id := r.VarInt()
			f.clicks = append(f.clicks, id)
			if answer := f.answers[id]; answer != nil {
				f.Apply(answer(len(f.clicks))...)
			}
		case "player_action":
			if r.VarInt() != int(protocol.DigAbort) || r.Position().Y < 32 { // it stops to dig, far away: nothing else is done
				t.Errorf("it digs: %v", body)
			}
			r.Bytes(1)
			if sequence := r.VarInt(); !f.isMute {
				f.Apply(protocol.BlockChangedAck{Sequence: sequence})
			}
		}
	}, func(event protocol.Event, err error) { t.Errorf("%T: %v", event, err) })
	return f
}

// animal beside the bot, with this in its data.
func (f *farm) animal(id int, name string, x, z float64, data ...any) *bot.Entity {
	f.Apply(protocol.AddEntity{Entity: id, Type: gamedata.EntityIDs[name], Position: geom.Vec{X: x, Y: 1, Z: z}})
	e := f.Entities.Get(id)
	if len(data) > 0 {
		f.Apply(now(e, data...))
	}
	return e
}

// now is what the server says of it: name, value, name, value.
func now(e *bot.Entity, data ...any) protocol.Event {
	fields := gamedata.EntityFields[e.Type]
	out := protocol.SetEntityData{Entity: e.ID}
	for i := 0; i < len(data); i += 2 {
		out.Fields = append(out.Fields, protocol.Field{Index: slices.Index(fields, data[i].(string)), Value: data[i+1]})
	}
	return out
}

func event(e *bot.Entity, kind int) protocol.Event {
	return protocol.EntityEvent{Entity: e.ID, Kind: kind}
}

// What the bot makes of the answers of the server.
func TestOutcomeOfAUseOnAnEntity(t *testing.T) {
	for what, c := range map[string]struct {
		mob     string
		hold    protocol.Stack
		answers func(f *farm, e *bot.Entity) []protocol.Event
		worked  bool
		isUsed  bool
		got     map[string]int
		check   func(o *EntityOutcome) bool
	}{
		"shears, sheep": {"sheep", worn("shears", 0), func(f *farm, e *bot.Entity) []protocol.Event {
			return append(f.falls(some(1, "white_wool"), besideBot), inHandNow(worn("shears", 1)), now(e, "wool", 16))
		}, true, true, nil, func(o *EntityOutcome) bool {
			return len(o.Came) == 1 && o.Is.Data["wool"] == 16 && o.Was.Data["wool"] == nil
		}},
		"shears, sheared sheep": {"sheep", worn("shears", 0), nil, false, false, nil, nil},
		"shears, mooshroom": {"mooshroom", worn("shears", 0), func(f *farm, e *bot.Entity) []protocol.Event {
			return append(f.falls(some(1, "red_mushroom"), besideBot), protocol.AddEntity{Entity: 31, Type: gamedata.EntityIDs["cow"], Position: e.Position()},
				protocol.RemoveEntities{Entities: []int{e.ID}}, inHandNow(worn("shears", 1)))
		}, true, true, nil, func(o *EntityOutcome) bool { return o.IsGone && len(o.Came) == 2 }},
		"bucket, cow": {"cow", some(3, "bucket"), func(f *farm, e *bot.Entity) []protocol.Event {
			return []protocol.Event{inHandNow(some(2, "bucket")), protocol.ContainerSetSlot{Slot: bot.FirstRowSlot + 1, Stack: some(1, "milk_bucket")}}
		}, true, true, map[string]int{"bucket": -1, "milk_bucket": 1}, nil},
		"wheat, cow": {"cow", some(3, "wheat"), func(f *farm, e *bot.Entity) []protocol.Event {
			return []protocol.Event{event(e, hearts), inHandNow(some(2, "wheat"))}
		}, true, true, map[string]int{"wheat": -1}, func(o *EntityOutcome) bool { return o.heard(hearts) }},
		"wheat, a cow that rests, and hearts of another": {"cow", some(3, "wheat"), func(f *farm, e *bot.Entity) []protocol.Event {
			return []protocol.Event{protocol.EntityEvent{Entity: 77, Kind: hearts}}
		}, false, false, nil, func(o *EntityOutcome) bool { return len(o.Events) == 0 }},
		"lead, cow": {"cow", some(2, "lead"), func(f *farm, e *bot.Entity) []protocol.Event {
			return []protocol.Event{protocol.SetEntityLink{Entity: e.ID, Holder: 1}, inHandNow(some(1, "lead"))}
		}, true, true, map[string]int{"lead": -1}, func(o *EntityOutcome) bool { return o.Is.Holder == 1 && o.Was.Holder == 0 }},
		"a stick, a cow that the bot leads": {"cow", some(1, "stick"), func(f *farm, e *bot.Entity) []protocol.Event {
			f.Apply(protocol.SetEntityLink{Entity: e.ID, Holder: 0})
			return nil
		}, true, false, nil, func(o *EntityOutcome) bool { return o.Is.Holder == 0 && o.Was.Holder == 1 }},
		"gold, piglin": {"piglin", some(2, "gold_ingot"), func(f *farm, e *bot.Entity) []protocol.Event {
			return []protocol.Event{inHandNow(some(1, "gold_ingot")), protocol.SetEquipment{Entity: e.ID,
				Equipment: []protocol.Equipment{{Slot: "offhand", Stack: some(1, "gold_ingot")}}}}
		}, true, true, map[string]int{"gold_ingot": -1}, func(o *EntityOutcome) bool { return !o.Is.Equipment["offhand"].IsEmpty() }},
		"a stick, a cow, and a feather falls": {"cow", some(1, "stick"), func(f *farm, e *bot.Entity) []protocol.Event {
			return append(f.falls(some(1, "feather"), besideBot), event(e, 10))
		}, false, false, nil, func(o *EntityOutcome) bool { return len(o.Came) == 1 && len(o.Events) == 1 }},
		"a stick, a villager shakes its head": {"villager", some(1, "stick"), func(f *farm, e *bot.Entity) []protocol.Event {
			return []protocol.Event{now(e, "unhappy_counter", 39)}
		}, false, false, nil, nil},
		"fish": {"cod", some(1, "water_bucket"), func(f *farm, e *bot.Entity) []protocol.Event {
			return []protocol.Event{protocol.RemoveEntities{Entities: []int{e.ID}}, inHandNow(some(1, "cod_bucket"))}
		}, true, true, map[string]int{"water_bucket": -1, "cod_bucket": 1}, func(o *EntityOutcome) bool { return o.IsGone }},
	} {
		f := onFarm(t, c.hold)
		e := f.animal(30, c.mob, 2.5, 0.5)
		f.Apply(f.falls(some(1, "feather"), besideBot.Offset(0, 0, 1))...) // it lay there before
		clear(f.later)
		if strings.HasSuffix(what, "that the bot leads") {
			f.Apply(protocol.SetEntityLink{Entity: 30, Holder: 1})
		}
		if c.answers != nil {
			f.answers[30] = func(int) []protocol.Event { return c.answers(f, e) }
		}
		var out *EntityOutcome
		if end := f.run(func(j *bot.Job) { out = onEntity{item: itemNamed(c.hold.Name()), entity: e, lead: true}.try(j) }); end.Reason != "" {
			t.Errorf("%s: %s", what, end.Detail)
			continue
		}
		if out.Worked != c.worked || out.isUsed() != c.isUsed || !maps.Equal(out.Got, c.got) || len(f.clicks) != 1 || c.check != nil && !c.check(out) {
			t.Errorf("%s: %+v, clicks %v", what, out, f.clicks)
		}
	}
}

// Each of them by its own reason, and without a click that is of no use.
func TestWhyItIsNotUsedOnAnEntity(t *testing.T) {
	for what, c := range map[string]struct {
		hold    protocol.Stack
		prepare func(f *farm, e *bot.Entity)
		reason  routine.Reason
		clicks  int
	}{
		"no such item": {some(1, "stick"), nil, routine.Missing, 0},
		"it is gone": {some(1, "bucket"), func(f *farm, e *bot.Entity) {
			f.Apply(protocol.RemoveEntities{Entities: []int{e.ID}})
		}, routine.NotFound, 0},
		"it is dead": {some(1, "bucket"), func(f *farm, e *bot.Entity) { f.Apply(now(e, "health", 0.0)) }, routine.NotFound, 0},
		"shut in": {some(1, "bucket"), func(f *farm, _ *bot.Entity) {
			testworld.Fill(f.Grid, geom.Cell{X: 5, Y: 1, Z: -2}, geom.Cell{X: 11, Y: 3, Z: 3}, "stone")
			testworld.Fill(f.Grid, geom.Cell{X: 8, Y: 1, Z: 0}, geom.Cell{X: 8, Y: 2, Z: 0}, "air")
		}, routine.NoPath, 0},
		"refused":              {some(1, "bucket"), nil, routine.Refused, 1},
		"the server is silent": {some(1, "bucket"), func(f *farm, _ *bot.Entity) { f.isMute = true }, routine.Refused, 1},
	} {
		f := onFarm(t, c.hold)
		e := f.animal(30, "cow", 8.5, 0.5)
		if c.prepare != nil {
			c.prepare(f, e)
		}
		end := f.run(func(j *bot.Job) { onEntity{item: itemNamed("bucket"), entity: e}.do(j) })
		if end.Reason != c.reason || len(f.clicks) != c.clicks {
			t.Errorf("%s: %s (%s), %d clicks", what, end.Reason, end.Detail, len(f.clicks))
		}
	}
}

// It is near enough for the server, but a player would not see it: the bot goes round the wall first.
func TestClicksOnlyOnWhatItSees(t *testing.T) {
	f := onFarm(t, some(1, "bucket"))
	testworld.Fill(f.Grid, geom.Cell{X: 1, Y: 1, Z: -2}, geom.Cell{X: 1, Y: 3, Z: 2}, "stone")
	e := f.animal(30, "cow", 2.9, 0.5)
	var from geom.Vec
	f.answers[30] = func(int) []protocol.Event {
		from = f.Body.Position
		return []protocol.Event{inHandNow(some(1, "milk_bucket"))}
	}
	if end := f.run(func(j *bot.Job) { onEntity{item: itemNamed("bucket"), entity: e}.do(j) }); end.Reason != "" {
		t.Fatal(end.Detail)
	}
	if !touches(&f.Grid.View, from.Offset(0, eyeLevel, 0), e.Position(), bodyOf(e), touchReach) || from.Distance(middle(origin)) < 1 {
		t.Error(from)
	}
}

// The animal walks away while the bot comes.
func TestGoesAfterOneThatWalks(t *testing.T) {
	f := onFarm(t, some(1, "bucket"))
	e := f.animal(30, "cow", 7.5, 0.5)
	f.answers[30] = func(int) []protocol.Event { return []protocol.Event{inHandNow(some(1, "milk_bucket"))} }
	for i := range 100 {
		f.later[f.Ticks+i] = func() {
			f.Apply(protocol.EntityPositionSync{Entity: 30, Position: e.Position().Offset(0.08, 0, 0.03)})
		}
	}
	end := f.run(func(j *bot.Job) { onEntity{item: itemNamed("bucket"), entity: e}.do(j) })
	if end.Reason != "" || len(f.clicks) != 1 || distanceBetween(f.Body.Eyes(), e, bodyOf(e)) > touchReach+0.5 {
		t.Error(end.Detail, f.clicks, f.Body.Position, e.Position())
	}
}

// It jumps out of reach whenever the bot has turned to it, and gets no click there. Nor does one that is not what was
// wanted.
func TestLooksAgainBeforeTheClick(t *testing.T) {
	f := onFarm(t, some(1, "bucket"))
	e := f.animal(30, "cow", 2.5, 0.5)
	for i := range 3000 {
		x := 2.5
		if i%2 == 1 {
			x = 7.5
		}
		f.later[f.Ticks+i] = func() { f.Apply(protocol.EntityPositionSync{Entity: 30, Position: geom.Vec{X: x, Y: 1, Z: 0.5}}) }
	}
	f.answers[30] = func(int) []protocol.Event {
		if away := distanceBetween(f.Body.Eyes(), e, bodyOf(e)); away > touchReach {
			t.Errorf("a click from %.1f blocks", away)
		}
		return nil
	}
	f.run(func(j *bot.Job) { onEntity{item: itemNamed("bucket"), entity: e}.do(j) })

	calf := f.animal(31, "cow", 2.5, 2.5, "baby", true)
	f.clicks = nil
	isGrown := func(e *bot.Entity) bool { return e.Data["baby"] != true }
	end := f.run(func(j *bot.Job) { onEntity{item: itemNamed("bucket"), entity: calf, is: isGrown}.do(j) })
	if end.Reason != routine.NotFound || len(f.clicks) > 0 {
		t.Error(end.Detail, f.clicks)
	}
}

// On a lead the server takes every click as one for the lead, and only a name goes before. Shears cut each lead, also
// that of somebody else. Without a click the animal stays where it is.
func TestClicksOnNobodyOnALead(t *testing.T) {
	for _, c := range []struct {
		item     string
		holder   int // the bot is 1
		isForOne bool
		clicks   int
	}{{"wheat", 1, false, 0}, {"wheat", 77, false, 1}, {"shears", 77, false, 0}, {"shears", 0, false, 1}, {"name_tag", 1, false, 1}, {"wheat", 1, true, 1}} {
		f := onFarm(t, some(1, c.item))
		e := f.animal(30, "sheep", 2.5, 0.5)
		f.Apply(protocol.SetEntityLink{Entity: 30, Holder: c.holder})
		end := f.run(func(j *bot.Job) { onEntity{item: itemNamed(c.item), entity: e, lead: c.isForOne}.do(j) })
		if end.Reason != routine.Refused || len(f.clicks) != c.clicks {
			t.Errorf("%+v: %s %v", c, end.Detail, f.clicks)
		}
	}
}

// Its own wolf sits down for what it does not take, and says so some ticks later. The bot gets it up again, but not when
// it only wanted to click on it, and not the wolf of somebody else.
func TestOwnAnimalDoesNotStaySitting(t *testing.T) {
	for what, c := range map[string]struct {
		isOwn  bool
		worked func(*EntityOutcome) bool
		clicks int
		sits   int
		reason routine.Reason
	}{"its own": {true, func(*EntityOutcome) bool { return false }, 2, 0, routine.Refused},
		"just a click": {true, nil, 1, 1, ""},
		"of another":   {false, func(*EntityOutcome) bool { return false }, 1, 1, routine.Refused}} {
		f := onFarm(t, some(5, "beef"))
		wolf := f.animal(30, "wolf", 2.5, 0.5, "flags", tameBit, "owneruuid", wire.UUID{7})
		if c.isOwn {
			wolf.Data["owneruuid"] = f.UUID()
		}
		f.answers[30] = func(n int) []protocol.Event { // that of another just then hears its owner
			f.later[f.Ticks+3] = func() { f.Apply(now(wolf, "flags", tameBit|n%2)) }
			return nil
		}
		end := f.run(func(j *bot.Job) { onEntity{item: itemNamed("beef"), entity: wolf, worked: c.worked}.do(j) })
		f.run(func(j *bot.Job) { j.Wait(9) })
		if flags, _ := wolf.Data["flags"].(int); end.Reason != c.reason || len(f.clicks) != c.clicks || flags&sitsBit != c.sits {
			t.Errorf("%s: %s %v, flags %d", what, end.Detail, f.clicks, flags)
		}
	}
}

// It runs to an animal that is far away, and walks the last blocks: an armadillo that somebody runs to rolls up.
func TestDoesNotRunAtAnAnimal(t *testing.T) {
	f := onFarm(t, some(1, "spider_eye"))
	f.Status.Food = 20
	e := f.animal(30, "armadillo", 30.5, 0.5)
	hasRun := false
	for i := range 400 {
		f.later[f.Ticks+i] = func() {
			away := e.Position().Distance(f.Body.Position)
			hasRun = hasRun || f.Body.IsSprinting
			if f.Body.IsSprinting && away < 9 {
				t.Errorf("it runs %.1f blocks from it", away)
			}
		}
	}
	f.run(func(j *bot.Job) { onEntity{item: itemNamed("spider_eye"), entity: e}.do(j) })
	if !hasRun || len(f.clicks) != 1 {
		t.Error("has run:", hasRun, "clicks:", f.clicks)
	}
}

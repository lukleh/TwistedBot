package skills

import (
	"maps"
	"slices"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// recorded is a server that answers with what the official one has answered to the same use, in the same order: see
// cmd/record/using.txt. It does not know why.
type recorded struct {
	*lot
	answers func(u used) []protocol.Event // before the answer that it is done
	uses    []used
	later   map[int]func()

	dug  []dugBlock
	lets func(state *blocks.State, with protocol.Stack) []protocol.Stack // what falls out of a block, nil for nothing
}

type dugBlock struct {
	cell geom.Cell
	with string // what was in the hand
}

type used struct {
	isAlong bool
	cell    geom.Cell // those of a click
	face    protocol.Face
	sneaks  bool
	number  int // how many there were before
}

func (u used) side() geom.Cell { return u.cell.Add(normals[u.face]) }

var besideBot = geom.Cell{X: 2, Y: 1}

// using has the bot at origin and the block two cells beside it.
func using(t *testing.T, block string, hold protocol.Stack) *recorded {
	world := testworld.Flat()
	testworld.Put(world, besideBot, block)
	s := &recorded{lot: onLot(t, world, origin, nil), later: map[int]func(){}}
	s.answers = func(u used) []protocol.Event { return s.refusal(u) }
	s.Inventory.Slots[bot.FirstRowSlot] = hold
	s.Game = protocol.NewGame(func(name string, body []byte) {
		r, u := wire.NewReader(body), used{sneaks: s.isSneaking, number: len(s.uses)}
		switch name {
		case "player_input", "container_click":
			s.lot.hears(name, body)
			return
		default:
			return
		case "player_action":
			s.breaksAt(protocol.DigAction(r.VarInt()), r.Position())
			r.U8() // face
			s.Apply(protocol.BlockChangedAck{Sequence: r.VarInt()})
			return
		case "use_item_on":
			r.VarInt()
			u.cell, u.face = r.Position(), protocol.Face(r.VarInt())
			r.Bytes(3*4 + 2)
		case "use_item":
			r.VarInt()
			u.isAlong = true
		}
		sequence := r.VarInt()
		s.uses = append(s.uses, u)
		s.Apply(s.answers(u)...)
		s.Apply(protocol.BlockChangedAck{Sequence: sequence})
	}, func(event protocol.Event, err error) { t.Errorf("%T: %v", event, err) })
	return s
}

// breaksAt is done at the first click or when the bot says that it is ready.
func (s *recorded) breaksAt(action protocol.DigAction, cell geom.Cell) {
	state, with := s.Grid.At(cell), s.Inventory.Held()
	if action != protocol.DigStop && (action != protocol.DigStart || ticksToDig(s.Bot, state) > 0) {
		return
	}
	s.dug = append(s.dug, dugBlock{cell, with.Name()})
	s.Apply(turns(cell, "air"))
	if s.lets != nil {
		for _, stack := range s.lets(state, with) {
			s.Apply(s.falls(stack, cell)...)
		}
	}
}

// refusal of a click has both blocks as they are. One along the look has nothing.
func (s *recorded) refusal(u used) []protocol.Event {
	if u.isAlong {
		return nil
	}
	return []protocol.Event{s.is(u.cell), s.is(u.side())}
}

func (s *recorded) is(cell geom.Cell) protocol.Event {
	return changed(cell, s.Grid.At(cell).ID)
}

func changed(cell geom.Cell, state int) protocol.Event {
	return protocol.BlocksChanged{Changes: []protocol.BlockChange{{Cell: cell, State: state}}}
}

func turns(cell geom.Cell, block string) protocol.Event {
	return changed(cell, testworld.State(block))
}

func inHandNow(stack protocol.Stack) protocol.Event {
	return protocol.ContainerSetSlot{Slot: bot.FirstRowSlot, Stack: stack}
}

// bag is the whole inventory with these in the row, as it comes after a use along the look.
func (s *recorded) bag(row ...protocol.Stack) protocol.Event {
	slots := s.Inventory.Slots
	copy(slots[bot.FirstRowSlot:], row)
	return protocol.ContainerSetContent{Slots: slots[:]}
}

func some(count int, name string) protocol.Stack {
	return protocol.Stack{Item: protocol.ItemNamed(name), Count: count}
}

func worn(name string, damage byte) protocol.Stack {
	return protocol.Stack{Item: protocol.ItemNamed(name).With("damage", []byte{damage}), Count: 1}
}

// falls out of the block, and the bot has it some ticks later when it stands near.
func (s *recorded) falls(stack protocol.Stack, cell geom.Cell) []protocol.Event {
	kind, id := entityNumber("item"), 900+len(s.uses)+len(s.later)+s.Ticks
	s.later[s.Ticks+15] = func() {
		s.Apply(protocol.RemoveEntities{Entities: []int{id}})
		for range stack.Count {
			s.gets(stack.Name())
		}
	}
	return []protocol.Event{protocol.AddEntity{Entity: id, Type: kind, Position: cell.Vec().Offset(0.5, 1, 0.3)},
		protocol.SetEntityData{Entity: id, Fields: []protocol.Field{{Index: slices.Index(gamedata.EntityFields[kind], "item"), Value: stack}}}}
}

func (s *recorded) run(act func(j *bot.Job)) bot.Outcome {
	s.t.Helper()
	before := len(s.Jobs.History())
	s.Jobs.Give(bot.Order{Skill: "using", Title: "using", Run: act})
	for range 4000 {
		if do := s.later[s.Ticks]; do != nil {
			delete(s.later, s.Ticks)
			do()
		}
		s.Tick()
		for _, outcome := range s.Jobs.History()[before:] {
			if outcome.Skill == "using" {
				return outcome
			}
		}
	}
	s.t.Fatal("it does not end")
	return bot.Outcome{}
}

// What the bot makes of the answers: whether something has come of it, what was used and where. Worked is for any of it.
func TestOutcomeOfAUse(t *testing.T) {
	up := besideBot.Offset(0, 1, 0)
	for what, c := range map[string]struct {
		block   string
		hold    protocol.Stack
		answers func(s *recorded, u used) []protocol.Event
		worked  bool
		isUsed  bool
		changed string // the block then
		got     map[string]int
	}{
		"hoe, dirt": {"dirt", worn("iron_hoe", 0), func(s *recorded, u used) []protocol.Event {
			return []protocol.Event{turns(u.cell, "farmland"), s.is(u.side()), turns(u.cell, "farmland"), inHandNow(worn("iron_hoe", 1))}
		}, true, true, "farmland", nil},
		"hoe, its last use": {"dirt", worn("iron_hoe", 249), func(s *recorded, u used) []protocol.Event {
			return []protocol.Event{turns(u.cell, "farmland"), s.is(u.side()), inHandNow(protocol.Stack{})}
		}, true, true, "farmland", map[string]int{"iron_hoe": -1}},
		"hoe, stone": {"stone", worn("iron_hoe", 0), (*recorded).refusal, false, false, "", nil},
		"composter without luck": {"composter[level=3]", some(5, "wheat_seeds"), func(s *recorded, u used) []protocol.Event {
			return []protocol.Event{s.is(u.cell), s.is(u.side()), inHandNow(some(4, "wheat_seeds"))}
		}, true, true, "", map[string]int{"wheat_seeds": -1}},
		"composter that is full and not ready": {"composter[level=7]", some(5, "wheat_seeds"), (*recorded).refusal, false, false, "", nil},
		"a cell that is as before in the end": {"dirt", some(1, "stick"), func(s *recorded, u used) []protocol.Event {
			return []protocol.Event{turns(u.cell, "farmland"), turns(u.cell, "dirt")}
		}, false, false, "", nil},
		"lever, the hand stays": {"lever[face=floor,powered=false]", some(3, "stick"), func(s *recorded, u used) []protocol.Event {
			return []protocol.Event{turns(u.cell, "lever[face=floor,powered=true]"), s.is(u.side())}
		}, true, false, "lever", nil},
		"stone, on a composter": {"composter[level=3]", some(5, "stone"), func(s *recorded, u used) []protocol.Event {
			return []protocol.Event{s.is(u.cell), turns(u.side(), "stone"), inHandNow(some(4, "stone"))}
		}, true, true, "", map[string]int{"stone": -1}},
		"cauldron, 3 buckets": {"water_cauldron[level=3]", some(3, "bucket"), func(s *recorded, u used) []protocol.Event {
			return []protocol.Event{turns(u.cell, "cauldron"), s.is(u.side()), inHandNow(some(2, "bucket")),
				protocol.ContainerSetSlot{Slot: bot.FirstRowSlot + 1, Stack: some(1, "water_bucket")}}
		}, true, true, "cauldron", map[string]int{"bucket": -1, "water_bucket": 1}},
		"composter, ready": {"composter[level=8]", some(2, "stick"), func(s *recorded, u used) []protocol.Event {
			return append(s.falls(some(1, "bone_meal"), u.cell), turns(u.cell, "composter[level=0]"), s.is(u.side()))
		}, true, false, "composter", nil},
		"water comes beside it": {"stone", worn("iron_hoe", 0), func(s *recorded, u used) []protocol.Event {
			return append(s.refusal(u), turns(u.side(), "water[level=3]"), turns(u.cell.Offset(0, 0, 1), "fire"))
		}, false, false, "", nil},
		"one more is picked up": {"stone", some(3, "stick"), func(s *recorded, u used) []protocol.Event {
			return append(s.refusal(u), inHandNow(some(4, "stick")))
		}, false, false, "", map[string]int{"stick": 1}},
		"a tree far away grows": {"stone", some(1, "stick"), func(s *recorded, u used) []protocol.Event {
			return append(s.refusal(u), turns(up.Offset(5, 0, 0), "oak_log"))
		}, false, false, "", nil},
	} {
		s := using(t, c.block, c.hold)
		s.Apply(s.falls(some(1, "feather"), besideBot.Offset(0, 1, 2))...) // it lay there before
		clear(s.later)
		s.answers = func(u used) []protocol.Event { return c.answers(s, u) }
		var out *Outcome
		if end := s.run(func(j *bot.Job) {
			out = use{item: itemNamed(c.hold.Name()), cell: besideBot, find: onSide(besideBot, anySide)}.try(j)
		}); end.Reason != "" {
			t.Errorf("%s: %s", what, end.Detail)
			continue
		}
		change, _ := out.at(besideBot)
		name := ""
		if change.After != nil {
			name = change.After.Name
		}
		if out.Worked != c.worked || out.isUsed() != c.isUsed || name != c.changed || !maps.Equal(out.Got, c.got) {
			t.Errorf("%s: worked %v, used %v, %s, %v", what, out.Worked, out.isUsed(), name, out.Got)
		}
		if out.Before != c.hold || len(out.Came) > 0 != (what == "composter, ready") {
			t.Errorf("%s: %+v", what, out)
		}
	}
}

// What was wanted is not what has changed: the stone is beside the composter.
func TestAWrongThingIsNotWhatWasWanted(t *testing.T) {
	s := using(t, "composter[level=3]", some(5, "stone"))
	s.answers = func(u used) []protocol.Event {
		return []protocol.Event{s.is(u.cell), turns(u.side(), "stone"), inHandNow(some(4, "stone"))}
	}
	var out *Outcome
	s.run(func(j *bot.Job) {
		out = useOn(j, itemNamed("stone"), besideBot, anySide, nil, false, becomes(besideBot, func(*blocks.State) bool { return true }))
	})
	if out == nil || out.Worked || !out.isUsed() {
		t.Errorf("%+v", out)
	}
}

// The same cell, and not what was wanted: the first use of a hoe makes only dirt of coarse dirt.
func TestAnotherChangeIsNotWhatWasWanted(t *testing.T) {
	s := using(t, "coarse_dirt", worn("iron_hoe", 0))
	s.answers = func(u used) []protocol.Event {
		return []protocol.Event{turns(u.cell, "dirt"), s.is(u.side()), inHandNow(worn("iron_hoe", 1))}
	}
	for name, want := range map[string]bool{"farmland": false, "dirt": true} {
		testworld.Put(s.Grid, besideBot, "coarse_dirt")
		s.Inventory.Slots[bot.FirstRowSlot] = worn("iron_hoe", 0)
		var out *Outcome
		s.run(func(j *bot.Job) {
			out = useOn(j, itemNamed("iron_hoe"), besideBot, anySide, nil, false, becomes(besideBot, func(state *blocks.State) bool { return state.Name == name }))
		})
		if out == nil || out.Worked != want {
			t.Errorf("%s: %+v", name, out)
		}
	}
}

func TestUseFails(t *testing.T) {
	use := func(item string, cell geom.Cell) func(*bot.Job) {
		return func(j *bot.Job) { useOn(j, itemNamed(item), cell, anySide, nil, false, nil) }
	}
	s := using(t, "stone", some(1, "stick"))
	for what, c := range map[string]struct {
		act    func(*bot.Job)
		reason routine.Reason
	}{
		"the server refuses it":  {use("stick", besideBot), routine.Refused},
		"it has none":            {use("flint_and_steel", besideBot), routine.Missing},
		"under the floor":        {use("stick", geom.Cell{X: 2, Y: -2}), routine.NoPath},
		"a side it does not see": {func(j *bot.Job) { useOn(j, noItem, besideBot, protocol.Down, nil, false, nil) }, routine.NoPath},
	} {
		clicks := len(s.uses)
		if end := s.run(c.act); end.Reason != c.reason {
			t.Errorf("%s: %s %s", what, end.Reason, end.Detail)
		}
		if isClicked := len(s.uses) > clicks; isClicked != (c.reason == routine.Refused) {
			t.Errorf("%s: %v clicks", what, len(s.uses)-clicks)
		}
	}
}

// The side that was asked for, from where the bot sees it, and bent down when it has to be.
func TestUsesOnASide(t *testing.T) {
	s := using(t, "chest", some(1, "stone"))
	s.answers = func(u used) []protocol.Event {
		return []protocol.Event{s.is(u.cell), turns(u.side(), "stone"), inHandNow(protocol.Stack{})}
	}
	end := s.run(func(j *bot.Job) { useOn(j, itemNamed("stone"), besideBot, protocol.East, nil, true, nil) })
	if end.Reason != "" || len(s.uses) != 1 || s.uses[0].face != protocol.East || !s.uses[0].sneaks {
		t.Errorf("%s %+v", end.Detail, s.uses)
	}
}

func TestSetsAState(t *testing.T) {
	turn := func(name string, values ...string) func(s *recorded, u used) []protocol.Event {
		return func(s *recorded, u used) []protocol.Event {
			return []protocol.Event{turns(u.cell, name+"="+values[u.number%len(values)]+"]"), s.is(u.side())}
		}
	}
	for what, c := range map[string]struct {
		block, property, value string
		answers                func(s *recorded, u used) []protocol.Event
		reason                 routine.Reason
		clicks                 int
	}{
		"on":             {"lever[face=floor,powered=false]", "powered", "true", turn("lever[face=floor,powered", "true", "false"), "", 1},
		"already":        {"lever[face=floor,powered=true]", "powered", "true", turn("lever[face=floor,powered", "false"), "", 0},
		"three times":    {"repeater[delay=1]", "delay", "4", turn("repeater[delay", "2", "3", "4", "1"), "", 3},
		"all around":     {"repeater[delay=4]", "delay", "3", turn("repeater[delay", "1", "2", "3", "4"), "", 3},
		"refused":        {"lever[face=floor,powered=false]", "powered", "true", (*recorded).refusal, routine.Refused, 1},
		"no such":        {"stone", "powered", "true", (*recorded).refusal, routine.NotFound, 0},
		"no such value":  {"repeater[delay=1]", "delay", "5", (*recorded).refusal, routine.NotFound, 0},
		"does not reach": {"repeater[delay=1]", "delay", "4", turn("repeater[delay", "2", "1"), routine.Refused, 4},
	} {
		s := using(t, c.block, protocol.Stack{})
		s.answers = func(u used) []protocol.Event { return c.answers(s, u) }
		end := s.run(func(j *bot.Job) { setState(j, besideBot, c.property, c.value, noItem) })
		if end.Reason != c.reason || len(s.uses) != c.clicks {
			t.Errorf("%s: %s %s, %d clicks", what, end.Reason, end.Detail, len(s.uses))
		}
	}
}

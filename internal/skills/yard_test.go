package skills

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// yard is a server that lets the bot dig, gives what falls, and does the clicks in the inventory, as the official one:
// ServerPlayerGameMode, ItemEntity and ServerPlayer. What it says comes in the tick after.
type yard struct {
	*bot.Bot
	t       *testing.T
	sent    []func()
	now     int
	digging *geom.Cell
	since   int
	slots   [46]protocol.Stack // as the server knows them
	cursor  protocol.Stack
	lying   []*thing
	number  int
	broken  []string // logs, in the order
	cut     []geom.Cell
	aborted int
	said    []string

	forbids  bool // to break anything
	dropsNot bool
	throws   func(number int) (at geom.Vec, is bool) // somewhere else
	thrown   int
	refuses  func() bool // to throw
	got      int         // by the commander
	takes    func(at geom.Vec) bool
	eachTick func()
}

type thing struct {
	id    int
	stack protocol.Stack
	at    geom.Vec
	ready int
}

const bossID = 5

// givesWay is the tag "replaceable" of the official server.
var givesWay = strings.Fields(`air water lava short_grass fern dead_bush bush red_shrub short_dry_grass tall_dry_grass seagrass
	tall_seagrass fire soul_fire snow vine glow_lichen resin_clump light tall_grass large_fern structure_void void_air cave_air
	bubble_column warped_roots nether_sprouts crimson_roots leaf_litter hanging_roots`)

var itemType, itemField = func() (int, int) {
	kind := slices.Index(gamedata.Entities, "item")
	return kind, slices.Index(gamedata.EntityFields[kind], "item")
}()

func newYard(t *testing.T, world *grid.Grid, feet, boss geom.Vec) *yard {
	y := &yard{Bot: bot.New("Boss", Basics, Debug, Gathering), t: t, number: 1000}
	y.Apply(protocol.Login{Entity: 1, Dimension: protocol.Dimension{Name: "overworld", MinY: -64}})
	logs := func(names []string) (out []int) {
		for id, name := range names {
			if strings.HasSuffix(name, "_log") || strings.HasSuffix(name, "_wood") {
				out = append(out, id)
			}
		}
		return out
	}
	var blockNames []string
	for i := range gamedata.Blocks {
		blockNames = append(blockNames, gamedata.Blocks[i].Name)
	}
	var gives []int
	for number, name := range blockNames {
		if slices.Contains(givesWay, name) {
			gives = append(gives, number)
		}
	}
	y.Tags = protocol.Tags{"block": {"logs": logs(blockNames), "mineable/axe": logs(blockNames), "replaceable": gives}, "item": {"logs": logs(gamedata.Items)}}
	slices.Sort(y.Tags["item"]["logs"])
	y.Game = protocol.NewGame(y.hear, func(event protocol.Event, err error) { t.Errorf("%T: %v", event, err) })
	y.Grid = world
	y.Apply(protocol.PlayerPosition{Position: feet})
	y.bossComes(boss)
	for range 30 {
		y.tick()
	}
	return y
}

func (y *yard) bossComes(at geom.Vec) {
	y.Apply(protocol.PlayerInfoUpdate{Players: []protocol.PlayerInfo{{UUID: wire.UUID{1}, Name: "Boss"}}},
		protocol.AddEntity{Entity: bossID, UUID: wire.UUID{1}, Type: slices.Index(gamedata.Entities, "player"), Position: at})
}

func (y *yard) bossLeaves() { y.Apply(protocol.RemoveEntities{Entities: []int{bossID}}) }

func (y *yard) bossGoes(at geom.Vec) {
	y.Apply(protocol.EntityPositionSync{Entity: bossID, Position: at})
}

func (y *yard) hear(name string, body []byte) {
	body = slices.Clone(body)
	y.sent = append(y.sent, func() {
		r := wire.NewReader(body)
		switch name {
		case "player_action":
			y.dig(protocol.DigAction(r.VarInt()), r.Position())
		case "container_click":
			r.VarInt()
			r.VarInt()
			slot := int(r.I16())
			y.click(slot, int(r.I8()), r.VarInt())
		case "chat":
			y.said = append(y.said, r.String())
		}
	})
}

func (y *yard) tick() {
	if y.eachTick != nil {
		y.eachTick()
	}
	y.Tick()
	y.now++
	for slot, stack := range y.slots { // what has changed since the last tick
		if y.Inventory.Slots[slot] != stack {
			y.Apply(protocol.ContainerSetSlot{Slot: slot, Stack: stack})
		}
	}
	y.pickUp()
	sent := y.sent
	y.sent = nil
	for _, do := range sent {
		do()
	}
}

func (y *yard) dig(action protocol.DigAction, cell geom.Cell) {
	state := y.Grid.At(cell)
	switch action {
	case protocol.DigStart:
		if hit, ok := y.Grid.Ray(y.Body.Eyes(), geom.Direction(y.Body.Yaw, y.Body.Pitch), reachDistance+0.001, false); !ok || hit.Cell != cell {
			y.t.Errorf("it digs %v and looks at %v", cell, hit)
		}
		if digProgress(y.Bot, state, y.Inventory.Held()) >= 1 {
			y.breaks(cell)
		} else {
			y.digging, y.since = &cell, y.now
		}
	case protocol.DigAbort:
		y.aborted++
		y.digging = nil
	case protocol.DigStop:
		if y.digging == nil || *y.digging != cell || float64(y.now-y.since+1)*digProgress(y.Bot, state, y.Inventory.Held()) < 0.7 {
			y.t.Errorf("it has not dug %v long enough", cell)
		}
		y.digging = nil
		y.breaks(cell)
	}
}

func (y *yard) breaks(cell geom.Cell) {
	if y.forbids {
		return
	}
	name := y.Grid.At(cell).Name
	y.Apply(protocol.BlocksChanged{Changes: []protocol.BlockChange{{Cell: cell, State: 0}}})
	if !strings.HasSuffix(name, "_log") {
		return
	}
	y.broken, y.cut = append(y.broken, name), append(y.cut, cell)
	if y.dropsNot {
		return
	}
	at := cell.Vec().Offset(0.5, 0, 0.5)
	for at.Y > -10 && len(y.Grid.At(at.Cell().Offset(0, -1, 0)).Collision) == 0 {
		at.Y--
	}
	y.drop(protocol.Stack{Item: protocol.ItemNamed(name), Count: 1}, at, 10)
}

func (y *yard) drop(stack protocol.Stack, at geom.Vec, delay int) *thing {
	y.number++
	it := &thing{y.number, stack, at, y.now + delay}
	y.lying = append(y.lying, it)
	y.Apply(protocol.AddEntity{Entity: it.id, Type: itemType, Position: at},
		protocol.SetEntityData{Entity: it.id, Fields: []protocol.Field{{Index: itemField, Value: stack}}})
	return it
}

func (y *yard) dropLog(name string, at geom.Vec) *thing {
	return y.drop(protocol.Stack{Item: protocol.ItemNamed(name), Count: 1}, at, 10)
}

func isNearBody(body, at geom.Vec) bool {
	return max(math.Abs(body.X-at.X), math.Abs(body.Z-at.Z)) < 1.425 && at.Y-body.Y > -0.75 && at.Y-body.Y < 2.3
}

func (y *yard) pickUp() {
	for _, it := range slices.Clone(y.lying) {
		if name := it.stack.Name(); strings.HasSuffix(name, "_log") && y.now > it.ready && it.at.Y > 0 && it.at.Y == math.Floor(it.at.Y) &&
			len(y.Grid.At(it.at.Cell().Offset(0, -1, 0)).Collision) == 0 { // what it lay on has gone
			it.at.Y--
			y.Apply(protocol.EntityPositionSync{Entity: it.id, Position: it.at})
		}
		boss, taker := y.Commander.Entity(), 0
		switch {
		case y.now < it.ready || y.takes != nil && !y.takes(it.at):
		case boss != nil && isNearBody(boss.Position(), it.at):
			taker = bossID
			y.got += it.stack.Count
		case isNearBody(y.Body.Position, it.at) && y.give(it.stack):
			taker = y.ID
		}
		if taker != 0 {
			y.lying = slices.DeleteFunc(y.lying, func(other *thing) bool { return other == it })
			y.Apply(protocol.TakeItemEntity{Entity: it.id, Taker: taker, Count: it.stack.Count}, protocol.RemoveEntities{Entities: []int{it.id}})
		}
	}
}

// give the bot something when there is room for all of it.
func (y *yard) give(stack protocol.Stack) bool {
	for _, isSame := range []bool{true, false} {
		for slot := bot.MainSlot; slot < bot.OffhandSlot; slot++ {
			there := &y.slots[slot]
			if isSame && !there.IsEmpty() && there.Item == stack.Item && there.Count+stack.Count <= 64 || !isSame && there.IsEmpty() {
				*there = protocol.Stack{Item: stack.Item, Count: there.Count + stack.Count}
				return true
			}
		}
	}
	return false
}

func (y *yard) has(slot int, name string, count int) {
	y.slots[slot] = protocol.Stack{Item: protocol.ItemNamed(name), Count: count}
}

// fills all slots with something else.
func (y *yard) fills() {
	for slot := bot.MainSlot; slot < bot.OffhandSlot; slot++ {
		y.has(slot, "dirt", 64)
	}
}

func (y *yard) held(names ...string) (count int) {
	for _, stack := range y.slots {
		if !stack.IsEmpty() && (len(names) == 0 && strings.HasSuffix(stack.Name(), "_log") || slices.Contains(names, stack.Name())) {
			count += stack.Count
		}
	}
	return count
}

func (y *yard) click(slot, button, mode int) {
	switch {
	case mode == bot.Swap:
		other := bot.FirstRowSlot + button
		y.slots[slot], y.slots[other] = y.slots[other], y.slots[slot]
	case mode == bot.Click && slot >= 0:
		y.slots[slot], y.cursor = y.cursor, y.slots[slot]
	case mode == bot.Throw && y.cursor.IsEmpty() && !y.slots[slot].IsEmpty() && (y.refuses == nil || !y.refuses()):
		count := 1
		if button == 1 {
			count = y.slots[slot].Count
		}
		item := y.slots[slot].Item
		if y.slots[slot].Count -= count; y.slots[slot].Count == 0 {
			y.slots[slot] = protocol.Stack{}
		}
		y.throw(protocol.Stack{Item: item, Count: count})
	}
	y.Apply(protocol.ContainerSetContent{Slots: slices.Clone(y.slots[:]), Carried: y.cursor})
}

// throw it from the hand; where it lands the server says later.
func (y *yard) throw(stack protocol.Stack) {
	speed, rise := thrownAt(y.Body.Pitch)
	look := geom.Direction(y.Body.Yaw, 0)
	hand := y.Body.Eyes().Offset(0, -0.3, 0)
	at := landing(&y.Grid.View, hand, geom.Vec{X: look.X * speed, Y: rise, Z: look.Z * speed})
	if y.throws != nil {
		if other, is := y.throws(y.thrown); is {
			at = other
		}
	}
	y.thrown += stack.Count
	it := y.drop(stack, hand, 40)
	it.at = at
	y.Apply(protocol.EntityPositionSync{Entity: it.id, Position: at})
}

// orders what the commander says, and waits for its end.
func (y *yard) orders(line string, ticks int) bot.Outcome {
	y.t.Helper()
	before := len(y.Jobs.History())
	y.Obey(line)
	return y.ends(before, line, ticks)
}

func (y *yard) ends(before int, line string, ticks int) bot.Outcome {
	y.t.Helper()
	skill := strings.TrimPrefix(line, "debug ")
	skill, _, _ = strings.Cut(skill, " ")
	for range ticks {
		y.tick()
		for _, outcome := range y.Jobs.History()[min(before, len(y.Jobs.History())):] {
			if outcome.Skill == skill && outcome.Reason != routine.Cancelled {
				return outcome
			}
		}
	}
	y.t.Fatalf("%s: not at the end after %d ticks, at %v, it has %d, cut %d", line, ticks, y.Body.Position, y.held(), len(y.cut))
	return bot.Outcome{}
}

func (y *yard) wants(outcome bot.Outcome, reason routine.Reason, texts ...string) {
	y.t.Helper()
	if outcome.Reason != reason {
		y.t.Errorf("%q %s instead of %q", outcome.Reason, outcome.Detail, reason)
	}
	for _, text := range texts {
		if !strings.Contains(outcome.Detail, text) {
			y.t.Errorf("%q does not say %q", outcome.Detail, text)
		}
	}
}

// until something is so.
func (y *yard) until(is func() bool, ticks int) {
	y.t.Helper()
	for range ticks {
		if is() {
			return
		}
		y.tick()
	}
	y.t.Fatalf("not after %d ticks, at %v", ticks, y.Body.Position)
}

// ---- what stands there

func box(world *grid.Grid, x0, y0, z0, x1, y1, z1 int, block string) {
	testworld.Fill(world, geom.Cell{X: x0, Y: y0, Z: z0}, geom.Cell{X: x1, Y: y1, Z: z1}, block)
}

func grownLeaves(kind string) string { return kind + "_leaves[distance=1,persistent=false]" }

func growTree(world *grid.Grid, x, z, height int, kind string) {
	box(world, x-1, height-1, z-1, x+1, height+1, z+1, grownLeaves(kind))
	box(world, x, 1, z, x, height, z, kind+"_log[axis=y]")
}

func count(world *grid.Grid, name string) (count int) {
	for _, column := range world.Columns() {
		for x := range 16 {
			for z := range 16 {
				for y := range 20 {
					if world.State(column.X*16+x, y, column.Z*16+z).Name == name {
						count++
					}
				}
			}
		}
	}
	return count
}

func at(x, y, z float64) geom.Vec { return geom.Vec{X: x, Y: y, Z: z} }

var (
	home0 = at(0.5, 1, 0.5)
	boss0 = at(-3.5, 1, 0.5)
)

func (y *yard) String() string {
	return fmt.Sprintf("held %d, cut %d, got %d, lying %d", y.held(), len(y.cut), y.got, len(y.lying))
}

func entityNumber(name string) int { return slices.Index(gamedata.Entities, name) }

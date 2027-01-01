package skills

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// quarry is a server that breaks what the bot digs. What falls lies on the next block below, until the bot is near.
type quarry struct {
	*game
	broken  []brokenBlock
	aborted []geom.Cell
	started []geom.Cell
	next    int  // number of an item
	isAsked bool // for the content of the inventory
}

type brokenBlock struct {
	name string
	cell geom.Cell
}

func cellAt(x, y, z int) geom.Cell { return geom.Cell{X: x, Y: y, Z: z} }

// tagsOfGround are a part of those of the official server, as much as the tests need.
func tagsOfGround() protocol.Tags {
	is := map[string]func(string) bool{
		"mineable/pickaxe": func(n string) bool {
			return strings.HasSuffix(n, "stone") || strings.HasSuffix(n, "_ore") || strings.HasSuffix(n, "_bricks") ||
				slices.Contains([]string{"deepslate", "andesite", "granite", "bedrock", "furnace"}, n)
		},
		"mineable/shovel": func(n string) bool {
			return slices.Contains([]string{"dirt", "grass_block", "gravel", "sand", "mud", "clay", "snow"}, n)
		},
		"incorrect_for_wooden_tool": func(n string) bool {
			return strings.HasSuffix(n, "diamond_ore") || strings.HasSuffix(n, "iron_ore")
		},
		"incorrect_for_stone_tool": func(n string) bool { return strings.HasSuffix(n, "diamond_ore") },
		"replaceable": func(n string) bool {
			return slices.Contains([]string{"air", "cave_air", "water", "lava", "short_grass", "fern", "seagrass", "snow"}, n)
		},
		"flowers": func(n string) bool { return n == "poppy" || n == "flowering_azalea_leaves" },
	}
	tags := map[string][]int{}
	for tag, isIn := range is {
		for number := range gamedata.Blocks {
			if isIn(gamedata.Blocks[number].Name) {
				tags[tag] = append(tags[tag], number)
			}
		}
	}
	return protocol.Tags{"block": tags}
}

func fill(world *grid.Grid, x, y, z, toX, toY, toZ int, block string) {
	testworld.Fill(world, cellAt(x, y, z), cellAt(toX, toY, toZ), block)
}

// meadow is grass, three blocks of earth, and stone below. The feet of the bot are at y 1.
func meadow() *grid.Grid {
	world := testworld.New(2, "grass_block")
	fill(world, -32, -16, -32, 31, -4, 31, "stone")
	fill(world, -32, -3, -32, 31, -1, 31, "dirt")
	return world
}

func openQuarry(t *testing.T, world *grid.Grid, at geom.Cell, tools ...string) *quarry {
	q := &quarry{game: start(t, world, at), next: 1000}
	q.Tags = tagsOfGround()
	for i, tool := range tools {
		q.Inventory.Slots[bot.FirstRowSlot+i] = protocol.Stack{Item: protocol.ItemNamed(tool), Count: 1}
	}
	q.Game = protocol.NewGame(func(name string, body []byte) {
		q.isAsked = q.isAsked || name == "container_click"
		r := wire.NewReader(body)
		if name == "use_item_on" {
			q.place(r)
		}
		if name != "player_action" {
			return
		}
		action, cell := protocol.DigAction(r.VarInt()), r.Position()
		state := q.Grid.At(cell)
		isAtOnce := digProgress(q.Bot, state, q.Inventory.Held()) >= 1
		switch {
		case action == protocol.DigAbort:
			q.aborted = append(q.aborted, cell)
		case action == protocol.DigStart && !isAtOnce:
			q.started = append(q.started, cell)
		default:
			q.breakBlock(cell, state)
		}
	}, func(event protocol.Event, err error) { t.Errorf("%T: %v", event, err) })
	q.EachTick(q.giveWhatIsNear)
	q.EachTick(func() {
		if q.isAsked {
			q.isAsked = false
			q.Apply(protocol.ContainerSetContent{Slots: slices.Clone(q.Inventory.Slots[:]), Carried: q.Inventory.Cursor})
		}
	})
	return q
}

// place what the bot holds beside the block on which it clicks.
func (q *quarry) place(r *wire.Reader) {
	r.VarInt()
	beside, face := r.Position(), protocol.Face(r.VarInt())
	r.Bytes(3*4 + 2) // the point, inside, at the border
	q.Acknowledged = r.VarInt()
	if q.Grid.At(beside).Property("open") != "" {
		q.click(beside)
		return
	}
	stack, cell := &q.Inventory.Slots[bot.FirstRowSlot+q.Inventory.ActiveSlot], beside.Add(normals[face])
	if stack.IsEmpty() || !blockNames[stack.Name()] || len(q.Grid.At(cell).Collision) > 0 || q.Body.Box().Collides(geom.CellBox(cell)) {
		return
	}
	block := stack.Name()
	if block == stairBlock { // it goes up to where who places it looks, by StairBlock of the official game
		sides := []string{"south", "west", "north", "east"}
		block += "[facing=" + sides[int(math.Floor(q.Body.Yaw/90+0.5))&3] + ",half=bottom]"
	}
	testworld.Put(q.Grid, cell, block)
	if stack.Count--; stack.Count == 0 {
		*stack = protocol.Stack{}
	}
}

func (q *quarry) breakBlock(cell geom.Cell, state *blocks.State) {
	q.broken = append(q.broken, brokenBlock{state.Name, cell})
	q.Grid.Change(cell, 0)
	for item, m := range minedItems {
		if !slices.Contains(m.from, state.Name) || !isDroppedWith(q.Bot, state) {
			continue
		}
		for below := q.Grid.At(cell.Offset(0, -1, 0)); !below.IsFull && below != blocks.Unseen; below = q.Grid.At(cell.Offset(0, -1, 0)) {
			cell.Y--
		}
		q.drop(item, cell.Vec().Offset(0.5, 0, 0.5))
	}
}

func (q *quarry) drop(item string, at geom.Vec) *bot.Entity {
	q.next++
	q.Apply(protocol.AddEntity{Entity: q.next, UUID: wire.UUID{byte(q.next), byte(q.next >> 8)},
		Type: gamedata.EntityIDs["item"], Position: at})
	entity := q.Entities.Get(q.next)
	entity.Data["item"] = protocol.Stack{Item: protocol.ItemNamed(item), Count: 1}
	return entity
}

// giveWhatIsNear by Player.aiStep: what touches the body with one block more to the sides and a half up and down. It goes into
// the hand first, by Inventory.getFreeSlot.
func (q *quarry) giveWhatIsNear() {
	body := q.Body.Box()
	body = geom.Box{MinX: body.MinX - 1, MinY: body.MinY - 0.5, MinZ: body.MinZ - 1,
		MaxX: body.MaxX + 1, MaxY: body.MaxY + 0.5, MaxZ: body.MaxZ + 1}
	for _, e := range q.Entities.Near(q.Body.Position, 5) {
		stack, isItem := e.Item()
		at := e.Position()
		if !isItem || !body.Collides(geom.Box{MinX: at.X - 0.125, MinY: at.Y, MinZ: at.Z - 0.125,
			MaxX: at.X + 0.125, MaxY: at.Y + 0.25, MaxZ: at.Z + 0.125}) {
			continue
		}
		q.Apply(protocol.TakeItemEntity{Entity: e.ID, Taker: q.ID, Count: stack.Count},
			protocol.RemoveEntities{Entities: []int{e.ID}})
		slot, ok := q.Inventory.Find(stack.Name())
		if !ok {
			if slot = bot.FirstRowSlot + slices.IndexFunc(q.Inventory.Slots[bot.FirstRowSlot:bot.OffhandSlot], protocol.Stack.IsEmpty); slot < bot.FirstRowSlot {
				slot = bot.MainSlot + slices.IndexFunc(q.Inventory.Slots[bot.MainSlot:], protocol.Stack.IsEmpty)
			}
		}
		stack.Count += q.Inventory.Slots[slot].Count
		q.Inventory.Slots[slot] = stack
	}
}

func (q *quarry) held(item string) int { return q.Inventory.Counts()[item] }

// fromTheGround until the bot has so many. The part for gathering does it better; this is enough to test the source.
func fromTheGround(item string, count int) bot.Order {
	return bot.Order{Skill: "get", Title: "get " + item, Run: func(j *bot.Job) {
		wanted, from := newGround(j.Bot, item)
		failures, lost, end := 0, map[int]bool{}, false
		for {
			j.Tick()
			held := wanted.held(j.Bot)
			if held >= count {
				return
			}
			lying, drops := map[string]int{}, []*bot.Entity{}
			for _, e := range j.Bot.Entities.Near(j.Bot.Body.Position, 16) {
				if stack, ok := e.Item(); ok && wanted.isItem(stack) && !lost[e.ID] {
					lying[stack.Name()] += stack.Count
					drops = append(drops, e)
				}
			}
			failed := routine.Try(func() {
				at, ok := from.nearest(j, lying)
				switch {
				case len(drops) > 0 && (!ok || at.Distance(j.Bot.Body.Position) > 8):
					lost[drops[0].ID] = true // unless it works
					cells := cellsToTakeFrom(path.NewSpace(&j.Bot.Grid.View), drops[0].Position())
					if goals := from.(*groundSource).withWayBack(j)(cells); len(goals) > 0 {
						(&Trip{Goals: goals}).Go(j)
					}
				case !ok:
					end = true
				default:
					from.get(j)
				}
			})
			if end {
				reason, why := from.whyNoMore()
				routine.Fail(reason, "I have %d and %s", held, why)
			}
			if failed == nil {
				failures = 0
			} else if failures++; failures == 5 {
				panic(failed)
			}
		}
	}}
}

func (q *quarry) gets(item string, count, ticks int) bot.Outcome {
	q.t.Helper()
	return q.ends(fromTheGround(item, count), ticks)
}

// comesUp over the way that there is, without digging, to the place or beside it: it may have taken the block there.
func (q *quarry) comesUp(to geom.Cell) {
	q.t.Helper()
	before, goals := len(q.broken), []geom.Cell{}
	for x := -2; x <= 2; x++ {
		for z := -2; z <= 2; z++ {
			goals = append(goals, to.Offset(x, 0, z))
		}
	}
	if outcome := q.ends(trip(goals...), 3000); outcome.Reason != "" || len(q.broken) != before {
		q.t.Errorf("does not come up from %v: %v", q.Body.Position, outcome)
	}
}

func (q *quarry) cells() (out []geom.Cell) {
	for _, b := range q.broken {
		out = append(out, b.cell)
	}
	return out
}

func (q *quarry) wants(outcome bot.Outcome, reason routine.Reason) {
	q.t.Helper()
	if outcome.Reason != reason {
		q.t.Errorf("%q: %s, broken %v", outcome.Reason, outcome.Detail, q.broken)
	}
}

func isBeside(a, b geom.Cell) bool {
	d := a.Sub(b)
	return abs(d.X)+abs(d.Y)+abs(d.Z) == 1
}

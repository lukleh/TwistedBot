package skills

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/physics"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// field is a bot in survival in the middle of a big floor, with everything that is dangerous.
type field struct {
	*game
	attacks []int // who was hit
	digs    int
	bites   int
	wakesUp int

	holdsShield bool
	drawnFor    int   // ticks since it has drawn its bow, 0 when it is not
	looses      []int // the arrows of the last ticks: how long the bow was drawn
}

func newField(t *testing.T) *field { return fieldAt(t, testworld.New(5, "stone"), geom.Cell{Y: 1}) }

func fieldAt(t *testing.T, world *grid.Grid, cell geom.Cell) *field {
	f := &field{game: start(t, world, cell)}
	Safety(f.Bot)
	f.ID = 1 // an arrow says who has shot it
	f.Status.GameMode, f.Status.IsKnown, f.Status.Health, f.Status.Food = bot.Survival, true, 20, 20
	f.Game = protocol.NewGame(func(name string, body []byte) {
		switch name {
		case "attack":
			f.attacks = append(f.attacks, wire.NewReader(body).VarInt())
		case "use_item":
			held := f.Inventory.Held()
			switch {
			case protocol.Hand(wire.NewReader(body).VarInt()) == protocol.OffHand:
				if f.drawnFor > 0 {
					t.Error("it raises its shield and its bow is drawn")
				}
				f.holdsShield = f.Inventory.Slots[bot.OffhandSlot].Name() == aShield
			case !held.IsEmpty() && held.Name() == aBow:
				if f.holdsShield {
					t.Error("it draws its bow and its shield is up")
				}
				f.drawnFor = 1
			default:
				f.bites++
			}
		case "set_carried_item": // that stops the draw
			f.drawnFor = 0
		case "player_action":
			if wire.NewReader(body).VarInt() == 6 { // it lets go
				if f.drawnFor > 0 {
					f.looses = append(f.looses, f.drawnFor-1)
				}
				f.holdsShield, f.drawnFor = false, 0
			} else {
				f.digs++
			}
		case "use_item_on":
			r := wire.NewReader(body)
			r.VarInt()
			f.clicks++
			f.click(r.Position())
			f.Acknowledged++
		}
	}, func(event protocol.Event, err error) { t.Errorf("%T: %v", event, err) })
	return f
}

func (f *field) mob(id int, name string, x, z float64) *bot.Entity {
	return f.mobAt(id, name, geom.Vec{X: x, Y: 1, Z: z})
}

func (f *field) mobAt(id int, name string, at geom.Vec) *bot.Entity {
	f.Apply(protocol.AddEntity{Entity: id, Type: gamedata.EntityIDs[name], Position: at})
	return f.Entities.Get(id)
}

// put an entity elsewhere.
func (f *field) put(e *bot.Entity, at geom.Vec) {
	f.Apply(protocol.EntityPositionSync{Entity: e.ID, Position: at})
}

func (f *field) has(slot int, name string) {
	f.Inventory.Slots[slot] = protocol.Stack{Item: protocol.ItemNamed(name), Count: 1}
}

func (f *field) boss(x, z float64) *bot.Entity {
	f.Apply(protocol.PlayerInfoUpdate{Players: []protocol.PlayerInfo{{UUID: wire.UUID{1}, Name: "Boss"}}},
		protocol.AddEntity{Entity: 5, UUID: wire.UUID{1}, Type: gamedata.EntityIDs["player"], Position: geom.Vec{X: x, Y: 1, Z: z}})
	return f.Entities.Get(5)
}

func (f *field) run(ticks int) {
	for range ticks {
		f.Tick()
	}
}

// chase: the mobs come after the bot at their speed. It returns how near the nearest one has come.
func (f *field) chase(ticks int, mobs ...*bot.Entity) (nearest float64) {
	nearest = math.Inf(1)
	for range ticks {
		f.run(1)
		for _, e := range mobs {
			kind := mobKinds[e.Type]
			if kind == nil {
				kind = &strangerKind
			}
			way := f.Body.Position.Sub(e.Position())
			nearest = min(nearest, way.Size())
			f.put(e, e.Position().Add(way.Mul(min(1, kind.pace(e)/max(way.Size(), 0.01)))))
		}
	}
	return nearest
}

func (f *field) isBusy() bool { // with a danger
	for _, a := range [...]func(*bot.Bot) *bot.Order{defendMyself, guardCommander, findHazard} {
		if a(f.Bot) != nil {
			return true
		}
	}
	return false
}

func (f *field) isDangerous(name string) bool {
	return slices.ContainsFunc(threats(f.Bot, 0, nil), func(o foe) bool { return o.Name == name })
}

// ---- who is a danger

func TestWhoIsADanger(t *testing.T) {
	for _, c := range []struct {
		name      string
		near, far float64
	}{{"zombie", 5, 7}, {"creeper", 6, 8}, {"skeleton", 14, 16}} {
		f := newField(t)
		e := f.mob(20, c.name, 0.5+c.near, 0.5)
		if !f.isDangerous(c.name) {
			t.Error(c.name, "is no danger at", c.near)
		}
		f.put(e, geom.Vec{X: 0.5 + c.far, Y: 1, Z: 0.5})
		if f.isDangerous(c.name) {
			t.Error(c.name, "is a danger at", c.far)
		}
	}
	f := newField(t)
	for i, name := range []string{"cow", "villager", "item", "enderman", "spider", "zombified_piglin"} {
		f.mob(20+i, name, 3.5, 0.5)
	}
	if found := threats(f.Bot, 0, nil); len(found) > 0 {
		t.Error(found[0].Name)
	}
}

// A spider goes for players where it is dark: in the night, and under the ground at any time. In a night of logs 19 of 45 bites
// came from one that the bot thought to be harmless. With a light of 12 it does nothing. An enderman stays calm.
func TestSpiderIsADangerInTheDark(t *testing.T) {
	light := func(f *field, blocks, sky int) {
		section := func(light int) map[int]protocol.LightSection {
			out := make(protocol.LightSection, 2048)
			for i := range out {
				out[i] = byte(light | light<<4)
			}
			return map[int]protocol.LightSection{1: out}
		}
		f.Dimension.HasSky, f.Dimension.MinY = true, 0
		f.Apply(protocol.LevelChunk{Chunk: f.Grid.Chunk(grid.Column{}), Light: protocol.Light{Sky: section(sky), Block: section(blocks)}})
	}
	roof := func(f *field) {
		testworld.Fill(f.Grid, geom.Cell{X: -9, Y: 4, Z: -9}, geom.Cell{X: 15, Y: 4, Z: 9}, "stone")
	}
	night := func(f *field) {
		f.Apply(protocol.SetTime{Clocks: map[string]protocol.Clock{"overworld": {Ticks: 18000}}})
	}
	for name, c := range map[string]struct {
		change   func(f *field)
		isDanger bool
	}{
		"day":                       {func(*field) {}, false},
		"night":                     {night, true},
		"day, under a roof":         {roof, true},
		"day, a roof since then":    {func(f *field) { light(f, 0, 15); roof(f) }, true},
		"day, light of the sky":     {func(f *field) { light(f, 0, 12) }, false},
		"day, in the shade":         {func(f *field) { light(f, 0, 11) }, true},
		"night, light of the sky":   {func(f *field) { night(f); light(f, 0, 15) }, true},
		"night, right at the torch": {func(f *field) { night(f); light(f, 13, 15) }, false},
	} {
		f := newField(t)
		f.mob(20, "spider", 4.5, 0.5)
		f.mob(21, "enderman", 4.5, 3.5)
		if c.change(f); f.isDangerous("spider") != c.isDanger || f.isDangerous("enderman") {
			t.Errorf("%s: the spider %v, the enderman %v", name, f.isDangerous("spider"), f.isDangerous("enderman"))
		}
	}
}

func TestWallHidesAMobAndPlantsDoNot(t *testing.T) {
	for block, isSeen := range map[string]bool{"stone": false, "short_grass": true, "cobweb": true, "torch": true} {
		f := newField(t)
		f.mob(20, "zombie", 4.5, 0.5)
		testworld.Fill(f.Grid, geom.Cell{X: 2, Y: 1, Z: -3}, geom.Cell{X: 2, Y: 4, Z: 3}, block)
		if f.isDangerous("zombie") != isSeen {
			t.Error(block, !isSeen)
		}
	}
}

// Something hides it for a moment, such as a trunk between them. The bot knows that it is still there. It had ended its
// defence every few ticks and begun it anew, neither got away nor hit back, and was shot.
func TestRemembersWhoHasGoneBehindSomething(t *testing.T) {
	f := newField(t)
	f.mob(20, "skeleton", 9.5, 0.5)
	if !f.isDangerous("skeleton") {
		t.Fatal("it does not see it")
	}
	testworld.Fill(f.Grid, geom.Cell{X: 2, Y: 1, Z: -3}, geom.Cell{X: 2, Y: 4, Z: 3}, "stone")
	if f.Ticks += remembersTicks - 1; !f.isDangerous("skeleton") {
		t.Error("it has forgotten it at once")
	}
	if f.Ticks++; f.isDangerous("skeleton") {
		t.Error("it is afraid for ever")
	}
}

// Too weak to fight, among trunks, with a skeleton that comes after it. One flight is one defence, and not a new one each
// time that a trunk is between them.
func TestRunsAwayInOneGoAmongTrunks(t *testing.T) {
	random, begins, worlds, shots := rand.New(rand.NewPCG(3, 3)), 0, 8, 0
	for range worlds {
		f := newField(t)
		for range 90 {
			at := geom.Cell{X: random.IntN(40) - 20, Y: 1, Z: random.IntN(40) - 20}
			if at.Distance(geom.Cell{Y: 1}) > 1.5 && at.Distance(geom.Cell{X: 9, Y: 1}) > 1.5 {
				testworld.Fill(f.Grid, at, at.Offset(0, 4, 0), "stone")
			}
		}
		f.Status.Health = 7
		e := f.mob(20, "skeleton", 9.5, 0.5)
		f.Jobs.Give(bot.Order{Skill: "walk", Title: "walk", Run: func(j *bot.Job) { // past it, there and back
			for x := 19; ; x = -x {
				routine.Try(func() { (&Trip{Goals: []geom.Cell{{X: x, Y: 1, Z: 21}, {X: x, Y: 1, Z: -21}}}).Go(j) })
				j.Tick()
			}
		}})
		for tick := range 600 {
			f.run(1)
			way := f.Body.Position.Sub(e.Position())
			if way.Size() > 9 {
				next := e.Position().Add(way.Normalized().Mul(0.12))
				if f.Grid.IsFree(geom.BodyBox(next, 1.99, 0.3)) {
					f.put(e, next)
				}
			}
			if tick%30 == 0 && sees(&f.Grid.View, f.Body.Eyes(), e.Position(), mobKinds[e.Type]) && way.Size() < 15 {
				shots++
			}
		}
		for _, outcome := range f.Jobs.History() {
			if outcome.Order.Skill == "defend" {
				begins++
			}
		}
	}
	t.Log(begins, "defences and", shots, "shots in", worlds, "worlds")
	if begins > 5*worlds { // it was 351 with 8 of them
		t.Error("it began its defence", begins, "times in", worlds, "worlds")
	}
}

func (f *field) hitBy(id int) { f.Apply(protocol.DamageEvent{Entity: f.ID, Attacker: id, Direct: id}) }

// Whoever hits the bot is a danger for a while, also when the server has not sent its health because it is usual.
func TestWhoHasHitTheBot(t *testing.T) {
	for name, isDanger := range map[string]bool{"polar_bear": true, "wolf": true, "spider": true, "player": false, "tnt": false} {
		f := newField(t)
		f.mob(20, name, 2.5, 0.5)
		if f.isDangerous(name) {
			t.Error(name, "has done nothing")
		}
		f.hitBy(20)
		if f.isDangerous(name) != isDanger {
			t.Error(name, !isDanger)
		}
		f.Ticks += afraidTicks
		if f.isDangerous(name) {
			t.Error(name, "it was long ago")
		}
	}
}

// The number of somebody who has hit the bot can belong to a peaceful one later.
func TestForgetsWhoIsGone(t *testing.T) {
	for _, end := range []protocol.Event{protocol.RemoveEntities{Entities: []int{20}}, protocol.Respawn{Dimension: protocol.Dimension{Name: "overworld"}}} {
		f := newField(t)
		f.mob(20, "wolf", 2.5, 0.5)
		f.hitBy(20)
		f.Apply(end)
		if n := len(dangersOf(f.Bot).known); n > 0 {
			t.Errorf("%T: it remembers %d", end, n)
		}
		if f.mob(20, "wolf", 2.5, 0.5); f.isDangerous("wolf") {
			t.Errorf("%T: another wolf", end)
		}
	}
}

func TestBearWithACub(t *testing.T) {
	for _, c := range []struct {
		bear, cub float64
		isDanger  bool
	}{{10, 14, true}, {10, 18, true}, {10, 20, false}, {13, 14, false}, {10, 0, false}} {
		f := newField(t)
		f.mob(20, "polar_bear", c.bear, 0.5)
		if c.cub > 0 {
			f.mob(21, "polar_bear", c.cub, 0.5).Data["baby"] = true
		}
		if f.isDangerous("polar_bear") != c.isDanger {
			t.Error(c)
		}
	}
	f := newField(t)
	bear := f.mob(20, "polar_bear", 10, 0.5)
	f.mob(21, "polar_bear", 12, 0.5).Data["baby"] = true
	if nearest := f.chase(200, bear); nearest < 4 {
		t.Error("the bear came as near as", nearest)
	}
}

// ---- how strong the bot is

func TestBestWeapon(t *testing.T) {
	for _, c := range []struct {
		items []string
		want  weapon
	}{
		{nil, weapon{"", 1, 5}}, {[]string{"oak_log", "bread"}, weapon{"", 1, 5}},
		{[]string{"wooden_sword", "iron_sword", "stone_sword"}, weapon{"iron_sword", 6, 13}},
		{[]string{"wooden_pickaxe", "stone_axe"}, weapon{"stone_axe", 9, 25}},
	} {
		var items []protocol.Stack
		for _, name := range c.items {
			items = append(items, protocol.Stack{Item: protocol.ItemNamed(name), Count: 1})
		}
		if got := bestWeapon(items); got != c.want {
			t.Error(c.items, got)
		}
	}
}

func TestWhenItFights(t *testing.T) {
	for _, c := range []struct {
		item   string
		mobs   []string
		health float64
		wins   bool
	}{
		{"iron_sword", []string{"zombie"}, 20, true},
		{"iron_sword", []string{"zombie"}, 7, false},
		{"iron_sword", []string{"zombie", "zombie", "zombie"}, 20, true},
		{"iron_sword", []string{"zombie", "zombie", "zombie", "zombie", "zombie"}, 20, false},
		{"oak_log", []string{"zombie"}, 20, false},
		{"oak_log", []string{"silverfish"}, 20, true},
		{"iron_sword", []string{"creeper"}, 20, true},
		{"iron_sword", []string{"creeper"}, 10, false},
		{"oak_log", []string{"creeper"}, 20, false},
		{"iron_sword", []string{"silverfish", "creeper"}, 20, true},
		{"iron_sword", []string{"skeleton"}, 20, true},
		{"oak_log", []string{"zombie", "skeleton"}, 20, false},
	} {
		f := newField(t)
		f.has(bot.FirstRowSlot, c.item)
		f.Status.Health = c.health
		for i, name := range c.mobs {
			f.mob(20+i, name, 3.5, 0.5)
		}
		if got := canWin(f.Bot, threats(f.Bot, 0, nil)); got != c.wins {
			t.Error(c, got)
		}
	}
}

// On the server it went for a skeleton 13 blocks away with bare hands and 20 health, and thought that it would lose 10. It
// lost 18, and the skeleton was still alive.
func TestGoesForAnArcherOnlyWithAWeapon(t *testing.T) {
	for _, c := range []struct {
		item string
		wins bool
	}{{"oak_log", false}, {"wooden_sword", true}, {"iron_sword", true}} {
		f := newField(t)
		f.has(bot.FirstRowSlot, c.item)
		f.mob(20, "skeleton", 13.9, 0.5)
		if got := chanceOf(f.Bot, threats(f.Bot, 0, nil)); got.wins != c.wins {
			t.Errorf("%+v: %+v", c, got)
		}
	}
}

// [CombatRules.getDamageAfterAbsorb] Iron armour has 15 points, a zombie does 3: 3 * (1 - (15 - 3/2)/25) = 1.38.
func TestArmour(t *testing.T) {
	f := newField(t)
	for i, name := range []string{"iron_helmet", "iron_chestplate", "iron_leggings", "iron_boots"} {
		f.has(5+i, name)
	}
	if left := afterArmour(f.Bot, 3); math.Abs(left-1.38) > 1e-6 {
		t.Error(left)
	}
}

// ---- fighting

func TestWaitsBetweenTwoBlows(t *testing.T) {
	f := newField(t)
	f.has(bot.FirstRowSlot, "iron_sword")
	f.mob(20, "zombie", 2.5, 0.5)
	f.run(8)
	if len(f.attacks) != 1 {
		t.Fatal(f.attacks)
	}
	f.run(5)
	if len(f.attacks) != 1 {
		t.Error("too soon", f.attacks)
	}
	f.run(8)
	if len(f.attacks) != 2 {
		t.Error("too late", f.attacks)
	}
}

// It does not wait until the mob comes: in a night of logs it stood for 3000 ticks because of that. This one stands still, and
// it is 2.5 blocks to where the bot can hit it.
func TestGoesToMeetAZombie(t *testing.T) {
	f := newField(t)
	f.has(bot.FirstRowSlot, "iron_sword")
	f.mob(20, "zombie", 6, 0.5)
	if f.run(25); len(f.attacks) == 0 {
		t.Error("it is still at", f.Body.Position)
	}
}

// server of the health of mobs: a blow throws them back and the last one kills them. They hit who is in their reach.
func (f *field) fightOut(ticks int, damage int, mobs ...*bot.Entity) (hits int) {
	health, wait := map[int]int{}, map[int]int{}
	for range ticks {
		seen := len(f.attacks)
		f.chase(1, mobs...)
		for _, e := range mobs {
			kind := mobKinds[e.Type]
			way := e.Position().Sub(f.Body.Position)
			if slices.Contains(f.attacks[seen:], e.ID) {
				if health[e.ID] += damage; health[e.ID] >= int(kind.health) {
					f.Apply(protocol.RemoveEntities{Entities: []int{e.ID}})
					mobs = slices.DeleteFunc(slices.Clone(mobs), func(o *bot.Entity) bool { return o == e })
					continue
				}
				f.put(e, e.Position().Add(geom.Vec{X: way.X, Z: way.Z}.Normalized()))
			}
			gap := max(math.Abs(way.X), math.Abs(way.Z)) - 0.6
			if wait[e.ID]--; wait[e.ID] <= 0 && gap < clawReach && !kind.shoots {
				hits++
				wait[e.ID] = mobAttackTicks
			}
		}
	}
	if len(mobs) > 0 {
		f.t.Errorf("%d are left", len(mobs))
	}
	return hits
}

// On a real server three zombies hit the Python bot once.
func TestKeepsOffWhileItFights(t *testing.T) {
	for count := 1; count <= 3; count++ {
		f := newField(t)
		f.has(bot.FirstRowSlot, "iron_sword")
		var mobs []*bot.Entity
		for i := range count {
			mobs = append(mobs, f.mob(20+i, "zombie", 5.5, float64(2*i)-1.5))
		}
		if hits := f.fightOut(400, 6, mobs...); hits > count-1 {
			t.Errorf("%d zombies: %d hits", count, hits)
		}
	}
}

func TestGoesToAnArcher(t *testing.T) {
	f := newField(t)
	f.has(bot.FirstRowSlot, "iron_sword")
	f.mob(20, "skeleton", 12.5, 0.5)
	for range 120 {
		if f.run(1); len(f.attacks) > 0 {
			return
		}
	}
	t.Error("it did not get to it:", f.Body.Position)
}

// An arrow is aimed at where the bot was: at 1.6 blocks a tick it needs six ticks for ten blocks.
func TestStepsOutOfTheWayOfAnArrow(t *testing.T) {
	f := newField(t)
	f.has(bot.FirstRowSlot, "iron_sword")
	f.mob(20, "skeleton", 12.5, 0.5)
	f.run(3)
	at := geom.Vec{X: 12.2, Y: 2.7, Z: 0.5}
	way := f.Body.Position.Offset(0, 0.6, 0).Sub(at)
	shot := arrow{at: at, velocity: way.Offset(0, math.Hypot(way.X, way.Z)*0.2, 0).Normalized().Mul(arrowSpeed)}
	f.Apply(protocol.AddEntity{Entity: 30, Type: gamedata.EntityIDs["arrow"], Position: shot.at, Velocity: shot.velocity})
	still := shot
	wouldHit := false
	box := f.Body.Box()
	for range 12 {
		if f.run(1); shot.hitsNow(f.Body.Box(), 0) {
			t.Error("it was hit at", f.Body.Position)
		}
		wouldHit = wouldHit || still.hitsNow(box, 0)
		shot, still = shot.next(), still.next()
	}
	if !wouldHit {
		t.Error("the arrow does not go to the bot")
	}
}

func TestWaitsForNobodyWhoCannotCome(t *testing.T) {
	for _, item := range []string{"iron_sword", "oak_log"} {
		f := newField(t)
		testworld.Fill(f.Grid, geom.Cell{X: 4, Y: 1, Z: -1}, geom.Cell{X: 6, Y: 1, Z: 1}, "oak_fence")
		testworld.Put(f.Grid, geom.Cell{X: 5, Y: 1}, "air")
		f.mob(20, "zombie", 5.5, 0.5)
		f.has(bot.FirstRowSlot, item)
		done := 0
		f.Jobs.Give(bot.Order{Skill: "work", Title: "work", Run: func(j *bot.Job) {
			for {
				done++
				j.Tick()
			}
		}})
		f.run(300)
		if done < 280 {
			t.Error(item, "the order had only", done, "ticks")
		}
	}
}

// ---- running away

func TestRunsUntilTheyForgetIt(t *testing.T) {
	for name, safe := range map[string]float64{"creeper": 16, "zombie": 35} {
		f := newField(t)
		e := f.mob(20, name, 6, 0.5)
		nearest := f.chase(250, e)
		if away := f.Body.Position.Distance(e.Position()); away < safe || nearest < 4 {
			t.Error(name, "is at", away, "and was at", nearest)
		}
		if f.isBusy() {
			t.Error("still runs from the", name)
		}
	}
}

// Its hunger does not let it sprint, but it is faster than they are all the same.
func TestSprintsAwayUnlessItIsHungry(t *testing.T) {
	for food, fastest := range map[int]float64{20: 0.28, 6: 0.2159} {
		f := newField(t)
		f.Status.Food = food
		f.mob(20, "creeper", 5.5, 0.5)
		most := 0.0
		for range 60 {
			before := f.Body.Position
			f.run(1)
			most = max(most, f.Body.Position.Distance(before))
		}
		if math.Abs(most-fastest) > 0.003 {
			t.Error(food, most)
		}
	}
}

func TestDoesNotStopOnItsWay(t *testing.T) {
	f := newField(t)
	e := f.mob(20, "creeper", 4, 0.5)
	f.chase(15, e)
	for tick := range 80 {
		before := f.Body.Position
		if f.chase(1, e); f.Body.Position.Distance(before) < 0.2 {
			t.Error("slow after", tick)
		}
	}
}

func TestDoesNotRunOverTheEdge(t *testing.T) {
	world := testworld.New(5, "")
	testworld.Fill(world, geom.Cell{X: -12}, geom.Cell{X: 6}, "stone")
	f := fieldAt(t, world, geom.Cell{Y: 1})
	f.mob(20, "creeper", 4.5, 0.5)
	f.run(200)
	if f.Body.Position.Y != 1 || f.Body.Position.X > -4 {
		t.Error(f.Body.Position)
	}
}

func TestDoesNotRunIntoTheWater(t *testing.T) {
	for _, name := range []string{"creeper", "zombie"} {
		f := newField(t)
		testworld.Fill(f.Grid, geom.Cell{X: -14, Z: -6}, geom.Cell{X: -3, Z: 6}, "water")
		e := f.mob(20, name, 5.5, 0.5)
		for range 300 {
			if f.chase(1, e); f.Body.Position.Y < 0.9 {
				t.Fatal(name, f.Body.Position)
			}
		}
	}
}

func TestHitsWhenThereIsNoWayOut(t *testing.T) {
	f := newField(t)
	testworld.Fill(f.Grid, geom.Cell{X: -1, Y: 1, Z: -1}, geom.Cell{X: 3, Y: 3, Z: 1}, "stone")
	testworld.Fill(f.Grid, geom.Cell{X: 0, Y: 1}, geom.Cell{X: 2, Y: 2}, "air")
	f.mob(20, "creeper", 2.5, 0.5)
	f.run(40)
	if len(f.attacks) == 0 {
		t.Error("it did nothing")
	}
}

// Two of them at both sides, also when it stands between them in the same cell.
func TestDoesNotRunToAnotherMob(t *testing.T) {
	for _, x := range [][2]float64{{2.5, -2.5}, {0.9, 0.1}} {
		f := newField(t)
		one, two := f.mob(20, "creeper", x[0], 0.5), f.mob(21, "creeper", x[1], 0.4)
		f.run(50)
		if away := min(f.Body.Position.Distance(one.Position()), f.Body.Position.Distance(two.Position())); away < 6 {
			t.Error(x, away)
		}
	}
}

// In a corridor another one comes in its way.
func TestDoesNotRunThroughAMob(t *testing.T) {
	for _, x := range []float64{0.02, 0.45, -0.2} {
		f := newField(t)
		for _, z := range []int{-1, 1} {
			testworld.Fill(f.Grid, geom.Cell{X: -20, Y: 1, Z: z}, geom.Cell{X: 10, Y: 3, Z: z}, "stone")
		}
		f.Body.Position.X = 3.85
		f.mob(20, "creeper", 6.5, 0.5)
		for f.Body.Position.X >= 1.3 {
			f.run(1)
		}
		f.mob(21, "creeper", x-0.4, 0.5)
		for range 60 {
			if f.run(1); f.Body.Position.X < x {
				t.Fatal(x, "it is at", f.Body.Position)
			}
		}
	}
}

// Behind a corner an archer does not see it. Before, the bot ran 20 blocks in front of the bow.
func TestTakesCoverFromAnArcher(t *testing.T) {
	f := newField(t)
	testworld.Fill(f.Grid, geom.Cell{X: 0, Y: 1, Z: 3}, geom.Cell{X: 1, Y: 3, Z: 12}, "stone")
	f.Status.Health = 8 // too weak to go for it
	skeleton := f.mob(20, "skeleton", 11.5, 1.5)
	f.run(50)
	if sees(&f.Grid.View, f.Body.Eyes(), skeleton.Position(), mobKinds[skeleton.Type]) || f.Body.Position.Distance(skeleton.Position()) > 18 {
		t.Error(f.Body.Position)
	}
}

// inCover is a weak bot that has run from a skeleton into a niche. The skeleton waits around the corner with its bow drawn,
// and sees the bot when that steps out.
func inCover(t *testing.T, food int) (f *field, skeleton *bot.Entity) {
	f = fieldAt(t, testworld.New(5, "stone"), geom.Cell{X: -3, Y: 1})
	testworld.Fill(f.Grid, geom.Cell{X: -2, Y: 1, Z: -6}, geom.Cell{X: 4, Y: 3, Z: 9}, "stone")
	testworld.Fill(f.Grid, geom.Cell{X: -2, Y: 1}, geom.Cell{X: -2, Y: 2}, "air")
	f.Status.Health, f.Status.Food = 4, food
	skeleton = f.mob(20, "skeleton", -4.5, 8.5)
	for range 40 {
		if f.run(1); !f.seesIt(skeleton) && f.Body.Position.X > -2 {
			skeleton.Data["living_entity_flags"] = usesItem
			return f, skeleton
		}
	}
	t.Fatal("it does not go into the niche but to", f.Body.Position)
	return nil, nil
}

// seesIt is whether the bot and the mob see each other.
func (f *field) seesIt(e *bot.Entity) bool {
	return sees(&f.Grid.View, f.Body.Eyes(), e.Position(), mobKinds[e.Type])
}

// It stepped out of its cover and back, from an arrow that could not hit it there or only to be further away. So the archer
// was in sight again every 3 seconds, and the flight went on for minutes.
func TestStandsStillInCover(t *testing.T) {
	f, skeleton := inCover(t, 20)
	ticks := 0
	for ; ticks < 100 && f.isBusy(); ticks++ {
		if f.run(1); f.seesIt(skeleton) {
			t.Fatal("it stepped out to", f.Body.Position, "after", ticks)
		}
	}
	if ticks == 100 {
		t.Error("the flight has not ended")
	}
}

// While it runs, the archer may be just behind the corner. A bot that began a meal each time that it was out of sight was
// shot more.
func TestEatsInCoverAfterTheFlight(t *testing.T) {
	f, skeleton := inCover(t, 10)
	f.Need("hunger", true, hunger)
	f.has(bot.FirstRowSlot, "porkchop")
	for ticks := 0; f.isBusy(); ticks++ {
		if f.run(1); f.bites > 0 || f.seesIt(skeleton) || ticks == 100 {
			t.Fatal("during the flight:", f.bites, f.Body.Position, ticks)
		}
	}
	if f.run(10); f.bites != 1 || f.seesIt(skeleton) {
		t.Error("after it:", f.bites, f.Body.Position)
	}
}

func TestRunsFromWhoShootsFromAfar(t *testing.T) {
	f := newField(t)
	e := f.mob(20, "blaze", 19.5, 0.5)
	f.hitBy(20)
	f.run(60)
	if away := f.Body.Position.Distance(e.Position()); away < 22 {
		t.Error(away)
	}
}

// The way goes around where somebody waits who has not noticed the bot.
func TestWayKeepsAwayFromMobs(t *testing.T) {
	f := newField(t)
	f.mob(20, "creeper", 14.5, 0.5)
	f.Jobs.Give(trip(geom.Cell{X: 28, Y: 1}))
	for range 400 {
		if f.run(1); f.Body.Position.Distance(f.Entities.Get(20).Position()) < 6.5 {
			t.Fatal("it went to", f.Body.Position)
		}
	}
	f.wantsAt(geom.Cell{X: 28, Y: 1})
}

// ---- the commander

func TestKillsWhatComesNearTheCommander(t *testing.T) {
	f := newField(t)
	f.has(bot.FirstRowSlot, "iron_sword")
	f.boss(10.5, 0.5)
	zombie := f.mob(20, "zombie", 18.5, 0.5)
	for range 200 {
		if f.run(1); len(f.attacks) >= 2 {
			break
		}
	}
	if len(f.attacks) < 2 || f.Body.Position.Distance(zombie.Position()) > 4 {
		t.Error(f.attacks, f.Body.Position)
	}
}

func TestWhatItGoesForToHelpTheCommander(t *testing.T) {
	names := func(f *field) (out []string) {
		for _, m := range monstersAtCommander(f.Bot) {
			out = append(out, m.Name)
		}
		return out
	}
	for change, found := range map[string]int{"": 1, "far": 0, "creative": 0, "dead": 0, "hidden": 0, "no weapon": 0, "weak": 0, "witch": 0, "spider in the light": 0} {
		f := newField(t)
		f.has(bot.FirstRowSlot, "iron_sword")
		f.boss(10.5, 0.5)
		at := geom.Vec{X: 18.5, Y: 1, Z: 0.5}
		zombie := f.mobAt(20, "zombie", at)
		switch change {
		case "far":
			f.put(zombie, at.Offset(10, 0, 0))
		case "creative":
			f.Apply(protocol.PlayerInfoUpdate{Players: []protocol.PlayerInfo{{UUID: wire.UUID{1}, Name: "Boss", GameMode: 1}}})
		case "dead":
			zombie.Data["health"] = 0.0
		case "hidden":
			testworld.Fill(f.Grid, geom.Cell{X: 15, Y: 1, Z: -20}, geom.Cell{X: 15, Y: 5, Z: 20}, "stone")
		case "no weapon":
			f.Inventory.Slots[bot.FirstRowSlot] = protocol.Stack{}
		case "weak":
			f.Status.Health = 6
		case "witch":
			f.mobAt(20, "witch", at)
		case "spider in the light":
			f.mobAt(20, "spider", at)
		}
		if got := names(f); len(got) != found {
			t.Errorf("%q: %v", change, got)
		}
	}
	f := newField(t)
	f.has(bot.FirstRowSlot, "iron_sword")
	f.boss(10.5, 0.5)
	f.mob(20, "zombie", 1.5, 9.5)
	f.mob(21, "husk", 13.5, 0.5)
	if got := names(f); !slices.Equal(got, []string{"husk", "zombie"}) {
		t.Error("the nearest to the commander first:", got)
	}
}

// A mob goes for who has hit it. So they let go of the commander.
func TestHitsEachOneFirst(t *testing.T) {
	f := newField(t)
	f.has(bot.FirstRowSlot, "iron_sword")
	f.boss(2.5, 0.5)
	for i, z := range []float64{-0.7, 0.5, 1.7} {
		f.mob(20+i, "zombie", 2.8, z)
	}
	f.run(12)
	if len(f.attacks) < 3 {
		t.Fatal(f.attacks)
	}
	first := slices.Sorted(slices.Values(f.attacks[:3]))
	if !slices.Equal(first, []int{20, 21, 22}) {
		t.Error(first)
	}
}

func TestLeavesOneThatItCannotGetTo(t *testing.T) {
	f := newField(t)
	f.has(bot.FirstRowSlot, "iron_sword")
	f.boss(10.5, 0.5)
	testworld.Fill(f.Grid, geom.Cell{X: 18, Y: 1}, geom.Cell{X: 18, Y: 4}, "stone")
	f.mobAt(20, "zombie", geom.Vec{X: 18.5, Y: 5, Z: 0.5})
	f.run(60)
	if len(monstersAtCommander(f.Bot)) > 0 {
		t.Error("it tries again and again")
	}
}

// Two zombies stood 9 blocks from the bot and came no nearer. It was at the end of a tunnel with 20 health and waited for them
// for three hours. It waited in the same way with a sword, for one behind fences, who could have gone around them. Who does not come is no danger until it does,
// and who is right beside the bot always is.
func TestDoesNotWaitForWhoDoesNotCome(t *testing.T) {
	for _, item := range []string{"oak_log", "iron_sword"} {
		f := newField(t)
		f.has(bot.FirstRowSlot, item)
		if item == "oak_log" {
			f.boxedIn()
		} else {
			testworld.Fill(f.Grid, geom.Cell{X: 2, Y: 1, Z: -3}, geom.Cell{X: 2, Y: 1, Z: 3}, "oak_fence")
		}
		e := f.mob(20, "zombie", 6.2, 0.5)
		for tick := range 120 {
			f.run(1)
			f.put(e, geom.Vec{X: 6.2 + 0.03*float64(tick%3), Y: 1, Z: 0.5}) // it is stuck and presses on
			if isBusy := f.isBusy(); tick < 15 && !isBusy || tick > 60 && isBusy {
				t.Fatalf("%s: after %d ticks it is in a fight: %v", item, tick, isBusy)
			}
		}
		if f.put(e, geom.Vec{X: 5.4, Y: 1, Z: 0.5}); !f.isBusy() {
			t.Error(item, "it comes, and the bot does not care")
		}
		f.Body.Position = e.Position().Offset(-1.5, 0, 0)
		for range 60 {
			if f.run(1); !f.isBusy() && f.Body.Position.Distance(e.Position()) < 2 {
				t.Fatal(item, "it is right beside the bot, which does not care")
			}
		}
	}
}

// In a log of a night a creeper was behind the bot for 27 ticks, as near as 0.7 blocks, and the bot ran on without a blow. Its
// feet go on while it hits. It does not stop for that, and hits a second one too that is not the nearest.
func TestHitsWhoIsBesideItsWay(t *testing.T) {
	for _, names := range [][]string{{"creeper"}, {"zombie"}, {"zombie", "creeper"}} {
		f := newField(t)
		f.has(bot.FirstRowSlot, "iron_sword")
		f.Status.Health = 6
		var mobs []*bot.Entity
		for i, name := range names {
			mobs = append(mobs, f.mob(20+i, name, -4.5, 0.5+float64(i)))
		}
		f.run(15)
		for i, e := range mobs {
			f.put(e, f.Body.Position.Offset(-1.9-0.3*float64(i), 0, 0))
		}
		at, last := f.Body.Position, mobs[len(mobs)-1].ID
		f.run(3)
		if !slices.Equal(f.attacks, []int{last}) {
			t.Error(names, "it has hit", f.attacks)
		}
		if f.run(7); f.Body.Position.Distance(at) < 1.5 {
			t.Error(names, "it has only got to", f.Body.Position, "from", at)
		}
	}
}

// An archer on a pillar, without a bow. In a log of a night the bot took one step to it and one back in turns, for a minute, and
// lost 16 health. It remembers that there is no way, and goes behind the wall.
func TestTakesCoverFromAnArcherThatItCannotGetTo(t *testing.T) {
	f := newField(t)
	f.has(bot.FirstRowSlot, "iron_sword")
	testworld.Fill(f.Grid, geom.Cell{X: 8, Y: 1}, geom.Cell{X: 8, Y: 3}, "stone")
	testworld.Fill(f.Grid, geom.Cell{X: -4, Y: 1, Z: -4}, geom.Cell{X: -4, Y: 4, Z: 4}, "stone")
	e := f.mobAt(20, "skeleton", geom.Vec{X: 8.5, Y: 4, Z: 0.5})
	turns, goes := 0, 0.0
	for range 80 {
		before := f.Body.Position.X
		f.run(1)
		if step := f.Body.Position.X - before; step*goes < 0 {
			turns, goes = turns+1, step
		} else if step != 0 {
			goes = step
		}
	}
	if turns > 10 || sees(&f.Grid.View, f.Body.Eyes(), e.Position(), mobKinds[e.Type]) {
		t.Errorf("it has turned round %d times and is at %v", turns, f.Body.Position)
	}
}

// As on the official server: the cover is further away than the 15 blocks from which an archer shoots, and on the way there the
// bot took it for harmless, stood still in the open and was hit.
func TestGoesAllTheWayToTheCover(t *testing.T) {
	f := newField(t)
	f.has(bot.FirstRowSlot, "iron_sword")
	testworld.Fill(f.Grid, geom.Cell{X: 9, Y: 1}, geom.Cell{X: 9, Y: 4}, "stone")
	testworld.Fill(f.Grid, geom.Cell{X: -5, Y: 1, Z: -4}, geom.Cell{X: -5, Y: 4, Z: 4}, "stone")
	e := f.mobAt(20, "skeleton", geom.Vec{X: 9.5, Y: 5, Z: 0.5})
	f.run(60)
	if sees(&f.Grid.View, f.Body.Eyes(), e.Position(), mobKinds[e.Type]) {
		t.Error("the archer sees it at", f.Body.Position)
	}
}

// It jumps down, and there is a way to it.
func TestGoesToAnArcherThatHasComeDown(t *testing.T) {
	f := newField(t)
	f.has(bot.FirstRowSlot, "iron_sword")
	testworld.Fill(f.Grid, geom.Cell{X: 8, Y: 1}, geom.Cell{X: 8, Y: 3}, "stone")
	e := f.mobAt(20, "skeleton", geom.Vec{X: 8.5, Y: 4, Z: 0.5})
	f.run(10)
	if canWin(f.Bot, threats(f.Bot, 0, nil)) {
		t.Error("it goes for an archer to whom it has no way")
	}
	f.put(e, geom.Vec{X: 5.5, Y: 1, Z: 0.5})
	if !canWin(f.Bot, threats(f.Bot, 0, nil)) {
		t.Error("it still thinks that there is no way")
	}
}

// One blow, and then further than 7 blocks from it before its 30 ticks are over.
func TestLeavesACreeperWhenItSwells(t *testing.T) {
	f := newField(t)
	f.has(bot.FirstRowSlot, "iron_sword")
	f.boss(10.5, 0.5)
	creeper := f.mob(20, "creeper", 13.5, 0.5)
	for range 120 {
		if f.run(1); len(f.attacks) > 0 {
			break
		}
	}
	if away := f.Body.Position.Distance(creeper.Position()); len(f.attacks) == 0 || away < swellFrom {
		t.Fatal(f.attacks, away)
	}
	creeper.Data["swell_dir"] = 1
	f.run(29)
	if away := f.Body.Position.Distance(creeper.Position()); away < 7 || len(f.attacks) != 1 {
		t.Error(f.attacks, away)
	}
}

// It swells at the commander. A blow makes it go for the bot, so running away from it first would be wrong.
func TestHitsACreeperThatSwellsAtTheCommander(t *testing.T) {
	f := newField(t)
	f.has(bot.FirstRowSlot, "iron_sword")
	f.boss(4.5, 0.5)
	creeper := f.mob(20, "creeper", 7, 0.5)
	creeper.Data["swell_dir"] = 1
	f.run(20)
	if len(f.attacks) != 1 {
		t.Fatal(f.attacks, f.Body.Position)
	}
	f.run(12)
	if away := f.Body.Position.Distance(creeper.Position()); away < explosionEnds {
		t.Error("it is still at", away)
	}
}

// To the right is a mob right beside the way, and a lot of room behind it. To the left the corridor ends.
func TestFlightDoesNotLeadPastAMob(t *testing.T) {
	f := newField(t)
	for _, z := range []int{-1, 1} {
		testworld.Fill(f.Grid, geom.Cell{X: -6, Y: 1, Z: z}, geom.Cell{X: 12, Y: 3, Z: z}, "stone")
	}
	testworld.Fill(f.Grid, geom.Cell{X: -6, Y: 1}, geom.Cell{X: -6, Y: 3}, "stone")
	f.mob(20, "creeper", 4.5, 0.5)
	way := refuge(t.Context(), f.Grid.Freeze(), geom.Cell{Y: 1}, nil, lurkersOf(threats(f.Bot, 0, nil)))
	if end := way[len(way)-1]; end != (geom.Cell{X: -5, Y: 1}) {
		t.Error("it leads to", end)
	}
}

// forkInTheRock is a long way to the right, where the bot would get the furthest from who comes from the left, and another
// one to the side.
func forkInTheRock(t *testing.T) *field {
	f := newField(t)
	testworld.Fill(f.Grid, geom.Cell{X: -8, Y: 1, Z: -2}, geom.Cell{X: 30, Y: 4, Z: 24}, "stone")
	testworld.Fill(f.Grid, geom.Cell{X: -7, Y: 1}, geom.Cell{X: 29, Y: 2}, "air")
	testworld.Fill(f.Grid, geom.Cell{X: 2, Y: 1}, geom.Cell{X: 2, Y: 2, Z: 20}, "air")
	return f
}

// The creeper is too far away to run from it, but the bot sees it. Once it ran from a skeleton right up to one.
func TestDoesNotRunToACreeperThatItSees(t *testing.T) {
	f := forkInTheRock(t)
	f.mob(20, "zombie", -4.5, 0.5)
	creeper := f.mob(21, "creeper", 12.5, 0.5)
	nearest := f.Body.Position.Distance(creeper.Position())
	for range 60 {
		f.run(1)
		nearest = min(nearest, f.Body.Position.Distance(creeper.Position()))
	}
	if nearest < 9.5 || f.Body.Position.Z < 5 {
		t.Error("it was", nearest, "away, and is at", f.Body.Position)
	}
}

// Who was there from the beginning is not new a tick later. It had dropped its way at once, and ran into a corner.
func TestKeepsItsWayFromTheSameMob(t *testing.T) {
	f, isNew := forkInTheRock(t), true
	f.mob(20, "creeper", -5.5, 0.5)
	f.Jobs.Give(bot.Order{Skill: "flee for test", Title: "flee", Run: func(j *bot.Job) {
		c, foes := newCombat(j, "test"), threats(f.Bot, 0, nil)
		c.flee(foes)
		isNew = len(foes) != 1 || c.isNew(foes)
	}})
	f.Status.GameMode = bot.Creative // no alarm
	f.run(4)
	if isNew {
		t.Error("the same creeper is new again")
	}
}

// Somebody comes round a corner in front of it. It does not run on towards them until the next look.
func TestTurnsBackAtOnceFromSomebodyNew(t *testing.T) {
	for wait := range lookAgainTicks { // wherever it is between two looks
		f := forkInTheRock(t)
		f.mob(20, "creeper", -5.5, 0.5)
		f.run(25 + wait)
		start := f.Body.Position
		f.mobAt(21, "creeper", start.Offset(6, 0, 0))
		f.run(8)
		if on := f.Body.Position.X - start.X; on > 0.7 {
			t.Error("after", wait, "more ticks it goes on for", on, "from", start)
		}
	}
}

// A creeper that has swollen for 20 ticks explodes in 10 more.
func TestForeseesTheExplosion(t *testing.T) {
	f := newField(t)
	kind := mobKinds[gamedata.EntityIDs["creeper"]]
	for swelling, isBad := range map[int]bool{20: true, 0: false} {
		o := outlook{view: &f.Grid.View, food: 20, target: -1,
			foes: []ghost{{kind: kind, at: geom.Vec{X: 2.5, Y: 1, Z: 0.5}, isSwell: true, swelling: swelling}}}
		harm := o.cost(f.Body, func(*physics.Body) physics.Keys { return physics.Keys{} }, stance{}).harm
		if harm > 20 != isBad {
			t.Error(swelling, harm)
		}
	}
}

// archery is a skeleton that stands there and shoots as the official one does: it draws the bow for 20 ticks and then
// waits for 40, and aims at where the bot is then.
func (f *field) archery(ticks int) (hits int) {
	e, shots := f.mob(20, "skeleton", 14.5, 0.5), []arrow{}
	for tick := range ticks {
		e.Data["living_entity_flags"] = 0
		if tick%60 < drawTicks {
			e.Data["living_entity_flags"] = usesItem
		}
		if f.run(1); tick%60 == drawTicks-1 {
			at := e.Position().Offset(0, 1.64, 0)
			way := f.Body.Position.Offset(0, 0.6, 0).Sub(at)
			shot := arrow{at: at, velocity: way.Offset(0, math.Hypot(way.X, way.Z)*0.2, 0).Normalized().Mul(arrowSpeed)}
			shots = append(shots, shot)
			f.Apply(protocol.AddEntity{Entity: 100 + tick, Type: gamedata.EntityIDs["arrow"], Position: shot.at, Velocity: shot.velocity})
		}
		shots = slices.DeleteFunc(shots, func(a arrow) bool {
			isHit := a.hitsNow(f.Body.Box(), 0)
			if isHit {
				hits++
			}
			return isHit || a.age > mostFlight
		})
		for i := range shots {
			shots[i] = shots[i].next()
		}
	}
	return hits
}

func TestStepsAsideWhenAnArcherShoots(t *testing.T) {
	f := newField(t)
	f.has(bot.FirstRowSlot, "iron_sword")
	if hits := f.archery(55); hits > 0 || len(f.attacks) == 0 {
		t.Error(hits, "hits", f.attacks, f.Body.Position)
	}
}

// creeper as the official one goes for somebody: for the nearest player at first, and a blow does not change that. It
// swells within 3 blocks and stops beyond 7, stands meanwhile, and explodes after 30 ticks. A blow throws it back.
// [Creeper, SwellGoal, NearestAttackableTargetGoal] How far a blow throws it is as recorded on the server.
type creeper struct {
	*bot.Entity
	prey    *bot.Entity // nil for the bot
	wakesUp int
	swell   int
	health  float64
	hitAt   int
	thrown  geom.Vec
	isSwell bool
}

// creepers go for the commander. It returns how much the explosions do to the commander and to the bot.
func (f *field) creepers(ticks int, boss *bot.Entity, at ...geom.Vec) (toBoss, toBot float64, left int) {
	var all []*creeper
	for i, at := range at {
		all = append(all, &creeper{Entity: f.mobAt(20+i, "creeper", at), prey: boss, wakesUp: f.wakesUp + 4*i, health: 20, hitAt: -20})
	}
	hitBefore := -100
	for tick := range ticks {
		seen, sprints := len(f.attacks), f.Body.IsSprinting
		f.run(1)
		all = slices.DeleteFunc(all, func(c *creeper) bool {
			here := c.Position()
			if tick == c.wakesUp && here.Distance(f.Body.Position) < here.Distance(boss.Position()) {
				c.prey = nil
			}
			if slices.Contains(f.attacks[seen:], c.ID) && tick-c.hitAt >= mobCooldown {
				strength := min(1, float64(tick-hitBefore)/13)
				c.health -= 5 * (0.2 + 0.8*strength*strength)
				away := here.Sub(f.Body.Position)
				c.hitAt, c.thrown = tick, geom.Vec{X: away.X, Z: away.Z}.Normalized().Mul(0.25)
				if sprints && strength > 0.9 {
					c.thrown = c.thrown.Mul(1.8)
				}
			}
			if len(f.attacks) > seen {
				hitBefore = tick
			}
			target := f.Body.Position
			if c.prey != nil {
				target = c.prey.Position()
			}
			way := target.Sub(here)
			if c.isSwell = way.Size() < 3 || c.isSwell && way.Size() <= 7; c.isSwell {
				c.swell++
				c.Data["swell_dir"] = 1
			} else {
				c.swell = max(0, c.swell-1)
				c.Data["swell_dir"] = -1
			}
			if c.thrown.Size() > 0.1 {
				here = here.Add(c.thrown)
				c.thrown = c.thrown.Mul(0.85)
			} else if tick > c.wakesUp && !c.isSwell {
				here = here.Add(way.Normalized().Mul(0.138))
			}
			f.put(c.Entity, here)
			if c.swell >= fuseTicks {
				toBoss += 43 * max(0, 1-boss.Position().Distance(here)/6)
				toBot += 43 * max(0, 1-f.Body.Position.Distance(here)/6)
			}
			if c.health <= 0 || c.swell >= fuseTicks {
				f.Apply(protocol.RemoveEntities{Entities: []int{c.ID}})
				return true
			}
			return false
		})
	}
	return toBoss, toBot, len(all)
}

// Two at once. When both have gone for the commander before the bot comes to them, it cannot save who only stands there: a
// stone sword needs four blows for each.
func TestKeepsCreepersFromTheCommander(t *testing.T) {
	for _, wakesUp := range []int{16, 24} { // ticks
		for x := 8.5; x < 11; x += 2 {
			for z := -3.0; z < 3; z += 2 {
				f := newField(t)
				f.wakesUp = wakesUp
				f.has(bot.FirstRowSlot, "stone_sword")
				toBoss, toBot, left := f.creepers(500, f.boss(3.5, 0.5), geom.Vec{X: x, Y: 1, Z: z}, geom.Vec{X: x, Y: 1, Z: z + 2})
				if toBoss > 0 || toBot > 8 || left > 0 {
					t.Errorf("%d %.1f %.1f: commander %.0f, bot %.0f, left %d", wakesUp, x, z, toBoss, toBot, left)
				}
			}
		}
	}
}

// Without a weapon it runs away, but a zombie that stands beside it and hits it every second is hit back, whatever the
// place looks like and whether or not there is a way out past the zombie. A bot stood in a tree until it was dead.
func TestHitsBackWhereItDoesNotGetAway(t *testing.T) {
	random, beside, silent := rand.New(rand.NewPCG(7, 7)), 0, 0
	for world := range 300 {
		f := newField(t)
		testworld.Fill(f.Grid, geom.Cell{X: -4, Y: 1, Z: -4}, geom.Cell{X: 4, Y: 4, Z: 4}, "stone")
		for range 28 {
			at := geom.Cell{X: random.IntN(9) - 4, Y: 1 + random.IntN(2), Z: random.IntN(9) - 4}
			testworld.Fill(f.Grid, at, at.Offset(0, 1, 0), "air")
		}
		testworld.Fill(f.Grid, geom.Cell{Y: 1}, geom.Cell{Y: 2}, "air")
		testworld.Fill(f.Grid, geom.Cell{Y: 1, Z: -1}, geom.Cell{Y: 2, Z: -1}, "air")
		f.Body.Position = geom.Vec{X: 0.3 + 0.4*random.Float64(), Y: 1, Z: 0.7}
		e, before := f.mob(20, "zombie", 0.3+0.4*random.Float64(), -0.45), len(f.attacks)
		near := 0
		for range 60 {
			f.run(1)
			if f.Body.Position.Distance(e.Position()) < 2 {
				near++
			}
		}
		if near < 60 {
			continue
		}
		if beside++; len(f.attacks) == before {
			if silent++; silent < 4 {
				t.Log("nothing in world", world, "at", f.Body.Position)
			}
		}
	}
	if beside < 20 || silent > 0 {
		t.Errorf("beside the zombie in %d worlds, and did nothing in %d of them", beside, silent)
	}
}

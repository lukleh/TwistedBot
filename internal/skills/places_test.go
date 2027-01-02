package skills

import (
	"encoding/json"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// ---- trails

// walked over straight lines between the corners, a block at a time.
func (t *trails) walked(y int, corners ...[2]int) {
	for i := 1; i < len(corners); i++ {
		a, b := corners[i-1], corners[i]
		length := max(abs(b[0]-a[0]), abs(b[1]-a[1]))
		for n := range length + 1 {
			t.step(cellAt(a[0]+(b[0]-a[0])*n/length, y, a[1]+(b[1]-a[1])*n/length))
		}
	}
}

func (t *trails) wantsRoute(test *testing.T, from, to geom.Cell, least, most float64) []int {
	test.Helper()
	route := t.route(from, to, closedEnds{})
	if length := t.lengthOf(route); route == nil || length < least || length > most {
		test.Errorf("from %v to %v: %d points, %v blocks", from, to, len(route), length)
	}
	return route
}

func TestRouteOverATrail(t *testing.T) {
	trail := &trails{}
	trail.walked(64, [2]int{0, 0}, [2]int{100, 0}, [2]int{100, 100})
	route := trail.wantsRoute(t, cellAt(100, 64, 100), cellAt(0, 64, 0), 180, 205)
	if trail.points[route[0]].Distance(cellAt(100, 64, 100)) > 10 || trail.points[route[len(route)-1]] != cellAt(0, 64, 0) {
		t.Error(route)
	}
	if trail.route(cellAt(100, 64, 100), cellAt(300, 64, 0), closedEnds{}) != nil {
		t.Error("nobody has been there")
	}
	// The shorter of two ways, also when the bot has come to its old one from the side.
	trail = &trails{}
	trail.walked(64, [2]int{0, 0}, [2]int{0, 100}, [2]int{100, 100}, [2]int{100, 3}, [2]int{2, 3})
	trail.wantsRoute(t, cellAt(100, 64, 0), cellAt(0, 64, 0), 80, 115)
}

func TestNoRouteOverATeleport(t *testing.T) {
	trail := &trails{}
	trail.walked(64, [2]int{0, 0}, [2]int{40, 0})
	trail.walked(64, [2]int{200, 0}, [2]int{240, 0})
	if trail.route(cellAt(240, 64, 0), cellAt(0, 64, 0), closedEnds{}) != nil {
		t.Error("it has not walked there")
	}
	trail.walked(64, [2]int{0, 0}, [2]int{0, 30}, [2]int{240, 30}, [2]int{240, 0})
	trail.wantsRoute(t, cellAt(240, 64, 0), cellAt(0, 64, 0), 240, 320)
}

func TestAnotherRouteWhenOneIsBroken(t *testing.T) {
	trail := &trails{}
	trail.walked(64, [2]int{0, 0}, [2]int{100, 0}, [2]int{100, 40}, [2]int{0, 40}, [2]int{0, 0})
	route := trail.wantsRoute(t, cellAt(100, 64, 0), cellAt(0, 64, 0), 80, 110)
	trail.forget(route[3], route[4])
	trail.wantsRoute(t, cellAt(100, 64, 0), cellAt(0, 64, 0), 170, 260)
}

func TestNoMorePointsOnTheSameWay(t *testing.T) {
	trail, random := &trails{}, rand.New(rand.NewPCG(1, 1))
	trail.walked(64, [2]int{0, 0}, [2]int{60, 0})
	before := len(trail.points)
	for range 20 {
		z := random.IntN(5) - 2
		trail.walked(64, [2]int{0, z}, [2]int{60, z}, [2]int{0, z})
	}
	if len(trail.points) > before+4 {
		t.Error(before, len(trail.points))
	}
}

// Beside a wall another part of the trail can be the nearest.
func TestRouteLeavesOutWhatItCannotGetTo(t *testing.T) {
	trail := &trails{}
	trail.walked(64, [2]int{60, 0}, [2]int{0, 0}, [2]int{0, 45}, [2]int{60, 45})
	from, to := cellAt(30, 64, 20), cellAt(60, 64, 0)
	if first := trail.points[trail.route(from, to, closedEnds{})[0]]; first.Z != 0 {
		t.Error(first)
	}
	closed := closedEnds{first: map[int]bool{}}
	for n, point := range trail.points {
		closed.first[n] = point.Z < 40
	}
	route := trail.route(from, to, closed)
	if trail.points[route[0]].Z != 45 || trail.lengthOf(route) < 120 {
		t.Error(route)
	}
}

// ---- going there

// startWithMemory is a bot that remembers its ways, but has no file.
func startWithMemory(t *testing.T, world *grid.Grid, cell geom.Cell) *quarry {
	q := openQuarry(t, world, cell)
	Memory("")(q.Bot)
	return q
}

// behindWalls is a corridor with turns, longer than one search, which the bot knows.
func behindWalls(t *testing.T) *quarry {
	world := testworld.New(3, "stone")
	fill(world, -40, 1, -40, 40, 3, 40, "bedrock")
	corners := [][2]int{{-35, -35}, {35, -35}, {35, 0}, {-35, 0}, {-35, 35}, {35, 35}}
	for i := 1; i < len(corners); i++ {
		a, b := corners[i-1], corners[i]
		fill(world, min(a[0], b[0]), 1, min(a[1], b[1]), max(a[0], b[0]), 3, max(a[1], b[1]), "air")
	}
	q := startWithMemory(t, world, cellAt(35, 1, 35))
	placesOf(q.Bot).trailsOf(q.Bot).walked(1, corners...)
	placesOf(q.Bot).remember(q.Bot, "home", cellAt(-35, 1, -35))
	return q
}

// showsOnlyNear: the server shows so many chunks around the bot.
func (q *quarry) showsOnlyNear(chunks int) {
	far := map[grid.Column]*grid.Chunk{}
	for _, column := range q.Grid.Columns() {
		far[column] = q.Grid.Chunk(column)
	}
	q.EachTick(func() {
		here := grid.ColumnOf(q.Body.Position.Cell().X, q.Body.Position.Cell().Z)
		for column, chunk := range far {
			isNear := abs(column.X-here.X) <= chunks && abs(column.Z-here.Z) <= chunks
			if isNear != q.Grid.IsLoaded(column.X*16, column.Z*16) {
				if isNear {
					q.Grid.Load(chunk)
				} else {
					q.Grid.Unload(column)
				}
			}
		}
	})
}

func TestGoesHomeOverItsTrail(t *testing.T) {
	q := behindWalls(t)
	q.showsOnlyNear(1)
	q.wants(q.ends(GoToPlace("home"), 20000), "")
	if q.Body.Position.Distance(middle(cellAt(-35, 1, -35))) > 4 {
		t.Error(q.Body.Position)
	}
}

// The server shows the goal behind the wall, but not all of the long way there that the bot knows. It had looked for another
// way in the dead end, and run to and fro between beginnings of its ways on 2027-01-02. When the dead end is open, it is the
// shorter way, which the bot has never walked.
func TestFollowsItsTrailToAGoalThatItSees(t *testing.T) {
	for _, isOpen := range []bool{false, true} {
		q, goal := behindWalls(t), cellAt(35, 1, 0)
		end := 6
		if isOpen {
			end = 0
		}
		fill(q.Grid, 35, 1, end, 35, 3, 35, "air")
		if !isOpen {
			for y := 1; y <= 2; y++ {
				q.Grid.Change(cellAt(35, y, end-1), blocks.UnseenID)
				q.Grid.Change(cellAt(20, y, -1), blocks.UnseenID) // so that there could be a way to the goal
			}
		}
		q.showsOnlyNear(3)
		for range 5 {
			q.Tick()
		}
		if !q.Grid.IsLoaded(goal.X, goal.Z) || q.Grid.IsLoaded(-35, 0) {
			t.Fatal("it has to see the goal and not the way")
		}
		wasInside := false
		q.EachTick(func() {
			at := q.Body.Position.Cell()
			wasInside = wasInside || at.X == 35 && at.Z > 8 && at.Z < 32
		})
		q.wants(q.ends(bot.Order{Skill: liveAlone, Title: liveAlone, Run: func(j *bot.Job) { goFar(j, goal) }}, 6000), "")
		if wasInside != isOpen || q.Body.Position.Cell().Distance(goal) > 2*aroundPlace || len(q.broken) > 0 {
			t.Errorf("open %v: was in the dead end %v, is at %v, has dug %v", isOpen, wasInside, q.Body.Position, q.broken)
		}
	}
}

func TestSaysWhenTheOnlyWayIsClosed(t *testing.T) {
	q := behindWalls(t)
	fill(q.Grid, 0, 1, 0, 1, 3, 0, "bedrock")
	q.wants(q.ends(GoToPlace("home"), 20000), routine.NoPath)
}

func TestUnknownPlace(t *testing.T) {
	q := startWithMemory(t, testworld.Flat(), cellAt(0, 1, 0))
	q.wants(q.ends(GoToPlace("mine"), 10), routine.NotFound)
	placesOf(q.Bot).named = map[string]knownPlace{"home": {"the_nether", cellAt(3, 1, 3)}}
	q.wants(q.ends(GoToPlace("home"), 10), routine.NotFound)
}

func TestCommandsRememberAndGo(t *testing.T) {
	q := startWithMemory(t, testworld.Flat(), cellAt(0, 1, 0))
	q.Obey("remember my camp")
	q.wants(q.ends(trip(cellAt(12, 1, 0)), 1000), "")
	q.Obey("go my camp")
	if order, _ := q.Jobs.Command(); order.Skill != "go to place" {
		t.Error(order)
	}
	for range 3000 {
		q.Tick()
	}
	if q.Body.Position.Distance(middle(cellAt(0, 1, 0))) > 4 {
		t.Error(q.Body.Position)
	}
	q.Obey("go elsewhere")
	if order, _ := q.Jobs.Command(); order.Skill != "go to sign" {
		t.Error(order)
	}
}

func TestRemembersItsTrailWhileItWalks(t *testing.T) {
	q := startWithMemory(t, testworld.Flat(), cellAt(0, 1, 0))
	q.wants(q.ends(Explore(), 3000), "")
	trail, here := placesOf(q.Bot).trailsOf(q.Bot), standsOn(q.Bot).cell
	if route := trail.route(here, cellAt(0, 1, 0), closedEnds{}); here.Distance(cellAt(0, 1, 0)) < 16 || len(route) < 2 ||
		trail.points[route[len(route)-1]].Distance(cellAt(0, 1, 0)) > 2 {
		t.Error(here, route, trail.points)
	}
}

// While it runs it jumps, and then it is on the ground in one of twelve ticks.
func TestRemembersItsTrailWheneverItBeginsToRun(t *testing.T) {
	for phase := range lookEvery {
		q := startWithMemory(t, testworld.New(5, "stone"), cellAt(0, 1, 0))
		q.Ticks += phase
		q.Status.Food = healsFrom // or it does not run
		q.wants(q.ends(bot.Order{Skill: "run", Title: "run", Run: func(j *bot.Job) { (&Trip{Goals: []geom.Cell{cellAt(70, 1, 0)}}).Go(j) }}, 3000), "")
		trail, here := placesOf(q.Bot).trailsOf(q.Bot), standsOn(q.Bot).cell
		if route := trail.route(here, cellAt(0, 1, 0), closedEnds{}); len(route) < 5 {
			t.Error(phase, here, route, trail.points)
		}
	}
}

func TestRemembersWhereItDiedOnlyWithThings(t *testing.T) {
	q := startWithMemory(t, testworld.Flat(), cellAt(0, 1, 0))
	known := placesOf(q.Bot)
	dies := func() bool {
		q.Apply(protocol.SetHealth{Health: 20}, protocol.SetHealth{Health: 0})
		q.IsDead = false
		_, ok := known.find(q.Bot, whereDied)
		return ok
	}
	if dies() {
		t.Error("it had nothing")
	}
	q.Inventory.Slots[20] = protocol.Stack{Item: protocol.ItemNamed("torch"), Count: 3}
	for range lookEvery {
		known.look(q.Bot)
		q.Ticks++
	}
	q.Inventory.Slots[20] = protocol.Stack{} // the server does this first
	q.Ticks += 5
	if !dies() {
		t.Error("it had something")
	}
	known.forget(whereDied)
	if dies() {
		t.Error("it had nothing when it died again")
	}
}

// ---- the file

func someThings() map[knownPlace]*landmark {
	half, p := cellAt(31, 12, 5), places{}
	p.add(&landmark{kind: aChest, knownPlace: knownPlace{"overworld", cellAt(0, 64, 3)}, isOwn: true, seen: 5000,
		store: &store{content: map[string]int{"dirt": 70}}})
	p.add(&landmark{kind: aChest, knownPlace: knownPlace{"the_nether", cellAt(30, 12, 5)}, isOwn: true,
		store: &store{half: &half, content: map[string]int{"beef": 9}, isKnown: true, slots: 54, free: 53, looked: 7000}})
	p.add(&landmark{kind: aFurnace, knownPlace: knownPlace{"overworld", cellAt(9, 64, 3)}, seen: 6000}) // of somebody else
	return p.things
}

func somePlaces() *places {
	p := &places{named: map[string]knownPlace{"mine": {"overworld", cellAt(3, -12, 40)}}, things: someThings(),
		home: &home{"overworld", cellAt(1, 64, 2), geom.Cell{Z: 1}}, trails: map[string]*trails{"overworld": {}, "the_nether": {}},
		mines:  map[string][]geom.Cell{"overworld": {cellAt(5, 40, 5), cellAt(9, 12, -3)}},
		levels: map[string][]*level{"overworld": {{"raw_iron", cellAt(9, 12, -3), cellAt(50, 12, -3), 41, 3, true}}},
		open:   map[string]geom.Cell{"overworld": cellAt(8, 70, 8)}}
	p.trails["overworld"].walked(64, [2]int{0, 0}, [2]int{50, 12})
	burning := inFurnace("iron_ingot", 5, cellAt(7, 64, 8), 9000)
	burning.dimension = "overworld"
	p.underWay = underWay{all: []*started{burning}, last: 8000}
	p.losses = []*loss{{knownPlace{"overworld", cellAt(343, -42, -744)}, 1200, 1, 2}}
	p.deaths = []death{{knownPlace{"overworld", cellAt(343, -42, -744)}, 7500}}
	return p
}

func loadedFrom(file string) (*places, *memoryFile) {
	p, m := &places{}, &memoryFile{name: file}
	m.load(p)
	return p, m
}

func TestMemoryKeepsEverything(t *testing.T) {
	before, file := somePlaces(), filepath.Join(t.TempDir(), "new", "a.json")
	(&memoryFile{name: file}).save(before, true)
	after, _ := loadedFrom(file)
	a, _ := before.toJSON()
	b, _ := after.toJSON()
	if string(a) != string(b) || *after.home != *before.home || !reflect.DeepEqual(after.things, before.things) || len(after.mines["overworld"]) != 2 ||
		after.open["overworld"] != cellAt(8, 70, 8) {
		t.Errorf("%s\n%s", a, b)
	}
	if s := after.underWay.all; len(s) != 1 || after.underWay.last != 8000 || s[0].gives[0] != (plan.Amount{Item: "iron_ingot", Count: 5}) ||
		s[0].cell != cellAt(7, 64, 8) || s[0].ready != 9000 {
		t.Error("the furnace is forgotten", s)
	}
	if !reflect.DeepEqual(after.levels, before.levels) {
		t.Error("its level tunnels are forgotten", after.levels)
	}
	if len(after.losses) != 1 || *after.losses[0] != *before.losses[0] {
		t.Error("its things are forgotten", after.losses)
	}
	if !slices.Equal(after.deaths, before.deaths) {
		t.Error("where it has died is forgotten", after.deaths)
	}
	route := after.trails["overworld"].route(cellAt(1, 64, 1), cellAt(46, 64, 11), closedEnds{})
	if len(route) < 3 || !slices.Equal(route, before.trails["overworld"].route(cellAt(1, 64, 1), cellAt(46, 64, 11), closedEnds{})) {
		t.Error(route)
	}
}

// The bot in Python wrote it, and the user goes on with it.
func TestMemoryOfTheBotInPython(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.json")
	text := `{"version":1,"trails":{"overworld":{"points":[[0,64,0],[8,64,0]],"links":[[0,1]]}},` +
		`"named":{"camp":["overworld",[1,64,2]]},"mines":{"overworld":[[5,40,5]]},"chest":null,"home":["overworld",[1,64,2],[0,1]]}`
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	p, _ := loadedFrom(file)
	if p.home == nil || p.home.Inwards != (geom.Cell{Z: 1}) || p.named["camp"].Cell != cellAt(1, 64, 2) || len(p.things) != 3 ||
		len(p.trails["overworld"].links[1]) != 1 {
		t.Errorf("%+v", p)
	}
	kinds := map[string]geom.Cell{}
	for _, t := range p.all() {
		if kinds[t.kind] = t.Cell; !t.isOwn {
			t.kind += " of somebody else"
		}
	}
	if mine := *p.home; !maps.Equal(kinds, map[string]geom.Cell{aTable: mine.table(), aFurnace: mine.furnace(), aBed: cellAt(2, 64, 5)}) {
		t.Error("what is in its home", kinds)
	}
	p.things = nil // which the older version does not know
	if out, _ := p.toJSON(); !sameJSON(string(out), text) {
		t.Errorf("%s", out)
	}
	withChest := strings.Replace(text, `"chest":null`, `"chest":{"dirt":70}`, 1)
	if err := p.fromJSON([]byte(withChest)); err != nil {
		t.Fatal(err)
	}
	if c := p.things[knownPlace{"overworld", p.home.chest()}]; c == nil || !c.isOwn || c.store.content["dirt"] != 70 || c.store.isKnown {
		t.Errorf("the chest at home: %+v", c)
	}
	out, _ := p.toJSON() // an older version finds it again
	var old struct{ Chest map[string]int }
	if err := json.Unmarshal(out, &old); err != nil || old.Chest["dirt"] != 70 {
		t.Errorf("%v %s", err, out)
	}
}

func sameJSON(a, b string) bool {
	var x, y any
	if json.Unmarshal([]byte(a), &x) != nil || json.Unmarshal([]byte(b), &y) != nil {
		return false
	}
	c, _ := json.Marshal(x)
	d, _ := json.Marshal(y)
	return string(c) == string(d)
}

func TestDamagedMemoryIsKeptAside(t *testing.T) {
	for _, text := range []string{"", "{", "\xff\xfe", "[]", "3", `{"version":2}`, `{"version":1}`,
		`{"version":1,"trails":{},"named":{"a":["overworld",[1,2]]},"home":null}`,
		`{"version":1,"trails":{},"named":{"a":["overworld",[1,2,"x"]]},"home":null}`,
		`{"version":1,"trails":{},"named":{"a":["overworld",[1,2,1.5]]},"home":null}`,
		`{"version":1,"trails":{},"named":{},"home":[1]}`, `{"version":1,"trails":{},"named":{},"home":["o",[1,2,3],[0,0]]}`,
		`{"version":1,"trails":{"o":{"points":[[0,0,0]],"links":[[0,5]]}},"named":{},"home":null}`} {
		file := filepath.Join(t.TempDir(), "a.json")
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		p, m := loadedFrom(file)
		if len(p.named)+len(p.trails) > 0 || p.home != nil {
			t.Errorf("%q: %+v", text, p)
		}
		aside, err := os.ReadFile(filepath.Join(filepath.Dir(file), "a.damaged"))
		if err != nil || string(aside) != text {
			t.Errorf("%q: %v", text, err)
		}
		m.save(somePlaces(), true)
		if p, _ := loadedFrom(file); len(p.named) != 1 {
			t.Errorf("%q: it does not write any more", text)
		}
	}
}

func TestMemoryIsWrittenOnlyWhenThereIsSomethingNew(t *testing.T) {
	folder := t.TempDir()
	file := filepath.Join(folder, "a.json")
	m := &memoryFile{name: file}
	m.save(&places{}, true)
	if _, err := os.Stat(file); err == nil {
		t.Error("there was nothing to remember")
	}
	p := somePlaces()
	m.save(p, true)
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(file, old, old); err != nil {
		t.Fatal(err)
	}
	m.save(p, true)
	if info, _ := os.Stat(file); time.Since(info.ModTime()) < time.Minute {
		t.Error("written again")
	}
	p.home = nil
	m.save(p, true)
	if after, _ := loadedFrom(file); after.home != nil {
		t.Error("it still has a home")
	}
	if all, _ := os.ReadDir(folder); len(all) != 1 {
		t.Error(all)
	}
	blocked := filepath.Join(file, "b.json") // the folder is a file
	(&memoryFile{name: blocked}).save(p, true)
}

func TestMemoryIsWrittenAtTheEnd(t *testing.T) {
	file := MemoryFile(t.TempDir(), "::1", 25565, "bot")
	events := make(chan []protocol.Event)
	close(events)
	b := bot.New("Boss", Memory(file))
	placesOf(b).remember(b, "camp", cellAt(1, 2, 3))
	b.Run(t.Context(), events, nil)
	if p, _ := loadedFrom(file); p.named["camp"].Cell != cellAt(1, 2, 3) {
		t.Error(p.named)
	}
	text, err := os.ReadFile(strings.TrimSuffix(file, ".json") + ".seen")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bot.New("Boss").Remember(text); err != nil {
		t.Error(err)
	}
}

func TestOneMemoryForEachServerAndBot(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range []struct {
		host string
		port int
		name string
	}{{"localhost", 1, "bot"}, {"localhost", 2, "bot"}, {"localhost", 1, "bot2"}, {"::1", 1, "bot"}, {"../../etc", 1, "bot"},
		{"%3a%3a1", 1, "bot"}} {
		file := MemoryFile("/memory", c.host, c.port, c.name)
		if seen[file] || filepath.Dir(file) != "/memory" {
			t.Error(file)
		}
		seen[file] = true
	}
	if file := MemoryFile("/m", "127.0.0.1", 25565, "bot"); file != "/m/127.0.0.1_25565_bot.json" { // as in Python
		t.Error(file)
	}
}

// The server has sent the chunks on both sides, but the bot has seen only those on one.
func TestExploresWhatItHasNotSeen(t *testing.T) {
	for _, side := range []int{1, -1} {
		world := testworld.New(5, "stone")
		b := start(t, world, geom.Cell{Y: 1}).Bot
		for _, column := range b.Grid.Columns() {
			if column.X*side <= 1 {
				continue
			}
			for x := range 16 {
				for z := range 16 {
					for y := range 3 {
						b.Grid.Change(geom.Cell{X: 16*column.X + x, Y: y, Z: 16*column.Z + z}, blocks.UnseenID)
					}
				}
			}
		}
		found := newLeg(b, geom.Cell{Y: 1}, nil, nil).find(t.Context())
		if len(found.way) == 0 || found.way[len(found.way)-1].X*side < leastGain {
			t.Error(side, found.way)
		}
	}
}

// Behind a hill there is land that it never gets to see. It does not go to and fro for that.
func TestExploresNoPlaceTwiceForWhatStaysHidden(t *testing.T) {
	world := testworld.New(12, "stone")
	q := openQuarry(t, world, geom.Cell{Y: 1})
	for _, column := range q.Grid.Columns() {
		if max(column.X, -column.X) != 4 || max(column.Z, -column.Z) > 1 {
			continue
		}
		for x := range 16 {
			for z := range 16 {
				for y := range 3 {
					q.Grid.Change(geom.Cell{X: 16*column.X + x, Y: y, Z: 16*column.Z + z}, blocks.UnseenID)
				}
			}
		}
	}
	for range 5 {
		q.wants(q.ends(Explore(), 3000), "")
		t.Log(q.Body.Position)
	}
	if q.Body.Position.Distance(geom.Vec{Y: 1}) < 90 {
		t.Error("it is still around where it began", q.Body.Position)
	}
}

// A file from when the bot still counted how often it goes over its steps is as good as before, and the counts go.
func TestLoadsAMemoryWithCountedSteps(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.json")
	(&memoryFile{name: file}).save(somePlaces(), true)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	old := strings.Replace(string(data), "{", `{"worn": {"overworld": [{"low": [5, 40, 5], "high": [6, 41, 5], "walks": 7}]},`, 1)
	if err := os.WriteFile(file, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	after, _ := loadedFrom(file)
	a, _ := somePlaces().toJSON()
	if b, _ := after.toJSON(); string(a) != string(b) {
		t.Errorf("%s\n%s", a, b)
	}
}

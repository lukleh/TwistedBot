package skills

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// shootout is the same as shieldFights, for a bot with or without a bow, and with a player whom it has to protect or without.
type shootout struct {
	names                []string
	isTunnel, hasShield  bool
	hasPlayer            bool
	shot, hasHit, others int
	playerLost           float64
	playerHurt           int
	tally
}

func (s *shootout) run(t *testing.T, count int, hasBow bool) *shootout {
	out := *s
	for seed := range count {
		a := newRing(t, uint64(seed), s.hasShield, s.isTunnel, s.names...)
		a.late, a.wasAt = true, a.Body.Position
		if hasBow {
			a.has(bot.FirstRowSlot+1, aBow)
			a.arrowsAtFirst = 32
			a.Inventory.Slots[20] = protocol.Stack{Item: protocol.ItemNamed(anArrow), Count: 32}
		}
		if s.hasPlayer {
			a.player = a.boss(0.5+2*float64(seed%3), 2.5)
			a.Commander.Name = "Boss"
			a.others = append(a.others, a.player)
		}
		for a.tick < longestFight && len(a.mobs) > 0 && a.lost < lifeOfBot {
			a.step()
		}
		out.fights++
		out.lost += min(a.lost, lifeOfBot)
		out.hits, out.blocked = out.hits+a.hits, out.blocked+a.blocked
		out.shot, out.hasHit, out.others = out.shot+a.shot, out.hasHit+a.hasHit, out.others+a.hitOthers
		out.playerLost += min(20, a.playerLost)
		if a.playerLost > 0 {
			out.playerHurt++
		}
		if a.lost >= lifeOfBot {
			out.deaths++
		} else if len(a.mobs) == 0 {
			out.won++
			out.ticks += float64(a.tick)
		}
	}
	return &out
}

func (s *shootout) String() string {
	n := float64(s.fights)
	text := fmt.Sprintf("%3d deaths, %3d won, %5.2f lost, %4.2f hits, %4.0f ticks, %4.1f shot, %4.2f of them hit, %d others",
		s.deaths, s.won, s.lost/n, float64(s.hits)/n, s.ticks/math.Max(1, float64(s.won)), float64(s.shot)/n, float64(s.hasHit)/math.Max(1, float64(s.shot)), s.others)
	if s.hasPlayer {
		text += fmt.Sprintf(", the player hurt in %d, %.2f lost", s.playerHurt, s.playerLost/n)
	}
	return text
}

var shootouts = func() (all []shootout) {
	for _, c := range fightsToTry {
		all = append(all, shootout{names: c.names, isTunnel: c.isTunnel}, shootout{names: c.names, isTunnel: c.isTunnel, hasShield: true})
	}
	for _, names := range [][]string{{"zombie"}, {"skeleton"}, {"creeper"}, {"creeper", "creeper"}, {"zombie", "zombie", "zombie"}, {"zombie", "skeleton", "creeper"}} {
		all = append(all, shootout{names: names, hasShield: true, hasPlayer: true})
	}
	return all
}()

// With a bow it loses no more than without, and the archers and the zombies are dead sooner. Part by hand, to measure a change on
// several cores.
func TestBowInFights(t *testing.T) {
	part, parts := 0, 1
	fmt.Sscanf(os.Getenv("TWISTEDBOT_PART"), "%d/%d", &part, &parts)
	worlds := worldsOfFights() / 2 // there are more kinds of them than for the shield
	var without, with shootout     // all together: a single kind of fight has too much chance in it
	for i, s := range shootouts {
		if i%parts != part {
			continue
		}
		before, after := s.run(t, worlds, false), s.run(t, worlds, true)
		t.Logf("%v tunnel %v shield %v player %v\n  without %v\n  with    %v", s.names, s.isTunnel, s.hasShield, s.hasPlayer, before, after)
		for sum, one := range map[*shootout]*shootout{&without: before, &with: after} {
			sum.fights, sum.lost, sum.deaths, sum.won = sum.fights+one.fights, sum.lost+one.lost, sum.deaths+one.deaths, sum.won+one.won
			sum.ticks, sum.playerLost = sum.ticks+one.ticks, sum.playerLost+one.playerLost
			sum.shot, sum.hasHit, sum.others = sum.shot+one.shot, sum.hasHit+one.hasHit, sum.others+one.others
		}
	}
	t.Logf("all\n  without %v\n  with    %v", &without, &with)
	switch {
	case with.shot < with.fights, float64(with.hasHit) < 0.9*float64(with.shot):
		t.Errorf("%d arrows in %d fights, and %d have hit", with.shot, with.fights, with.hasHit)
	case with.others > 0:
		t.Errorf("%d arrows have hit the player", with.others)
	case with.lost > without.lost, with.deaths > without.deaths+with.fights/100, with.playerLost > 1.15*without.playerLost:
		t.Errorf("the bow does harm: the bot loses %.0f, and %.0f without; the player %.0f and %.0f", with.lost, without.lost, with.playerLost, without.playerLost)
	case with.won < without.won-with.fights/50:
		t.Errorf("it kills them in %d fights, and in %d without a bow", with.won, without.won)
	}
}

// ---- the arrow

// The angles are those of the recorded path, for a point so much higher than the eyes, so far away.
func TestAimsLikeTheRecordedPath(t *testing.T) {
	for _, c := range []struct{ up, far, pitch, ticks float64 }{{-5, 5, -43.9, 3}, {-5, 15, -16.1, 6}, {-5, 30, -4.7, 11},
		{-0.62, 5, -5.6, 2}, {-0.62, 10, -1.8, 4}, {-0.62, 20, 1.4, 7}, {-0.62, 30, 3.6, 11}, {5, 10, 28.3, 4}, {5, 30, 14.4, 11},
		{10, 10, 46.6, 5}, {10, 20, 29.8, 8}} {
		from := geom.Vec{Y: -belowTheEyes}
		look, ticks, ok := aimFrom(from, geom.Vec{}, geom.Vec{X: c.far, Y: c.up}, geom.Vec{})
		if pitch := math.Atan2(look.Y, look.X) * 180 / math.Pi; !ok || math.Abs(pitch-c.pitch) > 0.15 || math.Ceil(ticks) != c.ticks {
			t.Errorf("%v: pitch %.2f, %.1f ticks, ok %v", c, pitch, ticks, ok)
		}
	}
	if _, _, ok := aimFrom(geom.Vec{}, geom.Vec{}, geom.Vec{X: 200}, geom.Vec{}); ok {
		t.Error("it aims at something that no arrow reaches")
	}
}

// One that walks gets the arrow where it is then, also when the bot walks too.
func TestLeadsATargetThatWalks(t *testing.T) {
	at, walks, moves := geom.Vec{X: 15, Y: -0.5}, geom.Vec{Z: 0.15}, geom.Vec{X: 0.05, Z: -0.04}
	look, ticks, ok := aimFrom(geom.Vec{}, moves, at, walks)
	a := arrow{velocity: look.Normalized().Mul(shotSpeed).Add(moves)}
	for range int(ticks) {
		a = a.next()
	}
	end := a.at.Add(a.velocity.Mul(ticks - math.Floor(ticks)))
	if want := at.Add(walks.Mul(ticks)); !ok || end.Distance(want) > 0.05 {
		t.Errorf("the arrow is at %v after %.1f ticks, and the mob at %v", end, ticks, want)
	}
}

// A mob that is about to walk into a wall turns round before, so the bot does not shoot at the wall.
func TestDoesNotLeadIntoAWall(t *testing.T) {
	for _, isTunnel := range []bool{false, true} {
		f := archer(t)
		if isTunnel {
			f.boxedIn()
		}
		e := f.mob(2, "skeleton", 10.5, 0.5)
		c := newCombat(&bot.Job{Bot: f.Bot}, "test")
		known := c.d.of(e)
		known.goes, known.stillSince = geom.Vec{Z: 0.1}, f.Ticks
		if _, walks := c.walksOn(foe{Entity: e, kind: mobKinds[e.Type], distance: 10}); (walks == geom.Vec{}) != isTunnel {
			t.Errorf("in a tunnel %v: it walks %v", isTunnel, walks)
		}
	}
}

// ---- when it shoots

// archer is a bot with a sword, a bow and arrows.
func archer(t *testing.T) *field {
	f := newField(t)
	f.has(bot.FirstRowSlot, "iron_sword")
	f.has(bot.FirstRowSlot+1, aBow)
	f.Inventory.Slots[20] = protocol.Stack{Item: protocol.ItemNamed(anArrow), Count: 16}
	return f
}

// looseIn so many ticks: how long the bow was drawn for each arrow.
func (f *field) looseIn(ticks int) []int {
	for range ticks {
		if f.run(1); f.drawnFor > 0 {
			f.drawnFor++
			f.Status.Data["living_entity_flags"] = usesItem
		} else {
			f.Status.Data["living_entity_flags"] = 0
		}
	}
	return f.looses
}

func TestShootsWithAFullDraw(t *testing.T) {
	f := archer(t)
	f.mob(2, "zombie", 11.5, 0.5)
	if got := f.looseIn(70); len(got) < 3 || slices.Min(got) < fullDraw || slices.Max(got) > fullDraw+3 {
		t.Error("the bow was drawn for so many ticks:", got)
	}
}

// Without arrows, or without a bow, everything is as it was: who is so far away is no danger yet.
func TestDoesNothingWithoutArrows(t *testing.T) {
	for _, slot := range []int{20, bot.FirstRowSlot + 1} {
		f := archer(t)
		f.Inventory.Slots[slot] = protocol.Stack{}
		f.mob(2, "zombie", 11.5, 0.5)
		if f.isBusy() {
			t.Error("a zombie far away is a danger, without what is in", slot)
		}
		f.mob(3, "skeleton", 8.5, 0.5)
		if f.looseIn(40); f.drawnFor > 0 || len(f.looses) > 0 || f.Inventory.Held().Name() == aBow {
			t.Error("it takes its bow, without what is in", slot)
		}
	}
}

// Who must not be hit, on the way, behind the target, or beside it. The pig and the wolf that nobody has hit too.
func TestDoesNotShootAtOthers(t *testing.T) {
	for _, c := range []struct {
		name string
		x, z float64
		may  bool
	}{{"", 0, 0, true}, {"pig", 5.5, 0.5, false}, {"pig", 15.5, 0.5, false}, {"pig", 5.5, 1.2, false}, {"pig", 5.5, 2, false}, {"pig", 5.5, 4.5, true}, {"pig", -4.5, 0.5, true},
		{"wolf", 5.5, 0.5, false}, {"enderman", 15.5, 0.5, false}, {"item_frame", 14.5, 0.5, false}, {"zombie", 14.5, 0.5, true},
		{"boss", 5.5, 0.5, false}, {"boss", 16.5, 0.5, false}, {"boss", 5.5, 5.5, true}} {
		f := archer(t)
		e := f.mob(2, "creeper", 10.5, 0.5)
		switch c.name {
		case "":
		case "boss":
			f.boss(c.x, c.z)
		default:
			f.mob(3, c.name, c.x, c.z)
		}
		co := newCombat(&bot.Job{Bot: f.Bot}, "test")
		co.wasAt = f.Body.Position
		target := foe{Entity: e, kind: mobKinds[e.Type], distance: 10}
		if got := co.findShot([]foe{target}, []foe{target}) != nil; got != c.may {
			t.Errorf("%s at %v %v: it can shoot: %v", c.name, c.x, c.z, got)
		}
	}
}

func TestDoesNotShootThroughAWall(t *testing.T) {
	for height, may := range map[int]bool{0: true, 1: true, 2: false} {
		f := archer(t)
		if height > 0 {
			testworld.Fill(f.Grid, geom.Cell{X: 5, Y: 1, Z: -3}, geom.Cell{X: 5, Y: height, Z: 3}, "stone")
		}
		e := f.mob(2, "creeper", 10.5, 0.5)
		c := newCombat(&bot.Job{Bot: f.Bot}, "test")
		c.wasAt = f.Body.Position
		target := foe{Entity: e, kind: mobKinds[e.Type], distance: 10}
		if got := c.findShot([]foe{target}, []foe{target}) != nil; got != may {
			t.Errorf("a wall of %d: it can shoot: %v", height, got)
		}
	}
}

// It sees a creeper far away under a beam, and the arrow would fly into that.
func TestDoesNotShootIntoABeam(t *testing.T) {
	for _, hasBeam := range []bool{false, true} {
		f := archer(t)
		if hasBeam {
			testworld.Fill(f.Grid, geom.Cell{X: 17, Y: 2, Z: -3}, geom.Cell{X: 17, Y: 2, Z: 3}, "stone_slab[type=top]")
		}
		e := f.mob(2, "creeper", 28.5, 0.5)
		c := newCombat(&bot.Job{Bot: f.Bot}, "test")
		c.wasAt = f.Body.Position
		if got := c.shotAt(foe{Entity: e, kind: mobKinds[e.Type], distance: 28}) != nil; got == hasBeam {
			t.Errorf("a beam %v: it can shoot: %v", hasBeam, got)
		}
	}
}

// It holds the arrow back when somebody comes into its line just then, and shoots when they are gone.
func TestLooksAgainBeforeItShoots(t *testing.T) {
	f := archer(t)
	f.mob(2, "zombie", 11.5, 0.5)
	f.looseIn(fullDraw - 2)
	pig := f.mob(3, "pig", 5.5, 0.5)
	if got := f.looseIn(6); len(got) > 0 {
		t.Fatal("it shoots at the pig:", got)
	}
	f.put(pig, geom.Vec{X: 5.5, Y: 1, Z: 8.5})
	if got := f.looseIn(4); len(got) != 1 {
		t.Error("the line is free, and it has shot", got)
	}
}

// What gets near while it draws gets the sword.
func TestTakesItsSwordWhenSomebodyIsNear(t *testing.T) {
	f := archer(t)
	e := f.mob(2, "zombie", 9.5, 0.5)
	if f.looseIn(5); f.drawnFor == 0 {
		t.Fatal("it does not draw its bow")
	}
	f.put(e, f.Body.Position.Offset(2.2, 0, 0))
	if f.looseIn(2); f.drawnFor > 0 || f.Inventory.Held().Name() != "iron_sword" {
		t.Error("the bow is drawn and a zombie stands before the bot")
	}
	if f.looseIn(25); len(f.attacks) == 0 || len(f.looses) > 0 {
		t.Error("it has hit", len(f.attacks), "times, and shot", f.looses)
	}
}

// An archer on a pillar, to whom there is no way.
func TestShootsAtWhatItCannotReach(t *testing.T) {
	f := archer(t)
	testworld.Fill(f.Grid, geom.Cell{X: 8, Y: 1}, geom.Cell{X: 8, Y: 5}, "stone")
	f.mobAt(2, "skeleton", geom.Vec{X: 8.5, Y: 6, Z: 0.5})
	if got := f.looseIn(80); len(got) < 2 {
		t.Error("the shots at a skeleton on a pillar:", got)
	}
}

// From far away three arrows take less time than the way there and the blows.
func TestReckonsWithItsBow(t *testing.T) {
	for _, hasBow := range []bool{false, true} {
		f := archer(t)
		if !hasBow {
			f.Inventory.Slots[bot.FirstRowSlot+1] = protocol.Stack{}
		}
		f.Status.Health = 11
		e := f.mob(2, "skeleton", 12.5, 0.5)
		if got := chanceOf(f.Bot, []foe{{Entity: e, kind: mobKinds[e.Type], distance: 12}}); got.wins != hasBow {
			t.Errorf("with a bow %v: %+v", hasBow, got)
		}
	}
}

// At the end of a tunnel it gets no farther away from the archer, so it does not only wait there. It is too weak to go to them.
func TestShootsWhereItDoesNotGetAway(t *testing.T) {
	f := archer(t)
	f.boxedIn()
	f.Status.Health = 6
	f.mob(2, "skeleton", 12.5, 0.5)
	if got := f.looseIn(70); len(got) == 0 {
		t.Error("it does not shoot")
	}
}

// An archer or a witch right before it at the end of a tunnel, and it cannot win. It took its sword and its bow in turns there, and
// did nothing with either of them. Without a bow it hits 14 times in 200 ticks.
func TestHitsOrShootsWhoIsBeforeItInACorner(t *testing.T) {
	for _, c := range []struct {
		name   string
		health float64
	}{{"witch", 20}, {"skeleton", 4}} {
		for _, hasShield := range []bool{false, true} {
			f := archer(t)
			f.boxedIn()
			if f.Status.Health = c.health; hasShield {
				f.has(bot.OffhandSlot, aShield)
			}
			f.mob(2, c.name, 2.8, 0.5)
			f.mob(3, c.name, 6.5, 0.5)
			if f.looseIn(200); len(f.attacks)+len(f.looses) < 9 {
				t.Errorf("%s, shield %v: %d blows and %d shots in 200 ticks", c.name, hasShield, len(f.attacks), len(f.looses))
			}
		}
	}
}

// It looks for a way again and again. With its bow drawn it goes on meanwhile.
func TestGoesOnToDrawWhileItLooksForAWay(t *testing.T) {
	f := archer(t)
	c := newCombat(&bot.Job{Bot: f.Bot}, "test")
	c.search = &routine.Computation[[]geom.Cell]{}
	if !c.getsAway() {
		t.Error("it does not wait for the way")
	}
	f.Inventory.Hold(bot.FirstRowSlot + 1)
	f.run(1)
	c.drawnAt = f.Ticks - 1
	if c.getsAway() {
		t.Error("it puts its bow down for a way that it does not know yet")
	}
}

// A weak blow is enough to make it leave the commander alone, and that is sooner there than an arrow.
func TestGoesToWhoIsAtTheCommander(t *testing.T) {
	f := archer(t)
	f.boss(11.5, 2.5)
	f.mob(2, "zombie", 9.5, 0.5)
	if f.looseIn(4); f.drawnFor > 0 || f.Body.Position.X < 0.6 {
		t.Error("it draws its bow, at", f.Body.Position)
	}
}

// The player stands before the one that is after them, so the bot has no shot at that one. It shot at another one meanwhile, that
// was after the bot itself.
func TestShootsAtNobodyElseWhenSomebodyGoesForTheCommander(t *testing.T) {
	for _, c := range []struct {
		name              string
		hasBoss, isAngry  bool
		isNearestTheOther bool
		shoots            bool
	}{{"it goes for the commander", true, false, true, false}, {"it goes for the bot", true, true, true, true}, {"no commander", false, false, false, true}} {
		f := archer(t)
		if c.hasBoss {
			f.boss(5.5, 0.5)
		}
		co := newCombat(&bot.Job{Bot: f.Bot}, "test")
		co.wasAt = f.Body.Position
		e, other := f.mob(2, "skeleton", 9.5, 0.5), f.mob(3, "skeleton", 0.5, 8.5)
		target, near := foe{Entity: e, kind: mobKinds[e.Type], distance: 9}, foe{Entity: other, kind: mobKinds[other.Type], distance: 8}
		if c.isAngry {
			co.d.of(e).isAngryUntil = f.Ticks + 99
		}
		got := co.findShot(co.targets(target, []foe{near, target}), []foe{near, target})
		if (got != nil) != c.shoots || got != nil && (got.foe.ID == 3) != c.isNearestTheOther {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

// An archer at the commander turns round with the first blow as with the first arrow, and from up to 10 blocks away the blow comes sooner.
func TestHitsAnArcherAtTheCommanderWhenThatIsSooner(t *testing.T) {
	for distance, draws := range map[float64]bool{8: false, 14: true} {
		f := archer(t)
		f.boss(distance, 3.5)
		f.mob(2, "skeleton", 0.5+distance, 0.5)
		if f.looseIn(12); f.drawnFor > 0 != draws {
			t.Errorf("%.1f blocks away: it draws its bow: %v", distance, f.drawnFor > 0)
		}
	}
}

// ---- its arrows

func (f *field) arrowAt(id, by int, x float64) {
	f.Apply(protocol.AddEntity{Entity: id, Type: gamedata.EntityIDs[anArrow], Position: geom.Vec{X: x, Y: 1, Z: 0.5}, Extra: by})
}

// It picks up its own ones, and those of a skeleton cannot be taken. Only near ones, and only when nobody is a danger.
func TestPicksUpItsArrows(t *testing.T) {
	for _, c := range []struct {
		name  string
		by    int
		x     float64
		foe   string
		takes bool
	}{{"its own", 1, 5.5, "", true}, {"of a skeleton", 9, 5.5, "", false}, {"far away", 1, 14.5, "", false}, {"in a fight", 1, 5.5, "zombie", false}} {
		f := archer(t)
		f.arrowAt(40, c.by, c.x)
		if spoilsOf(f.Bot) != nil {
			t.Error(c.name, "- it goes there and the arrow still flies")
		}
		if c.by == 1 && len(dangersOf(f.Bot).arrows) > 0 {
			t.Error(c.name, "- it is afraid of it")
		}
		f.Ticks += arrowHasLanded + 1
		if c.foe != "" {
			f.mob(2, c.foe, 9.5, 0.5)
		}
		if got := spoilsOf(f.Bot) != nil; got != c.takes {
			t.Error(c.name, "- it picks it up:", got)
		}
	}
}

// The bow lies in the bag: then it comes into the row, and not into the place of the sword or of a tool.
func TestTakesItsBowIntoTheRow(t *testing.T) {
	f := archer(t)
	f.Inventory.Slots[bot.FirstRowSlot+1] = protocol.Stack{}
	f.has(15, aBow)
	for row := bot.FirstRowSlot + 1; row < bot.OffhandSlot; row++ {
		f.has(row, "dirt")
	}
	if slot, row, ok := bowToRow(f.Bot); !ok || slot != 15 || row != 1 {
		t.Error("from", slot, "to", row, ok)
	}
	f.has(bot.FirstRowSlot+1, "iron_pickaxe") // it came back for the next block, and the bow went out again
	if _, row, ok := bowToRow(f.Bot); !ok || row != 2 {
		t.Error("instead of the pickaxe, or to", row, ok)
	}
	for row := bot.FirstRowSlot + 2; row < bot.OffhandSlot; row++ {
		f.has(row, "stone_axe")
	}
	if _, row, ok := bowToRow(f.Bot); !ok || row != 1 {
		t.Error("with tools only to", row, ok)
	}
	f.has(bot.FirstRowSlot+3, aBow)
	if bowAtHand(f.Bot) != nil {
		t.Error("it has one in the row and wants another one there")
	}
}

// ---- to have one

var ironGear = itemCounts{"iron_pickaxe": 1, "iron_sword": 1, "iron_axe": 1, "iron_chestplate": 1, "iron_leggings": 1,
	"iron_helmet": 1, "iron_boots": 1, aShield: 1}

// 3 sticks and 3 string, after the shield and before the other tools of iron. It does not look for string.
func TestMakesABowWhenItHasString(t *testing.T) {
	rich := withItems(settled, itemCounts{"stone_pickaxe": 1, "stone_sword": 1, "stone_axe": 1, "torch": 16, "oak_log": 32, "cobblestone": 64,
		"iron_pickaxe": 1, "iron_ingot": 9, "stick": 9, "oak_planks": 30})
	l := newLife(t, withItems(rich, itemCounts{aShield: 1, "string": 2}))
	l.food, l.hasHome, l.hasChest = 99, true, true
	l.wants(nextOf(l.plan()), "craft at my table iron_sword 1")
	l.has["string"] = 3
	l.wants(nextOf(l.plan()), "craft at my table bow 1")
	l.has["string"], l.chest = 0, itemCounts{"string": 5}
	l.wants(nextOf(l.plan()), "take out string 3")
	l.has[aBow] = 1
	l.wants(nextOf(l.plan()), "craft at my table iron_sword 1")
}

// 4 arrows are a flint, a stick and a feather. It fills them up when half of them are gone, and only when it has a bow.
func TestMakesArrowsForItsBow(t *testing.T) {
	rich := withItems(forIron, ironGear, itemCounts{"oak_log": 40, "stick": 9})
	l := newLife(t, rich)
	l.food, l.hasHome, l.hasChest, l.seesFowl = 99, true, true, true
	if made := strings.Join(textsOf(l.plan("arrows")), ", "); made != "" {
		t.Error("without a bow it wants arrows:", made)
	}
	l.has[aBow] = 1
	if made := textsOf(l.plan("arrows")); !slices.Contains(made, "get more flint 4") || !slices.Contains(made, "get more feather 4") {
		t.Error("for arrows:", made)
	}
	l.live("arrows")
	if l.has[anArrow] != wantedArrows {
		t.Error("it has made", l.has[anArrow], "arrows:", l.done)
	}
	l.has = withItems(rich, itemCounts{aBow: 1, "flint": 2}) // it has found no more
	if made := textsOf(l.plan("arrows")); len(made) != 2 || made[0] != "get more feather 2" || made[1] != "craft at my table arrow 8" {
		t.Error("with two flints:", made)
	}
	for count, makes := range map[int]bool{7: true, 8: false} {
		l.has = withItems(rich, itemCounts{aBow: 1, anArrow: count})
		if got := len(textsOf(l.plan("arrows"))) > 0; got != makes {
			t.Error("with", count, "arrows it makes more:", got)
		}
	}
}

// What it needs for its bow does not go into the chest, or it would take it out again for ever.
func TestKeepsItsBowAndArrows(t *testing.T) {
	f := newField(t)
	f.has(15, aBow)
	f.Inventory.Slots[16] = protocol.Stack{Item: protocol.ItemNamed(anArrow), Count: 40}
	f.Inventory.Slots[17] = protocol.Stack{Item: protocol.ItemNamed("feather"), Count: 9}
	if got := notNeeded(f.Bot); len(got) != 1 || got["feather"] != 5 {
		t.Error("it puts away", got)
	}
}

// BenchmarkFootworkWithABow is the dearest tick of a fight, with all the ways to shoot and the line of the arrow.
func BenchmarkFootworkWithABow(b *testing.B) {
	t := &testing.T{}
	f := archer(t)
	f.has(bot.OffhandSlot, aShield)
	for i, at := range []geom.Vec{{X: 9.5, Y: 1, Z: 0.5}, {X: 0.5, Y: 1, Z: 9.5}} {
		f.mobAt(2+i, "skeleton", at).Data["living_entity_flags"] = usesItem
	}
	for i := range 6 {
		f.mob(10+i, "pig", 4.5+float64(i), 4.5)
	}
	c := newCombat(&bot.Job{Bot: f.Bot}, "test")
	c.wasAt = f.Body.Position
	foes := threats(f.Bot, 2, nil)
	for b.Loop() {
		c.shot = c.findShot(c.targets(foes[0], foes), foes)
		c.footwork(foes, foes[0].ID, 0, false)
	}
}

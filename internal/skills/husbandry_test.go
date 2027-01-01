package skills

import (
	"slices"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// What the animals eat and what tames them, from the wiki and not from the code.
func TestWhatAnimalsEat(t *testing.T) {
	for kind, want := range map[string]struct {
		eats, leaves string
		hasToBeTame  bool
	}{"cow": {"wheat", "carrot", false}, "pig": {"beetroot", "wheat", false}, "chicken": {"melon_seeds", "wheat", false},
		"wolf": {"cooked_beef", "bone", true}, "llama": {"hay_block", "wheat", true}, "horse": {"golden_carrot", "carrot", true}} {
		got := diets()[kind]
		if !slices.Contains(got.food, want.eats) || slices.Contains(got.food, want.leaves) || got.hasToBeTame != want.hasToBeTame {
			t.Errorf("%s: %+v", kind, got)
		}
	}
	for kind, want := range map[string]string{"wolf": "bone", "cat": "cod", "parrot": "wheat_seeds"} {
		if !slices.Contains(treats()[kind], want) || slices.Contains(treats()[kind], "wheat") {
			t.Errorf("%s: %v", kind, treats()[kind])
		}
	}
	if _, ok := diets()["villager"]; ok || treats()["horse"] != nil || diets()["zombie"].food != nil {
		t.Error("villagers need beds, and a horse has to be ridden", treats()["horse"])
	}
}

func TestWhichMobItIs(t *testing.T) {
	f := onFarm(t, protocol.Stack{})
	red, white := f.animal(30, "sheep", 2.5, 0.5, "wool", 14), f.animal(31, "sheep", 3.5, 0.5)
	plain, brown := f.animal(32, "mooshroom", 4.5, 0.5), f.animal(33, "mooshroom", 5.5, 0.5, "type", 1)
	wolf, dog := f.animal(34, "wolf", 2.5, 2.5), f.animal(35, "wolf", 2.5, 3.5, "flags", 4)
	horse, mine := f.animal(36, "horse", 2.5, 5.5), f.animal(37, "horse", 2.5, 7.5, "id_flags", 2)
	for name, want := range map[string][]*bot.Entity{
		"mob:sheep": {red, white}, "mob:sheep{color=red}": {red}, "mob:sheep{color=white}": {white}, "mob:mooshroom{variant=red}": {plain},
		"mob:mooshroom{variant=brown}": {brown}, "mob:wolf": {wolf, dog}, "mob:wolf{tame}": {dog}, "mob:horse{tame}": {mine}, "mob:horse": {horse, mine},
		"item:sheep": nil, "mob:cow": nil,
	} {
		for _, e := range []*bot.Entity{red, white, plain, brown, wolf, dog, horse, mine} {
			if got := isMob(e, name); got != slices.Contains(want, e) {
				t.Errorf("%d %s is %s: %v", e.ID, e.Name, name, got)
			}
		}
	}
}

// The server says of hearts when they come, and nothing when they end and when an animal can have young ones again.
func TestStageOfAnAnimal(t *testing.T) {
	f := onFarm(t, protocol.Stack{})
	cow, mate, far := f.animal(30, "cow", 2.5, 0.5), f.animal(31, "cow", 3.5, 0.5), f.animal(32, "cow", 9.5, 0.5)
	calf := f.animal(33, "cow", 2.5, 2.5, "baby", true)
	sheep, shorn := f.animal(34, "sheep", 4.5, 4.5), f.animal(35, "sheep", 5.5, 4.5, "wool", 16|3)
	wolf, villager := f.animal(36, "wolf", 2.5, 5.5), f.animal(37, "villager", 2.5, 7.5)
	check := func(what string, e *bot.Entity, want Stage) {
		t.Helper()
		if got := StageOf(f.Bot, e); got != want {
			t.Errorf("%s: %+v", what, got)
		}
	}
	can := Stage{CanBreed: true}
	check("a cow", cow, can)
	check("a calf", calf, Stage{IsYoung: true})
	check("a sheep", sheep, Stage{Wool: "white_wool", CanBreed: true})
	check("a shorn sheep", shorn, can)
	check("a wild wolf", wolf, Stage{})
	check("a villager", villager, Stage{})

	f.Apply(event(cow, hearts), event(far, hearts), event(mate, hearts), event(sheep, 6))
	check("with hearts", cow, Stage{IsInLove: true})
	check("another event", sheep, Stage{Wool: "white_wool", CanBreed: true})
	f.Apply(event(cow, hearts)) // the calf
	check("has a calf", cow, Stage{})
	check("its mate", mate, Stage{})
	check("one too far away to be its mate", far, Stage{IsInLove: true})
	f.Apply(protocol.DamageEvent{Entity: far.ID})
	check("after a blow", far, can)

	f.ticks(loveTicks + 1)
	check("it rests", cow, Stage{})
	f.ticks(loveRestTicks - loveTicks)
	check("it has rested", cow, can)
	f.Apply(event(cow, hearts))
	f.ticks(loveTicks + 1)
	check("the hearts are over without a mate", cow, can)
}

// A farm with cows that take wheat, as the real server answers. Those that rest say nothing.
func (f *farm) feeds(e *bot.Entity, item string, rests bool) {
	f.answers[e.ID] = func(int) []protocol.Event {
		held := f.Inventory.Held()
		if held.Name() != item || rests || StageOf(f.Bot, e).IsInLove {
			return nil
		}
		held.Count--
		return []protocol.Event{event(e, hearts), inHandNow(held)}
	}
}

func TestBreedsTwoThatCan(t *testing.T) {
	f := onFarm(t, some(5, "wheat"))
	resting, calf := f.animal(30, "cow", 2.5, 0.5), f.animal(31, "cow", 2.5, 2.5, "baby", true)
	pig, one, other := f.animal(32, "pig", 2.5, 3.5), f.animal(33, "cow", 5.5, 0.5), f.animal(34, "cow", 6.5, 2.5)
	f.feeds(resting, "wheat", true)
	f.feeds(one, "wheat", false)
	f.feeds(other, "wheat", false)
	for i := range 200 {
		f.later[f.Ticks+i] = func() {
			if StageOf(f.Bot, one).IsInLove && StageOf(f.Bot, other).IsInLove {
				f.Apply(event(one, hearts))
			}
		}
	}
	if end := f.run(func(j *bot.Job) { breedNear(j, "cow") }); end.Reason != "" {
		t.Fatal(end.Detail)
	}
	if !slices.Equal(f.clicks, []int{resting.ID, one.ID, other.ID}) || f.Inventory.Held().Count != 3 {
		t.Error(f.clicks, f.Inventory.Held(), calf.ID, pig.ID)
	}
	if end := f.run(func(j *bot.Job) { breedNear(j, "cow") }); end.Reason != routine.NotFound || f.Inventory.Held().Count != 3 {
		t.Error("they rest now", end.Detail)
	}
}

func TestBreedsNone(t *testing.T) {
	for what, c := range map[string]struct {
		hold   protocol.Stack
		far    float64
		reason routine.Reason
	}{"no food": {some(5, "carrot"), 3.5, routine.Missing}, "one is far from the other": {some(5, "wheat"), 15.5, routine.NotFound},
		"no calf comes": {some(5, "wheat"), 3.5, routine.Refused}} {
		f := onFarm(t, c.hold)
		f.feeds(f.animal(30, "cow", 2.5, 0.5), "wheat", false)
		f.feeds(f.animal(31, "cow", c.far, 0.5), "wheat", false)
		if end := f.run(func(j *bot.Job) { breedNear(j, "cow") }); end.Reason != c.reason {
			t.Errorf("%s: %s", what, end.Detail)
		}
	}
}

// The first two bones are in vain. When it is tame another one would make it sit down.
func TestTamesUntilItIsTame(t *testing.T) {
	f := onFarm(t, some(9, "bone"))
	wolf := f.animal(30, "wolf", 3.5, 0.5)
	f.answers[30] = func(n int) []protocol.Event {
		held := f.Inventory.Held()
		held.Count--
		if n < 3 {
			return []protocol.Event{event(wolf, 6), inHandNow(held)}
		}
		return []protocol.Event{event(wolf, isTamed), inHandNow(held), now(wolf, "flags", 4)}
	}
	for range 2 {
		if end := f.run(func(j *bot.Job) { tame(j, wolf) }); end.Reason != "" || len(f.clicks) != 3 {
			t.Error(end.Detail, f.clicks)
		}
	}
	angry := f.animal(31, "wolf", 3.5, 2.5)
	if end := f.run(func(j *bot.Job) { tame(j, angry) }); end.Reason != routine.Refused {
		t.Error(end.Detail)
	}
}

// What it gets from whom, and that it leaves who has nothing.
func TestTakesFromTheRightOnes(t *testing.T) {
	ways := map[string]fromMob{}
	for _, action := range []string{"shear", "use on mob"} {
		for _, w := range waysWith(action) {
			if f, ok := takingFrom(w); ok {
				ways[f.gives+" "+f.item+" "+f.mobs[0]] = f
			}
		}
	}
	f := onFarm(t, protocol.Stack{})
	mobs := map[string]*bot.Entity{
		"white": f.animal(30, "sheep", 2.5, 0.5), "red": f.animal(31, "sheep", 3.5, 0.5, "wool", 14), "shorn": f.animal(32, "sheep", 4.5, 0.5, "wool", 16),
		"lamb": f.animal(33, "sheep", 5.5, 0.5, "baby", true), "cow": f.animal(34, "cow", 2.5, 2.5), "calf": f.animal(35, "cow", 3.5, 2.5, "baby", true),
		"mooshroom": f.animal(36, "mooshroom", 4.5, 2.5), "golem": f.animal(37, "snow_golem", 5.5, 2.5), "bare golem": f.animal(38, "snow_golem", 6.5, 2.5, "pumpkin", 0),
		"cod": f.animal(39, "cod", 2.5, 4.5), "tadpole": f.animal(40, "tadpole", 2.5, 5.5),
	}
	for way, want := range map[string][]string{
		"item:white_wool shears mob:sheep{color=white}": {"white"}, "item:red_wool shears mob:sheep{color=red}": {"red"},
		"item:milk_bucket bucket mob:cow": {"cow", "mooshroom"}, "item:mushroom_stew bowl mob:mooshroom": {"mooshroom"},
		"item:carved_pumpkin shears mob:snow_golem": {"golem"}, "item:cod_bucket water_bucket mob:cod": {"cod"},
		"mob:sheep{color=red} red_dye mob:sheep": {"white", "lamb"},
	} {
		from, ok := ways[way]
		if !ok {
			t.Errorf("there is no %s", way)
		}
		for name, e := range mobs {
			if got := from.isRight(e); got != slices.Contains(want, name) {
				t.Errorf("%s from %s: %v", way, name, got)
			}
		}
	}
	for way := range ways {
		if ways[way].mobs[0] == "mob:ender_dragon" || ways[way].mobs[0] == "mob:dolphin" {
			t.Error(way)
		}
	}
}

// One cow has milk for both buckets. The bag is full: the last bucket makes room for its own milk, one of two does not.
func TestMilksWithRoom(t *testing.T) {
	for _, c := range []struct {
		buckets int
		isFull  bool
		reason  routine.Reason
		clicks  int
	}{{2, false, "", 1}, {1, true, "", 1}, {2, true, routine.Refused, 0}} {
		f := onFarm(t, some(c.buckets, "bucket"))
		if c.isFull {
			for slot := bot.MainSlot; slot < bot.OffhandSlot; slot++ {
				if f.Inventory.Slots[slot].IsEmpty() {
					f.Inventory.Slots[slot] = some(64, "stone")
				}
			}
		}
		cow := f.animal(30, "cow", 2.5, 0.5)
		f.answers[30] = func(int) []protocol.Event {
			if c.buckets == 1 {
				return []protocol.Event{inHandNow(some(1, "milk_bucket"))}
			}
			return []protocol.Event{inHandNow(some(1, "bucket")), protocol.ContainerSetSlot{Slot: bot.FirstRowSlot + 1, Stack: some(1, "milk_bucket")}}
		}
		if end := f.run(func(j *bot.Job) { milk(j, cow) }); end.Reason != c.reason || len(f.clicks) != c.clicks {
			t.Errorf("%+v: %s %v", c, end.Detail, f.clicks)
		}
	}
}

// From the knot on a fence the lead comes into the hand first, and with the second click it falls.
func TestLetsGo(t *testing.T) {
	f := onFarm(t, some(1, "lead"))
	cow := f.animal(30, "cow", 2.5, 0.5)
	f.Apply(protocol.SetEntityLink{Entity: 30, Holder: 77})
	f.answers[30] = func(n int) []protocol.Event {
		if !f.Inventory.Held().IsEmpty() {
			t.Error("with", f.Inventory.Held())
		}
		if n == 1 {
			return []protocol.Event{protocol.SetEntityLink{Entity: 30, Holder: 1}}
		}
		return []protocol.Event{protocol.SetEntityLink{Entity: 30}}
	}
	if end := f.run(func(j *bot.Job) { lead(j, cow) }); end.Reason != routine.Refused || len(f.clicks) > 0 {
		t.Error("it is on one already", end.Detail)
	}
	if end := f.run(func(j *bot.Job) { letGo(j, cow) }); end.Reason != "" || cow.IsOnLead || len(f.clicks) != 2 {
		t.Error(end.Detail, f.clicks)
	}
	if end := f.run(func(j *bot.Job) { letGo(j, cow) }); end.Reason != routine.NotFound {
		t.Error(end.Detail)
	}
}

func TestHealsAGolem(t *testing.T) {
	f := onFarm(t, some(5, "iron_ingot"))
	golem := f.animal(30, "iron_golem", 3.5, 0.5, "health", 60.0)
	f.answers[30] = func(n int) []protocol.Event {
		return []protocol.Event{inHandNow(some(5-n, "iron_ingot")), now(golem, "health", min(100, 60+25*float64(n)))}
	}
	if end := f.run(func(j *bot.Job) { healGolem(j, golem) }); end.Reason != "" || len(f.clicks) != 2 {
		t.Error(end.Detail, f.clicks)
	}
	if end := f.run(func(j *bot.Job) { healGolem(j, golem) }); end.Reason != routine.NotFound || len(f.clicks) != 2 {
		t.Error("it is well", end.Detail)
	}
}

// Only a tag that has the name.
func TestNamesIt(t *testing.T) {
	f := onFarm(t, some(1, "name_tag"))
	cow := f.animal(30, "cow", 2.5, 0.5)
	if end := f.run(func(j *bot.Job) { name(j, cow, "") }); end.Reason != routine.Missing || len(f.clicks) > 0 {
		t.Error(end.Detail)
	}
	berta := protocol.Stack{Item: protocol.ItemNamed("name_tag").With("custom_name", []byte("\b\x00\x05Berta")), Count: 1}
	f.Inventory.Slots[bot.FirstRowSlot+1] = berta
	f.answers[30] = func(int) []protocol.Event {
		if f.Inventory.Held() != berta {
			t.Error("with", f.Inventory.Held())
		}
		return []protocol.Event{protocol.ContainerSetSlot{Slot: bot.FirstRowSlot + 1}, now(cow, "custom_name", "Berta")}
	}
	if end := f.run(func(j *bot.Job) { name(j, cow, "Anna") }); end.Reason != routine.Missing || len(f.clicks) > 0 {
		t.Error("another name", end.Detail)
	}
	if end := f.run(func(j *bot.Job) { name(j, cow, "berta") }); end.Reason != "" || len(f.clicks) != 1 {
		t.Error(end.Detail, f.clicks)
	}
}

// What falls stays there, and the bot cannot pick it up. It does not go on until the brush breaks.
func TestStopsWhenItGetsNothing(t *testing.T) {
	f := onFarm(t, worn("brush", 0))
	e := f.animal(30, "armadillo", 3.5, 0.5)
	f.answers[30] = func(n int) []protocol.Event {
		out := append(f.falls(some(1, "armadillo_scute"), e.Position().Cell()), inHandNow(worn("brush", byte(16*n))))
		clear(f.later)
		return out
	}
	from := fromMob{item: "brush", mobs: []string{"mob:armadillo"}, gives: "item:armadillo_scute"}
	if end := f.run(func(j *bot.Job) { from.get(j, 2) }); end.Reason != routine.NotFound || len(f.clicks) != 1 {
		t.Error(end.Detail, f.clicks)
	}
}

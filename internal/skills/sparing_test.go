package skills

import (
	"testing"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

func (s *recorded) hasMade() { placesOf(s.Bot).hasMade(s.Bot, besideBot) }

// What the worlds and the features of the game have by themselves, and what only people and villages have.
func TestKnowsWhatSomebodyHasBuilt(t *testing.T) {
	for name, isBuilt := range map[string]bool{
		"oak_log": false, "melon": false, "pumpkin": false, "glowstone": false, "poppy": false, "short_grass": false,
		"obsidian": false, "ice": false, "bee_nest": false, "stone": false, "leaf_litter": false, "brain_coral_block": false,
		"oak_leaves[persistent=false,distance=2]": false, "red_mushroom_block": false, "packed_ice": false, "sculk": false,

		"oak_leaves[persistent=true]": true, "stripped_oak_log": true, "oak_planks": true, "glass": true, "chest": true,
		"gold_block": true, "wheat[age=7]": true, "farmland": true, "dirt_path": true, "white_wool": true, "torch": true,
		"composter": true, "beehive": true, "bricks": true, "creeper_head": true, "tnt": true, "stone_bricks": true,
	} {
		s := using(t, name, some(1, "stick"))
		if got := sparingOf(s.Bot).isBuilt(&s.Grid.View, besideBot); got != isBuilt {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestSparesWhatIsBesideAHouse(t *testing.T) {
	s := using(t, "oak_log", some(1, "stick"))
	view := &s.Grid.View
	if why := sparingOf(s.Bot).why(view, besideBot); !why.isAllowed() {
		t.Fatal(why)
	}
	corner := besideBot.Offset(1, 1, 1)
	for name, isSpared := range map[string]bool{"bricks": true, "torch": true, "melon": false} {
		testworld.Put(s.Grid, corner, name)
		if why := sparingOf(s.Bot).why(view, besideBot); why.isAllowed() == isSpared || isSpared && why.at != corner {
			t.Errorf("beside %s: %v", name, why)
		}
	}
	testworld.Put(s.Grid, corner, "bricks")
	placesOf(s.Bot).hasMade(s.Bot, corner)
	if why := sparingOf(s.Bot).why(view, besideBot); !why.isAllowed() {
		t.Errorf("beside its own bricks: %v", why)
	}
}

// What grows on a field that the bot has tilled is its own, also over a restart. The field beside it is not.
func TestKnowsItsOwnField(t *testing.T) {
	s := using(t, "wheat[age=7]", some(1, "stick"))
	testworld.Put(s.Grid, besideBot.Offset(0, -1, 0), "farmland")
	view, known := &s.Grid.View, placesOf(s.Bot)
	if !sparingOf(s.Bot).spares(view, besideBot) {
		t.Error("it takes the wheat of somebody")
	}
	known.hasMade(s.Bot, besideBot.Offset(0, -1, 0))
	text, err := known.toJSON()
	if err != nil {
		t.Fatal(err)
	}
	known.made = nil
	if err := known.fromJSON(text); err != nil {
		t.Fatal(err)
	}
	if why := sparingOf(s.Bot).why(view, besideBot); !why.isAllowed() {
		t.Errorf("its own wheat: %v", why)
	}
	testworld.Put(s.Grid, besideBot.Offset(0, -1, 1), "farmland")
	if !sparingOf(s.Bot).spares(view, besideBot) {
		t.Error("there is a field of somebody beside it")
	}
}

// Where a block of the bot stood, a player has put another one. That is not the bot's.
func TestKnowsWhenItsBlockIsAnotherOne(t *testing.T) {
	s := using(t, "composter", some(1, "stick"))
	s.hasMade()
	if why := sparingOf(s.Bot).why(&s.Grid.View, besideBot); !why.isAllowed() {
		t.Errorf("its own composter: %v", why)
	}
	testworld.Put(s.Grid, besideBot, "bookshelf")
	if !sparingOf(s.Bot).spares(&s.Grid.View, besideBot) {
		t.Error("it takes the bookshelf of somebody")
	}
	s.hasMade()
	if why := sparingOf(s.Bot).why(&s.Grid.View, besideBot); !why.isAllowed() || len(placesOf(s.Bot).made["overworld"]) != 1 {
		t.Errorf("its own bookshelf: %v, %v", why, placesOf(s.Bot).made)
	}
}

// The bot strips the tree behind and not the post of the house that is nearer, and when there is only the post, it says so.
func TestDoesNotStripTheHouseOfSomebody(t *testing.T) {
	s := using(t, "oak_log", worn("iron_axe", 0))
	testworld.Put(s.Grid, besideBot.Offset(0, 1, 0), "oak_planks")
	tree := geom.Cell{X: -6, Y: 1}
	testworld.Put(s.Grid, tree, "oak_log")
	s.answers = func(u used) []protocol.Event {
		return []protocol.Event{turns(u.cell, "stripped_oak_log"), s.is(u.side()), inHandNow(worn("iron_axe", 1))}
	}
	order, problem := makeOrder(s.Bot, "make", []string{"1", "block:stripped_oak_log"})
	if problem != "" {
		t.Fatal(problem)
	}
	if end := s.run(order.Run); end.Reason != "" || s.Grid.At(tree).Name != "stripped_oak_log" || s.Grid.At(besideBot).Name != "oak_log" {
		t.Errorf("%s %s: %s %s", end.Reason, end.Detail, s.Grid.At(tree).Name, s.Grid.At(besideBot).Name)
	}
	if end := s.run(order.Run); end.Reason != routine.NotFound || len(s.uses) != 1 {
		t.Errorf("%s %s, %d uses", end.Reason, end.Detail, len(s.uses))
	}
	if placesOf(s.Bot).madeIn("overworld")[tree] != "stripped_oak_log" {
		t.Error("it does not know that it has made that")
	}
}

// Its home is its own, and still nothing that it may take apart for what falls out.
func TestSparesItsOwnHome(t *testing.T) {
	a := livesAtHome(t)
	mine, ok := homeOf(a.Bot)
	if !ok {
		t.Fatal("it has no home")
	}
	rule, view := sparingOf(a.Bot), &a.Grid.View
	placesOf(a.Bot).hasMade(a.Bot, mine.furnace())
	if why := sparingOf(a.Bot).why(view, mine.furnace()); why.why != "it belongs to the home of the bot" {
		t.Errorf("its furnace: %v", why)
	}
	tree := origin.Offset(20, 0, 20)
	testworld.Put(a.Grid, tree, "oak_log")
	if why := rule.why(view, tree); !why.isAllowed() {
		t.Error(why)
	}
}

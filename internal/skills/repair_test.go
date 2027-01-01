package skills

import (
	"maps"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// furnished is a home as the bot lives in it, with the chest that it gets later, and with the blocks gone.
func furnished(t *testing.T, isGone func(h home, cell geom.Cell) bool) (y *lot, h home, gone []geom.Cell) {
	items := maps.Clone(forHome)
	items["oak_planks"] += 40
	y = onLot(t, testworld.Flat(), origin, items)
	y.setTime(1000)
	y.wantsEnd(BuildHome(), "", "")
	h, _ = homeOf(y.Bot)
	y.Grid.Change(h.chest(), testworld.State("chest"))
	for _, p := range homePlan(h).parts {
		if p.of == homeStuff && isGone(h, p.cell) {
			y.Grid.Change(p.cell, 0)
			gone = append(gone, p.cell)
		}
	}
	return y, h, gone
}

var repairOrder = bot.Order{Skill: repairKey, Title: repairKey, Run: repairHome}

// Things stand before a third of the walls, so what is gone behind them can only be placed from outside. An oak was a part
// of the west wall; the bot cut it, a block of the roof above the table was gone too, and it began a new home.
func TestRepairsWhatIsBehindTheFurniture(t *testing.T) {
	for name, isGone := range map[string]func(h home, c geom.Cell) bool{
		"roof above the table":  func(h home, c geom.Cell) bool { return c == h.table().Offset(0, 2, 0) },
		"wall behind the table": func(h home, c geom.Cell) bool { return c == h.at(1, 4) },
		"wall beside the chest": func(h home, c geom.Cell) bool { return c == h.at(2, 1) },
		"trunk, and the roof": func(h home, c geom.Cell) bool {
			return c.Y == h.Entrance.Y+2 || c == h.at(-2, 3) || c == h.at(-2, 3).Offset(0, 1, 0)
		},
		"wall behind everything": func(h home, c geom.Cell) bool { return c == h.at(2, 1) || c == h.at(2, 2) || c == h.at(2, 3) },
	} {
		t.Run(name, func(t *testing.T) {
			y, h, gone := furnished(t, isGone)
			if _, ok := homeOf(y.Bot); ok || len(gone) == 0 {
				t.Fatal("nothing is gone")
			}
			broken := len(y.broken)
			y.wantsEnd(repairOrder, "", "")
			if _, ok := homeOf(y.Bot); !ok {
				t.Error("it is not whole")
			}
			if len(y.broken) != broken || blocks.Of(y.Grid.At(h.chest()).ID).Name != "chest" {
				t.Error("it has taken something away", y.broken)
			}
		})
	}
}

// What lies in the ground under a table nobody gets to, and nobody comes in there.
func TestHasAHomeWithoutTheFloorUnderATable(t *testing.T) {
	y, _, _ := furnished(t, func(h home, c geom.Cell) bool { return c == h.table().Offset(0, -1, 0) })
	if _, ok := homeOf(y.Bot); !ok {
		t.Error("it is no home")
	}
	y, _, _ = furnished(t, func(h home, c geom.Cell) bool { return c == h.at(0, 1).Offset(0, -1, 0) })
	if _, ok := homeOf(y.Bot); ok {
		t.Error("there is a hole in the middle")
	}
}

// For one block that it cannot place it does not leave a house with all that is in it, and what it can mend it does.
func TestTriesToRepairBeforeItBuildsANewHome(t *testing.T) {
	stuck, free := geom.Cell{}, geom.Cell{}
	y, h, _ := furnished(t, func(h home, c geom.Cell) bool {
		stuck, free = h.table().Offset(0, 2, 0), h.at(0, 1).Offset(0, 2, 0)
		return c == stuck || c == free
	})
	y.Grid.Change(stuck, testworld.State("oak_fence")) // it does not take that away
	for name, count := range forHome {
		for range count {
			y.gets(name)
		}
	}
	plans := func() []string {
		return textsOf(newPlanner().Make(t.Context(), factsOf(y.Bot), plan.Question{Has: y.Inventory.Counts(),
			Refused: livingOf(y.Bot).refusedNow(y.Bot), Goals: []string{"home"}}))
	}
	for times := range mostRepairs {
		y.wants("before", strings.Join(plans(), ", "), repairKey)
		y.wantsEnd(repairOrder, routine.Blocked, "")
		y.wants("mended", blocks.Of(y.Grid.At(free).ID).Name, "oak_planks")
		livingOf(y.Bot).refuse(y.Bot, repairKey)
		if times < mostRepairs-1 {
			y.wants("after it", strings.Join(plans(), ", "), "")
			y.Ticks += mostRefused
		}
	}
	y.wants("in the end", strings.Join(plans(), ", "), "build my home")
	if placesOf(y.Bot).home == nil || placesOf(y.Bot).home.Entrance != h.Entrance {
		t.Error("it has forgotten its home")
	}
}

// Without its home it has no bed, and it repairs a few blocks in less time than it builds a whole one.
func TestRepairsItsHomeAlsoLateInTheDay(t *testing.T) {
	y, h, _ := furnished(t, func(h home, c geom.Cell) bool { return c == h.table().Offset(0, 2, 0) })
	for _, c := range []struct {
		time int
		far  int // blocks from home
		want string
	}{{1000, 0, repairKey}, {lateForBuilding + 500, 0, repairKey}, {lateForBuilding + 500, 150, ""}, {duskTicks - 1000, 150, ""},
		{duskTicks - 1000, 20, repairKey}, {darkTicks - 3343, 155, repairKey}, {duskTicks + 100, 0, ""}, {darkTicks + 100, 0, ""}, {lightTicks + 10, 0, repairKey}} {
		y.setTime(c.time)
		y.Body.Position = middle(h.Entrance.Offset(c.far, 0, 0))
		made := newPlanner().Make(t.Context(), factsOf(y.Bot), plan.Question{Has: y.Inventory.Counts(), Goals: []string{"home"}})
		if got := strings.Join(textsOf(made), ", "); got != c.want {
			t.Errorf("at %d, %d blocks away: %q instead of %q", c.time, c.far, got, c.want)
		}
	}
}

// It went away to look for wool, though its bed stood in the home with a hole. And from afar, where it does not see the
// hole, it believed that all was well.
func TestKnowsFromAfarThatItsHomeIsBroken(t *testing.T) {
	y, h, gone := furnished(t, func(h home, c geom.Cell) bool { return c == h.table().Offset(0, 2, 0) })
	plans := func(y *lot, goals ...string) string {
		made := newPlanner().Make(t.Context(), factsOf(y.Bot), plan.Question{Has: y.Inventory.Counts(), Goals: goals})
		return strings.Join(textsOf(made), ", ")
	}
	y.wants("near", plans(y, "bed", "home"), repairKey)
	seen := map[geom.Cell]int{}
	for dx := -8; dx <= 8; dx++ {
		for dz := -8; dz <= 8; dz++ {
			for dy := -1; dy <= 5; dy++ {
				cell := h.Entrance.Offset(dx, dy, dz)
				seen[cell] = y.Grid.At(cell).ID
				y.Grid.Change(cell, blocks.UnseenID)
			}
		}
	}
	y.Body.Position = middle(h.Entrance.Offset(100, 0, 0))
	y.wants("from afar", plans(y, "bed", "home"), repairKey)

	text, err := placesOf(y.Bot).toJSON()
	if err != nil {
		t.Fatal(err)
	}
	placesOf(y.Bot).broken = nil
	if err := placesOf(y.Bot).fromJSON(text); err != nil {
		t.Fatal(err)
	}
	y.wants("after a restart", plans(y, "bed", "home"), repairKey)

	for cell, was := range seen {
		y.Grid.Change(cell, was)
	}
	y.Grid.Change(gone[0], testworld.State("stone")) // somebody else has mended it
	y.wants("mended", plans(y, "bed", "home"), "")
	y.Grid.Change(h.bed(), 0)
	y.Grid.Change(h.bed().Add(h.Inwards), 0)
	if got := plans(y, "bed"); !strings.Contains(got, "bed") {
		t.Error("without a bed there it needs one:", got)
	}
}

// On its bed the head of the bot is in the cell of the roof, and the server places nothing into it. It tried three times. And
// when it closes the roof around itself there, it does not get down any more.
func TestRepairsTheRoofAboveItsBed(t *testing.T) {
	for _, far := range []int{2, 3} { // the foot of the bed, and its head
		for name, isGone := range map[string]func(h home, c geom.Cell) bool{
			"all of it": func(h home, c geom.Cell) bool { return c.Y == h.Entrance.Y+2 },
			"two": func(h home, c geom.Cell) bool {
				return c == h.at(-1, far).Offset(0, 2, 0) || c == h.at(0, far).Offset(0, 2, 0)
			},
			"three": func(h home, c geom.Cell) bool {
				return c == h.at(-1, 2).Offset(0, 2, 0) || c == h.at(-1, 3).Offset(0, 2, 0) || c == h.at(0, far).Offset(0, 2, 0)
			},
		} {
			y, h, _ := furnished(t, isGone)
			y.Body.Position = middle(h.at(-1, far)).Offset(0, 0.5625, 0)
			y.ticks(5)
			if at := standsOn(y.Bot).cell; at != h.at(-1, far) {
				t.Fatal("it does not stand on the bed, but at", at)
			}
			y.wantsEnd(repairOrder, "", "")
			if _, ok := homeOf(y.Bot); !ok {
				t.Errorf("%s of the roof gone, %d from the door: it is not whole", name, far)
			}
			if y.Body.Position.Y > float64(h.Entrance.Y) {
				t.Errorf("%s of the roof gone, %d from the door: it is on a thing, at %v", name, far, y.Body.Position)
			}
		}
	}
}

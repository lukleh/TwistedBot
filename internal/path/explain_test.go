package path_test

import (
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// The rules are those of the search. Each of them has to give its own reason.
func TestWhyNot(t *testing.T) {
	put := func(x, y, z int, block string) func(*grid.Grid) {
		return func(g *grid.Grid) { testworld.Put(g, cell(x, y, z), block) }
	}
	hide := func(x, y, z int) func(*grid.Grid) {
		return func(g *grid.Grid) { g.Change(cell(x, y, z), blocks.UnseenID) }
	}
	both := func(all ...func(*grid.Grid)) func(*grid.Grid) {
		return func(g *grid.Grid) {
			for _, change := range all {
				change(g)
			}
		}
	}
	for name, c := range map[string]struct {
		change func(*grid.Grid)
		from   geom.Cell
		to     geom.Cell
		want   path.Refusal
	}{
		"a wall":          {put(1, 1, 0, "stone"), cell(0, 1, 0), cell(1, 1, 0), path.NoRoom},
		"a fence":         {put(1, 1, 0, "oak_fence"), cell(0, 1, 0), cell(1, 1, 0), path.NoRoom},
		"lava":            {put(1, 1, 0, "lava"), cell(0, 1, 0), cell(1, 1, 0), path.Harmful},
		"over lava":       {put(1, 0, 0, "lava"), cell(0, 1, 0), cell(1, 1, 0), path.NoFloor},
		"not seen":        {hide(1, 1, 0), cell(0, 1, 0), cell(1, 1, 0), path.Unseen},
		"head not seen":   {hide(1, 2, 0), cell(0, 1, 0), cell(1, 1, 0), path.Unseen},
		"floor not seen":  {hide(1, 0, 0), cell(0, 1, 0), cell(1, 1, 0), path.UnseenFloor},
		"free":            {put(5, 1, 5, "stone"), cell(0, 1, 0), cell(1, 1, 0), path.Allowed},
		"a hole":          {put(1, 0, 0, "air"), cell(0, 1, 0), cell(1, 1, 0), path.NoFloor},
		"cactus":          {put(1, 1, 0, "cactus"), cell(0, 1, 0), cell(1, 1, 0), path.Harmful},
		"a low ceiling":   {put(1, 2, 0, "stone"), cell(0, 1, 0), cell(1, 1, 0), path.NoRoom},
		"far":             {put(5, 1, 5, "stone"), cell(0, 1, 0), cell(2, 1, 0), path.TooFar},
		"two blocks up":   {both(put(1, 1, 0, "stone"), put(1, 2, 0, "stone")), cell(0, 1, 0), cell(1, 3, 0), path.TooHigh},
		"beside a corner": {put(1, 1, 0, "cactus"), cell(0, 1, 0), cell(1, 1, 1), path.HarmfulCorner},
		"a jump under a ceiling": {both(put(1, 1, 0, "stone"), put(0, 3, 0, "stone")), cell(0, 1, 0), cell(1, 2, 0),
			path.NoRoomToRise},
		"up without a ladder": {put(5, 1, 5, "stone"), cell(0, 1, 0), cell(0, 2, 0), path.NoFloor},
	} {
		g := testworld.Flat()
		c.change(g)
		space := path.NewSpace(&g.View)
		if got := space.WhyNot(space.At(c.from), space.At(c.to)); got != c.want {
			t.Errorf("%s: %q instead of %q", name, got, c.want)
		}
	}
}

// The first live case: the bot has dug a step beside it, but has not seen what is under it.
func TestExplainsAGoalWithNothingKnownBelow(t *testing.T) {
	world := testworld.Scene(geom.Cell{X: 0, Y: 0, Z: 0}, map[rune]string{'#': "stone"},
		"???\n###\n???", "???\n?.?\n???", "???\n?..\n???", "???\n?..\n???", "???\n?..\n???")
	start, goal := geom.Cell{X: 1, Y: 1, Z: 1}, geom.Cell{X: 2, Y: 2, Z: 1}
	result := path.Find(t.Context(), &world.View, path.Query{Start: start, Goals: []geom.Cell{goal}})
	if result.Outcome != path.NoWay {
		t.Fatal(result.Outcome)
	}
	e := result.Reached.Explain([]geom.Cell{goal})
	if g := e.Goals[0]; g.Why != path.UnseenFloor || g.Feet != "air" || g.Below != "unseen" {
		t.Errorf("%+v", g)
	}
	if len(e.Nearest) != 1 || e.Nearest[0].Cell != start {
		t.Error(e.Nearest)
	}
	wanted := path.RefusedStep{Step: path.Step{From: start, To: goal}, Why: path.UnseenFloor, IsReached: true,
		Head: "air", Feet: "air", Below: "unseen"}
	found := false
	for _, r := range e.Refused {
		found = found || r == wanted
	}
	if text := e.String(); !found || !strings.Contains(text, "below unseen") {
		t.Error(text)
	}
}

func TestExplainsWhatTheQueryForbids(t *testing.T) {
	g := testworld.Flat()
	from, to := cell(0, 1, 0), cell(1, 1, 0)
	query := path.Query{Start: from, Goals: []geom.Cell{to}, Among: []geom.Cell{to}, Avoid: []path.Step{{From: from, To: to}}}
	result := path.Find(t.Context(), &g.View, query)
	e := result.Reached.Explain(query.Goals)
	for _, r := range e.Refused {
		if r.From == from && r.To == to && r.Why == path.Avoided && r.IsReached {
			return
		}
	}
	t.Error(e)
}

func TestSceneIsUnseenAround(t *testing.T) {
	g := testworld.Scene(geom.Cell{X: 14, Y: -3, Z: -2}, map[rune]string{'l': "ladder[facing=east]"}, "...\n.l.", "???\n.?.")
	for at, want := range map[geom.Cell]string{{X: 15, Y: -3, Z: -1}: "ladder", {X: 16, Y: -3, Z: -2}: "air", {X: 14, Y: -2, Z: -1}: "air",
		{X: 14, Y: -2, Z: -2}: "unseen", {X: 13, Y: -3, Z: -2}: "unseen", {X: 14, Y: -1, Z: -2}: "unseen"} {
		if got := g.At(at).Name; got != want {
			t.Errorf("%s at %v instead of %s", got, at, want)
		}
	}
}

package skills

import (
	"slices"
	"strings"
	"sync"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/know"
)

// One rule is for every block that the bot looks for, to dig it or to change it with a tool: it leaves alone what somebody
// has built, and what is right beside that. Nobody writes on a block who has made it, so the bot takes for built what
// there is not in the open country. What it has made or placed by itself it may use and take again, but not its home and
// the things in it.
//
// The rule is for what the bot finds by itself. Who gives it an order for one given block has chosen that one.

const softest = 0.1

// growsWild are the blocks that there are in the open country, by the worlds and the features of the game. Of those that
// people make too, such as glass and gold blocks, there are so few there that the bot leaves them.
var growsWild = sync.OnceValue(func() map[string]bool {
	out := map[string]bool{}
	for _, name := range know.Things() {
		block, isBlock := strings.CutPrefix(name, "block:")
		if !isBlock || !slices.ContainsFunc(know.To(named(name)), func(w *know.Way) bool {
			return strings.HasPrefix(w.Source, "counted in worlds") || strings.HasPrefix(w.Source, "worldgen/")
		}) {
			continue
		}
		if block, _, _ = strings.Cut(block, "{"); !isProduct(block) && !strings.HasSuffix(block, "_head") { // a trophy of somebody
			out[block] = true
		}
	}
	return out
})

// isProduct is whether the block is made of other things, and is not one from which they fall out again, such as a melon.
// Stone is made too, and there is so much of it in every world that nobody has to have made it. Nobody builds with what
// breaks at a touch, such as the litter of leaves.
func isProduct(block string) bool {
	item, isItem := know.Named("item:" + block)
	if !isItem || slices.ContainsFunc(know.To(named("block:"+block)), func(w *know.Way) bool {
		return strings.HasPrefix(w.Source, "counted in worlds")
	}) || firstStates()[block].Hardness <= softest {
		return false
	}
	isMade := slices.ContainsFunc(know.To(item), func(w *know.Way) bool {
		return slices.Contains([]string{"craft", "smelt", "cut stone"}, w.Action.String())
	})
	return isMade && !slices.ContainsFunc(know.For(named("block:"+block)), func(w *know.Way) bool {
		return w.Action.String() == "dig" && !givesAny(w, "item:"+block)
	})
}

// sparing knows what the bot leaves alone, as values for other threads.
type sparing struct {
	*layer
	made map[geom.Cell]string // the name of the block
}

func sparingOf(b *bot.Bot) *sparing {
	s := &sparing{layerOf(b, &trade{soil: soilOf(b, nil, ""), replaces: replaceableBlocks(b)}), placesOf(b).madeIn(b.Dimension.Name)}
	for number := range gamedata.Blocks { // these traits are only for this rule
		if growsWild()[gamedata.Blocks[number].Name] {
			s.traits[number] |= isNatural
		}
	}
	return s
}

// isBuilt is whether somebody else has made it. What grows on a field of the bot is its own.
func (s *sparing) isBuilt(view *grid.View, cell geom.Cell) bool {
	below := cell.Offset(0, -1, 0)
	isItsPlant := s.hasMade(view, below) && len(view.At(cell).Collision) == 0
	return !s.hasMade(view, cell) && !isItsPlant && s.layer.isBuilt(view, cell)
}

// hasMade is whether the bot has made what is there. Another block in the same place somebody else has put there.
func (s *sparing) hasMade(view *grid.View, cell geom.Cell) bool {
	name, ok := s.made[cell]
	return ok && name == view.At(cell).Name
}

// why the bot must not take or change the block, or that it may.
func (s *sparing) why(view *grid.View, cell geom.Cell) noDig {
	if s.things[cell] || s.home != nil && s.home.isPartOf(cell) {
		return noDig{why: "it belongs to the home of the bot", at: cell}
	}
	if s.hanging[cell] {
		return noDig{why: "something hangs on it", at: cell}
	}
	if s.isBuilt(view, cell) {
		return noDig{why: "somebody has built it", at: cell}
	}
	for x := -1; x <= 1; x++ {
		for y := -1; y <= 1; y++ {
			for z := -1; z <= 1; z++ {
				if beside := cell.Offset(x, y, z); view.At(beside).IsKnown() && s.isBuilt(view, beside) {
					return noDig{why: "this is beside it, and somebody has built it", at: beside}
				}
			}
		}
	}
	return noDig{}
}

func (s *sparing) spares(view *grid.View, cell geom.Cell) bool { return !s.why(view, cell).isAllowed() }

// madeBlock is one that the bot has placed or changed.
type madeBlock struct {
	cell geom.Cell
	name string
}

// hasMade remembers the block that is there now as one of the bot, so that it does not take it for one of a player. Also
// over a restart.
func (p *places) hasMade(b *bot.Bot, cell geom.Cell) {
	if p.made == nil {
		p.made = map[string][]madeBlock{}
	}
	all := slices.DeleteFunc(p.made[b.Dimension.Name], func(m madeBlock) bool { return m.cell == cell })
	all = append(all, madeBlock{cell, b.Grid.At(cell).Name})
	p.made[b.Dimension.Name] = all[max(0, len(all)-mostLaid):]
}

func (p *places) madeIn(dimension string) map[geom.Cell]string {
	out := map[geom.Cell]string{}
	for _, m := range p.made[dimension] {
		out[m.cell] = m.name
	}
	return out
}

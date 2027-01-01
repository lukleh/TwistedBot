package skills

import (
	"slices"
	"strconv"
	"strings"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/know"
)

const (
	farthestPlace = 30_000_000
	mostToCarry   = 2304
)

// Debug is the plugin with a command for each skill by itself.
func Debug(b *bot.Bot) {
	b.Command(bot.Command{Verb: "debug", Help: []string{
		"'debug inventoryselect item' takes the item in hand, such as 'debug inventoryselect iron pickaxe', 'best iron pickaxe' is the least worn one, " +
			"'debug get 5 beef' or 'debug get 5 cobblestone', 'debug place item x y z', 'debug use x y z', also break, open and close, " +
			"'debug put 5 item x y z', also take, 'debug smelt 5 item with fuel x y z', " +
			"'debug shelter' builds a hut for the night around the bot, " +
			"'debug useon item x y z' clicks with it on the block, 'debug fill bucket x y z', 'debug pour water bucket x y z', " +
			"'debug animal feed cow', also shear, milk, breed, tame, lead, let go, heal, cure and barter, 'debug animal dye sheep blue', " +
			"'debug animal name cow Berta', 'debug animal use wheat on cow', " +
			"'debug set lit false x y z', 'debug make 1 block:farmland' with what I have, 'debug cook 1 cooked beef' on a campfire, " +
			"'debug craft 5 item' or 'debug craft 5 item at x y z' with a crafting table, 'debug explore'"},
		Do: func(args []string) {
			if len(args) == 0 {
				b.Chat.Say("debug what?")
			} else if order, problem := debugOrder(b, args[0], args[1:]); problem != "" {
				b.Chat.Say(problem)
			} else {
				b.Jobs.Give(order)
			}
		}})
}

func debugOrder(b *bot.Bot, what string, args []string) (order bot.Order, problem string) {
	if what == "inventoryselect" {
		if len(args) == 0 {
			return order, "specify item"
		}
		if args[0] == "best" && len(args) > 1 {
			item, problem := itemOf(args[1:])
			return HoldBest(item), problem
		}
		item, problem := itemOf(args)
		return HoldItem(item), problem
	}
	if what == "get" {
		count, ok := 0, false
		if len(args) >= 2 {
			count, ok = countOf(args[0])
		}
		if !ok {
			return order, "get how many of what?"
		}
		item := strings.Join(args[1:], "_")
		if _, _, ok := sourceOf(b, item); !ok {
			return order, "I do not know where " + item + " comes from"
		}
		return Get(item, count), ""
	}
	if what == "shelter" {
		return TakeShelter(), ""
	}
	if what == "craft" {
		return craftOrder(args)
	}
	if what == "explore" {
		return Explore(), ""
	}
	if what == "make" || what == "cook" {
		return makeOrder(b, what, args)
	}
	if what == "animal" {
		return animalOrder(b, args)
	}
	if !slices.Contains([]string{"place", "useon", "fill", "pour", "set", "use", "break", "open", "close", "put", "take", "smelt"}, what) {
		return order, "unknown subject"
	}
	cell, ok := cellOf(args[max(0, len(args)-3):])
	if !ok {
		return order, "where? Three whole numbers, for example 10 64 -3"
	}
	args = args[:len(args)-3]
	switch what {
	case "use":
		return UseBlock(cell), ""
	case "break":
		return Break(cell, slices.Contains(args, "drop")), ""
	case "open", "close":
		return SetOpen(cell, what == "open"), ""
	case "set":
		if len(args) != 2 {
			return order, "set what to what?"
		}
		return SetState(cell, args[0], args[1]), ""
	case "place", "useon", "fill", "pour":
		if len(args) == 0 {
			return order, what + " what?"
		}
		item, problem := itemOf(args)
		order := map[string]func(string, geom.Cell) bot.Order{"place": Place, "useon": UseOn, "fill": Fill, "pour": Pour}[what]
		return order(item, cell), problem
	}
	fuel := ""
	if at := slices.Index(args, "with"); what == "smelt" && at >= 0 {
		if fuel, problem = itemOf(args[at+1:]); problem != "" {
			return order, problem
		}
		args = args[:at]
	}
	count, ok := 0, false
	if len(args) >= 2 {
		count, ok = countOf(args[0])
	}
	if !ok || what == "smelt" && fuel == "" {
		return order, what + " how many of what?"
	}
	item, problem := itemOf(args[1:])
	switch what {
	case "put":
		return Put(item, count, cell), problem
	case "take":
		return Take(item, count, cell), problem
	}
	return Smelt(item, count, fuel, cell), problem
}

// makeOrder is for a way of package know that the bot can do with what it has.
func makeOrder(b *bot.Bot, what string, args []string) (order bot.Order, problem string) {
	count, ok := 0, false
	if len(args) >= 2 {
		count, ok = countOf(args[0])
	}
	if !ok {
		return order, what + " how many of what?"
	}
	name := strings.Join(args[1:], "_")
	if what == "cook" {
		return CookOnFire(name, count), ""
	}
	if !strings.Contains(name, ":") {
		name = "item:" + name
	}
	thing, ok := know.Named(name)
	if !ok {
		return order, "there is no " + name
	}
	for _, w := range know.To(thing) {
		if m, ok := makingBy(w); ok && m.gives == name && m.item.has(b.Inventory) {
			return makeBy(w, count), ""
		}
		if f, ok := takingFrom(w); ok && f.gives == name && f.hand().has(b.Inventory) && len(seenMobs(b, f.isRight)) > 0 {
			return fromMobs(f, count), ""
		}
		if w.Action.String() == "place" && canPlace(w) && b.Inventory.Counts()[nameOf(w.Needs[0].Of[0])] > 0 {
			return PlaceNear(nameOf(w.Needs[0].Of[0])), ""
		}
	}
	return order, "I do not know how to make " + name + " with what I have"
}

// animalOrder is such as "feed cow", "dye sheep blue", "breed cow", "let go cow" or "use wheat seeds on chicken". It is
// for the nearest one.
func animalOrder(b *bot.Bot, args []string) (order bot.Order, problem string) {
	text, with := strings.Join(args, " "), ""
	if item, kind, ok := strings.Cut(strings.TrimPrefix(text, "use "), " on "); ok {
		if item != "my hand" {
			if with, problem = itemOf(strings.Fields(item)); problem != "" {
				return order, problem
			}
		}
		if e := nearestMob(b, kind); e != nil {
			return UseOnEntity(with, e), ""
		}
		return order, "I see no " + kind
	}
	if kind, ok := strings.CutPrefix(text, "breed "); ok {
		return BreedNear(strings.ReplaceAll(kind, " ", "_"), 1), ""
	}
	for what := range careOf {
		if kind, ok := strings.CutPrefix(text, what+" "); ok {
			if what == "name" || what == "dye" {
				kind, with, _ = strings.Cut(kind, " ")
			}
			if e := nearestMob(b, kind); e != nil {
				return CareFor(what, e, with), ""
			}
			return order, "I see no " + kind
		}
	}
	return order, "do what with the animal?"
}

func nearestMob(b *bot.Bot, kind string) *bot.Entity {
	kind = strings.ReplaceAll(kind, " ", "_")
	if near := seenMobs(b, func(e *bot.Entity) bool { return e.Name == kind }); len(near) > 0 {
		return near[0]
	}
	return nil
}

func craftOrder(args []string) (order bot.Order, problem string) {
	var table *geom.Cell
	if at := slices.Index(args, "at"); at >= 0 {
		cell, ok := cellOf(args[at+1:])
		if !ok {
			return order, "where? Three whole numbers, for example 10 64 -3"
		}
		args, table = args[:at], &cell
	}
	if len(args) < 2 {
		return order, "craft how many of what?"
	}
	count, ok := countOf(args[0])
	if !ok {
		return order, "craft how many of what?"
	}
	item, problem := itemOf(args[1:])
	return Craft(item, count, table), problem
}

func itemOf(words []string) (name, problem string) {
	name = strings.TrimPrefix(strings.Join(words, "_"), "minecraft:")
	if _, ok := gamedata.ItemIDs[name]; !ok {
		return name, "unknown item " + name
	}
	return name, ""
}

func countOf(word string) (int, bool) {
	count, err := strconv.Atoi(word)
	return count, err == nil && count > 0 && count <= mostToCarry
}

func cellOf(words []string) (geom.Cell, bool) {
	var numbers [3]int
	if len(words) != 3 {
		return geom.Cell{}, false
	}
	for i, word := range words {
		n, err := strconv.Atoi(word)
		if err != nil || max(n, -n) > farthestPlace {
			return geom.Cell{}, false
		}
		numbers[i] = n
	}
	return geom.Cell{X: numbers[0], Y: numbers[1], Z: numbers[2]}, true
}

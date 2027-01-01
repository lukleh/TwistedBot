package skills

import (
	"math"
	"strings"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Taking the right item into the hand. What is right is asked of the whole stack, with its data: two pickaxes of iron can
// differ in their wear and enchantments, and all potions have the same name.

// inHand is what to have in the hand.
type inHand struct {
	name       string                         // for messages, such as "iron_pickaxe"
	isRight    func(protocol.Stack) bool      // nil when it does not matter, then the bot keeps what it holds
	isBetter   func(a, b protocol.Stack) bool // nil when all that are right are as good
	mayBeEmpty bool                           // it can also be an empty hand
}

var (
	// whatever the bot holds just now: some blocks take a click from every hand.
	whatever = inHand{name: "my hand"}
	// noItem can also be something that does nothing when the bot clicks with it.
	noItem = inHand{name: "my free hand", isRight: isHarmless, mayBeEmpty: true}
)

// itemNamed is any of these. Water in a bottle is an item of its own here, as it is in package know.
func itemNamed(names ...string) inHand {
	return inHand{name: names[0], isRight: func(stack protocol.Stack) bool {
		for _, name := range names {
			if stack.Name() == name || name == waterInBottle && isWaterInBottle(stack) {
				return true
			}
		}
		return false
	}}
}

const waterInBottle = "potion{water}"

func isWaterInBottle(stack protocol.Stack) bool {
	inside, _ := stack.Potion()
	return stack.Name() == "potion" && inside.Kind == "water"
}

// isItem is whether the stack is what package know calls so, such as "potion{fire_resistance}" or
// "enchanted_book{soul_speed}".
func isItem(b *bot.Bot, stack protocol.Stack, thing string) bool {
	name, more, hasMore := strings.Cut(strings.TrimSuffix(thing, "}"), "{")
	if stack.Name() != name || !hasMore {
		return stack.Name() == name
	}
	inside, _ := stack.Potion()
	return inside.Kind == more || b.Enchantments(stack.Item)[more] > 0
}

// lastsLongest is that one of them which can still be used the most times.
func (t inHand) lastsLongest() inHand {
	t.isBetter = func(a, b protocol.Stack) bool { return usesLeft(a) > usesLeft(b) }
	return t
}

// wornMost is that one of them which breaks first, to spare the others.
func (t inHand) wornMost() inHand {
	t.isBetter = func(a, b protocol.Stack) bool { return usesLeft(a) < usesLeft(b) }
	return t
}

// cheapest is that one of them which is the smallest loss: without a name and enchantments if there is one, and worn.
func (t inHand) cheapest() inHand {
	isPlain := func(stack protocol.Stack) bool { return stack.CustomName() == "" && len(stack.Enchantments()) == 0 }
	t.isBetter = func(a, b protocol.Stack) bool {
		if isPlain(a) != isPlain(b) {
			return isPlain(a)
		}
		return usesLeft(a) < usesLeft(b)
	}
	return t
}

// usesLeft until the tool or the piece of armor breaks, 0 for what has no wear at all.
func usesLeft(stack protocol.Stack) int {
	if stack.IsUnbreakable() {
		return math.MaxInt
	}
	return stack.MaxDamage() - stack.Damage()
}

// has is whether the bot could take it into its hand.
func (t inHand) has(v *bot.Inventory) bool {
	if t.isRight == nil || t.mayBeEmpty {
		return true
	}
	_, ok := v.Best(t.isRight, t.isBetter)
	return ok
}

func (t inHand) orMissing(v *bot.Inventory) {
	if !t.has(v) {
		routine.Fail(routine.Missing, "don't have %s in my inventory", t.name)
	}
}

func HoldItem(name string) bot.Order {
	return bot.Order{Skill: "hold item", Args: map[string]any{"item_name": name}, Title: "hold item " + name,
		Run: func(j *bot.Job) { hold(j, name) }}
}

// HoldBest is that one of the items with the name which lasts the longest.
func HoldBest(name string) bot.Order {
	return bot.Order{Skill: "hold best item", Args: map[string]any{"item_name": name}, Title: "hold the best " + name,
		Run: func(j *bot.Job) { holdThe(j, itemNamed(name).lastsLongest()) }}
}

func hold(j *bot.Job, name string) { holdThe(j, itemNamed(name)) }

// holdThe best one of what is right, and say what that is.
func holdThe(j *bot.Job, t inHand) protocol.Stack {
	v := j.Bot.Inventory
	if t.mayBeEmpty {
		freeHand(j, t.isRight)
	} else if t.isRight != nil {
		t.orMissing(v)
		slot, ok := v.Best(t.isRight, t.isBetter)
		if slot != bot.FirstRowSlot+v.ActiveSlot {
			v.Hold(slot)
		}
		if !bot.IsInRow(slot) { // once: before the answer comes, another click would undo it
			j.Until(func() bool { slot, ok = v.Best(t.isRight, t.isBetter); return ok && bot.IsInRow(slot) }, mostAnswerTicks,
				routine.Refused, "hold item %s failed, the server did not accept it", t.name)
			v.Hold(slot)
		}
	}
	return v.Held()
}

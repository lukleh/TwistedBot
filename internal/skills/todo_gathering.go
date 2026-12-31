package skills

import (
	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Not built yet: the gathering part.

func notYet() { routine.Fail(routine.Missing, "I have not learnt that yet") }

// wanted is what the bot collects: one kind of item, or some that are as good as each other.
type wanted struct {
	name   string // for messages, such as "logs"
	where  string // it is found, such as "trees"
	isItem func(protocol.Stack) bool
}

// held is how many of them the bot has.
func (w wanted) held(b *bot.Bot) (count int) {
	for _, slot := range b.Inventory.Occupied() {
		if item := b.Inventory.Slots[slot]; w.isItem(item) {
			count += item.Count
		}
	}
	return count
}

// source is where the bot gets something from: trees, the ground or animals. One is made for each order.
type source interface {
	// nearest is where the next piece is, so that what lies around is picked up before the bot goes far away. Lying is
	// what the bot still has to pick up, by the name of the item: it does not look for what has no room then. Not ok
	// when there is no piece that the bot could get.
	nearest(j *bot.Job, lying map[string]int) (at geom.Vec, ok bool)
	// get goes there and digs the block or kills the animal. It returns how many items should have fallen from it, 0 when
	// that is not known. Not ok when it could not get to it, then it does not try the same again. Other problems are
	// failures.
	get(j *bot.Job) (falls int, ok bool)
	// pickUp what has fallen, in the way that is safe there.
	pickUp(j *bot.Job, drop *bot.Entity)
	// moved: the bot is somewhere else now, so it can try again what it could not get to.
	moved()
	// whyNoMore says why nearest has found nothing.
	whyNoMore() (routine.Reason, string)
}

// sourceOf is what the bot has to do for an item: "logs" for those of any tree, "meat" for any of it, or the name of an
// item. Not ok when it does not know where to get that.
func sourceOf(b *bot.Bot, what string) (w wanted, from source, ok bool) { return w, nil, false }

// collect until the bot has so many of them, with those it had before.
func collect(j *bot.Job, w wanted, count int, from source) { notYet() }

// pickUp goes near enough, and again when it turns out that the thing is elsewhere. Done when it is not there any more,
// whoever has it. Choose can leave out some of the cells to go to, or is nil.
func pickUp(j *bot.Job, drop *bot.Entity, choose func([]geom.Cell) []geom.Cell) { notYet() }

// holdsSomething is whether lava would flow in when the block is gone, or a thing of a player would fall down.
func holdsSomething(b *bot.Bot, cell geom.Cell) bool { return true }

// isPlainLog is whether the block is a log as a tree has it, and not stripped.
func isPlainLog(name string) bool { return false }

// isGrownLeaf is whether the leaves have grown there, and nobody has placed them.
func isGrownLeaf(state *blocks.State) bool { return false }

// askForContent of the inventory: what was picked up comes there later than it is gone from the ground.
func askForContent(j *bot.Job) { notYet() }

// Get so many of it for the bot itself, with those it had before.
func Get(what string, count int) bot.Order {
	return bot.Order{Skill: "get", Title: "get " + what, Run: func(*bot.Job) { notYet() }}
}

// Gathering is the plugin with the command "bring".
func Gathering(b *bot.Bot) {}

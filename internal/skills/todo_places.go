package skills

import (
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
)

// Not built yet: the ground, new land, and the places that the bot remembers.

// whereDied is the name of the place where the things of the bot lie.
const whereDied = "where I died"

// places are what the bot remembers, also when it is started again.
type places struct {
	home  *home
	chest map[string]int // how many of each it has put into the chest at home; nil without a chest
}

func placesOf(b *bot.Bot) *places { return bot.State[places](b) }

// remember the place by a name, in this dimension.
func (p *places) remember(b *bot.Bot, name string, cell geom.Cell) {}

// find it, when it is in this dimension.
func (p *places) find(b *bot.Bot, name string) (cell geom.Cell, ok bool) { return cell, false }

func (p *places) forget(name string) {}

// goFar goes to the place, or beside it. Over the ways that the bot remembers when it is not near.
func goFar(j *bot.Job, cell geom.Cell) { notYet() }

// fetchThings from where the bot has died. It tries once: what has killed it can still be there.
func fetchThings(j *bot.Job) { notYet() }

// explore goes to land that the bot has not seen.
func explore(j *bot.Job) { notYet() }

func Explore() bot.Order { return bot.Order{Skill: "explore", Title: "explore", Run: explore} }

// isMined is whether the item comes from the ground.
func isMined(item string) bool { return false }

func newGround(b *bot.Bot, item string) (wanted, source) { return wanted{}, nil }

// Memory is the plugin that remembers places and ways, with the commands "remember" and "go" to such a place. The file
// is where it keeps them, or empty.
func Memory(file string) bot.Plugin { return func(*bot.Bot) {} }

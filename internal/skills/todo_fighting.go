package skills

import "github.com/lukleh/TwistedBot/internal/bot"

// Not built yet: mobs, fire, water and hunting.

// isCaught is whether the item comes from animals. "meat" is any of it.
func isCaught(item string) bool { return false }

func newHunt(b *bot.Bot, item string) (wanted, source) { return wanted{}, nil }

// isWild is whether nobody keeps the animal: it has no name, no lead and no owner.
func isWild(animal *bot.Entity) bool { return false }

// woolOf is the name of the wool that a sheep has now. Not ok for a sheared one, a lamb, or another animal.
func woolOf(animal *bot.Entity) (name string, ok bool) { return "", false }

// getUp from the bed, when the bot is in one.
func getUp(b *bot.Bot) {}

// Safety is the plugin with what goes before everything else: monsters near the bot or the commander, fire, lava, air.
func Safety(b *bot.Bot) {}

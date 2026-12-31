package skills

import (
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
)

// Not built yet: beds, shelter for the night, the home, the chest in it, and what the bot looks after itself for.

const (
	blocksForRoom = 20 // for a closed room with a bed in it
	blocksForHome = 90
	torchesInHome = 3
)

// isBuildingMaterial is whether the bot builds a hut or a room from the item, such as earth, stone or planks.
func isBuildingMaterial(item string) bool { return false }

// isHomeMaterial is whether it builds its home from the item.
func isHomeMaterial(item string) bool { return false }

// homeOf the bot when it is whole, in this dimension and not too far to live there.
func homeOf(b *bot.Bot) (h home, ok bool) { return h, false }

// goHome into the house, and close the door.
func goHome(j *bot.Job, h home) { notYet() }

// buildHome at the best site near, with all that belongs into it. The bot has to have blocksForHome of the material, a
// door, a crafting table, a furnace, a bed and torchesInHome torches.
func buildHome(j *bot.Job) { notYet() }

// isTooLateToBuild is whether the home would not be ready before the night.
func isTooLateToBuild(b *bot.Bot) bool { return true }

// placedBed is the bed that the bot has placed outside of its home and has to take with it again.
func placedBed(b *bot.Bot) (cell geom.Cell, ok bool) { return cell, false }

// takeBed takes it.
func takeBed(j *bot.Job) { notYet() }

// chestAtHome is where it is, if there is one.
func chestAtHome(b *bot.Bot) (cell geom.Cell, ok bool) { return cell, false }

// surplus is what is worth carrying to the chest now: how many of each item. Empty when it is not worth the way.
func surplus(b *bot.Bot) map[string]int { return nil }

// placeChest at home. The bot has one.
func placeChest(j *bot.Job) { notYet() }

// putAway the surplus.
func putAway(j *bot.Job) { notYet() }

// takeOut of the chest at home.
func takeOut(j *bot.Job, item string, count int) { notYet() }

// Upkeep is the plugin with what the bot needs, whatever it does: it eats, wears the best armor, places light, and
// spends the night in its home, in a room with its bed, or in a hut.
func Upkeep(b *bot.Bot) {}

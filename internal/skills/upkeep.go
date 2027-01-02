package skills

import "github.com/lukleh/TwistedBot/internal/bot"

// Upkeep is the plugin with what the bot needs, whatever it does: it eats, wears the best armor, places light, and
// spends the night in its home, in a room with its bed, or in a hut. Alone it also gets well there after a fight, and
// sees to it that it comes back there after a death.
func Upkeep(b *bot.Bot) {
	b.Need("hunger", true, hunger)
	b.Need("armor", true, armor)
	b.Need("bow", true, bowAtHand)
	b.Need("spoils", false, spoilsOf)
	b.Need("light", false, lightForCommander)
	b.Need("shut in", false, shutIn)
	b.Need("night", false, night)
	b.Need("night alone", false, nightAlone)
	b.Need("well again", false, healAlone)
	b.Need("room", false, makeRoom)
	b.Need("respawn at home", false, respawnAtHome)
	watchRespawn(b)
	b.Alarm("hut in the way", beforeOrders, hutInTheWay)
}

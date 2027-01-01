package skills

import (
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Where the bot comes back after a death: at the bed that it has clicked last, as long as that stands there. So a bed on
// the way, or its own that it has moved, would send it back to where the world begins, however far that is.

const (
	noBedLeft      = "block.minecraft.spawn.not_valid"
	respawnRetryIn = 1200 // ticks
)

// comesBackTo the bed from now on. The server sets it before it looks whether the bot can sleep now
// (ServerPlayer.startSleepInBed).
func comesBackTo(b *bot.Bot, bed geom.Cell) {
	placesOf(b).respawn = &knownPlace{b.Dimension.Name, bed}
}

// comesBackHome is whether that is its bed there. The server knows it by its head, the bot by either half.
func comesBackHome(b *bot.Bot, mine home) bool {
	at := placesOf(b).respawn
	return at != nil && at.Dimension == mine.Dimension && (at.Cell == mine.bed() || at.Cell == mine.bed().Add(mine.Inwards))
}

func watchRespawn(b *bot.Bot) {
	bot.On(b, func(e protocol.SystemChat) {
		if e.Message == noBedLeft {
			placesOf(b).respawn = nil
		}
	})
}

// respawnAtHome is a need: when the bot is at home, has its bed there and would not come back there, it clicks on it. By day
// too, then it only cannot sleep.
func respawnAtHome(b *bot.Bot) func(*bot.Job) {
	mine, ok := homeOf(b)
	if !ok || !isAlone(b) || b.Dimension.Name != overworld || isEvening(b) || !hasBedIn(b, mine) || comesBackHome(b, mine) ||
		mine.Entrance.Vec().Distance(b.Body.Position) > yardOfHome || housingOf(b).respawnRetryAt > b.Ticks {
		return nil
	}
	return func(j *bot.Job) {
		failed := routine.Try(func() { goHome(j, mine); sleepIn(j, mine.bed(), nil) })
		if comesBackHome(b, mine) {
			homeLog.Msg("after a death I come back to my home at %v", mine.Entrance)
			return
		}
		housingOf(b).respawnRetryAt = b.Ticks + respawnRetryIn
		if failed != nil {
			homeLog.Msg("after a death I would not come back home: %s", failed.Detail)
		}
	}
}

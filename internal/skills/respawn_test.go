package skills

import (
	"testing"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// answersBeds as the official server does by day: it sets the point, and nobody can sleep. The point is the head.
func (y *lot) answersBeds(why string) (point *geom.Cell) {
	point = &geom.Cell{}
	y.useBed = func(cell geom.Cell) {
		if why == noTime || why == notSafe {
			if *point = cell; y.Grid.At(cell).Property("part") == "foot" {
				mine := *placesOf(y.Bot).home
				*point = cell.Add(mine.Inwards)
			}
		}
		y.Apply(protocol.SystemChat{Message: bedMessage + why, IsOverlay: true})
	}
	return point
}

// Its bed stands in its new house, and nobody has clicked on it there. After a death it woke 13,000 blocks away.
func TestComesBackToItsNewHome(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, forHome)
	y.setTime(1000)
	point := y.answersBeds(noTime)
	y.wantsEnd(BuildHome(), "", "")
	mine, _ := homeOf(y.Bot)
	head := mine.bed().Add(mine.Inwards)
	y.wants("only alone", respawnAtHome(y.Bot) == nil, true)
	y.Jobs.Give(alone())
	y.ticks(200)
	y.wants("the point", *point, head)
	y.wants("knows it", comesBackHome(y.Bot, mine), true)
	clicks := len(y.clicked)
	y.ticks(200)
	y.wants("clicks once", len(y.clicked), clicks)

	// It has slept elsewhere, in a bed that it has taken with it. Far from home it goes on.
	comesBackTo(y.Bot, mine.at(0, -40))
	y.wants("at home it does it again", respawnAtHome(y.Bot) != nil, true)
	y.setTime(midnight)
	y.wants("at night it sleeps there anyway", respawnAtHome(y.Bot) == nil, true)
	y.setTime(1000)
	comesBackTo(y.Bot, head)
	y.wants("either half", respawnAtHome(y.Bot) == nil, true)
	y.Apply(protocol.SystemChat{Message: noBedLeft})
	y.wants("somebody has taken the bed meanwhile", respawnAtHome(y.Bot) != nil, true)
	y.Apply(protocol.PlayerPosition{Position: middle(mine.at(0, -30))})
	y.wants("not from far", respawnAtHome(y.Bot) == nil, true)
}

func TestDoesNotClickOnABedForEver(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, forHome)
	y.setTime(1000)
	y.answersBeds("obstructed") // then the server sets nothing
	y.wantsEnd(BuildHome(), "", "")
	mine, _ := homeOf(y.Bot)
	y.Jobs.Give(alone())
	y.ticks(400)
	clicks := len(y.clicked)
	y.wants("knows that it would not come back", comesBackHome(y.Bot, mine), false)
	y.wants("has tried", clicks > 0, true)
	y.ticks(respawnRetryIn / 2)
	beds := 0
	for _, cell := range y.clicked[clicks:] {
		if isBed(y.Grid.At(cell).Name) {
			beds++
		}
	}
	y.wants("waits before it tries again", beds, 0)
}

func TestRemembersWhereItComesBack(t *testing.T) {
	before := places{respawn: &knownPlace{"overworld", cellAt(3, 64, -9)}}
	text, err := before.toJSON()
	if err != nil {
		t.Fatal(err)
	}
	after := places{}
	if err := after.fromJSON(text); err != nil || after.respawn == nil || *after.respawn != *before.respawn {
		t.Error(err, after.respawn)
	}
}

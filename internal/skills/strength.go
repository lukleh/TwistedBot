package skills

import (
	"fmt"
	"math"
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
)

// Whether the bot is strong enough for a fight.

const (
	fistDamage, fistSpeed = 1, 4 // blows in a second
	mobCooldown           = 10   // ticks in which a mob that was hit cannot be hit again
	mobAttackTicks        = 20   // between two hits of a mob
	shotTicks             = 60   // between two arrows: 40 to wait and 20 to draw the bow [RangedBowAttackGoal]

	// Part of the time in which a mob hits: after blows, and when the bot steps back too. On open ground three zombies
	// hit the bot once, and in a corner they would all the time.
	pushedBack, keptOff = 0.5, 0.2
	arrowsThatHit       = 0.6 // of those who shoot at somebody who comes nearer from side to side
	arrowsPastShield    = 0.2 // the same with a shield
	// Each blow pushes an archer away, and the bot has to go after it. In 147 blows on the server there were 24 ticks
	// between two with an iron sword and 19 with the bare hand, 10 more than each needs by itself.
	afterAnArcher = 10

	wellHealth    = 10 // with less it does not begin what it may not win
	reserveHealth = 6  // with which the bot wants to come out of a fight
	desperate     = 2  // the same when an archer is so near that it would hit the bot in the back
	nearArcher    = 6  // blocks
	roomToFight   = 6  // of the eight cells around one, that are free and level
	cellsBack     = 5  // behind the bot: a creeper swells from 3 blocks on and stops beyond 7, and it has to be 6 away by then
	fewBlows      = 4  // for a creeper in the way, each of them is a step into the reach of its explosion
	guardedRadius = 16 // blocks around the commander; most monsters see a player from there
	approachPace  = 0.22
)

// weapon is what the bot fights with, empty for the fist.
type weapon struct {
	name   string
	damage float64
	ticks  int // between two full blows
}

// bestWeapon of the items.
func bestWeapon(items []protocol.Stack) weapon {
	// in a second. More than two blows in it do nothing
	strength := func(damage, speed float64) float64 { return damage * min(speed, 20/mobCooldown) }
	best, bestDamage, bestSpeed := "", float64(fistDamage), float64(fistSpeed)
	for _, item := range items {
		if item.IsEmpty() {
			continue
		}
		damage, speed := float64(fistDamage), float64(fistSpeed)
		for _, m := range item.Modifiers() {
			switch {
			case m.Modifier.Operation != 0: // not an addition
			case m.Attribute == "attack_damage":
				damage += m.Amount
			case m.Attribute == "attack_speed":
				speed += m.Amount
			}
		}
		if speed > 0 && strength(damage, speed) > strength(bestDamage, bestSpeed) {
			best, bestDamage, bestSpeed = item.Name(), damage, speed
		}
	}
	return weapon{best, bestDamage, int(math.Ceil(20/bestSpeed - 0.001))}
}

// itemsCarried are the stacks that are not empty.
func itemsCarried(b *bot.Bot) (items []protocol.Stack) {
	for _, slot := range b.Inventory.Occupied() {
		items = append(items, b.Inventory.Slots[slot])
	}
	return items
}

// afterArmour is what is left of the damage. [CombatRules.getDamageAfterAbsorb]
func afterArmour(b *bot.Bot, damage float64) float64 {
	const headSlot, feetSlot = 5, 8
	armour, toughness := 0.0, 0.0
	for _, item := range b.Inventory.Slots[headSlot : feetSlot+1] {
		if item.IsEmpty() {
			continue
		}
		for _, m := range item.Modifiers() {
			switch m.Attribute {
			case "armor":
				armour += m.Amount
			case "armor_toughness":
				toughness += m.Amount
			}
		}
	}
	return damage * (1 - max(armour/5, min(20, armour-damage/(2+toughness/4)))/25)
}

// canWin is whether the bot would have enough health left after killing all of them, one after another. For the
// commander it begins also when that is not sure, as long as it is well itself. When it has to run then, they come after
// it and not after them.
func canWin(b *bot.Bot, foes []foe) bool { return chanceOf(b, foes).wins }

// chance is what the bot thinks of a fight: how much health it would cost, how much has to be left, and why it would
// not begin it at all.
type chance struct {
	wins          bool
	loss, reserve float64
	why           string
}

func chanceOf(b *bot.Bot, foes []foe) chance {
	health, hasCreeper, isBesideArcher, isForCommander := healthOf(b), false, false, false
	var inTheWay []foe // creepers
	for _, f := range foes {
		isNear := isNearCommander(b, f.Entity)
		// A creeper only for the commander, and then to the end, also when it has followed the bot far away. Or when the bot
		// does not get past it.
		blocksTheWay := isInTheWay(b, f)
		mayExplode := f.kind.explodes && (isNear || blocksTheWay || dangersOf(b).about(f.Entity).isAngryUntil > b.Ticks)
		if blocksTheWay {
			inTheWay = append(inTheWay, f)
		} else if f.kind.explodes {
			hasCreeper = true
		}
		if !f.kind.canFight && !mayExplode {
			why := "it does not fight with a " + f.Name
			if f.kind.explodes {
				why += fmt.Sprintf(" before it has run from it %d times", creeperFlights)
			}
			return chance{why: why}
		}
		isBesideArcher = isBesideArcher || f.kind.shoots && f.distance < nearArcher
		isForCommander = isForCommander || isNear
	}
	arm := bestWeapon(itemsCarried(b))
	canStepBack := arm.name != "" && hasRoomToFight(b)
	if len(inTheWay) > 0 {
		if why := whyNotPast(b, inTheWay, arm); why != "" {
			return chance{why: why}
		}
	}
	if hasCreeper && (!canStepBack || health <= wellHealth) {
		return chance{why: "for a creeper it needs a weapon, room and health"}
	}
	loss, time, hasShield := 0.0, 0.0, canBlock(b)
	for _, f := range foes {
		if f.kind.explodes { // it does nothing to who keeps off
			continue
		}
		blow := max(arm.ticks, mobCooldown)
		if f.kind.shoots {
			blow += afterAnArcher
		}
		time += math.Ceil(healthLeft(f)/arm.damage) * float64(blow)
		damage := afterArmour(b, f.kind.damage)
		switch {
		case f.kind.shoots:
			time += max(0, f.distance-swordReach) / approachPace
			arrows := arrowsThatHit
			if hasShield && !f.kind.passesShield {
				arrows = arrowsPastShield
			}
			loss += damage * arrows * time / shotTicks
		case canStepBack:
			loss += damage * keptOff * time / mobAttackTicks
		default:
			loss += damage * pushedBack * time / mobAttackTicks
		}
	}
	reserve := float64(reserveHealth)
	if isBesideArcher {
		reserve = desperate
	}
	return chance{wins: health-loss >= reserve || isForCommander && arm.name != "" && health > wellHealth, loss: loss,
		reserve: reserve}
}

// whyNotPast is why the bot cannot kill the creepers in its way, empty when it can.
func whyNotPast(b *bot.Bot, creepers []foe, arm weapon) string {
	blows := 0
	for _, f := range creepers {
		blows += int(math.Ceil(healthLeft(f) / arm.damage))
	}
	switch {
	case arm.name == "" || blows > fewBlows:
		return fmt.Sprintf("the creeper in its way would take %d blows, and %d are too many", blows, fewBlows+1)
	case healthOf(b) <= wellHealth:
		return "for the creeper in its way it waits until it is well"
	case !hasRoomToFight(b) && slices.ContainsFunc(creepers, func(f foe) bool { return !hasWayBack(b, f.Position()) }):
		return "it could not step back from the creeper in its way"
	}
	return ""
}

// healthLeft of a mob. The server does not say it as long as it is whole.
func healthLeft(f foe) float64 {
	if left, ok := f.Data["health"].(float64); ok {
		return left
	}
	return f.kind.health
}

// hasWayBack is whether there is a straight level way behind the bot, seen from there, long enough to get away.
func hasWayBack(b *bot.Bot, from geom.Vec) bool {
	here := standsOn(b)
	if !here.found {
		return false
	}
	space := path.NewSpaceFrom(&b.Grid.View, here.cell)
	away := geom.Vec2{X: b.Body.Position.X - from.X, Z: b.Body.Position.Z - from.Z}.Normalized()
	isFree := func(x, z int) bool {
		at := space.At(here.cell)
		for range cellsBack {
			to := space.At(at.Cell.Offset(x, 0, z))
			if !to.CanStand || to.FloorY != at.FloorY || !space.CanGo(at, to) {
				return false
			}
			at = to
		}
		return true
	}
	for x := -1; x <= 1; x++ {
		for z := -1; z <= 1; z++ {
			side := geom.Vec2{X: float64(x), Z: float64(z)}.Normalized()
			if side.X*away.X+side.Z*away.Z > straightAt && isFree(x, z) {
				return true
			}
		}
	}
	return false
}

// hasRoomToFight is whether there is room for steps back.
func hasRoomToFight(b *bot.Bot) bool {
	here := standsOn(b)
	if !here.found {
		return false
	}
	space, open := path.NewSpaceFrom(&b.Grid.View, here.cell), 0
	from := space.At(here.cell)
	for x := -1; x <= 1; x++ {
		for z := -1; z <= 1; z++ {
			if to := space.At(here.cell.Offset(x, 0, z)); (x != 0 || z != 0) && to.CanStand && to.FloorY == from.FloorY {
				open++
			}
		}
	}
	return open >= roomToFight
}

// isNearCommander is whether the mob is near a commander for whom mobs go.
func isNearCommander(b *bot.Bot, e *bot.Entity) bool {
	commander, mode := b.Commander.Entity(), b.Commander.GameMode()
	return commander != nil && mode != bot.Creative && mode != bot.Spectator &&
		e.Position().Distance(commander.Position()) <= guardedRadius
}

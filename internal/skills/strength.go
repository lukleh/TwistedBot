package skills

import (
	"math"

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
	health, isBesideArcher, isForCommander := healthOf(b), false, false
	var creepers []foe // that go for the bot
	isAtCommander := false
	for _, f := range foes {
		isNear := isNearCommander(b, f.Entity)
		switch {
		case f.kind.explodes && !isNear:
			creepers = append(creepers, f)
		case f.kind.explodes:
			isAtCommander = true
		case !f.kind.canFight:
			return chance{why: "it does not fight with a " + f.Name}
		case f.kind.shoots && dangersOf(b).about(f.Entity).isOutOfReach(b, f.Entity): // it would only stand in its arrows
			return chance{why: "it has found no way to the " + f.Name}
		}
		isBesideArcher = isBesideArcher || f.kind.shoots && f.distance < nearArcher
		isForCommander = isForCommander || isNear
	}
	arm := bestWeapon(itemsCarried(b))
	canStepBack, isFit := arm.name != "" && hasRoomToFight(b), arm.name != "" && health > wellHealth
	if isAtCommander && !(canStepBack && isFit) {
		return chance{why: "for a creeper it needs a weapon, room and health"}
	}
	// A blow throws a creeper back, and that gives the bot time to step away. So it goes for it, and needs no room behind it:
	// each blow makes some. Without a weapon or health it runs, but not into a corner, where the creeper would explode beside it.
	isCornered := false
	for _, f := range creepers {
		switch {
		case dangersOf(b).about(f.Entity).isOutOfReach(b, f.Entity):
			return chance{why: "it has found no way to the creeper"}
		case isFit:
		case canGetAway(b, f):
			return chance{why: "for a creeper it needs a weapon and health, and it can still get away"}
		default:
			isCornered = true
		}
	}
	loss, time, hasShield := 0.0, 0.0, canBlock(b)
	_, canShoot := bowSlot(b)
	for _, f := range foes {
		if f.kind.explodes { // it does nothing to who keeps off
			continue
		}
		blow := max(arm.ticks, mobCooldown)
		if f.kind.shoots {
			blow += afterAnArcher
		}
		takes := math.Ceil(healthLeft(f)/arm.damage) * float64(blow)
		if f.kind.shoots {
			takes += max(0, f.distance-swordReach) / approachPace
			if hits := hitsFrom(f.distance); canShoot && hits > 0 {
				takes = min(takes, math.Ceil(healthLeft(f)/shotDamage)*fullDraw/hits)
			}
		}
		time += takes
		damage := afterArmour(b, f.kind.damage)
		switch {
		case f.kind.shoots:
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
	switch {
	case isCornered: // to run would cost more
		reserve = 0
	case isBesideArcher:
		reserve = desperate
	}
	return chance{wins: health-loss >= reserve || isForCommander && arm.name != "" && health > wellHealth, loss: loss,
		reserve: reserve}
}

// healthLeft of a mob. The server does not say it as long as it is whole.
func healthLeft(f foe) float64 {
	if left, ok := f.Data["health"].(float64); ok {
		return left
	}
	return f.kind.health
}

const wayOutCells = 200 // where the bot looks for a way out of the reach of a creeper

// canGetAway is whether a way leads further from the creeper than it swells, and not past it.
func canGetAway(b *bot.Bot, f foe) bool {
	here := standsOn(b)
	if !here.found { // in the air it does not begin anything new
		return true
	}
	space, l := path.NewSpaceFrom(&b.Grid.View, here.cell), lurker{kind: f.kind, at: f.Position()}
	places, seen := []*path.Place{space.At(here.cell)}, map[geom.Cell]bool{here.cell: true}
	for i := 0; i < len(places) && i < wayOutCells; i++ {
		from := places[i]
		if from.Middle().Distance(l.at) > swellEnds {
			return true
		}
		for _, to := range space.Next(from) {
			if !seen[to.Cell] && !leadsPast(&l, from.Middle(), to.Middle()) {
				seen[to.Cell], places = true, append(places, to)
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

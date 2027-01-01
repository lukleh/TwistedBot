package protocol

import (
	"fmt"
	"math"
	"slices"
	"unicode/utf16"

	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// What a player can do besides moving, digging and clicking, which are in serverbound.go. The functions only tell the
// server; whether it makes sense and what comes next is up to who calls them. The layouts are proven by
// testdata/packets.txt, which the official server has written.

// ---- hands

type Hand int

const (
	MainHand Hand = iota
	OffHand
)

// UseItemOnWith is a click on a block with one of the hands. See UseItemOn.
func (g *Game) UseItemOnWith(hand Hand, cell geom.Cell, face Face, point geom.Vec, sequence int) {
	g.moves, g.touched = g.moves+1, cell
	g.send("use_item_on", wire.Write().VarInt(int(hand)).Position(cell).VarInt(int(face)).
		F32(float32(point.X)).F32(float32(point.Y)).F32(float32(point.Z)).
		Bool(false).Bool(false). // not inside of the block, not at the border of the world
		VarInt(sequence))
}

// UseItemWith is a click to the air with one of the hands.
func (g *Game) UseItemWith(hand Hand, sequence int, yaw, pitch float64) {
	g.moves++
	g.send("use_item", wire.Write().VarInt(int(hand)).VarInt(sequence).F32(float32(yaw)).F32(float32(pitch)))
}

// Interact is a click on an entity: feed, milk, shear, trade, get in. The point is from the place of the entity. The
// server learns from this also whether the bot sneaks. It does not say whether anything happened.
func (g *Game) Interact(entity int, hand Hand, point geom.Vec, sneaks bool) {
	g.moves++
	g.send("interact", smallVec(wire.Write().VarInt(entity).VarInt(int(hand)), point).Bool(sneaks))
}

// smallVec is written as [network.LpVec3], see reader.smallVec.
func smallVec(w *wire.Writer, v geom.Vec) *wire.Writer {
	const most, least = 17179869183, 3.051944088384301e-5
	parts := [3]float64{v.X, v.Y, v.Z}
	biggest := 0.0
	for i, part := range parts {
		if math.IsNaN(part) {
			part = 0
		}
		parts[i] = max(-most, min(part, most))
		biggest = max(biggest, math.Abs(parts[i]))
	}
	if biggest < least {
		return w.Bytes(0)
	}
	scale := uint64(math.Ceil(biggest))
	bits := scale & 3
	if bits != scale {
		bits |= 4 // the rest of the scale is at the end
	}
	for i, part := range parts {
		bits |= uint64(math.Floor((part/float64(scale)*0.5+0.5)*32766+0.5)) << (3 + 15*i)
	}
	w.Bytes(byte(bits), byte(bits>>8)).I32(int32(bits >> 16))
	if bits&4 != 0 {
		w.VarInt(int(int32(scale >> 2)))
	}
	return w
}

// heldAction has the packet of digging, but no block.
func (g *Game) heldAction(action int) {
	g.moves++
	g.send("player_action", wire.Write().VarInt(action).Position(geom.Cell{}).Bytes(0).VarInt(0))
}

// DropHeld throws one of the held item, or all.
func (g *Game) DropHeld(all bool) {
	if all {
		g.heldAction(4)
	} else {
		g.heldAction(5)
	}
}

// LetGo of the button for using: a bow shoots, a shield goes down, eating stops.
func (g *Game) LetGo() { g.heldAction(6) }

// CancelUse stops using without what LetGo would do: a bow does not shoot.
func (g *Game) CancelUse() { g.heldAction(7) }

// SwapHands gives what is in one hand to the other.
func (g *Game) SwapHands() { g.heldAction(8) }

// Stab with a spear in the main hand.
func (g *Game) Stab() { g.heldAction(9) }

// ---- windows

// PressButton is for a window that has more than slots: which enchantment, which recipe of the stonecutter, which
// pattern of the loom, or the pages and taking the book of a lectern.
func (g *Game) PressButton(window, button int) {
	g.moves++
	g.send("container_button_click", wire.Write().VarInt(window).VarInt(button))
}

// Rename what is in the anvil. The server ignores names of more than 50 characters.
func (g *Game) Rename(name string) error {
	if err := fits("name", name, math.MaxInt16); err != nil {
		return err
	}
	g.send("rename_item", wire.Write().String(name))
	return nil
}

// SelectTrade is the index in MerchantOffers.
func (g *Game) SelectTrade(index int) {
	g.moves++
	g.send("select_trade", wire.Write().VarInt(index))
}

// SetBeacon chooses the effects by name. The second one can be empty. The server disconnects who chooses what the beacon
// does not offer, and who has not put the payment into its slot.
func (g *Game) SetBeacon(first, second string) error {
	w := wire.Write()
	for _, name := range []string{first, second} {
		number := slices.Index(gamedata.Effects, name)
		if number == -1 && (name != "" || first == "") {
			return fmt.Errorf("no effect is called %q", name)
		}
		if w.Bool(number != -1); number != -1 {
			w.VarInt(number)
		}
	}
	g.send("set_beacon", w)
	return nil
}

// SetCrafterSlot lets a slot of the crafter be filled or not.
func (g *Game) SetCrafterSlot(window, slot int, isOpen bool) {
	g.send("container_slot_state_changed", wire.Write().VarInt(slot).VarInt(window).Bool(isOpen))
}

// SelectInBundle says which of the items comes out of the bundle in the slot at the next click. -1 for none.
func (g *Game) SelectInBundle(slot, index int) {
	g.send("bundle_item_selected", wire.Write().VarInt(slot).VarInt(index))
}

// ---- writing

// fits is an error for a text for which the server would disconnect. It counts as Java does.
func fits(what, text string, most int) error {
	if length := len(utf16.Encode([]rune(text))); length > most {
		return fmt.Errorf("%s has %d characters, %d are allowed", what, length, most)
	}
	return nil
}

// WriteSign answers OpenSignEditor. Others are ignored.
func (g *Game) WriteSign(cell geom.Cell, isFront bool, lines [4]string) error {
	w := wire.Write().Position(cell)
	for _, line := range lines {
		if err := fits("line of the sign", line, 384); err != nil {
			return err
		}
		w.String(line)
	}
	g.send("sign_update", w.Bool(isFront)) // a number: 0 is the back
	return nil
}

// OffHandSlot is what WriteBook calls the other hand.
const OffHandSlot = 40

// WriteBook into the book and quill in one of the slots of the bottom row or in OffHandSlot. A title signs it: nobody can
// change it any more.
func (g *Game) WriteBook(slot int, pages []string, title string) error {
	if len(pages) > 100 {
		return fmt.Errorf("the book has %d pages, 100 are allowed", len(pages))
	}
	w := wire.Write().VarInt(slot).VarInt(len(pages))
	for _, page := range pages {
		if err := fits("page", page, 1024); err != nil {
			return err
		}
		w.String(page)
	}
	if err := fits("title", title, 32); err != nil {
		return err
	}
	if w.Bool(title != ""); title != "" {
		w.String(title)
	}
	g.send("edit_book", w)
	return nil
}

// ---- riding and flying

// MoveVehicle says where the vehicle is that the bot steers. The server answers only when it does not agree, with
// VehicleMoved.
func (g *Game) MoveVehicle(position geom.Vec, yaw, pitch float64, onGround bool) {
	g.send("move_vehicle", place(wire.Write(), position, yaw, pitch).Bool(onGround))
}

// Paddle says which paddles of the boat move. It is only for others to see; MoveVehicle moves it.
func (g *Game) Paddle(left, right bool) { g.send("paddle_boat", wire.Write().Bool(left).Bool(right)) }

// JumpWithVehicle: a horse jumps with the strength from 1 to 100. The bot is the number from Login, like in the next ones.
func (g *Game) JumpWithVehicle(bot, strength int) { g.playerCommand(bot, 3, strength) }

func (g *Game) StopJumpWithVehicle(bot int) { g.playerCommand(bot, 4, 0) }

// OpenVehicle opens the inventory of what the bot rides.
func (g *Game) OpenVehicle(bot int) { g.playerCommand(bot, 5, 0) }

// Glide opens the elytra. The bot has to be falling.
func (g *Game) Glide(bot int) { g.playerCommand(bot, 6, 0) }

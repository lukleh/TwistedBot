package protocol

import (
	"math"
	"os"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
)

// official has what the server of Mojang writes, see tools/minecraft_data/Packets.java, where the values are.
func official(t testing.TB) map[string]packet {
	text, err := os.ReadFile("testdata/packets.txt")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]packet{}
	for line := range strings.Lines(string(text)) {
		fields := strings.Split(strings.TrimSuffix(line, "\n"), " ")
		out[fields[0]] = packet{fields[1], string(fromHex(t, fields[2]))}
	}
	return out
}

func TestActions(t *testing.T) {
	packets := official(t)
	var got packet
	game := NewGame(func(name string, body []byte) { got = packet{name, string(body)} }, nil)
	right := func(err error) {
		if err != nil {
			t.Error(err)
		}
	}
	at, cell := geom.Vec{X: 1.5, Y: 64, Z: -2.5}, geom.Cell{X: 100, Y: -60, Z: -200}
	lines := [4]string{"one", "", "t\u0159i", "4"}
	proven := map[string]bool{}
	for label, act := range map[string]func(){
		"interact":                      func() { game.Interact(300, MainHand, geom.Vec{X: 0.25, Y: 1.5, Z: -0.125}, false) },
		"interact_other_hand_sneaking":  func() { game.Interact(300, OffHand, geom.Vec{X: 0.25, Y: 0.5, Z: -0.125}, true) },
		"interact_corner":               func() { game.Interact(7, MainHand, geom.Vec{Y: 0.00003}, false) },
		"interact_big":                  func() { game.Interact(7, MainHand, geom.Vec{X: -5.25, Y: 7.75, Z: 3}, false) },
		"action_drop_all_items":         func() { game.DropHeld(true) },
		"action_drop_item":              func() { game.DropHeld(false) },
		"action_release_use_item":       game.LetGo,
		"action_cancel_use_item":        game.CancelUse,
		"action_swap_item_with_offhand": game.SwapHands,
		"action_stab":                   game.Stab,
		"action_start_destroy_block":    func() { game.Dig(DigStart, geom.Cell{}, Down, 0) },
		"action_abort_destroy_block":    func() { game.Dig(DigAbort, geom.Cell{}, Down, 0) },
		"action_stop_destroy_block":     func() { game.Dig(DigStop, geom.Cell{}, Down, 0) },
		"use_other_hand":                func() { game.UseItemWith(OffHand, 7, 90, 30) },
		"button":                        func() { game.PressButton(3, 300) },
		"rename":                        func() { right(game.Rename("K\u016f\u0148")) },
		"trade":                         func() { game.SelectTrade(5) },
		"beacon":                        func() { right(game.SetBeacon("haste", "regeneration")) },
		"beacon_one":                    func() { right(game.SetBeacon("speed", "")) },
		"crafter":                       func() { game.SetCrafterSlot(3, 4, true) },
		"bundle":                        func() { game.SelectInBundle(36, 2) },
		"bundle_none":                   func() { game.SelectInBundle(36, -1) },
		"sign_front":                    func() { right(game.WriteSign(cell, true, lines)) },
		"sign_back":                     func() { right(game.WriteSign(cell, false, lines)) },
		"book":                          func() { right(game.WriteBook(5, []string{"first", "second"}, "")) },
		"book_signed":                   func() { right(game.WriteBook(OffHandSlot, []string{"first"}, "Title")) },
		"vehicle":                       func() { game.MoveVehicle(at, 90, 30, true) },
		"paddle_left":                   func() { game.Paddle(true, false) },
		"paddle_right":                  func() { game.Paddle(false, true) },
		"command_stop_sleeping":         func() { game.LeaveBed(300) },
		"command_start_sprinting":       func() { game.Sprint(300, true) },
		"command_stop_sprinting":        func() { game.Sprint(300, false) },
		"command_start_riding_jump":     func() { game.JumpWithVehicle(300, 80) },
		"command_stop_riding_jump":      func() { game.StopJumpWithVehicle(300) },
		"command_open_inventory":        func() { game.OpenVehicle(300) },
		"command_start_fall_flying":     func() { game.Glide(300) },
		"key_forward":                   func() { game.Input(Input{Forward: true}) },
		"key_backward":                  func() { game.Input(Input{Backward: true}) },
		"key_left":                      func() { game.Input(Input{Left: true}) },
		"key_right":                     func() { game.Input(Input{Right: true}) },
		"key_jump":                      func() { game.Input(Input{Jump: true}) },
		"key_sneak":                     func() { game.Input(Input{Sneak: true}) },
		"key_sprint":                    func() { game.Input(Input{Sprint: true}) },
	} {
		want, ok := packets[label]
		if act(); !ok || got != want {
			t.Errorf("%s: %s %x instead of %s %x", label, got.name, got.body, want.name, want.body)
		}
		proven[label] = true
	}
	// These two have a flag that the bot does not use.
	game.UseItemOnWith(OffHand, cell, Up, geom.Vec{X: 0.5, Y: 1, Z: 0.25}, 7)
	want := []byte(packets["use_on_other_hand"].body)
	want[len(want)-3] = 0 // it was inside of the block
	if got != (packet{"use_item_on", string(want)}) {
		t.Errorf("%x instead of %x", got.body, want)
	}
	for label := range packets {
		_, goesOut := gamedata.PacketIDs["play"]["serverbound"][packets[label].name]
		_, comesIn := gamedata.PacketIDs["play"]["clientbound"][packets[label].name]
		if goesOut && !comesIn && !proven[label] && !strings.HasPrefix(label, "use_on") && label != "action_change_destroy_direction" {
			t.Error("nothing sends", label)
		}
	}
}

// The server would disconnect.
func TestActionsThatAreNotSent(t *testing.T) {
	sent := 0
	game := NewGame(func(string, []byte) { sent++ }, nil)
	long := strings.Repeat("\U0001F600", 513) // two characters of Java each
	for what, err := range map[string]error{
		"a sign":            game.WriteSign(geom.Cell{}, true, [4]string{3: long}),
		"a page":            game.WriteBook(0, []string{"", long}, ""),
		"a title":           game.WriteBook(0, nil, long),
		"pages":             game.WriteBook(0, make([]string, 101), ""),
		"a name":            game.Rename(strings.Repeat("a", 32768)),
		"an unknown effect": game.SetBeacon("speed", "nothing"),
		"no first effect":   game.SetBeacon("", "speed"),
	} {
		if err == nil {
			t.Error(what)
		}
	}
	func() {
		defer func() { recover() }()
		game.MoveVehicle(geom.Vec{X: math.NaN()}, 0, 0, true)
	}()
	if sent != 0 {
		t.Error("sent", sent)
	}
	if err := game.WriteBook(0, []string{long[:512*4]}, ""); err != nil || sent != 1 {
		t.Error("as long as allowed", err)
	}
}

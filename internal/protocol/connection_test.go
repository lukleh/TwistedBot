package protocol

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"net"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/wire"
)

func quiet() *slog.Logger { return slog.New(slog.DiscardHandler) }

func testClient(address net.Addr) *Client {
	port := 1234
	if tcp, ok := address.(*net.TCPAddr); ok {
		port = tcp.Port
	}
	return NewClient(Options{Host: "127.0.0.1", Port: port, Name: "bot", Locale: "en_gb", ViewDistance: 8, Log: quiet()})
}

type packet struct {
	name string
	body string
}

// bench has a connection without a network: it gets packets, and what it wants to send stays in it.
type bench struct {
	*connection
	t *testing.T
}

func benchIn(t *testing.T, state string, broken ...string) *bench {
	ours, theirs := net.Pipe()
	t.Cleanup(func() { ours.Close(); theirs.Close() })
	client := testClient(nil)
	client.in = make(chan Event, 100)
	client.done = context.Background().Done()
	for _, name := range broken {
		client.broken[name] = true
	}
	b := &bench{newConnection(client, ours), t}
	b.state = "login"
	if state != "login" {
		b.good("login_finished", controlPackets["login"]["login_finished"])
		b.good("update_tags", tagsBody(5))
	}
	if state == "play" {
		b.good("registry_data", dimensionBody)
		b.good("finish_configuration", nil)
	}
	b.sent()
	b.events()
	return b
}

func (b *bench) get(name string, body []byte) error {
	b.t.Helper()
	id, ok := gamedata.PacketIDs[b.state]["clientbound"][name]
	if !ok {
		b.t.Fatalf("no packet %s in %s", name, b.state)
	}
	return b.receive(int(id), body)
}

func (b *bench) good(name string, body []byte) {
	b.t.Helper()
	if err := b.get(name, body); err != nil {
		b.t.Fatalf("%s: %v", name, err)
	}
}

// sent since the last time. All of it has to be of one state, or start with the end of the one before.
func (b *bench) sent() (out []packet) {
	b.t.Helper()
	frames := newFrameReader(bytes.NewReader(b.unsent))
	frames.isCompressed = b.writer.threshold >= 0
	b.unsent = nil
	for {
		id, body, err := frames.next()
		if err == io.EOF {
			return out
		}
		if err != nil {
			b.t.Fatal(err)
		}
		name := ""
		for _, state := range []string{b.state, "play", "configuration", "login"} {
			if name = gamedata.PacketNames[state]["serverbound"][int32(id)]; name != "" {
				break
			}
		}
		out = append(out, packet{name, string(body)})
	}
}

func (b *bench) events() (out []Event) {
	for {
		select {
		case event := <-b.client.in:
			out = append(out, event)
		default:
			return out
		}
	}
}

func tagsBody(number byte) []byte {
	return wire.Write().Bytes(1).String("minecraft:block").Bytes(1).String("minecraft:logs").Bytes(1, number).Done()
}

var dimensionBody = wire.Write().String("minecraft:dimension_type").Bytes(1).String("minecraft:overworld").
	Bytes(1, 10, 3).Bytes(nbtString("min_y")...).I32(-64).Bytes(0).Done()

// Whole packets, by the official StreamCodecs of 26.4.1.
var controlPackets = func() map[string]map[string][]byte {
	common := map[string][]byte{
		"update_tags":        tagsBody(7),
		"keep_alive":         []byte("abcdefgh"),
		"ping":               []byte("abcd"),
		"cookie_request":     wire.Write().String("a:b").Done(),
		"resource_pack_push": wire.Write().Bytes(make([]byte, 16)...).String("http://a").Bytes(0, 1, 1, 8, 0, 1, 'a').Done(),
		"transfer":           wire.Write().String("example.org").VarInt(25565).Bytes(1, 1, 'a', 1, 'b').Done(),
		"disconnect":         nbtText("a"),
	}
	out := map[string]map[string][]byte{
		"login": {
			"login_disconnect":  wire.Write().String(`{"text": "bye"}`).Done(),
			"key":               append(make([]byte, 8), 0, 2, 'a', 'b', 1),
			"setup_compression": {5},
			"login_finished": wire.Write().Bytes(make([]byte, 16)...).String("bot").Bytes(1, 1, 'a', 1, 'b', 1, 1, 'c').
				Bytes(make([]byte, 17)...).Done(),
			"custom_query":   wire.Write().Bytes(7).String("a:b").Done(),
			"cookie_request": common["cookie_request"],
		},
		"configuration": {
			"select_known_packs": {1, 1, 'a', 1, 'b', 1, 'c'},
			"registry_data": wire.Write().String("minecraft:chat_type").Bytes(1).String("minecraft:chat").
				Bytes(1, 10, 0).Done(),
			"code_of_conduct":      wire.Write().String("be nice").Done(),
			"finish_configuration": {},
		},
		"play": {"start_configuration": {}, "chunk_batch_finished": {1}},
	}
	for name, body := range common {
		out["configuration"][name] = body
		out["play"][name] = body
	}
	return out
}()

// What the official client sends back.
var answers = map[string][]packet{
	"custom_query":         {{"custom_query_answer", "\x07\x00"}},
	"cookie_request":       {{"cookie_response", "\x03a:b\x00"}},
	"select_known_packs":   {{"select_known_packs", "\x00"}},
	"code_of_conduct":      {{"accept_code_of_conduct", ""}},
	"finish_configuration": {{"finish_configuration", ""}},
	"start_configuration":  {{"configuration_acknowledged", ""}},
	"keep_alive":           {{"keep_alive", "abcdefgh"}},
	"ping":                 {{"pong", "abcd"}},
	"resource_pack_push": {{"resource_pack", strings.Repeat("\x00", 16) + "\x03"},
		{"resource_pack", strings.Repeat("\x00", 16) + "\x04"}, {"resource_pack", strings.Repeat("\x00", 17)}},
}

func TestAnswers(t *testing.T) {
	ends := []string{"login_disconnect", "key", "disconnect", "transfer"}
	for state, packets := range controlPackets {
		for name, body := range packets {
			if name == "login_finished" {
				continue
			}
			b := benchIn(t, state)
			err := b.get(name, body)
			var ending Ending
			if slices.Contains(ends, name) != errors.As(err, &ending) {
				t.Errorf("%s in %s: %v", name, state, err)
			}
			b.state = state // that of the answer
			if got := b.sent(); !reflect.DeepEqual(got, answers[name]) {
				t.Errorf("%s in %s: %q", name, state, got)
			}
		}
	}
}

// It is too long or ends anywhere. Nothing of it may be used. In the game it does not end the connection, also when it is
// the first one.
func TestWrongControlPacketsChangeNothing(t *testing.T) {
	for state, packets := range controlPackets {
		for name, body := range packets {
			wrong := [][]byte{append(slices.Clone(body), 0xff)}
			if name == "custom_query" { // it ends with something of any length
				wrong = nil
			}
			for i := range body {
				wrong = append(wrong, body[:i])
			}
			for _, body := range wrong {
				for _, isKnown := range []bool{false, true} {
					b := benchIn(t, state)
					b.client.broken[name] = isKnown
					before := b.knows()
					err := b.get(name, body)
					if (err == nil) != (state == "play") {
						t.Errorf("%s in %s, %x: %v", name, state, body, err)
					}
					sent, events := b.sent(), b.events()
					if len(sent) > 0 || len(events) > 0 || !reflect.DeepEqual(b.knows(), before) {
						t.Errorf("%s in %s, %x: %v %v", name, state, body, sent, events)
					}
				}
			}
		}
	}
}

func (b *bench) knows() any {
	return []any{b.state, b.threshold, b.writer.threshold, b.frames.isCompressed, b.uuid, len(b.registries), b.tags,
		b.game != nil, b.game != nil && b.game.isOver}
}

func TestIdentity(t *testing.T) {
	if id := OfflineUUID("TwistedBot").String(); id != "e5d18e4c-8ae6-3d4d-a938-c54c76509849" {
		t.Error(id)
	}
}

func TestCompressionOnlyWhenTheServerSaysSo(t *testing.T) {
	for options, want := range map[byte]int{0: -1, 2: 5} {
		b := benchIn(t, "login")
		b.good("setup_compression", []byte{5})
		body := slices.Clone(controlPackets["login"]["login_finished"])
		body[len(body)-1] = options
		if err := b.get("login_finished", body); err != nil {
			t.Fatal(err)
		}
		if b.writer.threshold != want || b.frames.isCompressed != (want == 5) {
			t.Error(options, b.writer.threshold, b.frames.isCompressed)
		}
	}
}

func TestWhetherToComeBack(t *testing.T) {
	for reason, isFinal := range map[string]bool{
		`{"translate": "multiplayer.disconnect.banned"}`:          true,
		`{"translate": "multiplayer.disconnect.not_whitelisted"}`: true,
		`{"translate": "multiplayer.disconnect.server_shutdown"}`: false,
		`{"translate": "banned"}`:                                 false,
		`{"text": "multiplayer.disconnect.banned"}`:               false,
		`"restarting"`: false,
	} {
		var ending Ending
		err := benchIn(t, "login").get("login_disconnect", wire.Write().String(reason).Done())
		if !errors.As(err, &ending) || ending.IsFinal != isFinal {
			t.Error(reason, err, ending)
		}
	}
	var ending Ending
	if err := benchIn(t, "login").get("login_disconnect", wire.Write().String("bye").Done()); err == nil || errors.As(err, &ending) {
		t.Error("the reason is not JSON", err)
	}
}

func TestRegistriesAndTags(t *testing.T) {
	b := benchIn(t, "configuration")
	b.good("registry_data", wire.Write().String("minecraft:chat_type").Bytes(2).String("minecraft:chat").Bytes(0).
		String("other").Bytes(0).Done())
	unneeded := wire.Write().String("minecraft:trim_pattern").Bytes(1).String("minecraft:coast").Bytes(0).Done()
	b.good("registry_data", unneeded)
	if err := b.get("registry_data", append(unneeded, 0xff)); err == nil {
		t.Error("also what is not needed has to be right")
	}
	b.good("finish_configuration", nil)
	started := b.events()[0].(GameStarted)
	same(t, started.Registries, Registries{"chat_type": {{Name: "chat"}, {Name: "other"}}})
	if !started.Tags.Has("block", "logs", 5) || started.Tags.Has("block", "logs", 7) || started.Tags.Has("item", "logs", 5) {
		t.Error(started.Tags)
	}
	// They can change during the game; only the registries that come do.
	b.good("update_tags", wire.Write().Bytes(1).String("minecraft:item").Bytes(1).String("a").Bytes(3, 9, 1, 4).Done())
	b.good("update_tags", tagsBody(7))
	events := b.events()
	now := events[1].(TagsChanged).Tags
	same(t, now, Tags{"block": {"logs": {7}}, "item": {"a": {1, 4, 9}}})
	if !now.Has("item", "a", 4) || !started.Tags.Has("block", "logs", 5) || len(started.Tags) != 1 {
		t.Error("the old ones have changed", started.Tags)
	}
	b.good("start_configuration", nil)
	b.good("registry_data", wire.Write().String("minecraft:chat_type").Bytes(1).String("new").Bytes(0).Done())
	if started.Registries["chat_type"][0].Name != "chat" {
		t.Error("the registries in the hands of the tick have changed")
	}
}

func loginBody() []byte {
	return wire.Write().I32(1).Bytes(0, 0, 1, 1, 1, 0, 0, 0, 0).String("minecraft:overworld").
		Bytes(0, 0, 0, 0, 0, 0, 0, 0).Done()
}

// The height of a chunk is that of the dimension at the time when it came.
func TestChunksOfAnotherDimension(t *testing.T) {
	b := benchIn(t, "configuration")
	registry := wire.Write().String("minecraft:dimension_type").Bytes(2)
	for name, lowest := range []int32{-64, 0} {
		registry.String(string(rune('a'+name))).Bytes(1, 10, 3).Bytes(nbtString("min_y")...).I32(lowest).Bytes(0)
	}
	b.good("registry_data", registry.Done())
	b.good("finish_configuration", nil)
	b.good("login", loginBody())
	b.good("level_chunk_with_light", chunkWith(1))
	b.good("respawn", respawnBody(1, "the_nether", 0))
	b.good("level_chunk_with_light", chunkWith(1))
	events := b.events()[1:]
	if a, c := events[1].(LevelChunk).Chunk.MinY, events[3].(LevelChunk).Chunk.MinY; a != -64 || c != 0 {
		t.Error(a, c)
	}
	if d := events[2].(Respawn).Dimension; d.Name != "the_nether" || d.MinY != 0 {
		t.Error(d)
	}
}

func signedChat() []byte {
	return wire.Write().Bytes(make([]byte, 18)...).Bytes(1).Bytes(make([]byte, 256)...).String("hi").
		Bytes(make([]byte, 16)...).Bytes(0, 0, 0, 1, 8, 0, 0, 0).Done()
}

func TestSignedMessages(t *testing.T) {
	b := benchIn(t, "play")
	for range 64 {
		b.good("player_chat", signedChat())
	}
	if sent := b.sent(); len(sent) != 0 {
		t.Error("too early", sent)
	}
	b.good("player_chat", signedChat())
	same(t, b.sent(), []packet{{"chat_ack", "\x41"}})
	b.good("player_chat", signedChat())
	b.game.Chat("one\n§2")
	b.game.Chat("two")
	sent := b.sent()
	for i, want := range []struct {
		text string
		seen byte
	}{{"one2", 1}, {"two", 0}} {
		body := []byte(sent[i].body)
		r := wire.NewReader(body)
		if text := r.String(); sent[i].name != "chat" || text != want.text {
			t.Error(sent[i].name, text)
		}
		r.Bytes(16)
		same(t, r.Rest(), []byte{0, want.seen, 0, 0, 0, 1})
	}
	same(t, b.events()[0], PlayerChat{Message: "hi", IsSigned: true})
}

// Only 4 is about the credits; 1 is the start of rain.
func TestWatchesTheCredits(t *testing.T) {
	b := benchIn(t, "play")
	b.good("game_event", wire.Write().Bytes(1).F32(0).Done())
	if sent := b.sent(); len(sent) != 0 {
		t.Error(sent)
	}
	b.good("game_event", wire.Write().Bytes(4).F32(1).Done())
	same(t, b.sent(), []packet{{"client_command", "\x00"}})
}

func TestWhatTheBotWantsAfterTheGame(t *testing.T) {
	b := benchIn(t, "play")
	old := b.game
	old.TickEnd()
	b.good("start_configuration", nil)
	old.TickEnd()
	old.Chat("hi")
	b.state = "play"
	same(t, b.sent(), []packet{{"client_tick_end", ""}, {"configuration_acknowledged", ""}})
	b.state = "configuration"
	b.good("finish_configuration", nil)
	b.sent()
	old.TickEnd()
	b.game.TickEnd()
	same(t, b.sent(), []packet{{"client_tick_end", ""}})
	same(t, b.events()[0], GameEnded{})
}

// Layouts from the documentation of the protocol.
func TestServerbound(t *testing.T) {
	var got packet
	game := NewGame(func(name string, body []byte) { got = packet{name, string(body)} }, nil)
	at, cell := geom.Vec{X: 1.5, Y: 64, Z: -2.5}, geom.Cell{X: 100, Y: -60, Z: -200}
	const place = "3ff8000000000000 4050000000000000 c004000000000000 42b40000 41f00000"
	const block = "0000193ffff38fc4"
	for _, test := range []struct {
		act        func()
		name, body string
	}{
		{func() { game.AcceptTeleport(300, at, 90, 30) }, "accept_teleportation", "ac02" + place},
		{func() { game.Move(at, 90, 30, true, false) }, "move_player_pos_rot", place + "01"},
		{func() { game.Move(at, 90, 30, false, true) }, "move_player_pos_rot", place + "02"},
		{func() { game.Input(Input{Jump: true}) }, "player_input", "10"},
		{func() { game.Input(Input{Sneak: true}) }, "player_input", "20"},
		{func() { game.Input(Input{Sprint: true}) }, "player_input", "40"},
		{func() { game.LeaveBed(300) }, "player_command", "ac02 00 00"},
		{func() { game.Sprint(300, true) }, "player_command", "ac02 01 00"},
		{func() { game.Sprint(300, false) }, "player_command", "ac02 02 00"},
		{func() { game.Dig(DigStop, cell, East, 300) }, "player_action", "03" + block + "05 ac02"},
		{func() { game.UseItemOn(cell, Up, geom.Vec{X: 0.5, Y: 1, Z: 0.5}, 7) }, "use_item_on",
			"00" + block + "01 3f000000 3f800000 3f000000 00 00 07"},
		{func() { game.UseItem(7, 90, 30) }, "use_item", "00 07 42b40000 41f00000"},
		{func() { game.Attack(300) }, "attack", "ac02"},
		{func() { game.Punch() }, "punch", ""},
		{func() { game.Click(2, -999, 1, 4) }, "container_click", "02 808002 fc19 01 04 00 00"},
		{func() { game.CloseWindow(2) }, "container_close", "02"},
		{func() { game.Hold(8) }, "set_carried_item", "0008"},
		{func() { game.Respawn() }, "client_command", "00"},
		{func() { game.Loaded() }, "player_loaded", ""},
		{func() { game.Command("tell a b") }, "chat_command", "08 74656c6c20612062"},
	} {
		if test.act(); got != (packet{test.name, string(fromHex(t, test.body))}) {
			t.Errorf("%s %x instead of %s %s", got.name, got.body, test.name, test.body)
		}
		if _, ok := gamedata.PacketIDs["play"]["serverbound"][got.name]; !ok {
			t.Error("no packet", got.name)
		}
	}
	got = packet{}
	defer func() {
		if recover() == nil || got.name != "" {
			t.Error("a move to nowhere was sent")
		}
	}()
	game.Move(geom.Vec{X: 1, Y: math.Inf(1)}, 0, 0, true, false)
}

// A packet of a newer server or a bug in the reading: what comes after it is still read.
func TestPacketThatNobodyKnows(t *testing.T) {
	b := benchIn(t, "play")
	if err := b.receive(9999, []byte{1, 2, 3}); err != nil {
		t.Error(err)
	}
	usual := clientbound["set_held_slot"]
	defer func() { clientbound["set_held_slot"] = usual }()
	clientbound["set_held_slot"] = func(*reader) Event { panic("a bug") }
	b.good("set_held_slot", []byte{1})
	b.good("set_health", wire.Write().F32(20).VarInt(20).F32(5).Done())
	same(t, b.events(), []Event{SetHealth{20, 20, 5}})
	if err := benchIn(t, "configuration").receive(9999, nil); err == nil {
		t.Error("before the game the server would wait for an answer")
	}
}

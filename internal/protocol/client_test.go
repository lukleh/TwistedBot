package protocol

import (
	"context"
	"errors"
	"io"
	"net"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/wire"
)

const patience = 10 * time.Second

// server is a small one in the test, on a real socket.
type server struct {
	net.Listener
	t *testing.T
}

func startServer(t *testing.T) *server {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	return &server{listener, t}
}

// peer is the side of the server of one connection.
type peer struct {
	net.Conn
	t          *testing.T
	frames     *frameReader
	state      string
	compresses bool
	skipped    []string // by the last expect
}

func (s *server) accept() *peer {
	s.t.Helper()
	s.Listener.(*net.TCPListener).SetDeadline(time.Now().Add(patience))
	conn, err := s.Accept()
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() { conn.Close() })
	conn.SetDeadline(time.Now().Add(patience))
	p := &peer{Conn: conn, t: s.t, frames: newFrameReader(conn), state: "handshake"}
	p.expect("intention")
	p.state = "login"
	p.expect("hello")
	return p
}

func (p *peer) frame(name string, body []byte) []byte {
	id, ok := gamedata.PacketIDs[p.state]["clientbound"][name]
	if !ok {
		p.t.Fatalf("no packet %s in %s", name, p.state)
	}
	data := append(wire.Write().VarInt(int(id)).Done(), body...)
	if p.compresses {
		if len(data) >= 64 {
			data = append(wire.Write().VarInt(len(data)).Done(), packed(string(data))...)
		} else {
			data = append([]byte{0}, data...)
		}
	}
	return append(wire.Write().VarInt(len(data)).Done(), data...)
}

func (p *peer) send(name string, body []byte) {
	p.t.Helper()
	if _, err := p.Write(p.frame(name, body)); err != nil {
		p.t.Fatal(name, err)
	}
}

// expect the next packet with the name.
func (p *peer) expect(name string) string {
	p.t.Helper()
	p.skipped = nil
	for {
		id, body, err := p.frames.next()
		if err != nil {
			p.t.Fatalf("%v instead of %s", err, name)
		}
		came := gamedata.PacketNames[p.state]["serverbound"][int32(id)]
		if came == name {
			return string(body)
		}
		p.skipped = append(p.skipped, came)
	}
}

func (p *peer) expectEnd() {
	p.t.Helper()
	if _, err := io.Copy(io.Discard, p.Conn); errors.Is(err, context.DeadlineExceeded) || isTimeout(err) {
		p.t.Fatal("the connection is still open")
	}
}

func isTimeout(err error) bool {
	timeout, ok := err.(net.Error)
	return ok && timeout.Timeout()
}

func (p *peer) enterGame(compresses bool) *peer {
	p.t.Helper()
	finished := slices.Clone(controlPackets["login"]["login_finished"])
	if compresses {
		p.send("setup_compression", []byte{64})
		finished[len(finished)-1] = compression
	}
	p.send("login_finished", finished)
	p.expect("login_acknowledged")
	p.state, p.compresses, p.frames.isCompressed = "configuration", compresses, compresses
	p.expect("client_information")
	p.send("registry_data", dimensionBody)
	p.send("finish_configuration", nil)
	p.expect("finish_configuration")
	p.state = "play"
	p.send("login", loginBody())
	return p
}

// running is a client whose events wait until the test takes them.
type running struct {
	*Client
	t      *testing.T
	stop   context.CancelFunc
	result chan error
	taken  []Event
}

func (s *server) run(change func(*Client)) *running {
	client := testClient(s.Addr())
	client.firstDelay = time.Millisecond
	if change != nil {
		change(client)
	}
	ctx, stop := context.WithCancel(context.Background())
	r := &running{Client: client, t: s.t, stop: stop, result: make(chan error, 1)}
	go func() { r.result <- client.Run(ctx) }()
	s.t.Cleanup(func() {
		stop()
		for range client.Events() {
		}
		checkGoroutines(s.t)
	})
	return r
}

// checkGoroutines: nothing of the package may go on after Run.
func checkGoroutines(t *testing.T) {
	t.Helper()
	buffer := make([]byte, 1<<20)
	for end := time.Now().Add(patience); ; time.Sleep(time.Millisecond) {
		count := 0
		stacks := string(buffer[:runtime.Stack(buffer, true)])
		for stack := range strings.SplitSeq(stacks, "\n\n") {
			if strings.Contains(stack, "protocol.(*connection)") || strings.Contains(stack, "protocol.(*Client)") {
				count++
			}
		}
		if count == 0 {
			return
		}
		if time.Now().After(end) {
			t.Fatal("goroutines go on:\n", stacks)
		}
	}
}

// wait for an event of the type; the others before it are in taken.
func wait[T Event](r *running) T {
	r.t.Helper()
	for {
		for i, event := range r.taken {
			if found, ok := event.(T); ok {
				r.taken = r.taken[i+1:]
				return found
			}
		}
		r.taken = nil
		select {
		case batch, ok := <-r.Events():
			if !ok {
				r.t.Fatalf("the end instead of %T", *new(T))
			}
			r.taken = batch
		case <-time.After(patience):
			r.t.Fatalf("no %T came", *new(T))
		}
	}
}

func (r *running) end() error {
	r.t.Helper()
	select {
	case err := <-r.result:
		return err
	case <-time.After(patience):
		r.t.Fatal("still running")
		return nil
	}
}

func TestGame(t *testing.T) {
	for _, compresses := range []bool{false, true} {
		server := startServer(t)
		client := server.run(nil)
		p := server.accept().enterGame(compresses)
		started := wait[GameStarted](client)
		if login := wait[Login](client); login.Entity != 1 || login.Dimension.MinY != -64 {
			t.Error(login)
		}
		p.send("level_chunk_with_light", chunkWith(1))
		p.send("set_held_slot", []byte{3})
		wait[LevelChunk](client)
		same(t, wait[SetHeldSlot](client), SetHeldSlot{3})
		started.Game.Command(strings.Repeat("x", 200))
		if body := p.expect("chat_command"); len(body) != 202 {
			t.Error(len(body))
		}
		p.send("keep_alive", []byte("abcdefgh"))
		if body := p.expect("keep_alive"); body != "abcdefgh" {
			t.Error(body)
		}
		p.send("start_configuration", nil)
		p.expect("configuration_acknowledged")
		p.state = "configuration"
		wait[GameEnded](client)
		p.send("finish_configuration", nil)
		p.expect("finish_configuration")
		wait[GameStarted](client)
		client.stop()
		p.expectEnd()
		if err := client.end(); err != context.Canceled {
			t.Error(err)
		}
	}
}

// The last words of the bot get to the server, and then it learns that the bot has gone. That was wrong in about one of
// 30 attempts, on a loopback of macOS.
func TestSendsTheRestBeforeTheEnd(t *testing.T) {
	for range 100 {
		server := startServer(t)
		client := server.run(nil)
		p := server.accept().enterGame(false)
		game := wait[GameStarted](client).Game
		for range 1000 {
			game.Chat("bye")
		}
		client.stop()
		for range 1000 {
			p.expect("chat")
		}
		p.expectEnd()
	}
}

// The tick is stuck: the server gets its answers in time, sends no more chunks, and nothing is lost or in another order.
func TestReadingDoesNotWaitForTheTick(t *testing.T) {
	const count = 20_000
	server := startServer(t)
	client := server.run(nil)
	p := server.accept().enterGame(false)
	p.send("chunk_batch_finished", []byte{1})
	var stream []byte
	for i := range count {
		stream = append(stream, p.frame("block_changed_ack", wire.Write().VarInt(i).Done())...)
	}
	p.Write(stream)
	p.send("keep_alive", []byte("abcdefgh"))
	p.expect("keep_alive")
	if len(p.skipped) != 0 {
		t.Error("the tick did not have the chunks yet", p.skipped)
	}
	batch := <-client.Events()
	p.expect("chunk_batch_received")
	next := 0
	for next < count {
		for _, event := range batch {
			if ack, ok := event.(BlockChangedAck); ok {
				if ack.Sequence != next {
					t.Fatal(ack.Sequence, "instead of", next)
				}
				next++
			}
		}
		if next < count {
			batch = <-client.Events()
		}
	}
	p.send("chunk_batch_finished", []byte{1})
	p.expect("chunk_batch_received")
}

// It must not take all the memory. The bot starts from nothing when it wakes up.
func TestTickThatDoesNotWakeUp(t *testing.T) {
	server := startServer(t)
	client := server.run(func(c *Client) { c.mostWaiting = 100 })
	for range 3 {
		p := server.accept().enterGame(false)
		var stream []byte
		for range 1000 {
			stream = append(stream, p.frame("block_changed_ack", []byte{1})...)
		}
		p.Write(stream)
		p.expectEnd()
	}
	p := server.accept().enterGame(false)
	p.send("set_held_slot", []byte{3})
	if first, ok := (<-client.Events())[0].(Disconnected); !ok || first.Reason != errNotTaken.Error() {
		t.Error(first)
	}
	wait[SetHeldSlot](client)
}

// The bot does not know what it has missed, so it connects again. But it does not do that forever.
func TestPacketThatCannotBeDecoded(t *testing.T) {
	for name, body := range map[string][]byte{
		"set_health":             {0},
		"game_event":             {},
		"set_held_slot":          {1, 0},
		"block_update":           wire.Write().I64(0).VarInt(gamedata.StateCount).Done(),
		"level_chunk_with_light": chunkWith(2),
	} {
		server := startServer(t)
		client := server.run(nil)
		p := server.accept().enterGame(false)
		p.send(name, body)
		p.expectEnd()
		if ending := wait[Disconnected](client); !strings.Contains(ending.Reason, name) || ending.IsFinal {
			t.Error(ending)
		}
		p = server.accept().enterGame(false)
		p.send(name, body)
		p.send("system_chat", append(nbtText("still here"), 0))
		if message := wait[SystemChat](client).Message; message != "still here" {
			t.Error(message)
		}
		p.send("ping", []byte("abcd"))
		p.expect("pong")
		client.stop()
		p.expectEnd()
	}
}

func TestEventThatCannotBeUsed(t *testing.T) {
	server := startServer(t)
	client := server.run(nil)
	p := server.accept().enterGame(false)
	wait[GameStarted](client).Game.Fail(SetHeldSlot{9}, errors.New("no such slot"))
	p.expectEnd()
	if ending := wait[Disconnected](client); !strings.Contains(ending.Reason, "no such slot") {
		t.Error(ending)
	}
	p = server.accept().enterGame(false)
	wait[GameStarted](client).Game.Fail(SetHeldSlot{9}, errors.New("no such slot"))
	p.send("ping", []byte("abcd"))
	p.expect("pong")
}

// The bot still gets events until it knows about the end, and the first mistake can make others. They do not count.
func TestOnlyTheFirstEventThatCannotBeUsedCounts(t *testing.T) {
	server := startServer(t)
	client := server.run(nil)
	p := server.accept().enterGame(false)
	game := wait[GameStarted](client).Game
	game.Fail(SetHeldSlot{9}, errors.New("no such slot"))
	game.Fail(SetHealth{}, errors.New("because of the slot"))
	p.expectEnd()
	p = server.accept().enterGame(false)
	wait[Disconnected](client)
	wait[GameStarted](client).Game.Fail(SetHealth{}, errors.New("no such health"))
	p.expectEnd()
	if ending := wait[Disconnected](client); !strings.Contains(ending.Reason, "no such health") {
		t.Error(ending)
	}
}

// What follows cannot be found, so only a new connection helps.
func TestBrokenStream(t *testing.T) {
	server := startServer(t)
	client := server.run(nil)
	for range 3 {
		p := server.accept().enterGame(false)
		p.Write([]byte{2, 0xff, 0x7f}) // no packet has this number
		p.expectEnd()
		if ending := wait[Disconnected](client); !strings.Contains(ending.Reason, "cannot understand") {
			t.Error(ending)
		}
	}
}

func TestFinalReasons(t *testing.T) {
	banned := wire.Write().String(`{"translate": "multiplayer.disconnect.banned"}`).Done()
	for name, body := range map[string][]byte{"login_disconnect": banned, "key": controlPackets["login"]["key"]} {
		server := startServer(t)
		client := server.run(nil)
		server.accept().send(name, body) // it does not close the connection
		if ending := wait[Disconnected](client); !ending.IsFinal {
			t.Error(ending)
		}
		if _, isOpen := <-client.Events(); isOpen {
			t.Error("events after the end")
		}
		var ending Ending
		if err := client.end(); !errors.As(err, &ending) || !ending.IsFinal {
			t.Error(err)
		}
	}
	server := startServer(t)
	client := server.run(nil)
	server.accept().enterGame(false).send("transfer", controlPackets["play"]["transfer"])
	if ending := wait[Disconnected](client); !ending.IsFinal || !strings.Contains(ending.Reason, "example.org:25565") {
		t.Error(ending)
	}
}

// What comes after a kick is not read, and the bot comes back.
func TestReturnsAfterOtherReasons(t *testing.T) {
	server := startServer(t)
	client := server.run(nil)
	p := server.accept()
	p.Write(append(p.frame("login_disconnect", wire.Write().String(`{"text": "restarting"}`).Done()), 2, 0xff, 0x7f))
	if ending := wait[Disconnected](client); ending.IsFinal || !strings.Contains(ending.Reason, "restarting") {
		t.Error(ending)
	}
	server.accept()
}

type unwritable struct{ net.Conn }

func (unwritable) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

// The bot writes in every tick, also when the server has already closed the connection and the reason is on the way.
func TestReasonIsNotLostWhenSendingFails(t *testing.T) {
	for _, isSaid := range []bool{true, false} {
		ours, theirs := net.Pipe()
		client := testClient(nil)
		client.done = context.Background().Done()
		p := &peer{Conn: theirs, t: t, state: "login"}
		go func() {
			time.Sleep(50 * time.Millisecond)
			if isSaid {
				p.send("login_disconnect", wire.Write().String(`{"translate": "multiplayer.disconnect.banned"}`).Done())
			}
		}()
		ending := newConnection(client, unwritable{ours}).run(context.Background())
		if ending.IsFinal != isSaid || !isSaid && ending.Reason != "broken pipe" {
			t.Error(isSaid, ending)
		}
		theirs.Close()
	}
}

func TestSilentServer(t *testing.T) {
	const silence = 400 * time.Millisecond
	server := startServer(t)
	client := server.run(func(c *Client) { c.silence = silence })
	p := server.accept().enterGame(false)
	for range 4 { // longer than the silence altogether
		time.Sleep(silence / 2)
		p.send("ping", []byte("abcd"))
		p.expect("pong")
	}
	started := time.Now()
	p.expectEnd()
	if passed := time.Since(started); passed < silence/2 {
		t.Error("left too early", passed)
	}
	if ending := wait[Disconnected](client); !strings.Contains(ending.Reason, "nothing came") || ending.IsFinal {
		t.Error(ending)
	}
	server.accept()
}

func TestServerThatDoesNotRead(t *testing.T) {
	server := startServer(t)
	client := server.run(nil)
	server.accept().enterGame(false)
	game := wait[GameStarted](client).Game
	text := strings.Repeat("x", 1<<20)
	for range 20 { // never waits
		game.Command(text)
	}
	if ending := wait[Disconnected](client); !strings.Contains(ending.Reason, "does not read") {
		t.Error(ending)
	}
}

// Stopping ends everything in every phase, also when nobody takes the events. The check is at the end of each.
func TestStop(t *testing.T) {
	for _, phase := range []string{"at once", "login", "game", "waits for the next", "no server"} {
		t.Run(phase, func(t *testing.T) {
			server := startServer(t)
			if phase == "no server" {
				server.Close()
			}
			client := server.run(func(c *Client) {
				if phase == "waits for the next" {
					c.firstDelay, c.longestDelay = time.Hour, time.Hour
				}
			})
			switch phase {
			case "login":
				server.accept()
			case "game":
				p := server.accept().enterGame(false)
				p.send("ping", []byte("abcd"))
				p.expect("pong")
			case "waits for the next":
				server.accept().Close()
				wait[Disconnected](client)
			}
			client.stop()
			if err := client.end(); err != context.Canceled {
				t.Error(err)
			}
			checkGoroutines(t)
		})
	}
}

func TestDelays(t *testing.T) {
	near := func(played []time.Duration, want ...float64) {
		t.Helper()
		delays := backoff{100 * time.Millisecond, 5 * time.Second, 100 * time.Millisecond}
		for i, played := range played {
			if got := delays.next(played).Seconds(); got < want[i]-1e-6 || got > want[i]+1e-6 {
				t.Error(i, got, "instead of", want[i])
			}
		}
	}
	s := time.Second
	near([]time.Duration{s, 0, s, s, s, s}, 0.27, 0.729, 1.9683, 5, 5, 5)
	near([]time.Duration{s, s, time.Hour, s}, 0.27, 0.729, 0.27, 0.729)
}

// Getting into the game must not make the next attempt immediate.
func TestWaitsLongerAfterRepeatedKicks(t *testing.T) {
	server := startServer(t)
	server.run(func(c *Client) { c.firstDelay = 20 * time.Millisecond })
	for range 4 {
		p := server.accept().enterGame(false)
		p.send("disconnect", nbtText("no"))
		p.expectEnd()
	}
	started := time.Now()
	server.accept()
	if passed := time.Since(started); passed < 800*time.Millisecond {
		t.Error(passed)
	}
}

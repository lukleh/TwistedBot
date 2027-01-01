package protocol

import (
	"context"
	"crypto/md5"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"os"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/wire"
)

const (
	chunksPerTick = 9.0
	compression   = 2                // among the options of login_finished
	mostUnsent    = 8 * 1024 * 1024  // bytes; the server does not read
	writeTimeout  = 30 * time.Second // for each part
	flushTimeout  = time.Second      // for what is left when the connection ends, in both directions
)

// answers to a resource pack: accepted, downloaded, loaded
var resourcePackAnswers = []int{3, 4, 0}

// Reasons to be disconnected that would only repeat.
var fatalReasons = strings.Fields(`banned banned.reason banned_ip.reason duplicate_login incompatible ip_banned kicked
	name_taken not_whitelisted outdated_client outdated_server unverified_username`)

// Ending is why a connection has ended.
type Ending struct {
	Reason  string
	IsFinal bool // connecting again would end the same way
}

func (e Ending) Error() string { return e.Reason }

// OfflineUUID is the identity that servers in offline mode give to a player.
func OfflineUUID(name string) wire.UUID {
	id := wire.UUID(md5.Sum([]byte("OfflinePlayer:" + name)))
	id[6] = id[6]&0x0f | 0x30
	id[8] = id[8]&0x3f | 0x80
	return id
}

// connection to the server: login, configuration, and what has to be answered at once. One goroutine reads and answers,
// one writes. What the server says about the game goes to emit.
type connection struct {
	client *Client
	log    *slog.Logger
	net    net.Conn

	// only for the goroutine that reads
	frames     *frameReader
	state      string // names as in gamedata.PacketIDs
	threshold  int    // what the server has offered
	uuid       wire.UUID
	registries Registries
	tags       Tags
	minY       int
	game       *Game     // nil outside of the state play
	playing    time.Time // since the first login to the game, zero before it

	mutex      sync.Mutex
	writer     frameWriter
	unsent     []byte
	isClosed   bool
	ending     error
	unsendable error         // why nothing can be sent any more
	wake       chan struct{} // has something when there is something to write or the end
}

func newConnection(client *Client, to net.Conn) *connection {
	c := &connection{client: client, log: client.log, net: to, state: "handshake", threshold: -1,
		registries: Registries{}, tags: Tags{}, writer: frameWriter{threshold: -1}, wake: make(chan struct{}, 1)}
	c.frames = newFrameReader(c)
	return c
}

// run until the connection ends. Its goroutines have ended then too.
func (c *connection) run(ctx context.Context) Ending {
	defer context.AfterFunc(ctx, func() { c.close(ctx.Err()) })()
	var writing sync.WaitGroup
	writing.Go(c.writeAll)
	c.send("intention", wire.Write().VarInt(gamedata.Protocol).String(c.client.Host).U16(uint16(c.client.Port)).VarInt(2))
	c.state = "login"
	id := OfflineUUID(c.client.Name)
	c.send("hello", wire.Write().String(c.client.Name).Bytes(id[:]...))
	c.close(c.readAll())
	writing.Wait()
	// When something is left unread, Close only resets the connection. Nobody repeats a reset that gets lost, and then the
	// player stays in the game without the bot.
	if tcp, ok := c.net.(*net.TCPConn); ok {
		tcp.CloseWrite()
	}
	c.net.Close()
	if c.game != nil {
		c.game.end()
	}
	var ending Ending
	if !errors.As(c.ending, &ending) {
		ending.Reason = c.ending.Error()
	}
	return ending
}

// close can be called more times and from any goroutine. The first reason counts.
func (c *connection) close(reason error) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if c.isClosed {
		return
	}
	c.isClosed, c.ending = true, reason
	c.net.SetReadDeadline(time.Now())
	c.net.SetWriteDeadline(time.Now().Add(flushTimeout))
	c.wakeWriter()
}

func (c *connection) wakeWriter() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// ---- writing

func (c *connection) send(name string, body *wire.Writer) { c.write(c.state, name, body.Done()) }

func (c *connection) write(state, name string, body []byte) {
	c.log.Debug("sent", "packet", name, "bytes", len(body))
	c.mutex.Lock()
	if c.isClosed || c.unsendable != nil {
		c.mutex.Unlock()
		return
	}
	c.unsent = append(c.unsent, c.writer.frame(state, name, body)...)
	isTooMuch := len(c.unsent) > mostUnsent
	c.wakeWriter()
	c.mutex.Unlock()
	if isTooMuch {
		c.close(errors.New("the server does not read"))
	}
}

func (c *connection) writeAll() {
	var data []byte
	for range c.wake {
		c.mutex.Lock()
		data, c.unsent = c.unsent, data[:0]
		isLast := c.isClosed
		if !isLast {
			c.net.SetWriteDeadline(time.Now().Add(writeTimeout))
		}
		c.mutex.Unlock()
		if _, err := c.net.Write(data); err != nil {
			c.mutex.Lock()
			defer c.mutex.Unlock()
			c.unsendable = err
			if !c.isClosed { // the server may have said why before it closed the connection
				c.net.SetReadDeadline(time.Now().Add(flushTimeout))
			}
			return
		}
		if isLast {
			return
		}
	}
}

// ---- reading

// Read is for frames. Every part that comes starts the time of silence again.
func (c *connection) Read(data []byte) (int, error) {
	c.mutex.Lock()
	if c.isClosed {
		c.mutex.Unlock()
		return 0, net.ErrClosed
	}
	if c.unsendable == nil {
		c.net.SetReadDeadline(time.Now().Add(c.client.silence))
	}
	c.mutex.Unlock()
	count, err := c.net.Read(data)
	if errors.Is(err, os.ErrDeadlineExceeded) {
		c.mutex.Lock()
		defer c.mutex.Unlock()
		if err = c.unsendable; err == nil {
			err = fmt.Errorf("nothing came from the server for %v", c.client.silence)
		}
	}
	return count, err
}

func (c *connection) hasEnded() bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.isClosed
}

func (c *connection) readAll() error {
	for !c.hasEnded() {
		id, body, err := c.frames.next()
		if err == nil {
			err = c.receive(id, body)
		}
		if wrong := (*wire.Error)(nil); errors.As(err, &wrong) {
			return fmt.Errorf("cannot understand the server: %w", err)
		}
		if err != nil {
			return err
		}
	}
	return net.ErrClosed
}

// receive returns an error when the connection has to end. In the game no packet does that, whatever is in it, unless it
// says that the game is over.
func (c *connection) receive(id int, body []byte) error {
	name, ok := gamedata.PacketNames[c.state]["clientbound"][int32(id)]
	if !ok {
		return c.wrong(fmt.Sprintf("%s packet %d", c.state, id), errors.New("nobody knows it"))
	}
	c.log.Debug("received", "packet", name, "bytes", len(body))
	r := &reader{Reader: wire.NewReader(body), registries: c.registries, minY: c.minY}
	var act func() error
	var event Event
	err := understood(r, func() {
		if act = c.control(name, r); act != nil {
			return
		}
		if read := clientbound[name]; c.state == "play" && read != nil {
			event = read(r)
		} else {
			r.Rest()
		}
	})
	switch {
	case err != nil:
		return c.wrong(name, err)
	case act != nil:
		return act()
	case event == nil:
		return nil
	}
	c.notice(event)
	return c.client.emit(event)
}

// understood reads the whole packet. A bug in the reading is the same as a wrong packet.
func understood(r *reader, read func()) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("bug: %v\n%s", p, debug.Stack())
		}
	}()
	read()
	return r.End()
}

// wrong packet. In the game it is only skipped: the bot plays on without what was in it. Before the game the server waits
// for answers and the bot needs all that it says, so there the connection has to end.
func (c *connection) wrong(packet string, err error) error {
	if c.state != "play" {
		c.log.Error("cannot process", "packet", packet, "error", err)
		return fmt.Errorf("cannot process %s: %w", packet, err)
	}
	if c.client.isNewlyBroken(packet) {
		c.log.Error("cannot process, skipped", "packet", packet, "error", err)
	} else {
		c.log.Debug("cannot process, skipped", "packet", packet, "error", err)
	}
	return nil
}

// failed is from the tick.
func (c *connection) failed(event Event, err error) {
	what := nameOfEvent(event)
	c.log.Error("cannot use", "event", what, "error", err)
	if c.hasEnded() { // it may only follow from the first one, so it still can have a new connection later
		return
	}
	if c.client.isNewlyBroken(what) {
		c.close(fmt.Errorf("cannot use %s: %w", what, err))
	}
}

// notice what the connection itself has to know about the game.
func (c *connection) notice(event Event) {
	switch e := event.(type) {
	case Login:
		c.minY = e.Dimension.MinY
		if c.playing.IsZero() {
			c.playing = time.Now()
		}
	case Respawn:
		c.minY = e.Dimension.MinY
	case PlayerChat:
		if e.IsSigned {
			c.game.signedMessage()
		}
	case GameEvent:
		if e.Kind == gameWon {
			c.game.Respawn() // the server waits until the player has seen the credits
		}
	}
}

// control reads the packets that the connection handles itself, and returns what to do when the whole packet has been
// read well. nil for the others.
func (c *connection) control(name string, r *reader) func() error {
	do := func(act func()) func() error { return func() error { act(); return nil } }
	switch name {
	case "login_disconnect":
		var reason any
		if err := json.Unmarshal([]byte(r.String()), &reason); err != nil {
			r.Fail("reason is not JSON: %v", err)
		}
		return func() error { return kicked(reason) }
	case "key":
		all(position, text, text, boolean)(r) // salt, server, key, whether to authenticate
		return func() error { return Ending{"the server is in online mode, which the bot does not support", true} }
	case "setup_compression":
		threshold := r.VarInt()
		return do(func() { c.threshold = threshold })
	case "login_finished":
		id := r.UUID()
		readProfile(r)
		uuid(r) // of the session
		options := r.U8()
		return do(func() { c.loggedIn(id, options) })
	case "custom_query":
		query := r.VarInt()
		text(r)  // what it is about
		r.Rest() // the question, in a form that only some mods know
		return do(func() { c.send("custom_query_answer", wire.Write().VarInt(query).Bool(false)) })

	case "select_known_packs":
		list(all(text, text, text))(r)
		return do(func() { c.send(name, wire.Write().VarInt(0)) }) // knowing none makes the server send all the data
	case "registry_data":
		registry := plain(r.String())
		entries := wire.List(r.Reader, func() Entry {
			out := Entry{Name: plain(r.String())}
			if r.Bool() {
				out.Data = r.NBT()
			}
			return out
		})
		return do(func() {
			if slices.Contains(neededRegistries, registry) {
				c.registries[registry] = entries
			}
		})
	case "code_of_conduct":
		text(r)
		return do(func() { c.send("accept_code_of_conduct", wire.Write()) })
	case "finish_configuration":
		return func() error {
			c.send(name, wire.Write())
			c.state = "play"
			c.game = NewGame(func(name string, body []byte) { c.write("play", name, body) }, c.failed)
			return c.client.emit(GameStarted{c.game, c.uuid, maps.Clone(c.registries), c.tags})
		}

	case "update_tags":
		tags := readTags(r)
		return func() error {
			changed := maps.Clone(c.tags) // the old ones are in the hands of the tick
			maps.Copy(changed, tags)
			c.tags = changed
			if c.state != "play" {
				return nil
			}
			return c.client.emit(TagsChanged{changed})
		}
	case "keep_alive":
		number := r.I64()
		return do(func() { c.send(name, wire.Write().I64(number)) })
	case "ping":
		number := r.I32()
		return do(func() { c.send("pong", wire.Write().I32(number)) })
	case "cookie_request":
		cookie := r.String()
		return do(func() { c.send("cookie_response", wire.Write().String(cookie).Bool(false)) })
	case "resource_pack_push":
		pack := r.UUID()
		all(text, text, boolean, optional(nbt))(r) // address, hash, whether it is required, message
		return do(func() {
			for _, answer := range resourcePackAnswers {
				c.send("resource_pack", wire.Write().Bytes(pack[:]...).VarInt(answer))
			}
		})
	case "transfer":
		host, port := r.String(), r.VarInt()
		list(all(text, text))(r) // for the other server
		return func() error {
			return Ending{fmt.Sprintf("the server sends the bot to another server, %s:%d, which it does not support", host, port), true}
		}
	case "disconnect":
		reason := r.NBT()
		return func() error { return kicked(reason) }

	case "start_configuration":
		return func() error {
			c.game.end() // before the answer, after which the server does not understand packets of the game
			c.game = nil
			c.send("configuration_acknowledged", wire.Write())
			c.state = "configuration"
			return c.client.emit(GameEnded{})
		}
	case "chunk_batch_finished":
		r.VarInt() // number of chunks
		return func() error { return c.client.emit(chunksEnd{c.game}) }
	}
	return nil
}

func kicked(reason any) error {
	details, _ := reason.(map[string]any)
	key, _ := details["translate"].(string)
	short, isUsual := strings.CutPrefix(key, "multiplayer.disconnect.")
	return Ending{"kicked out, message: " + wire.PlainText(reason), isUsual && slices.Contains(fatalReasons, short)}
}

func (c *connection) loggedIn(id wire.UUID, options uint8) {
	c.uuid = id
	c.send("login_acknowledged", wire.Write())
	if options&compression != 0 {
		c.frames.isCompressed = true
		c.mutex.Lock()
		c.writer.threshold = c.threshold
		c.mutex.Unlock()
	}
	c.state = "configuration"
	c.send("client_information", wire.Write().String(c.client.Locale).Bytes(byte(c.client.ViewDistance)).
		VarInt(0).Bool(true).Bytes(0x7f).           // all chat, with colours, all parts of the skin
		VarInt(1).Bool(false).Bool(true).VarInt(2)) // right hand, no filter, listed, few particles
	c.send("custom_payload", wire.Write().String("minecraft:brand").String("twistedbot"))
}

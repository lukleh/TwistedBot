// Package protocol connects the bot to a server. It answers everything that is not about the game itself, and gives the
// rest to the bot as events: finished values, in the order in which they came.
package protocol

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

const (
	delayGrowth = 2.7
	stableAfter = 30 * time.Second // in the game, after which the next reconnection does not have to wait
)

// Options of a Client. All but Log are needed.
type Options struct {
	Host         string
	Port         int
	Name         string // of the player
	Locale       string // for example en_gb
	ViewDistance int    // in chunks, the server may lower it
	Log          *slog.Logger
}

// Client keeps the bot connected.
type Client struct {
	Options
	log            *slog.Logger
	silence        time.Duration // the server sends keep_alive every 15 seconds
	connectTimeout time.Duration
	firstDelay     time.Duration
	longestDelay   time.Duration
	mostWaiting    int // events that the tick has not taken

	in      chan Event
	done    <-chan struct{}
	waiting atomic.Int64
	events  chan []Event

	mutex  sync.Mutex
	broken map[string]bool // packets and events that have already caused a new connection
}

func NewClient(options Options) *Client {
	log := options.Log
	if log == nil {
		log = slog.Default()
	}
	return &Client{Options: options, log: log, silence: 30 * time.Second, connectTimeout: 30 * time.Second,
		firstDelay: 100 * time.Millisecond, longestDelay: 5 * time.Second, mostWaiting: 50_000,
		in: make(chan Event), events: make(chan []Event), broken: map[string]bool{}}
}

// Events gives in each batch everything that has come since the last one, in order. It is closed when Run ends. Wait for
// it in the same select as for the time of the next tick. To only try to receive (select with default) is not enough:
// while an event is being added to the batch, there is nobody on the other side, and a busy server adds them all the time.
func (c *Client) Events() <-chan []Event { return c.events }

// Run connects again and again, until the context ends or it would not help; then it returns the Ending. It can be
// called once. When it has returned, all goroutines of the connection have ended. It waits until somebody takes the last
// events, so whoever stops receiving has to end the context.
func (c *Client) Run(ctx context.Context) error {
	c.done = ctx.Done()
	var handing sync.WaitGroup
	handing.Go(c.handOver)
	defer func() {
		close(c.in)
		handing.Wait()
		close(c.events)
	}()
	delays := backoff{c.firstDelay, c.longestDelay, c.firstDelay}
	for {
		ending, played := c.connect(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if ending.IsFinal {
			c.log.Info("not connecting again")
			return ending
		}
		delay := time.Duration(float64(delays.next(played)) * (0.9 + 0.2*rand.Float64())) // not everyone at once
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// connect returns when the connection has ended, and how long the bot was in the game.
func (c *Client) connect(ctx context.Context) (Ending, time.Duration) {
	address := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	c.log.Info("connecting", "address", address)
	dialer := net.Dialer{Timeout: c.connectTimeout}
	to, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		c.log.Info("connection failed", "reason", err)
		return Ending{}, 0
	}
	c.log.Info("connected", "address", address)
	connection := newConnection(c, to)
	ending := connection.run(ctx)
	c.log.Info("connection lost", "reason", ending.Reason)
	played := time.Duration(0)
	if !connection.playing.IsZero() {
		played = time.Since(connection.playing)
	}
	c.hand(Disconnected{ending})
	return ending, played
}

// backoff has the time to wait before the next connection. Getting into the game is not enough for a short one,
// otherwise the bot would come back several times a second to a server that kicks it.
type backoff struct{ first, longest, last time.Duration }

func (b *backoff) next(played time.Duration) time.Duration {
	if played > stableAfter {
		b.last = b.first
	}
	b.last = min(time.Duration(float64(b.last)*delayGrowth), b.longest)
	return b.last
}

func (c *Client) isNewlyBroken(what string) bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	isNew := !c.broken[what]
	c.broken[what] = true
	return isNew
}

// ---- events

var errNotTaken = errors.New("the bot does not take what comes from the server")

// emit an event, unless too many wait: then the connection has to end, because the memory would.
func (c *Client) emit(event Event) error {
	if c.waiting.Load() >= int64(c.mostWaiting) {
		return errNotTaken
	}
	c.hand(event)
	return nil
}

func (c *Client) hand(event Event) {
	select {
	case c.in <- event:
	case <-c.done:
	}
}

// handOver keeps the events until the tick takes them, so that reading never waits for the tick and keep_alive is
// answered in time.
func (c *Client) handOver() {
	var waiting []Event
	var answers []*Game // to groups of chunks among the events that wait
	in := c.in
	for in != nil || len(waiting) > 0 {
		var out chan []Event
		if len(waiting) > 0 {
			out = c.events
		}
		select {
		case event, ok := <-in:
			switch e := event.(type) {
			case nil:
				if !ok {
					in = nil
				}
				continue
			case chunksEnd:
				if answers = append(answers, e.game); len(waiting) == 0 {
					answers = takeChunks(answers)
				}
				continue
			case Disconnected:
				if len(waiting) >= c.mostWaiting { // after this the bot starts from nothing anyway
					waiting, answers = nil, nil
				}
			}
			waiting = append(waiting, event)
		case out <- waiting:
			waiting, answers = nil, takeChunks(answers)
		case <-c.done:
			return
		}
		c.waiting.Store(int64(len(waiting)))
	}
}

// takeChunks tells the server that the bot can take more chunks. While the tick is stuck it sends only a few.
func takeChunks(games []*Game) []*Game {
	for _, game := range games {
		game.chunksTaken()
	}
	return nil
}

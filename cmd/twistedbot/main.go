// Command twistedbot is the bot: it connects to a server and does what its commander says.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/skills"
)

// What the bot can do, besides skills.Memory, which needs a file.
var plugins = []bot.Plugin{skills.Basics, skills.Debug, skills.Safety, skills.Upkeep, skills.Gathering,
	skills.Living}

const (
	longestLine  = 16384
	viewDistance = 8 // in chunks, the server may lower it
)

var mainLog = logbook.Log("MAIN")

type settings struct {
	protocol.Options
	commander, attempts, memory       string
	idle, whisper, logToFile, forgets bool
}

func parse(args []string) (s settings, err error) {
	flags := flag.NewFlagSet("twistedbot", flag.ContinueOnError)
	flags.Usage = func() {
		fmt.Fprintf(flags.Output(), "Bot for Minecraft %s servers in offline mode.\n", gamedata.Version)
		flags.PrintDefaults()
	}
	home, _ := os.UserHomeDir()
	s.Locale, s.ViewDistance = "en_gb", viewDistance
	flags.StringVar(&s.Host, "serverhost", "127.0.0.1", "Minecraft server `host`")
	flags.IntVar(&s.Port, "serverport", 25565, "Minecraft server `port`")
	flags.StringVar(&s.Name, "botname", "twistedbot", "`username` that will be used by the bot")
	flags.StringVar(&s.commander, "commandername", "lukleh", "your `username` that you use in Minecraft")
	flags.BoolVar(&s.idle, "idle", false, "wait for your orders, otherwise the bot lives on its own until you give one")
	flags.BoolVar(&s.whisper, "whisper", false, "answer only to you, not in the public chat")
	flags.BoolVar(&s.logToFile, "log2file", false, "write bot_log.<time>.txt, which is to be read, and "+
		"bot_debug.<time>.jsonl.gz with all that is needed to find out why the bot did something, see cmd/debuglog")
	flags.StringVar(&s.attempts, "attempts", filepath.Join(home, ".local/state/twistedbot/attempts.jsonl"),
		"`file` where to add the result of every command")
	flags.StringVar(&s.memory, "memory", filepath.Join(home, ".local/state/twistedbot/memory"),
		"`folder` where to keep what the bot remembers of each server")
	flags.BoolVar(&s.forgets, "forgets", false, "remember nothing from before, and keep nothing")
	if err := flags.Parse(args); err != nil {
		return s, err
	}
	fail := func(format string, args ...any) error {
		err := fmt.Errorf(format, args...)
		fmt.Fprintln(flags.Output(), err)
		return err
	}
	if flags.NArg() > 0 {
		return s, fail("unknown argument %s", flags.Arg(0))
	}
	if s.Port < 1 || s.Port > 65535 {
		return s, fail("the port must be from 1 to 65535")
	}
	isWrong := func(c rune) bool { return c <= ' ' || c > '~' }
	if len(s.Name) < 1 || len(s.Name) > 16 || strings.ContainsFunc(s.Name, isWrong) {
		return s, fail("the name must have 1 to 16 characters, without spaces and accents")
	}
	return s, nil
}

// readLines sends the commands from the terminal until it ends.
func readLines(ctx context.Context, from io.Reader, to chan<- string) {
	defer close(to)
	in := bufio.NewReaderSize(from, longestLine)
	for {
		line, isLonger, err := in.ReadLine()
		if err != nil {
			mainLog.Msg("terminal chat has ended")
			return
		}
		if isLonger {
			mainLog.Msg("the line is too long, ignoring it")
			for isLonger && err == nil {
				_, isLonger, err = in.ReadLine()
			}
			continue
		}
		select {
		case to <- strings.ToValidUTF8(string(line), "\uFFFD"):
		case <-ctx.Done():
			return
		}
	}
}

func run(args []string) int {
	logbook.AddOutput(os.Stdout)
	s, err := parse(args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 2
	}
	mainLog.Msg("Start logging")
	if s.logToFile {
		now := time.Now()
		name, err := logbook.AddFile(".", "bot_log", now)
		if err != nil {
			fmt.Fprintln(os.Stderr, "cannot open the log file:", err)
			return 1
		}
		mainLog.Msg("logging to %s", name)
		if name, err = logbook.OpenDebug(".", now); err != nil {
			fmt.Fprintln(os.Stderr, "cannot open the debug log:", err)
			return 1
		}
		defer logbook.CloseDebug()
		mainLog.Msg("everything for debugging is in %s; the oldest such files go when all of them have more than %s", name,
			logbook.MostDebugFiles())
	}
	if err := os.MkdirAll(filepath.Dir(s.attempts), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	attempts, err := os.OpenFile(s.attempts, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	defer attempts.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	memory := ""
	if !s.forgets {
		memory = skills.MemoryFile(s.memory, s.Host, s.Port, s.Name)
	}
	b := bot.New(s.commander, append(slices.Clone(plugins), skills.Memory(memory))...)
	b.Chat.Whisper = s.whisper
	b.Jobs.Attempts = attempts
	if !s.idle {
		b.Jobs.Default = skills.Live
	}
	go skills.Prepare()
	lines := make(chan string)
	go readLines(ctx, os.Stdin, lines)
	s.Log = logbook.Log("PROTOCOL").Structured()
	client := protocol.NewClient(s.Options)
	var ending error
	var connection sync.WaitGroup
	connection.Go(func() { ending = client.Run(ctx) })
	b.Run(ctx, client.Events(), lines)
	mainLog.Msg("Shutdown")
	isInterrupted := ctx.Err() != nil
	stop()
	for range client.Events() { // it ends only when somebody takes the last ones
	}
	connection.Wait()
	if !isInterrupted {
		mainLog.Msg("%v", ending)
		return 1
	}
	return 0
}

func main() { os.Exit(run(os.Args[1:])) }

// Command wire is for test_wire.py: a bot that does nothing by itself. Each line on its input is one thing to tell the
// server, or a question about what the bot knows. The answers and the events are lines of JSON.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/protocol"
)

type facts = map[string]any

func say(kind string, what any) {
	line, err := json.Marshal(facts{"kind": kind, "is": what})
	if err != nil {
		line = []byte(strconv.Quote(err.Error()))
	}
	fmt.Println("WIRE", string(line))
}

func tell[E any](b *bot.Bot) {
	bot.On(b, func(event E) { say(reflect.TypeFor[E]().Name(), event) })
}

// hands does what the lines say.
type hands struct {
	*bot.Bot
	stays bool   // in what it rides; the bot itself would get off
	later func() // in the next tick, when the server knows where the bot looks
	rides int
	args  []string
}

func (h *hands) number(i int) int {
	value, err := strconv.Atoi(h.args[i])
	if err != nil {
		panic(err)
	}
	return value
}

func (h *hands) cell(i int) geom.Cell {
	return geom.Cell{X: h.number(i), Y: h.number(i + 1), Z: h.number(i + 2)}
}

func (h *hands) has(word string) bool { return slices.Contains(h.args, word) }

func (h *hands) hand() protocol.Hand {
	if h.has("off") {
		return protocol.OffHand
	}
	return protocol.MainHand
}

func (h *hands) entity(name string) *bot.Entity {
	near := slices.DeleteFunc(h.Entities.Near(h.Body.Position, 30), func(e *bot.Entity) bool { return e.Name != name })
	if len(near) == 0 {
		panic("I see no " + name)
	}
	return near[0]
}

func (h *hands) must(err error) {
	if err != nil {
		panic(err)
	}
}

func (h *hands) do(line string) {
	defer func() {
		if p := recover(); p != nil {
			say("error", fmt.Sprintf("%s: %v", line, p))
		}
	}()
	verb, rest, _ := strings.Cut(line, " ")
	h.args = strings.Fields(rest)
	g := h.Game
	switch verb {
	// ---- hands
	case "interact":
		entity := h.entity(h.args[0])
		h.LookAt(entity.Position().Offset(0, 0.7, 0))
		hand, sneaks := h.hand(), h.has("sneak")
		h.later = func() { g.Interact(entity.ID, hand, geom.Vec{Y: 0.7}, sneaks) }
	case "useon":
		cell := h.cell(0)
		h.LookAt(cell.Vec().Offset(0.5, 0.5, 0.5))
		hand, face := h.hand(), protocol.Face(h.number(3))
		h.later = func() { g.UseItemOnWith(hand, cell, face, geom.Vec{X: 0.5, Y: 0.5, Z: 0.5}, h.NextSequence()) }
	case "use":
		g.UseItemWith(h.hand(), h.NextSequence(), h.Body.Yaw, h.Body.Pitch)
	case "look":
		h.Body.Yaw, h.Body.Pitch = float64(h.number(0)), float64(h.number(1))
		h.later = func() {}
	case "hold":
		h.Inventory.Hold(bot.FirstRowSlot + h.number(0))
	case "letgo":
		g.LetGo()
	case "cancel":
		g.CancelUse()
	case "swap":
		g.SwapHands()
	case "stab":
		g.Stab()
	case "drop":
		g.DropHeld(h.has("all"))
	// ---- windows
	case "clickwindow":
		h.Inventory.ClickWindow(h.number(0), h.number(1), h.number(2))
	case "click":
		h.Inventory.Click(h.number(0), h.number(1), h.number(2))
	case "close":
		h.Inventory.CloseWindow()
	case "button":
		g.PressButton(h.Inventory.Window.ID, h.number(0))
	case "rename":
		h.must(g.Rename(rest))
	case "trade":
		g.SelectTrade(h.number(0))
	case "beacon":
		h.must(g.SetBeacon(h.args[0], strings.Join(h.args[1:], "")))
	case "crafter":
		g.SetCrafterSlot(h.Inventory.Window.ID, h.number(0), h.has("open"))
	case "bundle":
		g.SelectInBundle(h.number(0), h.number(1))
	case "sign":
		lines := [4]string(strings.Split(rest, ","))
		h.must(g.WriteSign(h.SignEditor.Cell, h.SignEditor.IsFront, lines))
	case "book":
		parts := strings.Split(rest, ",") // slot, title and pages
		slot, _ := strconv.Atoi(parts[0])
		h.must(g.WriteBook(slot, parts[2:], parts[1]))
	// ---- riding and flying
	case "stay":
		h.stays = true
	case "leave":
		h.stays = false
	case "keys":
		g.Input(protocol.Input{Forward: h.has("forward"), Backward: h.has("backward"), Left: h.has("left"),
			Right: h.has("right"), Jump: h.has("jump"), Sneak: h.has("sneak"), Sprint: h.has("sprint")})
	case "drive":
		vehicle := h.Entities.Get(h.rides)
		position := vehicle.Position().Offset(float64(h.number(0))/10, float64(h.number(1))/10, float64(h.number(2))/10)
		g.MoveVehicle(position, 90, 0, true)
	case "paddle":
		g.Paddle(h.has("left"), h.has("right"))
	case "jump":
		g.JumpWithVehicle(h.ID, h.number(0))
	case "stopjump":
		g.StopJumpWithVehicle(h.ID)
	case "open":
		g.OpenVehicle(h.ID)
	case "glide":
		g.Glide(h.ID)
	// ---- questions
	case "at":
		cell := h.cell(0)
		blocks, sky, ok := h.SentLight(cell)
		data, _ := h.BlockData(cell)
		say("at", facts{"blocks": blocks, "sky": sky, "known": ok, "biome": h.Biome(cell), "data": data})
	case "entity":
		entity := h.entity(h.args[0])
		say("entity", facts{"id": entity.ID, "data": fmt.Sprint(entity.Data)})
	case "item":
		item := h.Inventory.Held().Item
		potion, _ := item.Potion()
		say("item", facts{"cooldown": h.CooldownTicks(item), "enchantments": h.Enchantments(item), "potion": potion})
	case "state":
		out := facts{"dimension": h.Dimension, "difficulty": h.Difficulty.String(), "weather": h.Weather,
			"raining": h.Weather.IsRaining(), "border": h.Border.Size(), "to": h.Border.To, "start": h.Start,
			"editor": h.SignEditor, "effects": h.Status.Effects, "cursor": h.Inventory.Cursor.String(),
			"held": h.Inventory.Held().String(), "riding": ""}
		ends := map[string]int{}
		for name := range h.Status.Effects {
			ends[name], _ = h.EffectTicks(name)
		}
		out["ends"] = ends
		if harm := h.Status.LastHarm; harm != nil {
			by := ""
			if harm.Attacker != nil {
				by = harm.Attacker.Name
			}
			out["harm"] = facts{"kind": harm.Kind, "by": by}
		}
		if h.Vehicle != nil {
			out["riding"] = h.Vehicle.Name
		}
		if w := h.Inventory.Window; w != nil {
			var slots []string
			for _, stack := range w.Slots {
				slots = append(slots, stack.String())
			}
			out["window"] = facts{"menu": w.Menu, "data": w.Data, "slots": slots, "offers": w.Offers}
		}
		say("state", out)
	default:
		panic("unknown")
	}
}

func main() {
	logbook.AddOutput(os.Stdout)
	name := flag.String("botname", "e2e_bot", "")
	port := flag.Int("serverport", 25565, "")
	commander := flag.String("commandername", "nobody", "")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	h := &hands{Bot: bot.New(*commander)}
	b := h.Bot
	bot.On(b, func(e protocol.SetPassengers) {
		if slices.Contains(e.Passengers, b.ID) {
			say("SetPassengers", e)
			if h.rides = e.Vehicle; h.stays {
				b.Vehicle = nil
			}
		}
	})
	tell[protocol.Sound](b)
	tell[protocol.EntitySound](b)
	tell[protocol.Explosion](b)
	tell[protocol.EntityEvent](b)
	tell[protocol.LevelEvent](b)
	tell[protocol.BlockEvent](b)
	tell[protocol.Cooldown](b)
	tell[protocol.VehicleMoved](b)
	bot.On(b, func(e protocol.LightChanged) { say("LightChanged", e.Column) })
	tell[protocol.BorderResized](b)
	tell[protocol.BorderMoved](b)
	tell[protocol.BorderWarningDistance](b)
	tell[protocol.BorderWarningTime](b)
	tell[protocol.Border](b)
	tell[protocol.SpawnMoved](b)

	written := make(chan string, 100)
	go func() {
		for in := bufio.NewScanner(os.Stdin); in.Scan(); {
			written <- in.Text()
		}
	}()
	b.EachTick(func() {
		if h.later != nil {
			h.later()
			h.later = nil
			return
		}
		for h.later == nil {
			select {
			case line := <-written:
				h.do(line)
			default:
				return
			}
		}
	})
	client := protocol.NewClient(protocol.Options{Host: "127.0.0.1", Port: *port, Name: *name, Locale: "en_gb", ViewDistance: 8,
		Log: logbook.Log("PROTOCOL").Structured()})
	go client.Run(ctx)
	b.Run(ctx, client.Events(), nil)
}

package sight_test

import (
	"testing"

	"github.com/lukleh/TwistedBot/internal/sight"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// First with everything new, then with nothing new, as when the bot stands.
func BenchmarkLook(b *testing.B) {
	world := testworld.New(8, "stone")
	eyes := top(world, 8, 8).Vec().Offset(.5, 1.62, .5)
	b.Run("new", func(b *testing.B) {
		known := nothing(world)
		for b.Loop() { // with the freezing, as the bot does it
			sight.Look(world.Freeze(), known.Freeze(), eyes, 1)
		}
	})
	b.Run("known", func(b *testing.B) {
		known := looks(world, eyes)
		for b.Loop() { // with the freezing, as the bot does it
			sight.Look(world.Freeze(), known.Freeze(), eyes, 1)
		}
	})
}

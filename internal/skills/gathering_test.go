package skills

import (
	"testing"

	"github.com/lukleh/TwistedBot/internal/testworld"
)

func TestBringsLogs(t *testing.T) {
	world := testworld.Flat()
	growTree(world, 5, 5, 5, "oak")
	growTree(world, -9, 7, 5, "oak")
	growTree(world, 9, -7, 5, "birch")
	y := newYard(t, world, home0, boss0)
	y.wants(y.orders("bring 7 logs", 20000), "")
	if len(y.cut) != 7 || y.got != 7 || y.aborted > 0 {
		t.Error(y)
	}
}

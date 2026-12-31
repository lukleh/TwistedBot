package skills

import (
	"os"
	"testing"

	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// With SHOWLOG=1 the tests show what the bot writes into its log.
func TestMain(m *testing.M) {
	routine.ResultsAtOnce = true
	if os.Getenv("SHOWLOG") != "" {
		logbook.AddOutput(os.Stderr)
	}
	os.Exit(m.Run())
}

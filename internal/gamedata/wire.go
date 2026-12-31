package gamedata

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"

	"github.com/lukleh/TwistedBot/twistedbot/data"
)

// BedRule says what happens to who uses a bed.
type BedRule struct {
	CanSleep    string `json:"can_sleep"`     // always, when_dark or never
	CanSetSpawn string `json:"can_set_spawn"` // the same
	Explodes    bool   `json:"explodes"`
	BreaksAfter bool   `json:"breaks_after"` // it is gone when one gets up
}

// DimensionRules are those that the server does not send. A pack of data can change them in single biomes.
type DimensionRules struct {
	Bed          BedRule `json:"bed"`
	StrawBed     BedRule `json:"straw_bed"`
	AnchorWorks  bool    `json:"anchor_works"` // the respawn anchor; elsewhere it explodes
	CanStartRaid bool    `json:"can_start_raid"`
}

var wire = loadWire()

var (
	Sounds        = wire.Sounds        // by the number on the wire
	BlockEntities = wire.BlockEntities // kinds of blocks that have data
	dimensions    = wire.Dimensions
)

type wireFile struct {
	Sounds        []string                  `json:"sounds"`
	BlockEntities []string                  `json:"block_entities"`
	Dimensions    map[string]DimensionRules `json:"dimensions"`
}

// RulesOf the kind of dimension. One that is not of the game itself is taken for the overworld, as the server does.
func RulesOf(dimensionType string) DimensionRules {
	if rules, ok := dimensions[dimensionType]; ok {
		return rules
	}
	return dimensions["overworld"]
}

func loadWire() (f wireFile) {
	packed, err := gzip.NewReader(bytes.NewReader(data.Wire))
	if err == nil {
		err = json.NewDecoder(packed).Decode(&f)
	}
	if err != nil {
		panic(fmt.Sprintf("the names of the game in the program are broken: %v", err))
	}
	return f
}

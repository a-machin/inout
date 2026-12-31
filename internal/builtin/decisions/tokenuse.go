package decisions

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/spend"
)

// How much InOut may spend by itself, "low" or "high". InOut says so in
// initialize and each time it changes. One from before the setting says
// nothing, which is high. On low no model checks a decision (check.SetLow),
// and the hooks add less to a session and never send it back for another turn.

// tokenUse is what InOut said, as initialize and tokenUse/changed carry it.
type tokenUse struct {
	TokenUse string `json:"tokenUse"`
}

func (u tokenUse) low() bool { return u.TokenUse == "low" }

func tokenUsePath(data string) string { return filepath.Join(data, "token-use.json") }

// keepTokenUse keeps what InOut said for the hooks, which run on their own and
// can't ask serve.
func keepTokenUse(data string, u tokenUse) {
	if data == "" {
		return
	}
	var err error
	if u.low() {
		err = writeJSON(tokenUsePath(data), u)
	} else if err = os.Remove(tokenUsePath(data)); os.IsNotExist(err) {
		err = nil
	}
	if err != nil {
		log.Printf("token use: %v", err)
	}
}

// gateOf is InOut's token setting as serve last heard it, for the hooks.
func gateOf(data string) *spend.Gate {
	if lowTokenUse(data) {
		return spend.New(spend.Low)
	}
	return spend.New(spend.High)
}

// lowTokenUse is whether InOut's token use was low when serve last heard.
func lowTokenUse(data string) bool {
	if data == "" {
		return false
	}
	b, err := store.ReadFile(tokenUsePath(data))
	var u tokenUse
	return err == nil && json.Unmarshal(b, &u) == nil && u.low()
}

// Package harness defines shared KIKO runtime semantics for tool adapters.
package harness

import (
	_ "embed"
	"encoding/json"
	"slices"
)

//go:embed tool-boundary.json
var spec []byte

type rule struct {
	Exclusive  []string `json:"exclusive"`
	ClosesTurn []string `json:"closes_turn"`
}

var rules = func() map[string]rule {
	var out map[string]rule
	if err := json.Unmarshal(spec, &out); err != nil {
		panic(err)
	}
	return out
}()

// ClosesTurn classifies tools whose accepted receipt ends the source turn.
func ClosesTurn(mode, name string) bool {
	return slices.Contains(rules[mode].ClosesTurn, name)
}

// Package toolrecovery describes model-facing recovery advice. A hint neither
// invokes a tool nor grants authorization to do so.
package toolrecovery

type Hint struct {
	Action       string            `json:"action"`
	Outcome      string            `json:"outcome,omitempty"`
	Tool         string            `json:"tool,omitempty"`
	Arguments    map[string]string `json:"arguments,omitempty"`
	Instructions string            `json:"instructions"`
}

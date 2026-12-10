package codexlab

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
)

// BoundaryReceipt is produced only by the authorized Manager MCP route. It is
// not derived from freeform model messages or MCP content returned to a model.
type BoundaryReceipt struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	CardID string `json:"task_id,omitempty"`
}

// TurnGate protects every MCP tool route of a single native turn, including
// Runner and third-party tools with no trusted task-card scope.
type TurnGate struct {
	mu        sync.Mutex
	calls     int
	idle      chan struct{}
	closed    bool
	exclusive bool
	boundary  BoundaryReceipt
	uncertain string
}

type boundaryCall struct {
	kind     string
	receipt  BoundaryReceipt
	rejected bool
}

type boundaryContextKey struct{}

func boundaryKind(server, tool string) string {
	if server != "kiko_card_boundary" {
		return ""
	}
	switch tool {
	case "task_card_confirmation_request":
		return "human"
	case "task_card_handoff":
		return "handoff"
	}
	return ""
}

// The Manager receipt supplies the card affected by the accepted operation.
// A model-provided target is only a selector for Manager authorization; it
// cannot widen access to the original card or unlock an implicit target.
func allowedAfterBoundary(receipt BoundaryReceipt, server, tool string, args json.RawMessage) bool {
	anotherCard := func() bool {
		if !validBoundaryID(receipt.CardID) {
			return false // Older Managers still get the previous policy.
		}
		var target struct {
			ID string `json:"task_id"`
		}
		return json.Unmarshal(args, &target) == nil && validBoundaryID(target.ID) && target.ID != receipt.CardID
	}
	switch server {
	case "task_cards":
		switch tool {
		case "task_card_get", "task_card_list":
			return true
		case "task_card_supplement", "task_card_stop", "task_card_submit_result":
			return anotherCard()
		case "save_artifact_to_task_card":
			return receipt.Kind == "human" || anotherCard()
		}
	case "artifacts":
		return tool == "save_artifact_to_task_card" && (receipt.Kind == "human" || anotherCard())
	case "task_progress":
		return tool == "task_card_update_progress" && (receipt.Kind == "human" || anotherCard())
	case "kiko_card_boundary":
		return tool == "task_card_confirmation_list_candidates" || tool == "task_card_confirmation_replace"
	}
	return false
}

func (g *TurnGate) admit(server, tool string, args json.RawMessage) (*boundaryCall, func(), bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed || g.exclusive || g.uncertain != "" || (g.boundary.ID != "" && !allowedAfterBoundary(g.boundary, server, tool, args)) {
		return nil, nil, false
	}
	kind := boundaryKind(server, tool)
	exclusive := kind != "" || server == "kiko_card_boundary" && tool == "task_card_confirmation_replace"
	var b *boundaryCall
	if exclusive {
		// Never accept a boundary while an unrelated tool might still have
		// side effects. Later calls are held off before dispatch.
		if g.calls != 0 {
			return nil, nil, false
		}
		if kind != "" {
			b = &boundaryCall{kind: kind}
		}
		g.exclusive = true
	}
	if g.calls == 0 {
		g.idle = make(chan struct{})
	}
	g.calls++
	return b, func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if exclusive {
			g.exclusive = false
		}
		if b != nil {
			if b.receipt.ID != "" {
				g.boundary = b.receipt
			} else if !b.rejected {
				g.uncertain = b.kind
			}
		}
		g.calls--
		if g.calls == 0 {
			close(g.idle)
		}
	}, true
}

// Seal revokes admission before Engine fences a task. No subsequent call can
// race into the old execution window during durable state transition.
func (g *TurnGate) Seal(ctx context.Context) (BoundaryReceipt, string, error) {
	g.mu.Lock()
	g.closed = true
	if g.calls == 0 {
		defer g.mu.Unlock()
		return g.boundary, g.uncertain, nil
	}
	idle := g.idle
	g.mu.Unlock()
	select {
	case <-idle:
		g.mu.Lock()
		defer g.mu.Unlock()
		return g.boundary, g.uncertain, nil
	case <-ctx.Done():
		return BoundaryReceipt{}, "", ctx.Err()
	}
}

func validBoundaryID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, ch := range s {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if ch != '-' {
				return false
			}
		} else if !strings.ContainsRune("0123456789abcdef", ch) {
			return false
		}
	}
	return true
}

// consumeBoundary reads metadata only from a boundary call sent to the
// pinned internal server. Keep the receipt out of the MCP result sent to CX.
func consumeBoundary(res *http.Response) error {
	b, _ := res.Request.Context().Value(boundaryContextKey{}).(*boundaryCall)
	if b == nil {
		return nil
	}
	if res.StatusCode == http.StatusUnauthorized {
		b.rejected = true // Authentication is checked before SDK tool dispatch.
		return nil
	}
	defer res.Body.Close() //nolint:errcheck // The full JSON response is buffered.
	raw, err := io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
	if err != nil || len(raw) > 1<<20 || !strings.HasPrefix(res.Header.Get("Content-Type"), "application/json") {
		return errors.New("boundary receipt unavailable")
	}
	var envelope map[string]json.RawMessage
	if json.Unmarshal(raw, &envelope) != nil {
		return errors.New("boundary receipt unavailable")
	}
	var result map[string]json.RawMessage
	if json.Unmarshal(envelope["result"], &result) == nil && result != nil {
		var meta map[string]json.RawMessage
		if json.Unmarshal(result["_meta"], &meta) == nil && meta != nil {
			var receipt BoundaryReceipt
			if json.Unmarshal(meta["kiko_boundary"], &receipt) == nil && receipt.Kind == b.kind && validBoundaryID(receipt.ID) &&
				res.StatusCode == http.StatusOK {
				b.receipt = receipt
			}
			var rejected bool
			if json.Unmarshal(meta["kiko_boundary_rejected"], &rejected) == nil && rejected {
				b.rejected = true
			}
			delete(meta, "kiko_boundary")
			delete(meta, "kiko_boundary_rejected")
			if len(meta) == 0 {
				delete(result, "_meta")
			} else {
				result["_meta"], _ = json.Marshal(meta) // Values have already been validated as JSON.
			}
			envelope["result"], _ = json.Marshal(result)
			raw, _ = json.Marshal(envelope)
		}
	}
	res.Body = io.NopCloser(bytes.NewReader(raw))
	res.ContentLength = int64(len(raw))
	res.Header.Del("Content-Length") // Re-encoded after removing private metadata.
	return nil
}

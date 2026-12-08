package pi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestNativeTerminalReceiptPreservesQueuedSteering(t *testing.T) {
	for _, drain := range []bool{true, false} {
		t.Run(fmt.Sprintf("queue_drained_before_receipt_%t", drain), func(t *testing.T) {
			testNativeTerminalSteer(t, drain)
		})
	}
}

func testNativeTerminalSteer(t *testing.T, drain bool) {
	entered, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	var modelRequests, boundaryRequests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/human" {
			boundaryRequests.Add(1)
			var req struct{ Operation string }
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Operation != "request" {
				t.Errorf("unexpected terminal operation %q: %v", req.Operation, err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			close(entered)
			select {
			case <-release:
				_, _ = fmt.Fprint(w, `{"id":"fixture-human-receipt","state":"preparing"}`)
			case <-r.Context().Done():
			}
			return
		}
		if modelRequests.Add(1) != 1 {
			t.Error("native terminal action allowed another model request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		args := fixtureJSON(t, map[string]any{
			"task_id": "55d4f7d3-dc0a-4c66-9682-30d2445caef0", "candidateId": "fixture", "rules_version": "1",
			"type": "approval", "goal": "confirm", "background": "test", "knownFacts": []any{},
			"proposedAction": "continue", "impactScope": "test", "ifNotConfirmed": "wait",
		})
		delta := map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{
			"index": 0, "id": "terminal", "type": "function", "function": map[string]any{"name": "task_card_confirmation_request", "arguments": string(args)},
		}}}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, d := range []map[string]any{delta, {}} {
			var finish any
			if len(d) == 0 {
				finish = "tool_calls"
			}
			data := fixtureJSON(t, map[string]any{"id": "fixture", "object": "chat.completion.chunk", "choices": []any{
				map[string]any{"index": 0, "delta": d, "finish_reason": finish},
			}})
			_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
		}
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()
	defer releaseOnce.Do(func() { close(release) })
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cfg := upstreamConfig(t, server.URL+"/v1")
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	cfg.HumanToolsExtension = filepath.Join(root, "extensions/human-tools.mjs")
	cfg.HumanTools = HumanToolsConfig{Mode: "chat", Input: "fixture-input", CardConfirmationToken: "fixture", CardConfirmationURL: server.URL + "/human"}
	if err = cfg.PrepareHumanTools(); err != nil {
		t.Fatal(err)
	}
	client, err := Start(ctx, cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	done := make(chan error, 1)
	sawReceipt, followedReceipt := false, false
	go func() {
		_, e := client.Prompt(ctx, "start", nil, func(u Update) {
			if u["type"] == "tool_execution_end" && u["toolName"] == "task_card_confirmation_request" {
				out, _ := u["result"].(map[string]any)
				details, _ := out["details"].(map[string]any)
				sawReceipt = details["human_request_id"] == "fixture-human-receipt"
			}
			if m, ok := u["message"].(map[string]any); ok && u["type"] == "message_end" && m["role"] == "user" && sawReceipt {
				followedReceipt = true
			}
		})
		done <- e
	}()
	select {
	case <-entered:
	case e := <-done:
		t.Fatalf("terminal request not entered: %v", e)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if disposition, e := client.Steer(ctx, "next user message"); disposition != "queued" || e != nil {
		t.Fatalf("steer during terminal operation: %s %v", disposition, e)
	}
	if drain {
		pending, e := client.TakeQueue(ctx)
		if e != nil || len(pending) != 1 || pending[0] != "next user message" {
			t.Fatalf("terminal start must let Engine return pending steer before receipt: %q %v", pending, e)
		}
	}
	releaseOnce.Do(func() { close(release) })
	err = <-done
	if drain {
		if err != nil && !errors.Is(err, ErrToolBatchSettled) {
			t.Fatal(err)
		}
		if !sawReceipt || followedReceipt {
			t.Fatalf("drained input leaked into native turn: receipt=%v late=%v", sawReceipt, followedReceipt)
		}
	} else if !errors.Is(err, ErrPromptAborted) || !sawReceipt || !followedReceipt {
		t.Fatalf("late dispatch must expose receipt then user event without inference: %v receipt=%v late=%v", err, sawReceipt, followedReceipt)
	}
	if boundaryRequests.Load() != 1 || modelRequests.Load() != 1 {
		t.Fatalf("got %d boundary calls and %d model calls", boundaryRequests.Load(), modelRequests.Load())
	}
}

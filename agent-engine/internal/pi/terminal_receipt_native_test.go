package pi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestNativeCardReceiptAllowsFinalAnswerAndPreservesSteering(t *testing.T) {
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
				_, _ = fmt.Fprint(w, `{"id":"fixture-human-receipt","state":"preparing","question":{"task_id":"55d4f7d3-dc0a-4c66-9682-30d2445caef0"}}`)
			case <-r.Context().Done():
			}
			return
		}
		request := modelRequests.Add(1)
		if request == 2 {
			var body any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			encoded, _ := json.Marshal(body)
			sawContinuation := strings.Contains(string(encoded), "next user message")
			if sawContinuation == drain {
				t.Errorf("steering reached provider=%t after drain=%t", sawContinuation, drain)
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprintln(w, `data: {"id":"fixture","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"已发起确认"},"finish_reason":null}]}`)
			_, _ = fmt.Fprintln(w)
			_, _ = fmt.Fprintln(w, `data: {"id":"fixture","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`)
			_, _ = fmt.Fprintln(w)
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		if request != 1 {
			t.Error("card action unexpectedly repeated")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		args := fixtureJSON(t, map[string]any{
			"task_id": "55d4f7d3-dc0a-4c66-9682-30d2445caef0", "candidate_id": "fixture", "rules_version": "1",
			"type": "approval", "goal": "confirm", "background": "test", "known_facts": []any{},
			"proposed_action": "continue", "impact_scope": "test", "if_not_confirmed": "wait",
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
	if err != nil || !sawReceipt || followedReceipt == drain {
		t.Fatalf("receipt or natural reply lost: %v receipt=%v followup=%v drain=%v", err, sawReceipt, followedReceipt, drain)
	}
	if boundaryRequests.Load() != 1 || modelRequests.Load() != 2 {
		t.Fatalf("got %d boundary calls and %d model calls", boundaryRequests.Load(), modelRequests.Load())
	}
}

func TestNativeCancelReturnsQueuedSteeringEvidence(t *testing.T) {
	entered := make(chan struct{}, 1)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		select {
		case entered <- struct{}{}:
		default:
		}
		<-r.Context().Done()
	}))
	defer provider.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	client, err := Start(ctx, upstreamConfig(t, provider.URL+"/v1"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	promptCtx, stop := context.WithCancel(ctx)
	defer stop()
	type completed struct {
		err     error
		removed []string
	}
	done := make(chan completed, 1)
	go func() {
		var removed []string
		_, err := client.Prompt(promptCtx, "initial", nil, func(u Update) {
			if u["type"] == QueueRemovalUpdate {
				removed, _ = u["steering"].([]string)
			}
		})
		done <- completed{err, removed}
	}()
	select {
	case <-entered:
	case result := <-done:
		t.Fatalf("turn never reached provider: %v", result.err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	ack, err := client.Steer(ctx, "next message")
	if err != nil || ack != "queued" {
		t.Fatalf("steer: %s %v", ack, err)
	}
	stop()
	select {
	case got := <-done:
		if !errors.Is(got.err, context.Canceled) || len(got.removed) != 1 || got.removed[0] != "next message" {
			t.Fatalf("expected cancellation and confirmed unconsumed input, got %v %v", got.err, got.removed)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

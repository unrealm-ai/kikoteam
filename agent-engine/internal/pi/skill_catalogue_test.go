package pi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/harness"
)

func TestNativePiSkillCatalogueAcrossColdAndWarmTurns(t *testing.T) {
	var mu sync.Mutex
	var systemPrompts []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Messages []struct {
				Role    string
				Content any
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var system []string
		for _, message := range request.Messages {
			if message.Role == "system" {
				value, ok := message.Content.(string)
				if !ok {
					t.Errorf("unexpected system message format: %T", message.Content)
				}
				system = append(system, value)
			}
		}
		mu.Lock()
		systemPrompts = append(systemPrompts, strings.Join(system, "\n"))
		mu.Unlock()
		writeAssistantFixtureResponse(t, w, map[string]any{"role": "assistant", "content": "done"}, "stop")
	}))
	defer server.Close()

	cfg := upstreamConfig(t, server.URL+"/v1")
	root := t.TempDir()
	for _, skill := range []struct{ name, metadata string }{
		{"visible", "description: 'Visible & <verified>'"},
		{"explicit", "description: 'Explicit-only fixture'\ndisable-model-invocation: true"},
	} {
		dir := filepath.Join(root, skill.name)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "SKILL.md")
		content := "---\nname: " + skill.name + "\n" + skill.metadata + "\n---\nSKILL_BODY_NOT_INJECTED\n"
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		cfg.Skills = append(cfg.Skills, path)
	}

	var err error
	cfg.SkillCatalogue, err = harness.SkillCatalogue(cfg.Skills)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	for _, chat := range []bool{true, false} {
		isolated := upstreamConfig(t, server.URL+"/v1")
		cfg.RuntimeDirectory, cfg.Directory = isolated.RuntimeDirectory, isolated.Directory
		cfg.Chat = chat
		client, err := StartObserved(ctx, cfg, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, input := range []string{"cold", "warm"} {
			if _, err := client.Prompt(ctx, input, nil, func(Update) {}); err != nil {
				_ = client.Close()
				t.Fatal(err)
			}
		}
		if err := client.Close(); err != nil {
			t.Fatal(err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(systemPrompts) != 4 {
		t.Fatalf("got %d model requests, want 4", len(systemPrompts))
	}
	for i, prompt := range systemPrompts {
		if strings.Contains(prompt, "<cwd>") != (i >= 2) || strings.Count(prompt, "<available_skills>") != 1 ||
			!strings.Contains(prompt, "<name>visible</name>") ||
			!strings.Contains(prompt, "<description>Visible &amp; &lt;verified&gt;</description>") ||
			!strings.Contains(prompt, "用 Runner 的 read 工具读取 Skill 文档") || !strings.Contains(prompt, "用 Runner 的 bash_start 工具") ||
			strings.Contains(prompt, "<name>explicit</name>") ||
			strings.Contains(prompt, "SKILL_BODY_NOT_INJECTED") {
			t.Errorf("request %d received the wrong Skill catalogue: %q", i+1, prompt)
		}
	}
	if systemPrompts[0] != systemPrompts[1] || systemPrompts[2] != systemPrompts[3] {
		t.Error("warm turn changed the rendered system prompt")
	}
}

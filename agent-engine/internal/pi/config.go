// Package pi runs the unmodified upstream Pi CLI through native RPC.
package pi

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/unrealm-ai/kikoteam/contracts/prompts"
)

const (
	modelContextWindow  = 200_000
	chatMaxOutputTokens = 32 * 1024
	taskMaxOutputTokens = 64 * 1024
)

type Model struct {
	Vision   bool   `json:"supports_images,omitempty"`
	Protocol string `json:"protocol"`
	BaseURL  string `json:"base_url"`
	ID       string `json:"model_id"`
	Key      string `json:"-"`
}

type Config struct {
	Lifetime              *os.File `json:"-"`
	HumanToolsExtension   string
	HumanTools            HumanToolsConfig `json:"-"`
	WorkMCPRole           string           `json:",omitempty"`
	Directory             string
	RuntimeDirectory      string
	PiCommand             string
	Launcher              string
	Instruction           string
	Model                 Model
	MCP                   map[string]any
	Chat                  bool
	PlanOnly              bool
	Skills                []string
	SkillCatalogue        string
	PolicyExtension       string
	Policy                any
	TurnCapabilityPlugins any                          `json:"-"`
	Environment           map[string]string            `json:"-"`
	RelayServers          map[string]RelayServer       `json:",omitempty"`
	RelayHeaders          map[string]map[string]string `json:"-"`
	ChatPromptManaged     bool                         `json:",omitempty"`
	ChatMCP               map[string]ChatMCPServer     `json:"-"`
}

type RelayServer struct {
	Tools        []MCPDefinition   `json:"tools,omitempty"`
	Revision     string            `json:"revision,omitempty"`
	Timeout      int               `json:"timeout,omitempty"`
	URL          string            `json:"url"`
	ToolExposure map[string]string `json:"toolExposure"`
}

func (c Config) maxOutputTokens() int {
	if c.Chat {
		return chatMaxOutputTokens
	}
	return taskMaxOutputTokens
}

func (c Config) systemPromptPath() string {
	return filepath.Join(c.RuntimeDirectory, "agent", "system-prompt.md")
}

func (c Config) validPlanTools() bool {
	return len(c.MCP) == 0 && len(c.ChatMCP) == 0 && len(c.RelayServers) == 0 && len(c.RelayHeaders) == 0 && len(c.Skills) == 0 && c.SkillCatalogue == "" &&
		len(c.Environment) == 0 && c.PolicyExtension == "" && c.TurnCapabilityPlugins == nil && c.WorkMCPRole == "" && c.HumanTools.validForPlan(c.HumanToolsExtension != "")
}

func checkChatCompactionAssets(engineRoot, extension string) error {
	for _, path := range []string{extension, filepath.Join(engineRoot, "node_modules/pi-async-compaction/src/index.ts")} {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("pi chat compaction extension missing: run npm ci in agent-engine")
		}
	}
	return nil
}

func (c Config) prepare() ([]string, error) {
	if c.PlanOnly && !c.validPlanTools() {
		return nil, errors.New("plan-only Pi configuration can only expose local human confirmation tools")
	}
	if !filepath.IsAbs(c.Directory) || !filepath.IsAbs(c.RuntimeDirectory) {
		return nil, errors.New("pi state and work directory must be absolute")
	}
	api, ok := map[string]string{"chat_completions": "openai-completions", "openai_responses": "openai-responses", "anthropic_messages": "anthropic-messages"}[c.Model.Protocol]
	if !ok || c.Model.ID == "" || c.Model.BaseURL == "" {
		return nil, errors.New("unsupported model configuration")
	}
	chatCompaction := c.Chat && !c.PlanOnly
	engineRoot := filepath.Dir(filepath.Dir(c.Launcher))
	compactionExtension := filepath.Join(engineRoot, "extensions/chat-compaction.mjs")
	if chatCompaction {
		if err := checkChatCompactionAssets(engineRoot, compactionExtension); err != nil {
			return nil, err
		}
	}
	agent := filepath.Join(c.RuntimeDirectory, "agent")
	for _, dir := range []string{agent, filepath.Join(c.RuntimeDirectory, "home"), filepath.Join(c.RuntimeDirectory, "work")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
	}
	settings := map[string]any{"defaultProvider": "platform", "defaultModel": c.Model.ID, "defaultTools": []string{}, "quietStartup": true, "defaultProjectTrust": "never", "enableSkillCommands": len(c.Skills) > 0, "packages": []string{}, "cacheWarming": "off"}
	if c.Chat {
		settings["compaction"] = map[string]any{"enabled": chatCompaction}
		settings["defaultThinkingLevel"] = "off"
	}
	inputTypes := []string{"text"}
	if c.Model.Vision {
		inputTypes = append(inputTypes, "image")
	}
	provider := map[string]any{"baseUrl": nativeBaseURL(c.Model), "api": api, "apiKey": "$KIKO_MODEL_KEY", "models": []any{map[string]any{"id": c.Model.ID, "name": c.Model.ID, "reasoning": false, "input": inputTypes, "contextWindow": modelContextWindow, "maxTokens": c.maxOutputTokens(), "cost": map[string]int{"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0}}}}
	for name, value := range map[string]any{"settings.json": settings, "models.json": map[string]any{"providers": map[string]any{"platform": provider}}, "mcp.json": map[string]any{"mcpServers": c.MCP, "autoEnableCodemode": false}} {
		data, err := json.MarshalIndent(value, "", "  ")
		if err != nil {
			return nil, err
		}
		if err = os.WriteFile(filepath.Join(agent, name), data, 0600); err != nil {
			return nil, err
		}
	}
	if err := os.WriteFile(c.systemPromptPath(), []byte(c.systemPrompt()), 0600); err != nil {
		return nil, err
	}
	for _, path := range c.Skills {
		if !filepath.IsAbs(path) || strings.ContainsAny(path, "\r\n\x00") {
			return nil, errors.New("invalid explicit Skill path")
		}
	}
	if err := os.WriteFile(filepath.Join(agent, "skills.list"), []byte(strings.Join(c.Skills, "\n")+"\n"), 0600); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(agent, "skill-catalogue.txt"), []byte(c.SkillCatalogue), 0600); err != nil {
		return nil, err
	}
	policy, err := json.Marshal(c.Policy)
	if err != nil {
		return nil, err
	}
	if err = os.WriteFile(filepath.Join(agent, "capability-policy.json"), policy, 0600); err != nil {
		return nil, err
	}
	env := []string{"TMPDIR=" + c.RuntimeDirectory, "HOME=" + filepath.Join(c.RuntimeDirectory, "home"), "PI_CODING_AGENT_DIR=" + agent, "PI_CODING_AGENT_SESSION_DIR=" + filepath.Join(c.Directory, "sessions"), "PI_OFFLINE=1", "PI_SKIP_VERSION_CHECK=1", "KIKO_PI_BINARY=" + c.PiCommand, "KIKO_MODEL_KEY=" + c.Model.Key}
	env = append(env, "KIKO_SKILL_PATHS_FILE="+filepath.Join(agent, "skills.list"), "KIKO_SKILL_CATALOGUE_FILE="+filepath.Join(agent, "skill-catalogue.txt"), "KIKO_CAPABILITY_POLICY="+filepath.Join(agent, "capability-policy.json"), "KIKO_POLICY_EXTENSION="+c.PolicyExtension)
	if c.Chat || c.SkillCatalogue != "" {
		env = append(env, "KIKO_CHAT_CONTEXT_EXTENSION="+filepath.Join(engineRoot, "extensions/chat-context.mjs"))
	}
	if c.Chat {
		env = append(env, "KIKO_CONTEXT_HIDE_CWD=1")
	}
	if chatCompaction {
		env = append(env, "KIKO_CHAT_COMPACTION_EXTENSION="+compactionExtension)
	}
	if c.PlanOnly {
		env = append(env, "KIKO_PLAN_ONLY=1")
	}
	if c.HumanToolsExtension != "" {
		env = append(env, "KIKO_HUMAN_TOOLS_EXTENSION="+c.HumanToolsExtension, "KIKO_HUMAN_TOOLS_CONFIG="+c.humanToolsPath())
	}
	for key, value := range c.Environment {
		if !strings.HasPrefix(key, "KIKO_PLUGIN_") || strings.ContainsAny(key, "=\r\n\x00") {
			return nil, errors.New("invalid plugin environment key")
		}
		env = append(env, key+"="+value)
	}
	for _, k := range []string{"PATH", "LANG", "TZ", "SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_EXTRA_CA_CERTS", "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env, nil
}

// Manager owns the full chat policy after negotiation. Task and older chat
// backends still rely on the original Pi input-source guidance.
func (c Config) systemPrompt() string {
	if c.Chat && c.ChatPromptManaged {
		return c.Instruction
	}
	return c.Instruction + "\n\n" + inputContextInstruction
}

// This policy is application-owned; message labels and text never grant rights.
var inputContextInstruction = prompts.Text("session/input-source")

// Pi's native Anthropic SDK adds /v1/messages, whereas Platform accepts a
// supplier base with or without the trailing /v1, matching its probe endpoint.
func nativeBaseURL(m Model) string {
	if m.Protocol == "anthropic_messages" {
		u, err := url.Parse(m.BaseURL)
		if err != nil {
			return m.BaseURL
		}
		u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), "/v1")
		if u.RawPath != "" {
			u.RawPath = strings.TrimSuffix(strings.TrimRight(u.RawPath, "/"), "/v1")
		}
		return u.String()
	}
	return m.BaseURL
}

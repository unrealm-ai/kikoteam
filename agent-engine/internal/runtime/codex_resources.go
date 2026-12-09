package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/codexlab"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/harness"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
	"github.com/unrealm-ai/kikoteam/contracts/mcp"
	"github.com/unrealm-ai/kikoteam/contracts/prompts"
)

const codexSkillServer = "kiko_skills"
const codexSkillTool = "skill_read"
const maxSkillText = 64 << 10

type codexSkillGrant struct {
	skill                  integration.Skill
	published, runnerAlias string
}

type codexSkillSummary struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func projectCodexResources(root, backend string, work repository.Work, turn repository.Turn, cfg integration.HarnessConfig, servers map[string]codexlab.MCPServer) (string, error) {
	if !cfg.EmployeeResourcesAllowed() || cfg.ReportOnly || cfg.ConfirmationOnly || turn.Input.CorrectionOnly || cfg.WorkRole == "assignee" || cfg.WorkRole == "review" {
		return "", nil
	}
	if !configurationOwnerMatches(work, cfg) {
		return "", errors.New("execution resource owner mismatch")
	}
	for name, server := range codexPluginRoutes(backend, cfg.Resources.Plugins) {
		servers[name] = server
	}

	if len(cfg.Resources.Skills) == 0 || cfg.CapabilityToken == "" || !uuidPattern.MatchString(work.SessionID) {
		return "", nil
	}
	session, err := sessionNodePath("context", work.SessionID)
	if err != nil {
		return "", err
	}
	grants := map[string]codexSkillGrant{}
	var catalogue []codexSkillSummary
	for _, selected := range cfg.Resources.Skills {
		target, err := skillTarget(root, work.WorkspaceID, selected)
		if errors.Is(err, os.ErrNotExist) {
			continue // Same unavailable handling as the Pi-mounted resource.
		}
		if err != nil {
			return "", err
		}
		alias := filepath.Join(session, "skills", selected.Name)
		// The Runner path is the existing KIKO Session alias, not the
		// App Server working directory or the published storage path.
		if actual, err := os.Readlink(alias); err != nil || actual != target {
			continue
		}
		if _, exists := grants[selected.Name]; exists {
			return "", errors.New("duplicate Skill name")
		}
		grants[selected.Name] = codexSkillGrant{skill: selected, published: target, runnerAlias: alias}
		description, err := harness.CodexSkillDescription(filepath.Join(target, "SKILL.md"))
		if err != nil {
			return "", err
		}
		if description != "" {
			catalogue = append(catalogue, codexSkillSummary{Name: selected.Name, Description: description})
		}
	}
	if len(grants) == 0 {
		return "", nil
	}
	spec, err := mcp.Load(codexSkillTool, false)
	if err != nil {
		return "", err
	}
	allowed := codexSkillAuthorizer(backend, work.SessionID, cfg.CapabilityToken)
	servers[codexSkillServer] = codexlab.MCPServer{Tools: []string{spec.Name}, RequiredTool: spec.Name, LocalHandler: codexSkillMCP(grants, spec, allowed)}
	if len(catalogue) == 0 {
		return "", nil
	}
	slices.SortFunc(catalogue, func(a, b codexSkillSummary) int { return strings.Compare(a.Name, b.Name) })
	data, err := json.Marshal(catalogue)
	if err != nil {
		return "", err
	}
	return prompts.Fill("turn/codex-skill-catalogue", map[string]string{"skills_json": string(data)}), nil
}

// Only Backend-signed account relays are eligible. In particular a direct URL,
// a user's auth header, and "plugin"-looking server names do not grant access.
func codexPluginRoutes(backend string, plugins []integration.Plugin) map[string]codexlab.MCPServer {
	base, err := url.Parse(backend)
	result := map[string]codexlab.MCPServer{}
	if err != nil || base.Scheme != "http" || base.Host == "" || base.User != nil || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" || (base.Path != "" && base.Path != "/") {
		return result
	}
	counts := map[string]int{}
	for _, plugin := range plugins {
		counts[plugin.PluginID]++
	}
	for _, plugin := range plugins {
		if !uuidPattern.MatchString(plugin.AccountID) || !uuidPattern.MatchString(plugin.PluginID) || plugin.Endpoint != "/mcp/plugin-connections/"+plugin.AccountID {
			continue
		}
		token, signed := strings.CutPrefix(plugin.Headers["Authorization"], "Bearer ")
		if !signed || token == "" || strings.ContainsAny(token, " \r\n\t") {
			continue
		}
		tools := map[string]bool{}
		for _, tool := range plugin.Tools {
			if name := tool.Name; len(name) > 0 && len(name) <= 200 && strings.TrimSpace(name) == name {
				tools[name] = true
			}
		}
		if len(tools) == 0 {
			continue
		}
		id := plugin.PluginID
		if counts[id] > 1 {
			id = plugin.AccountID
		}
		target := base.JoinPath(plugin.Endpoint)
		names := slices.Sorted(maps.Keys(tools))
		result["plugin_"+id] = codexlab.MCPServer{
			URL: target.String(), Headers: map[string]string{"Authorization": "Bearer " + token},
			Tools: names, AwaitTool: names[0],
		}
	}
	return result
}

var codexSkillHTTP = &http.Client{
	Transport:     &http.Transport{DialContext: (&net.Dialer{Timeout: 4 * time.Second}).DialContext, IdleConnTimeout: 30 * time.Second},
	Timeout:       8 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func codexSkillAuthorizer(backend, session, token string) func(context.Context, integration.Skill) bool {
	return func(ctx context.Context, skill integration.Skill) bool {
		data, err := json.Marshal(map[string]string{"phase": "skill_check", "skill_id": skill.SkillID, "version_id": skill.VersionID})
		if err != nil {
			return false
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(backend, "/")+"/api/internal/v1/sessions/"+session+"/capability-calls", bytes.NewReader(data))
		if err != nil {
			return false
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res, err := codexSkillHTTP.Do(req)
		if err != nil {
			return false
		}
		defer func() { _ = res.Body.Close() }() //nolint:errcheck // Authorization has no response-side writes.
		var answer struct{ Allowed bool }
		return res.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(res.Body, 2048)).Decode(&answer) == nil && answer.Allowed
	}
}

type codexSkillRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  struct {
		Name      string          `json:"name"`
		Protocol  string          `json:"protocolVersion"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"params"`
}

func codexSkillMCP(grants map[string]codexSkillGrant, spec mcp.Definition, authorize func(context.Context, integration.Skill) bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var request codexSkillRequest
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
		if err != nil || json.Unmarshal(raw, &request) != nil || request.JSONRPC != "2.0" || len(request.ID) > 128 {
			http.Error(w, "invalid MCP request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		send := func(result any) {
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result})
		}
		fail := func(code int, message string) {
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "error": map[string]any{"code": code, "message": message}})
		}
		switch request.Method {
		case "initialize":
			version := request.Params.Protocol
			switch version {
			case "2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25":
			default:
				version = "2025-03-26"
			}
			send(map[string]any{"protocolVersion": version, "serverInfo": map[string]string{"name": "kiko-skills", "version": "1"}, "capabilities": map[string]any{"tools": map[string]any{}}})
		case "notifications/initialized", "notifications/cancelled":
			w.WriteHeader(http.StatusAccepted)
		case "ping":
			send(map[string]any{})
		case "tools/list":
			send(map[string]any{"tools": []map[string]any{{"name": spec.Name, "description": spec.Description, "inputSchema": spec.InputSchema}}})
		case "tools/call":
			var args struct {
				Skill string `json:"skill"`
				Path  string `json:"path"`
			}
			dec := json.NewDecoder(bytes.NewReader(request.Params.Arguments))
			dec.DisallowUnknownFields()
			if len(request.ID) == 0 || request.Params.Name != spec.Name || dec.Decode(&args) != nil || !skillName.MatchString(args.Skill) || len(args.Skill) > 64 {
				fail(-32602, "Invalid Skill selector")
				return
			}
			if args.Path == "" {
				args.Path = "SKILL.md"
			}
			grant, ok := grants[args.Skill]
			if !ok || !validSkillRelativePath(args.Path) || !authorize(r.Context(), grant.skill) {
				send(skillReadError("当前轮未获准读取该技能或文件。"))
				return
			}
			answer, err := readCodexSkill(grant, args.Path)
			if err != nil {
				send(skillReadError("获准技能中的文件不可用。"))
				return
			}
			content, err := json.Marshal(answer)
			if err != nil {
				fail(-32603, "Unable to encode Skill response")
				return
			}
			send(map[string]any{"content": []map[string]string{{"type": "text", "text": string(content)}}})
		default:
			fail(-32601, "Unsupported MCP method")
		}
	})
}

func skillReadError(message string) map[string]any {
	return map[string]any{"isError": true, "content": []map[string]string{{"type": "text", "text": message}}}
}

func validSkillRelativePath(rel string) bool {
	return len(rel) <= 512 && rel != "." && fs.ValidPath(rel) && !strings.ContainsAny(rel, "\\:\x00\r\n")
}

func readCodexSkill(grant codexSkillGrant, rel string) (map[string]string, error) {
	target, err := os.Readlink(grant.runnerAlias)
	if err != nil || target != grant.published {
		return nil, errors.New("Skill authorization changed")
	}
	// Files are immutable published assets; reject every internal symlink and
	// bound actual reads with os.Root in case a directory is replaced.
	root, err := os.OpenRoot(grant.published)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	current := ""
	for part := range strings.SplitSeq(rel, "/") {
		current = path.Join(current, part)
		st, err := root.Lstat(current)
		if err != nil {
			return nil, err
		}
		if (current != rel && !st.IsDir()) || (current == rel && !st.Mode().IsRegular()) {
			return nil, errors.New("not a published regular file")
		}
	}
	f, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxSkillText+1))
	if err != nil {
		return nil, err
	}
	answer := map[string]string{"skill": grant.skill.Name, "file": rel, "runner_path": filepath.Join(grant.runnerAlias, filepath.FromSlash(rel))}
	if len(data) > maxSkillText || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		answer["status"] = "runner_only"
		return answer, nil
	}
	answer["status"] = "ready"
	answer["text"] = string(data)
	return answer, nil
}

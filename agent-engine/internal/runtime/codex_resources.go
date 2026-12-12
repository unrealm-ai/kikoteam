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

	"github.com/unrealm-ai/kikoteam/agent-engine/internal/codexlab"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/harness"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/repository"
)

const codexSkillTool = "read"

type codexSkillGrant struct {
	skill                  integration.Skill
	published, runnerAlias string
}

func (w *Worker) projectCodexResources(work repository.Work, turn repository.Turn, cfg integration.HarnessConfig, servers map[string]codexlab.MCPServer) (string, error) {
	sessionDir, err := w.sessionPath("context", work)
	if err != nil {
		return "", err
	}
	return projectCodexResourcesAt(w.Root, w.Backend.URL, work, turn, cfg, servers, filepath.Join(sessionDir, "skills"))
}

func projectCodexResources(root, backend string, work repository.Work, turn repository.Turn, cfg integration.HarnessConfig, servers map[string]codexlab.MCPServer) (string, error) {
	contextRoot, err := nodeDirectory("context")
	if err != nil {
		return "", err
	}
	return projectCodexResourcesAt(root, backend, work, turn, cfg, servers, filepath.Join(contextRoot, work.SessionID, "skills"))
}

func projectCodexResourcesAt(root, backend string, work repository.Work, turn repository.Turn, cfg integration.HarnessConfig, servers map[string]codexlab.MCPServer, skillDir string) (string, error) {
	if !cfg.EmployeeResourcesAllowed() || cfg.ReportOnly || cfg.ConfirmationOnly || turn.Input.CorrectionOnly || cfg.WorkRole == "assignee" || cfg.WorkRole == "review" {
		return "", nil
	}
	if !configurationOwnerMatches(work, cfg) {
		return "", errors.New("execution resource owner mismatch")
	}
	for name, server := range codexPluginRoutes(backend, cfg.Resources.Plugins) {
		servers[name] = server
	}

	server, haveRunner := servers[runnerMCPServer]
	if !haveRunner || !slices.Contains(server.Tools, codexSkillTool) {
		return "", nil
	}
	contextRoot, err := nodeDirectory("context")
	if err != nil {
		return "", err
	}
	grants := map[string]codexSkillGrant{}
	var files []string
	if cfg.CapabilityToken != "" {
		for _, selected := range cfg.Resources.Skills {
			target, err := skillTarget(root, work.WorkspaceID, selected)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return "", err
			}
			alias := filepath.Join(skillDir, selected.Name)
			if actual, err := os.Readlink(alias); err != nil || actual != target {
				continue
			}
			if _, exists := grants[selected.Name]; exists {
				return "", errors.New("duplicate Skill name")
			}
			grants[selected.Name] = codexSkillGrant{skill: selected, published: target, runnerAlias: alias}
			files = append(files, filepath.Join(alias, "SKILL.md"))
		}
	}
	slices.Sort(files)
	catalogue, err := harness.SkillCatalogue(files)
	if err != nil {
		return "", err
	}
	allowed := codexSkillAuthorizer(backend, work.SessionID, cfg.CapabilityToken)
	server.FilterCall = codexSkillReadGuard(contextRoot, skillDir, grants, allowed)
	servers[runnerMCPServer] = server
	return catalogue, nil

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

// Keep the existing CX per-input Skill authorization in the existing Runner
// read route. Ordinary project reads are passed through unmodified. The
// authorization applies to the session aliases advertised in the catalogue.
func codexSkillReadGuard(contextRoot, skillDir string, grants map[string]codexSkillGrant, authorized func(context.Context, integration.Skill) bool) func(context.Context, string, json.RawMessage) bool {
	return func(ctx context.Context, tool string, payload json.RawMessage) bool {
		if tool != codexSkillTool {
			return true
		}
		var args struct{ Path string }
		if json.Unmarshal(payload, &args) != nil || args.Path == "" {
			return false
		}
		raw := args.Path
		if strings.HasPrefix(raw, "file://") {
			parsed, err := url.Parse(raw)
			if err != nil {
				return false
			}
			raw = parsed.Path
		}
		clean := filepath.Clean(raw)
		inContext := func(p string) bool {
			return p == contextRoot || strings.HasPrefix(p, contextRoot+string(filepath.Separator))
		}
		if !inContext(raw) && !inContext(clean) {
			return true
		}
		prefix := skillDir + string(filepath.Separator)
		if !strings.HasPrefix(raw, prefix) || raw != clean {
			return false
		}
		name, file, ok := strings.Cut(strings.TrimPrefix(raw, prefix), string(filepath.Separator))
		grant, present := grants[name]
		if !ok || !present || file == "." || len(file) > 512 || !fs.ValidPath(file) || strings.ContainsAny(file, "\\:\x00\r\n") {
			return false
		}
		if !authorized(ctx, grant.skill) {
			return false
		}
		if target, err := os.Readlink(grant.runnerAlias); err != nil || target != grant.published {
			return false
		}
		// The published entry point and reference tree are immutable; do not
		// forward an alias that now leads through an internal symlink.
		root, err := os.OpenRoot(grant.published)
		if err != nil {
			return false
		}
		defer root.Close()
		current := ""
		for part := range strings.SplitSeq(file, "/") {
			current = path.Join(current, part)
			st, err := root.Lstat(current)
			if err != nil || current != file && !st.IsDir() || current == file && !st.Mode().IsRegular() {
				return false
			}
		}
		return true
	}
}

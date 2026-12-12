package integration

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

var workGitRef = regexp.MustCompile(`^kiko/[a-zA-Z0-9][a-zA-Z0-9._/-]{0,194}$`)
var githubSHA1 = regexp.MustCompile(`^[0-9a-f]{40}$`)
var errGitHubPushUnknown = errors.New("gitHub push outcome unknown; verify the branch head before retrying")

type githubPushTarget struct {
	githubTarget
	branch string
	commit string
}

type githubRemoteBranch struct {
	Protected *bool `json:"protected"`
	Commit    struct {
		SHA string `json:"sha"`
	} `json:"commit"`
}

func (p *MCPProber) PushGitHubCommit(ctx context.Context, plugin service.RuntimePlugin, in service.GitHubPushInput, bundle io.Reader) (json.RawMessage, error) {
	token, ok := strings.CutPrefix(plugin.Headers["Authorization"], "Bearer ")
	if plugin.PluginID != service.CatalogID("plugin", "github") || plugin.Endpoint != "https://api.githubcopilot.com/mcp/readonly" ||
		!ok || token == "" || !slices.ContainsFunc(plugin.Tools, func(t service.MCPTool) bool { return t.Name == service.GitHubPushCommit }) {
		return githubWriteResponse(nil, "github_write_not_authorized", "This GitHub connection or tool is not authorized.")
	}
	target := githubPushTarget{githubTarget: githubTarget{Owner: in.Owner, Repo: in.Repo}, branch: in.Branch, commit: in.Commit}
	if !target.validTarget() || !validGitHubWorkBranch(target.branch) || !githubSHA1.MatchString(target.commit) {
		return githubWriteResponse(nil, "github_push_invalid_target", "Specify the exact commit and an existing kiko/ work branch in the authorized GitHub repository.")
	}
	ctx, cancel := context.WithTimeout(ctx, 75*time.Second)
	defer cancel()
	client := p.client()
	defer client.CloseIdleConnections()
	return target.push(ctx, client, token, bundle, runGitHubPush)
}

type gitHubPushTransport func(context.Context, string, githubPushTarget, string, string) error

func (t githubPushTarget) push(ctx context.Context, c *http.Client, token string, bundle io.Reader, send gitHubPushTransport) (json.RawMessage, error) {
	current, err := t.allowedRemoteHead(ctx, c, token)
	if err != nil {
		return githubWriteResponse(nil, "github_push_branch_denied", err.Error())
	}
	if current != t.commit {
		dir, err := prepareGitHubBundle(ctx, bundle, t.commit, current)
		if err != nil {
			return githubWriteResponse(nil, "github_bundle_rejected", err.Error())
		}
		defer os.RemoveAll(dir) //nolint:errcheck // The private temporary directory is disposable.
		if err := send(ctx, dir, t, token, current); err != nil {
			return nil, errGitHubPushUnknown
		}
		var verified githubRemoteBranch
		if t.readRemote(ctx, c, token, "/branches/"+url.PathEscape(t.branch), &verified) != nil || verified.Commit.SHA != t.commit {
			return nil, errGitHubPushUnknown
		}
	}
	return githubWriteResponse(map[string]any{"commit_sha": t.commit, "branch": t.branch, "already_present": current == t.commit,
		"url": "https://github.com/" + t.path() + "/commit/" + t.commit}, "", "")
}

func validGitHubWorkBranch(branch string) bool {
	if !workGitRef.MatchString(branch) || strings.Contains(branch, "..") {
		return false
	}
	for _, part := range strings.Split(branch, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

func (t githubPushTarget) allowedRemoteHead(ctx context.Context, c *http.Client, token string) (string, error) {
	var repo struct {
		DefaultBranch string `json:"default_branch"`
	}
	if t.readRemote(ctx, c, token, "", &repo) != nil || repo.DefaultBranch == "" {
		return "", errors.New("cannot verify the repository default branch; no push attempted")
	}
	if strings.EqualFold(repo.DefaultBranch, t.branch) {
		return "", errors.New("direct push to the repository default branch is not allowed")
	}
	ref := url.PathEscape(t.branch)
	var remote githubRemoteBranch
	if t.readRemote(ctx, c, token, "/branches/"+ref, &remote) != nil || remote.Protected == nil || !githubSHA1.MatchString(remote.Commit.SHA) {
		return "", errors.New("cannot verify the existing remote work branch and its protection; no push attempted")
	}
	if *remote.Protected {
		return "", errors.New("direct push to a protected branch is not allowed")
	}
	var rules []json.RawMessage
	if t.readRemote(ctx, c, token, "/rules/branches/"+ref, &rules) != nil || rules == nil {
		return "", errors.New("cannot verify active GitHub branch rules; no push attempted")
	}
	if len(rules) != 0 {
		return "", errors.New("the branch has active GitHub rules; direct push is not allowed")
	}
	return remote.Commit.SHA, nil
}

func (t githubPushTarget) readRemote(ctx context.Context, c *http.Client, token, endpoint string, dest any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/"+t.path()+endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "KikoTeam/1.0")
	res, err := c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close() //nolint:errcheck // Read-only response.
	if res.StatusCode != http.StatusOK || res.Header.Get("Link") != "" {
		return errors.New("gitHub branch evidence unavailable or paginated")
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
	if err != nil || len(data) > 1<<20 {
		return errors.New("gitHub branch response unavailable")
	}
	return json.Unmarshal(data, dest)
}

// Import a bounded, full bundle into a private bare repository. No operation
// reads sandbox Git config/hooks, and none is given upstream credentials.
func prepareGitHubBundle(ctx context.Context, bundle io.Reader, commit, base string) (string, error) {
	root, err := os.MkdirTemp("", "kiko-github-push-")
	if err != nil {
		return "", errors.New("unable to prepare a private Git staging directory")
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(root) //nolint:errcheck // Failed preparation leaves no usable Git staging directory.
		}
	}()
	file := filepath.Join(root, "source.bundle")
	if err := copyGitHubBundle(file, bundle); err != nil {
		return "", err
	}
	if err := gitHubCommand(ctx, root, "file", "", "init", "--bare", "--template=", "--quiet").Run(); err != nil {
		return "", errors.New("git runtime could not initialize the isolated repository")
	}
	if err := gitHubCommand(ctx, root, "file", "", "fetch", "--quiet", "--no-tags", "--no-recurse-submodules", file, "HEAD").Run(); err != nil {
		return "", errors.New("export a full bundle from the current sandbox with git bundle create <file>.bundle HEAD")
	}
	sha, err := gitHubCommand(ctx, root, "file", "", "rev-parse", "--verify", "FETCH_HEAD^{commit}").Output()
	if err != nil || strings.TrimSpace(string(sha)) != commit {
		return "", errors.New("the bundle HEAD does not match the exact requested commit")
	}
	if err := gitHubCommand(ctx, root, "file", "", "merge-base", "--is-ancestor", base, commit).Run(); err != nil {
		return "", errors.New("the local commit is not a fast-forward of this remote work branch. Fetch its latest changes first")
	}
	merges, err := gitHubCommand(ctx, root, "file", "", "rev-list", "--max-count=1", "--merges", base+".."+commit).Output()
	if err != nil || len(merges) != 0 {
		return "", errors.New("only linear Git history can be pushed by this tool")
	}
	ok = true
	return root, nil
}

func copyGitHubBundle(file string, input io.Reader) error {
	out, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errors.New("unable to stage the Git bundle")
	}
	n, err := io.Copy(out, io.LimitReader(input, service.GitHubBundleMaxBytes+1))
	closeErr := out.Close()
	if err != nil || closeErr != nil || n < 1 || n > service.GitHubBundleMaxBytes {
		return errors.New("the Git bundle must be at most 64 MiB")
	}
	return nil
}

// The private guard compares the remote ref Git actually advertises, not
// just the earlier API read. Normal push still enforces fast-forward and
// server-side atomicity; no force option is used.
const githubPrePushGuard = `#!/bin/sh
set -eu
IFS=' ' read -r local_ref local_sha remote_ref remote_sha extra
[ "$local_sha" = "$KIKO_PUSH_COMMIT" ] &&
[ "$remote_ref" = "$KIKO_PUSH_REF" ] &&
[ "$remote_sha" = "$KIKO_PUSH_BASE" ] &&
[ -z "$extra" ] || exit 1
if IFS= read -r extra; then exit 1; fi
`

func runGitHubPush(ctx context.Context, dir string, t githubPushTarget, token, expected string) error {
	remote := "https://github.com/" + t.path() + ".git"
	auth := "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token))
	return pushWithGuard(ctx, dir, "https", remote, t.branch, t.commit, expected, auth)
}

func pushWithGuard(ctx context.Context, dir, protocol, remote, branch, commit, expected, auth string) error {
	hooks := filepath.Join(dir, "kiko-trusted-hooks")
	if err := os.Mkdir(hooks, 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(hooks, "pre-push"), []byte(githubPrePushGuard), 0700); err != nil {
		return err
	}
	ref := "refs/heads/" + branch
	cmd := gitHubCommand(ctx, dir, protocol, auth, "-c", "core.hooksPath="+hooks, "push", "--no-follow-tags", "--", remote, commit+":"+ref)
	cmd.Env = append(cmd.Env, "KIKO_PUSH_COMMIT="+commit, "KIKO_PUSH_REF="+ref, "KIKO_PUSH_BASE="+expected)
	return cmd.Run()
}

func gitHubCommand(ctx context.Context, dir, protocol, auth string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "XDG_CONFIG_HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=" + protocol,
		"GIT_CONFIG_COUNT=5", "GIT_CONFIG_KEY_0=core.hooksPath", "GIT_CONFIG_VALUE_0=/dev/null", "GIT_CONFIG_KEY_1=http.followRedirects", "GIT_CONFIG_VALUE_1=false", "GIT_CONFIG_KEY_2=fetch.fsckObjects", "GIT_CONFIG_VALUE_2=true",
		"GIT_CONFIG_KEY_3=pack.threads", "GIT_CONFIG_VALUE_3=1", "GIT_CONFIG_KEY_4=http.https://github.com/.extraHeader", "GIT_CONFIG_VALUE_4=" + auth}
	return cmd
}

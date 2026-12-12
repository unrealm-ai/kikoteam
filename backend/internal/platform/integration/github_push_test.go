package integration

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitHubPushBranchPolicyFailsClosed(t *testing.T) {
	const current = "1234567890123456789012345678901234567890"
	for _, tc := range []struct {
		name, defaultBranch, branch, rules string
		status                             int
		allowed                            bool
	}{
		{"work branch", "main", `{"protected":false,"commit":{"sha":"` + current + `"}}`, "[]", 200, true},
		{"default branch", "kiko/task", `{"protected":false,"commit":{"sha":"` + current + `"}}`, "[]", 200, false},
		{"protected branch", "main", `{"protected":true,"commit":{"sha":"` + current + `"}}`, "[]", 200, false},
		{"ruleset", "main", `{"protected":false,"commit":{"sha":"` + current + `"}}`, `[{"type":"pull_request"}]`, 200, false},
		{"unknown branch protection", "main", `{"commit":{"sha":"` + current + `"}}`, "[]", 200, false},
		{"missing branch", "main", "", "[]", 404, false},
		{"unknown rules", "main", `{"protected":false,"commit":{"sha":"` + current + `"}}`, "null", 200, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := githubPushTarget{githubTarget: githubTarget{Owner: "example", Repo: "test"}, branch: "kiko/task", commit: strings.Repeat("b", 40)}
			client := &http.Client{Transport: catalogTransport(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodGet || req.URL.Host != "api.github.com" || req.Header.Get("Authorization") != "Bearer fixture" {
					t.Fatalf("unexpected request %s %s", req.Method, req.URL)
				}
				switch req.URL.Path {
				case "/repos/example/test":
					return githubWriteResponseFixture(200, fmt.Sprintf(`{"default_branch":%q}`, tc.defaultBranch)), nil
				case "/repos/example/test/branches/kiko/task":
					if !strings.HasSuffix(req.URL.EscapedPath(), url.PathEscape("kiko/task")) {
						t.Fatal("branch ref was not a single path segment")
					}
					return githubWriteResponseFixture(tc.status, tc.branch), nil
				case "/repos/example/test/rules/branches/kiko/task":
					return githubWriteResponseFixture(200, tc.rules), nil
				default:
					t.Fatalf("unexpected URL: %s", req.URL)
				}
				return nil, nil
			})}
			head, err := target.allowedRemoteHead(t.Context(), client, "fixture")
			if tc.allowed && (head != current || err != nil) || !tc.allowed && (head != "" || err == nil) {
				t.Fatalf("%q %v", head, err)
			}
			if !tc.allowed {
				send := func(context.Context, string, githubPushTarget, string, string) error {
					t.Fatal("blocked branch attempted a push")
					return nil
				}
				result, err := target.push(t.Context(), client, "fixture", strings.NewReader("must not import"), send)
				if err != nil || !strings.Contains(string(result), "github_push_branch_denied") {
					t.Fatalf("%v %s", err, result)
				}
			}
		})
	}
	for _, branch := range []string{"main", "kiko/a..b", "kiko/a.lock", "kiko/a//b", "kiko/../b", "refs/tags/kiko/a"} {
		if validGitHubWorkBranch(branch) {
			t.Fatal("unsafe branch accepted", branch)
		}
	}
}

func gitFixture(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=KIKO Fixture", "GIT_AUTHOR_EMAIL=kiko@example.test", "GIT_COMMITTER_NAME=KIKO Fixture", "GIT_COMMITTER_EMAIL=kiko@example.test")
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", args[0], err, data)
	}
	return strings.TrimSpace(string(data))
}

func writeGitFixture(t *testing.T, dir, path, contents string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, path), []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestGitHubPushActualGitBundleKeepsOneMultiFileCommit(t *testing.T) {
	source, remote := t.TempDir(), t.TempDir()
	gitFixture(t, source, "init", "--quiet", "-b", "kiko/task")
	gitFixture(t, remote, "init", "--quiet", "--bare")
	writeGitFixture(t, source, "change.txt", "old")
	writeGitFixture(t, source, "delete.txt", "remove me")
	gitFixture(t, source, "add", "--", "change.txt", "delete.txt")
	gitFixture(t, source, "commit", "--quiet", "-m", "base")
	base := gitFixture(t, source, "rev-parse", "HEAD")
	gitFixture(t, source, "push", "--quiet", remote, "HEAD:refs/heads/kiko/task")
	writeGitFixture(t, source, "change.txt", "new")
	writeGitFixture(t, source, "add.txt", "added")
	writeGitFixture(t, source, "not-staged.txt", "do not ship")
	gitFixture(t, source, "rm", "--", "delete.txt")
	gitFixture(t, source, "add", "--", "change.txt", "add.txt")
	gitFixture(t, source, "commit", "--quiet", "-m", "one change spanning three files")
	commit := gitFixture(t, source, "rev-parse", "HEAD")
	bundleFile := filepath.Join(t.TempDir(), "here.bundle")
	gitFixture(t, source, "bundle", "create", bundleFile, "HEAD")
	bundle, err := os.ReadFile(bundleFile)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := prepareGitHubBundle(t.Context(), bytes.NewReader(bundle), commit, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	if err := pushWithGuard(t.Context(), dir, "file", remote, "kiko/task", commit, base, ""); err != nil {
		t.Fatal("real local push was rejected", err)
	}
	if head := gitFixture(t, remote, "rev-parse", "refs/heads/kiko/task"); head != commit {
		t.Fatalf("wrong remote head %q", head)
	}
	if changes := gitFixture(t, remote, "diff-tree", "--no-commit-id", "--name-status", "-r", commit); changes != "A\tadd.txt\nM\tchange.txt\nD\tdelete.txt" {
		t.Fatalf("unexpected committed change set %q", changes)
	}
	if n := gitFixture(t, remote, "rev-list", "--count", base+".."+commit); n != "1" {
		t.Fatal("pushed more than one commit")
	}
	if _, err := prepareGitHubBundle(t.Context(), bytes.NewReader(bundle), base, base); err == nil {
		t.Fatal("bundle with a different HEAD was accepted")
	}
	if _, err := prepareGitHubBundle(t.Context(), bytes.NewReader(bundle), commit, strings.Repeat("a", 40)); err == nil {
		t.Fatal("missing or unrelated base allowed")
	}
	// A delete or a changed remote head between preflight and Git's actual
	// advertisement must not recreate or overwrite the work branch.
	gitFixture(t, remote, "update-ref", "-d", "refs/heads/kiko/task")
	next, err := prepareGitHubBundle(t.Context(), bytes.NewReader(bundle), commit, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(next); err != nil {
			t.Error(err)
		}
	})
	if err := pushWithGuard(t.Context(), next, "file", remote, "kiko/task", commit, base, ""); err == nil {
		t.Fatal("deleted branch was recreated")
	}
	checkGitHubPushLostResponse(t, bundle, commit, base)
}

func checkGitHubPushLostResponse(t *testing.T, bundle []byte, commit, base string) {
	t.Helper()
	target := githubPushTarget{githubTarget: githubTarget{Owner: "example", Repo: "test"}, branch: "kiko/task", commit: commit}
	client := &http.Client{Transport: catalogTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/repos/example/test":
			return githubWriteResponseFixture(200, `{"default_branch":"main"}`), nil
		case "/repos/example/test/branches/kiko/task":
			return githubWriteResponseFixture(200, `{"protected":false,"commit":{"sha":"`+base+`"}}`), nil
		default:
			return githubWriteResponseFixture(200, "[]"), nil
		}
	})}
	pushes := 0
	_, err := target.push(t.Context(), client, "test-only", bytes.NewReader(bundle), func(context.Context, string, githubPushTarget, string, string) error {
		pushes++
		return io.ErrUnexpectedEOF
	})
	if pushes != 1 || !errors.Is(err, errGitHubPushUnknown) {
		t.Fatalf("pushes=%d err=%v", pushes, err)
	}
}

func TestGitHubPushAlreadyPresentDoesNotSend(t *testing.T) {
	const commit = "1000000000000000000000000000000000000000"
	var calls int
	target := githubPushTarget{githubTarget: githubTarget{"example", "test"}, branch: "kiko/task", commit: commit}
	client := &http.Client{Transport: catalogTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		switch {
		case strings.HasSuffix(r.URL.Path, "/rules/branches/kiko/task"):
			return githubWriteResponseFixture(200, "[]"), nil
		case strings.HasSuffix(r.URL.Path, "/branches/kiko/task"):
			return githubWriteResponseFixture(200, `{"protected":false,"commit":{"sha":"`+commit+`"}}`), nil
		default:
			return githubWriteResponseFixture(200, `{"default_branch":"main"}`), nil
		}
	})}
	// If GitHub already points to the exact commit, read back the existing
	// state without any attempt to push or open the unneeded bundle.
	got, err := target.push(t.Context(), client, "fixture", strings.NewReader("unused"), func(context.Context, string, githubPushTarget, string, string) error {
		t.Fatal("push retried an already-visible commit")
		return errors.New("unexpected push")
	})
	if err != nil || calls != 3 || !strings.Contains(string(got), "already_present") {
		t.Fatalf("%s %v %d", got, err, calls)
	}
}

package service

const (
	GitHubCreateIssue       = "github_create_issue"
	GitHubAddComment        = "github_add_comment"
	GitHubCreatePullRequest = "github_create_pull_request"
	GitHubPushCommit        = "github_push_commit"
)

func IsGitHubWriteTool(name string) bool {
	switch name {
	case GitHubCreateIssue, GitHubAddComment, GitHubCreatePullRequest, GitHubPushCommit:
		return true
	}
	return false
}

// Only this immutable plugin revision advertises the added KIKO-owned tools.
// The rest of its catalogue continues to come from the read-only provider.
func loadGitHubWriteContracts(p *CatalogPlugin) error {
	for _, name := range p.Tools {
		if !IsGitHubWriteTool(name) {
			continue
		}
		tool, _, err := platformMCPContract(name, false)
		if err != nil {
			return err
		}
		p.PublicTools = append(p.PublicTools, tool)
	}
	return nil
}

type GitHubPushInput struct {
	Owner      string `json:"owner"`
	Repo       string `json:"repo"`
	Branch     string `json:"branch"`
	Commit     string `json:"commit_sha"`
	BundlePath string `json:"bundle_path"`
}

const GitHubBundleMaxBytes = 64 << 20

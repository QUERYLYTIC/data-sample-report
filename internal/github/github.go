// Package github reads pull request and issue counts for one repository.
// Only the repository name and the owner's token are sent; only counts are
// read back. It runs only when the owner opts in.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/QUERYLYTIC/data-sample-report/internal/model"
)

// Endpoint is GitHub's GraphQL API. Tests point it elsewhere.
var Endpoint = "https://api.github.com/graphql"

const query = `query($owner:String!,$name:String!){repository(owner:$owner,name:$name){
open:pullRequests(states:OPEN){totalCount}
merged:pullRequests(states:MERGED){totalCount}
closed:pullRequests(states:CLOSED){totalCount}
openIssues:issues(states:OPEN){totalCount}
closedIssues:issues(states:CLOSED){totalCount}}}`

// Token finds a GitHub token: GITHUB_TOKEN, GH_TOKEN, then `gh auth token`.
func Token() string {
	for _, k := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	if _, err := exec.LookPath("gh"); err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "gh", "auth", "token", "--hostname", "github.com").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Counts asks GitHub for the counts of repo ("owner/name").
func Counts(repo, token string) (*model.GitHubInfo, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || owner == "" || name == "" {
		return nil, errors.New("no GitHub remote")
	}
	if token == "" {
		return nil, errors.New("no GitHub login found (run `gh auth login` or set GITHUB_TOKEN)")
	}
	body, _ := json.Marshal(map[string]any{"query": query, "variables": map[string]string{"owner": owner, "name": name}})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, Endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "data-sample-report")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var r struct {
		Data struct {
			Repository *struct {
				Open, Merged, Closed, OpenIssues, ClosedIssues struct{ TotalCount int }
			}
		}
		Errors []struct{ Message string }
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	if len(r.Errors) > 0 {
		return nil, errors.New(r.Errors[0].Message)
	}
	if r.Data.Repository == nil {
		return nil, errors.New("repository not found or not visible with this login")
	}
	x := r.Data.Repository
	return &model.GitHubInfo{
		PullRequestsOpen: x.Open.TotalCount, PullRequestsMerged: x.Merged.TotalCount, PullRequestsClosed: x.Closed.TotalCount,
		IssuesOpen: x.OpenIssues.TotalCount, IssuesClosed: x.ClosedIssues.TotalCount,
	}, nil
}

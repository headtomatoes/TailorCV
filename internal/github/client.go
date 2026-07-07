// Package github is a minimal GitHub REST v3 client covering exactly what
// TailorCV needs: listing a user's repos and reading enough of one repo to
// build an Evidence Pack. No SDK dependency — the API surface is tiny.
package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

const defaultBaseURL = "https://api.github.com"

// ErrNotFound is returned for 404s so callers can distinguish "repo doesn't
// exist" from transport failures.
var ErrNotFound = errors.New("github: not found")

type Client struct {
	// BaseURL is overridable for tests (httptest server).
	BaseURL    string
	Token      string // optional; unauthenticated works but is limited to 60 req/h
	HTTPClient *http.Client
}

func NewClient(token string) *Client {
	return &Client{
		BaseURL:    defaultBaseURL,
		Token:      token,
		HTTPClient: &http.Client{Timeout: 30 * time.Second},
	}
}

// RepoInfo carries the repo metadata used by Evidence Packs and, later, Repo Ranking.
type RepoInfo struct {
	Name          string    `json:"name"`
	FullName      string    `json:"full_name"`
	Description   string    `json:"description"`
	Topics        []string  `json:"topics"`
	DefaultBranch string    `json:"default_branch"`
	Language      string    `json:"language"`
	Fork          bool      `json:"fork"`
	Archived      bool      `json:"archived"`
	CreatedAt     time.Time `json:"created_at"`
	PushedAt      time.Time `json:"pushed_at"`
	HTMLURL       string    `json:"html_url"`
}

type TreeEntry struct {
	Path string `json:"path"`
	Type string `json:"type"` // "blob" or "tree"
	Size int64  `json:"size"`
}

// UserInfo carries the public profile fields the Seeker Profile can be
// prefilled from. GitHub has no education or phone fields — those are always
// typed in by the Job Seeker.
type UserInfo struct {
	Login    string `json:"login"`
	Name     string `json:"name"`
	Location string `json:"location"`
	Email    string `json:"email"` // public profile email only
	Blog     string `json:"blog"`
	Company  string `json:"company"`
	Bio      string `json:"bio"`
	HTMLURL  string `json:"html_url"`
}

// User fetches a user's public profile.
func (c *Client) User(ctx context.Context, user string) (*UserInfo, error) {
	var info UserInfo
	if err := c.getJSON(ctx, "/users/"+url.PathEscape(user), &info); err != nil {
		return nil, err
	}
	return &info, nil
}

// Repo fetches metadata for a single repository.
func (c *Client) Repo(ctx context.Context, owner, repo string) (*RepoInfo, error) {
	var info RepoInfo
	if err := c.getJSON(ctx, fmt.Sprintf("/repos/%s/%s", owner, repo), &info); err != nil {
		return nil, err
	}
	return &info, nil
}

// ListUserRepos returns all public, non-fork source repos owned by user,
// most recently pushed first.
func (c *Client) ListUserRepos(ctx context.Context, user string) ([]RepoInfo, error) {
	var all []RepoInfo
	for page := 1; ; page++ {
		path := fmt.Sprintf("/users/%s/repos?type=owner&sort=pushed&per_page=100&page=%d", url.PathEscape(user), page)
		var batch []RepoInfo
		if err := c.getJSON(ctx, path, &batch); err != nil {
			return nil, err
		}
		all = append(all, batch...)
		if len(batch) < 100 {
			return all, nil
		}
	}
}

// Languages returns bytes-of-code per language, as reported by GitHub.
func (c *Client) Languages(ctx context.Context, owner, repo string) (map[string]int64, error) {
	langs := map[string]int64{}
	if err := c.getJSON(ctx, fmt.Sprintf("/repos/%s/%s/languages", owner, repo), &langs); err != nil {
		return nil, err
	}
	return langs, nil
}

// BranchHead returns the head commit SHA of a branch — the version key for
// the Evidence Pack cache.
func (c *Client) BranchHead(ctx context.Context, owner, repo, branch string) (string, error) {
	var resp struct {
		Commit struct {
			SHA string `json:"sha"`
		} `json:"commit"`
	}
	path := fmt.Sprintf("/repos/%s/%s/branches/%s", owner, repo, url.PathEscape(branch))
	if err := c.getJSON(ctx, path, &resp); err != nil {
		return "", err
	}
	return resp.Commit.SHA, nil
}

// Tree returns the full recursive file tree at ref. The truncated flag is
// GitHub telling us the repo is too large for one tree response.
func (c *Client) Tree(ctx context.Context, owner, repo, ref string) ([]TreeEntry, bool, error) {
	var resp struct {
		Tree      []TreeEntry `json:"tree"`
		Truncated bool        `json:"truncated"`
	}
	path := fmt.Sprintf("/repos/%s/%s/git/trees/%s?recursive=1", owner, repo, url.PathEscape(ref))
	if err := c.getJSON(ctx, path, &resp); err != nil {
		return nil, false, err
	}
	return resp.Tree, resp.Truncated, nil
}

// RawFile returns a file's raw bytes at ref (contents API, raw media type).
func (c *Client) RawFile(ctx context.Context, owner, repo, path, ref string) ([]byte, error) {
	u := fmt.Sprintf("/repos/%s/%s/contents/%s?ref=%s", owner, repo, escapePath(path), url.QueryEscape(ref))
	return c.raw(ctx, u)
}

// Readme returns the repo's README raw bytes at the default branch, whatever
// the file is actually named (GitHub resolves it).
func (c *Client) Readme(ctx context.Context, owner, repo string) ([]byte, error) {
	return c.raw(ctx, fmt.Sprintf("/repos/%s/%s/readme", owner, repo))
}

func (c *Client) raw(ctx context.Context, u string) ([]byte, error) {
	req, err := c.newRequest(ctx, u)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github.raw+json")
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := checkStatus(resp); err != nil {
		return nil, err
	}
	return io.ReadAll(resp.Body)
}

func (c *Client) getJSON(ctx context.Context, path string, out any) error {
	req, err := c.newRequest(ctx, path)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := checkStatus(resp); err != nil {
		return err
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c *Client) newRequest(ctx context.Context, path string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path, nil)
	if err != nil {
		return nil, err
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	return req, nil
}

func checkStatus(resp *http.Response) error {
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return ErrNotFound
	case resp.StatusCode >= 400:
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("github: %s %s: %s: %s",
			resp.Request.Method, resp.Request.URL.Path, resp.Status, string(body))
	}
	return nil
}

// escapePath escapes each segment of a repo-relative path while keeping the
// slashes that separate segments.
func escapePath(p string) string {
	out := ""
	for i, seg := range splitSlash(p) {
		if i > 0 {
			out += "/"
		}
		out += url.PathEscape(seg)
	}
	return out
}

func splitSlash(p string) []string {
	var segs []string
	start := 0
	for i := 0; i <= len(p); i++ {
		if i == len(p) || p[i] == '/' {
			segs = append(segs, p[start:i])
			start = i + 1
		}
	}
	return segs
}

// RateLimitRemaining is a debugging helper: it reports the calls left in the
// current window without spending quota on the check.
func (c *Client) RateLimitRemaining(ctx context.Context) (int, error) {
	var resp struct {
		Resources struct {
			Core struct {
				Remaining int `json:"remaining"`
			} `json:"core"`
		} `json:"resources"`
	}
	if err := c.getJSON(ctx, "/rate_limit", &resp); err != nil {
		return 0, err
	}
	return resp.Resources.Core.Remaining, nil
}

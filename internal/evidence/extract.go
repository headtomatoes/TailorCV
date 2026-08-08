package evidence

import (
	"context"
	"fmt"
	"path"
	"sort"
	"strings"
	"time"

	gh "github.com/headtomatoes/tailorcv/internal/github"
)

// GitHub is the slice of the GitHub client the extractor needs. Tests supply
// a fake; production supplies *github.Client.
type GitHub interface {
	Repo(ctx context.Context, owner, repo string) (*gh.RepoInfo, error)
	Languages(ctx context.Context, owner, repo string) (map[string]int64, error)
	BranchHead(ctx context.Context, owner, repo, branch string) (string, error)
	Tree(ctx context.Context, owner, repo, ref string) ([]gh.TreeEntry, bool, error)
	RawFile(ctx context.Context, owner, repo, path, ref string) ([]byte, error)
}

// Budget defaults. The pack must stay small enough for a local model's
// context window, so these are deliberately tight.
const (
	DefaultMaxFileBytes  = 16 * 1024 // per curated file, truncated beyond this
	DefaultMaxTotalBytes = 96 * 1024 // across all curated file contents
	DefaultMaxTreePaths  = 400       // file tree entries kept in the pack
	maxCuratedFiles      = 20
)

type Extractor struct {
	GH    GitHub
	Cache *Cache // optional; nil disables caching

	MaxFileBytes  int
	MaxTotalBytes int
	MaxTreePaths  int
}

func NewExtractor(g GitHub, cache *Cache) *Extractor {
	return &Extractor{
		GH:            g,
		Cache:         cache,
		MaxFileBytes:  DefaultMaxFileBytes,
		MaxTotalBytes: DefaultMaxTotalBytes,
		MaxTreePaths:  DefaultMaxTreePaths,
	}
}

// Build produces the Evidence Pack for owner/repo at the head of its default
// branch, using the cache when the head SHA hasn't moved.
func (e *Extractor) Build(ctx context.Context, owner, repo string) (*Pack, error) {
	info, err := e.GH.Repo(ctx, owner, repo)
	if err != nil {
		return nil, fmt.Errorf("repo metadata: %w", err)
	}
	sha, err := e.GH.BranchHead(ctx, owner, repo, info.DefaultBranch)
	if err != nil {
		return nil, fmt.Errorf("branch head: %w", err)
	}
	if e.Cache != nil {
		if p, ok := e.Cache.Get(owner, repo, sha); ok {
			return p, nil
		}
	}

	langs, err := e.GH.Languages(ctx, owner, repo)
	if err != nil {
		return nil, fmt.Errorf("languages: %w", err)
	}
	entries, apiTruncated, err := e.GH.Tree(ctx, owner, repo, info.DefaultBranch)
	if err != nil {
		return nil, fmt.Errorf("file tree: %w", err)
	}

	tree, capped := e.filterTree(entries)
	curated := curate(tree)

	p := &Pack{
		Owner:         owner,
		Repo:          repo,
		Description:   info.Description,
		Topics:        info.Topics,
		HTMLURL:       info.HTMLURL,
		HeadSHA:       sha,
		CreatedAt:     info.CreatedAt,
		PushedAt:      info.PushedAt,
		Languages:     langs,
		FileTree:      tree,
		TreeTruncated: apiTruncated || capped,
		BuiltAt:       time.Now().UTC(),
	}

	budget := e.MaxTotalBytes
	for _, fp := range curated {
		if len(p.Files) >= maxCuratedFiles || budget <= 0 {
			break
		}
		raw, err := e.GH.RawFile(ctx, owner, repo, fp, info.DefaultBranch)
		if err != nil {
			// A curated file that fails to fetch weakens the pack but should
			// not fail the whole build.
			continue
		}
		limit := e.MaxFileBytes
		if limit > budget {
			limit = budget
		}
		f := File{Path: fp, Content: string(raw)}
		if len(raw) > limit {
			f.Content = string(raw[:limit])
			f.Truncated = true
		}
		budget -= len(f.Content)
		p.Files = append(p.Files, f)
	}

	if e.Cache != nil {
		_ = e.Cache.Put(p) // cache failure is not a build failure
	}
	return p, nil
}

// noiseDirs are path prefixes excluded from the file tree: vendored or
// generated content that says nothing about what the Job Seeker built.
var noiseDirs = []string{
	"node_modules/", "vendor/", "dist/", "build/", "target/", "out/",
	".git/", ".idea/", ".vscode/", "__pycache__/", "coverage/", "bin/", "obj/",
	".next/", ".nuxt/",
	// Python virtualenvs and tool caches. A committed venv is the same thing
	// as a committed node_modules — thousands of files of someone else's code
	// — and it is common enough in ML repos to drown a pack on its own.
	// ("env/" is deliberately absent: too many repos use it for real config.)
	"venv/", ".venv/", "site-packages/", ".tox/",
	".pytest_cache/", ".mypy_cache/", ".ruff_cache/", ".terraform/",
}

// lockfiles are honest files but pure noise for CV purposes; excluded from
// curation (they remain in the tree).
var lockfiles = map[string]bool{
	"package-lock.json": true, "yarn.lock": true, "pnpm-lock.yaml": true,
	"go.sum": true, "cargo.lock": true, "gemfile.lock": true,
	"composer.lock": true, "poetry.lock": true, "uv.lock": true,
}

func (e *Extractor) filterTree(entries []gh.TreeEntry) (paths []string, capped bool) {
	max := e.MaxTreePaths
	if max <= 0 {
		max = DefaultMaxTreePaths
	}
	for _, en := range entries {
		if en.Type != "blob" || isNoise(en.Path) {
			continue
		}
		paths = append(paths, en.Path)
	}
	sort.Strings(paths)
	if len(paths) > max {
		paths = paths[:max]
		capped = true
	}
	return paths, capped
}

func isNoise(p string) bool {
	for _, d := range noiseDirs {
		if strings.HasPrefix(p, d) || strings.Contains(p, "/"+d) {
			return true
		}
	}
	return false
}

// curationRule assigns a priority class to evidence-bearing files. Lower
// class = fetched first, so the most explanatory files survive the budget.
type curationRule struct {
	class int
	match func(dir, base string) bool
}

var manifestNames = map[string]bool{
	"go.mod": true, "package.json": true, "pom.xml": true,
	"build.gradle": true, "build.gradle.kts": true, "requirements.txt": true,
	"pyproject.toml": true, "cargo.toml": true, "gemfile": true,
	"composer.json": true,
}

var rules = []curationRule{
	// 0: root README
	{0, func(dir, base string) bool {
		return dir == "." && strings.HasPrefix(base, "readme")
	}},
	// 1: dependency manifests, root or one level deep (monorepo subprojects)
	{1, func(dir, base string) bool {
		return depth(dir) <= 1 && (manifestNames[base] || strings.HasSuffix(base, ".csproj"))
	}},
	// 2: Docker
	{2, func(dir, base string) bool {
		if depth(dir) > 1 {
			return false
		}
		return strings.HasPrefix(base, "dockerfile") ||
			strings.HasPrefix(base, "docker-compose") || base == "compose.yaml" || base == "compose.yml"
	}},
	// 3: CI workflows
	{3, func(dir, base string) bool {
		return strings.HasPrefix(dir, ".github/workflows") &&
			(strings.HasSuffix(base, ".yml") || strings.HasSuffix(base, ".yaml"))
	}},
	// 4: build entrypoints
	{4, func(dir, base string) bool {
		return dir == "." && (base == "makefile" || base == "taskfile.yml" || base == "justfile")
	}},
	// 5: non-root READMEs (docs/, service subdirs)
	{5, func(dir, base string) bool {
		return dir != "." && depth(dir) <= 1 && strings.HasPrefix(base, "readme")
	}},
}

// curate returns the evidence files to fetch, in priority order. Ties within
// a class keep tree order (already sorted lexicographically).
func curate(tree []string) []string {
	type pick struct {
		class int
		path  string
	}
	var picks []pick
	for _, p := range tree {
		base := strings.ToLower(path.Base(p))
		if lockfiles[base] {
			continue
		}
		dir := path.Dir(p)
		for _, r := range rules {
			if r.match(dir, base) {
				picks = append(picks, pick{r.class, p})
				break
			}
		}
	}
	sort.SliceStable(picks, func(i, j int) bool { return picks[i].class < picks[j].class })
	out := make([]string, len(picks))
	for i, pk := range picks {
		out[i] = pk.path
	}
	return out
}

func depth(dir string) int {
	if dir == "." {
		return 0
	}
	return strings.Count(dir, "/") + 1
}

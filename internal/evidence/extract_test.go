package evidence

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	gh "github.com/headtomatoes/tailorcv/internal/github"
)

// fakeGH is an in-memory repo: paths -> contents.
type fakeGH struct {
	info     gh.RepoInfo
	sha      string
	langs    map[string]int64
	files    map[string]string
	fetched  []string // records which files were fetched, in order
	repoErrs int
}

func (f *fakeGH) Repo(ctx context.Context, owner, repo string) (*gh.RepoInfo, error) {
	info := f.info
	return &info, nil
}
func (f *fakeGH) Languages(ctx context.Context, owner, repo string) (map[string]int64, error) {
	return f.langs, nil
}
func (f *fakeGH) BranchHead(ctx context.Context, owner, repo, branch string) (string, error) {
	return f.sha, nil
}
func (f *fakeGH) Tree(ctx context.Context, owner, repo, ref string) ([]gh.TreeEntry, bool, error) {
	var entries []gh.TreeEntry
	for p, content := range f.files {
		entries = append(entries, gh.TreeEntry{Path: p, Type: "blob", Size: int64(len(content))})
	}
	entries = append(entries, gh.TreeEntry{Path: "internal", Type: "tree"})
	return entries, false, nil
}
func (f *fakeGH) RawFile(ctx context.Context, owner, repo, path, ref string) ([]byte, error) {
	content, ok := f.files[path]
	if !ok {
		return nil, gh.ErrNotFound
	}
	f.fetched = append(f.fetched, path)
	return []byte(content), nil
}

func newFake() *fakeGH {
	return &fakeGH{
		info: gh.RepoInfo{
			Name:          "mangahub-cli",
			Description:   "distributed manga reader",
			Topics:        []string{"go", "grpc"},
			DefaultBranch: "main",
			CreatedAt:     time.Date(2025, 10, 1, 0, 0, 0, 0, time.UTC),
			PushedAt:      time.Date(2025, 12, 20, 0, 0, 0, 0, time.UTC),
			HTMLURL:       "https://github.com/headtomatoes/mangahub-cli",
		},
		sha:   "abc123",
		langs: map[string]int64{"Go": 52341},
		files: map[string]string{
			"README.md":                  "# MangaHub\nA distributed system.",
			"go.mod":                     "module mangahub\n\nrequire google.golang.org/grpc v1.60.0",
			"go.sum":                     "checksums...",
			"Dockerfile":                 "FROM golang:1.25 AS build\nFROM scratch",
			".github/workflows/ci.yml":   "name: ci\non: push",
			"Makefile":                   "build:\n\tgo build ./...",
			"internal/auth/jwt.go":       "package auth",
			"node_modules/left-pad/x.js": "junk",
			"web/package.json":           `{"name":"web"}`,
			"web/package-lock.json":      "{}",
		},
	}
}

func build(t *testing.T, f *fakeGH, mutate func(e *Extractor)) *Pack {
	t.Helper()
	e := NewExtractor(f, nil)
	if mutate != nil {
		mutate(e)
	}
	p, err := e.Build(context.Background(), "headtomatoes", "mangahub-cli")
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return p
}

func TestBuildCuratesEvidenceFiles(t *testing.T) {
	f := newFake()
	p := build(t, f, nil)

	got := map[string]bool{}
	for _, file := range p.Files {
		got[file.Path] = true
	}
	for _, want := range []string{"README.md", "go.mod", "web/package.json", "Dockerfile", ".github/workflows/ci.yml", "Makefile"} {
		if !got[want] {
			t.Errorf("curated files missing %s; got %v", want, keys(got))
		}
	}
	for _, banned := range []string{"go.sum", "web/package-lock.json", "internal/auth/jwt.go", "node_modules/left-pad/x.js"} {
		if got[banned] {
			t.Errorf("curated files must not include %s", banned)
		}
	}
	// README must be fetched first: it survives any budget squeeze.
	if len(f.fetched) == 0 || f.fetched[0] != "README.md" {
		t.Errorf("README.md must be fetched first, fetch order: %v", f.fetched)
	}
}

func TestBuildFiltersTreeNoiseButKeepsSource(t *testing.T) {
	p := build(t, newFake(), nil)

	if !p.HasFile("internal/auth/jwt.go") {
		t.Error("source files must stay in the tree (citation universe)")
	}
	if p.HasFile("node_modules/left-pad/x.js") {
		t.Error("node_modules must be filtered from the tree")
	}
	if !p.HasFile("go.sum") {
		t.Error("lockfiles stay in the tree, they are only excluded from curation")
	}
}

// A committed virtualenv is thousands of files of someone else's code. Left in,
// it crowds real source out of the tree cap and poisons the pack — observed on
// a real repo where ml/venv was 7,375 of 7,465 files.
func TestBuildFiltersVendoredEnvironments(t *testing.T) {
	f := newFake()
	f.files["ml/venv/lib/python3.12/site-packages/pip/__init__.py"] = "vendored"
	f.files["ml/venv/pyvenv.cfg"] = "home = /usr"
	f.files[".venv/lib/site-packages/numpy/core.py"] = "vendored"
	f.files["ml/train.py"] = "import xgboost"
	f.files["env/config.yaml"] = "real: config"

	p := build(t, f, nil)

	for _, noise := range []string{
		"ml/venv/lib/python3.12/site-packages/pip/__init__.py",
		"ml/venv/pyvenv.cfg",
		".venv/lib/site-packages/numpy/core.py",
	} {
		if p.HasFile(noise) {
			t.Errorf("%q must be filtered from the tree", noise)
		}
	}
	if !p.HasFile("ml/train.py") {
		t.Error("real source next to a venv must survive")
	}
	if !p.HasFile("env/config.yaml") {
		t.Error(`"env/" is not a venv marker — real config directories must survive`)
	}
}

func TestBuildTruncatesOversizedFiles(t *testing.T) {
	f := newFake()
	f.files["README.md"] = strings.Repeat("x", 500)
	p := build(t, f, func(e *Extractor) { e.MaxFileBytes = 100 })

	readme := findFile(t, p, "README.md")
	if !readme.Truncated || len(readme.Content) != 100 {
		t.Errorf("want truncated to 100 bytes, got truncated=%v len=%d", readme.Truncated, len(readme.Content))
	}
}

func TestBuildRespectsTotalBudget(t *testing.T) {
	f := newFake()
	for p, c := range f.files {
		_ = c
		f.files[p] = strings.Repeat("y", 300)
	}
	p := build(t, f, func(e *Extractor) {
		e.MaxFileBytes = 300
		e.MaxTotalBytes = 700
	})

	total := 0
	for _, file := range p.Files {
		total += len(file.Content)
	}
	if total > 700 {
		t.Errorf("total curated bytes %d exceed budget 700", total)
	}
	if len(p.Files) == 0 {
		t.Error("budget must not eliminate all files")
	}
}

func TestBuildCapsTreePaths(t *testing.T) {
	f := newFake()
	for i := 0; i < 50; i++ {
		f.files[fmt.Sprintf("src/file%02d.go", i)] = "package src"
	}
	p := build(t, f, func(e *Extractor) { e.MaxTreePaths = 10 })

	if len(p.FileTree) != 10 || !p.TreeTruncated {
		t.Errorf("want capped tree of 10 with TreeTruncated=true, got %d, %v", len(p.FileTree), p.TreeTruncated)
	}
}

func TestBuildUsesCacheOnSameSHA(t *testing.T) {
	f := newFake()
	cache := NewCache(t.TempDir())
	e := NewExtractor(f, cache)

	first, err := e.Build(context.Background(), "headtomatoes", "mangahub-cli")
	if err != nil {
		t.Fatalf("first build: %v", err)
	}
	fetchesAfterFirst := len(f.fetched)

	second, err := e.Build(context.Background(), "headtomatoes", "mangahub-cli")
	if err != nil {
		t.Fatalf("second build: %v", err)
	}
	if len(f.fetched) != fetchesAfterFirst {
		t.Error("second build with unchanged SHA must not fetch files")
	}
	if second.HeadSHA != first.HeadSHA || len(second.Files) != len(first.Files) {
		t.Error("cached pack differs from built pack")
	}

	// New head SHA invalidates the cache.
	f.sha = "def456"
	if _, err := e.Build(context.Background(), "headtomatoes", "mangahub-cli"); err != nil {
		t.Fatalf("third build: %v", err)
	}
	if len(f.fetched) == fetchesAfterFirst {
		t.Error("new SHA must trigger a rebuild")
	}
}

func TestPackDatesComeFromRepoLifetime(t *testing.T) {
	p := build(t, newFake(), nil)
	if p.CreatedAt.Month() != time.October || p.PushedAt.Month() != time.December {
		t.Errorf("dates not carried from repo info: %v .. %v", p.CreatedAt, p.PushedAt)
	}
}

func findFile(t *testing.T, p *Pack, path string) File {
	t.Helper()
	for _, f := range p.Files {
		if f.Path == path {
			return f
		}
	}
	t.Fatalf("file %s not in pack (have %v)", path, filePaths(p))
	return File{}
}

func filePaths(p *Pack) []string {
	var out []string
	for _, f := range p.Files {
		out = append(out, f.Path)
	}
	return out
}

func keys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// Package demo replays a recorded TailorCV run. It backs `go run ./cmd/server
// -demo`, which exercises the whole pipeline — Repo Ranking, Evidence Packs,
// generation, citation validation, Gap Report — with no GitHub token, no
// Ollama install, and none of the minutes a real run costs.
//
// Everything in a demo directory is a recording of a genuine run, never
// hand-authored (docs/adr/0004): the rule TailorCV enforces on its own output
// applies to its own demo. The prose here is prose a model actually wrote
// about evidence that actually exists.
//
// One Fixture value satisfies every seam the server needs — the Seeker Profile
// lookup, rank.Source, the Evidence Pack builder, and llm.Provider — so demo
// mode is a wiring choice in main, not a second code path.
package demo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/headtomatoes/tailorcv/internal/evidence"
	gh "github.com/headtomatoes/tailorcv/internal/github"
	"github.com/headtomatoes/tailorcv/internal/llm"
)

// Meta describes the recorded run. The provider is part of the record because
// prose quality is only meaningful next to the model that produced it: a run
// recorded against a hosted model is not what a zero-config local user gets,
// and the UI says so (docs/adr/0002).
//
// User, JD and Repos together are the question the recording answers. All three
// are forced on replay: the Tailored Summary is prompted with the entries that
// survived, so changing which repos are featured changes a prompt the fixture
// has no recorded answer for.
type Meta struct {
	User       string    `json:"user"`
	JD         string    `json:"jd"`
	Repos      []string  `json:"repos,omitempty"`
	Provider   string    `json:"provider"`
	Model      string    `json:"model,omitempty"`
	RecordedAt time.Time `json:"recorded_at"`
}

// Fixture serves one recorded run from disk.
type Fixture struct {
	Dir  string
	Meta Meta
}

// Load opens the recorded run in dir.
func Load(dir string) (*Fixture, error) {
	f := &Fixture{Dir: dir}
	if err := readJSON(filepath.Join(dir, metaFile), &f.Meta); err != nil {
		return nil, fmt.Errorf("demo fixture %q: %w", dir, err)
	}
	if f.Meta.User == "" {
		return nil, fmt.Errorf("demo fixture %q: meta.json has no user", dir)
	}
	return f, nil
}

// Name identifies the replayed provider, naming the model that actually wrote
// the prose so the UI never implies the demo was generated live.
func (f *Fixture) Name() string {
	if f.Meta.Provider == "" {
		return "demo (recorded)"
	}
	if f.Meta.Model != "" {
		return fmt.Sprintf("demo (recorded via %s/%s)", f.Meta.Provider, f.Meta.Model)
	}
	return fmt.Sprintf("demo (recorded via %s)", f.Meta.Provider)
}

// User returns the recorded Seeker Profile prefill. Only the recorded Job
// Seeker exists in a fixture; anyone else is a genuine miss.
func (f *Fixture) User(_ context.Context, user string) (*gh.UserInfo, error) {
	if !strings.EqualFold(user, f.Meta.User) {
		return nil, gh.ErrNotFound
	}
	var info gh.UserInfo
	if err := readJSON(filepath.Join(f.Dir, userFile), &info); err != nil {
		return nil, err
	}
	return &info, nil
}

// ListUserRepos returns the recorded Candidate Repos, so demo mode runs the
// real ranking code over real repo metadata rather than replaying a score.
func (f *Fixture) ListUserRepos(_ context.Context, user string) ([]gh.RepoInfo, error) {
	if !strings.EqualFold(user, f.Meta.User) {
		return nil, gh.ErrNotFound
	}
	var repos []gh.RepoInfo
	if err := readJSON(filepath.Join(f.Dir, reposFile), &repos); err != nil {
		return nil, err
	}
	return repos, nil
}

func (f *Fixture) Languages(_ context.Context, _, repo string) (map[string]int64, error) {
	var langs map[string]int64
	if err := readJSON(f.path(languagesDir, repo+".json"), &langs); err != nil {
		return nil, err
	}
	return langs, nil
}

func (f *Fixture) Readme(_ context.Context, _, repo string) ([]byte, error) {
	return os.ReadFile(f.path(readmeDir, repo+".md"))
}

// Build returns the recorded Evidence Pack for one repo. A repo with no
// recorded pack fails here — which is a Featured Repo the run must degrade
// around, not a reason to fail the whole run (see the server's generate
// handler).
func (f *Fixture) Build(_ context.Context, owner, repo string) (*evidence.Pack, error) {
	var p evidence.Pack
	if err := readJSON(f.path(packsDir, packName(owner, repo)), &p); err != nil {
		return nil, fmt.Errorf("no recorded Evidence Pack for %s/%s: %w", owner, repo, err)
	}
	return &p, nil
}

// Complete replays the recorded response for exactly this prompt. Matching is
// byte-exact by design: a changed prompt is a different question, and
// answering it from a recording of a different one would be fabrication —
// precisely what the rest of this codebase exists to prevent.
func (f *Fixture) Complete(_ context.Context, req llm.Request) (string, error) {
	var ex Exchange
	if err := readJSON(f.path(llmDir, ExchangeKey(req)+".json"), &ex); err != nil {
		return "", fmt.Errorf("demo mode has no recorded response for this prompt "+
			"(the recording is of one fixed run — a different JD or repo selection asks a different question): %w", err)
	}
	return ex.Response, nil
}

// Exchange is one recorded provider call. The prompt is stored alongside the
// response so a fixture can be read and audited, not just replayed.
type Exchange struct {
	System      string  `json:"system"`
	User        string  `json:"user"`
	Temperature float64 `json:"temperature"`
	Response    string  `json:"response"`
}

// ExchangeKey identifies a provider call by its exact inputs.
func ExchangeKey(req llm.Request) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%.3f", req.System, req.User, req.Temperature)
	return hex.EncodeToString(h.Sum(nil))[:32]
}

const (
	metaFile     = "meta.json"
	userFile     = "user.json"
	reposFile    = "repos.json"
	languagesDir = "languages"
	readmeDir    = "readme"
	packsDir     = "packs"
	llmDir       = "llm"
)

func (f *Fixture) path(dir, name string) string {
	return filepath.Join(f.Dir, dir, sanitize(name))
}

// packName keys an Evidence Pack by owner and repo. Unlike evidence.Cache it
// deliberately leaves the head SHA out: a fixture holds one recorded snapshot
// per repo, and the recording is pinned by meta.json's timestamp.
func packName(owner, repo string) string {
	return sanitize(owner) + "__" + sanitize(repo) + ".json"
}

func readJSON(path string, out any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// sanitize keeps fixture filenames safe on every OS, matching evidence.Cache.
func sanitize(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '-', r == '_', r == '.':
			return r
		}
		return '_'
	}, s)
}

package demo

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/headtomatoes/tailorcv/internal/evidence"
	gh "github.com/headtomatoes/tailorcv/internal/github"
	"github.com/headtomatoes/tailorcv/internal/llm"
)

// Recorder captures a live run into a demo directory. It wraps the real
// collaborators, passes every call straight through, and writes down what came
// back — so a recording is a by-product of a genuine run and cannot drift from
// one. This is what makes docs/adr/0004 enforceable rather than aspirational:
// there is no path here that invents a response.
//
// Write failures are collected rather than returned. A recording problem must
// not fail the run it is observing, but it must not pass silently either, or
// an afternoon of generation is lost without anyone noticing — the server logs
// Err() when the run finishes.
type Recorder struct {
	Dir string

	mu   sync.Mutex
	errs []error
}

func NewRecorder(dir string) (*Recorder, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("recording directory: %w", err)
	}
	return &Recorder{Dir: dir}, nil
}

// Err reports the first recording failure, if any.
func (r *Recorder) Err() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.errs) == 0 {
		return nil
	}
	return fmt.Errorf("%d recording write(s) failed, first: %w", len(r.errs), r.errs[0])
}

func (r *Recorder) note(err error) {
	if err == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.errs = append(r.errs, err)
}

// WriteMeta records which Job Seeker, which JD and which provider this run
// used. It is written from the request that triggers generation, because the
// JD is not known until then.
func (r *Recorder) WriteMeta(m Meta) {
	if m.RecordedAt.IsZero() {
		m.RecordedAt = time.Now().UTC()
	}
	r.note(writeJSON(filepath.Join(r.Dir, metaFile), m))
}

// GitHubSource is the slice of *github.Client a recording covers: the Seeker
// Profile prefill plus the three Repo Ranking signals.
type GitHubSource interface {
	User(ctx context.Context, user string) (*gh.UserInfo, error)
	ListUserRepos(ctx context.Context, user string) ([]gh.RepoInfo, error)
	Languages(ctx context.Context, owner, repo string) (map[string]int64, error)
	Readme(ctx context.Context, owner, repo string) ([]byte, error)
}

// GitHub wraps a live GitHub client so every ranking signal it returns is
// written to the fixture.
func (r *Recorder) GitHub(src GitHubSource) *RecordingGitHub {
	return &RecordingGitHub{src: src, rec: r}
}

type RecordingGitHub struct {
	src GitHubSource
	rec *Recorder
}

func (g *RecordingGitHub) User(ctx context.Context, user string) (*gh.UserInfo, error) {
	info, err := g.src.User(ctx, user)
	if err == nil {
		g.rec.note(writeJSON(filepath.Join(g.rec.Dir, userFile), info))
	}
	return info, err
}

func (g *RecordingGitHub) ListUserRepos(ctx context.Context, user string) ([]gh.RepoInfo, error) {
	repos, err := g.src.ListUserRepos(ctx, user)
	if err == nil {
		g.rec.note(writeJSON(filepath.Join(g.rec.Dir, reposFile), repos))
	}
	return repos, err
}

func (g *RecordingGitHub) Languages(ctx context.Context, owner, repo string) (map[string]int64, error) {
	langs, err := g.src.Languages(ctx, owner, repo)
	if err == nil {
		g.rec.note(writeJSON(filepath.Join(g.rec.Dir, languagesDir, sanitize(repo+".json")), langs))
	}
	return langs, err
}

func (g *RecordingGitHub) Readme(ctx context.Context, owner, repo string) ([]byte, error) {
	md, err := g.src.Readme(ctx, owner, repo)
	if err == nil {
		g.rec.note(writeFile(filepath.Join(g.rec.Dir, readmeDir, sanitize(repo+".md")), md))
	}
	return md, err
}

// PackBuilder is the Evidence Pack extractor, as the recorder sees it.
type PackBuilder interface {
	Build(ctx context.Context, owner, repo string) (*evidence.Pack, error)
}

// Packs wraps the extractor so each Featured Repo's Evidence Pack is written
// to the fixture as the run builds it.
func (r *Recorder) Packs(b PackBuilder) *RecordingPacks {
	return &RecordingPacks{src: b, rec: r}
}

type RecordingPacks struct {
	src PackBuilder
	rec *Recorder
}

func (p *RecordingPacks) Build(ctx context.Context, owner, repo string) (*evidence.Pack, error) {
	pack, err := p.src.Build(ctx, owner, repo)
	if err == nil {
		p.rec.note(writeJSON(filepath.Join(p.rec.Dir, packsDir, packName(owner, repo)), pack))
	}
	return pack, err
}

// Provider wraps the live model so every prompt and its response are written
// to the fixture, keyed by the prompt itself.
func (r *Recorder) Provider(p llm.Provider) *RecordingProvider {
	return &RecordingProvider{src: p, rec: r}
}

type RecordingProvider struct {
	src llm.Provider
	rec *Recorder
}

func (p *RecordingProvider) Name() string { return p.src.Name() }

func (p *RecordingProvider) Complete(ctx context.Context, req llm.Request) (string, error) {
	resp, err := p.src.Complete(ctx, req)
	if err != nil {
		return resp, err
	}
	p.rec.note(writeJSON(
		filepath.Join(p.rec.Dir, llmDir, ExchangeKey(req)+".json"),
		Exchange{System: req.System, User: req.User, Temperature: req.Temperature, Response: resp},
	))
	return resp, nil
}

func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

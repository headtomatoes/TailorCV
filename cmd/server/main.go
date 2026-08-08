// TailorCV server: the whole pipeline behind a small HTTP API, plus the
// dependency-free web UI. v1 runs on localhost only.
//
// Every collaborator is an interface, so the same handlers serve three modes:
// live GitHub and a live model, a recorded run replayed from disk (-demo), and
// stubs in the tests. Recording (-record) wraps the live collaborators, so a
// demo fixture can only ever be a by-product of a genuine run — see
// internal/demo and docs/adr/0004.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/headtomatoes/tailorcv/internal/demo"
	"github.com/headtomatoes/tailorcv/internal/evidence"
	"github.com/headtomatoes/tailorcv/internal/github"
	"github.com/headtomatoes/tailorcv/internal/llm"
	"github.com/headtomatoes/tailorcv/internal/rank"
)

// userSource looks up the public profile a Seeker Profile is prefilled from.
type userSource interface {
	User(ctx context.Context, user string) (*github.UserInfo, error)
}

// repoRanker scores a Job Seeker's Candidate Repos against a JD.
type repoRanker interface {
	RankUser(ctx context.Context, user, jd string) (*rank.Result, error)
}

// packSource builds the Evidence Pack for one Featured Repo.
type packSource interface {
	Build(ctx context.Context, owner, repo string) (*evidence.Pack, error)
}

// entryWriter is the generation half of the pipeline: one Project Entry per
// Featured Repo, then one Tailored Summary over all of them.
type entryWriter interface {
	Entry(ctx context.Context, pack *evidence.Pack, jd string, keywords []rank.Hit) (*llm.Entry, error)
	Summary(ctx context.Context, packs []*evidence.Pack, entries []*llm.Entry, jd string, keywords []rank.Hit) (string, []llm.DroppedBullet, error)
}

type server struct {
	users    userSource
	ranker   repoRanker
	packs    packSource
	writer   entryWriter
	provider string
	webDir   string

	// demoMeta is non-nil in demo mode. The recorded Job Seeker and JD are
	// forced onto every request because replay matches prompts byte-for-byte
	// (see internal/demo): a different JD is a different question, and the
	// recording cannot honestly answer it. The UI says so on screen.
	demoMeta *demo.Meta

	// recorder is non-nil when -record is set.
	recorder *demo.Recorder
}

// repoFailure records a Featured Repo that produced nothing. A run costing
// minutes of generation must not discard the Project Entries that already
// succeeded because a later repo failed — the same reasoning that makes
// Tailored Summary failure non-fatal further down this handler.
type repoFailure struct {
	Repo  string `json:"repo"`
	Stage string `json:"stage"` // "evidence" or "generation"
	Error string `json:"error"`
}

func newRouter(s *server) *gin.Engine {
	r := gin.Default()
	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	// The web UI: three static files, no build step (see web/).
	r.StaticFile("/", s.webDir+"/index.html")
	r.StaticFile("/style.css", s.webDir+"/style.css")
	r.StaticFile("/app.js", s.webDir+"/app.js")

	api := r.Group("/api")
	api.GET("/demo", s.handleDemo)
	api.GET("/profile/:user", s.handleProfile)
	api.GET("/evidence/:owner/:repo", s.handleEvidence)
	api.POST("/rank", s.handleRank)
	api.POST("/generate", s.handleGenerate)
	return r
}

// handleDemo tells the UI whether this server is replaying a recording, so it
// can prefill the recorded inputs and label the output honestly. 404 in a
// normal run.
func (s *server) handleDemo(c *gin.Context) {
	if s.demoMeta == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "not running in demo mode"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"user":        s.demoMeta.User,
		"jd":          s.demoMeta.JD,
		"provider":    s.demoMeta.Provider,
		"model":       s.demoMeta.Model,
		"recorded_at": s.demoMeta.RecordedAt,
	})
}

// handleProfile prefills the Seeker Profile from the GitHub Users API. GitHub
// has no education or phone fields — the UI fills only what this returns, and
// never overwrites a field the Job Seeker already typed.
func (s *server) handleProfile(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()

	info, err := s.users.User(ctx, c.Param("user"))
	switch {
	case errors.Is(err, github.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "github user not found"})
	case err != nil:
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusOK, info)
	}
}

func (s *server) handleEvidence(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
	defer cancel()

	pack, err := s.packs.Build(ctx, c.Param("owner"), c.Param("repo"))
	switch {
	case errors.Is(err, github.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "repository not found"})
	case err != nil:
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusOK, pack)
	}
}

func (s *server) handleRank(c *gin.Context) {
	var req struct {
		User string `json:"user" binding:"required"`
		JD   string `json:"jd" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "body must be JSON with non-empty 'user' and 'jd'"})
		return
	}
	user, jd := s.inputs(req.User, req.JD)

	ctx, cancel := context.WithTimeout(c.Request.Context(), 120*time.Second)
	defer cancel()

	res, err := s.ranker.RankUser(ctx, user, jd)
	switch {
	case errors.Is(err, github.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "github user not found"})
		return
	case err != nil:
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}

	// Preview the Gap Report against the default Featured Repos (top 3); the
	// final report is computed over the Job Seeker's actual selection.
	featured := res.Repos[:min(3, len(res.Repos))]
	c.JSON(http.StatusOK, gin.H{
		"keywords":     res.Keywords,
		"repos":        res.Repos,
		"gaps_preview": rank.Gaps(res.Keywords, featured),
	})
}

// handleGenerate runs the full pipeline: rank → build a pack per Featured Repo
// → generate validated Project Entries → Tailored Summary → Markdown and Gap
// Report. A repo that fails is reported and skipped; only an empty result is
// an error.
func (s *server) handleGenerate(c *gin.Context) {
	var req struct {
		User     string   `json:"user" binding:"required"`
		JD       string   `json:"jd" binding:"required"`
		Repos    []string `json:"repos"`     // optional override of Featured Repos
		MaxRepos int      `json:"max_repos"` // default 3 when Repos is empty
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "body must be JSON with non-empty 'user' and 'jd'"})
		return
	}
	user, jd := s.inputs(req.User, req.JD)

	// Local generation is slow: several minutes per repo is normal, and a
	// validator retry round doubles a repo's cost. Configurable because the
	// ceiling depends entirely on the machine — measured prompt evaluation on
	// a spilling 6GB GPU runs about 85 tokens/second, which puts a three-repo
	// run within sight of the default.
	ctx, cancel := context.WithTimeout(c.Request.Context(), generateTimeout())
	defer cancel()

	res, err := s.ranker.RankUser(ctx, user, jd)
	switch {
	case errors.Is(err, github.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "github user not found"})
		return
	case err != nil:
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}

	if s.recorder != nil {
		s.recorder.WriteMeta(demo.Meta{User: user, JD: jd, Provider: s.provider})
	}

	chosen := chooseRepos(res.Repos, req.Repos, req.MaxRepos)
	if len(chosen) == 0 {
		c.JSON(http.StatusUnprocessableEntity, gin.H{
			"error":    "no repos matched the JD (or the requested repos were not found)",
			"keywords": res.Keywords,
		})
		return
	}

	// A repo is only Featured once it becomes a Project Entry (CONTEXT.md), so
	// the two outputs derived from evidence — Evidenced Skills and the Gap
	// Report — are computed over what the CV actually shows, never over a repo
	// that dropped out along the way.
	var entries []*llm.Entry
	var packs []*evidence.Pack
	var featured []rank.RepoScore
	var failures []repoFailure
	for _, rs := range chosen {
		if err := ctx.Err(); err != nil {
			failures = append(failures, repoFailure{rs.Repo.Name, "evidence", err.Error()})
			continue
		}
		owner := user
		if o, _, ok := strings.Cut(rs.Repo.FullName, "/"); ok && o != "" {
			owner = o
		}
		pack, err := s.packs.Build(ctx, owner, rs.Repo.Name)
		if err != nil {
			log.Printf("evidence for %s failed (continuing with the rest): %v", rs.Repo.Name, err)
			failures = append(failures, repoFailure{rs.Repo.Name, "evidence", err.Error()})
			continue
		}
		entry, err := s.writer.Entry(ctx, pack, jd, res.Keywords)
		if err != nil {
			log.Printf("generation for %s failed (continuing with the rest): %v", rs.Repo.Name, err)
			failures = append(failures, repoFailure{rs.Repo.Name, "generation", err.Error()})
			continue
		}
		entries = append(entries, entry)
		packs = append(packs, pack)
		featured = append(featured, rs)
	}
	if len(entries) == 0 {
		c.JSON(http.StatusBadGateway, gin.H{
			"error":    "every chosen repo failed to produce a Project Entry",
			"failures": failures,
			"keywords": res.Keywords,
		})
		return
	}

	// The Tailored Summary is grounded in the bullets that survived validation.
	// Its failure is non-fatal: the entries above cost minutes of generation and
	// are still worth returning without a summary.
	summary, summaryDropped, err := s.writer.Summary(ctx, packs, entries, jd, res.Keywords)
	if err != nil {
		log.Printf("summary generation failed (continuing without): %v", err)
	}

	if s.recorder != nil {
		if err := s.recorder.Err(); err != nil {
			log.Printf("WARNING: this run was not fully recorded: %v", err)
		}
	}

	gaps := rank.Gaps(res.Keywords, featured)
	c.JSON(http.StatusOK, gin.H{
		"markdown":        llm.RenderMarkdown(summary, entries, gaps),
		"summary":         summary,
		"summary_dropped": summaryDropped,
		"entries":         entries,
		"failures":        failures,
		"skills":          rank.EvidencedSkills(featured),
		"gaps":            gaps,
		"keywords":        res.Keywords,
		"provider":        s.provider,
	})
}

const defaultGenerateTimeout = 30 * time.Minute

// generateTimeout is the ceiling for one full pipeline run, overridable with
// TAILORCV_GENERATE_TIMEOUT (any Go duration, e.g. "90m").
func generateTimeout() time.Duration {
	if d, err := time.ParseDuration(os.Getenv("TAILORCV_GENERATE_TIMEOUT")); err == nil && d > 0 {
		return d
	}
	return defaultGenerateTimeout
}

// inputs resolves the Job Seeker and JD for a request. In demo mode the
// recorded pair always wins: the fixture can only answer the question it
// recorded.
func (s *server) inputs(user, jd string) (string, string) {
	if s.demoMeta != nil {
		return s.demoMeta.User, s.demoMeta.JD
	}
	return user, jd
}

// chooseRepos picks the repos to attempt featuring: the explicit override list
// when given (any score accepted — the Job Seeker outranks the heuristic),
// otherwise the top maxRepos with a non-zero score. They only become Featured
// Repos once they produce a Project Entry.
func chooseRepos(scores []rank.RepoScore, override []string, maxRepos int) []rank.RepoScore {
	if len(override) > 0 {
		want := map[string]bool{}
		for _, name := range override {
			want[strings.ToLower(name)] = true
		}
		var out []rank.RepoScore
		for _, rs := range scores {
			if want[strings.ToLower(rs.Repo.Name)] {
				out = append(out, rs)
			}
		}
		return out
	}
	if maxRepos <= 0 {
		maxRepos = 3
	}
	var out []rank.RepoScore
	for _, rs := range scores {
		if rs.Score > 0 && len(out) < maxRepos {
			out = append(out, rs)
		}
	}
	return out
}

func main() {
	demoMode := flag.Bool("demo", false, "replay the recorded run in -demo-dir: no GitHub token, no model, no waiting")
	demoDir := flag.String("demo-dir", "testdata/demo", "directory holding the recorded run")
	recordTo := flag.String("record", "", "record this run into the given directory, to be replayed with -demo")
	flag.Parse()

	loadDotEnv(".env")

	srv := &server{webDir: "web"}

	if *demoMode {
		fx, err := demo.Load(*demoDir)
		if err != nil {
			log.Fatal(err)
		}
		srv.users, srv.ranker, srv.packs = fx, rank.NewRanker(fx), fx
		srv.writer = llm.NewGenerator(fx)
		srv.provider = fx.Name()
		srv.demoMeta = &fx.Meta
		log.Printf("demo mode: replaying %s recorded %s via %s — inputs are fixed",
			fx.Meta.User, fx.Meta.RecordedAt.Format("2006-01-02"), fx.Meta.Provider)
	} else {
		gh := github.NewClient(os.Getenv("GITHUB_TOKEN"))
		cacheDir := os.Getenv("TAILORCV_CACHE_DIR")
		if cacheDir == "" {
			cacheDir = ".tailorcv/cache"
		}
		provider, err := llm.NewProviderFromEnv()
		if err != nil {
			log.Fatal(err)
		}
		var (
			users userSource  = gh
			src   rank.Source = gh
			packs packSource  = evidence.NewExtractor(gh, evidence.NewCache(cacheDir))
		)
		if *recordTo != "" {
			rec, err := demo.NewRecorder(*recordTo)
			if err != nil {
				log.Fatal(err)
			}
			rgh := rec.GitHub(gh)
			users, src = rgh, rgh
			packs = rec.Packs(packs)
			provider = rec.Provider(provider)
			srv.recorder = rec
			log.Printf("recording this run into %s", *recordTo)
		}
		srv.users, srv.ranker, srv.packs = users, rank.NewRanker(src), packs
		srv.writer = llm.NewGenerator(provider)
		srv.provider = provider.Name()
		log.Printf("LLM provider: %s", srv.provider)
	}

	addr := os.Getenv("TAILORCV_ADDR")
	if addr == "" {
		addr = "localhost:8080"
	}
	log.Printf("TailorCV listening on http://%s", addr)
	if err := newRouter(srv).Run(addr); err != nil {
		log.Fatal(err)
	}
}

// loadDotEnv reads KEY=VALUE lines into the environment without overriding
// variables already set. Kept in-house to avoid a dependency for 20 lines.
func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return // no .env is fine
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" || os.Getenv(key) != "" {
			continue
		}
		os.Setenv(key, strings.Trim(strings.TrimSpace(value), `"`))
	}
}

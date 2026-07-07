// TailorCV server. v1 runs on localhost only (see docs/adr/); for now it
// exposes the Evidence Pack pipeline so packs can be inspected while the
// rank/llm stages are built on top.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/headtomatoes/tailorcv/internal/evidence"
	"github.com/headtomatoes/tailorcv/internal/github"
	"github.com/headtomatoes/tailorcv/internal/llm"
	"github.com/headtomatoes/tailorcv/internal/rank"
)

func main() {
	loadDotEnv(".env")

	gh := github.NewClient(os.Getenv("GITHUB_TOKEN"))
	cacheDir := os.Getenv("TAILORCV_CACHE_DIR")
	if cacheDir == "" {
		cacheDir = ".tailorcv/cache"
	}
	extractor := evidence.NewExtractor(gh, evidence.NewCache(cacheDir))
	ranker := rank.NewRanker(gh)
	provider, err := llm.NewProviderFromEnv()
	if err != nil {
		log.Fatal(err)
	}
	generator := llm.NewGenerator(provider)
	log.Printf("LLM provider: %s", provider.Name())

	r := gin.Default()
	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	// The web UI: three static files, no build step (see web/).
	r.StaticFile("/", "web/index.html")
	r.StaticFile("/style.css", "web/style.css")
	r.StaticFile("/app.js", "web/app.js")

	api := r.Group("/api")

	// Seeker Profile prefill: proxies the GitHub Users API. GitHub has no
	// education or phone fields — the UI fills only what this returns, and
	// never overwrites a field the Job Seeker already typed.
	api.GET("/profile/:user", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
		defer cancel()

		info, err := gh.User(ctx, c.Param("user"))
		switch {
		case errors.Is(err, github.ErrNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": "github user not found"})
		case err != nil:
			c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusOK, info)
		}
	})

	api.GET("/evidence/:owner/:repo", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
		defer cancel()

		pack, err := extractor.Build(ctx, c.Param("owner"), c.Param("repo"))
		switch {
		case errors.Is(err, github.ErrNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": "repository not found"})
		case err != nil:
			c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusOK, pack)
		}
	})

	api.POST("/rank", func(c *gin.Context) {
		var req struct {
			User string `json:"user" binding:"required"`
			JD   string `json:"jd" binding:"required"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "body must be JSON with non-empty 'user' and 'jd'"})
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 120*time.Second)
		defer cancel()

		res, err := ranker.RankUser(ctx, req.User, req.JD)
		switch {
		case errors.Is(err, github.ErrNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": "github user not found"})
			return
		case err != nil:
			c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
			return
		}

		// Preview the Gap Report against the default Featured Repos (top 3);
		// the final report is computed over the user's actual selection.
		featured := res.Repos[:min(3, len(res.Repos))]
		c.JSON(http.StatusOK, gin.H{
			"keywords":     res.Keywords,
			"repos":        res.Repos,
			"gaps_preview": rank.Gaps(res.Keywords, featured),
		})
	})

	// The full pipeline: rank → build packs for the Featured Repos → generate
	// validated Project Entries → render Markdown + Gap Report.
	api.POST("/generate", func(c *gin.Context) {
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
		// Local generation is slow: several minutes per repo is normal.
		ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Minute)
		defer cancel()

		res, err := ranker.RankUser(ctx, req.User, req.JD)
		switch {
		case errors.Is(err, github.ErrNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": "github user not found"})
			return
		case err != nil:
			c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
			return
		}

		featured := selectFeatured(res.Repos, req.Repos, req.MaxRepos)
		if len(featured) == 0 {
			c.JSON(http.StatusUnprocessableEntity, gin.H{
				"error":    "no repos matched the JD (or the requested repos were not found)",
				"keywords": res.Keywords,
			})
			return
		}

		var entries []*llm.Entry
		var packs []*evidence.Pack
		for _, rs := range featured {
			owner := req.User
			if o, _, ok := strings.Cut(rs.Repo.FullName, "/"); ok && o != "" {
				owner = o
			}
			pack, err := extractor.Build(ctx, owner, rs.Repo.Name)
			if err != nil {
				c.JSON(http.StatusBadGateway, gin.H{"error": fmt.Sprintf("evidence for %s: %v", rs.Repo.Name, err)})
				return
			}
			entry, err := generator.Entry(ctx, pack, req.JD, res.Keywords)
			if err != nil {
				c.JSON(http.StatusBadGateway, gin.H{"error": fmt.Sprintf("generation for %s: %v", rs.Repo.Name, err)})
				return
			}
			entries = append(entries, entry)
			packs = append(packs, pack)
		}

		// The Tailored Summary is grounded in the bullets that survived
		// validation. Its failure is non-fatal: the entries above cost minutes
		// of generation and are still worth returning without a summary.
		summary, summaryDropped, err := generator.Summary(ctx, packs, entries, req.JD, res.Keywords)
		if err != nil {
			log.Printf("summary generation failed (continuing without): %v", err)
		}

		gaps := rank.Gaps(res.Keywords, featured)
		c.JSON(http.StatusOK, gin.H{
			"markdown":        llm.RenderMarkdown(summary, entries, gaps),
			"summary":         summary,
			"summary_dropped": summaryDropped,
			"entries":         entries,
			"gaps":            gaps,
			"keywords":        res.Keywords,
			"provider":        provider.Name(),
		})
	})

	addr := os.Getenv("TAILORCV_ADDR")
	if addr == "" {
		addr = "localhost:8080"
	}
	log.Printf("TailorCV listening on http://%s", addr)
	if err := r.Run(addr); err != nil {
		log.Fatal(err)
	}
}

// selectFeatured picks the Featured Repos: the explicit override list when
// given (any score accepted — the Job Seeker outranks the heuristic),
// otherwise the top maxRepos with a non-zero score.
func selectFeatured(scores []rank.RepoScore, override []string, maxRepos int) []rank.RepoScore {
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

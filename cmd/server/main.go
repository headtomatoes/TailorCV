// TailorCV server. v1 runs on localhost only (see docs/adr/); for now it
// exposes the Evidence Pack pipeline so packs can be inspected while the
// rank/llm stages are built on top.
package main

import (
	"bufio"
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/headtomatoes/tailorcv/internal/evidence"
	"github.com/headtomatoes/tailorcv/internal/github"
)

func main() {
	loadDotEnv(".env")

	gh := github.NewClient(os.Getenv("GITHUB_TOKEN"))
	cacheDir := os.Getenv("TAILORCV_CACHE_DIR")
	if cacheDir == "" {
		cacheDir = ".tailorcv/cache"
	}
	extractor := evidence.NewExtractor(gh, evidence.NewCache(cacheDir))

	r := gin.Default()
	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	api := r.Group("/api")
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

	addr := os.Getenv("TAILORCV_ADDR")
	if addr == "" {
		addr = "localhost:8080"
	}
	log.Printf("TailorCV listening on http://%s", addr)
	if err := r.Run(addr); err != nil {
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

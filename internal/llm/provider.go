// Package llm turns Evidence Packs into Project Bullets. All model access
// goes through the Provider interface — Ollama locally by default, the
// Claude API via configuration (docs/adr/0002) — and every generated bullet
// must survive the citation validator before it is shown (docs/adr/0001).
package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// Request is one structured completion: the model must answer with JSON
// conforming to Schema.
type Request struct {
	System      string
	User        string
	Schema      json.RawMessage
	MaxTokens   int
	Temperature float64
}

// Provider is the single seam between TailorCV and any model. Implementations
// must not leak provider-specific behavior to callers.
type Provider interface {
	Name() string
	// Complete returns the model's raw response text, expected to be JSON
	// matching req.Schema (the caller still parses and validates it).
	Complete(ctx context.Context, req Request) (string, error)
}

// NewProviderFromEnv picks the provider by configuration:
//
//	TAILORCV_PROVIDER=ollama (default)  → OLLAMA_HOST, OLLAMA_MODEL, OLLAMA_NUM_CTX
//	TAILORCV_PROVIDER=claude            → ANTHROPIC_API_KEY, TAILORCV_CLAUDE_MODEL
//	TAILORCV_PROVIDER=gemini            → GEMINI_API_KEY, TAILORCV_GEMINI_MODEL
func NewProviderFromEnv() (Provider, error) {
	switch p := strings.ToLower(os.Getenv("TAILORCV_PROVIDER")); p {
	case "", "ollama":
		return NewOllama(os.Getenv("OLLAMA_HOST"), os.Getenv("OLLAMA_MODEL")), nil
	case "claude":
		key := os.Getenv("ANTHROPIC_API_KEY")
		if key == "" {
			return nil, fmt.Errorf("TAILORCV_PROVIDER=claude requires ANTHROPIC_API_KEY")
		}
		return NewClaude(key, os.Getenv("TAILORCV_CLAUDE_MODEL")), nil
	case "gemini":
		key := os.Getenv("GEMINI_API_KEY")
		if key == "" {
			return nil, fmt.Errorf("TAILORCV_PROVIDER=gemini requires GEMINI_API_KEY")
		}
		return NewGemini(key, os.Getenv("TAILORCV_GEMINI_MODEL")), nil
	default:
		return nil, fmt.Errorf("unknown TAILORCV_PROVIDER %q (want ollama, claude, or gemini)", p)
	}
}

// stripFences removes a Markdown code fence if the model wrapped its JSON in
// one (grammar-constrained providers never do; instruction-following ones
// sometimes slip).
func stripFences(s string) string {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "```") {
		return s
	}
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(strings.TrimSpace(s), "```")
	return strings.TrimSpace(s)
}

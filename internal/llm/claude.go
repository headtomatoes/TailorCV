package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	defaultClaudeBaseURL = "https://api.anthropic.com"
	defaultClaudeModel   = "claude-sonnet-5"
)

// Claude is the hosted-API escape hatch (docs/adr/0002): flip
// TAILORCV_PROVIDER=claude if local prose disappoints. The API has no
// grammar-constrained mode here, so schema conformance is by instruction and
// the citation validator remains the enforcement point.
type Claude struct {
	BaseURL    string
	APIKey     string
	Model      string
	HTTPClient *http.Client
}

func NewClaude(apiKey, model string) *Claude {
	if model == "" {
		model = defaultClaudeModel
	}
	return &Claude{
		BaseURL:    defaultClaudeBaseURL,
		APIKey:     apiKey,
		Model:      model,
		HTTPClient: &http.Client{Timeout: 2 * time.Minute},
	}
}

func (c *Claude) Name() string { return "claude/" + c.Model }

func (c *Claude) Complete(ctx context.Context, req Request) (string, error) {
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 2000
	}
	system := req.System
	if len(req.Schema) > 0 {
		system += "\n\nRespond with a single JSON object conforming to this JSON Schema, and nothing else:\n" + string(req.Schema)
	}
	payload, err := json.Marshal(map[string]any{
		"model":       c.Model,
		"max_tokens":  maxTokens,
		"temperature": req.Temperature,
		"system":      system,
		"messages": []map[string]string{
			{"role": "user", "content": req.User},
		},
	})
	if err != nil {
		return "", err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/v1/messages", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", c.APIKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")

	resp, err := c.HTTPClient.Do(httpReq)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", fmt.Errorf("claude: %s: %s", resp.Status, string(msg))
	}
	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", fmt.Errorf("claude: bad response: %w", err)
	}
	for _, block := range out.Content {
		if block.Type == "text" {
			return stripFences(block.Text), nil
		}
	}
	return "", fmt.Errorf("claude: response contained no text block")
}

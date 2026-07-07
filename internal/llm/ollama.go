package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"
)

const (
	defaultOllamaHost  = "http://localhost:11434"
	defaultOllamaModel = "qwen2.5:7b-instruct"
	// 16K context fits an 8B Q4 model in ~6GB VRAM with modest spill; the
	// prompt builder keeps evidence under this budget (see generate.go).
	defaultNumCtx = 16384
)

// Ollama talks to a local Ollama server. The request's Schema is passed as
// the chat "format", so decoding is grammar-constrained: a small model
// physically cannot answer with anything but schema-valid JSON.
type Ollama struct {
	Host       string
	Model      string
	NumCtx     int
	HTTPClient *http.Client
}

func NewOllama(host, model string) *Ollama {
	if host == "" {
		host = defaultOllamaHost
	}
	if model == "" {
		model = defaultOllamaModel
	}
	numCtx := defaultNumCtx
	if v, err := strconv.Atoi(os.Getenv("OLLAMA_NUM_CTX")); err == nil && v > 0 {
		numCtx = v
	}
	return &Ollama{
		Host:   host,
		Model:  model,
		NumCtx: numCtx,
		// Local generation on modest hardware is slow; be patient.
		HTTPClient: &http.Client{Timeout: 10 * time.Minute},
	}
}

func (o *Ollama) Name() string { return "ollama/" + o.Model }

type ollamaChatRequest struct {
	Model    string          `json:"model"`
	Messages []ollamaMessage `json:"messages"`
	Stream   bool            `json:"stream"`
	Format   json.RawMessage `json:"format,omitempty"`
	Options  map[string]any  `json:"options,omitempty"`
}

type ollamaMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func (o *Ollama) Complete(ctx context.Context, req Request) (string, error) {
	body := ollamaChatRequest{
		Model: o.Model,
		Messages: []ollamaMessage{
			{Role: "system", Content: req.System},
			{Role: "user", Content: req.User},
		},
		Stream: false,
		Format: req.Schema,
		Options: map[string]any{
			"temperature": req.Temperature,
			"num_ctx":     o.NumCtx,
		},
	}
	if req.MaxTokens > 0 {
		body.Options["num_predict"] = req.MaxTokens
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, o.Host+"/api/chat", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := o.HTTPClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("ollama unreachable at %s (is Ollama running?): %w", o.Host, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return "", fmt.Errorf("ollama: model %q not available — run: ollama pull %s", o.Model, o.Model)
	}
	if resp.StatusCode >= 400 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", fmt.Errorf("ollama: %s: %s", resp.Status, string(msg))
	}

	var out struct {
		Message ollamaMessage `json:"message"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", fmt.Errorf("ollama: bad response: %w", err)
	}
	return stripFences(out.Message.Content), nil
}

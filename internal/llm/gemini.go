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
	defaultGeminiBaseURL = "https://generativelanguage.googleapis.com"
	defaultGeminiModel   = "gemini-3.1-pro-preview"
)

type Gemini struct {
	BaseURL    string
	APIKey     string
	Model      string
	HTTPClient *http.Client
}

func NewGemini(apiKey, model string) *Gemini {
	if model == "" {
		model = defaultGeminiModel
	}
	return &Gemini{
		BaseURL:    defaultGeminiBaseURL,
		APIKey:     apiKey,
		Model:      model,
		HTTPClient: &http.Client{Timeout: 2 * time.Minute},
	}
}

func (g *Gemini) Name() string { return "gemini/" + g.Model }

func (g *Gemini) Complete(ctx context.Context, req Request) (string, error) {
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 2000
	}

	type part struct {
		Text string `json:"text"`
	}

	type content struct {
		Role  string `json:"role"`
		Parts []part `json:"parts"`
	}

	body := map[string]any{
		"systemInstruction": map[string]any{
			"parts": []part{
				{Text: req.System},
			},
		},
		"contents": []content{
			{
				Role:  "user",
				Parts: []part{{Text: req.User}},
			},
		},
		"generationConfig": map[string]any{
			"temperature":      req.Temperature,
			"maxOutputTokens":  maxTokens,
			"responseMimeType": "application/json",
		},
	}

	// We pass the schema down into the generation config if provided,
	// otherwise just rely on mime type. Gemini supports responseSchema.
	if len(req.Schema) > 0 {
		// Gemini expects an OpenAPI schema object, but it's often easiest to just pass 
		// the JSON schema exactly as a map if we parse it first, or just append it to the system prompt
		// like Claude does.
		// Appending to the system prompt is robust and avoids parsing issues.
		body["systemInstruction"].(map[string]any)["parts"].([]part)[0].Text += "\n\nRespond with a single JSON object conforming to this JSON Schema, and nothing else:\n" + string(req.Schema)
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return "", err
	}

	url := fmt.Sprintf("%s/v1beta/models/%s:generateContent?key=%s", g.BaseURL, g.Model, g.APIKey)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := g.HTTPClient.Do(httpReq)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", fmt.Errorf("gemini: %s: %s", resp.Status, string(msg))
	}

	var out struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", fmt.Errorf("gemini: bad response format: %w", err)
	}

	if len(out.Candidates) == 0 || len(out.Candidates[0].Content.Parts) == 0 {
		return "", fmt.Errorf("gemini: response contained no content parts")
	}

	return stripFences(out.Candidates[0].Content.Parts[0].Text), nil
}

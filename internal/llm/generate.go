package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/headtomatoes/tailorcv/internal/evidence"
	"github.com/headtomatoes/tailorcv/internal/rank"
)

// Bullet is one generated Project Bullet with the Evidence Citations that
// justify it.
type Bullet struct {
	Text      string   `json:"text"`
	Citations []string `json:"citations"`
}

// DroppedBullet records a bullet the validator refused — kept for
// observability so hallucination can be told apart from formatting noise
// (see ADR-0001 consequences).
type DroppedBullet struct {
	Bullet
	Reason string `json:"reason"`
}

// Entry is one Featured Repo's Project Entry: validated bullets plus the
// date range from the repo's lifetime.
type Entry struct {
	RepoName string          `json:"repo_name"`
	HTMLURL  string          `json:"html_url"`
	Start    time.Time       `json:"start"`
	End      time.Time       `json:"end"`
	Bullets  []Bullet        `json:"bullets"`
	Dropped  []DroppedBullet `json:"dropped,omitempty"`
}

// bulletSchema is the JSON schema every provider response must conform to.
// Ollama enforces it by constrained decoding; Claude by instruction.
var bulletSchema = json.RawMessage(`{
	"type": "object",
	"properties": {
		"bullets": {
			"type": "array",
			"items": {
				"type": "object",
				"properties": {
					"text": {"type": "string"},
					"citations": {"type": "array", "items": {"type": "string"}}
				},
				"required": ["text", "citations"]
			}
		}
	},
	"required": ["bullets"]
}`)

const (
	defaultMaxBullets = 5
	// An entry with fewer bullets than this triggers one retry round, feeding
	// the validator's rejection reasons back to the model.
	minBullets       = 3
	maxJDPromptBytes = 4 * 1024
	// Evidence rendered into the prompt is capped so the whole prompt stays
	// well inside the local model's 16K context (~3.5 bytes/token).
	maxEvidencePromptBytes = 48 * 1024
)

type Generator struct {
	Provider   Provider
	MaxBullets int
}

func NewGenerator(p Provider) *Generator {
	return &Generator{Provider: p, MaxBullets: defaultMaxBullets}
}

// Entry generates one Project Entry from an Evidence Pack, tailored to the
// JD. Bullets are validated against the pack before being returned; invalid
// ones land in Entry.Dropped, never in Entry.Bullets.
func (g *Generator) Entry(ctx context.Context, pack *evidence.Pack, jd string, keywords []rank.Hit) (*Entry, error) {
	maxBullets := g.MaxBullets
	if maxBullets <= 0 {
		maxBullets = defaultMaxBullets
	}

	userPrompt := buildUserPrompt(pack, jd, keywords, maxBullets)
	bullets, err := g.complete(ctx, userPrompt, 0.3)
	if err != nil {
		return nil, err
	}
	kept, dropped := Validate(pack, bullets, maxBullets)

	// Feedback round: if validation left the entry thin, tell the model what
	// was refused and why, once. Retry failures are non-fatal — we keep
	// whatever already survived.
	if len(kept) < minBullets && len(dropped) > 0 {
		if retry, err := g.complete(ctx, retryPrompt(userPrompt, dropped, maxBullets-len(kept)), 0.4); err == nil {
			kept2, dropped2 := Validate(pack, dropDuplicates(retry, kept), maxBullets-len(kept))
			kept = append(kept, kept2...)
			dropped = append(dropped, dropped2...)
		}
	}

	return &Entry{
		RepoName: pack.Repo,
		HTMLURL:  pack.HTMLURL,
		Start:    pack.CreatedAt,
		End:      pack.PushedAt,
		Bullets:  kept,
		Dropped:  dedupeDropped(dropped),
	}, nil
}

// complete runs one provider call and parses the schema-shaped response.
func (g *Generator) complete(ctx context.Context, userPrompt string, temperature float64) ([]Bullet, error) {
	raw, err := g.Provider.Complete(ctx, Request{
		System:      systemPrompt,
		User:        userPrompt,
		Schema:      bulletSchema,
		Temperature: temperature,
		MaxTokens:   1200,
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", g.Provider.Name(), err)
	}
	var parsed struct {
		Bullets []Bullet `json:"bullets"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil, fmt.Errorf("%s returned unparseable JSON: %w", g.Provider.Name(), err)
	}
	return parsed.Bullets, nil
}

// retryPrompt appends the validator's verdicts to the original prompt so the
// model can replace its refused bullets instead of repeating the mistakes.
// The wording inside the prompt itself is deliberately left alone: prompt bytes
// are part of a recording's key (docs/adr/0004).
func retryPrompt(userPrompt string, dropped []DroppedBullet, need int) string {
	var b strings.Builder
	b.WriteString(userPrompt)
	b.WriteString("\n\nYOUR PREVIOUS ATTEMPT was checked against the evidence; these bullets were REJECTED:\n")
	for _, d := range dropped {
		fmt.Fprintf(&b, "- REJECTED (%s): %s\n", d.Reason, d.Text)
	}
	fmt.Fprintf(&b, "\nWrite up to %d NEW bullets that avoid these exact problems: claim only technologies visible in the EVIDENCE FILES, cite only paths from FILE TREE, and keep file paths out of the bullet text.\n", need)
	return b.String()
}

// dedupeDropped collapses identical refusals. The retry round re-runs the same
// prompt, so a model that repeats itself gets refused for the same reason twice
// — true, but listing it twice tells the Job Seeker nothing new.
func dedupeDropped(dropped []DroppedBullet) []DroppedBullet {
	seen := map[string]bool{}
	var out []DroppedBullet
	for _, d := range dropped {
		key := strings.ToLower(strings.TrimSpace(d.Text)) + "\x00" + d.Reason
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, d)
	}
	return out
}

// dropDuplicates removes retry bullets that repeat an already-kept bullet.
func dropDuplicates(bullets, kept []Bullet) []Bullet {
	seen := map[string]bool{}
	for _, k := range kept {
		seen[strings.ToLower(strings.TrimSpace(k.Text))] = true
	}
	var out []Bullet
	for _, b := range bullets {
		if !seen[strings.ToLower(strings.TrimSpace(b.Text))] {
			out = append(out, b)
		}
	}
	return out
}

const systemPrompt = `You write CV "Projects" section bullets for a software engineer, based strictly on repository evidence.

Rules, in priority order:
1. TRUTH: every bullet must describe only what the provided evidence files prove. Never claim a skill, tool, metric, or outcome that is not visible in the evidence.
2. CITATIONS: every bullet must cite the file path(s) from the provided FILE TREE that prove it. Cite exact paths, verbatim.
3. TAILORING: prefer accomplishments relevant to the JOB DESCRIPTION, phrased using its vocabulary — but rule 1 always wins. If the JD asks for something the evidence does not show, do not mention it at all.
4. STYLE: one sentence per bullet, active voice, starting with a strong past-tense verb (Designed, Implemented, Built, Architected). Be concrete: name the actual technologies from the evidence. No filler adjectives.
5. CLEAN TEXT: never put file paths, file names, or parenthesized citation lists inside the bullet text — file paths go only in the "citations" JSON array. Never mention one repository's technologies when writing about another.`

func buildUserPrompt(pack *evidence.Pack, jd string, keywords []rank.Hit, maxBullets int) string {
	var b strings.Builder

	fmt.Fprintf(&b, "JOB DESCRIPTION (target):\n%s\n\n", truncate(jd, maxJDPromptBytes))

	if len(keywords) > 0 {
		terms := make([]string, len(keywords))
		for i, h := range keywords {
			terms[i] = h.Term
		}
		fmt.Fprintf(&b, "JD KEY REQUIREMENTS: %s\n\n", strings.Join(terms, ", "))
	}

	fmt.Fprintf(&b, "REPOSITORY: %s", pack.Repo)
	if pack.Description != "" {
		fmt.Fprintf(&b, " — %s", pack.Description)
	}
	b.WriteString("\n")
	if len(pack.Topics) > 0 {
		fmt.Fprintf(&b, "Topics: %s\n", strings.Join(pack.Topics, ", "))
	}
	if len(pack.Languages) > 0 {
		fmt.Fprintf(&b, "Languages (bytes): %s\n", formatLanguages(pack.Languages))
	}
	fmt.Fprintf(&b, "Active: %s to %s\n\n", pack.CreatedAt.Format("Jan 2006"), pack.PushedAt.Format("Jan 2006"))

	b.WriteString("FILE TREE (the only citable paths):\n")
	for _, p := range pack.FileTree {
		b.WriteString(p)
		b.WriteString("\n")
	}
	b.WriteString("\n")

	b.WriteString("EVIDENCE FILES:\n")
	budget := maxEvidencePromptBytes
	for _, f := range pack.Files {
		if budget <= 0 {
			break
		}
		content := truncate(f.Content, min(budget, len(f.Content)))
		budget -= len(content)
		fmt.Fprintf(&b, "--- %s ---\n%s\n\n", f.Path, content)
	}

	fmt.Fprintf(&b, "TASK: Write at most %d CV bullets for this repository, ordered most relevant to the job description first. Every bullet's citations must be exact paths from FILE TREE above.\n", maxBullets)
	return b.String()
}

func formatLanguages(langs map[string]int64) string {
	type lb struct {
		name  string
		bytes int64
	}
	sorted := make([]lb, 0, len(langs))
	for n, v := range langs {
		sorted = append(sorted, lb{n, v})
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].bytes > sorted[j].bytes })
	parts := make([]string, len(sorted))
	for i, l := range sorted {
		parts[i] = fmt.Sprintf("%s=%d", l.name, l.bytes)
	}
	return strings.Join(parts, ", ")
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n[...truncated]"
}

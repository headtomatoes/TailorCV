package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/headtomatoes/tailorcv/internal/evidence"
	"github.com/headtomatoes/tailorcv/internal/rank"
)

// The Tailored Summary (see CONTEXT.md): the CV's opening paragraph,
// generated fresh each run and validated like Project Bullets — plus a check
// unique to summaries, rejecting claims that are unverifiable in principle
// (durations, leadership, scale, seniority; see ADR-0003 amendment). It is
// generated after the Project Entries so it can be grounded in the bullets
// that already survived validation.

var summarySchema = json.RawMessage(`{
	"type": "object",
	"properties": {
		"summary": {"type": "string"}
	},
	"required": ["summary"]
}`)

// Summary generates the Tailored Summary from the validated entries. Failing
// sentences are dropped individually, so the returned summary may be shorter
// than generated — or empty, if nothing survived.
func (g *Generator) Summary(ctx context.Context, packs []*evidence.Pack, entries []*Entry, jd string, keywords []rank.Hit) (string, []DroppedBullet, error) {
	userPrompt := buildSummaryPrompt(entries, jd, keywords)
	text, err := g.completeSummary(ctx, userPrompt, 0.3)
	if err != nil {
		return "", nil, err
	}
	kept, dropped := ValidateSummary(packs, text)

	// Same feedback loop as bullets: one retry carrying the rejection reasons.
	if len(dropped) > 0 {
		if retry, err := g.completeSummary(ctx, retrySummaryPrompt(userPrompt, dropped), 0.4); err == nil {
			kept2, dropped2 := ValidateSummary(packs, retry)
			if len(kept2) > len(kept) {
				kept = kept2
			}
			dropped = append(dropped, dropped2...)
		}
	}
	return strings.Join(kept, " "), dedupeDropped(dropped), nil
}

func (g *Generator) completeSummary(ctx context.Context, userPrompt string, temperature float64) (string, error) {
	raw, err := g.Provider.Complete(ctx, Request{
		System:      summarySystemPrompt,
		User:        userPrompt,
		Schema:      summarySchema,
		Temperature: temperature,
		MaxTokens:   300,
	})
	if err != nil {
		return "", fmt.Errorf("%s: %w", g.Provider.Name(), err)
	}
	var parsed struct {
		Summary string `json:"summary"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return "", fmt.Errorf("%s returned unparseable JSON: %w", g.Provider.Name(), err)
	}
	return strings.TrimSpace(parsed.Summary), nil
}

// ValidateSummary checks the summary sentence by sentence: every tech term
// must be evidenced in at least one Featured Repo's pack (JD-bleed check,
// same as bullets), and no sentence may make an unverifiable claim. Surviving
// sentences are returned in order.
func ValidateSummary(packs []*evidence.Pack, summary string) (kept []string, dropped []DroppedBullet) {
	var ev strings.Builder
	for _, p := range packs {
		ev.WriteString(evidenceText(p))
		ev.WriteString("\n")
	}
	evText := ev.String()

	for _, s := range splitSentences(summary) {
		if kind, match := unverifiableClaim(s); match != "" {
			dropped = append(dropped, DroppedBullet{
				Bullet: Bullet{Text: s},
				Reason: fmt.Sprintf("unverifiable %s claim %q — no public repo can evidence it", kind, match),
			})
			continue
		}
		if term := unsupportedClaim(s, evText); term != "" {
			dropped = append(dropped, DroppedBullet{
				Bullet: Bullet{Text: s},
				Reason: fmt.Sprintf("claims %q but no featured repo shows evidence of it", term),
			})
			continue
		}
		kept = append(kept, s)
	}
	return kept, dropped
}

// unverifiablePatterns bans claims by *kind*, not for missing evidence: these
// are unprovable by any public repo, so no Evidence Pack could ever satisfy
// them. Deliberately narrow — "deployed with Docker Compose" stays allowed
// (evidence-checkable), "deployed to production" does not.
var unverifiablePatterns = []struct {
	kind string
	re   *regexp.Regexp
}{
	{"duration", regexp.MustCompile(`(?i)\b\d+\s*\+?\s*(?:years?|yrs)\b`)},
	{"duration", regexp.MustCompile(`(?i)\byears?\s+of\s+(?:\w+\s+)?experience\b`)},
	{"leadership", regexp.MustCompile(`(?i)\b(?:led|leads|leading)\b`)},
	{"leadership", regexp.MustCompile(`(?i)\bmentor(?:ed|ing|s)?\b`)},
	{"leadership", regexp.MustCompile(`(?i)\bteam\s+of\s+\d+\b`)},
	{"leadership", regexp.MustCompile(`(?i)\bmanag(?:ed|ing|es)\b`)},
	{"scale", regexp.MustCompile(`(?i)\bproduction\b`)},
	{"scale", regexp.MustCompile(`(?i)\breal(?:-|\s+)(?:world\s+)?users\b`)},
	{"scale", regexp.MustCompile(`(?i)\b(?:hundreds|thousands|millions)\s+of\b`)},
	{"scale", regexp.MustCompile(`(?i)\bat\s+scale\b`)},
	{"seniority", regexp.MustCompile(`(?i)\b(?:senior|seasoned|expert|expertise|extensive|proven)\b`)},
}

func unverifiableClaim(sentence string) (kind, match string) {
	for _, p := range unverifiablePatterns {
		if m := p.re.FindString(sentence); m != "" {
			return p.kind, m
		}
	}
	return "", ""
}

// splitSentences cuts on ., ! or ? followed by whitespace (or end of text) —
// enough for summary prose, and safe for terms like "Node.js" where the dot
// has no trailing space.
func splitSentences(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if (s[i] == '.' || s[i] == '!' || s[i] == '?') &&
			(i+1 == len(s) || s[i+1] == ' ' || s[i+1] == '\n' || s[i+1] == '\t') {
			if sent := strings.TrimSpace(s[start : i+1]); sent != "" {
				out = append(out, sent)
			}
			start = i + 1
		}
	}
	if rest := strings.TrimSpace(s[start:]); rest != "" {
		out = append(out, rest)
	}
	return out
}

const summarySystemPrompt = `You write the short opening summary of a software engineer's CV, based strictly on the validated project bullets provided.

Rules, in priority order:
1. TRUTH: mention only technologies and accomplishments that appear in the PROJECT BULLETS below. They have already been verified against the repositories; nothing outside them is usable.
2. NO UNVERIFIABLE CLAIMS: never state years of experience, durations, leadership ("led", "mentored", "team of N"), production or user-scale claims, or seniority words ("senior", "expert", "extensive", "proven"). Public repositories cannot prove these; any sentence containing one will be deleted.
3. TAILORING: emphasize what the JOB DESCRIPTION asks for, in its vocabulary — but rule 1 always wins.
4. STYLE: 2–3 sentences, no first person ("I", "my"), no filler adjectives, concrete technology names. Example shape: "Computer science student building backend services in Go and Java, with projects covering gRPC APIs, PostgreSQL, and Docker-based deployment."`

func buildSummaryPrompt(entries []*Entry, jd string, keywords []rank.Hit) string {
	var b strings.Builder

	fmt.Fprintf(&b, "JOB DESCRIPTION (target):\n%s\n\n", truncate(jd, maxJDPromptBytes))

	if len(keywords) > 0 {
		terms := make([]string, len(keywords))
		for i, h := range keywords {
			terms[i] = h.Term
		}
		fmt.Fprintf(&b, "JD KEY REQUIREMENTS: %s\n\n", strings.Join(terms, ", "))
	}

	b.WriteString("PROJECT BULLETS (verified — the only usable claims):\n")
	for _, e := range entries {
		fmt.Fprintf(&b, "%s:\n", e.RepoName)
		for _, bl := range e.Bullets {
			fmt.Fprintf(&b, "- %s\n", bl.Text)
		}
	}

	b.WriteString("\nTASK: Write the CV's opening summary (2-3 sentences) for this job, using only the verified bullets above.\n")
	return b.String()
}

func retrySummaryPrompt(userPrompt string, dropped []DroppedBullet) string {
	var b strings.Builder
	b.WriteString(userPrompt)
	b.WriteString("\n\nYOUR PREVIOUS ATTEMPT was checked; these sentences were REJECTED:\n")
	for _, d := range dropped {
		fmt.Fprintf(&b, "- REJECTED (%s): %s\n", d.Reason, d.Text)
	}
	b.WriteString("\nWrite the summary again avoiding these exact problems: no unverifiable claims of any kind, and name only technologies from the PROJECT BULLETS.\n")
	return b.String()
}

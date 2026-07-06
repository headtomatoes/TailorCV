package llm

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/headtomatoes/tailorcv/internal/evidence"
	"github.com/headtomatoes/tailorcv/internal/rank"
)

// Validate enforces ADR-0001 in code. A bullet is kept only if:
//
//  1. it has at least one citation and EVERY cited path exists in the
//     Evidence Pack's file tree — a model that invents one path may have
//     invented the claim;
//  2. its text contains no file paths — citations belong in the citations
//     array, not in CV prose (a trailing "(a.go, b.md)" list is stripped
//     rather than fatal);
//  3. every recognizable tech term in its text is evidenced somewhere in the
//     pack — this catches JD-keyword bleed, where the model attributes a JD
//     technology to a repo that never used it. The bullet cites real files,
//     so only checking the claim's *words* against the pack exposes the lie.
//
// Dropped bullets are returned with reasons so hallucination can be
// distinguished from formatting noise.
func Validate(pack *evidence.Pack, bullets []Bullet, max int) (kept []Bullet, dropped []DroppedBullet) {
	evText := evidenceText(pack)

	for _, b := range bullets {
		b.Citations = dedupe(b.Citations)
		b.Text = cleanText(strings.TrimSpace(b.Text), b.Citations)

		switch {
		case b.Text == "":
			dropped = append(dropped, DroppedBullet{b, "empty text"})
		case len(b.Citations) == 0:
			dropped = append(dropped, DroppedBullet{b, "no citations"})
		default:
			if bad := firstMissing(pack, b.Citations); bad != "" {
				dropped = append(dropped, DroppedBullet{b, fmt.Sprintf("cites nonexistent file %q", bad)})
				continue
			}
			if p := pathInText(b.Text, b.Citations); p != "" {
				dropped = append(dropped, DroppedBullet{b, fmt.Sprintf("file path %q inside bullet text", p)})
				continue
			}
			if term := unsupportedClaim(b.Text, evText); term != "" {
				dropped = append(dropped, DroppedBullet{b, fmt.Sprintf("claims %q but the repo shows no evidence of it", term)})
				continue
			}
			if len(kept) < max {
				kept = append(kept, b)
			} else {
				dropped = append(dropped, DroppedBullet{b, "over bullet limit"})
			}
		}
	}
	return kept, dropped
}

// evidenceText is everything the pack knows about the repo, as one searchable
// string: the universe a bullet's tech-term claims are checked against.
func evidenceText(pack *evidence.Pack) string {
	var b strings.Builder
	b.WriteString(pack.Description)
	b.WriteString("\n")
	for _, t := range pack.Topics {
		b.WriteString(strings.ReplaceAll(t, "-", " "))
		b.WriteString("\n")
	}
	for lang := range pack.Languages {
		b.WriteString(lang)
		b.WriteString("\n")
	}
	for _, p := range pack.FileTree {
		b.WriteString(p)
		b.WriteString("\n")
	}
	for _, f := range pack.Files {
		b.WriteString(f.Content)
		b.WriteString("\n")
	}
	return b.String()
}

// unsupportedClaim returns the first tech term claimed in the bullet text
// that the Evidence Pack cannot support ("" when all claims are grounded).
// Generic architectural terms (REST, OOP) are exempt: a repo can embody them
// without their name appearing in any file.
func unsupportedClaim(text, evText string) string {
	for _, h := range rank.ExtractKeywords(text) {
		if rank.RequiresEvidence(h.Term) && !rank.TermMatchesText(h.Term, evText) {
			return h.Term
		}
	}
	return ""
}

var trailingParens = regexp.MustCompile(`\s*\(([^()]*)\)\s*\.?\s*$`)

// cleanText strips a trailing parenthesized citation list the model may have
// appended despite instructions ("... builds (go.mod, README.md)").
func cleanText(text string, citations []string) string {
	m := trailingParens.FindStringSubmatch(text)
	if m == nil {
		return text
	}
	for _, c := range citations {
		if strings.Contains(m[1], c) || strings.Contains(m[1], path.Base(c)) {
			t := strings.TrimSpace(trailingParens.ReplaceAllString(text, ""))
			if t != "" && !strings.HasSuffix(t, ".") {
				t += "."
			}
			return t
		}
	}
	return text
}

// pathInText reports a cited path that still appears verbatim in the bullet
// text after cleanup (e.g. "as detailed in `cmd/main.go`" mid-sentence).
func pathInText(text string, citations []string) string {
	for _, c := range citations {
		if strings.Contains(text, c) {
			return c
		}
	}
	return ""
}

func firstMissing(pack *evidence.Pack, citations []string) string {
	for _, c := range citations {
		if !citationOK(pack, c) {
			return c
		}
	}
	return ""
}

// citationOK accepts an exact file from the tree, or a directory citation
// (with or without a trailing "/" or "/*") that actually contains files —
// models often cite "src/controller/*" for a claim spanning a package, and
// that is still verifiable evidence.
func citationOK(pack *evidence.Pack, c string) bool {
	if pack.HasFile(c) {
		return true
	}
	dir := strings.TrimSuffix(strings.TrimSuffix(c, "*"), "/")
	return pack.HasPathPrefix(dir)
}

func dedupe(ss []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range ss {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

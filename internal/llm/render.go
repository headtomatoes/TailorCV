package llm

import (
	"fmt"
	"strings"

	"github.com/headtomatoes/tailorcv/internal/rank"
)

// RenderMarkdown produces the paste-ready CV section — Tailored Summary (when
// one survived validation) then Projects — followed by the Gap Report, which
// is advice about the CV and is explicitly marked as not being part of it.
func RenderMarkdown(summary string, entries []*Entry, gaps []rank.Gap) string {
	var b strings.Builder

	if summary != "" {
		fmt.Fprintf(&b, "## Summary\n%s\n\n", summary)
	}

	for i, e := range entries {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "## %s  (%s – %s)\n", e.RepoName, e.Start.Format("Jan 2006"), e.End.Format("Jan 2006"))
		if e.HTMLURL != "" {
			fmt.Fprintf(&b, "%s\n", e.HTMLURL)
		}
		for _, bullet := range e.Bullets {
			fmt.Fprintf(&b, "- %s\n", bullet.Text)
		}
	}

	if len(gaps) > 0 {
		b.WriteString("\n---\n### Gap Report (not for your CV)\n")
		b.WriteString("JD requirements with no evidence in the featured repos:\n")
		for _, g := range gaps {
			if len(g.Adjacent) == 0 {
				fmt.Fprintf(&b, "- **%s** — no evidence found.\n", g.Term)
				continue
			}
			adj := make([]string, len(g.Adjacent))
			for i, m := range g.Adjacent {
				adj[i] = fmt.Sprintf("%s (in %s)", m.Term, m.Repo)
			}
			fmt.Fprintf(&b, "- **%s** — no direct evidence; closest adjacent: %s.\n", g.Term, strings.Join(adj, ", "))
		}
	}
	return b.String()
}

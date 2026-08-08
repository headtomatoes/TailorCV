package rank

// Gap is one JD keyword with no evidence in any Featured Repo. Adjacent holds
// the best matches for the term's Related lexicon entries — the "closest
// adjacent evidence" a Gap Report shows instead of tempting exaggeration.
type Gap struct {
	Term     string  `json:"term"`
	Display  string  `json:"display"`
	Adjacent []Match `json:"adjacent,omitempty"`
}

// Gaps reports the JD keywords unevidenced across the given (typically
// Featured) repos. Deterministic by construction: it reuses the ranking
// matches rather than re-deciding anything.
func Gaps(keywords []Hit, featured []RepoScore) []Gap {
	best := map[string]Match{}
	for _, rs := range featured {
		for _, m := range rs.Matched {
			if b, ok := best[m.Term]; !ok || m.Confidence > b.Confidence {
				best[m.Term] = m
			}
		}
	}

	var gaps []Gap
	for _, h := range keywords {
		if _, ok := best[h.Term]; ok {
			continue
		}
		g := Gap{Term: h.Term, Display: DisplayName(h.Term)}
		if e := entryFor(h.Term); e != nil {
			for _, rel := range e.Related {
				if m, ok := best[rel]; ok {
					g.Adjacent = append(g.Adjacent, m)
				}
			}
		}
		gaps = append(gaps, g)
	}
	return gaps
}

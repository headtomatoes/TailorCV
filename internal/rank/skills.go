package rank

// minSkillConfidence is the evidence bar a JD keyword must clear before it may
// appear as an Evidenced Skill: README-level or better. A trace language
// (confTraceLanguage) is usually vendored dependency code rather than the Job
// Seeker's own work, so it never earns a skill — see docs/adr/0005.
const minSkillConfidence = confReadme

// EvidencedSkills lists the JD keywords the Featured Repos genuinely evidence,
// ready for the CV's Skills line. Order follows the ranking — best repo first,
// and within a repo the lexicon order that ScoreRepo already walked — so the
// skills the JD weighted most heavily lead.
//
// This is a claim source on a real CV, so it is derived rather than generated:
// it reuses ranking's own Match records and invents nothing. Nothing here can
// name a technology that scoring did not already find evidence for.
func EvidencedSkills(featured []RepoScore) []string {
	seen := map[string]bool{}
	var out []string
	for _, rs := range featured {
		for _, m := range rs.Matched {
			if m.Confidence < minSkillConfidence || seen[m.Term] {
				continue
			}
			seen[m.Term] = true
			out = append(out, DisplayName(m.Term))
		}
	}
	return out
}

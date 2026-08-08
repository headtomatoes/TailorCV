package rank

import (
	"strings"
	"testing"

	gh "github.com/headtomatoes/tailorcv/internal/github"
)

func repoScore(name string, matches ...Match) RepoScore {
	return RepoScore{Repo: gh.RepoInfo{Name: name}, Matched: matches}
}

func match(term string, conf float64) Match {
	return Match{Term: term, Confidence: conf}
}

func TestEvidencedSkillsRequiresReadmeLevelEvidence(t *testing.T) {
	got := EvidencedSkills([]RepoScore{repoScore("api",
		match("go", confLanguage),
		match("grpc", confTopic),
		match("docker", confNameDesc),
		match("redis", confReadme),
		match("python", confTraceLanguage), // vendored dependency code
	)})

	want := []string{"Go", "gRPC", "Docker", "Redis"}
	assertSkills(t, got, want)
}

// A trace language is the one case the threshold exists for: GitHub counts the
// bytes, but they are somebody else's code.
func TestEvidencedSkillsExcludesTraceLanguagesOnly(t *testing.T) {
	got := EvidencedSkills([]RepoScore{repoScore("api", match("java", confTraceLanguage))})
	if len(got) != 0 {
		t.Fatalf("trace-language evidence must not earn a skill, got %v", got)
	}
}

func TestEvidencedSkillsDedupesAcrossRepos(t *testing.T) {
	got := EvidencedSkills([]RepoScore{
		repoScore("api", match("go", confLanguage), match("docker", confReadme)),
		repoScore("cli", match("docker", confLanguage), match("linux", confReadme)),
	})
	assertSkills(t, got, []string{"Go", "Docker", "Linux"})
}

// The Skills line leads with what the best-ranked repo proves, because that is
// the repo the JD matched most strongly.
func TestEvidencedSkillsFollowsRankingOrder(t *testing.T) {
	got := EvidencedSkills([]RepoScore{
		repoScore("best", match("kubernetes", confTopic)),
		repoScore("second", match("go", confLanguage)),
	})
	assertSkills(t, got, []string{"Kubernetes", "Go"})
}

func TestEvidencedSkillsEmptyWithoutFeaturedRepos(t *testing.T) {
	if got := EvidencedSkills(nil); got != nil {
		t.Fatalf("want nil, got %v", got)
	}
}

// The lexicon is the only place a technology's name is spelled, so skills come
// out CV-ready rather than as canonical lowercase terms.
func TestEvidencedSkillsUseLexiconDisplayNames(t *testing.T) {
	got := EvidencedSkills([]RepoScore{repoScore("api",
		match("grpc", confTopic),
		match("postgresql", confReadme),
		match("ci/cd", confReadme),
		match("ebpf", confReadme),
	)})
	assertSkills(t, got, []string{"gRPC", "PostgreSQL", "CI/CD", "eBPF"})
}

func TestDisplayNameFallsBackToTitleCase(t *testing.T) {
	for term, want := range map[string]string{
		"docker":  "Docker",
		"grpc":    "gRPC",
		"ebpf":    "eBPF",
		"unknown": "Unknown", // not in the lexicon at all
		"":        "",
	} {
		if got := DisplayName(term); got != want {
			t.Errorf("DisplayName(%q) = %q, want %q", term, got, want)
		}
	}
}

func assertSkills(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("skills = %v, want %v", got, want)
	}
}

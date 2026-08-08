package rank

import "testing"

func hitMap(text string) map[string]int {
	out := map[string]int{}
	for _, h := range ExtractKeywords(text) {
		out[h.Term] = h.Count
	}
	return out
}

func TestExtractKeywordsFindsCommonJDTerms(t *testing.T) {
	jd := `We are looking for a backend engineer with strong Go experience.
	You will build microservices communicating over gRPC and REST APIs,
	deployed with Docker and Kubernetes (k8s). CI/CD via GitHub Actions.
	PostgreSQL or MySQL knowledge required. Agile team.`

	hits := hitMap(jd)
	for term, wantMin := range map[string]int{
		"go": 1, "microservices": 1, "grpc": 1, "rest": 1,
		"docker": 1, "kubernetes": 2, "ci/cd": 2,
		"postgresql": 1, "mysql": 1, "agile": 1,
	} {
		if hits[term] < wantMin {
			t.Errorf("term %q: want count >= %d, got %d", term, wantMin, hits[term])
		}
	}
}

func TestExtractKeywordsWordBoundaries(t *testing.T) {
	cases := []struct {
		text string
		term string
		want bool
	}{
		{"we go to market fast", "go", false}, // lowercase "go" is a verb
		{"Senior Go developer", "go", true},   // capitalized language name
		{"experience with Golang services", "go", true},
		{"Java and JavaScript required", "java", true},
		{"JavaScript only", "java", false}, // no boundary match inside "JavaScript"
		{"modern C++ codebase", "c++", true},
		{"REST APIs", "rest", true},
		{"you can rest assured", "rest", false}, // lowercase "rest" is prose
		{"manage user IDs in the database", "intrusion detection", false},
		{"Snort IDS deployment", "intrusion detection", true},
		{"express interest in the role", "express", false}, // only express.js counts
		{"Express.js backend", "express", true},
		{"spring-boot topic style", "spring", true}, // space alias matches hyphen
		{"XDP programs attached to the NIC", "ebpf", true},
		{"loads an eBPF program", "ebpf", true},
		{"bpf/xdp_prog.c", "ebpf", true}, // kernel code names itself bpf
		{"Grafana dashboards over InfluxDB", "observability", true},
		{"monitoring the rollout", "observability", true},
	}
	for _, c := range cases {
		got := hitMap(c.text)[c.term] > 0
		if got != c.want {
			t.Errorf("text %q term %q: want %v, got %v", c.text, c.term, c.want, got)
		}
	}
}

func TestExtractKeywordsEmptyForNonTechText(t *testing.T) {
	if hits := ExtractKeywords("We value teamwork and clear communication."); len(hits) != 0 {
		t.Errorf("want no hits, got %v", hits)
	}
}

func TestLexiconRelatedTermsExist(t *testing.T) {
	compiled()
	for _, e := range lexicon {
		for _, rel := range e.Related {
			if byTerm[rel] == nil {
				t.Errorf("entry %q relates to unknown term %q", e.Term, rel)
			}
		}
	}
}

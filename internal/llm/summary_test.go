package llm

import (
	"context"
	"strings"
	"testing"

	"github.com/headtomatoes/tailorcv/internal/evidence"
)

// --- ValidateSummary ---

func TestValidateSummaryDropsUnverifiableClaimsByKind(t *testing.T) {
	packs := []*evidence.Pack{testPack()}
	cases := []struct {
		sentence string
		kind     string
	}{
		{"CS student with 3+ years of backend experience.", "duration"},
		{"Brings years of professional experience in Go.", "duration"},
		{"Led development of several gRPC services.", "leadership"},
		{"Mentored teammates while building the platform.", "leadership"},
		{"Managed a team of 5 engineers.", "leadership"},
		{"Built production systems in Go.", "scale"},
		{"Services used by thousands of readers.", "scale"},
		{"Operates gRPC APIs at scale.", "scale"},
		{"Senior engineer with deep Go knowledge.", "seniority"},
		{"Proven track record in backend work.", "seniority"},
	}
	for _, c := range cases {
		kept, dropped := ValidateSummary(packs, c.sentence)
		if len(kept) != 0 || len(dropped) != 1 {
			t.Errorf("%q: want dropped, got kept=%v dropped=%v", c.sentence, kept, dropped)
			continue
		}
		if !strings.Contains(dropped[0].Reason, "unverifiable "+c.kind) {
			t.Errorf("%q: reason %q must name kind %q", c.sentence, dropped[0].Reason, c.kind)
		}
	}
}

func TestValidateSummaryDropsJDBleedButKeepsGroundedSentences(t *testing.T) {
	packs := []*evidence.Pack{testPack()} // Go + gRPC evidence, no Spring anywhere
	summary := "Computer science student building backend services in Go. " +
		"Experienced with Spring Boot microservices. " +
		"Projects cover gRPC APIs and JWT authentication."

	kept, dropped := ValidateSummary(packs, summary)
	if len(kept) != 2 {
		t.Fatalf("want the two grounded sentences kept, got %v", kept)
	}
	if len(dropped) != 1 || !strings.Contains(dropped[0].Reason, `claims "spring"`) {
		t.Fatalf("Spring sentence must be dropped as JD bleed, got %+v", dropped)
	}
	if !strings.Contains(kept[1], "gRPC") {
		t.Errorf("sentence order must be preserved, got %v", kept)
	}
}

func TestValidateSummaryAllowsEvidenceCheckableDeploymentClaims(t *testing.T) {
	// "deployed with Docker" is evidence-checkable and must pass;
	// "deployed to production" is unverifiable in principle and must not.
	packs := []*evidence.Pack{testPack()}
	kept, _ := ValidateSummary(packs, "Deployed services with Docker.")
	if len(kept) != 1 {
		t.Errorf("Docker deployment claim is evidenced and must be kept, got %v", kept)
	}
	kept, dropped := ValidateSummary(packs, "Deployed services to production.")
	if len(kept) != 0 || len(dropped) != 1 {
		t.Errorf("production claim must be dropped, got kept=%v", kept)
	}
}

func TestSplitSentencesIsDotSafeForTechTerms(t *testing.T) {
	got := splitSentences("Builds APIs in Node.js and Go. Ships with Docker!")
	if len(got) != 2 || got[0] != "Builds APIs in Node.js and Go." || got[1] != "Ships with Docker!" {
		t.Fatalf("got %#v", got)
	}
}

// --- Generator.Summary ---

func TestGeneratorSummaryRetriesWithFeedbackAndDropsSurvivingLies(t *testing.T) {
	fp := &fakeProvider{responses: []string{
		`{"summary": "Senior engineer with 5 years of experience. Builds gRPC services in Go."}`,
		// Retry fixes seniority but still sneaks in an unevidenced tech term.
		`{"summary": "Builds gRPC services in Go. Experienced with Kubernetes deployments."}`,
	}}
	gen := NewGenerator(fp)

	entries := []*Entry{{RepoName: "mangahub", Bullets: []Bullet{
		{Text: "Built gRPC services in Go.", Citations: []string{"go.mod"}},
	}}}
	summary, dropped, err := gen.Summary(context.Background(), []*evidence.Pack{testPack()}, entries, "Go gRPC", nil)
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if len(fp.calls) != 2 || !strings.Contains(fp.calls[1].User, "REJECTED") {
		t.Fatalf("want one retry carrying rejections, got %d calls", len(fp.calls))
	}
	if summary != "Builds gRPC services in Go." {
		t.Errorf("only the grounded sentence may survive, got %q", summary)
	}
	if len(dropped) < 2 {
		t.Errorf("both rounds' rejections must be observable, got %+v", dropped)
	}
	// The prompt grounds the model in validated bullets only.
	if !strings.Contains(fp.calls[0].User, "Built gRPC services in Go.") {
		t.Error("summary prompt must contain the validated bullets")
	}
}

func TestGeneratorSummaryNoRetryWhenClean(t *testing.T) {
	fp := &fakeProvider{responses: []string{
		`{"summary": "Computer science student building gRPC services in Go."}`,
	}}
	gen := NewGenerator(fp)
	summary, dropped, err := gen.Summary(context.Background(), []*evidence.Pack{testPack()}, nil, "Go", nil)
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if len(fp.calls) != 1 {
		t.Errorf("clean summary must not retry, got %d calls", len(fp.calls))
	}
	if summary == "" || len(dropped) != 0 {
		t.Errorf("got summary=%q dropped=%+v", summary, dropped)
	}
}

package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/headtomatoes/tailorcv/internal/evidence"
	"github.com/headtomatoes/tailorcv/internal/rank"
)

func testPack() *evidence.Pack {
	return &evidence.Pack{
		Owner:       "headtomatoes",
		Repo:        "mangahub",
		Description: "distributed manga platform",
		Topics:      []string{"grpc"},
		HTMLURL:     "https://github.com/headtomatoes/mangahub",
		CreatedAt:   time.Date(2025, 10, 1, 0, 0, 0, 0, time.UTC),
		PushedAt:    time.Date(2025, 12, 25, 0, 0, 0, 0, time.UTC),
		Languages:   map[string]int64{"Go": 600000},
		FileTree:    []string{"Dockerfile", "README.md", "go.mod", "internal/auth/jwt.go"},
		Files: []evidence.File{
			{Path: "README.md", Content: "# MangaHub\nSix microservices over gRPC."},
			{Path: "go.mod", Content: "module mangahub\nrequire google.golang.org/grpc v1.60.0"},
		},
	}
}

// --- Validate ---

func TestValidateKeepsOnlyFullyCitedBullets(t *testing.T) {
	pack := testPack()
	bullets := []Bullet{
		{Text: "Implemented JWT auth.", Citations: []string{"internal/auth/jwt.go"}},
		{Text: "Deployed on Kubernetes.", Citations: []string{"k8s/deployment.yaml"}}, // hallucinated path
		{Text: "Did great work.", Citations: nil},                                     // uncited
		{Text: "Built gRPC services.", Citations: []string{"go.mod", "missing.go"}},   // one bad citation poisons it
		{Text: "", Citations: []string{"go.mod"}},                                     // empty text
	}

	kept, dropped := Validate(pack, bullets, 5)
	if len(kept) != 1 || kept[0].Text != "Implemented JWT auth." {
		t.Fatalf("want exactly the fully-cited bullet kept, got %+v", kept)
	}
	if len(dropped) != 4 {
		t.Fatalf("want 4 dropped, got %d: %+v", len(dropped), dropped)
	}
	reasons := map[string]string{}
	for _, d := range dropped {
		reasons[d.Text] = d.Reason
	}
	if !strings.Contains(reasons["Deployed on Kubernetes."], "k8s/deployment.yaml") {
		t.Errorf("drop reason must name the invented path, got %q", reasons["Deployed on Kubernetes."])
	}
	if reasons["Did great work."] != "no citations" {
		t.Errorf("uncited bullet reason = %q", reasons["Did great work."])
	}
}

func TestValidateStripsTrailingCitationList(t *testing.T) {
	kept, _ := Validate(testPack(), []Bullet{{
		Text:      "Built gRPC services in Go (go.mod, README.md).",
		Citations: []string{"go.mod", "README.md"},
	}}, 5)
	if len(kept) != 1 || kept[0].Text != "Built gRPC services in Go." {
		t.Errorf("trailing citation list must be stripped, got %+v", kept)
	}
}

func TestValidateDropsInlinePathMentions(t *testing.T) {
	_, dropped := Validate(testPack(), []Bullet{{
		Text:      "Implemented auth, as detailed in internal/auth/jwt.go, for the API.",
		Citations: []string{"internal/auth/jwt.go"},
	}}, 5)
	if len(dropped) != 1 || !strings.Contains(dropped[0].Reason, "internal/auth/jwt.go") {
		t.Errorf("mid-sentence path must drop the bullet, got %+v", dropped)
	}
}

func TestValidateDropsJDKeywordBleed(t *testing.T) {
	// The pack is a Go/gRPC repo; a bullet claiming Spring Boot cites a real
	// file, so only the term-consistency check can catch the lie.
	bullets := []Bullet{
		{Text: "Built a RESTful backend using Go with Spring Boot integration.", Citations: []string{"go.mod"}},
		{Text: "Integrated CI/CD pipelines for automated deployment.", Citations: []string{"go.mod"}},
		{Text: "Designed gRPC microservices in Go.", Citations: []string{"go.mod"}},
	}
	kept, dropped := Validate(testPack(), bullets, 5)

	if len(kept) != 1 || !strings.Contains(kept[0].Text, "gRPC") {
		t.Fatalf("only the evidenced bullet may survive, got %+v", kept)
	}
	reasons := map[string]bool{}
	for _, d := range dropped {
		reasons[d.Reason] = true
	}
	if !reasons[`claims "spring" but the repo shows no evidence of it`] {
		t.Errorf("spring bleed not caught: %+v", dropped)
	}
	if !reasons[`claims "ci/cd" but the repo shows no evidence of it`] {
		t.Errorf("ci/cd bleed not caught: %+v", dropped)
	}
}

func TestValidateExemptsGenericArchitecturalTerms(t *testing.T) {
	// testPack has no literal "REST" anywhere, but a claim of RESTful APIs is
	// an architectural description, not a named technology — it must survive
	// as long as its named technologies (Go) are evidenced.
	kept, dropped := Validate(testPack(), []Bullet{
		{Text: "Exposed RESTful APIs from the Go services.", Citations: []string{"go.mod"}},
	}, 5)
	if len(kept) != 1 {
		t.Errorf("generic REST claim must not require literal evidence, dropped as %+v", dropped)
	}
}

func TestValidateEnforcesBulletLimit(t *testing.T) {
	pack := testPack()
	var bullets []Bullet
	for i := 0; i < 7; i++ {
		bullets = append(bullets, Bullet{Text: "Valid bullet.", Citations: []string{"go.mod"}})
	}
	kept, dropped := Validate(pack, bullets, 3)
	if len(kept) != 3 {
		t.Errorf("want 3 kept, got %d", len(kept))
	}
	over := 0
	for _, d := range dropped {
		if d.Reason == "over bullet limit" {
			over++
		}
	}
	if over != 4 {
		t.Errorf("want 4 dropped over limit, got %d", over)
	}
}

func TestValidateDedupesCitations(t *testing.T) {
	kept, _ := Validate(testPack(), []Bullet{
		{Text: "x", Citations: []string{"go.mod", "go.mod", " go.mod "}},
	}, 5)
	if len(kept) != 1 || len(kept[0].Citations) != 1 {
		t.Errorf("citations must be deduped, got %+v", kept)
	}
}

// --- Generator with a fake provider ---

type fakeProvider struct {
	responses []string  // consumed in order; the last repeats if exhausted
	calls     []Request // records every request for assertions
}

func (f *fakeProvider) Name() string { return "fake" }
func (f *fakeProvider) Complete(ctx context.Context, req Request) (string, error) {
	f.calls = append(f.calls, req)
	i := len(f.calls) - 1
	if i >= len(f.responses) {
		i = len(f.responses) - 1
	}
	return f.responses[i], nil
}

func TestGeneratorEntryValidatesAndAssembles(t *testing.T) {
	fp := &fakeProvider{responses: []string{`{"bullets": [
		{"text": "Designed six Go microservices communicating over gRPC.", "citations": ["go.mod", "README.md"]},
		{"text": "Deployed the fleet to AWS EKS.", "citations": ["infra/eks.tf"]}
	]}`, `{"bullets": []}`}}
	gen := NewGenerator(fp)

	jd := "Go backend engineer, gRPC and Docker."
	entry, err := gen.Entry(context.Background(), testPack(), jd, rank.ExtractKeywords(jd))
	if err != nil {
		t.Fatalf("Entry: %v", err)
	}

	if len(entry.Bullets) != 1 || !strings.Contains(entry.Bullets[0].Text, "gRPC") {
		t.Fatalf("want the cited bullet kept, got %+v", entry.Bullets)
	}
	if len(entry.Dropped) != 1 || !strings.Contains(entry.Dropped[0].Reason, "infra/eks.tf") {
		t.Errorf("hallucinated bullet must be dropped with the path named, got %+v", entry.Dropped)
	}
	if entry.RepoName != "mangahub" || entry.Start.Year() != 2025 {
		t.Errorf("entry metadata wrong: %+v", entry)
	}

	// The prompt must ground the model: evidence content, citable tree, and JD.
	for _, want := range []string{
		"Six microservices over gRPC", // README content
		"internal/auth/jwt.go",        // file tree path
		"Go backend engineer",         // the JD itself
		"grpc",                        // extracted keyword
	} {
		if !strings.Contains(fp.calls[0].User, want) {
			t.Errorf("prompt missing %q", want)
		}
	}
	if len(fp.calls[0].Schema) == 0 || !strings.Contains(string(fp.calls[0].Schema), "citations") {
		t.Error("schema must be passed to the provider")
	}
}

func TestGeneratorRejectsUnparseableResponse(t *testing.T) {
	gen := NewGenerator(&fakeProvider{responses: []string{"I'd be happy to help with bullets!"}})
	if _, err := gen.Entry(context.Background(), testPack(), "jd", nil); err == nil {
		t.Fatal("non-JSON response must be an error")
	}
}

func TestGeneratorRetriesThinEntriesWithFeedback(t *testing.T) {
	fp := &fakeProvider{responses: []string{
		// First round: one valid bullet, one JD bleed → thin entry (1 < 3).
		`{"bullets": [
			{"text": "Built gRPC services in Go.", "citations": ["go.mod"]},
			{"text": "Implemented Spring Boot APIs.", "citations": ["go.mod"]}
		]}`,
		// Retry: two valid replacements, plus a duplicate of a kept bullet.
		`{"bullets": [
			{"text": "Implemented JWT-based authentication for the API.", "citations": ["internal/auth/jwt.go"]},
			{"text": "Containerized the services with Docker.", "citations": ["Dockerfile"]},
			{"text": "Built gRPC services in Go.", "citations": ["go.mod"]}
		]}`,
	}}
	gen := NewGenerator(fp)

	entry, err := gen.Entry(context.Background(), testPack(), "Go gRPC Docker", nil)
	if err != nil {
		t.Fatalf("Entry: %v", err)
	}
	if len(fp.calls) != 2 {
		t.Fatalf("want exactly one retry call, got %d calls", len(fp.calls))
	}
	if !strings.Contains(fp.calls[1].User, "REJECTED") ||
		!strings.Contains(fp.calls[1].User, `claims "spring"`) {
		t.Error("retry prompt must carry the rejection reasons")
	}
	if len(entry.Bullets) != 3 {
		t.Fatalf("want 3 bullets after retry (duplicate excluded), got %d: %+v", len(entry.Bullets), entry.Bullets)
	}
}

func TestGeneratorDoesNotRetryHealthyEntries(t *testing.T) {
	fp := &fakeProvider{responses: []string{`{"bullets": [
		{"text": "Built gRPC services in Go.", "citations": ["go.mod"]},
		{"text": "Implemented JWT-based authentication.", "citations": ["internal/auth/jwt.go"]},
		{"text": "Containerized the services with Docker.", "citations": ["Dockerfile"]}
	]}`}}
	gen := NewGenerator(fp)

	if _, err := gen.Entry(context.Background(), testPack(), "Go", nil); err != nil {
		t.Fatalf("Entry: %v", err)
	}
	if len(fp.calls) != 1 {
		t.Errorf("healthy entry must not retry, got %d calls", len(fp.calls))
	}
}

func TestValidateAcceptsDirectoryCitations(t *testing.T) {
	pack := testPack() // tree contains internal/auth/jwt.go
	kept, dropped := Validate(pack, []Bullet{
		{Text: "Implemented the auth package.", Citations: []string{"internal/auth/*"}},
		{Text: "Implemented the auth package again.", Citations: []string{"internal/auth"}},
		{Text: "Implemented nothing.", Citations: []string{"internal/nonexistent/*"}},
	}, 5)
	if len(kept) != 2 {
		t.Errorf("directory citations over real files must be accepted, got kept=%+v dropped=%+v", kept, dropped)
	}
	if len(dropped) != 1 || !strings.Contains(dropped[0].Reason, "internal/nonexistent") {
		t.Errorf("directory citation over nothing must be dropped, got %+v", dropped)
	}
}

// --- Ollama wire format ---

func TestOllamaCompleteWireFormat(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			t.Errorf("path = %s", r.URL.Path)
		}
		var req ollamaChatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if req.Model != "test-model" || req.Stream {
			t.Errorf("model=%q stream=%v", req.Model, req.Stream)
		}
		if len(req.Format) == 0 {
			t.Error("format (schema) must be sent for constrained decoding")
		}
		if req.Options["num_ctx"] == nil {
			t.Error("num_ctx must be set")
		}
		if len(req.Messages) != 2 || req.Messages[0].Role != "system" {
			t.Errorf("messages = %+v", req.Messages)
		}
		json.NewEncoder(w).Encode(map[string]any{
			"message": map[string]string{"role": "assistant", "content": `{"bullets": []}`},
		})
	}))
	defer srv.Close()

	o := NewOllama(srv.URL, "test-model")
	got, err := o.Complete(context.Background(), Request{
		System: "sys", User: "user", Schema: bulletSchema,
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if got != `{"bullets": []}` {
		t.Errorf("content = %q", got)
	}
}

func TestOllamaMissingModelHintsPull(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"model not found"}`, http.StatusNotFound)
	}))
	defer srv.Close()

	o := NewOllama(srv.URL, "qwen2.5:7b-instruct")
	_, err := o.Complete(context.Background(), Request{})
	if err == nil || !strings.Contains(err.Error(), "ollama pull qwen2.5:7b-instruct") {
		t.Errorf("missing-model error must hint the pull command, got %v", err)
	}
}

// --- Rendering ---

func TestRenderMarkdown(t *testing.T) {
	entries := []*Entry{{
		RepoName: "mangahub",
		HTMLURL:  "https://github.com/headtomatoes/mangahub",
		Start:    time.Date(2025, 10, 1, 0, 0, 0, 0, time.UTC),
		End:      time.Date(2025, 12, 25, 0, 0, 0, 0, time.UTC),
		Bullets:  []Bullet{{Text: "Designed six Go microservices.", Citations: []string{"go.mod"}}},
	}}
	gaps := []rank.Gap{{
		Term:     "kubernetes",
		Adjacent: []rank.Match{{Term: "docker", Repo: "mangahub"}},
	}}

	md := RenderMarkdown("Backend-focused CS student working in Go.", entries, gaps)
	for _, want := range []string{
		"## Summary\nBackend-focused CS student working in Go.",
		"## mangahub  (Oct 2025 – Dec 2025)",
		"- Designed six Go microservices.",
		"### Gap Report (not for your CV)",
		"**kubernetes** — no direct evidence; closest adjacent: docker (in mangahub).",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown missing %q\n---\n%s", want, md)
		}
	}
	if strings.Contains(strings.Split(md, "---")[0], "go.mod") {
		t.Error("citations must not leak into the paste-ready CV text")
	}
}

// The retry round re-runs the same prompt, so a model that repeats itself gets
// rejected twice for the same reason. That is true but not worth telling the
// Job Seeker twice — and in the evidence rail it just looks broken.
func TestDedupeDroppedCollapsesIdenticalRejections(t *testing.T) {
	same := DroppedBullet{Bullet: Bullet{Text: "Deployed to Kubernetes."}, Reason: `claims "kubernetes"`}
	sameButSpaced := DroppedBullet{Bullet: Bullet{Text: "  deployed to kubernetes.  "}, Reason: `claims "kubernetes"`}
	otherReason := DroppedBullet{Bullet: Bullet{Text: "Deployed to Kubernetes."}, Reason: "no citations"}
	otherText := DroppedBullet{Bullet: Bullet{Text: "Streamed events via Kafka."}, Reason: `claims "kafka"`}

	got := dedupeDropped([]DroppedBullet{same, sameButSpaced, otherReason, otherText, same})
	if len(got) != 3 {
		t.Fatalf("got %d rejections, want 3: %+v", len(got), got)
	}
	if got[0].Text != same.Text || got[1].Reason != "no citations" || got[2].Text != otherText.Text {
		t.Errorf("order or content changed: %+v", got)
	}
}

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/headtomatoes/tailorcv/internal/demo"
	"github.com/headtomatoes/tailorcv/internal/evidence"
	"github.com/headtomatoes/tailorcv/internal/github"
	"github.com/headtomatoes/tailorcv/internal/llm"
	"github.com/headtomatoes/tailorcv/internal/rank"
)

func TestMain(m *testing.M) {
	gin.SetMode(gin.TestMode)
	m.Run()
}

// --- stubs ---------------------------------------------------------------

type stubUsers struct {
	info *github.UserInfo
	err  error
}

func (s stubUsers) User(context.Context, string) (*github.UserInfo, error) {
	return s.info, s.err
}

type stubRanker struct {
	res *rank.Result
	err error
}

func (s stubRanker) RankUser(context.Context, string, string) (*rank.Result, error) {
	return s.res, s.err
}

// stubPacks fails for the repos named in broken, so partial-failure handling
// can be exercised.
type stubPacks struct {
	broken map[string]bool
}

func (s stubPacks) Build(_ context.Context, owner, repo string) (*evidence.Pack, error) {
	if s.broken[repo] {
		return nil, errors.New("boom")
	}
	return testPack(owner, repo), nil
}

// stubWriter returns one bullet per repo and never fails, so tests can focus on
// the handler's orchestration rather than on generation.
//
// Repos in failFor error outright. Repos in refuseFor model the harder case the
// handler used to get wrong: generation succeeds, the validator then refuses
// every bullet, and Entry returns no error and an empty Entry.
type stubWriter struct {
	failFor   map[string]bool
	refuseFor map[string]bool
}

func (s stubWriter) Entry(_ context.Context, pack *evidence.Pack, _ string, _ []rank.Hit) (*llm.Entry, error) {
	if s.failFor[pack.Repo] {
		return nil, errors.New("model unavailable")
	}
	if s.refuseFor[pack.Repo] {
		return &llm.Entry{
			RepoName: pack.Repo,
			Dropped: []llm.DroppedBullet{{
				Bullet: llm.Bullet{
					Text:      "Scaled " + pack.Repo + " to millions of users.",
					Citations: []string{"nowhere.go"},
				},
				Reason: "cites nowhere.go, which is not in the Evidence Pack",
			}},
		}, nil
	}
	return &llm.Entry{
		RepoName: pack.Repo,
		Bullets:  []llm.Bullet{{Text: "Built " + pack.Repo + " in Go.", Citations: []string{"go.mod"}}},
	}, nil
}

func (s stubWriter) Summary(context.Context, []*evidence.Pack, []*llm.Entry, string, []rank.Hit) (string, []llm.DroppedBullet, error) {
	return "A summary.", nil, nil
}

func testPack(owner, repo string) *evidence.Pack {
	return &evidence.Pack{
		Owner:     owner,
		Repo:      repo,
		HTMLURL:   "https://github.com/" + owner + "/" + repo,
		HeadSHA:   "abc123",
		CreatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		PushedAt:  time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
		Languages: map[string]int64{"Go": 10000},
		FileTree:  []string{"Dockerfile", "README.md", "cmd/main.go", "go.mod"},
		Files: []evidence.File{
			{Path: "go.mod", Content: "module example.com/" + repo + "\n\ngo 1.22\n"},
			{Path: "Dockerfile", Content: "FROM golang:1.22\n"},
		},
	}
}

func scored(name string, score float64) rank.RepoScore {
	return rank.RepoScore{
		Repo:  github.RepoInfo{Name: name, FullName: "seeker/" + name},
		Score: score,
	}
}

// scoredMatching is a repo whose ranking found one JD term in it, so tests can
// watch which repos contribute to Evidenced Skills and which fall into the Gap
// Report.
func scoredMatching(name, term string) rank.RepoScore {
	rs := scored(name, 0.9)
	rs.Matched = []rank.Match{{Term: term, Repo: name, Confidence: 1.0}}
	return rs
}

func newTestServer(s *server) *httptest.Server {
	if s.webDir == "" {
		s.webDir = "web"
	}
	return httptest.NewServer(newRouter(s))
}

func postJSON(t *testing.T, url string, body any) (int, map[string]any) {
	t.Helper()
	buf, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Post(url, "application/json", strings.NewReader(string(buf)))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decoding %s response: %v", url, err)
	}
	return resp.StatusCode, out
}

// --- handler tests -------------------------------------------------------

func TestHealthz(t *testing.T) {
	ts := newTestServer(&server{})
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
}

func TestProfileNotFound(t *testing.T) {
	ts := newTestServer(&server{users: stubUsers{err: github.ErrNotFound}})
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/profile/nobody")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

func TestProfilePrefill(t *testing.T) {
	ts := newTestServer(&server{users: stubUsers{info: &github.UserInfo{Login: "seeker", Name: "A Seeker"}}})
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/profile/seeker")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	var info github.UserInfo
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		t.Fatal(err)
	}
	if info.Name != "A Seeker" {
		t.Fatalf("name = %q, want %q", info.Name, "A Seeker")
	}
}

// A repo that fails must not cost the run the entries that already succeeded:
// that work took minutes, and discarding it was the old behaviour.
func TestGenerateDegradesPerRepo(t *testing.T) {
	ts := newTestServer(&server{
		ranker: stubRanker{res: &rank.Result{
			Repos: []rank.RepoScore{scored("good", 0.9), scored("broken", 0.8), scored("nomodel", 0.7)},
		}},
		packs:  stubPacks{broken: map[string]bool{"broken": true}},
		writer: stubWriter{failFor: map[string]bool{"nomodel": true}},
	})
	defer ts.Close()

	status, body := postJSON(t, ts.URL+"/api/generate", map[string]any{"user": "seeker", "jd": "go"})
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %v)", status, body)
	}

	entries, _ := body["entries"].([]any)
	if len(entries) != 1 {
		t.Fatalf("kept %d entries, want 1", len(entries))
	}

	failures, _ := body["failures"].([]any)
	if len(failures) != 2 {
		t.Fatalf("reported %d failures, want 2", len(failures))
	}
	stages := map[string]string{}
	for _, f := range failures {
		m := f.(map[string]any)
		stages[m["repo"].(string)] = m["stage"].(string)
	}
	if stages["broken"] != "evidence" {
		t.Errorf("broken stage = %q, want %q", stages["broken"], "evidence")
	}
	if stages["nomodel"] != "generation" {
		t.Errorf("nomodel stage = %q, want %q", stages["nomodel"], "generation")
	}
}

// A repo only becomes Featured by producing a Project Entry, so a repo that
// dropped out must not put its technologies on the Skills line — the CV would
// be claiming skills from work it never shows.
func TestGenerateSkillsExcludeReposThatProducedNothing(t *testing.T) {
	ts := newTestServer(&server{
		ranker: stubRanker{res: &rank.Result{
			Repos: []rank.RepoScore{scoredMatching("good", "go"), scoredMatching("broken", "kubernetes")},
		}},
		packs:  stubPacks{broken: map[string]bool{"broken": true}},
		writer: stubWriter{},
	})
	defer ts.Close()

	status, body := postJSON(t, ts.URL+"/api/generate", map[string]any{"user": "seeker", "jd": "go"})
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %v)", status, body)
	}
	skills, _ := body["skills"].([]any)
	if len(skills) != 1 || skills[0] != "Go" {
		t.Fatalf("skills = %v, want exactly [Go] — the failed repo must not contribute", skills)
	}
}

// The hardest case, and the one the handler used to get wrong: generation
// succeeds and the validator then refuses every bullet, so Entry returns no
// error and an empty Entry. Counting that as a Featured Repo puts its
// technologies on the Skills line, hides its terms from the Gap Report, and
// leaves the CV showing no project for it — a claim with nothing behind it,
// which is the one thing this program exists to prevent.
func TestGenerateRepoWithEveryBulletRefusedIsNotFeatured(t *testing.T) {
	ts := newTestServer(&server{
		ranker: stubRanker{res: &rank.Result{
			Keywords: []rank.Hit{{Term: "go"}, {Term: "kubernetes"}},
			Repos:    []rank.RepoScore{scoredMatching("good", "go"), scoredMatching("refused", "kubernetes")},
		}},
		packs:  stubPacks{},
		writer: stubWriter{refuseFor: map[string]bool{"refused": true}},
	})
	defer ts.Close()

	status, body := postJSON(t, ts.URL+"/api/generate", map[string]any{"user": "seeker", "jd": "go kubernetes"})
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %v)", status, body)
	}

	entries, _ := body["entries"].([]any)
	if len(entries) != 1 {
		t.Fatalf("kept %d entries, want 1 — a repo with no surviving bullet is not a Project Entry", len(entries))
	}

	skills, _ := body["skills"].([]any)
	if len(skills) != 1 || skills[0] != "Go" {
		t.Errorf("skills = %v, want exactly [Go] — the refused repo must not reach the Skills line", skills)
	}

	// Its JD term belongs in the Gap Report instead: nothing on the CV evidences it.
	gaps, _ := body["gaps"].([]any)
	var gapTerms []string
	for _, g := range gaps {
		gapTerms = append(gapTerms, g.(map[string]any)["term"].(string))
	}
	if len(gapTerms) != 1 || gapTerms[0] != "kubernetes" {
		t.Errorf("gaps = %v, want [kubernetes]", gapTerms)
	}

	// The refusal is reported, with the bullets that were thrown out.
	failures, _ := body["failures"].([]any)
	if len(failures) != 1 {
		t.Fatalf("reported %d failures, want 1", len(failures))
	}
	f := failures[0].(map[string]any)
	if f["repo"] != "refused" || f["stage"] != "validation" {
		t.Errorf("failure = %v, want repo=refused stage=validation", f)
	}
	if dropped, _ := f["dropped"].([]any); len(dropped) != 1 {
		t.Errorf("failure carried %d dropped bullets, want 1 — seeing what was refused is the point", len(dropped))
	}

	// And it never reaches the paste-ready Markdown, not even as a bare heading.
	if md, _ := body["markdown"].(string); strings.Contains(md, "refused") {
		t.Errorf("markdown names the refused repo:\n%s", md)
	}
}

func TestGenerateEveryRepoRefusedIsAnError(t *testing.T) {
	ts := newTestServer(&server{
		ranker: stubRanker{res: &rank.Result{Repos: []rank.RepoScore{scored("a", 0.9), scored("b", 0.8)}}},
		packs:  stubPacks{},
		writer: stubWriter{refuseFor: map[string]bool{"a": true, "b": true}},
	})
	defer ts.Close()

	status, body := postJSON(t, ts.URL+"/api/generate", map[string]any{"user": "seeker", "jd": "go"})
	if status != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 — a CV with no Project Entry is not a result", status)
	}
	if failures, _ := body["failures"].([]any); len(failures) != 2 {
		t.Fatalf("reported %d failures, want 2", len(failures))
	}
}

// Demo mode answers exactly one question. The recorded repo selection is forced
// alongside the user and JD, because the Tailored Summary is prompted with the
// entries that survived — so a different tick-box is a prompt the fixture has no
// recorded answer for (docs/adr/0004).
func TestSelectionForcesRecordedReposInDemoMode(t *testing.T) {
	tests := []struct {
		name string
		srv  *server
		want []string
	}{
		{"live run honours the request", &server{}, []string{"asked"}},
		{"replay forces the recording", &server{demoMeta: &demo.Meta{Repos: []string{"rec1", "rec2"}}}, []string{"rec1", "rec2"}},
		{"fixture recorded before repos were stored falls back", &server{demoMeta: &demo.Meta{}}, []string{"asked"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.srv.selection([]string{"asked"})
			if strings.Join(got, ",") != strings.Join(tt.want, ",") {
				t.Errorf("selection = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestGenerateTimeout(t *testing.T) {
	tests := []struct {
		value string
		want  time.Duration
	}{
		{"", defaultGenerateTimeout},
		{"90m", 90 * time.Minute},
		{"2h30m", 150 * time.Minute},
		{"banana", defaultGenerateTimeout}, // a typo must not silently shorten a run
		{"-5m", defaultGenerateTimeout},
		{"0", defaultGenerateTimeout},
	}
	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			t.Setenv("TAILORCV_GENERATE_TIMEOUT", tt.value)
			if got := generateTimeout(); got != tt.want {
				t.Errorf("generateTimeout() = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestGenerateAllReposFail(t *testing.T) {
	ts := newTestServer(&server{
		ranker: stubRanker{res: &rank.Result{Repos: []rank.RepoScore{scored("a", 0.9), scored("b", 0.8)}}},
		packs:  stubPacks{broken: map[string]bool{"a": true, "b": true}},
		writer: stubWriter{},
	})
	defer ts.Close()

	status, body := postJSON(t, ts.URL+"/api/generate", map[string]any{"user": "seeker", "jd": "go"})
	if status != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", status)
	}
	if failures, _ := body["failures"].([]any); len(failures) != 2 {
		t.Fatalf("reported %d failures, want 2", len(failures))
	}
}

func TestGenerateNoRepoMatchesJD(t *testing.T) {
	ts := newTestServer(&server{
		ranker: stubRanker{res: &rank.Result{Repos: []rank.RepoScore{scored("a", 0)}}},
		packs:  stubPacks{},
		writer: stubWriter{},
	})
	defer ts.Close()

	status, _ := postJSON(t, ts.URL+"/api/generate", map[string]any{"user": "seeker", "jd": "cobol"})
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", status)
	}
}

// The Job Seeker outranks the heuristic: an override features a repo the
// ranker scored zero.
func TestGenerateHonoursRepoOverride(t *testing.T) {
	ts := newTestServer(&server{
		ranker: stubRanker{res: &rank.Result{
			Repos: []rank.RepoScore{scored("top", 0.9), scored("unscored", 0)},
		}},
		packs:  stubPacks{},
		writer: stubWriter{},
	})
	defer ts.Close()

	status, body := postJSON(t, ts.URL+"/api/generate", map[string]any{
		"user": "seeker", "jd": "go", "repos": []string{"unscored"},
	})
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %v)", status, body)
	}
	entries, _ := body["entries"].([]any)
	if len(entries) != 1 {
		t.Fatalf("got %d entries, want 1", len(entries))
	}
	if name := entries[0].(map[string]any)["repo_name"]; name != "unscored" {
		t.Fatalf("featured %v, want the overridden repo", name)
	}
}

func TestChooseRepos(t *testing.T) {
	scores := []rank.RepoScore{scored("alpha", 0.9), scored("beta", 0.5), scored("gamma", 0.1), scored("delta", 0)}

	tests := []struct {
		name     string
		override []string
		maxRepos int
		want     []string
	}{
		{"defaults to top three scoring repos", nil, 0, []string{"alpha", "beta", "gamma"}},
		{"respects max_repos", nil, 2, []string{"alpha", "beta"}},
		{"skips zero-scored repos", nil, 4, []string{"alpha", "beta", "gamma"}},
		{"override wins over score, including zero", []string{"delta"}, 0, []string{"delta"}},
		{"override is case-insensitive", []string{"ALPHA"}, 0, []string{"alpha"}},
		{"override keeps ranking order", []string{"gamma", "alpha"}, 0, []string{"alpha", "gamma"}},
		{"unknown override selects nothing", []string{"missing"}, 0, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := chooseRepos(scores, tc.override, tc.maxRepos)
			names := make([]string, len(got))
			for i, rs := range got {
				names[i] = rs.Repo.Name
			}
			if len(names) != len(tc.want) {
				t.Fatalf("got %v, want %v", names, tc.want)
			}
			for i := range names {
				if names[i] != tc.want[i] {
					t.Fatalf("got %v, want %v", names, tc.want)
				}
			}
		})
	}
}

// --- record → replay round trip ------------------------------------------

// fakeGitHub serves the ranking signals for two Candidate Repos.
type fakeGitHub struct{}

func (fakeGitHub) User(_ context.Context, user string) (*github.UserInfo, error) {
	return &github.UserInfo{Login: user, Name: "A Seeker", Location: "Somewhere"}, nil
}

func (fakeGitHub) ListUserRepos(context.Context, string) ([]github.RepoInfo, error) {
	return []github.RepoInfo{
		{Name: "alpha", FullName: "seeker/alpha", Language: "Go", DefaultBranch: "main",
			Description: "A Go service", Topics: []string{"go", "docker"},
			PushedAt: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)},
		{Name: "beta", FullName: "seeker/beta", Language: "Go", DefaultBranch: "main",
			Description: "Another Go tool",
			PushedAt:    time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC)},
	}, nil
}

func (fakeGitHub) Languages(_ context.Context, _, _ string) (map[string]int64, error) {
	return map[string]int64{"Go": 10000}, nil
}

func (fakeGitHub) Readme(_ context.Context, _, repo string) ([]byte, error) {
	return []byte("# " + repo + "\n\nA Go project built with Docker.\n"), nil
}

type fakePacks struct{}

func (fakePacks) Build(_ context.Context, owner, repo string) (*evidence.Pack, error) {
	return testPack(owner, repo), nil
}

// fakeProvider answers both prompt shapes with evidence-backed content, so the
// validator keeps everything and the round trip compares full output.
type fakeProvider struct{}

func (fakeProvider) Name() string { return "fake" }

func (fakeProvider) Complete(_ context.Context, req llm.Request) (string, error) {
	if strings.Contains(string(req.Schema), `"summary"`) {
		return `{"summary": "Backend engineer working in Go, with containerised builds using Docker."}`, nil
	}
	return `{"bullets": [
		{"text": "Designed a Go service and documented its setup.", "citations": ["go.mod", "README.md"]},
		{"text": "Implemented containerised builds with Docker.", "citations": ["Dockerfile"]},
		{"text": "Built the command entrypoint in Go.", "citations": ["cmd/main.go"]}
	]}`, nil
}

// A recording must reproduce the run it captured, byte for byte. This is the
// guarantee demo mode rests on: what a visitor sees is what actually happened,
// not fixtures someone wrote to look good (docs/adr/0004).
func TestRecordThenReplayReproducesTheRun(t *testing.T) {
	dir := t.TempDir()

	rec, err := demo.NewRecorder(dir)
	if err != nil {
		t.Fatal(err)
	}
	gh := rec.GitHub(fakeGitHub{})
	live := &server{
		users:    gh,
		ranker:   rank.NewRanker(gh),
		packs:    rec.Packs(fakePacks{}),
		writer:   llm.NewGenerator(rec.Provider(fakeProvider{})),
		provider: "fake",
		recorder: rec,
	}
	liveSrv := newTestServer(live)
	defer liveSrv.Close()

	// The profile call is part of a real session and seeds user.json.
	if _, err := http.Get(liveSrv.URL + "/api/profile/seeker"); err != nil {
		t.Fatal(err)
	}
	status, recorded := postJSON(t, liveSrv.URL+"/api/generate", map[string]any{
		"user": "seeker", "jd": "We need a Go engineer comfortable with Docker.",
	})
	if status != http.StatusOK {
		t.Fatalf("live run: status = %d (body: %v)", status, recorded)
	}
	if err := rec.Err(); err != nil {
		t.Fatalf("recording incomplete: %v", err)
	}

	fx, err := demo.Load(dir)
	if err != nil {
		t.Fatalf("loading the recording: %v", err)
	}
	replaySrv := newTestServer(&server{
		users:    fx,
		ranker:   rank.NewRanker(fx),
		packs:    fx,
		writer:   llm.NewGenerator(fx),
		provider: fx.Name(),
		demoMeta: &fx.Meta,
	})
	defer replaySrv.Close()

	// Demo mode ignores whatever the caller sends: the recording can only
	// answer the question it recorded.
	status, replayed := postJSON(t, replaySrv.URL+"/api/generate", map[string]any{
		"user": "someone-else", "jd": "a completely different job",
	})
	if status != http.StatusOK {
		t.Fatalf("replayed run: status = %d (body: %v)", status, replayed)
	}

	for _, field := range []string{"markdown", "summary", "entries", "skills", "gaps", "keywords"} {
		want, _ := json.Marshal(recorded[field])
		got, _ := json.Marshal(replayed[field])
		if string(want) != string(got) {
			t.Errorf("%s differs after replay:\n live:   %s\n replay: %s", field, want, got)
		}
	}
	if len(replayed["markdown"].(string)) == 0 {
		t.Fatal("replayed markdown is empty — the round trip proved nothing")
	}
}

func TestDemoEndpointIs404WhenNotReplaying(t *testing.T) {
	ts := newTestServer(&server{})
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/demo")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

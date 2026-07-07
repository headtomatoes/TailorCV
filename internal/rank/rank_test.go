package rank

import (
	"context"
	"errors"
	"testing"
	"time"

	gh "github.com/headtomatoes/tailorcv/internal/github"
)

const backendJD = `Backend engineer: Go, microservices, gRPC, Docker, Kubernetes required.`

func goRepoSignal() Signal {
	return Signal{
		Info: gh.RepoInfo{
			Name:        "mangahub",
			FullName:    "headtomatoes/mangahub",
			Description: "distributed manga platform",
			Topics:      []string{"grpc", "microservices"},
			Language:    "Go",
			PushedAt:    time.Date(2025, 12, 25, 0, 0, 0, 0, time.UTC),
		},
		Languages: map[string]int64{"Go": 600000, "Dockerfile": 2800},
		Readme:    "A distributed system of six microservices using gRPC and Docker.",
	}
}

func javaRepoSignal() Signal {
	return Signal{
		Info: gh.RepoInfo{
			Name:     "Ebay-clone",
			FullName: "headtomatoes/Ebay-clone",
			Language: "Java",
			PushedAt: time.Date(2025, 6, 3, 0, 0, 0, 0, time.UTC),
		},
		Languages: map[string]int64{"Java": 400000},
		Readme:    "E-commerce platform with Spring Boot and React.",
	}
}

func TestScoreRepoPrefersEvidencedKeywords(t *testing.T) {
	kws := ExtractKeywords(backendJD)
	goScore := ScoreRepo(goRepoSignal(), kws)
	javaScore := ScoreRepo(javaRepoSignal(), kws)

	if goScore.Score <= javaScore.Score {
		t.Errorf("Go repo (%f) must outrank Java repo (%f) for a Go JD", goScore.Score, javaScore.Score)
	}
	if goScore.Score <= 0 || goScore.Score > 1 {
		t.Errorf("score out of range: %f", goScore.Score)
	}
}

func TestScoreRepoRecordsEvidenceSources(t *testing.T) {
	kws := ExtractKeywords(backendJD)
	rs := ScoreRepo(goRepoSignal(), kws)

	bySrc := map[string][]string{}
	for _, m := range rs.Matched {
		bySrc[m.Term] = m.Sources
	}
	if srcs := bySrc["go"]; len(srcs) == 0 || srcs[0] != "language:Go" {
		t.Errorf("go must be evidenced by language stats, got %v", srcs)
	}
	if srcs := bySrc["grpc"]; !contains(srcs, "topic:grpc") {
		t.Errorf("grpc must be evidenced by topic, got %v", srcs)
	}
	if _, ok := bySrc["kubernetes"]; ok {
		t.Error("kubernetes has no evidence and must not be matched")
	}
	for _, m := range rs.Matched {
		if m.Repo != "mangahub" {
			t.Errorf("match must carry repo name, got %q", m.Repo)
		}
	}
}

func TestScoreRepoDowngradesTraceLanguages(t *testing.T) {
	kws := ExtractKeywords("Go developer")

	// 53MB Python repo with 37KB of vendored Go: linguist reports Go, but it
	// is not the Job Seeker's work and must not count as full evidence.
	vendored := Signal{
		Info:      gh.RepoInfo{Name: "ddos-early-warning", Language: "Python"},
		Languages: map[string]int64{"Python": 53_000_000, "Go": 37_000},
	}
	// A repo where Go is a real minority share keeps full confidence.
	genuine := Signal{
		Info:      gh.RepoInfo{Name: "pre-thesis", Language: "Python"},
		Languages: map[string]int64{"Python": 44_000, "Go": 33_000},
	}

	v := ScoreRepo(vendored, kws)
	g := ScoreRepo(genuine, kws)
	if len(v.Matched) != 1 || v.Matched[0].Confidence != confTraceLanguage {
		t.Errorf("vendored Go must match at trace confidence, got %+v", v.Matched)
	}
	if !contains(v.Matched[0].Sources, "language:Go (trace)") {
		t.Errorf("trace source must be labeled, got %v", v.Matched[0].Sources)
	}
	if len(g.Matched) != 1 || g.Matched[0].Confidence != confLanguage {
		t.Errorf("genuine minority Go must keep full confidence, got %+v", g.Matched)
	}
	if v.Score >= g.Score {
		t.Errorf("vendored-Go repo (%f) must rank below genuine-Go repo (%f)", v.Score, g.Score)
	}
}

func TestScoreRepoNoKeywordsScoresZero(t *testing.T) {
	if s := ScoreRepo(goRepoSignal(), nil); s.Score != 0 {
		t.Errorf("want 0 score with no keywords, got %f", s.Score)
	}
}

func TestRankSortsByScoreThenRecency(t *testing.T) {
	kws := ExtractKeywords(backendJD)
	older := goRepoSignal()
	newer := goRepoSignal()
	newer.Info.Name = "mangahub-v2"
	newer.Info.PushedAt = older.Info.PushedAt.AddDate(0, 1, 0)

	scores := Rank([]Signal{javaRepoSignal(), older, newer}, kws)
	if scores[0].Repo.Name != "mangahub-v2" || scores[1].Repo.Name != "mangahub" {
		t.Errorf("want [mangahub-v2 mangahub Ebay-clone], got [%s %s %s]",
			scores[0].Repo.Name, scores[1].Repo.Name, scores[2].Repo.Name)
	}
}

func TestGapsReportMissingTermsWithAdjacentEvidence(t *testing.T) {
	kws := ExtractKeywords(backendJD)
	featured := []RepoScore{ScoreRepo(goRepoSignal(), kws)}

	gaps := Gaps(kws, featured)
	if len(gaps) != 1 || gaps[0].Term != "kubernetes" {
		t.Fatalf("want exactly one gap (kubernetes), got %+v", gaps)
	}
	if len(gaps[0].Adjacent) == 0 || gaps[0].Adjacent[0].Term != "docker" {
		t.Errorf("kubernetes gap must point at docker as adjacent evidence, got %+v", gaps[0].Adjacent)
	}
}

// fakeSource serves Signals for RankUser tests.
type fakeSource struct {
	repos     []gh.RepoInfo
	langs     map[string]map[string]int64
	readmes   map[string]string
	readmeErr map[string]error
}

func (f *fakeSource) ListUserRepos(ctx context.Context, user string) ([]gh.RepoInfo, error) {
	return f.repos, nil
}
func (f *fakeSource) Languages(ctx context.Context, owner, repo string) (map[string]int64, error) {
	return f.langs[repo], nil
}
func (f *fakeSource) Readme(ctx context.Context, owner, repo string) ([]byte, error) {
	if err := f.readmeErr[repo]; err != nil {
		return nil, err
	}
	return []byte(f.readmes[repo]), nil
}

func TestRankUserExcludesForksAndToleratesFetchErrors(t *testing.T) {
	src := &fakeSource{
		repos: []gh.RepoInfo{
			{Name: "mangahub", FullName: "u/mangahub", Language: "Go"},
			{Name: "some-fork", FullName: "u/some-fork", Fork: true, Language: "Go"},
			{Name: "broken", FullName: "u/broken", Language: "Go"},
		},
		langs:     map[string]map[string]int64{"mangahub": {"Go": 1000}},
		readmes:   map[string]string{"mangahub": "gRPC microservices"},
		readmeErr: map[string]error{"broken": errors.New("boom")},
	}

	res, err := NewRanker(src).RankUser(context.Background(), "u", backendJD)
	if err != nil {
		t.Fatalf("RankUser: %v", err)
	}
	if len(res.Repos) != 2 {
		t.Fatalf("want 2 repos (fork excluded), got %d", len(res.Repos))
	}
	for _, rs := range res.Repos {
		if rs.Repo.Name == "some-fork" {
			t.Error("forks must be excluded from ranking")
		}
	}
	// "broken" still ranks on its metadata (language Go) despite README error.
	found := false
	for _, rs := range res.Repos {
		if rs.Repo.Name == "broken" && rs.Score > 0 {
			found = true
		}
	}
	if !found {
		t.Error("repo with failing README fetch must still rank on remaining signals")
	}
}

func contains(ss []string, want string) bool {
	for _, s := range ss {
		if s == want {
			return true
		}
	}
	return false
}

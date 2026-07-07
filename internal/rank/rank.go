// Package rank implements Repo Ranking: deterministic heuristic scoring of
// Candidate Repos against a Job Description. No LLM is involved by design
// (docs/adr/0002) — scoring is keyword coverage over a skills lexicon, so it
// is free, fast, and reproducible. Its match data also feeds the Gap Report.
package rank

import (
	"context"
	"sort"
	"strings"
	"sync"

	gh "github.com/headtomatoes/tailorcv/internal/github"
)

// Signal is the lightweight per-repo evidence used for ranking — deliberately
// much cheaper to gather than an Evidence Pack (two API calls per repo), since
// most Candidate Repos will never be featured.
type Signal struct {
	Info      gh.RepoInfo
	Languages map[string]int64
	Readme    string
}

// Evidence source confidence: how strongly each signal source supports a
// keyword claim. Linguist stats and explicit topics are near-certain; prose
// mentions in a README are weaker. A language that is only a trace share of
// the repo is usually vendored dependency code, not the Job Seeker's work,
// so it scores below even a README mention.
const (
	confLanguage      = 1.0
	confTraceLanguage = 0.5
	confTopic         = 1.0
	confNameDesc      = 0.9
	confReadme        = 0.7

	traceShare = 0.05 // below 5% of repo bytes a language counts as trace
)

// Match records that one JD keyword is evidenced by one repo.
type Match struct {
	Term       string   `json:"term"`
	Repo       string   `json:"repo"`
	Sources    []string `json:"sources"` // e.g. "language:Go", "topic:grpc", "readme"
	Confidence float64  `json:"confidence"`
}

// RepoScore is one Candidate Repo's ranking result.
type RepoScore struct {
	Repo    gh.RepoInfo `json:"repo"`
	Score   float64     `json:"score"` // 0..1: evidenced fraction of the JD's keywords
	Matched []Match     `json:"matched,omitempty"`
}

// ScoreRepo scores one repo against the JD keywords: the weighted fraction of
// keywords the repo can evidence, each at its best source confidence.
// Keyword weight grows with JD mention count, capped so one repeated term
// can't dominate.
func ScoreRepo(sig Signal, keywords []Hit) RepoScore {
	var num, den float64
	var matched []Match
	for _, h := range keywords {
		w := float64(min(h.Count, 3))
		den += w
		sources, conf := termEvidence(h.Term, sig)
		if conf > 0 {
			matched = append(matched, Match{
				Term: h.Term, Repo: sig.Info.Name, Sources: sources, Confidence: conf,
			})
			num += w * conf
		}
	}
	score := 0.0
	if den > 0 {
		score = num / den
	}
	return RepoScore{Repo: sig.Info, Score: score, Matched: matched}
}

// Rank scores every signal and orders the result best-first (ties broken by
// most recent push).
func Rank(signals []Signal, keywords []Hit) []RepoScore {
	scores := make([]RepoScore, len(signals))
	for i, sig := range signals {
		scores[i] = ScoreRepo(sig, keywords)
	}
	sort.SliceStable(scores, func(i, j int) bool {
		if scores[i].Score != scores[j].Score {
			return scores[i].Score > scores[j].Score
		}
		return scores[i].Repo.PushedAt.After(scores[j].Repo.PushedAt)
	})
	return scores
}

func termEvidence(term string, sig Signal) ([]string, float64) {
	e := entryFor(term)
	if e == nil {
		return nil, 0
	}
	var sources []string
	conf := 0.0

	var totalBytes int64
	for _, b := range sig.Languages {
		totalBytes += b
	}
	for _, lang := range e.Languages {
		bytes := sig.Languages[lang]
		if bytes == 0 && sig.Info.Language != lang {
			continue
		}
		c := confLanguage
		// The primary language is trusted regardless of share; anything else
		// needs a non-trace share of the repo to count as real experience.
		if sig.Info.Language != lang && totalBytes > 0 &&
			float64(bytes)/float64(totalBytes) < traceShare {
			c = confTraceLanguage
			sources = append(sources, "language:"+lang+" (trace)")
		} else {
			sources = append(sources, "language:"+lang)
		}
		if c > conf {
			conf = c
		}
	}
	for _, topic := range sig.Info.Topics {
		if termMatches(term, strings.ReplaceAll(topic, "-", " ")) {
			sources = append(sources, "topic:"+topic)
			if conf < confTopic {
				conf = confTopic
			}
		}
	}
	if termMatches(term, sig.Info.Name+" "+sig.Info.Description) {
		sources = append(sources, "name/description")
		if conf < confNameDesc {
			conf = confNameDesc
		}
	}
	if sig.Readme != "" && termMatches(term, sig.Readme) {
		sources = append(sources, "readme")
		if conf < confReadme {
			conf = confReadme
		}
	}
	return sources, conf
}

// Source is the slice of the GitHub client the Ranker needs.
type Source interface {
	ListUserRepos(ctx context.Context, user string) ([]gh.RepoInfo, error)
	Languages(ctx context.Context, owner, repo string) (map[string]int64, error)
	Readme(ctx context.Context, owner, repo string) ([]byte, error)
}

// Ranker gathers Signals for all of a user's Candidate Repos and ranks them
// against a JD.
type Ranker struct {
	Src         Source
	Concurrency int // parallel signal fetches; default 4
}

func NewRanker(src Source) *Ranker {
	return &Ranker{Src: src, Concurrency: 4}
}

// Result is a full ranking run: what the JD asked for and how every
// Candidate Repo scored against it.
type Result struct {
	Keywords []Hit       `json:"keywords"`
	Repos    []RepoScore `json:"repos"`
}

const maxReadmeBytes = 64 * 1024

// RankUser lists the user's public repos (forks excluded — they aren't the
// Job Seeker's work), gathers Signals concurrently, and ranks against the JD.
// A repo whose languages or README can't be fetched is still ranked on its
// remaining signals rather than failing the run.
func (r *Ranker) RankUser(ctx context.Context, user, jd string) (*Result, error) {
	repos, err := r.Src.ListUserRepos(ctx, user)
	if err != nil {
		return nil, err
	}
	var own []gh.RepoInfo
	for _, ri := range repos {
		if !ri.Fork {
			own = append(own, ri)
		}
	}

	conc := r.Concurrency
	if conc <= 0 {
		conc = 4
	}
	signals := make([]Signal, len(own))
	sem := make(chan struct{}, conc)
	var wg sync.WaitGroup
	for i, ri := range own {
		wg.Add(1)
		go func(i int, ri gh.RepoInfo) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			owner := user
			if o, _, ok := strings.Cut(ri.FullName, "/"); ok && o != "" {
				owner = o
			}
			sig := Signal{Info: ri}
			if langs, err := r.Src.Languages(ctx, owner, ri.Name); err == nil {
				sig.Languages = langs
			}
			if md, err := r.Src.Readme(ctx, owner, ri.Name); err == nil {
				if len(md) > maxReadmeBytes {
					md = md[:maxReadmeBytes]
				}
				sig.Readme = string(md)
			}
			signals[i] = sig
		}(i, ri)
	}
	wg.Wait()

	keywords := ExtractKeywords(jd)
	return &Result{Keywords: keywords, Repos: Rank(signals, keywords)}, nil
}

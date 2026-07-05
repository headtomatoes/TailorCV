// Package rank will implement Repo Ranking: deterministic heuristic scoring
// of Candidate Repos against a Job Description (language, topics, README
// keywords). No LLM involved by design — see docs/adr/0002. Its keyword-match
// data is also the input to the Gap Report.
//
// Not yet implemented; the pipeline is being built back-to-front starting
// with Evidence Pack extraction.
package rank

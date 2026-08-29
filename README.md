# TailorCV

![TailorCV Demo](docs/demo.webp)
Give it your GitHub username and a job description. It picks your most relevant
public repositories, reads them, and writes the "Projects" section of your CV in
the posting's own vocabulary — with every bullet backed by a file in the repo,
shown beside it.

The interesting part is what it *refuses* to write.

A language model asked to make your projects sound good will invent things. It
will turn a Dockerfile into "Kubernetes orchestration", a hobby project into
"production experience", and four months into "several years". TailorCV treats
that as the failure it is: every generated bullet must cite files that exist in
the repository, may only name technologies the repository can actually evidence,
and — for the opening summary — may not claim anything a public repository could
never prove. Bullets that break those rules are dropped before you ever see them
on the CV, and shown to you separately with the reason.

Honesty is enforced by code, not by asking the model nicely. See
[docs/adr/0001](docs/adr/0001-evidence-pack-with-enforced-citations.md).

## See it without installing anything

```sh
go run ./cmd/server -demo
# http://localhost:8080/
```

Demo mode replays a recording of a real run: real repositories, real Evidence
Packs, real model output, checked by the real validator. No GitHub token, no
Ollama, no 4.7GB model download, none of the minutes a live run costs.

The fixtures are produced only by `-record`, which wraps the live GitHub client,
the live extractor and the live provider and writes down what they returned.
Nothing in the demo is hand-written — a project about not claiming what you
can't prove does not get to fake its own screenshots
([ADR-0004](docs/adr/0004-demo-fixtures-are-recorded-never-authored.md)).

The user, job description and repo selection are fixed during a replay, because
a recording can only answer the question it recorded.

## Run it on your own repositories

```sh
# optional but recommended: raises the GitHub API limit from 60 to 5000 req/h
echo GITHUB_TOKEN=ghp_yourtoken > .env

# a local model, so your CV and job applications never leave your machine
winget install Ollama.Ollama
ollama pull qwen2.5:7b-instruct   # ~4.7GB; fits a 6GB GPU at Q4

go run ./cmd/server
# http://localhost:8080/
```

Enter your username, paste the job description, press **Rank my repos**, adjust
the tick-boxes, then **Generate**.

Generation is the slow part: several minutes per repository on a local model is
normal, and a validator retry round doubles a repository's cost. Budget 20–40
minutes for a three-repo run on a modest GPU, and raise
`TAILORCV_GENERATE_TIMEOUT` if you need to.

If one repository fails — no Evidence Pack, the model falls over, every bullet
refused — the rest of the run still stands. You get the CV the surviving
repositories support, plus a note saying which ones produced nothing and why.

## What you get

A print-styled CV sheet with the evidence beside it, not behind a tab:

- **Projects** — one entry per repository that produced bullets, each bullet
  with the files that justify it in the right-hand rail.
- **Skills** — the job description's own requirements that your featured
  repositories can evidence. Derived from ranking, never written by the model,
  so it cannot name a technology the evidence doesn't support
  ([ADR-0005](docs/adr/0005-evidenced-skills-are-derived-not-generated.md)).
- **Summary** — generated from the bullets that survived validation, then
  validated itself.
- **Dropped Bullets** — what the model wrote and the validator refused, with
  reasons. Seeing what was thrown out is how you trust what was kept.
- **Gap Report** — what the posting asked for that nothing in your repositories
  evidences, with the closest adjacent evidence. Not for your CV; for your cover
  letter or the interview.

The header and education are yours to type and are saved in your browser only.
Ranking a username prefills what the GitHub API knows (name, location, public
email, blog) and never overwrites something you typed.

**Download PDF** opens the browser print dialog — choose "Save as PDF". Only the
CV sheet prints; the evidence rail is screen-only.

For how to read the output, record your own demo, or extend the ranking lexicon,
see the **[Guide](docs/GUIDE.md)**.

## How it works

| Stage | Package | What it does |
|---|---|---|
| Evidence Pack extraction | `internal/evidence`, `internal/github` | README, file tree, manifests, build/CI config, language stats, commit dates. Cached on disk by head SHA. |
| Repo Ranking | `internal/rank` | Deterministic keyword lexicon with confidence tiers. No LLM, so the score is explainable and the same JD always ranks the same way. |
| Generation + validation | `internal/llm` | Structured bullets with citations, then citation, claim-consistency and unverifiable-claim checks. |
| Demo record/replay | `internal/demo` | One value satisfies every seam, so demo mode is a wiring choice rather than a second code path. |
| Web UI | `web/` | Three static files. No build step, no framework, no dependencies. |

## Configuration

All optional, via `.env` or the environment.

| Variable | Default | Purpose |
|---|---|---|
| `GITHUB_TOKEN` | — | Raises the GitHub API limit from 60 to 5000 req/h |
| `TAILORCV_PROVIDER` | `ollama` | `ollama` or `claude` |
| `OLLAMA_MODEL` | `qwen2.5:7b-instruct` | Any pulled model |
| `OLLAMA_HOST` | `http://localhost:11434` | Ollama server |
| `OLLAMA_NUM_CTX` | `16384` | Context window |
| `ANTHROPIC_API_KEY` | — | Required for `claude` |
| `TAILORCV_CLAUDE_MODEL` | `claude-sonnet-5` | Hosted model |
| `TAILORCV_GENERATE_TIMEOUT` | `30m` | Ceiling for one full run, e.g. `90m` |
| `TAILORCV_CACHE_DIR` | `.tailorcv/cache` | Evidence Pack cache; safe to delete anytime |
| `TAILORCV_ADDR` | `localhost:8080` | Listen address |

Flags: `-demo` replays a recording, `-demo-dir` says which one
(default `testdata/demo`), `-record <dir>` captures a live run.

## Test

```sh
go test ./...
```

## Design notes

- [CONTEXT.md](CONTEXT.md) — the project's vocabulary. Terms mean one thing
  here, and the code is expected to use them.
- [docs/adr/](docs/adr/) — the decisions worth arguing about, and why they went
  the way they did.

## Scope

Deliberately not built: hosted deployment (your CV and job applications stay on
your machine), embeddings-based ranking (the deterministic lexicon is
explainable, which matters more here than recall), DOCX export.

Possible extensions, in the order they'd earn their keep:

1. **Cover-letter draft from the Gap Report** — the gaps plus adjacent evidence
   are already the skeleton of an honest cover letter.
2. **Open-source contributions as evidence** — merged pull requests to other
   people's repositories as a second evidence source.
3. **Private repositories** — `visibility=all` when a token is present, which
   needs care not to leak private repository names.

# TailorCV

Give it your GitHub username and a job description; it selects your most
relevant public repos and writes an honest, JD-tailored "Projects" section for
your CV — every bullet backed by file-level evidence, never inventing
experience your code can't prove.

See [CONTEXT.md](./CONTEXT.md) for the project language and
[docs/adr/](./docs/adr/) for the load-bearing decisions.

## Pipeline (built back-to-front)

| Stage | Package | Status |
|---|---|---|
| Evidence Pack extraction | `internal/evidence` (+ `internal/github`) | ✅ done |
| Repo Ranking (heuristic, no LLM) | `internal/rank` | ✅ done |
| Bullet generation + citation validation | `internal/llm` | ✅ done |
| Web UI | `web/` | ✅ done |

## Run

```sh
# optional but recommended: raises GitHub API limit from 60 to 5000 req/h
echo GITHUB_TOKEN=ghp_yourtoken > .env

go run ./cmd/server
# then open the web UI:
#   http://localhost:8080/
# or inspect an Evidence Pack:
#   http://localhost:8080/api/evidence/<owner>/<repo>
# or rank a user's repos against a job description:
#   POST http://localhost:8080/api/rank      {"user": "...", "jd": "..."}
# or run the full pipeline (needs Ollama, see below):
#   POST http://localhost:8080/api/generate  {"user": "...", "jd": "...",
#                                             "repos": ["optional","override"]}
```

## LLM setup

Bullet generation uses a local model via [Ollama](https://ollama.com) by
default (see `docs/adr/0002`):

```sh
winget install Ollama.Ollama
ollama pull qwen2.5:7b-instruct   # ~4.7GB; fits a 6GB GPU at Q4
```

Configuration (all optional, via `.env`):

| Variable | Default | Purpose |
|---|---|---|
| `TAILORCV_PROVIDER` | `ollama` | `ollama` or `claude` |
| `OLLAMA_MODEL` | `qwen2.5:7b-instruct` | any pulled model |
| `OLLAMA_HOST` | `http://localhost:11434` | Ollama server |
| `OLLAMA_NUM_CTX` | `16384` | context window |
| `ANTHROPIC_API_KEY` | — | required for `claude` |
| `TAILORCV_CLAUDE_MODEL` | `claude-sonnet-5` | hosted model |

Every generated bullet must cite files that exist in the repo's Evidence
Pack; bullets that fail validation are dropped and reported in the response's
`entries[].dropped`, never shown in the CV text.

## Web UI

`http://localhost:8080/` — enter a GitHub username and paste the JD, review
the ranked repos (top 3 pre-checked, override freely), then generate. The
result shows four views: a print-styled **CV preview**, the paste-ready
**Markdown** with a copy button, the **dropped bullets** the validator
rejected with reasons, and the **Gap Report**. "Download PDF" opens the
browser print dialog — choose "Save as PDF" as the destination; only the CV
sheet is printed.

The CV preview is: header → Summary → Education → Skills → Projects.

- **Seeker Profile** (header + education) is click-to-edit on the sheet and
  saved in the browser. Ranking a username prefills still-empty header fields
  from the GitHub profile (name, location, public email, blog) — a prefill
  never overwrites anything you typed. GitHub has no education or phone
  fields; type those once and they persist.
- **Tailored Summary** is generated per run from the bullets that survived
  validation, then validated itself: tech terms must be evidenced in the
  featured repos, and unverifiable claims (durations, leadership, production/
  scale, seniority) are rejected by kind — rejections show in the dropped
  panel under "Tailored Summary". Editable, deliberately not persisted.
- **Skills** is derived from high-confidence repo evidence only.

Evidence Packs are cached in `.tailorcv/cache/` keyed by head commit SHA;
delete the directory anytime.

## Test

```sh
go test ./...
```

## Roadmap

Done: Seeker Profile with GitHub prefill, Education section, Tailored Summary
(see the Web UI section above; design in `CONTEXT.md` and `docs/adr/0003`).

Next, in order:

1. **Cover-letter draft from the Gap Report** — the gaps plus adjacent
   evidence are the skeleton of an honest cover letter.
2. **Open-source contributions as evidence** — merged PRs to other people's
   repos become a second evidence source ("Open Source" CV section).
3. **Private repos** — include `visibility=all` when a token is present;
   must never leak private repo names unintentionally.

Deliberately out of scope: hosted deployment, embeddings-based ranking (the
deterministic lexicon is explainable and honest by design), DOCX export.

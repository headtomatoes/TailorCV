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
| Repo Ranking (heuristic, no LLM) | `internal/rank` | ⬜ next |
| Bullet generation + citation validation | `internal/llm` | ⬜ |
| Web UI | `web/` | ⬜ |

## Run

```sh
# optional but recommended: raises GitHub API limit from 60 to 5000 req/h
echo GITHUB_TOKEN=ghp_yourtoken > .env

go run ./cmd/server
# then inspect an Evidence Pack:
#   http://localhost:8080/api/evidence/<owner>/<repo>
```

Evidence Packs are cached in `.tailorcv/cache/` keyed by head commit SHA;
delete the directory anytime.

## Test

```sh
go test ./...
```

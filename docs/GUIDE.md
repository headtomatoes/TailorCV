# TailorCV guide

The [README](../README.md) covers what TailorCV is and how to start it. This is
the longer version: how to read what it produces, why it refuses things, how to
record your own demo, and where to change its judgement.

The vocabulary used throughout — Featured Repo, Evidence Pack, Dropped Bullet
and the rest — is defined in [CONTEXT.md](../CONTEXT.md). It is worth two
minutes before reading the code.

---

## 1. Reading the output

The result page is one document with a rail beside it. The CV sheet is what you
would send; everything in the rail is the reason you can trust it.

### Projects and their citations

Each bullet sits on the same row as the files that justify it. Citations show
file names, hover for the full path. If a bullet cites `grpc_client.go` and
`ws_client.go`, those files exist in that repository and the claim was checked
against them.

### Skills

The job description's requirements that your featured repositories can
evidence. Three things follow from how it's derived:

- **It cannot contain a technology the evidence doesn't support.** It filters
  ranking results; it never generates.
- **It only contains things the posting asked for.** A language you use daily
  that the posting never mentions will not appear. That is tailoring working as
  intended, not a bug.
- **It ignores trace languages.** If GitHub counts a few thousand bytes of Java
  in a Python repository — a vendored file, a stray config — that does not earn
  you Java. See [ADR-0005](adr/0005-evidenced-skills-are-derived-not-generated.md).

### Dropped Bullets

What the model wrote and the validator refused. This panel is the honesty check
made visible, and a run where it stays empty is the unusual one.

### Produced nothing

Repositories you selected that never became a Project Entry. Three ways that
happens:

| Stage | Meaning |
|---|---|
| `evidence` | The Evidence Pack couldn't be built — the repository is private, deleted, empty, or GitHub failed. |
| `generation` | The model errored or timed out on this repository. |
| `validation` | The model wrote bullets and the validator refused **every one**. |

That last case shows the refused bullets right there, and it is the most
informative thing on the page: this is what a model wanted to put on your CV,
and this is exactly why none of it is there.

A repository that produced nothing is not Featured. Its technologies do not
reach the Skills line, and the requirements it would have covered move into the
Gap Report instead of quietly disappearing.

### Gap Report

Requirements the posting asked for that nothing you featured can evidence, with
the closest adjacent evidence found. This is deliberately **not** part of the
CV. It is what to prepare for in a cover letter or an interview — or what to go
build.

---

## 2. Why a bullet gets refused

Three independent checks, all in `internal/llm`.

**Citation validation** (`validate.go`). A bullet is kept only if it has at
least one citation and every cited path exists in the Evidence Pack's file tree.
A model that invents a path may well have invented the claim. Bullets are also
refused for putting file paths in the CV prose itself — citations belong in the
citations array, not in a sentence a recruiter reads.

**Claim consistency** (`validate.go`). Every recognisable technology term in the
bullet text must be evidenced somewhere in the pack. This catches *JD-keyword
bleed*: the model reads "Kubernetes" in the posting and attributes it to a
repository that only has a Dockerfile. The citations are real, so only checking
the claim's words against the evidence exposes it.

**Unverifiable claims** (`summary.go`, summary only). Some claims no public
repository could ever prove, so no Evidence Pack could satisfy them. Refused by
*kind*: durations ("3+ years"), leadership ("led", "mentored", "team of 5"),
scale ("production", "thousands of users", "at scale"), and seniority ("senior",
"expert", "extensive", "proven").

This one is deliberately narrow. "Deployed with Docker Compose" is checkable and
stays; "deployed to production" is not and goes. See
[ADR-0003](adr/0003-claim-consistency-check.md).

When validation leaves an entry thin, the generator retries **once**, feeding
the refusal reasons back to the model. Bullets refused twice for the same reason
are shown once — repeating them tells you nothing new.

---

## 3. How ranking decides

Ranking is a deterministic keyword lexicon with confidence tiers. No model, no
embeddings: the same job description always produces the same ranking, and the
score can be explained to you in one line.

Evidence for a term is graded by where it was found:

| Signal | Confidence |
|---|---|
| GitHub language (≥5% of repo bytes) | 1.00 |
| Explicit repository topic | 1.00 |
| Repository name or description | 0.90 |
| README mention | 0.70 |
| Trace language (<5% of repo bytes) | 0.50 |

Skills require 0.70 or better, which admits everything except a trace language.

**To teach it a technology it doesn't know**, add an entry to
`internal/rank/lexicon.go`:

```go
{Term: "ebpf", Display: "eBPF", Aliases: []string{"ebpf", "xdp", "bpf"},
 Related: []string{"networking", "linux", "security"}},
```

`Aliases` are what's matched in the job description and your repositories.
`Display` is how the term is spelled on the CV, so capitalisation lives in one
place. `Related` feeds the Gap Report's "closest adjacent evidence".

Changing the lexicon changes ranking for everyone, and changes the prompts — see
the warning in §4.

---

## 4. Recording a demo

Demo fixtures are recordings, never hand-written. That rule is the point: a
program that stops CVs claiming what the evidence can't prove does not get to
fake its own demo ([ADR-0004](adr/0004-demo-fixtures-are-recorded-never-authored.md)).

```sh
# a live run is required — token, model, the full generation time
rm -rf .tailorcv/cache
go run ./cmd/server -record testdata/demo
```

Then drive it in the browser exactly as you want the demo to look: enter the
username, paste the job description, tick the repositories, and generate. The
fixture is written as you go.

What lands on disk:

```
testdata/demo/
  meta.json              the question: user, JD, repo selection, provider, model
  user.json              the Seeker Profile prefill
  repos.json             the Candidate Repos
  languages/<repo>.json  ranking signals
  readme/<repo>.md
  packs/<owner>__<repo>.json
  llm/<key>.json         one file per prompt, keyed by hash
```

Replay matches a recorded prompt **byte for byte**. That means:

> Changing a prompt, the Evidence Pack budget, or the ranking lexicon changes
> the recorded prompts, so the fixture must be re-recorded rather than edited.

A stale fixture fails loudly on a miss rather than drifting quietly. This is
also why the user, job description and repo selection are all locked during a
replay: each of them changes a prompt, and the recording has no answer for a
question it was never asked.

Recording is best-effort about write failures — it collects them and reports the
first at the end rather than aborting a run that cost you forty minutes. Check
the log for `WARNING: this run was not fully recorded`.

---

## 5. Troubleshooting

**`-demo` exits saying there's no fixture.** Nothing has been recorded into
`testdata/demo` yet. Record one (§4), or point `-demo-dir` at one you have.

**The run dies partway through.** Raise the ceiling:
`TAILORCV_GENERATE_TIMEOUT=90m`. A malformed value is ignored with a warning in
the log rather than silently shortening the run — check for that line if the
timeout doesn't seem to apply.

**GitHub returns 401 or rate-limits you.** Unauthenticated access is 60
requests/hour. Put a token in `.env` as `GITHUB_TOKEN=`. Fine-grained tokens
need public-repository read access only.

**A repository produces almost nothing.** Its Evidence Pack is probably drowning
in vendored files. The extractor filters known noise (`node_modules/`,
`vendor/`, `venv/`, `site-packages/`, `.terraform/` and friends) because a
committed virtualenv can be 98% of a file tree and push everything real past the
tree cap. If your repository has a directory like that which isn't on the list,
add it to `noiseDirs` in `internal/evidence/extract.go`.

**A fix to extraction seems to do nothing.** Evidence Packs are cached by head
SHA *and* an extractor format version. If you change extraction, bump
`cacheFormat` in `internal/evidence/cache.go` — otherwise the cache keeps
serving packs built under the old rules. Deleting `.tailorcv/cache` also works
and is always safe.

**Skills is shorter than you expected.** It only lists terms the posting asked
for and your featured repositories evidence at 0.70 confidence or better. A
repository that produced no surviving bullets contributes nothing at all.

---

## 6. Reading the code

Roughly in pipeline order:

- **`internal/github`** — a small REST v3 client. No SDK.
- **`internal/evidence`** — builds the Evidence Pack: file tree, curated file
  contents (16KB per file, 96KB total), language stats, dates. `cache.go` is the
  disk cache.
- **`internal/rank`** — the lexicon, scoring, `Gaps`, and `EvidencedSkills`.
- **`internal/llm`** — provider interface (`ollama.go`, `claude.go`), prompt
  construction, and the validators. `render.go` produces the paste-ready
  Markdown.
- **`internal/demo`** — `demo.go` replays a fixture, `record.go` captures one.
  One `Fixture` value satisfies every seam the server needs, so demo mode is a
  wiring choice in `main`, not a second code path — and the same three fakes are
  the test seams for `cmd/server`.
- **`cmd/server`** — the HTTP API and the pipeline orchestration. Every
  collaborator is an interface declared at the point of use.
- **`web/`** — three static files, no build step, no framework.

The one piece of orchestration worth understanding is in `handleGenerate`: a
repository is *chosen*, and only becomes *Featured* once it produces a Project
Entry with at least one surviving bullet. Everything derived from evidence —
Skills, the Gap Report, the Markdown — is computed over the Featured set, so the
CV can never claim something from a repository it doesn't show.

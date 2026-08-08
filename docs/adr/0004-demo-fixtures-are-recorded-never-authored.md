# Demo fixtures are recordings of a real run, never hand-authored

Seeing TailorCV work costs a visitor a Go toolchain, a GitHub token, a 4.7GB
model download and several minutes of generation. So `go run ./cmd/server
-demo` replays a previously captured run from `testdata/demo/` — real ranking
over real repo metadata, real Evidence Packs, real model output, validated by
the real validator.

The fixtures behind it are produced only by `-record`, which wraps the live
GitHub client, the live extractor and the live provider and writes down what
they returned. Nothing in `internal/demo` can invent a response: replay matches
a recorded prompt byte-for-byte and fails loudly on a miss.

That constraint is the point. TailorCV exists to stop a CV claiming what the
evidence cannot prove; a demo whose bullets were written by hand and presented
as generated output would be the same lie, told about the product instead of
about a repo. The rule the code enforces on the Job Seeker binds its authors
too.

## Considered Options

- Hand-authored fixtures — rejected: fastest and fully controllable, and the
  demo CV would be prose we wrote, labelled as prose a model wrote.
- A hosted demo — rejected: contradicts the local-first privacy stance of
  ADR-0002 and puts an API key behind a public endpoint.
- Screenshots only — kept, but as a complement: it serves the reader who won't
  clone, and proves nothing to the one who will.

## Consequences

- Changing a prompt, the Evidence Pack budget, or the ranking lexicon changes
  the recorded prompts, so the fixture must be re-recorded rather than edited.
  A stale fixture fails loudly on a replay miss instead of drifting quietly.
- The demo is pinned to whichever provider recorded it, so `meta.json` stores
  the provider and model and the UI shows them. A run recorded against a hosted
  model is not what a zero-config local user gets, and must never imply it is.
- The same three fakes that replay a fixture are the test seams for
  `cmd/server`, which had none: the record→replay round trip is itself a test.
- Test fixtures are not demo fixtures. Small synthetic packs written inside a
  test are fine — they make no claim about anything real. This rule binds only
  what is shown to a reader as TailorCV's output.

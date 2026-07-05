# The LLM sees a curated Evidence Pack, and every bullet must survive citation validation

A CV bullet that exaggerates is worse than no bullet, so honesty is enforced by
code, not by prompting. The LLM never sees the whole repository — it receives a
curated Evidence Pack (README, file tree, manifests, build/CI configs, language
stats, commit dates) and must return structured output where each Project
Bullet cites the file(s) that justify it. A validator then checks every cited
path against the Evidence Pack and silently drops any bullet whose citations
don't hold, regardless of how good the prose is.

## Considered Options

- Whole-repo dump into the context window — rejected: expensive, slow, and
  quality *drops* as lockfiles and vendored code drown the signal.
- Pure static analysis with sentence templates — rejected: free and honest,
  but the robotic prose can't be tailored to a JD's vocabulary.
- Trusting a "only claim what you see" prompt — rejected: any model will
  eventually invent a bullet, and one fabricated line in a real job
  application is the product's worst possible failure.

## Consequences

- The LLM contract must be structured (bullet + cited files), not free prose.
- Anything the Evidence Pack doesn't capture cannot appear in a bullet, ever —
  improving output quality often means enriching the pack, not the prompt.
- Valid bullets can be lost to citation formatting errors; dropped-bullet
  logging is needed to tell hallucination from formatting noise.

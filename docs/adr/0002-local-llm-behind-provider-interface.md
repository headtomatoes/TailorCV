# Local Ollama model by default, behind a pluggable provider interface; ranking uses no LLM

Bullet generation runs on a local Ollama model by default — chosen for zero
cost and total privacy, accepting weaker prose than a hosted frontier model.
Because local models follow instructions less reliably, this decision leans on
ADR-0001's programmatic citation validation as its safety net, and two hedges
are built in: (1) all LLM access goes through a single small provider
interface, with a hosted API (Claude) switchable via configuration if local
prose disappoints; (2) Repo Ranking uses no LLM at all — it is deterministic
heuristic scoring (language, topics, README keywords vs the JD), so the
weakest link in the pipeline is confined to prose writing only.

## Consequences

- A quality upgrade is a config change, not a rewrite — do not let
  Ollama-specific behavior leak outside the provider implementation.
- Ranking is free, fast, and testable without any model running, and produces
  the JD-requirement match data the Gap Report is built from.
- Prompts must be written for small-model reliability (strict schema, short
  instructions), which also makes them safer on larger models.

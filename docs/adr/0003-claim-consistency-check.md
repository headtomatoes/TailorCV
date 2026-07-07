# Bullets are also validated by their words: claimed technologies must be evidenced, with generic terms exempt

Live testing showed citation validation (ADR-0001) has a blind spot: a bullet
can cite real files while its text claims a technology the repo never used —
the local model repeatedly wrote "Go with Spring Boot integration" for a
Go/eBPF repo because Spring was in the job description (JD-keyword bleed).
So the validator additionally extracts recognizable tech terms from each
bullet's *text* (reusing the ranking lexicon) and drops the bullet if a term
has no evidence anywhere in the Evidence Pack. Terms marked Generic in the
lexicon (REST, OOP, agile, testing) are exempt: they are architectural styles
a repo can embody without the word appearing in any file, and demanding
literal evidence for them was observed dropping true bullets.

## Amendment: unverifiable claims are rejected by kind (Tailored Summary)

The Tailored Summary introduced a claim class the term check cannot see:
statements with no tech term at all that still assert what no public repo can
evidence — durations ("3+ years of experience"), leadership and team size
("led a team of 5", "mentored"), scale and usage ("production", "real users",
"thousands of…"), and seniority adjectives ("senior", "expert", "extensive").
A commit date range is not years of experience; a solo repo is not leading a
team. These are rejected by *kind* via a small pattern blocklist, not for
missing evidence — they are unverifiable in principle, so no Evidence Pack
could ever satisfy them. A matching sentence goes through the same
retry-with-rejections round; still failing, the sentence (not the whole
summary) is dropped. The rule binds the generator only: the Job Seeker may
always type such claims into editable fields themselves, because those are
their own statements (see Seeker Profile vs Tailored Summary in CONTEXT.md).

## Consequences

- Honesty is enforced from two directions: citations must exist (ADR-0001),
  and named-technology claims must be evidenced. Both are deterministic code,
  not prompting.
- The lexicon is now load-bearing for truthfulness, not just ranking: a
  missing alias can cause a true bullet to be dropped (observable in the
  dropped-bullet log), and whether a term is Generic is a judgment call
  recorded in one place.
- Rejected bullets are fed back to the model in one retry round, making the
  validator a feedback loop rather than a pure filter; a persistent liar
  still converges to a thin-but-true entry.
- The unverifiable-claims blocklist is deliberately narrow: it bans only what
  is unprovable in principle. "Deployed with Docker Compose" stays allowed
  (evidence-checkable); "deployed to production" does not. False positives
  surface in the dropped log like every other rejection.

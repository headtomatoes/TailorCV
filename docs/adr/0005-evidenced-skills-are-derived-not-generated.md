# The CV's Skills line is derived from ranking matches at README-level evidence or better

The Skills line is a claim source: a recruiter and an ATS both read it as
"I know these". It was the only one in TailorCV that no validator saw — computed
in browser JavaScript from a magic number, with no test and no term in the
glossary, while every other claim went through Go and an ADR.

It is now `rank.EvidencedSkills`, derived from the Match records that Repo
Ranking already produced for the Featured Repos. It cannot name a technology
that scoring did not already find evidence for, because it invents nothing —
it filters.

The bar is README-level confidence or better. That admits a linguist language,
an explicit topic, the repo name or description, and a README mention. It
excludes exactly one thing: a *trace* language, where GitHub counts bytes the
Job Seeker did not write — a vendored file or a stray config putting "Java" in
a Python repo. Byte count is not skill.

Skills are computed over Featured Repos only — repos that produced a Project
Entry. A repo that failed to generate is not on the CV, so the CV must not
claim its technologies.

## Consequences

- Loosening the bar to fill out a thin Skills line means editing this file
  first, which is the point of writing it down.
- Skills are named by the lexicon's `Display` field, so a technology is spelled
  one way everywhere; there is no second capitalization table to drift.
- Generic terms (REST, testing, agile) can appear, since ranking evidences them
  the same way. They are weaker CV claims but not dishonest ones.
- The Skills line moves with the JD: it lists JD keywords the repos evidence,
  not every technology in them. A skill the posting never asks for is invisible
  here, which is Tailoring working as defined.

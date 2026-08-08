# TailorCV

Turns a Job Seeker's public GitHub work into an honest, job-specific "Projects"
section for their CV: given a GitHub username and a Job Description, it selects
the most relevant repositories and describes them in the posting's own language —
without ever claiming anything the code can't prove.

## Language

**Job Seeker**:
The person tailoring their own CV; the app's only user. They run TailorCV
against their **own** public repositories.
_Avoid_: user, candidate (a "candidate" is a repo here, not a person)

**Job Description (JD)**:
The text of a specific job posting the Job Seeker is applying to. Pasted in by
the Job Seeker; defines what Tailoring should emphasize.
_Avoid_: job post, listing, requirements doc

**Candidate Repo**:
One public repository belonging to the Job Seeker. All of their public repos
form the pool that Repo Ranking draws from.
_Avoid_: project (ambiguous with Project Entry), repo (unqualified)

**Repo Ranking**:
Scoring every Candidate Repo against the JD to decide which deserve deep
analysis. The first half of Tailoring: choosing *what* to show.

**Featured Repo**:
A Candidate Repo (typically 2–4 per run) that survives Repo Ranking and becomes
a Project Entry. The Job Seeker can override the selection.
_Avoid_: selected repo, top repo

**Evidence Pack**:
The curated set of facts extracted from one Featured Repo — its README, file
tree, dependency manifests, build/CI configuration, language statistics, and
commit date range. The sole source of truth for that repo's Project Bullets.

**Evidence Citation**:
The specific file(s) in a Featured Repo that justify one Project Bullet. Every
bullet carries at least one citation; a bullet whose citations can't be found
in the Evidence Pack is dropped, never shown.
_Avoid_: source, reference

**Dropped Bullet**:
A generated Project Bullet the validator refused: its citations don't exist in
the Evidence Pack, it names a technology the repo can't evidence, or — for the
Tailored Summary — it claims something no public repository could ever prove.
Dropped Bullets are shown to the Job Seeker with the reason, because seeing
what was refused is how you trust what was kept. They are never part of the CV.
_Avoid_: rejected, discarded, filtered, failed bullet

**Project Entry**:
One project's block in the CV's Projects section: name, date range (from the
repo's commit history), and an ordered list of Project Bullets. One Featured
Repo produces exactly one Project Entry.

**Project Bullet**:
A single achievement sentence inside a Project Entry, grounded in an Evidence
Citation and phrased for the JD.
_Avoid_: line, highlight, achievement (unqualified)

**Seeker Profile**:
The Job Seeker's identity block on the CV — name, location, contact details,
links, education. Not derived from any Candidate Repo: prefilled where the
GitHub Users API can (name, location, public email, blog), typed in by the Job
Seeker for the rest (education, phone), and persisted in their browser across
runs. Evidence rules do not apply to it; it is the Job Seeker's own statement.
_Avoid_: user profile, account, header (unqualified)

**Tailoring**:
Rewriting and re-ranking Project Bullets — and selecting Featured Repos — so
the experience most relevant to the JD appears first, phrased in the JD's own
vocabulary. Tailoring never invents experience the Evidence Pack doesn't
support; stretching adjacent evidence into a claimed skill is out of bounds.
_Avoid_: optimizing, keyword stuffing

**Tailored Summary**:
The short opening paragraph of the CV, generated fresh each run and phrased
for the JD. Unlike the Seeker Profile, evidence rules fully apply: every tech
claim in it must be backed by the Featured Repos' Evidence Packs, checked by
the same validation as Project Bullets. The Job Seeker may edit the wording
afterward; it is never persisted across runs, because a summary tailored to
one JD is wrong for the next.
_Avoid_: objective, bio, about me

**Evidenced Skills**:
The CV's Skills line: the JD's own requirements that the Featured Repos can
actually evidence, named the way a reader expects to see them. Derived from
Repo Ranking rather than written by the model, so it can only ever name
technologies the evidence already supports — and only strong evidence counts, a
language GitHub merely traces in a repo does not earn a skill. Because it is
drawn from the JD, a technology the posting never mentions won't appear here
even if the Job Seeker uses it daily.
_Avoid_: keywords, tech stack, competencies

**Gap Report**:
A companion output — never part of the CV text — listing JD requirements for
which no evidence was found in any Featured Repo, with the closest adjacent
evidence that *was* found. Advice about the CV, kept separate from the CV.
_Avoid_: missing skills list, weaknesses

## Flagged ambiguities

- **"Candidate"** always means a repository under consideration, never the
  person applying for the job. The person is the **Job Seeker**.
- **"Project"** unqualified is banned: say **Candidate Repo** / **Featured
  Repo** for the code, **Project Entry** for the CV block.

## Example dialogue

> **Dev:** The Job Seeker pasted a JD asking for Kubernetes. Their best
> Featured Repo only has a Dockerfile. Can Tailoring phrase that as
> "orchestration-ready containers"?
>
> **Domain expert:** No — that claims a skill with no Evidence Citation, which
> is outside Tailoring by definition. The Docker bullet stays a Docker bullet,
> ranked high because it's the closest match. Kubernetes goes in the Gap
> Report with Docker noted as the adjacent evidence.
>
> **Dev:** And if a Candidate Repo is basically empty — three commits, no
> README?
>
> **Domain expert:** Then its Evidence Pack supports almost no bullets, so
> Repo Ranking should score it too low to become a Featured Repo. If the Job
> Seeker overrides and features it anyway, they get the few bullets the
> evidence supports — not padding.

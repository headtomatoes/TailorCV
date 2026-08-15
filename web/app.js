// TailorCV front-end. Plain JS, no build step: talks to /api/rank and
// /api/generate, then renders two things side by side — the CV sheet, and the
// evidence rail that justifies it (citations per bullet, then Dropped Bullets,
// then the Gap Report).

"use strict";

const $ = (id) => document.getElementById(id);

let lastRank = null; // { keywords, repos, gaps_preview }
let lastGen = null;  // { markdown, entries, gaps, keywords, provider }
// The repo names the demo recording was made with, or null in a normal run.
// Non-null means the tick-boxes are fixed: see initDemoMode.
let demoRepos = null;

// ── Seeker Profile: editable, persisted locally ────────────────────
// Header + education, saved as one object. Prefilled from the GitHub
// profile where possible — but a prefill never overwrites a field the
// Job Seeker already typed, and the profile belongs to this browser,
// not to whichever username is being ranked.

const HEADER_FIELDS = ["cv-name", "cv-location", "cv-contact"];
const PROFILE_KEY = "tailorcv.profile";

function loadProfile() {
  let saved = null;
  try { saved = JSON.parse(localStorage.getItem(PROFILE_KEY)); } catch { /* fresh start */ }
  if (!saved) {
    // Migrate the pre-profile header-only format.
    try { saved = JSON.parse(localStorage.getItem("tailorcv.header")) || {}; } catch { saved = {}; }
  }
  for (const id of HEADER_FIELDS) {
    if (saved[id]) $(id).textContent = saved[id];
    $(id).addEventListener("input", saveProfile);
  }
  renderEducation(Array.isArray(saved.education) && saved.education.length ? saved.education : [{}]);
}

function saveProfile() {
  const out = { education: [] };
  for (const id of HEADER_FIELDS) out[id] = $(id).textContent.trim();
  for (const entry of document.querySelectorAll("#cv-education .cv-entry")) {
    out.education.push({
      school: entry.querySelector(".cv-entry-name").textContent.trim(),
      dates: entry.querySelector(".cv-entry-dates").textContent.trim(),
      degree: entry.querySelector(".cv-edu-degree").textContent.trim(),
    });
  }
  localStorage.setItem(PROFILE_KEY, JSON.stringify(out));
  updatePageFit(); // editing the profile changes how much page the CV needs
}

function renderEducation(entries) {
  const wrap = $("cv-education");
  wrap.textContent = "";
  for (const e of entries) {
    const div = document.createElement("div");
    div.className = "cv-entry";

    const head = document.createElement("div");
    head.className = "cv-entry-head";
    const school = editable("span", "cv-entry-name", "School or university", e.school);
    const dates = editable("span", "cv-entry-dates", "Sep 2022 – Present", e.dates);
    head.append(school, dates);

    const degree = editable("p", "cv-edu-degree", "Degree, major — GPA", e.degree);

    const rm = document.createElement("button");
    rm.className = "edu-remove screen-only";
    rm.type = "button";
    rm.title = "Remove this school";
    rm.textContent = "×";
    rm.addEventListener("click", () => { div.remove(); saveProfile(); });
    head.append(rm);

    div.append(head, degree);
    wrap.append(div);
  }
}

function editable(tag, className, placeholder, value) {
  const el = document.createElement(tag);
  el.className = className;
  el.contentEditable = "true";
  el.dataset.placeholder = placeholder;
  if (value) el.textContent = value;
  el.addEventListener("input", saveProfile);
  return el;
}

$("add-edu-btn").addEventListener("click", () => {
  const current = [];
  for (const entry of document.querySelectorAll("#cv-education .cv-entry")) {
    current.push({
      school: entry.querySelector(".cv-entry-name").textContent.trim(),
      dates: entry.querySelector(".cv-entry-dates").textContent.trim(),
      degree: entry.querySelector(".cv-edu-degree").textContent.trim(),
    });
  }
  renderEducation([...current, {}]);
});

// Prefill from the GitHub profile: only fields that are still empty.
// GitHub has no education or phone — those stay manual.
async function prefillProfile(user) {
  let p;
  try {
    const res = await fetch("/api/profile/" + encodeURIComponent(user));
    if (!res.ok) return;
    p = await res.json();
  } catch { return; } // prefill is best-effort, never an error

  fillIfEmpty("cv-name", p.name);
  fillIfEmpty("cv-location", p.location);

  // Plenty of people list their GitHub profile as their blog, which otherwise
  // prints the same link twice on the CV.
  const seen = new Set();
  const contact = [p.email, p.blog, p.html_url]
    .filter(Boolean)
    .map((s) => s.trim().replace(/^https?:\/\//, "").replace(/\/+$/, ""))
    .filter((s) => {
      const key = s.toLowerCase();
      if (!s || seen.has(key)) return false;
      seen.add(key);
      return true;
    })
    .join(" | ");
  fillIfEmpty("cv-contact", contact);
  saveProfile();
}

function fillIfEmpty(id, value) {
  if (value && $(id).textContent.trim() === "") $(id).textContent = value;
}

// ── Demo mode ──────────────────────────────────────────────────────
// When the server is replaying a recorded run, the inputs are fixed: the
// recording can only answer the question it recorded. Prefill and lock them
// rather than letting the Job Seeker type something the fixture can't serve,
// and say plainly which model wrote the prose.

async function initDemoMode() {
  let meta;
  try {
    const res = await fetch("/api/demo");
    if (!res.ok) return; // normal run
    meta = await res.json();
  } catch { return; }

  $("user").value = meta.user;
  $("jd").value = meta.jd;
  for (const id of ["user", "jd"]) {
    $(id).readOnly = true;
    $(id).title = "Fixed in demo mode — this run is a recording.";
  }

  // The repo selection is fixed for the same reason the JD is. The Tailored
  // Summary is prompted with whichever entries survived, so featuring a
  // different set asks a question this recording never answered — and the
  // honest failure, a summary that quietly goes missing, looks like a bug.
  demoRepos = (meta.repos && meta.repos.length) ? meta.repos : null;

  const when = meta.recorded_at ? new Date(meta.recorded_at).toLocaleDateString() : "";
  const model = [meta.provider, meta.model].filter(Boolean).join("/");
  const banner = $("demo-banner");
  banner.textContent =
    `Demo mode: replaying a real run recorded${when ? " on " + when : ""}` +
    `${model ? ", generated by " + model : ""}. ` +
    `The username, job description${demoRepos ? " and repo selection are" : " are"} fixed — ` +
    "a different question would need a different recording.";
  banner.hidden = false;
}

initDemoMode();

// ── Ranking ────────────────────────────────────────────────────────

$("rank-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  const user = $("user").value.trim();
  const jd = $("jd").value.trim();
  const status = $("rank-status");

  setBusy($("rank-btn"), true, "Ranking…");
  status.className = "status";
  status.textContent = "Scoring your repos against the JD…";
  $("repo-panel").hidden = true;

  try {
    prefillProfile(user); // in parallel with ranking; best-effort
    lastRank = await api("/api/rank", { user, jd });
    status.textContent = "";
    renderRepoPanel(user);
  } catch (err) {
    status.className = "status error";
    status.textContent = err.message;
  } finally {
    setBusy($("rank-btn"), false, "Rank my repos");
  }
});

function renderRepoPanel(user) {
  if (demoRepos) {
    document.querySelector("#repo-panel .hint").textContent =
      "— fixed to the repos this run was recorded with";
  }

  const kw = lastRank.keywords || [];
  const kwEl = $("jd-keywords");
  if (kw.length === 0) {
    kwEl.innerHTML = "<b>No recognizable tech keywords in this JD.</b> Ranking degrades to zero scores — paste a fuller job description.";
  } else {
    kwEl.innerHTML = "JD requirements: <b>" + esc(kw.map((h) => h.display || h.term).join(", ")) + "</b>";
  }

  const list = $("repo-list");
  list.textContent = "";
  let checked = 0;
  for (const rs of lastRank.repos) {
    const li = document.createElement("li");

    const box = document.createElement("input");
    box.type = "checkbox";
    box.value = rs.repo.name;
    if (demoRepos) {
      box.checked = demoRepos.some((n) => n.toLowerCase() === rs.repo.name.toLowerCase());
      box.disabled = true;
      box.title = "Fixed in demo mode — this run is a recording.";
      li.classList.add("repo-locked");
    } else if (rs.score > 0 && checked < 3) {
      box.checked = true;
      checked++;
    }

    const meta = document.createElement("div");
    meta.className = "repo-meta";

    const name = document.createElement("span");
    name.className = "repo-name";
    name.textContent = rs.repo.name;
    const score = document.createElement("span");
    score.className = "repo-score";
    score.textContent = Math.round(rs.score * 100) + "%";
    meta.append(name, score);

    const terms = document.createElement("div");
    terms.className = "repo-terms";
    terms.textContent = (rs.matched || []).map((m) => termDisplay(m.term)).join(", ") || "nothing in the JD evidenced";
    meta.append(terms);

    const sub = document.createElement("div");
    sub.className = "repo-sub";
    sub.textContent = [rs.repo.language, "pushed " + fmtDate(rs.repo.pushed_at)]
      .filter(Boolean).join(" · ");
    meta.append(sub);

    li.append(box, meta);
    li.addEventListener("click", (e) => {
      if (e.target !== box && !box.disabled) box.checked = !box.checked;
    });
    list.append(li);
  }

  const gaps = lastRank.gaps_preview || [];
  $("gap-preview").textContent = gaps.length
    ? "No evidence yet for: " + gaps.map((g) => g.display || g.term).join(", ") + " (full Gap Report after generating)"
    : "";

  $("repo-panel").hidden = false;
  $("generate-btn").dataset.user = user;

  // Reveal the CV sheet now (still empty of generated content) so the Seeker
  // Profile — just prefilled — can be reviewed and completed while the model
  // generates.
  $("results").hidden = false;
}

// ── Generation ─────────────────────────────────────────────────────

$("generate-btn").addEventListener("click", async () => {
  const repos = [...document.querySelectorAll("#repo-list input:checked")].map((b) => b.value);
  const status = $("generate-status");
  if (repos.length === 0) {
    status.className = "status error";
    status.textContent = "Pick at least one repo.";
    return;
  }

  setBusy($("generate-btn"), true, "Generating…");
  status.className = "status";
  const t0 = Date.now();
  const tick = setInterval(() => {
    status.textContent = `Generating with the local model — this takes minutes, not seconds. (${Math.round((Date.now() - t0) / 1000)}s)`;
  }, 1000);

  try {
    lastGen = await api("/api/generate", {
      user: $("generate-btn").dataset.user,
      jd: $("jd").value.trim(),
      repos,
    });
    status.textContent = `Done in ${Math.round((Date.now() - t0) / 1000)}s via ${lastGen.provider}.`;
    renderResults();
  } catch (err) {
    status.className = "status error";
    status.textContent = err.message;
  } finally {
    clearInterval(tick);
    setBusy($("generate-btn"), false, "Generate CV section");
  }
});

// ── Results ────────────────────────────────────────────────────────

function renderResults() {
  $("results").hidden = false;
  renderCV();
  renderFailures();
  renderDropped();
  renderGaps();
  enterResultStage();
  $("results").scrollIntoView({ behavior: "smooth", block: "start" });
}

// Once there are results the controls have nothing left to say, so they fold
// into a one-line summary and the width goes to the CV and its evidence.
function enterResultStage() {
  const jd = $("jd").value.trim();
  $("run-user").textContent = $("user").value.trim();
  $("run-jd").textContent = jd.split("\n").find((l) => l.trim()) || "";
  $("run-jd").title = jd;
  $("run-provider").textContent = lastGen.provider || "";
  $("run-bar").hidden = false;
  document.body.dataset.stage = "results";
}

$("edit-inputs-btn").addEventListener("click", () => {
  document.body.dataset.stage = "input";
  $("run-bar").hidden = true;
  $("controls").scrollIntoView({ behavior: "smooth", block: "start" });
});

function renderCV() {
  // Tailored Summary: regenerated each run, editable but deliberately not
  // persisted — a summary tailored to one JD is wrong for the next.
  $("cv-summary").textContent = lastGen.summary || "";
  $("cv-summary-section").hidden = !lastGen.summary;

  // Evidenced Skills are derived server-side from the Featured Repos' ranking
  // matches (docs/adr/0005) and arrive already spelled by the lexicon, so the
  // browser neither decides what counts as a skill nor how it is capitalized.
  const skills = lastGen.skills || [];
  $("cv-skills").textContent = skills.join(", ");
  $("cv-skills-section").hidden = skills.length === 0;

  // Each Project Bullet is emitted with its Evidence Citations as siblings:
  // the wrappers are display:contents, so the bullet lands in the paper column
  // and its citations in the rail, on the same grid row (see style.css).
  const wrap = $("cv-projects");
  wrap.textContent = "";
  let shown = 0;
  for (const e of lastGen.entries || []) {
    if (!e.bullets || e.bullets.length === 0) continue;
    shown++;

    const project = document.createElement("div");
    project.className = "cv-project";

    const head = document.createElement("div");
    head.className = "cv-project-head";
    const name = document.createElement("span");
    name.className = "cv-entry-name";
    name.textContent = e.repo_name;
    const dates = document.createElement("span");
    dates.className = "cv-entry-dates";
    dates.textContent = fmtDate(e.start) + " – " + fmtDate(e.end);
    head.append(name, dates);
    project.append(head);

    if (e.html_url) {
      const p = document.createElement("p");
      p.className = "cv-project-link";
      const a = document.createElement("a");
      a.href = e.html_url;
      a.textContent = e.html_url.replace(/^https?:\/\//, "");
      p.append(a);
      project.append(p);
    }

    const ul = document.createElement("ul");
    ul.className = "cv-bullets";
    ul.setAttribute("role", "list");
    for (const b of e.bullets) {
      const li = document.createElement("li");
      li.setAttribute("role", "listitem");

      const text = document.createElement("p");
      text.className = "cv-bullet";
      text.textContent = b.text;

      const cites = document.createElement("div");
      cites.className = "cv-cites";
      for (const c of b.citations || []) {
        const span = document.createElement("span");
        span.textContent = citeLabel(c);
        span.title = c; // the citation itself, in full
        cites.append(span);
      }

      li.append(text, cites);
      ul.append(li);
    }
    project.append(ul);
    wrap.append(project);
  }
  $("cv-projects-heading").hidden = shown === 0;
  updatePageFit();
}

// An Evidence Citation is a path; the rail shows its last segment so two files
// fit one line and the CV's bullet rhythm survives. Directory citations keep
// their trailing slash, because "a whole package" is a different claim from
// "one file".
function citeLabel(path) {
  const clean = path.replace(/\/\*$/, "/");
  const isDir = clean.endsWith("/");
  const parts = clean.replace(/\/$/, "").split("/");
  const last = parts[parts.length - 1] || clean;
  return isDir ? last + "/" : last;
}

// Print length, estimated: the document column's height against the letter page
// box from the print stylesheet. Screen and print metrics differ, so this is
// labelled as an approximation rather than dressed up as a fact.
const PRINTABLE_PX = (11 - 1.1) * 96; // letter minus the @page margins
const PAPER_PAD_PX = 0.65 * 96 * 2;

function updatePageFit() {
  const el = $("page-fit");
  const sheet = $("cv-sheet");
  if (!lastGen || sheet.offsetHeight === 0) {
    el.hidden = true;
    return;
  }
  const pages = Math.max(1, Math.ceil((sheet.offsetHeight - PAPER_PAD_PX) / PRINTABLE_PX));
  el.hidden = false;
  el.classList.toggle("over", pages > 1);
  el.textContent = pages === 1 ? "fits one page" : `≈ ${pages} pages`;
  el.title = "Estimated from the preview against a letter page. " +
    "The print dialog is the authority.";
}

// Dropped Bullets: generated, then refused. Grouped by what they were written
// about, with the validator's reason, because seeing what was refused is how
// you come to trust what was kept.
// One refused bullet: the reason it was refused, then the text that was refused.
// Shared by the Dropped Bullets panel and by a repo whose every bullet went.
function droppedItem(d) {
  const item = document.createElement("div");
  item.className = "dropped-item";
  const reason = document.createElement("span");
  reason.className = "dropped-reason";
  reason.textContent = d.reason;
  item.append(reason, document.createTextNode(d.text));
  return item;
}

function renderDropped() {
  const wrap = $("dropped-out");
  wrap.textContent = "";
  let total = 0;

  const groups = (lastGen.entries || [])
    .map((e) => ({ title: e.repo_name, dropped: e.dropped || [] }));
  groups.unshift({ title: "Tailored Summary", dropped: lastGen.summary_dropped || [] });

  for (const g of groups) {
    if (g.dropped.length === 0) continue;
    total += g.dropped.length;

    const sec = document.createElement("div");
    sec.className = "dropped-group";
    const h = document.createElement("h4");
    h.textContent = g.title;
    sec.append(h);

    for (const d of g.dropped) sec.append(droppedItem(d));
    wrap.append(sec);
  }
  if (total === 0) {
    const p = document.createElement("p");
    p.className = "empty-note";
    p.textContent = "Nothing dropped — every generated bullet passed validation.";
    wrap.append(p);
  }
  $("dropped-count").textContent = total ? "(" + total + ")" : "";
  $("dropped-block").hidden = false;
}

// A repo that produced nothing never became a Featured Repo, so it contributes
// no skills and hides no gap — whether its Evidence Pack failed, generation
// errored, or the validator refused every bullet it wrote.
//
// In that last case the refused bullets are shown right here, and they are the
// most persuasive thing on the page: this is what the model wanted to put on the
// CV, and this is exactly why none of it is there.
function renderFailures() {
  const ul = $("failures-out");
  ul.textContent = "";
  const failures = lastGen.failures || [];
  $("failures-block").hidden = failures.length === 0;
  if (failures.length === 0) return;

  $("failures-note").textContent =
    `${failures.length} chosen repo${failures.length > 1 ? "s" : ""} never became a Project Entry. ` +
    "Everything else in the run still stands.";

  for (const f of failures) {
    const li = document.createElement("li");
    const term = document.createElement("span");
    term.className = "rail-term";
    term.textContent = f.repo;
    const sub = document.createElement("span");
    sub.className = "rail-sub";
    sub.textContent = f.error;
    li.append(term, sub);

    for (const d of f.dropped || []) li.append(droppedItem(d));
    ul.append(li);
  }
}

function renderGaps() {
  const ul = $("gaps-out");
  ul.textContent = "";
  const gaps = lastGen.gaps || [];
  $("gaps-count").textContent = gaps.length ? "(" + gaps.length + ")" : "";
  $("gaps-block").hidden = false;

  if (gaps.length === 0) {
    const li = document.createElement("li");
    li.className = "empty-note";
    li.textContent = "No gaps — every JD requirement is evidenced.";
    ul.append(li);
    return;
  }
  for (const g of gaps) {
    const li = document.createElement("li");
    const term = document.createElement("span");
    term.className = "rail-term";
    term.textContent = g.display || g.term;
    const sub = document.createElement("span");
    sub.className = "rail-sub";
    const adj = (g.adjacent || []).map((m) => `${termDisplay(m.term)} in ${m.repo}`).join(", ");
    sub.textContent = adj ? "closest evidence: " + adj : "no evidence found";
    li.append(term, sub);
    ul.append(li);
  }
}

// ── Copy, PDF ──────────────────────────────────────────────────────

$("copy-btn").addEventListener("click", async () => {
  await navigator.clipboard.writeText(lastGen ? lastGen.markdown : "");
  $("copy-btn").textContent = "Copied";
  setTimeout(() => { $("copy-btn").textContent = "Copy Markdown"; }, 1500);
});

// "Download PDF" = the browser's print dialog with a print stylesheet that
// shows only the CV sheet. Pick "Save as PDF" as the destination.
$("pdf-btn").addEventListener("click", () => window.print());

// An untouched education section would print as a bare EDUCATION rule —
// hide it (and any all-empty entry) for the duration of the print.
window.addEventListener("beforeprint", () => {
  let sectionEmpty = true;
  for (const entry of document.querySelectorAll("#cv-education .cv-entry")) {
    const filled = [...entry.querySelectorAll("[contenteditable]")]
      .some((el) => el.textContent.trim() !== "");
    entry.classList.toggle("print-hide", !filled);
    if (filled) sectionEmpty = false;
  }
  $("cv-education-section").classList.toggle("print-hide", sectionEmpty);
});
window.addEventListener("afterprint", () => {
  for (const el of document.querySelectorAll(".print-hide")) el.classList.remove("print-hide");
});

// ── Helpers ────────────────────────────────────────────────────────

async function api(path, body) {
  let res;
  try {
    res = await fetch(path, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    });
  } catch {
    throw new Error("Cannot reach the TailorCV server — is it running?");
  }
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || `Request failed (${res.status})`);
  return data;
}

function setBusy(btn, busy, label) {
  btn.disabled = busy;
  btn.textContent = label;
}

function fmtDate(iso) {
  const d = new Date(iso);
  if (isNaN(d)) return "";
  return d.toLocaleString("en-US", { month: "short", year: "numeric" });
}

function esc(s) {
  const div = document.createElement("div");
  div.textContent = s;
  return div.innerHTML;
}

// A technology is spelled by the lexicon, server-side — the browser keeps no
// capitalization table of its own, because one that drifts puts "Ebpf" on a CV.
// Ranking sends the display form with every JD keyword, and a repo match can
// only ever be a JD keyword.
function termDisplay(term) {
  for (const h of (lastRank && lastRank.keywords) || []) {
    if (h.term === term) return h.display || h.term;
  }
  return term;
}

loadProfile();

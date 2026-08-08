// TailorCV front-end. Plain JS, no build step: talks to /api/rank and
// /api/generate, renders the ranked repo picker, the demo-styled CV sheet,
// the paste-ready Markdown, the dropped-bullet log, and the Gap Report.

"use strict";

const $ = (id) => document.getElementById(id);

let lastRank = null; // { keywords, repos, gaps_preview }
let lastGen = null;  // { markdown, entries, gaps, keywords, provider }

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
  const contact = [p.email, p.blog, p.html_url && p.html_url.replace(/^https?:\/\//, "")]
    .filter(Boolean).join(" | ");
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

  const when = meta.recorded_at ? new Date(meta.recorded_at).toLocaleDateString() : "";
  const model = [meta.provider, meta.model].filter(Boolean).join("/");
  const banner = $("demo-banner");
  banner.textContent =
    `Demo mode: replaying a real run recorded${when ? " on " + when : ""}` +
    `${model ? ", generated by " + model : ""}. ` +
    "The username and job description are fixed — a different question would need a different recording.";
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
    setBusy($("rank-btn"), false, "Find matching repos");
  }
});

function renderRepoPanel(user) {
  const kw = lastRank.keywords || [];
  const kwEl = $("jd-keywords");
  if (kw.length === 0) {
    kwEl.innerHTML = "<b>No recognizable tech keywords in this JD.</b> Ranking degrades to zero scores — paste a fuller job description.";
  } else {
    kwEl.innerHTML = "JD keywords: <b>" + esc(kw.map((h) => h.term).join(", ")) + "</b>";
  }

  const list = $("repo-list");
  list.textContent = "";
  let checked = 0;
  for (const rs of lastRank.repos) {
    const li = document.createElement("li");

    const box = document.createElement("input");
    box.type = "checkbox";
    box.value = rs.repo.name;
    if (rs.score > 0 && checked < 3) { box.checked = true; checked++; }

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
    terms.textContent = (rs.matched || []).map((m) => m.term).join(", ") || "no JD keywords evidenced";
    meta.append(terms);

    const sub = document.createElement("div");
    sub.className = "repo-sub";
    sub.textContent = [rs.repo.language, "pushed " + fmtDate(rs.repo.pushed_at)]
      .filter(Boolean).join(" · ");
    meta.append(sub);

    li.append(box, meta);
    li.addEventListener("click", (e) => { if (e.target !== box) box.checked = !box.checked; });
    list.append(li);
  }

  const gaps = lastRank.gaps_preview || [];
  $("gap-preview").textContent = gaps.length
    ? "No evidence yet for: " + gaps.map((g) => g.term).join(", ") + " (details after generation)"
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
    renderResults(repos);
  } catch (err) {
    status.className = "status error";
    status.textContent = err.message;
  } finally {
    clearInterval(tick);
    setBusy($("generate-btn"), false, "Generate CV section");
  }
});

// ── Results ────────────────────────────────────────────────────────

function renderResults(selectedRepos) {
  $("results").hidden = false;
  renderCV(selectedRepos);
  $("markdown-out").textContent = lastGen.markdown;
  renderFailures();
  renderDropped();
  renderGaps();
  $("results").scrollIntoView({ behavior: "smooth", block: "start" });
}

function renderCV(selectedRepos) {
  // Tailored Summary: regenerated each run, editable but deliberately not
  // persisted — a summary tailored to one JD is wrong for the next.
  $("cv-summary").textContent = lastGen.summary || "";
  $("cv-summary-section").style.display = lastGen.summary ? "" : "none";

  // Skills: JD keywords evidenced in the selected repos with high-confidence
  // sources (>= README level). Trace-language matches don't earn a skill.
  const picked = new Set(selectedRepos.map((r) => r.toLowerCase()));
  const skills = [];
  for (const rs of lastRank ? lastRank.repos : []) {
    if (!picked.has(rs.repo.name.toLowerCase())) continue;
    for (const m of rs.matched || []) {
      if (m.confidence >= 0.7 && !skills.includes(m.term)) skills.push(m.term);
    }
  }
  $("cv-skills").textContent = skills.map(displayName).join(", ");
  $("cv-skills-section").style.display = skills.length ? "" : "none";

  const wrap = $("cv-projects");
  wrap.textContent = "";
  for (const e of lastGen.entries || []) {
    if (!e.bullets || e.bullets.length === 0) continue;
    const div = document.createElement("div");
    div.className = "cv-entry";

    const head = document.createElement("div");
    head.className = "cv-entry-head";
    const name = document.createElement("span");
    name.className = "cv-entry-name";
    name.textContent = e.repo_name;
    const dates = document.createElement("span");
    dates.className = "cv-entry-dates";
    dates.textContent = fmtDate(e.start) + " – " + fmtDate(e.end);
    head.append(name, dates);
    div.append(head);

    if (e.html_url) {
      const p = document.createElement("p");
      p.className = "cv-entry-link";
      const a = document.createElement("a");
      a.href = e.html_url;
      a.textContent = e.html_url.replace(/^https?:\/\//, "");
      p.append(a);
      div.append(p);
    }

    const ul = document.createElement("ul");
    for (const b of e.bullets) {
      const li = document.createElement("li");
      li.textContent = b.text;
      ul.append(li);
    }
    div.append(ul);
    wrap.append(div);
  }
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
    sec.className = "dropped-repo";
    const h = document.createElement("h3");
    h.textContent = g.title;
    sec.append(h);

    for (const d of g.dropped) {
      const item = document.createElement("div");
      item.className = "dropped-item";
      const reason = document.createElement("span");
      reason.className = "dropped-reason";
      reason.textContent = d.reason;
      item.append(reason, document.createTextNode(d.text));
      sec.append(item);
    }
    wrap.append(sec);
  }
  if (total === 0) {
    wrap.innerHTML = '<p class="empty-note">Nothing was dropped — every generated bullet passed validation.</p>';
  }
  $("dropped-count").textContent = total || "";
}

// A Featured Repo that produced nothing is a different failure from a rejected
// bullet: nothing was judged dishonest, the repo just never got that far. The
// rest of the run still stands, so say which repo dropped out and why.
function renderFailures() {
  const wrap = $("failures-out");
  wrap.textContent = "";
  const failures = lastGen.failures || [];
  if (failures.length === 0) return;

  const p = document.createElement("p");
  p.className = "pane-intro failures-intro";
  p.textContent =
    `${failures.length} featured repo${failures.length > 1 ? "s" : ""} produced no Project Entry. ` +
    "The CV above is everything that did succeed.";
  wrap.append(p);

  const ul = document.createElement("ul");
  ul.className = "failure-list";
  for (const f of failures) {
    const li = document.createElement("li");
    const b = document.createElement("b");
    b.textContent = f.repo;
    const reason = document.createElement("span");
    reason.className = "dropped-reason";
    reason.textContent = f.stage;
    li.append(b, document.createTextNode(" "), reason, document.createTextNode(f.error));
    ul.append(li);
  }
  wrap.append(ul);
}

function renderGaps() {
  const ul = $("gaps-out");
  ul.textContent = "";
  const gaps = lastGen.gaps || [];
  if (gaps.length === 0) {
    const li = document.createElement("li");
    li.className = "empty-note";
    li.textContent = "No gaps — every JD keyword has evidence in the featured repos.";
    ul.append(li);
    return;
  }
  for (const g of gaps) {
    const li = document.createElement("li");
    const b = document.createElement("b");
    b.textContent = displayName(g.term);
    li.append(b);
    const adj = (g.adjacent || []).map((m) => `${m.term} (in ${m.repo})`).join(", ");
    const span = document.createElement("span");
    span.className = "adjacent";
    span.textContent = adj ? ` — no direct evidence; closest adjacent: ${adj}` : " — no evidence found";
    li.append(span);
    ul.append(li);
  }
}

// ── Tabs, copy, PDF ────────────────────────────────────────────────

$("tabs").addEventListener("click", (e) => {
  const btn = e.target.closest(".tab");
  if (!btn) return;
  for (const t of document.querySelectorAll(".tab")) t.classList.toggle("active", t === btn);
  for (const p of document.querySelectorAll(".tab-pane")) {
    p.classList.toggle("active", p.id === "pane-" + btn.dataset.tab);
  }
});

$("copy-btn").addEventListener("click", async () => {
  await navigator.clipboard.writeText($("markdown-out").textContent);
  $("copy-btn").textContent = "Copied!";
  setTimeout(() => { $("copy-btn").textContent = "Copy"; }, 1500);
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

// Canonical lexicon terms → CV-ready capitalization.
const DISPLAY = {
  "go": "Go", "java": "Java", "javascript": "JavaScript", "typescript": "TypeScript",
  "python": "Python", "c++": "C++", "c#": "C#", "rust": "Rust", "kotlin": "Kotlin",
  "php": "PHP", "sql": "SQL", "shell scripting": "Shell scripting", "assembly": "Assembly",
  "react": "React", "next.js": "Next.js", "vue": "Vue", "angular": "Angular",
  "node.js": "Node.js", "express": "Express", "spring": "Spring Boot", "gin": "Gin",
  "django": "Django", "flask": "Flask", "fastapi": "FastAPI", "grpc": "gRPC",
  "graphql": "GraphQL", "rest": "REST APIs", "websocket": "WebSockets",
  "microservices": "Microservices", "tailwind": "Tailwind CSS",
  "mysql": "MySQL", "postgresql": "PostgreSQL", "mongodb": "MongoDB", "redis": "Redis",
  "sqlite": "SQLite", "kafka": "Kafka", "rabbitmq": "RabbitMQ", "elasticsearch": "Elasticsearch",
  "docker": "Docker", "kubernetes": "Kubernetes", "aws": "AWS", "gcp": "GCP",
  "azure": "Azure", "terraform": "Terraform", "ci/cd": "CI/CD", "linux": "Linux",
  "git": "Git", "nginx": "Nginx",
  "authentication": "Authentication (JWT/OAuth)", "security": "Security",
  "intrusion detection": "Intrusion detection", "ddos": "DDoS analysis",
  "networking": "Networking (TCP/IP)", "machine learning": "Machine learning",
  "pytorch": "PyTorch", "tensorflow": "TensorFlow", "pandas": "Pandas/NumPy",
  "agile": "Agile", "testing": "Testing", "oop": "OOP",
  "distributed systems": "Distributed systems",
};

function displayName(term) {
  return DISPLAY[term] || term.charAt(0).toUpperCase() + term.slice(1);
}

loadProfile();

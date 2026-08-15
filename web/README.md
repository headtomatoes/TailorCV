# TailorCV web UI

Three static files, served by the Go binary at `/`. No build step, no framework,
no dependencies, no `node_modules`.

| File | Contains |
|---|---|
| `index.html` | The whole page. Both stages live in one document; `<body data-stage>` switches between them. |
| `app.js` | Ranking and generation calls, rendering, the editable Seeker Profile, and its `localStorage` persistence. |
| `style.css` | Screen layout and the print stylesheet. |

That was a deliberate choice, not an unfinished one. The UI is a form, a list of
tick-boxes and a document — a toolchain to produce it would be larger than it
is, and a portfolio project a stranger can run should not begin with `npm
install`.

## Layout

The CV sheet and the evidence rail are **one CSS grid**, so a Project Bullet and
the files that justify it share a grid row and stay aligned as content reflows.
Nested lists use `display: contents` to become grid items in that same grid.

Two consequences worth knowing before editing `style.css`:

- The paper is painted by `.cv::before` with `position: absolute`, not placed in
  the grid. `grid-row: 1 / -1` counts *explicit* grid lines, and every row here
  is implicit, so a grid-placed sheet covers exactly one row.
- `[hidden] { display: none !important }` is set globally, because any class
  that sets `display` beats the user-agent `[hidden]` rule — and a "hidden"
  element that still occupies a grid cell pushes everything after it into the
  wrong column.

Printing yields the CV sheet alone: the rail, the toolbar, the controls and the
editing affordances are all screen-only.

## Seeker Profile

The header and education are the Job Seeker's own statement, so evidence rules
don't apply to them. They are `contenteditable`, saved to `localStorage` under
`tailorcv.profile`, and never sent anywhere except back to your own browser.

Ranking a username prefills empty header fields from the GitHub Users API and
never overwrites something already typed. GitHub has no education or phone
field; those are typed once and persist.

The Tailored Summary is deliberately **not** persisted — a summary tailored to
one job description is wrong for the next.

# UI/UX Brief
## AI Usage & Organizational Data Leakage Monitoring System — Admin Dashboard

**Version:** 1.0 | **Status:** As-built | **Applies to:** `dashboard/`

Companion to [`02_TRD_Technical_Requirements_Document.md`](02_TRD_Technical_Requirements_Document.md) §8.
This document is the reference for building any new screen. Everything here is
implemented in `dashboard/src/index.css` and the page components beside it.

---

## 1. What this interface is for

An admin opens this dashboard to answer one of four questions:

1. **Is the fleet reporting?** — which machines have the agent, which have gone quiet.
2. **What leaked?** — what sensitive text was sent to an AI tool, from where, how bad.
3. **What AI tools are in use?** — what is installed across the estate, and where.
4. **What counts as sensitive?** — the names, projects, and identifier formats being matched.

### 1.1 The one design constraint that shapes everything

**This is a detect-and-report tool, not a filter.** It never blocks an employee.
By the time an admin sees a row, the text has already been sent. The interface
therefore has no urgency theatre — no red alarm states, no blinking, no modal
interruptions, no notification badges demanding action.

The tone is a **ledger, not an alarm panel**. Reference material an admin reads
carefully, because the decisions that follow are HR decisions about real
colleagues, and a UI that inflames them is doing harm. This is also why severity
is encoded by weight rather than hue (§3.3), why snippets are never truncated
mid-word into something more damning than the original, and why the
LLM explanation carries a visible caveat that it is an inference, not a fact.

### 1.2 Who is looking

| Role | Sees | Consequence for the UI |
|---|---|---|
| **Super Admin** | Everything, all departments | Gets Departments and Admin accounts sections; endpoint reassignment |
| **Department Admin** | Only their own department | Those sections are *not rendered* — and are also absent from the Configuration side-nav, so no link scrolls nowhere |

UI gating reads the role from the JWT for convenience only. **Every scope
decision is re-enforced server-side.** Hiding a control is never the security
boundary.

---

## 2. Design tokens

Defined once on `:root` in `dashboard/src/index.css`. Never hard-code a hex
value in a component.

### 2.1 Surfaces

| Token | Hex | Used for |
|---|---|---|
| `--bg` | `#e3ebf7` | Page ground; nav bar at 90% mix with blur |
| `--bg-2` | `#edf3fb` | Row hover, chip fill, footer strips, table header bands, form blocks |
| `--paper` | `#f9fbfd` | Cards, boards, fields, inactive segmented buttons |

Three surfaces, deliberately close in value. Depth comes from **borders and
shadow**, not from strong tonal jumps, which keeps long tables calm.

### 2.2 Ink

| Token | Hex | Used for |
|---|---|---|
| `--ink` | `#03152f` | Headings, hostnames, figure values, active tab |
| `--ink-2` | `#103f86` | Body copy, table cells, inactive tabs, chip text |
| `--ink-3` | `#4884bc` | Mono eyebrows, table headers, secondary lines, placeholders |

### 2.3 Structure

| Token | Hex | Used for |
|---|---|---|
| `--line` | `#c6d7ed` | Every border and rule |
| `--line-2` | `#afc8e3` | Hollow status rings, dashed "absent" states, em-dash prefixes |

### 2.4 Navy scale

| Token | Hex | Used for |
|---|---|---|
| `--g900` | `#031838` | Active filter fill, `Installed` cells, critical chips, row-menu hover |
| `--g800` | `#062451` | Button hover |
| `--g700` | `#092f68` | Brand mark; primary button rest |
| `--g600` | `#114086` | Tab underline, live dot, focus/hover accents |
| `--g400` | `#558bbd` | Focus ring border, with `rgba(85,139,189,.24)` glow |

`--signal` (`#b5651d`) is defined but **currently unused**. It is reserved for a
genuinely exceptional state. Reach for it only when something is wrong with the
*system* — never to make a detection look scarier.

### 2.5 Depth and motion

| Token | Value |
|---|---|
| `--sh-s` | `0 1px 2px rgba(3,24,56,.05)` — fields, figure cards, segmented controls |
| `--sh-m` | `0 1px 2px rgba(3,24,56,.04), 0 10px 30px rgba(3,24,56,.07)` — boards, cards, panels |
| `--e-out` | `cubic-bezier(.16,1,.3,1)` — **every** transition |

| Transition | Duration |
|---|---|
| Nav tab underline | 420ms |
| Field focus | 250ms |
| Buttons, tabs, links | 200ms |
| Row hover | 180ms |

Nothing animates on load, and no chart animates (`isAnimationActive={false}`) —
a number that counts up is a number you cannot read yet.

---

## 3. Typography

Three families, each with one job. Mixing them is the primary way this interface
signals *what kind of thing* a value is.

| Role | Family | Job |
|---|---|---|
| **Display** | Libre Caslon Text 400 | Page and section headings, figure values |
| **Body** | Archivo 400/600 | All prose, labels, buttons, form values |
| **Mono** | IBM Plex Mono 400 | Machine-generated values and structural labels |

Always ship the fallback stack — `Georgia` for display, `Segoe UI`/`system-ui`
for body, `Cascadia Mono`/`Consolas` for mono.

### 3.1 Scale

| Element | Size | Family |
|---|---|---|
| Page H1 | 34px | Display |
| Endpoint hostname H1 | 38px | Mono |
| Figure value | 32px | Display |
| Section title | 23px | Display |
| Card title | 20px | Display |
| Subline | 15px | Body |
| Base / table cell | 14.5px | Body |
| Hostname in table | 14px | Mono |
| Tabs, buttons, filters | 13.5px | Body |
| Timestamps, categories, sources | 13px | Mono |
| Page eyebrow | 10px / `.14em` | Mono |
| Table header, chip, figure label | 9.5px / `.14em` | Mono |

### 3.2 The mono rule

**Mono means "the machine wrote this."** Hostnames, timestamps, version strings,
category slugs, source names, regex patterns, usernames, UUIDs, severity chips.

**Body means "a person wrote this."** Prose, descriptions, tool display names,
flagged snippet text.

This is why `personnel_name` is mono but `Draft an exit letter for Hassan Sumra`
is not — one is a system enum, the other is something a colleague typed. Keeping
them typographically distinct stops an admin reading a slug as a sentence.

Mono is also used at 9.5px with `.14em` tracking for **structural labels** —
eyebrows, table headers, footer strips. At that size it reads as a system label
rather than as content, which is exactly the intent.

### 3.3 Severity is weight, not colour

| Severity | Treatment |
|---|---|
| `critical` | Filled `--g900` block, `--paper` text |
| `high` | Solid 1px `--ink-2` border, `--paper` ground |
| `medium` | **Dashed** `--line-2` border, `--ink-3` text, transparent |

The original implementation used red / orange / amber. Those three hues sit
close together, and red-vs-amber is precisely the pair that collapses for the
~8% of men with red-green colour deficiency — worst of all on a stacked area
chart where bands touch.

Severity is **ordinal**, so it is encoded in ink weight and border style, which
survive any colour vision and also survive printing in greyscale. The same logic
drives the discovery matrix: `Installed` is a filled block, `Not seen` is a
dashed ghost **of identical size**, so the grid reads as a pattern before a
single word is parsed.

The trend chart follows suit with a single navy ramp, dark to light:

| Series | Hex |
|---|---|
| critical | `#031838` |
| high | `#3f6fa8` |
| medium | `#a9c6e2` |

Darker = worse. Stack order puts the heaviest band on the baseline so the
darkest mass anchors the chart rather than floating on top.

---

## 4. Layout

| Property | Value |
|---|---|
| Container | `max-width: 1560px`, `padding-inline: 20px` |
| Nav | 58px, sticky, `backdrop-filter: blur(14px)` over `--bg` at 90% |
| Page padding | 34px top, 56px bottom |
| Scroll-margin for anchors | 86px (58px nav + 28px breathing room) |

### 4.1 Radii

| Element | Radius |
|---|---|
| Boards, cards, panels | 12px |
| Figure cards, form blocks | 10px |
| Buttons, fields, segmented controls, cells | 8px |
| Chips, version pills | 7px |
| Brand/role pill | 6px |

### 4.2 Table geometry

18px cell padding, 24px on the first and last columns. Header row sits on
`--bg-2` with a `--line` bottom rule. The last row drops its border — the card
edge already terminates the list.

Wide tables scroll inside `.board-scroll` (`overflow-x: auto`). **The page body
must never scroll horizontally.**

---

## 5. Component inventory

| Class | What it is |
|---|---|
| `.board` | The standard data card: paper, border, 12px, `--sh-m`, clipped |
| `.data-grid` | Table inside a board |
| `.board-foot` | `--bg-2` strip closing a board: count on the left, a standing fact on the right |
| `.card` | Board variant with a `.card-head` for a title and controls |
| `.figure` | Small bordered stat card: mono label over a display-face number |
| `.filters` / `.filter` | Joined segmented control; active is a solid `--g900` block |
| `.chip` / `.sev` / `.version-chip` | Small bordered value tags |
| `.status-dot` | 8px; filled `--g600` with a `0 0 0 4px rgba(17,64,134,.10)` halo when live, hollow `--line-2` ring when idle |
| `.cell-on` / `.cell-off` | Discovery matrix presence/absence |
| `.underline-input` / `.underline-select` | Bottom-border-only fields, used on Configuration |
| `.btn-solid` / `.btn-outline` / `.danger-btn` | Buttons |
| `.side-nav` / `.side-link` | Configuration section nav with scrollspy |

### 5.1 Page anatomy

Every list page follows the same skeleton, which is what makes five different
screens feel like one product:

```
eyebrow (mono, uppercase)      what kind of page this is
H1 (display)                   what it is
subline (body)                 one sentence on what you are looking at
figures (right)                the three or four numbers worth knowing
─────────────────────────────
controls                       filters left, search right
board                          header band · rows · footer strip
```

### 5.2 Empty and pending states

Never a bare blank. Every board distinguishes **"nothing exists yet"** from
**"nothing matches your filter"** — they need different actions from the reader:

- `No endpoints have checked in yet` vs `No endpoints match this view`
- `No flagged events for this endpoint` vs `No events at this severity`
- `No patterns configured. Add one to switch Stage 1 identifier matching on.`

Loading is the word `Loading…` in `.state-msg`. No skeletons: the data sets are
small and a skeleton that flashes for 80ms is worse than a word that doesn't.

---

## 6. Interaction rules

### 6.1 Focus

Every focusable element takes `--g400` on the border plus a
`0 0 0 3px rgba(85,139,189,.24)` glow, on `:focus-visible` only — so keyboard
users get a clear ring and mouse users don't get one on every click.

### 6.2 Rows

Whole rows are clickable where they lead somewhere. The row-level `…` action
button calls `stopPropagation()` so it never fires the row navigation behind it.
Hover-revealed actions must still appear on `:focus-visible`, or they are
unreachable by keyboard.

### 6.3 The Configuration scrollspy

`dashboard/src/hooks/useScrollSpy.js`. Three failure modes a naive implementation
hits, all handled:

1. **The last section is shorter than the viewport**, so its top never reaches
   the nav and it can never activate. Reaching the bottom of the page forces the
   final id.
2. **Several sections are on screen at once.** Take the *last* whose top has
   passed the nav offset — the one being read — not the first one intersecting.
3. **Clicking sweeps past intermediate sections** during the smooth scroll,
   flickering the highlight. A click locks the target until the scroll settles.

The nav list is built from the sections that actually render for the current
role, so a Department Admin never gets a link to a section that isn't there.

### 6.4 Live data

The PII board holds a WebSocket open and prepends matching events. Connection
state is always visible: a `--g600` dot with `Live`, or a `--line-2` dot with
`Reconnecting…`. It reconnects on a 3s timer. **The indicator never lies about
staleness** — an admin must be able to trust that an empty board means no
detections, not a dead socket.

Incoming events are filtered client-side against the active filters before being
prepended, so a live arrival cannot appear in a view that excludes it.

### 6.5 Destructive and irreversible actions

There are none in this UI, by design — no delete-endpoint, no purge. The
strongest actions are `Mark false positive` (reversible) and
`Delete` on an identifier pattern (re-addable). Retention deletion happens
server-side on a schedule, never by a button.

---

## 7. Writing style

| Rule | Do | Don't |
|---|---|---|
| Sentence case everywhere except mono labels | `PII leakage board` | `PII Leakage Board` |
| Say what the number is | `Endpoints covered 1 of 2` | `Coverage: 50%` |
| Name the absence | `Not reported`, `Not identified`, `Never` | `—`, `N/A`, `null` |
| Label what is true, not what was mocked | `Last check-in` | `Last scan`, when no scan timestamp exists |
| Caveat inferences | `AI-generated interpretation, not a verified fact — treat as a hint for triage, not a conclusion.` | Presenting an LLM guess as finding |

Footer strips carry a **standing fact**, not a status: `Heartbeat interval 5 min`,
`Snippets stored redacted`, `Bands stack to the daily total`. They answer the
question a reader is about to ask about the data above them.

### 7.1 Honesty over fidelity

Where a mockup label and the data disagree, **the label changes**. Two live
examples:

- `LAST SCAN` became `Last check-in`, because no fleet-wide scan timestamp is
  exposed and the nearest real value is the most recent heartbeat.
- `Hover a cell for the last sighting` became `…for the last check-in`, because
  `EndpointInventory.last_seen` is not returned by the endpoint that feeds the
  matrix.

An admin making an HR decision must not be misled about when a machine was last
seen. A label that overstates what the system knows is a defect, not a detail.

---

## 8. Accessibility checklist

- [ ] No information carried by hue alone — severity, presence, and status all
      encode in weight, fill, or border style as well
- [ ] Focus visible on every interactive element
- [ ] Hover-revealed controls also appear on `:focus-visible`
- [ ] Icon-only buttons carry `aria-label`
- [ ] Active nav item carries `aria-current`
- [ ] Inputs have a real label or `aria-label`
- [ ] Wide content scrolls in its own container, never the page body
- [ ] Anchor targets clear the sticky nav via `scroll-margin-top`
- [ ] Layout reflows below 900px (Configuration unsticks and stacks)

---

## 9. Extending this system

When adding a screen:

1. Start from the §5.1 skeleton. Consistency of structure is doing more work
   here than any individual style choice.
2. Use tokens. If a value you need is not in §2, add it to `:root` rather than
   inlining a hex.
3. Check the class name against Tailwind's utilities before using it. Single
   common words (`.grid`, `.table`, `.card`, `.block`) will collide, and the
   collision is silent — see TRD §8.
4. Encode ordinal data in weight, not hue.
5. Write the empty state and the pending state before the populated one.
6. If a label and the data disagree, change the label.

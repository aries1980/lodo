---
title: "Features"
weight: 5
---

Lodo is a personal, local-first scheduler. Logseq holds intent, Lodo decides *when*,
Google Calendar shows the result.

## How it fits together

```mermaid
flowchart LR
    LS[("Task backend<br/>Logseq, Keep, or SQLite<br/>Tasks, Time Maps")]
    CFG[/"config.yaml + credentials"/]
    CAL[("Google Calendar")]
    LODO{{"Lodo CLI"}}
    DB[("SQLite")]
    LS <-->|authored blocks| LODO
    CFG --> LODO
    CAL -->|busy time + user edits| LODO
    LODO -->|Managed Events| CAL
    LODO <-->|assignments| DB
```

* **Logseq, Google Keep, SQLite task lists and the TUI are the interfaces for intent.**
  Tasks and Time Maps live in the backend. The TUI authors a Task and writes the
  block on save. A missing Time Maps page is created on confirmation. The Schedule
  is not written back to any backend.
* **The Schedule lives in SQLite.** The calendar is a projection of it.
* **A CLI you invoke.** `check`, `forecast`, `schedule`, `refresh`, `explain <query>`,
  `auth google`. Cron calling `lodo schedule` is the intended deployment; `explain`
  drills into one Task (why placed, left short, or blocked).

See [Specifications](specs/) for the full language — start with the
[Glossary](specs/glossary.md) — and [Guides](../guides/) for task entry.

## Task backends

Intent lives in one or more **task backends**, merged into one Schedule:

* **Logseq** (default) — full hierarchy, native markers, `depends::`,
  page-level property inheritance.
* **Google Keep Personal** (`keep-personal`) — checklist items are Tasks,
  one label-filtered note set per source, multiple accounts supported. Flat:
  no containers, no `depends::`, no inheritance; each item carries its own
  properties. Write-enabled `schedule` is blocked while the unofficial
  transport is unverified.
* **SQLite task lists** — a local task database that works offline with no
  extra app, account, or network. Task lists are pages and blocks are raw
  markdown, so hierarchy, properties, `depends::`, sequential chains, Time
  Maps, and full-block TUI edits work like Logseq. SQLite-only runs need no
  credentials file; `lodo sqlite db` and `lodo sqlite vacuum` inspect and
  maintain the database. See [SQLite Task Backend](specs/sqlite-backend.md).

See [Backends](specs/backends.md), [Keep Integration](specs/keep-integration.md)
and [Entering Tasks in Keep](guides/entering-tasks-keep.md).

## Tasks, Plans, Pins

* A **Task** is a `TODO` / `DOING` block with an explicit `duration::`
  (`90m`, `2h`, `1h30m`). No duration = note, never scheduled.
* **Plan** (`plan-start::` / `plan-end::`, day-granular) says *when by*:
  flexible, complete-by, no-earlier-than, or a window.
* **Pin** (`scheduled::`, exact date-time) says *exactly when* and never moves.
* **Deadline** (`deadline::`) is reference only — it never places a Task.
* **Priority** (`priority::` A/B/C) orders Tasks competing for the same hours.

Spec: [Tasks](specs/tasks.md), [Scheduling](specs/scheduling.md).

## Time Maps — which hours of the week

Named weekly patterns (`Deep Work`, `Errands`, `Weekends`), authored on the
`Time Maps` page: a graph page in Logseq, a text note in Keep, or a task list
in SQLite.

```markdown
- Deep Work
  - Mon-Fri 09:00-11:00
  - Sat 10:00-12:00 yellow
- Errands
  - Sat 10:00-13:00
```

Each window carries a tier: green first, then yellow, then red.
A Task names its maps with `time-map:: deep-work` (or inherits from parent
blocks / page / default map in Logseq) and spills into the default map when
full.

Spec: [Time Maps](specs/time-maps.md).

## Dependencies and nesting

* `depends:: ((uuid)), ((uuid))` — strict finish-to-start, AND across refs.
* `order:: sequential | parallel` on a parent chains leaf Tasks in outline order.
* Parents with Task children are **containers** — never scheduled themselves.
* `DONE` / `CANCELLED` satisfies dependents; a `DONE` parent suppresses its subtree.

Spec: [Tasks — Dependencies & Nesting](specs/tasks.md#dependencies--what-waits-for-what).

## Scheduling — front-load, never guess

* Order: Pins first, then topological (deps before dependents), then time-bound
  by `plan-end::`, then flexible by priority and outline order.
* Front-loaded inside one tier: earliest fitting hours win.
* A no-change run is a strict **no-op**. Same inputs = identical Schedule.
* Infeasibility is **reported, never silently resolved**: shortfall with
  hours needed vs available, `blocked by …`, pin violations, cycles.

Spec: [Scheduling](specs/scheduling.md).

## Calendar — one write, many read

* Exactly one **write calendar** (`calendar.id`). Every Managed Event carries
  `lodo=true` and a deterministic id — re-inserts are idempotent.
* Any number of **read calendars** (`calendar.read_calendars`) contribute busy
  time only, never written to.
* Moves become **Pinned Blocks**, deletes **stand down** that Block until the
  Task's inputs change. `refresh` folds edits without recomputing.

Spec: [Calendar Integration](specs/calendar.md).

## Multiple graphs

Work, family, personal graphs merge into one Schedule:

```yaml
logseq:
  graphs:
    - name: work
      api_url: http://127.0.0.1:12315/api
      default_time_map: deep-work
    - name: family
      api_url: http://127.0.0.1:12316/api
      default_time_map: weekends
```

Each graph needs its own Logseq window on its own HTTP port (one endpoint =
current graph only). Remote graphs require HTTPS; private or self-signed CAs
are trusted through `ca_file` globally or per graph, never by disabling
verification. SQLite task databases can be mixed in after graphs and
Keep sources with `sqlite.sources`. The canonical `Time Maps` page is read
from the first source; each source names a `default_time_map`, and any explicit
`time-map::` on a Task, parent block, or page overrides it. `depends::` and
`order::` chains stay source-local. See [Configuration](specs/configuration.md),
[Logseq Integration](specs/logseq-integration.md), and
[SQLite Task Backend](specs/sqlite-backend.md).

## What Lodo is not (v0.1)

Bundling, buffers, auto-defer, zones/budgets, recurring habits, Outlook/iCloud,
a Schedule written back into the graph, NLP, any UI beyond the TUI. Full list in
[Scope](specs/scope.md).

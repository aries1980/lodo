---
title: "Backends"
weight: 75
---

> Status: **draft.**

Lodo reads Tasks and Time Maps from a **task backend** and projects the
Schedule onto one Google Calendar. The backend holds user intent about
work; the calendar is a projection of the Schedule, never a second source
of intent.

Four backends exist. They are interchangeable at the Schedule level:
resolution, planning, reconciliation and the store never know which one a
Task came from.

| Backend | Source | Account | How Lodo talks to it |
| --- | --- | --- | --- |
| Logseq (file and DB graphs) | A Logseq graph over its HTTP API | n/a (local app) | `logseq.*` config + API token |
| Google Keep Personal (`keep-personal`) | Keep notes via the private mobile sync API | Free personal `@gmail.com` | Account email + master token, refreshed per run |
| Google Keep Workspace (`keep-workspace`, not usable yet) | Keep notes via the official REST API | Workspace Enterprise | Same Google OAuth grant as Calendar + `keep` scope |
| SQLite task lists | Local SQLite task database (`tasks.db`) | n/a (local file) | `sqlite.sources` config + path; no credentials |

The split is by account type because the two Keep access paths are
entirely different protocols. The mobile path powers `keep-personal` and
supports multiple accounts, one source each. The official API is the
Workspace path; its published schema is too limited for Lodo's checklist
mapping today, so it remains scaffolding. See [ADR 0026](../ADRs/0026-task-backends-behind-a-graph-seam.md)
for why the seam looks like this.

## Choosing one

- **Logseq** stays the default: full hierarchy (containers, sequential
  chains, ancestor inheritance), native markers and properties, local
  HTTP reads. Use it unless you want your Tasks in Keep.
- **Keep Personal** fits personal `@gmail.com` accounts. Checklist items
  are Tasks; one label-filtered note set is one source. Multiple accounts
  are separate sources. Each item carries its own properties: there is no
  inheritance, no hierarchy, and no usable `depends::`/`order::`. The
  transport is unofficial, so budget for re-authentication if Google
  changes it. TUI reloads and stale-write guards resync each Keep Personal
  source once before reading, and writes stage node mutations until the sync
  API acknowledges them; hidden, archived, unnamed and type-changed notes
  stay protected by visibility and list-type checks. Keep reads flatten
  checklist items, but deleting a parent also removes its nested children;
  the TUI delete confirmation reports that nested scope through the adapter
  (or explicitly warns that the impact is unknown). Write-enabled
  `lodo schedule` is blocked until the transport is verified
  (`lodo forecast`, `lodo check`, and `lodo schedule --dry-run` remain
  supported).
- **Keep Workspace** is not usable yet; the official API does not expose
  list-item ids, labels or note updates.
- **SQLite** is the local default for scheduling without an extra app,
  account, or network. A task list is a page and a block row is raw markdown
  with full hierarchy, properties, `depends::`, sequential chains, Time Maps,
  and TUI full-block edits. It lives in a task database separate from the
  disposable Schedule state; SQLite-only runs need no credentials file. See
  [`sqlite-backend.md`](./sqlite-backend.md).

TUI stale-write guards compare content, marker, native properties and target
identity, hide overwrite for missing targets in keys, footer and help, and
recheck the version shown before overriding, preserving the draft and
refreshing the conflict if it moved or changed again. SQLite writes apply an
atomic conditional transaction; adapters without a backend-side atomic
precondition keep the residual last-write-wins race between recheck and write.

Backends mix freely: `logseq.graphs`, `keep.sources`, and `sqlite.sources`
merge into one run, ordered Logseq-first, then Keep, then SQLite. Canonical
Time Maps still come from the first source; cross-source dependencies and
chains stay unsupported, like cross-graph chains today.

## Keep limitations (both flavours)

Keep has no hierarchy, no markers beyond checked/unchecked, no per-item
ids you choose, and no page properties. The full list lives in
[`keep-integration.md`](./keep-integration.md#unsupported-on-keep): read
it before moving Tasks to Keep, because several Logseq shapes
(containers, sequential chains, `DOING`/`CANCELLED`, `depends::` between
items) do not survive the move.

## Setup

- Logseq: [`logseq-integration.md`](./logseq-integration.md) and
  [`configuration.md`](./configuration.md).
- Keep Personal, step by step with multiple accounts:
  [`keep-integration.md`](./keep-integration.md), and the authoring
  walkthrough: [Entering Tasks in Keep](../guides/entering-tasks-keep.md).
- SQLite task lists, schema, SQL authoring, and maintenance commands:
  [`sqlite-backend.md`](./sqlite-backend.md).

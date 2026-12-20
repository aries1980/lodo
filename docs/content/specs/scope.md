---
title: "Scope"
weight: 30
---


> Status: **draft (v0.1).**

## In scope for v0.1

The core loop: **read Tasks from Logseq → decide when → write Blocks to Google Calendar → reconcile on refresh.**

- **Single-user, self-hosted, local-first.** No accounts, no multi-tenancy, no server. A CLI you invoke; cron calling `lodo schedule` is the intended deployment.
- **Intent is authored in Logseq or in the TUI.** The graph, reached over the HTTP API, is what a later run reads, with explicit writes only: when the Time Maps page is missing, Lodo offers to create it with recommended defaults on explicit confirmation; and the TUI saves one full block on explicit `$EDITOR` quit after the per-Task validation gate, completes a Task (`c`), or deletes it after confirmation (`d`) (see [`tui.md`](./tui.md) and [ADR 0017](../ADRs/0017-tui-edits-logseq-blocks-on-explicit-save.md)). File-based (OG) and DB (2.x) graphs are both supported; see [`logseq-integration.md`](./logseq-integration.md#flavours).
- **Tasks** = `TODO`/`DOING` blocks with an explicit `duration::`. Duration is the gate.
- **Plan** = optional `plan-start::`/`plan-end::` date bounds; absent bounds mean flexible ("as soon as possible").
- **Pin** via Logseq's native `scheduled::`; **Deadline** via native `deadline::`; **Priority** via native `priority::` (A/B/C).
- **Dependencies** via `depends:: ((uuid))` (strict finish-to-start, AND, full-gate) plus SkedPal-parity nesting: containers (parents with Task children unscheduled), `order:: sequential|parallel` chains, block-cascade inheritance, DONE-parent suppression.
- **Time Maps** authored in the graph on a configurable page, in a line-based format, with green/yellow/red preference tiers.
- **Scheduling**: front-loading, deterministic, minimal-churn displacement; a no-change run is a strict no-op. Highlights the rules in [`scheduling.md`](./scheduling.md).
- **Infeasibility** is reported, never silently resolved: no Auto-Defer, no plan or Time-Map violation. Partial placement is allowed with a reported shortfall. For reported shortfalls, `check`/`forecast`/`schedule` emit advisory-only suggestions (extend plan-end when it bounds placement, spill to allowed default tier if free, add Time Map hours on specific days, reduce duration, fix blockers/maps) in human text and `--json` (`reason`, `change`, `impact`, `tier`); Lodo never applies them automatically.
- **Google Workspace Calendar** only: one write calendar plus shared read calendars for
  busy time. Managed Events identified by private extended properties; moves become
  Pinned Blocks, deletes stand the Task down, everything else is busy time.
- **Configuration** in a file, secrets in a `0600` credentials file; no secrets in the graph.
- **CLI**: bare `lodo` TUI (list, raw-block view, `$EDITOR` editing with validation, complete/delete), `check`, `forecast`, `schedule`, `refresh`, `explain <task-id|uuid|query>`, `auth google`.

## Out of scope (roadmap, not v0.1)

Each of these is a deliberate deferral, not an oversight. They are roughly ordered by how
soon they are likely to matter.

- **Bundling** — packing small Tasks into shared events.
- **Minimum Block Length** as a user property — v0.1 leans on granularity plus "largest-first" splitting.
- **Buffers** and **Auto-Defer**.
- **Zones and budgets** — the zero-sum balancing layer.
- **Recurring Tasks and habits.**
- **Sequential one-at-a-time gating** (sequential chains schedule upfront in order).
- **Multiple Plans per Task.**
- **Applying suggestions automatically** (suggestions themselves are in scope as advisory-only; any command that applies them remains future work).
- **Outlook and iCloud** calendars.
- **A read-only projection into the graph** (`lodo-*` mirror).
- **NLP** parsing of Task titles.
- **Any Lodo UI beyond the TUI** — a Status Tracker, board, or calendar view is not built. The TUI authors Task intent and edits blocks; it does not plan, and it does not touch the calendar or the store.

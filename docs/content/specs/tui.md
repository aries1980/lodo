---
title: "TUI"
weight: 110
---


> Status: **draft (v0.1).** Definitions live in [`glossary.md`](./glossary.md).

Bare `lodo` opens an interactive terminal UI over the same resolved Tasks the
CLI commands use. The TUI is an interface for intent, beside any task backend
(Logseq, Keep, or SQLite): a Task
list, a raw-block viewer, and a validated editor. A save writes the block into
the backend ([ADR 0017](../ADRs/0017-tui-edits-logseq-blocks-on-explicit-save.md)).
It does not plan, and it does not touch the calendar or the store.

## Entry

| Invocation | Behaviour |
| --- | --- |
| `lodo` with zero args on an interactive terminal (stdin and stdout are TTYs) | TUI |
| `lodo --help`, any subcommand, `lodo --json`, or zero args without a TTY | existing CLI path (help or the subcommand); the TUI never starts |

`--config` still selects the config file. `--json` never launches the TUI:
machine-readable output stays pipeable.

## List

The TUI lists resolved Tasks in a table: Task text, graph, duration,
Time Maps, priority, deadline. The rows are the `forecast`/`check` Task set
in outline order; graph issues are counted, not listed (see `lodo check`).
Keys: `enter` opens the view, `e` edits the full block, `n` adds a new Task,
and `q` quits.

## New (`n`)

`n` creates one top-level Task in a chosen backend that supports appending
task blocks (`logseq`, `logseq-db`, `sqlite`, `keep-personal`). Sources with
other backends (`keep-workspace` or unknown ids) are not writable and are
excluded; if none are writable the list stays open with a status message.

1. If more than one writable task source is configured, a picker lists them in
   source order; a single writable source is selected automatically.
2. A picker lists that source's task lists/pages, excluding the `Time Maps`
   page. On backends that support page creation (`logseq`, `logseq-db`,
   `sqlite`) it also offers `+ new page…`; `keep-personal` only offers existing
   list notes because `CreatePage` there creates a text note.
3. The full block opens in the same `$VISUAL`/`$EDITOR` flow with a `TODO` +
   `duration::` template. Indented `# lodo-tui:` hint lines are stripped on
   return.
4. The new block is validated before any write with the same in-graph overlay
   and `resolve` rerun as an edit: it must remain a `TODO`/`DOING` Task with
   a positive `duration::`, and issues naming it (`bad-property-value`,
   `todo-missing-duration`, `unknown-time-map`, `unknown-dependency`,
   `dependency-cycle`, …) block the save. `unknown-property` stays advisory.
   The new-page name must be non-empty, not the Time Maps page, and unique
   case-insensitively within the source.
5. Saving calls `CreatePage` when the list is new, then `AppendBlock` on the
   selected source, reloads, and selects the new Task. New-page creation is
   retried idempotently if the page already exists. Nothing is written until
   the editor save passes validation; `esc` discards.

## View (`enter`)

`enter` shows the selected block's full raw `Content` in a scrollable
viewport with syntax highlighting layered on, never transformed: `**bold**`,
`` `code` ``, `[[links]]`, `((uuid))` block refs and `key:: value` property
lines stay verbatim, only colorized. A footer shows the resolved effective
properties (duration, Time Maps, priority, deadline) and marks inherited
values with their source. Viewing is read-only: no calendar, store, or backend
I/O.

## Edit (`e`)

`e` edits the full block in `$VISUAL` / `$EDITOR` (fallback `vi`):

1. The full block `Content` is written to a temp file with `# lodo-tui:`
   hint lines, which are stripped on return and never saved.
2. The TUI suspends, the editor runs, and the edited file is read back.
3. The edit is validated (see below) before any backend write.
4. A clean edit saves through the backend (Logseq `update_block`, Keep
   note update, SQLite task block `UpdateBlock`) and the list
   re-resolves with the cursor kept on the same Task.
5. A blocked edit stays in the TUI with the issues listed: `e` re-edits,
   `t` fixes `time-map::` from a dropdown of resolved slugs
   (`(default)` clears the line), `esc` discards.

## Validation gate

Validation overlays the edited `Content` onto an in-memory copy of its graph
and reruns `resolve` — the same logic `check` uses. The save is blocked on
any issue referencing that Task or block, except `unknown-property` (left
alone by design). Demoting a Task (removing `duration::`, unmarking
`TODO`/`DOING`) does not validate: v0.1 edits keep the block a Task.

`time-map::` slugs must resolve against the graph's Time Maps; `duration::`,
`priority::`, `order::`, `depends::`, `deadline::`, `plan-start::`,
`plan-end::`, and `scheduled::` parse with the same rules as
[`tasks.md`](./tasks.md). Unknown `time-map::` offers the dropdown fix
without forcing a re-edit.

## What the TUI never does

- No planning, no Schedule, no suggestions.
- No calendar reads or writes; no store reads or writes.
- No Time Maps bootstrap prompt: a missing Time Maps page is reported like
  `check` reports it. Creating the page stays in `check`/`forecast`/`schedule`.
- No multi-line `time-map::` editing in the dropdown: the fix replaces the
  line with one slug (or clears it).

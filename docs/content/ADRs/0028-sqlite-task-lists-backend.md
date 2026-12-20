---
title: "SQLite task lists are a local backend behind the graph seam"
weight: 262
---

> Status: **accepted.**

Some users want to schedule work without maintaining Logseq or a Keep
account: a local task source that works offline with no extra app, no
network, and no credentials. Lodo adds **SQLite task lists** as a task
backend behind the same [`internal/graph`](../../../internal/graph) seam
([ADR 0026](./0026-task-backends-behind-a-graph-seam.md)): one
`sqlite.sources[]` entry is one task database, one task list row is a
`graph.Page`, and one block row is a `graph.Block`.

## Storage

The task database is **separate from `internal/store`'s `lodo.db`**
([ADR 0001](./0001-local-state-as-system-of-record.md)). Schedule state is
disposable: bindings, snapshots, and dispositions can be reset or
recomputed. Tasks are user intent. Sharing one file would let a state reset,
`--state` override, or store migration touch notes, and would braid two
lifecycles that have different backups and deletion rules.

Each task database holds:

- `task_lists`: id (UUID), `name` (unique case-insensitively), and JSON
  `properties`, mirroring `graph.Page`.
- `blocks`: `seq` insertion order, UUID `id`, `list_id`, nullable
  `parent_id`, `position` among siblings, and `content`.

`content` is the same raw markdown block format as Logseq
(`TODO Write report\nduration:: 30m`). The adapter derives the `Marker`
from the first line prefix and `PropsText` from inline `key:: value`
lines, using the same shared helpers as the Logseq and Keep adapters. That
preserves full parity — nesting, containers, inheritance, `order::`
sequential chains, `depends::` block references, Time Maps hierarchy, and
TUI full-block edits — without a resolver change. IDs are generated as
UUIDs in Go and the schema also has a UUID default expression, so a
hand-written `INSERT` can omit `id` and still satisfy `depends:: ((uuid))`.
Ordering is `ORDER BY position, seq`; schema version lives in
`PRAGMA user_version` (currently `1`), and opening a future version fails
clearly. Foreign keys are enabled and writes run in transactions; one
database connection keeps concurrent tree reads and writes safe.

## Configuration, ordering, and writes

`sqlite.sources[]` mirrors `keep.sources`: each entry has `name`, optional
`path`, and optional `default_time_map`. The default path is
`${XDG_DATA_HOME:-~/.local/share}/lodo/tasks.db`; a configured path expands
`~`, resolves relative paths against the config file directory, and
duplicate resolved paths are refused. Source names share the one
`Task.Graph` slug namespace across Logseq graphs, Keep sources, and SQLite
sources. Ordering is Logseq → Keep → SQLite, preserving the existing order
and making SQLite own canonical Time Maps when it is the first or only
source. The existing `logseq.time_maps_page` name is reused for the Time
Maps task list on SQLite sources.

The write contract is unchanged: reads never create Time Maps or task
content, the Time Maps page is bootstrapped only on explicit confirmation,
and the TUI saves one validated block only on explicit save
([ADR 0015](./0015-bootstrap-missing-time-maps-on-confirmation.md),
[ADR 0017](./0017-tui-edits-logseq-blocks-on-explicit-save.md)). A
SQLite-only run needs no credentials file at all; the file remains
optional for loop commands and is still validated (0600, valid JSON) when
present.

## Backend command registry

Backend packages stay Cobra-free. `internal/cli/backends.go` holds an
ordered registration for each backend with a source builder, an optional
custom Cobra command group, and command-needs rows. `newRootCmd` mounts
registered command groups and `prepare` looks up needs from the core table
plus backend rows. SQLite's custom commands live in `internal/cli/sqlite.go`
and call domain operations in `internal/sqlite`:

- `lodo sqlite db [source]` ensures the selected database schema exists and
  launches an interactive `sqlite3` shell on its path.
- `lodo sqlite vacuum [source]` runs `VACUUM` on every configured SQLite
  database (or one named source), refuses missing or corrupt files without
  creating them, and reports before/after file sizes.

This lets future storage backends add their own maintenance commands without
editing the core command list. Both commands declare an empty `needs` row,
so they load config and credentials only — no graph build, probe, Time Maps,
calendar, or store I/O.

## Rejected alternatives

- **Sharing `lodo.db`.** Schedule state is disposable (ADR 0001); task
  intent is not. Mixing them breaks the reset story and couples unrelated
  schemas.
- **Structured task columns** (`marker`, `duration`, `depends`, …).
  Reproducing Logseq semantics in columns would require a schema migration
  for every new property and would fork resolution rules from the resolver.
  Raw markdown plus the hierarchy table keeps one parser and full parity.
- **Flat-only rows.** A simple list-to-checklist mapping would avoid
  `parent_id` but would drop containers, sequential chains, inheritance,
  and the Time Maps tree that Keep had to emulate separately.
- **No custom backend commands.** Leaving raw `sqlite3` invocation or a
  separate script to the user treats the task database as opaque; a tiny
  registered command group gives safe schema creation, path selection, and
  vacuum with JSON output.

## Consequences

- A new backend is one `internal/graph.Client` implementation plus a
  registration in `internal/cli/backends.go`; the resolver and planner stay
  unaware of it.
- `internal/sqlite` is a separate task database file from `internal/store`;
  deleting the state directory resets scheduling without touching tasks.
- See [SQLite task backend](../specs/sqlite-backend.md) for configuration,
  schema, authoring examples, and command usage.

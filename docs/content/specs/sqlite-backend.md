---
title: "SQLite Task Backend"
weight: 82
---

> Status: **implemented.**

SQLite task lists are a local task source that works offline with no extra
application, account, or network. Each configured SQLite source is one
database file; each task list is a Page and each block row is a Block holding
raw markdown, so Logseq shapes and the TUI's full-block editing work unchanged.
See [ADR 0028](../ADRs/0028-sqlite-task-lists-backend.md).

## Setup

```yaml
sqlite:
  sources:
    - name: local
      path: ~/.local/share/lodo/tasks.db   # optional; this is the default
      # default_time_map: deep-work
```

- **`name`** — source slug (shown as `[local]` in output and stored as the
  calendar event graph). It shares one namespace with `logseq.graphs[].name` and
  `keep.sources[].name`, compared case-insensitively.
- **`path`** — optional database path. Empty means
  `${XDG_DATA_HOME:-~/.local/share}/lodo/tasks.db`. `~` expands to the home
  directory, relative paths resolve against the config file directory, and two
  sources resolving to the same path are refused.
- **`default_time_map`** — optional source-level fallback Time Map slug, like
  the graph/Keep source field.

The task database is separate from the Schedule state in
`~/.local/state/lodo/lodo.db`: deleting the state directory resets scheduling
without touching tasks. SQLite-only configurations need no credentials file at
all (`lodo check` and the TUI still need a Google grant only when they read the
calendar).

## Schema

`internal/sqlite` creates the schema when the file is opened and records
`PRAGMA user_version = 1`:

```sql
CREATE TABLE IF NOT EXISTS task_lists (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL UNIQUE COLLATE NOCASE,
  properties TEXT NOT NULL DEFAULT '{}'
);

CREATE TABLE IF NOT EXISTS blocks (
  seq INTEGER PRIMARY KEY AUTOINCREMENT,
  id TEXT NOT NULL UNIQUE,
  list_id TEXT NOT NULL REFERENCES task_lists(id) ON DELETE CASCADE,
  parent_id TEXT REFERENCES blocks(id) ON DELETE CASCADE,
  position INTEGER NOT NULL DEFAULT 0,
  content TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS blocks_list_parent_position
  ON blocks(list_id, parent_id, position);
```

Both `id` columns are UUIDs with a UUID default expression, so hand-written
inserts may omit `id` and the generated value remains valid for
`depends:: ((uuid))`. Opening a database with a newer `user_version` fails with
a clear error instead of guessing. Siblings display in `position, seq` order.

### Authoring with SQL

Tasks and properties are the usual raw markdown:

```sql
-- A task list (a Page). Properties are optional JSON.
INSERT INTO task_lists (name) VALUES ('Inbox');

-- Top-level blocks (position defaults to 0; add a position for ordering).
INSERT INTO blocks (list_id, content)
VALUES ((SELECT id FROM task_lists WHERE name = 'Inbox'),
        'TODO Write report
duration:: 30m
priority:: B
time-map:: deep-work');

-- A nested child (a window under a Time Map, or a Task child).
INSERT INTO blocks (list_id, parent_id, position, content)
VALUES ((SELECT id FROM task_lists WHERE name = 'Inbox'),
        (SELECT id FROM blocks WHERE content LIKE 'TODO Write report%'),
        0,
        'Mon-Fri 09:00-12:00');
```

- Markers are the `TODO`, `DOING`, `DONE`, or `CANCELLED` first-line prefix.
- `key:: value` lines become properties; page `properties` JSON supplies
  page-level inheritance.
- `depends:: ((uuid)), ((uuid))` references block IDs in the same list; use the
  generated UUIDs (`SELECT id FROM blocks ...`).
- A list named `Time Maps` (or the configured `logseq.time_maps_page`, which
  names the page across every backend) holds one top-level block per Time Map
  with window blocks as children. `default:: true` on one map marks the default.

## Writes

The explicit write contract is the same as every backend:

- Reads never create task content or a Time Maps list.
- A missing Time Maps list is reported by `lodo check`/`forecast`/`schedule`;
  Lodo offers to create it with the recommended defaults only on explicit
  confirmation (`-y` for non-interactive runs).
- The TUI saves a validated full block on explicit `$EDITOR` save through
  `UpdateBlock`; nothing is written on validation failure. `c` completes a
  Task by updating its marker to `DONE`, and confirmed `d` deletes the block
  and its descendants through `DeleteBlock` (which cascades through the
  schema's `parent_id` foreign key). TUI saves, completions and deletes use
  `UpdateBlockIfUnchanged`/`DeleteBlockIfUnchanged`, which run a conditional
  `UPDATE`/`DELETE` on `(id, content)` inside a transaction. If another writer
  changed or removed the row after the TUI's recheck, the write affects zero
  rows and returns `graph.ErrWriteConflict`; the TUI keeps the draft and
  refreshes the conflict instead of overwriting. Other task adapters without a
  backend-side atomic precondition retain the residual last-write-wins race
  between recheck and write.

## Commands

### `lodo sqlite db [source]`

Selects the named SQLite source (case-insensitive/slug), or the sole configured
SQLite source when omitted. With multiple sources and no argument it errors and
lists the configured names. It ensures the database file and schema exist, then
launches an interactive `sqlite3` shell on the path. `--json` is rejected
because the command is an interactive shell; an absent `sqlite3` binary reports
how to install it.

### `lodo sqlite vacuum [source]`

Runs SQLite `VACUUM` on every configured SQLite source in config order, or on
one named source when an argument is given. It refuses missing files (never
creating them) and corrupt databases, and reports each database's size before
and after. `--json` emits the versioned `sqlite vacuum` payload:

```json
{
  "schema_version": 1,
  "results": [
    {
      "name": "local",
      "path": "/home/me/.local/share/lodo/tasks.db",
      "before_bytes": 40960,
      "after_bytes": 12288
    }
  ]
}
```

## Mixing with Logseq and Keep

Sources merge in order **Logseq → Keep → SQLite**. Canonical Time Maps come
from the first configured source, so when SQLite is mixed after Logseq or Keep
its own `Time Maps` list does not supply canonical maps; SQLite tasks still
validate their `time-map::` slugs against the first source's maps. When SQLite
is the first or only source, its `Time Maps` list is canonical. Cross-source
`depends::` and `order::` chains remain unsupported, like cross-graph chains.

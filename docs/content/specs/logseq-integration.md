---
title: "Logseq Integration"
weight: 80
---


> Status: **draft (v0.1).**

Logseq is the default backend; Google Keep is an alternative
([`backends.md`](./backends.md), [`keep-integration.md`](./keep-integration.md)).
This page describes the Logseq path, which shares its read contract with
every backend since [ADR 0026](../ADRs/0026-task-backends-behind-a-graph-seam.md):
fresh reads per run, explicit TUI writes, and no write-back of the Schedule.

## Direction: reads, plus explicit writes

In v0.1 Lodo reads the Logseq graph, with explicit write paths only:
when the configured Time Maps page is missing, `check`/`forecast`/`schedule`
offer to create it with the recommended defaults, on explicit confirmation
(interactively, or up front with `-y`/`--yes`). See
[ADR 0015](../ADRs/0015-bootstrap-missing-time-maps-on-confirmation.md).
And the TUI saves a full Logseq block through `logseq.Editor.update_block`
only after the user quits `$EDITOR` and the edit passes the per-Task
validation gate; `c` completes a Task by rewriting its marker to `DONE`
through `update_block`, and confirmed `d` deletes a block and its descendants
through `logseq.Editor.remove_block`. See [`tui.md`](./tui.md) and
[ADR 0017](../ADRs/0017-tui-edits-logseq-blocks-on-explicit-save.md).
Nothing else writes Tasks, Blocks, or properties. Intent is authored in Logseq
or in the TUI; the TUI's writes put that intent in the graph. The Schedule
lives in SQLite and is projected onto the Calendar.

This is deliberate. Logseq is a second writer to the same graph: writes made behind a
running Logseq can be overwritten or ignored, and a written-back schedule would have to
be distinguished from the user's own edits. See
[ADR 0002](../ADRs/0002-logseq-via-http-api-only.md) and the write-back rejection in
[ADR 0001](../ADRs/0001-local-state-as-system-of-record.md).

If a read-only projection into the graph is ever added, it will live under a `lodo-*`
property namespace, never `scheduled::`/`deadline::`/`duration::`, and will never be
read back as intent.

## Access

Exclusively through the **Logseq HTTP API**, via a per-flavour adapter (file-based
and DB graphs share the `graph` seam; the adapter normalizes both shapes).
The API URL comes from `config.yaml`; the token from `credentials.json`.
See [`configuration.md`](./configuration.md).

Plain `http://` URLs are accepted only on loopback, which covers the stock
Logseq desktop app (`http://127.0.0.1:12315/api`). Remote endpoints must use
HTTPS with normal certificate verification. Trust a self-hosted or private CA
with `logseq.ca_file`, or per graph with `logseq.graphs[].ca_file`; the former
`logseq.insecure` verification bypass is rejected. Migration steps are in
[`configuration.md`](./configuration.md#migrating-from-logseqinsecure).

One endpoint always serves its **current graph only**: every `Editor.*` call
resolves against `(state/get-current-repo)` with no repo argument, and
`App.getCurrentGraph` is read-only. Multi-graph therefore means N clients
(N `api_url` + token pairs) — one Logseq window per graph, each on its own
HTTP port. Lodo reads the canonical Time Maps page from the first graph and
merges Tasks from all graphs; `depends::`/`order::` resolve per graph.

Reads are performed fresh on each run. Within one graph, page trees for independent
pages are fetched concurrently, with at most four calls in flight (see
[ADR 0024](../ADRs/0024-bounded-concurrent-reads.md)); page properties follow their
page's tree. The adapter is safe for concurrent reads, and the tree map and properties
are assembled in page-name order, so the resolved graph is identical to a serial read.
Lodo's SQLite store keeps a snapshot of the inputs it last read, so it can tell which
Tasks changed without diffing the whole graph.

## Availability probe (fail fast)

Every command that reads the graph (`check` / `forecast` / `schedule` / `explain`
plus bare-`lodo` TUI) probes each source before touching the calendar or the
store. `refresh` never reads the graph and `auth` never dials it, so neither
probes.

- The first ping gets 2s; each retry doubles it (2s → 4s → 8s, 3 attempts by default),
  so a momentarily busy app gets more room while a dead one still fails fast (~14s
  worst case per source).
- Each retry is announced on stderr (`attempt n of 3; retrying ...`) and as a
  `logseq.retry` warning in JSON logs; stdout stays machine-readable for `--json`.
- Auth rejections (401/403, access denied) fail immediately without retry: a wrong
  token will not fix itself. A cancelled run aborts without further attempts.
- The first source that stays down aborts the run; later graphs are not probed, so the
  error names the failing graph (`graph "family"` in multi-graph mode) and points at
  `logseq.api_url`. Diagnostics never include endpoint URLs, tokens or response bodies.
  DB-graph failures say `DB graph` (`graph "work": logseq DB graph
  unavailable ...`), so the flavour in use is visible in the error.

## Flavours

Logseq OG (file-based) and Logseq DB (2.x) expose the same HTTP methods
with different payload shapes. Lodo accepts both on reads and selects
the write shape from a configured or detected flavour, so scheduling
meaning never changes:

- Pages: `name`/`originalName` (file) or `title` (DB).
- Blocks: `content`/`marker` (file) or `title` plus a `Status` property
  (DB: `Todo`/`Doing`/`Done`/`Cancelled`); the adapter synthesizes the
  `TODO`/`DOING` marker from `Status` (or from a `TODO` prefix when the
  field is absent).
- Properties: plain keys (file) or namespaced keys (DB:
  `:plugin.property._test_plugin/duration`,
  `:logseq.property/status`); namespaces are stripped before resolution.
  DB values may be numbers or booleans; node references unwrap to their
  title. `Status` itself never reaches the resolver.
- Mixed graphs work: one source may be file while another is DB. Canonical
  Time Maps still come from the first source.

Configure per graph (or globally for single-graph mode):

```yaml
logseq:
  flavour: auto   # auto (default) | file | db
  graphs:
    - name: work
      api_url: http://127.0.0.1:12315/api
      flavour: db
```

`auto` accepts either shape on reads and pins the client after an
unambiguous response. It refuses writes if the graph is empty or its
response shape is ambiguous; set `flavour: file` or `flavour: db` in that
case. The TUI save, completion, deletion, and the Time Maps bootstrap use the
same seam: a DB save writes the block then syncs `Status` from the marker
prefix, so `TODO`/`DOING`/`DONE` round-trips. If the Status sync fails after
the block write, the error explicitly reports that the content update already
landed. Deletion calls `remove_block`, which removes the block and its
descendants on both graph flavours.

## What Lodo reads

| Source | Read as |
| --- | --- |
| Blocks marked `TODO` / `DOING` | candidate Tasks ([`tasks.md`](./tasks.md)) |
| Block properties | `duration::`, `time-map::`, `priority::`, `deadline::`, `plan-start::`, `plan-end::`, `scheduled::`, `depends::`, `order::` |
| Page properties | inherited defaults for `time-map::`, `priority::`, `plan-start::`, `plan-end::`, `order::` |
| Parent blocks | cascade for `time-map::`, `priority::`, `plan-start::`, `plan-end::`, `order::` (nearest ancestor wins); hierarchy for containers, sequential chains, DONE-suppression |
| The `Time Maps` page | Time Map definitions ([`time-maps.md`](./time-maps.md)) |

`DONE` and `CANCELLED` blocks are complete and are not scheduled. A `DONE`/`CANCELLED`
parent suppresses its whole subtree; a `DONE`/`CANCELLED` block satisfies any
`depends::` pointing at it.

## Reading semantics

- The `Time Maps` page name is configurable (`logseq.time_maps_page`, default
  `Time Maps`), so a namespaced page (`lodo/time-maps`) is a one-line change rather than
  a format decision.
- Parsing is permissive about whitespace and case in property keys, and folds
  the app's camelCase normalisation back to kebab-case (`timeMap` reads as
  `time-map::`); slugs are
  case-insensitive. `depends::` is strict: comma-separated `((uuid))` block
  references only, duplicates collapsed; bare UUIDs and typos are errors that
  block the dependent.
- Anything Lodo cannot parse is reported by `lodo check` and skipped, never guessed at.
  New graph issue kinds: `unknown-dependency`, `dependency-cycle` (plus
  `bad-property-value` for malformed `depends::`/`order::`).

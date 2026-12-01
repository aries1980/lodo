---
title: "Keep Integration"
weight: 81
---

> Status: **personal accounts implemented; Workspace API not usable yet.**

Google Keep as a task backend comes in two flavours: `keep-personal`
(free `@gmail.com` accounts, mobile sync transport) and `keep-workspace`
(paid Google Workspace accounts, official REST API). They share one
mapping and differ only in transport. See [`backends.md`](./backends.md)
for how to choose, [ADR 0026](../ADRs/0026-task-backends-behind-a-graph-seam.md)
for the architecture, and [ADR 0027](../ADRs/0027-keep-personal-mobile-sync-transport.md)
for the mobile transport and authentication decisions.

## What works

- Reads Tasks and Time Maps from one or more personal Keep accounts.
- Unchecked items are `TODO`, checked items are `DONE`.
- `lodo check`/`forecast`/`schedule` plan from Keep like any other source.
- The Time Maps note is created on confirmation, and TUI saves write the
  edited checklist item or outline block back to the right account.
- Multiple accounts are separate sources, merged in config order.

`keep-workspace` is scaffolding only. The published Keep REST v1 API
exposes no list-item ids, no labels and no update endpoint, so it cannot
represent Lodo's task mapping yet. Use `keep-personal` for now.

## Direction: reads, plus two explicit writes

Same contract as Logseq: Lodo reads Keep notes, with two write paths,
both explicit. When the configured Time Maps note is missing,
`check`/`forecast`/`schedule` offer to create it with the recommended
defaults, on explicit confirmation (interactively, or up front with
`-y`/`--yes`). And the TUI saves a full block through the backend only
after the user quits `$EDITOR` and the edit passes the per-Task
validation gate. Nothing else writes Tasks or properties. See
[ADR 0015](../ADRs/0015-bootstrap-missing-time-maps-on-confirmation.md)
and [ADR 0017](../ADRs/0017-tui-edits-logseq-blocks-on-explicit-save.md).

## Mapping: checklist-item-per-task

- One Keep **note** is one page: the note title is the page name, so
  titles must be unique within a source (two notes titled alike fail the
  run naming both).
- One **checklist item** is one Task-candidate block: unchecked is
  `TODO`, checked is `DONE`. The block UUID is `{noteID}#{itemID}`,
  stable across runs because both are Keep node ids.
- Item text carries the same `duration::`, `time-map::`, `priority::`,
  `plan-start::`, `plan-end::`, `scheduled::`, `depends::`, `order::`
  lines Logseq blocks carry; parsing is identical. A `DOING` or
  `CANCELLED` text marker stays visible but the checked state decides:
  checked items read as complete, exactly like the DONE/CANCELLED gate.
- Notes carry no page properties, and items have no parents, so
  inheritance is page-level at most and in practice absent: put every
  property the Task needs on the item itself. Nested Keep items are
  flattened in display order; Keep's one nesting level does not become a
  Lodo container.
- The **Time Maps note** (titled with `logseq.time_maps_page`, default
  `Time Maps`) is a *text* note, not a checklist: one top-level line per
  map, one indented line per window, `default:: true` on exactly one map.
  The adapter parses the indentation back into a tree, so Time Map
  windows keep working where task notes stay flat.
- `depends:: ((uuid))` references the synthesized `{noteID}#{itemID}`
  form; cross-note and cross-source refs report `unknown-dependency`,
  like cross-graph chains.

## Access

One note set per source, filtered by Keep label: `label: lodo` reads only
checklist notes carrying that label; empty reads every visible checklist
note. Text notes are always visible so the Time Maps page cannot be
hidden by a label filter. Sources merge in config order after the Logseq
graphs; Time Maps always come from the first source overall.

## Setup: personal account

### 1. Authenticate one account

```sh
lodo auth keep --source personal --email me@gmail.com
```

The command prints the EmbeddedSetup instructions, accepts the browser
`oauth_token` cookie (the bare value or a whole cookie line), exchanges it
for a master token, and stores the token with mode `0600`. On a machine
without a browser, do the sign-in on another device and paste the value
into the prompt:

```json
{
  "keep": {
    "sources": {
      "personal": { "token": "aas_et/…", "email": "me@gmail.com" }
    }
  }
}
```

The master token grants full access to the Google account. Lodo never
sees the account password or 2FA code, never logs the token, and uses it
only to mint short-lived Keep OAuth tokens. If it is ever exposed, revoke
it at `myaccount.google.com/permissions` and run the auth command again.
App passwords do not work with Keep's mobile protocol.

`--master-token` stores a token minted elsewhere; `--oauth-token` skips
the prompt.

### 2. Configure the source

```yaml
keep:
  sources:
    - name: personal
      backend: keep-personal
      email: me@gmail.com
      label: lodo
      # default_time_map: deep-work
```

`sync_url` is not required: the client talks to Google's production
mobile endpoint. Set it only for a test or local proxy.

### 3. Verify

```sh
lodo check
```

A missing or revoked token fails closed with the `lodo auth keep`
command to re-run; it never looks like an empty plan.

## Multiple accounts

One source per account. Repeat the auth command with a different source
name and email:

```sh
lodo auth keep --source personal --email me@gmail.com
lodo auth keep --source family   --email family@gmail.com
```

```yaml
keep:
  sources:
    - name: personal
      backend: keep-personal
      email: me@gmail.com
      label: lodo
    - name: family
      backend: keep-personal
      email: family@gmail.com
      label: lodo
      default_time_map: weekends
```

The accounts stay independent: each source has its own client, token and
cached node graph. Tasks carry the source name in output and calendar
metadata. Time Maps come from the first source; cross-source
`depends::`/`order::` remain unsupported.

Use separate browser profiles or incognito windows while authenticating
if Google keeps selecting the wrong signed-in account.

## Setup: Keep Workspace (not usable yet)

The official Keep API is Workspace Enterprise only and its published
schema exposes no list-item ids, no labels and no `notes.patch`. Lodo
fails closed rather than inventing identity or silently dropping notes.
The intended setup, once the adapter is reworked, is:

1. Enable the Keep API in the Google Cloud project that owns the OAuth
   client.
2. Re-run `lodo auth google` so the `keep` scope is consented.
3. Configure `backend: keep-workspace` sources.

Do not rely on this flavour yet; use `keep-personal` or Logseq.

## Unsupported on Keep

Backend limits, not bugs — Lodo reports instead of guessing:

- No hierarchy: no containers (a Task with Task children), no `order::
  sequential` chains, no nearest-ancestor inheritance. Every checklist
  item is top-level; nested Keep items are flattened.
- No page properties: `time-map::`, `priority::`, `plan-start/end::`
  defaults cannot be set per note; each item carries its own.
- No `DOING`/`CANCELLED` states: unchecked is TODO, checked is DONE.
  The words survive in text but change nothing.
- Block identity is `{noteID}#{itemID}`; `depends::` is hand-written
  against Keep ids and only within one note.
- No cross-note `depends::`/`order::`: refs to another note report
  `unknown-dependency`, like cross-graph chains.
- Time Maps note only: outline text, not checklists; block ids there are
  session-stable (`{noteID}#L{n}`), not cross-run.
- Keep reminders, attachments, collaborators, colors and archive/trash
  states beyond the trashed/archived exclusion are ignored. Trashed and
  archived notes are never read.
- The mobile protocol is unofficial and can break on Google-side changes.
  Failures are operational errors with a fix hint, never a silently
  empty plan. The transport is blocked from write-enabled `lodo schedule`
  (`lodo forecast`, `lodo check`, and `lodo schedule --dry-run` remain
  allowed).
- Workspace flavour only: the published Keep REST v1 API exposes no `notes.patch`
  endpoint and does not guarantee list item IDs or label metadata. Lodo fails
  closed on missing item IDs, nested checklist items (`childListItems`), or
  unverified label filters, and refuses note-update mutations with an explicit
  unsupported error rather than falling back silently.

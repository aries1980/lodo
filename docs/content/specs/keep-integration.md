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
for the mobile transport and authentication decisions. The hands-on
walkthrough is [Entering Tasks in Keep](../guides/entering-tasks-keep.md).

## What works

- Reads Tasks and Time Maps from one or more personal Keep accounts.
- Unchecked items are `TODO`, checked items are `DONE`.
- `lodo check` and `lodo forecast` plan from Keep like any other source;
  write-enabled `lodo schedule` is gated until the transport is verified.
- The Time Maps note is created on confirmation, and TUI saves write the
  edited checklist item or outline block back to the right account. TUI
  completion checks the item (`DONE`) and confirmed deletion marks the
  checklist item deleted.
- Multiple accounts are separate sources, merged in config order.

`keep-workspace` is scaffolding only. The published Keep REST v1 API
exposes no list-item ids, no labels and no update endpoint, so it cannot
represent Lodo's task mapping yet. Use `keep-personal` for now.

## Direction: reads, plus explicit writes

Same contract as Logseq: Lodo reads Keep notes, with explicit write paths
only. When the configured Time Maps note is missing,
`check`/`forecast`/`schedule` offer to create it with the recommended
defaults, on explicit confirmation (interactively, or up front with
`-y`/`--yes`). And the TUI saves a full block through the backend only
after the user quits `$EDITOR` and the edit passes the per-Task
validation gate; `c` marks the item `DONE` (checked) and confirmed `d`
marks the checklist item deleted. Nothing else writes Tasks or properties.
See [ADR 0015](../ADRs/0015-bootstrap-missing-time-maps-on-confirmation.md)
and [ADR 0017](../ADRs/0017-tui-edits-logseq-blocks-on-explicit-save.md).

## Mapping: checklist-item-per-task

- One Keep **note** is one page: the note title is the page name. Keep
  its title unique within a source so output and issue reports name the
  right note; the Time Maps note must be unique, and two notes with its
  title fail the run naming both.
- One **checklist item** is one Task-candidate block: unchecked is
  `TODO`, checked is `DONE`. The block UUID is `{noteID}#{itemID}`,
  stable across runs because both are Keep node ids.
- Item text carries the same `duration::`, `time-map::`, `priority::`,
  `plan-start::`, `plan-end::`, `scheduled::`, `deadline::` lines
  Logseq blocks carry; parsing is identical. A `DOING` or `CANCELLED`
  text marker stays visible but the checked state decides: checked items
  read as complete, exactly like the DONE/CANCELLED gate.
- Notes carry no page properties, and items have no parents, so there is
  no inheritance: put every property the Task needs on the item itself.
  Nested Keep items are flattened in display order; Keep's one nesting
  level does not become a Lodo container.
- The **Time Maps note** (titled with `logseq.time_maps_page`, default
  `Time Maps`) is a *text* note, not a checklist: one top-level line per
  map, one indented line per window, `default:: true` on exactly one map.
  The adapter parses the indentation back into a tree, so Time Map
  windows keep working where task notes stay flat.
- A text note that is not the Time Maps note is ignored entirely, so
  prose notes never turn into pages.

## Populating a list

A task note is a **list** (checklist) note, not a text note. In the Keep
web app that is **New list**; on mobile, **Note with checkboxes**. Lodo
cannot create it for you: its only page creation is the Time Maps
bootstrap, and `CreatePage` makes text notes, never list notes — so this
first step is always manual.

1. Create the list and title it after the page it represents: `Work`,
   `Thesis`, `House`, or one note per project.
2. Add one checklist item per Task. The item's **first line is the Task
   text**; everything a Task needs follows on later lines of the *same
   item*.
3. Use **Shift+Enter** for those later lines. Enter alone ends the item
   and starts a new checklist entry, which would make `duration:: 2h` a
   separate block instead of a property of the Task.
4. Put the properties on every item. There is no page-level default on
   Keep: `time-map::`, `priority::`, `plan-start::` and `plan-end::`
   must be repeated wherever they apply, because nothing inherits.
5. Delete any empty checklist item. An empty item is still a `TODO`
   block and `check` reports it as missing a `duration::`.

A note titled `Work` with four checklist items. Each fenced block below is
**one item**, expanded with `Shift+Enter`:

```text
Draft Q3 report
duration:: 2h
time-map:: deep-work
priority:: A
plan-end:: 2026-12-04
```

```text
Review supplier list
duration:: 1h
time-map:: deep-work
```

```text
Book train to Leeds
duration:: 30m
time-map:: errands
```

```text
Read article
```

What Lodo sees:

| Item | Block | Scheduling |
| --- | --- | --- |
| `Draft Q3 report` | `TODO`, 2h, `deep-work`, `A`, complete by 2026-12-04 | placed before `Review` |
| `Review supplier list` | `TODO`, 1h, `deep-work` | flexible, no priority set |
| `Book train to Leeds` | `TODO`, 30m, `errands` | flexible, in the errand windows |
| `Read article` | `TODO`, no duration | a note: not scheduled, reported by `check` |

Items are read in the order Keep displays them, and that order is the
outline tie-break after priority.

### Nested items are cosmetic

Keep allows one level of indentation inside a list. Lodo flattens it in
display order: a nested item is another top-level Task, not a child, not
a container, and it inherits nothing from the item above it. Indent for
your own reading, never to express scheduling intent.

### Text notes are not task notes

Only the Time Maps note is read as text. Any other text note — meeting
notes, shopping prose, a copied outline — is skipped entirely and never
becomes a page. If a "note" you expected to schedule is missing from
`lodo check`, confirm it is a **list**, not a text note.

## What goes on a card

Each checklist item is the whole card: the Task text, then its
properties. Nothing else on the note applies to it.

```text
Draft Q3 report        ← line 1: Task text (never a property line)
duration:: 2h          ← effort; without this the item is a note
time-map:: deep-work   ← which hours of the week
priority:: A           ← tie-break among competing Tasks
plan-end:: 2026-12-04  ← complete by this day
```

Rules that follow from the parser:

- A property is a line starting with `key:: value` (two colons). A line
  that merely contains `duration::` after other words is prose, not a
  property.
- The Task text is the first non-property line; later non-property lines
  are kept in the block but ignored for display and scheduling. Keep one
  short title line.
- `TODO`/`DOING`/`DONE`/`CANCELLED` words in the text are optional and
  cosmetic. The checkbox is the marker: checked is `DONE`, unchecked is
  `TODO`.
- Property names are the same as in Logseq, so
  [`tasks.md`](./tasks.md#properties) applies unchanged; the difference
  is only that nothing inherits.
- Keep's reminder, colour, collaborator, attachment and pin features are
  ignored: only the item text and its checkbox affect scheduling.
- `depends::` and `order::` do **not** work here; see below.

### `depends::` and `order::` on Keep

Both are Logseq shapes that Keep cannot carry yet:

- `depends:: ((…))` only accepts a canonical 36-character UUID. Lodo's
  block id for a Keep item is `{noteID}#{itemID}`, and neither part is a
  UUID, so a hand-written reference is rejected as a bad `depends::` value
  and the Task is blocked. Dependencies between Keep Tasks are unsupported
  today; keep dependency chains in Logseq.
- `order:: sequential` chains a parent block's children. Keep items are
  flat and have no children, and notes carry no page properties, so
  `order::` has nothing to act on. Order Keep Tasks with `priority::`,
  `plan-start::` and `plan-end::` instead.

## Labels: how Keep notes are selected

The label filter decides which notes Lodo reads. It is configured once
per source:

```yaml
keep:
  sources:
    - name: personal
      backend: keep-personal
      email: me@gmail.com
      label: lodo
```

How matching works:

- Create the label in Keep first (`lodo`), then apply it to every task
  note. In the web app the label button sits in the note footer; on
  mobile it is under the note's overflow menu, and the label itself is
  created from the sidebar or the menu's **Labels** entry.
- The match is on the label **name**, case-insensitively and ignoring
  surrounding spaces: `lodo`, `Lodo`, ` LODO ` all match. There is no
  prefix or substring matching; `lodo-work` does not match `lodo`.
- A note may carry several labels. It is read when **any** of them
  matches, so `lodo` and `work` together are fine.
- Labels attach to **notes**, not checklist items. Labelling an item
  does nothing.
- Set `label` on a personal account. Without it, every visible checklist
  note becomes a Task candidate, so unrelated shopping or packing lists
  start appearing as Tasks (and as `todo-missing-duration` issues).
- The Time Maps note is a text note and is exempt: it is always read,
  labelled or not, so a label filter can never hide or re-create it.
- Trashed and archived notes are never read, labelled or not.
- Renaming the label in Keep breaks the filter until `label` in
  `config.yaml` is updated to the new name.

Symptom to watch for: `lodo check` reports no Tasks. That is almost
always a label mismatch, not an empty account.
Open a task note, confirm the label chip, then confirm the exact
spelling in `config.yaml`. Each account has its own labels, so a
multi-account setup repeats this per source.

## The Time Maps note

Time Maps are a text note titled with `logseq.time_maps_page`
(`Time Maps` by default):

```text
Deep Work
default:: true
  Mon-Fri 09:00-11:00
  Sat 10:00-12:00 yellow
Errands
  Sat 10:00-13:00
Weekends
  Sat-Sun 08:00-20:00 yellow
```

- One top-level line is one map. Its name is slugified for
  `time-map::` (`Deep Work` → `deep-work`).
- Lines indented by two spaces are that map's windows.
- `default:: true` sits directly under the map name, at the same
  indentation, and marks the fallback map for Tasks with no
  `time-map::`. Exactly one map must carry it.
- The window grammar and tiers are the same as Logseq's; only the
  bullets and the property indentation differ
  ([`time-maps.md`](./time-maps.md)).
- Keep the note a **text** note. A list note with the same title would
  be read as flat checklist items: map names with no windows.
- No label is needed: the filter applies to checklist notes only, and
  the bootstrap creates this note without one.

When the note is missing, `check`, `forecast` and `schedule` offer to
create it with the defaults above on confirmation (`-y` to pre-answer).
After that, edit it in Keep like any text note; `Shift+Enter` gives you
the line breaks and leading two spaces mark the windows.

## Access

One note set per source, filtered by the label above. Sources merge in
config order after the Logseq graphs; Time Maps always come from the
first source overall. A missing or revoked token fails closed with the
`lodo auth keep` command to re-run; it never looks like an empty plan.

## Setup: personal account

### 1. Authenticate one account

```sh
lodo auth keep --source personal --email me@gmail.com
```

The command prints the EmbeddedSetup instructions, prompts for the browser
`oauth_token` cookie (the bare value or a whole cookie line), exchanges it
for a master token, and stores the token with mode `0600`. On a terminal the
prompt hides typed input; piped stdin still works for scripts. On a machine
without a browser, do the sign-in on another device and paste the value into
the prompt:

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
sees the account password or 2FA code, never logs the token, cookie,
response bodies or endpoint URLs in errors and diagnostics, and uses it
only to mint short-lived Keep OAuth tokens. If it is ever exposed, revoke
it at `myaccount.google.com/permissions` and run the auth command again.
App passwords do not work with Keep's mobile protocol.

Prefer the interactive prompt and its hidden input. `--master-token` stores
a token minted elsewhere; `--oauth-token` supplies the cookie
non-interactively. Use those flags only for automation, because
command-line flags can appear in shell history and process listings.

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

Unless configured for a trusted proxy, `sync_url` is not required: the
client talks to Google's production mobile endpoint, and auth only talks to
Google's production Play endpoint. For a test or local proxy, configure the
override URL(s) and explicitly trust their origin(s) in `credentials.json`
(`keep.trusted_origins`) or `LODO_KEEP_TRUSTED_ORIGINS`; a config file alone
cannot authorize an endpoint to receive the master or OAuth token. Remote
overrides must use HTTPS (loopback may use HTTP for local tests), and any
cross-origin or HTTPS-to-HTTP redirect is refused.

`default_time_map` is the source-level fallback for Tasks with no
`time-map::` line of their own. It is the closest thing Keep has to a
page default, because notes carry no properties.

### 3. Verify

```sh
lodo check
```

Until the transport is verified, `lodo schedule` without `--dry-run`
refuses to run with a `keep-personal` source. `lodo check`,
`lodo forecast`, and `lodo schedule --dry-run` are unaffected.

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
cached node graph. Labels are per account, so `lodo` must exist in each
one. Tasks carry the source name in output and calendar metadata. Time
Maps come from the first source; dependencies and sequential chains stay
unsupported on Keep.

Use separate browser profiles or incognito windows while authenticating
if Google keeps selecting the wrong signed-in account.

## Setup: Keep Workspace (not usable yet)

The official Keep API is Workspace Enterprise only and its published
schema exposes no list-item ids, no labels and no `notes.patch`. Lodo
fails closed rather than inventing identity or silently dropping notes.
The intended setup, once the adapter is reworked, is:

1. Enable the Keep API in the Google Cloud project that owns the OAuth
   client.
2. Re-run `lodo auth google --keep-scope` so the `keep` scope is consented
   (the default `auth google` grant requests Calendar access only).
3. Configure `backend: keep-workspace` sources.

Do not rely on this flavour yet; use `keep-personal` or Logseq.

## Unsupported on Keep

Backend limits, not bugs — Lodo reports instead of guessing:

- No hierarchy: no containers (a Task with Task children), no `order::
  sequential` chains, no nearest-ancestor inheritance. Every checklist
  item is top-level; nested Keep items are flattened.
- No page properties and no inheritance: `time-map::`, `priority::`,
  `plan-start/end::` cannot be set per note. Each item carries its own;
  `default_time_map` on the source is the only fallback.
- No `DOING`/`CANCELLED` states: unchecked is TODO, checked is DONE.
  The words survive in text but change nothing.
- No dependencies: `depends::` needs a canonical UUID and Keep item ids
  are not UUIDs, so any `depends::` is reported as a bad value and the
  Task is blocked.
- No list-note creation: Lodo never creates a task note. `CreatePage`
  only makes text notes (the Time Maps bootstrap); new checklist notes
  are created by hand in the Keep UI.
- Time Maps note only: outline text, not checklists; block ids there are
  session-stable (`{noteID}#L{n}`), not cross-run.
- Other text notes are ignored; only lists carry Tasks.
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

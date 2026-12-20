---
title: "Entering Tasks in Keep"
weight: 20
---

How to write a Task into Google Keep so Lodo schedules it. The mapping and
its limits are specified in [`keep-integration.md`](../specs/keep-integration.md);
[`backends.md`](../specs/backends.md) explains when Keep is the right backend.
The Logseq version of this guide is [Entering Tasks](entering-tasks.md).

> **Write status.** `keep-personal` is read-and-edit only for now: TUI saves
> write checklist items back to Keep, but write-enabled `lodo schedule` is
> blocked until the unofficial transport is verified. `lodo check`,
> `lodo forecast`, and `lodo schedule --dry-run` are unaffected.

## The 30-second Task

1. In Keep, click **New list** (mobile: **Note with checkboxes**) and title
   the note after the page it represents: `Work`, `Thesis`, `Errands`.
   Lodo cannot create this note for you — its only page creation is the
   Time Maps text note — so this step is always manual. Double-check it is
   a list, not a text note.
2. Type the Task as the first checklist item: `Draft Q3 report`.
3. Press **Shift+Enter**, not Enter. Enter ends the item and starts a new
   checklist entry; Shift+Enter keeps the following lines inside the same
   item.
4. Type the properties, one per line:

   ```text
   duration:: 2h
   time-map:: deep-work
   priority:: A
   plan-end:: 2026-12-04
   ```

5. Label the note `lodo` (see [Labels](#labels)).
6. Run `lodo check`.

Enter without Shift is the usual mistake: every property becomes its own
checklist item, none of them belongs to the Task, and `check` reports all of
them as TODOs missing a duration. On a phone without a hardware keyboard,
author the item in the Keep web app.

What Lodo sees: one `TODO` Task, 2h, preferring the `deep-work` windows,
priority A, to be completed by Friday 4 December 2026.

## What one card looks like

A checklist item is the whole card. The first line is the Task text; the
`key:: value` lines below it are its properties.

```text
Draft Q3 report        ← Task text; the first line is what appears in output
duration:: 2h          ← without this the item is a note, never scheduled
time-map:: deep-work   ← which hours of the week it may use
priority:: A           ← who goes first when Tasks compete for the same hours
plan-end:: 2026-12-04  ← complete by this day
```

Keep has no Task template feature. Keep this block somewhere and type it with
Shift+Enter between lines, replacing the first line and deleting the
properties you do not need:

```text
{title}
duration:: 1h
time-map:: deep-work
priority:: B
plan-end:: 2026-12-11
```

Two more rules from the parser:

- A property line must **start** with `key:: value` (two colons). Writing
  `Draft report duration:: 2h` on one line is prose: no duration is read.
- `TODO`, `DOING`, `DONE` and `CANCELLED` in the text are cosmetic. The
  checkbox is the marker: ticked is `DONE`, unticked is `TODO`.

Keep's reminder, colour, collaborator and attachment features are ignored;
only the item text and the checkbox reach Lodo.

## A project note, end to end

Note titled `Website refresh`, three checklist items:

```text
Design landing page
duration:: 3h
time-map:: deep-work
priority:: A
plan-end:: 2026-12-11
```

```text
Write copy
duration:: 2h
time-map:: deep-work
priority:: B
plan-end:: 2026-12-11
```

```text
Remember inspiration links
```

What Lodo sees:

- `Design landing page` and `Write copy` are Tasks. Both prefer `deep-work`
  hours and must finish by 11 December; priority A is considered before B.
- `Remember inspiration links` has no `duration::`, so it is a note.
  `lodo check` reports it as a TODO missing a duration; it is never scheduled.
- The note title is only a page name. It is **not** a parent block, so
  nothing inherits: both Tasks repeat `time-map::` and `plan-end::`.
- There is no container and no chain. `Write copy` is not made to wait for
  `Design landing page`; Keep has no `order:: sequential` and no usable
  `depends::`. Use priority and the Plan window to order them, or keep the
  chain in Logseq.

## Properties that work on Keep

| Property | On Keep | Notes |
| --- | --- | --- |
| `duration::` | yes | Per item. Without it the item is a note. |
| `time-map::` | yes | Per item. No page default; source `default_time_map` is the only fallback. |
| `priority::` | yes | `A`, `B`, `C`. Orders competing Tasks. |
| `deadline::` | yes | Reference due date only; it never places a Task. |
| `plan-start::` | yes | Earliest day to schedule. |
| `plan-end::` | yes | Day by which to complete. |
| `scheduled::` | yes | Exact date-time Pin with angle brackets, e.g. `<2026-12-04 Fri 09:30>`; never moves. |
| `depends::` | **no** | Needs a canonical UUID; the `{noteID}#{itemID}` block id is not one, so the Task is blocked. |
| `order::` | **no effect** | Chains a parent's children, and Keep items have no children. |

`time-map::`, `priority::`, `plan-start::` and `plan-end::` normally inherit
in Logseq. On Keep nothing inherits, so repeat the line on every item that
needs it.

## Labels

The label decides which notes are Tasks and which are personal Keep noise.

1. Create the label once: **Create new label** in the web sidebar, or
   **Labels** in the mobile menu.
2. Apply it to every task note: the label button in the note footer on the
   web, the note's overflow menu on mobile.
3. Point the source at it:

   ```yaml
   keep:
     sources:
       - name: personal
         backend: keep-personal
         email: me@gmail.com
         label: lodo
   ```

4. Run `lodo check` and confirm the Tasks appear.

The match is the label **name**, case-insensitive and ignoring surrounding
spaces: `lodo`, `Lodo` and ` LODO ` all match. There is no prefix matching,
so `lodo-work` is a different label. A note may carry several labels; one
match is enough. Labels attach to notes, not to checklist items, so labelling
an item does nothing.

Without `label`, every visible checklist note in the account becomes a Task
candidate. That is fine for a dedicated account and noisy for a personal one:
shopping and packing lists start appearing as Tasks.

The Time Maps note is exempt: it is a text note and is always read, labelled
or not. Trashed and archived notes are never read, labelled or not. Renaming
the label in Keep requires updating `label` in `config.yaml`; until then the
filter matches nothing.

If `lodo check` reports no Tasks, suspect the label before the account. Check the chip on a task note and the spelling in the config. In a
multi-account setup each account has its own labels, so repeat this per
source.

## Time Maps on Keep

Time Maps live in a **text note** titled `Time Maps` (or whatever
`logseq.time_maps_page` says), not in a list:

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

- One top-level line per map; the name becomes the `time-map::` slug
  (`Deep Work` → `deep-work`).
- Two-space indented lines are that map's windows.
- `default:: true` directly under the map name marks the fallback for Tasks
  with no `time-map::`; exactly one map carries it.
- The grammar and tiers are the same as Logseq's
  ([`time-maps.md`](../specs/time-maps.md)).
- Keep it a text note. A list note with the same title is read as flat
  checklist items: maps with no windows.

Missing? `lodo check -y` (or a confirmed prompt) creates the note with the
defaults above. Edit it afterwards with Shift+Enter for line breaks; the
leading two spaces are what make the windows children of a map.

## Checking your work

```sh
lodo check          # what is a Task, what is missing or unknown
lodo forecast       # the Blocks Lodo would write, no writes
lodo explain "report"   # why one Task placed, short, or blocked
```

`check` names the problem instead of guessing. The ones you will meet on
Keep:

| Symptom | Cause and fix |
| --- | --- |
| No Tasks at all | Label mismatch, or the notes are archived or trashed. Check the label chip and `label:` in config. |
| A note is missing entirely | It is a text note, not a list. Recreate it as **New list**, or use Logseq for prose pages. |
| Every item reports `todo-missing-duration` | Properties became separate checklist items. Use Shift+Enter inside one item, not Enter. |
| `todo-missing-duration` on a real Task | The property line is not at the start of a line, or uses one colon. |
| `unknown-time-map` | Typo in the slug, or the Time Maps note is a list note, or this source is not the first one (canonical Time Maps come from the first source). |
| `bad-property-value` | A malformed `duration::`, date, or `scheduled::`. |
| “Untitled” in output | The note has no title. |
| `bad-property-value` on `depends::` and a blocked Task | `depends::` is unsupported on Keep. Remove it; use priority and Plan windows. |

## Editing later

- Bare `lodo` opens the TUI. `e` edits the full item (title plus property
  lines) in `$EDITOR`; a valid save writes it back to Keep. This is the easy
  way to change properties without Shift+Enter gymnastics. Press `c` in the
  TUI to complete the item (`DONE`, checked), or `d` then `y` to delete it.
- Tick the checkbox to finish a Task: it becomes `DONE` immediately and stops
  being scheduled. Unticking returns it to `TODO`.
- Partial completion: lower `duration::` to the remaining estimate. The
  block identity stays the same, so the calendar binding stays valid.
- Deleting an item deletes its Task. Its Managed Event becomes an orphan:
  `lodo check` reports it, and the next write-enabled `schedule` removes it.
